package driver_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// findingsMarkerOf is the marker of the comment of the Findings of the
// Resume resume.
func findingsMarkerOf(resume string) string {
	return "<!-- factory:review-findings resume=" + resume + " -->"
}

// findingsList is the list of findingsReport as the comment of the Findings
// publishes it.
const findingsList = `### Standards

1. ` + "`feature.go:1`" + `: Falta el comentario del paquete.
   Sugerencia: Agregá un comentario de paquete.

### Spec

2. ` + "`feature_test.go`" + `: El reintento no tiene un test que falle si falta.
   Sugerencia: Agregá un test del reintento.
`

// findingsCommentWith is the comment of the Findings of findingsReport in the
// Resume 0 with state.
func findingsCommentWith(state string) string {
	return findingsMarkerOf("0") + "\n## Findings del Reviewer\n\nEstado: " + state + "\n\n" + findingsList
}

// visible is comment, a comment of the Findings, as GitHub shows it: without
// its hidden block, which it must have.
func visible(t *testing.T, comment string) string {
	t.Helper()
	before, rest, ok := strings.Cut(comment, driver.FindingsDataOpen)
	require.True(t, ok, "the comment has the hidden block: %s", comment)
	_, after, ok := strings.Cut(rest, driver.FindingsDataClose)
	require.True(t, ok, "the hidden block is closed: %s", comment)
	return before + after
}

// visibleComments are comments, comments of the Findings, as GitHub shows
// them; nil without comments.
func visibleComments(t *testing.T, comments []string) []string {
	t.Helper()
	if len(comments) == 0 {
		return nil
	}
	out := make([]string, 0, len(comments))
	for _, c := range comments {
		out = append(out, visible(t, c))
	}
	return out
}

// findingsWarnings are the warnings of the only Run Summary about the
// Findings.
func findingsWarnings(t *testing.T, env *preflightEnv) []string {
	t.Helper()
	var out []string
	for _, w := range summaryOf(t, env).Warnings {
		if strings.Contains(w, "Findings") {
			out = append(out, w)
		}
	}
	return out
}

// recordedFindings are the review_findings of findingsReport in resume.
func recordedFindings(resume int) []driver.RunFinding {
	return []driver.RunFinding{
		{Resume: resume, Axis: "standards", File: "feature.go", Line: new(1), Summary: "Falta el comentario del paquete."},
		{Resume: resume, Axis: "spec", File: "feature_test.go", Summary: "El reintento no tiene un test que falle si falta."},
	}
}

func TestFindings_ArePublishedOnThePullRequestBeforeTheCorrectionAndMarkedCorrectedAfterThePush(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	var atCorrection []string
	correction := fakeAttempt{edits: fixEdits, report: fixReport, before: func() error {
		atCorrection = env.github.pullRequestComments(runPullRequest(t, env).Number)
		return nil
	}}
	env.runtime.script(driver.RoleImplementer, implementationDone, correction)
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, []string{findingsCommentWith("corrección pendiente.")}, visibleComments(t, atCorrection),
		"the pull request has every Finding when the correction starts")
	pr := runPullRequest(t, env)
	require.False(t, pr.Draft)
	commit := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "--short", runBranch))
	require.Equal(t, []string{correctedComment(commit)},
		visibleComments(t, env.github.pullRequestComments(pr.Number)), "the same comment, updated")
	require.Equal(t, recordedFindings(0), summaryOf(t, env).ReviewFindings)
	require.Contains(t, runSummaries(env)[0], "Findings: 1 de Standards y 1 de Spec.", "the readable block does not change")
	require.Empty(t, findingsWarnings(t, env))
}

func TestFindings_WithoutFindingsThereIsNoComment(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, env.github.pullRequestComments(runPullRequest(t, env).Number))
	require.Equal(t, []driver.RunFinding{}, summaryOf(t, env).ReviewFindings)
}

