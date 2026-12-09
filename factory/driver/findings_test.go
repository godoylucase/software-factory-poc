package driver_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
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

// reviewFindingsOf decodes the review_findings of the JSON of the only Run
// Summary.
func reviewFindingsOf(t *testing.T, env *preflightEnv) []map[string]any {
	t.Helper()
	summaries := runSummaries(env)
	require.Len(t, summaries, 1)
	_, rest, ok := strings.Cut(summaries[0], "```json\n")
	require.True(t, ok)
	block, _, ok := strings.Cut(rest, "\n```")
	require.True(t, ok)
	var data struct {
		ReviewFindings []map[string]any `json:"review_findings"`
	}
	require.NoError(t, json.Unmarshal([]byte(block), &data))
	return data.ReviewFindings
}

// findingsWarnings are the warnings of the only Run Summary about the
// Findings.
func findingsWarnings(t *testing.T, env *preflightEnv) []string {
	t.Helper()
	var out []string
	for _, w := range runSummaryJSON(t, env).Warnings {
		if strings.Contains(w, "Findings") {
			out = append(out, w)
		}
	}
	return out
}

// recordedFindings are the review_findings of findingsReport in resume.
func recordedFindings(resume float64) []map[string]any {
	return []map[string]any{
		{"resume": resume, "axis": "standards", "file": "feature.go", "line": float64(1), "summary": "Falta el comentario del paquete."},
		{"resume": resume, "axis": "spec", "file": "feature_test.go", "summary": "El reintento no tiene un test que falle si falta."},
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

	require.Equal(t, []string{findingsCommentWith("corrección pendiente.")}, atCorrection,
		"the pull request has every Finding when the correction starts")
	pr := runPullRequest(t, env)
	require.False(t, pr.Draft)
	commit := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "--short", runBranch))
	require.Equal(t, []string{findingsCommentWith("corregidos en " + commit + ". Corrige los Findings.")},
		env.github.pullRequestComments(pr.Number), "the same comment, updated")
	require.Equal(t, recordedFindings(0), reviewFindingsOf(t, env))
	require.Contains(t, runSummaries(env)[0], "Findings: 1 de Standards y 1 de Spec.", "the readable block does not change")
	require.Empty(t, findingsWarnings(t, env))
}

func TestFindings_WithoutFindingsThereIsNoComment(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, env.github.pullRequestComments(runPullRequest(t, env).Number))
	require.Equal(t, []map[string]any{}, reviewFindingsOf(t, env))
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
	require.Equal(t, findingsCommentWith("sin corregir: el **Run** frenó por `gate` (`make factory-gate`) en review."), comments[0],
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
	require.Equal(t, findingsCommentWith("sin corregir: el **Run** frenó por `error` en review."), comments[0],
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
		require.True(t, strings.HasSuffix(comments[0], findingsList), comments[0])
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

func TestFindings_AResumeThatRepeatsTheReviewAddsItsOwnComment(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: openQuestionReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
	require.Error(t, driver.Run(t.Context(), env.opts))
	answerOpenQuestion(t, env)
	rt := freshRuntime(env)
	rt.script(driver.RoleReviewer, fakeAttempt{report: `{"status": "done", "summary": "Uno.", "findings": [
	  {"axis": "spec", "file": "fix.go", "line": 3, "summary": "Falta un caso.", "suggestion": "Agregalo."}
	]}`})
	rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	comments := env.github.pullRequestComments(runPullRequest(t, env).Number)
	require.Len(t, comments, 2, "one comment per Resume that reviews")
	require.True(t, strings.HasPrefix(comments[0], findingsMarkerOf("0")))
	require.Contains(t, comments[0], "Estado: sin corregir: el **Run** frenó por `open_question` en review.")
	require.True(t, strings.HasSuffix(comments[0], findingsList), "the comment of the Resume 0 keeps its list")
	require.True(t, strings.HasPrefix(comments[1], findingsMarkerOf("1")))
	require.Contains(t, comments[1], "Estado: corregidos en ")
	require.True(t, strings.HasSuffix(comments[1], "### Spec\n\n1. `fix.go:3`: Falta un caso.\n   Sugerencia: Agregalo.\n"), comments[1])
	require.NotContains(t, comments[1], "### Standards", "an axis without Findings has no title")

	want := append(recordedFindings(0), map[string]any{
		"resume": float64(1), "axis": "spec", "file": "fix.go", "line": float64(3), "summary": "Falta un caso.",
	})
	require.Equal(t, want, reviewFindingsOf(t, env), "accumulates between Resumes")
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

	require.Equal(t, recordedFindings(1), reviewFindingsOf(t, env))
	summary := runSummaryJSON(t, env)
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
			wantWarn:     "GitHub acepta hasta 65536",
			wantWarnings: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			tt.setup(env)
			env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
			env.runtime.script(driver.RoleReviewer, tt.reviewer)

			require.NoError(t, driver.Run(t.Context(), env.opts))

			pr := runPullRequest(t, env)
			require.False(t, pr.Draft, "the pull request is ready anyway")
			require.Equal(t, tt.wantComments, env.github.pullRequestComments(pr.Number))
			warnings := findingsWarnings(t, env)
			require.Len(t, warnings, tt.wantWarnings)
			for _, w := range warnings {
				require.Contains(t, w, "no se pudieron publicar los Findings del Resume 0 en el PR "+pr.URL)
				require.Contains(t, w, tt.wantWarn)
				require.Contains(t, env.out.String(), w, "the warning is also on the log")
			}
			require.NotEmpty(t, reviewFindingsOf(t, env), "the Run Summary records the Findings anyway")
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
	require.Equal(t, []string{findingsCommentWith("corregidos en " + commit + ". Corrige los Findings.")},
		env.github.pullRequestComments(pr.Number))
	require.Equal(t, recordedFindings(0), reviewFindingsOf(t, env))
}