func TestFindings_ACorrectionThatStopsLeavesThemUncorrectedWithTheCause(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	gateExhausted := fakeAttempt{edits: map[string]string{"fail-check": "x"}, report: fixReport}
	env.runtime.script(driver.RoleImplementer, implementationDone, gateExhausted, gateExhausted)
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	pr := runPullRequest(t, env)
	require.True(t, pr.Draft)
	comments := env.github.pullRequestComments(pr.Number)
	require.Len(t, comments, 1)
	require.Equal(t, findingsCommentWith("sin corregir: el **Run** frenó por `gate` (`make factory-gate`) en review."), visible(t, comments[0]),
		"the short cause, without the log of the Gate nor local paths, and every Finding")
}

func TestFindings_ACorrectionThatCannotBePushedLeavesThemUncorrectedWithTheCause(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.repo.rejectPushes(t, "Factory-Review: done")
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	pr := runPullRequest(t, env)
	require.True(t, pr.Draft)
	comments := env.github.pullRequestComments(pr.Number)
	require.Len(t, comments, 1)
	require.Equal(t, findingsCommentWith("sin corregir: el **Run** frenó por `error` en review."), visible(t, comments[0]),
		"the short cause, without the output of git")
	for _, body := range env.github.pullRequestCommentWrites(pr.Number) {
		require.NotContains(t, body, "corregidos en", "never corrected without the push")
	}
}

func TestFindings_AFailedAttemptOfTheReviewerPublishesNothing(t *testing.T) {
	t.Parallel()
	dirtyWithFindings := fakeAttempt{edits: map[string]string{"reviewer.txt": "x"}, report: `{"status": "done", "summary": "Sucio.", "findings": [
	  {"axis": "spec", "file": "dirty.go", "summary": "Del Attempt fallido.", "suggestion": "Nada."}
	]}`}

	t.Run("the accepted Attempt publishes only its Findings", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
		env.runtime.script(driver.RoleReviewer, dirtyWithFindings, fakeAttempt{report: findingsReport})

		require.NoError(t, driver.Run(t.Context(), env.opts))

		pr := runPullRequest(t, env)
		comments := env.github.pullRequestComments(pr.Number)
		require.Len(t, comments, 1)
		require.True(t, strings.HasSuffix(comments[0],
			findingsListWith("Agrega el comentario del paquete. (corrección)", "Agrega el test del reintento. (corrección)")), comments[0])
		for _, body := range env.github.pullRequestCommentWrites(pr.Number) {
			require.NotContains(t, body, "dirty.go", "the failed Attempt publishes nothing")
		}
	})

	t.Run("every Attempt fails", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.runtime.script(driver.RoleImplementer, implementationDone)
		env.runtime.script(driver.RoleReviewer, dirtyWithFindings, dirtyWithFindings)

		require.Error(t, driver.Run(t.Context(), env.opts))

		pr := runPullRequest(t, env)
		require.Empty(t, env.github.pullRequestCommentWrites(pr.Number))
	})
}

// pushHumanCommit pushes, on top of the branch of the Run in the remote, a
// commit of the HumanEngineer that adds human.go, and leaves the clone on
// main.
func pushHumanCommit(t *testing.T, env *preflightEnv) {
	t.Helper()
	dir := env.repo.dir
	runGit(t, dir, "fetch", "--quiet", "origin")
	runGit(t, dir, "checkout", "--quiet", "--detach", "origin/"+runBranch)
	env.repo.commitFile(t, "human.go", "package feature\n", "fix: lo corrige el HumanEngineer")
	runGit(t, dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+runBranch)
	runGit(t, dir, "checkout", "--quiet", "main")
}

// stopInTheCorrection runs a Run whose correction round of findingsReport
// stops with an open_question, and answers it as the HumanEngineer.
func stopInTheCorrection(t *testing.T, env *preflightEnv, reviewer fakeAttempt) {
	t.Helper()
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: openQuestionReport})
	env.runtime.script(driver.RoleReviewer, reviewer)
	require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation stops in the correction round")
	answerOpenQuestion(t, env)
}

func TestFindings_AResumeAfterACommitOfTheHumanEngineerRepeatsTheReviewWithItsOwnComment(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	stopInTheCorrection(t, env, fakeAttempt{report: findingsReport})
	pushHumanCommit(t, env)
	rt := freshRuntime(env)
	rt.script(driver.RoleReviewer, fakeAttempt{report: `{"status": "done", "summary": "Uno.", "findings": [
	  {"axis": "spec", "file": "fix.go", "line": 3, "summary": "Falta un caso.", "suggestion": "Agregalo."}
	]}`})
	rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixOneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Len(t, rt.received(driver.RoleReviewer), 1, "the Findings published are of another commit")
	comments := env.github.pullRequestComments(runPullRequest(t, env).Number)
	require.Len(t, comments, 2, "one comment per Resume that reviews")
	require.True(t, strings.HasPrefix(comments[0], findingsMarkerOf("0")))
	require.Contains(t, comments[0], "Estado: sin corregir: el **Run** frenó por `open_question` en review.")
	require.True(t, strings.HasSuffix(comments[0], findingsList), "the comment of the Resume 0 keeps its list")
	require.True(t, strings.HasPrefix(comments[1], findingsMarkerOf("1")))
	require.Contains(t, comments[1], "Estado: corregidos en ")
	require.True(t, strings.HasSuffix(comments[1],
		"### Spec\n\n1. `fix.go:3`: Falta un caso.\n   Sugerencia: Agregalo.\n   Qué se hizo: Agrega el caso. (corrección)\n"), comments[1])
	require.NotContains(t, comments[1], "### Standards", "an axis without Findings has no title")

	want := append(recordedFindings(0), driver.RunFinding{
		Resume: 1, Axis: "spec", File: "fix.go", Line: new(3), Summary: "Falta un caso.",
	})
	require.Equal(t, want, summaryOf(t, env).ReviewFindings, "accumulates between Resumes")
}

func TestFindings_ARunSummaryWithoutThemReadsAsNone(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, gateRed, gateRed, gateRed)
	require.Error(t, driver.Run(t.Context(), env.opts))
	// The Run Summary of a Driver that did not record the Findings.
	legacy := strings.ReplaceAll(runSummaries(env)[0], `"review_findings": [],`, "")
	require.NotContains(t, legacy, "review_findings")
	require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, legacy))
	freshRuntime(env).script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, recordedFindings(1), summaryOf(t, env).ReviewFindings)
	summary := summaryOf(t, env)
	for _, w := range summary.Warnings {
		require.NotContains(t, w, "Run Summary anterior", "reads the previous Run Summary without warnings")
	}
	require.Len(t, summary.Attempts, 7, "accumulates the previous Run Summary")
}

func TestFindings_ThatCannotBePublishedWarnAndTheRunGoesOn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		setup    func(env *preflightEnv)
		reviewer fakeAttempt
		// fix is the Report of the correction; fixReport if empty.
		fix      string
		wantWarn string
		// wantWarnings is how many warnings about the Findings there are: one
		// per write of the comment that fails.
		wantWarnings int
		wantComments []string
	}{
		{
			name:         "GitHub fails",
			setup:        func(env *preflightEnv) { env.github.findingsErr = errors.New("HTTP 502") },
			reviewer:     fakeAttempt{report: findingsReport},
			wantWarn:     "HTTP 502",
			wantWarnings: 2,
		},
		{
			name:         "GitHub creates the comment and fails to update it",
			setup:        func(env *preflightEnv) { env.github.findingsUpdateErr = errors.New("HTTP 502") },
			reviewer:     fakeAttempt{report: findingsReport},
			wantWarn:     "HTTP 502",
			wantWarnings: 1,
			wantComments: []string{findingsCommentWith("corrección pendiente.")},
		},
		{
			name:  "the comment exceeds the limit of GitHub",
			setup: func(*preflightEnv) {},
			reviewer: fakeAttempt{report: `{"status": "done", "summary": "Largo.", "findings": [
			  {"axis": "spec", "file": "a.go", "summary": "` + strings.Repeat("x", 70000) + `", "suggestion": "Acortalo."}
			]}`},
			fix:          fixOneReport,
			wantWarn:     "GitHub acepta hasta 65536",
			wantWarnings: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			tt.setup(env)
			fix := tt.fix
			if fix == "" {
				fix = fixReport
			}
			env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fix})
			env.runtime.script(driver.RoleReviewer, tt.reviewer)

			require.NoError(t, driver.Run(t.Context(), env.opts))

			pr := runPullRequest(t, env)
			require.False(t, pr.Draft, "the pull request is ready anyway")
			require.Equal(t, tt.wantComments, visibleComments(t, env.github.pullRequestComments(pr.Number)))
			warnings := findingsWarnings(t, env)
			require.Len(t, warnings, tt.wantWarnings)
			for _, w := range warnings {
				require.Contains(t, w, "no se pudieron publicar los Findings del Resume 0 en el PR "+pr.URL)
				require.Contains(t, w, tt.wantWarn)
				require.Contains(t, env.out.String(), w, "the warning is also on the log")
			}
			require.NotEmpty(t, summaryOf(t, env).ReviewFindings, "the Run Summary records the Findings anyway")
		})
	}
}

func TestFindings_ARunWithABreakdownPublishesThemOnItsPullRequest(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"), fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	pr := runPullRequest(t, env)
	commit := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "--short", runBranch))
	require.Equal(t, []string{correctedComment(commit)},
		visibleComments(t, env.github.pullRequestComments(pr.Number)))
	require.Equal(t, recordedFindings(0), summaryOf(t, env).ReviewFindings)
}

// correctionBriefs are the Briefs the Implementer received in the correction
// round of rt, after the ones of implementation: skip says how many those are.
func correctionBriefs(rt *fakeRuntime, skip int) []string {
	invs := rt.received(driver.RoleImplementer)[skip:]
	out := make([]string, 0, len(invs))
	for _, inv := range invs {
		out = append(out, inv.Brief)
	}
	return out
}

// TestFindings_AResumeThatStoppedInTheCorrectionCorrectsThePublishedFindings
// stops a Run in the correction round and resumes it: the Resume does not
// invoke the Reviewer, corrects the Findings published on the pull request
// and ends their comment corrected.
func TestFindings_AResumeThatStoppedInTheCorrectionCorrectsThePublishedFindings(t *testing.T) {
	t.Parallel()

	gateExhausted := fakeAttempt{edits: map[string]string{"fail-check": "x"}, report: fixReport}
	tests := []struct {
		name string
		// setup scripts the first invocation, which stops in the correction
		// round after one Attempt of the Implementer that implements.
		setup func(t *testing.T, env *preflightEnv)
		// between is what the HumanEngineer does before the Resume.
		between func(t *testing.T, env *preflightEnv)
	}{
		{
			name: "after an open_question",
			setup: func(_ *testing.T, env *preflightEnv) {
				env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: openQuestionReport})
			},
			between: answerOpenQuestion,
		},
		{
			name: "after an exhausted Gate",
			setup: func(_ *testing.T, env *preflightEnv) {
				env.runtime.script(driver.RoleImplementer, implementationDone, gateExhausted, gateExhausted)
			},
		},
		{
			name: "in a Run with a Breakdown",
			setup: func(t *testing.T, env *preflightEnv) {
				t.Helper()
				writeTickets(t, env, ticketsJSON(ticket("a")))
				env.runtime.script(driver.RoleImplementer, ticketDone("a"), fakeAttempt{edits: fixEdits, report: openQuestionReport})
			},
			between: answerOpenQuestion,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				tt.setup(t, env)
				env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
				require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation stops in the correction round")
				firstCorrection := correctionBriefs(env.runtime, 1)[0]
				if tt.between != nil {
					tt.between(t, env)
				}
				rt := freshRuntime(env)
				rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixReport})

				err := driver.Run(t.Context(), env.opts)

				require.NoError(t, err, "the Resume reaches the pull request ready")
				require.Empty(t, rt.received(driver.RoleReviewer), "the Resume does not invoke the Reviewer")
				briefs := correctionBriefs(rt, 0)
				require.Len(t, briefs, 1, "the Resume corrects")
				require.Equal(t, section(t, firstCorrection, "Falla"), section(t, briefs[0], "Falla"),
					"the correction of the Resume gets the Findings published")

				pr := runPullRequest(t, env)
				require.False(t, pr.Draft)
				require.Equal(t, "fix.go", filesOf(t, env, runBranch), "the review commit carries the corrections")
				require.Equal(t, "done", remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"))
				commit := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "--short", runBranch))
				require.Equal(t, []string{correctedComment(commit)},
					visibleComments(t, env.github.pullRequestComments(pr.Number)),
					"the same comment of the Findings, which ends corrected")

				summary := summaryOf(t, env)
				require.Equal(t, recordedFindings(0), summary.ReviewFindings, "each Finding counts once, in the Resume that produced it")
				require.Equal(t, map[string]int{"standards": 1, "spec": 1}, summary.Findings)
				require.Equal(t, 2, summary.CorrectionRounds, "the correction of the Resume is one more round")
			})
		})
	}
}

// TestFindings_AResumeCorrectsTheFindingsOfTheMostRecentComment leaves two
// comments of Findings on the pull request, each of a review stopped in the
// correction round: the Resume corrects the Findings of the most recent one,
// and leaves the older one as it was.
func TestFindings_AResumeCorrectsTheFindingsOfTheMostRecentComment(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	stopInTheCorrection(t, env, fakeAttempt{report: findingsReport})
	pushHumanCommit(t, env)
	second := freshRuntime(env)
	second.script(driver.RoleReviewer, fakeAttempt{report: `{"status": "done", "summary": "Uno.", "findings": [
	  {"axis": "spec", "file": "fix.go", "line": 3, "summary": "Falta un caso.", "suggestion": "Agregalo."}
	]}`})
	second.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: openQuestionReport})
	require.Error(t, driver.Run(t.Context(), env.opts), "the Resume 1 stops in the correction round too")
	require.Len(t, second.received(driver.RoleReviewer), 1, "the Resume 1 reviews the commit of the HumanEngineer")
	secondCorrection := correctionBriefs(second, 0)[0]
	answerOpenQuestion(t, env)
	pr := runPullRequest(t, env)
	comments := env.github.pullRequestComments(pr.Number)
	require.Len(t, comments, 2)
	older := comments[0]
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixOneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, rt.received(driver.RoleReviewer), "the Resume 2 does not invoke the Reviewer")
	briefs := correctionBriefs(rt, 0)
	require.Len(t, briefs, 1)
	require.Equal(t, section(t, secondCorrection, "Falla"), section(t, briefs[0], "Falla"),
		"the correction gets the Findings of the most recent comment")
	comments = env.github.pullRequestComments(pr.Number)
	require.Len(t, comments, 2, "the Resume 2 creates no comment")
	require.Equal(t, older, comments[0], "the comment of the Resume 0 stays as it was")
	require.True(t, strings.HasPrefix(comments[1], findingsMarkerOf("1")))
	commit := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "--short", runBranch))
	require.Contains(t, comments[1], "Estado: corregidos en "+commit+".")
}

// TestFindings_AResumeWithoutPublishedFindingsToReuseRunsTheReviewer stops a
// Run in the correction round and resumes it without Findings it can read
// back: the Reviewer runs as in a review from scratch.
func TestFindings_AResumeWithoutPublishedFindingsToReuseRunsTheReviewer(t *testing.T) {
	t.Parallel()

	// replaceComment replaces the comment of the Findings of the Resume 0
	// with body.
	replaceComment := func(body string) func(t *testing.T, env *preflightEnv) {
		return func(t *testing.T, env *preflightEnv) {
			t.Helper()
			pr := runPullRequest(t, env)
			require.NoError(t, env.github.UpsertComment(t.Context(), pr.Number, findingsMarkerOf("0"), body))
		}
	}
	stale := findingsCommentWith("sin corregir: el **Run** frenó por `open_question` en review.")
	tests := []struct {
		name string
		// first prepares GitHub before the first invocation.
		first func(env *preflightEnv)
		// between is what happens between the invocations.
		between  func(t *testing.T, env *preflightEnv)
		wantWarn string
	}{
		{
			name:    "the comment could not be published",
			first:   func(env *preflightEnv) { env.github.findingsErr = errors.New("HTTP 502") },
			between: func(_ *testing.T, env *preflightEnv) { env.github.findingsErr = nil },
		},
		{
			name:    "the comment has no hidden block",
			between: replaceComment(stale),
		},
		{
			name: "the hidden block is not JSON",
			between: replaceComment(strings.Replace(stale, "\n",
				"\n"+driver.FindingsDataOpen+`{"commit": "roto`+driver.FindingsDataClose, 1)),
		},
		{
			name:     "GitHub fails reading the comment",
			between:  func(_ *testing.T, env *preflightEnv) { env.github.findingsReadErr = errors.New("HTTP 502") },
			wantWarn: "HTTP 502",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			if tt.first != nil {
				tt.first(env)
			}
			stopInTheCorrection(t, env, fakeAttempt{report: findingsReport})
			tt.between(t, env)
			rt := freshRuntime(env)
			rt.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
			rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixReport})

			require.NoError(t, driver.Run(t.Context(), env.opts))

			require.Len(t, rt.received(driver.RoleReviewer), 1, "the Reviewer runs")
			require.Equal(t, append(recordedFindings(0), recordedFindings(1)...), summaryOf(t, env).ReviewFindings,
				"the Resume records the Findings of its Reviewer")
			if tt.wantWarn != "" {
				require.True(t, slices.ContainsFunc(findingsWarnings(t, env), func(w string) bool {
					return strings.Contains(w, tt.wantWarn)
				}), "warns: %v", findingsWarnings(t, env))
			}
		})
	}
}

// TestFindings_TheHiddenBlockKeepsEveryFindingWhole publishes a Finding whose
// text closes an HTML comment: the hidden block is not cut, and the Resume
// reads the Findings back the same.
func TestFindings_TheHiddenBlockKeepsEveryFindingWhole(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	summary := "Cierra el comentario --> antes de tiempo y abre <!-- otro, con \"comillas\" & más."
	suggestion := strings.Repeat("Sugerencia larga, sin recortes. ", 200) + "Fin -->"
	stopInTheCorrection(t, env, fakeAttempt{report: `{"status": "done", "summary": "Uno.", "findings": [
	  {"axis": "spec", "file": "a.go", "line": 7, "summary": "` + strings.ReplaceAll(summary, `"`, `\"`) + `", "suggestion": "` + suggestion + `"}
	]}`})
	firstCorrection := correctionBriefs(env.runtime, 1)[0]
	comment := env.github.pullRequestComments(runPullRequest(t, env).Number)[0]
	_, block, ok := strings.Cut(comment, driver.FindingsDataOpen)
	require.True(t, ok)
	block, _, ok = strings.Cut(block, driver.FindingsDataClose)
	require.True(t, ok)
	require.NotContains(t, block, "-->", "nothing in the hidden block closes the HTML comment")
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixOneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, rt.received(driver.RoleReviewer))
	briefs := correctionBriefs(rt, 0)
	require.Len(t, briefs, 1)
	require.Equal(t, section(t, firstCorrection, "Falla"), section(t, briefs[0], "Falla"), "the Findings read back the same")
	require.Contains(t, briefs[0], summary)
	require.Contains(t, briefs[0], suggestion)
}
