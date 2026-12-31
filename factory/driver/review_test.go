package driver_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// noFindingsReport is a valid done Report of the Reviewer without Findings.
const noFindingsReport = `{"status": "done", "summary": "Sin observaciones.", "findings": []}`

// findingsReport is a valid done Report of the Reviewer with a Finding on
// each axis; the one of the axis spec has no line.
const findingsReport = `{
  "status": "done",
  "summary": "Dos Findings.",
  "findings": [
    {"axis": "standards", "file": "feature.go", "line": 1, "summary": "Falta el comentario del paquete.", "suggestion": "Agregá un comentario de paquete."},
    {"axis": "spec", "file": "feature_test.go", "summary": "El reintento no tiene un test que falle si falta.", "suggestion": "Agregá un test del reintento."}
  ]
}`

// fixReport is a valid done Report of the Implementer of the correction round
// of two Findings, as findingsReport has.
const fixReport = `{
  "status": "done",
  "summary": "Corrige los Findings.",
  "behavior_changes": [{"description": "Run reintenta una vez más"}],
  "autonomous_decisions": [],
  "open_questions": [],
  "findings": [
    {"finding": 1, "action": "Agrega el comentario del paquete.", "kind": "correction"},
    {"finding": 2, "action": "Agrega el test del reintento.", "kind": "correction"}
  ]
}`

// fixOneReport is a valid done Report of the Implementer of the correction
// round of a single Finding.
const fixOneReport = `{
  "status": "done",
  "summary": "Corrige el Finding.",
  "behavior_changes": [],
  "autonomous_decisions": [],
  "open_questions": [],
  "findings": [{"finding": 1, "action": "Agrega el caso.", "kind": "correction"}]
}`

// retryableSubagentsWithoutReport is an error of the runtime of the Reviewer
// that another Attempt might not repeat.
var retryableSubagentsWithoutReport = &driver.RetryableError{Err: errors.New("subagentes sin Report")}

// fixEdits is the work of an Implementer that corrects the Findings.
var fixEdits = map[string]string{"fix.go": "package feature\n"}

// implementationDone is the Attempt of the Implementer that ends the Stage
// of implementation.
var implementationDone = fakeAttempt{edits: featureEdits, report: doneReport}

// prWritten is the record of the Attempt of the PR Writer that writes the
// pull request.
var prWritten = driver.RunAttempt{Stage: driver.StagePR, Attempt: 1, Role: driver.RolePRWriter, Outcome: "ok", Seconds: new(int64(0))}

// reviewedBy returns the record of Attempt n of role in the Stage of review,
// which lasted nothing on the fake clock.
func reviewedBy(role string, n int, outcome driver.Outcome) driver.RunAttempt {
	return driver.RunAttempt{Stage: driver.StageReview, Attempt: n, Role: driver.Role(role), Outcome: outcome, Seconds: new(int64(0))}
}

// failedReview returns the record of Attempt n of role in the Stage of
// review that failed with cause.
func failedReview(role string, n int, cause driver.FailureCause) driver.RunAttempt {
	a := reviewedBy(role, n, "failed")
	a.Cause = cause
	return a
}

// failedReviewGate returns the record of Attempt n of role in the Stage of
// review with the Gate red: the Run Summary names factory-gate.
func failedReviewGate(role string, n int) driver.RunAttempt {
	a := failedReview(role, n, "gate")
	a.Target = "factory-gate"
	return a
}

// remoteLogOf returns the format of the commit ref of the remote.
func remoteLogOf(t *testing.T, env *preflightEnv, ref, format string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, env.repo.remote, "log", "-1", "--format="+format, ref))
}

// filesOf returns the files that the commit ref of the remote changes.
func filesOf(t *testing.T, env *preflightEnv, ref string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, env.repo.remote, "diff-tree", "--no-commit-id", "--name-only", "-r", ref))
}

func TestReview_WithoutFindingsEndsInAnEmptyReviewCommit(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Len(t, env.runtime.received(driver.RoleReviewer), 1, "one Reviewer")
	require.Len(t, env.runtime.received(driver.RoleImplementer), 1, "no correction round")
	require.Empty(t, filesOf(t, env, runBranch), "empty review commit")
	require.Contains(t, remoteLog(t, env, "%B"), "Refs #42")
	require.Equal(t, "42", remoteLog(t, env, "%(trailers:key=Factory-Run,valueonly)"))
	require.Equal(t, "done", remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"))
	require.Equal(t, "feature.go", filesOf(t, env, runBranch+"~1"), "on top of the commit of the Implementer")
	require.Equal(t, mainHead, remoteLogOf(t, env, runBranch+"~1", "%P"))
	require.Empty(t, remoteLogOf(t, env, runBranch+"~1", "%(trailers:key=Factory-Review,valueonly)"),
		"the commit of the Implementer is not the review")

	pr, ok, err := env.github.FindPullRequest(t.Context(), runBranch)
	require.NoError(t, err)
	require.True(t, ok)
	require.False(t, pr.Draft, "the Stage of PR follows the review")

	summary := summaryOf(t, env)
	require.Equal(t, []driver.RunAttempt{attemptWith(1, "ok"), reviewedBy("reviewer", 1, "ok"), prWritten}, summary.Attempts)
	require.Equal(t, map[string]int{"standards": 0, "spec": 0}, summary.Findings)
	require.Equal(t, 0, summary.CorrectionRounds)
}

func TestReview_InvokesTheReviewerWithTheFixedPointAndTheIssue(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RoleReviewer)
	require.Len(t, invs, 1)
	inv := invs[0]
	require.Equal(t, env.runtime.received(driver.RoleImplementer)[0].Worktree, inv.Worktree, "the worktree of the Run")
	require.Equal(t, "claude-opus-5-5", inv.Model)
	require.Equal(t, "high", inv.Effort)
	require.Equal(t, "30m0s", inv.Timeout.String())
	require.Contains(t, string(inv.Schema), "findings")
	require.Contains(t, section(t, inv.Brief, "Punto fijo"), mainHead)
	require.Contains(t, section(t, inv.Brief, "Ticket"), "#42: Algo")
	require.Contains(t, section(t, inv.Brief, "Ticket"), "- Tests externos.", "the issue as the spec")
	require.Contains(t, section(t, inv.Brief, "Falla"), "Ninguna")
	dir := layout(env.repo.dir).AttemptDir(attemptOf(driver.StageReview, driver.RoleReviewer, 42, 1, 0))
	brief, err := os.ReadFile(filepath.Join(dir, workspace.BriefFile)) //nolint:gosec // the test reads the audit it just made
	require.NoError(t, err)
	require.Equal(t, inv.Brief, string(brief), "keeps the audit of the Reviewer")
	report, err := os.ReadFile(filepath.Join(dir, workspace.ReportFile)) //nolint:gosec // the test reads the audit it just made
	require.NoError(t, err)
	require.Equal(t, noFindingsReport, string(report))
}

// gateSection is the section of the Brief of the Reviewer that says the Gate
// is green on the commit it reviews.
const gateSection = "Gate"

func TestReview_TheBriefSaysTheGateIsGreenWhenTheDriverRanItOnTheCommit(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	reviewed := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", runBranch+"~1"))
	gate := section(t, env.runtime.received(driver.RoleReviewer)[0].Brief, gateSection)
	require.Contains(t, gate, "verde")
	require.Contains(t, gate, reviewed, "the commit of the Implementer, on which the Driver ran the Gate")
	require.Contains(t, gate, "factory-gate")
}

func TestReview_TheBriefDoesNotNameTheGateWhenTheDriverDidNotRunItOnTheCommit(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RoleReviewer, reviewerBlocked)
	require.Error(t, driver.Run(t.Context(), env.opts))
	rt := freshRuntime(env)

	// The Resume starts at the review: this invocation never ran the Gate on
	// the commit of the Implementer.
	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := rt.received(driver.RoleReviewer)
	require.Len(t, invs, 1)
	require.NotContains(t, sections(invs[0].Brief), gateSection)
}

func TestReview_TheFixedPointIsTheMergeBaseWithOriginMain(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	// The branch of the Run started from this main, which then moved on.
	forkPoint := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))
	env.repo.pushRunBranch(t, "README.md")
	env.repo.commitFile(t, "later.txt", "x", "chore: main sigue")
	runGit(t, env.repo.dir, "push", "origin", "main")
	newMain := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	fixedPoint := section(t, env.runtime.received(driver.RoleReviewer)[0].Brief, "Punto fijo")
	require.Contains(t, fixedPoint, forkPoint)
	require.NotContains(t, fixedPoint, newMain)
}

func TestReview_FindingsAreCorrectedByTheImplementerInOneRound(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Len(t, env.runtime.received(driver.RoleReviewer), 1, "one round: no review after the corrections")
	invs := env.runtime.received(driver.RoleImplementer)
	require.Len(t, invs, 2)
	failure := section(t, invs[1].Brief, "Falla")
	for _, piece := range []string{
		"`findings`",
		"standards", "`feature.go:1`", "Falta el comentario del paquete.", "Agregá un comentario de paquete.",
		"spec", "`feature_test.go`", "El reintento no tiene un test que falle si falta.", "Agregá un test del reintento.",
	} {
		require.Contains(t, failure, piece)
	}
	require.Equal(t, invs[0].Worktree, invs[1].Worktree)

	require.Equal(t, "fix.go", filesOf(t, env, runBranch), "the review commit carries the corrections")
	require.Contains(t, remoteLog(t, env, "%B"), "Refs #42")
	require.Equal(t, "42", remoteLog(t, env, "%(trailers:key=Factory-Run,valueonly)"))
	require.Equal(t, "done", remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"))
	require.Equal(t, "Run reintenta una vez más", remoteLog(t, env, "%(trailers:key=Behavior-Change,valueonly)"))
	require.Equal(t, "feature.go", filesOf(t, env, runBranch+"~1"))

	summary := summaryOf(t, env)
	require.Equal(t, []driver.RunAttempt{
		attemptWith(1, "ok"), reviewedBy("reviewer", 1, "ok"), reviewedBy("implementer", 1, "ok"), prWritten,
	}, summary.Attempts)
	require.Equal(t, map[string]int{"standards": 1, "spec": 1}, summary.Findings)
	require.Equal(t, 1, summary.CorrectionRounds)
	readable := runSummaries(env)[0]
	require.Contains(t, readable, "Findings: 1 de Standards y 1 de Spec. Rondas de corrección: 1.")
}

// TestReview_Scenarios is the table of scenarios of the Stage of review. Each
// row runs a Direct Run inside a synctest bubble, so a timeout elapses on the
// fake clock.
func TestReview_Scenarios(t *testing.T) {
	t.Parallel()

	dirty := fakeAttempt{edits: map[string]string{"reviewer.txt": "x"}, report: noFindingsReport}
	tests := []struct {
		name string
		// implementer are the Attempts of the Implementer after the one
		// that ends the Stage of implementation.
		implementer []fakeAttempt
		reviewer    []fakeAttempt
		// wantErr are pieces of the exit message; nil means the Run ends
		// with the review commit.
		wantErr []string
		// wantFiles are the files of the review commit.
		wantFiles string
		// wantFailures are pieces of the Falla section of the Brief of each
		// Attempt of the Implementer in the correction round.
		wantFailures [][]string
		// wantReviewerFailures are pieces of the Falla section of the Brief
		// of each Attempt of the Reviewer.
		wantReviewerFailures [][]string
		// wantAttempts are the records of the Stage of review.
		wantAttempts                   []driver.RunAttempt
		wantOpenQuestions, wantBlocked int
		wantLabels                     []string
		wantComment                    string
		wantRounds                     int
	}{
		{
			name:                 "Reviewer that dirties the worktree and then is clean",
			reviewer:             []fakeAttempt{dirty, {report: noFindingsReport}},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`side_effect`", "reviewer.txt", "recreó", previousReport, "Sin observaciones."}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "side_effect"), reviewedBy("reviewer", 2, "ok")},
		},
		{
			name:                 "Reviewer that commits and then is clean",
			reviewer:             []fakeAttempt{{commit: true, report: noFindingsReport}, {report: noFindingsReport}},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`side_effect`", "HEAD"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "side_effect"), reviewedBy("reviewer", 2, "ok")},
		},
		{
			name:                 "Reviewer that dirties the worktree in every Attempt",
			reviewer:             []fakeAttempt{dirty, dirty},
			wantErr:              []string{"Stage review, Attempt 2", "se agotaron los 2 Attempts del Reviewer", "`side_effect`", "Qué hacer", "make factory ISSUE=42"},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`side_effect`"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "side_effect"), failedReview("reviewer", 2, "side_effect")},
		},
		{
			name: "Report of the Reviewer out of schema and then done",
			reviewer: []fakeAttempt{
				{report: `{"status": "done", "summary": "x", "findings": [{"axis": "spec", "file": "a.go", "summary": "s", "suggestion": "s", "severity": "high"}]}`},
				{report: noFindingsReport},
			},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`schema`", previousReport, `"severity": "high"`}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "schema"), reviewedBy("reviewer", 2, "ok")},
		},
		{
			name: "Finding with an axis other than standards or spec",
			reviewer: []fakeAttempt{
				{report: `{"status": "done", "summary": "x", "findings": [{"axis": "performance", "file": "a.go", "summary": "s", "suggestion": "s"}]}`},
				{report: `{"status": "done", "summary": "x", "findings": [{"axis": "spec", "file": "a.go", "summary": "s"}]}`},
			},
			wantErr:              []string{"Stage review, Attempt 2", "se agotaron", "`schema`"},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`schema`"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "schema"), failedReview("reviewer", 2, "schema")},
		},
		{
			name:                 "error of the runtime of the Reviewer and then done",
			reviewer:             []fakeAttempt{{err: &driver.RetryableError{Err: errors.New("claude terminó con error (error_during_execution)")}}, {report: noFindingsReport}},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`runtime`", "error_during_execution"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "runtime"), reviewedBy("reviewer", 2, "ok")},
		},
		{
			name:                 "error of the runtime of the Reviewer in every Attempt",
			reviewer:             []fakeAttempt{{err: retryableSubagentsWithoutReport}, {err: retryableSubagentsWithoutReport}},
			wantErr:              []string{"Stage review, Attempt 2", "se agotaron los 2 Attempts del Reviewer", "`runtime`", "subagentes sin Report", "Qué hacer"},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`runtime`"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "runtime"), failedReview("reviewer", 2, "runtime")},
		},
		{
			name:                 "failure of the runtime of the Reviewer that every Attempt would repeat",
			reviewer:             []fakeAttempt{{err: errors.New("claude (reviewer): exit status 1: Error: model not found")}, {report: noFindingsReport}},
			wantErr:              []string{"Stage review, Attempt 1", "`runtime`", "model not found", "config del Driver", "Qué hacer"},
			wantReviewerFailures: [][]string{{"Ninguna"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "runtime")},
		},
		{
			name:                 "timeout of the Reviewer and then done",
			reviewer:             []fakeAttempt{{timeout: true}, {report: noFindingsReport}},
			wantReviewerFailures: [][]string{{"Ninguna"}, {"`timeout`", "30m0s"}},
			wantAttempts:         []driver.RunAttempt{failedReview("reviewer", 1, "timeout"), reviewedBy("reviewer", 2, "ok")},
		},
		{
			name:                 "Reviewer blocked",
			reviewer:             []fakeAttempt{{report: `{"status": "blocked", "summary": "x", "blocked_reason": "no corre code-review", "findings": []}`}},
			wantErr:              []string{"Stage review, Attempt 1", "el Reviewer devolvió `blocked`", "no corre code-review", "Qué hacer"},
			wantReviewerFailures: [][]string{{"Ninguna"}},
			wantAttempts:         []driver.RunAttempt{reviewedBy("reviewer", 1, "blocked")},
			wantBlocked:          1,
		},
		{
			name:                 "Gate red in the correction round and then green",
			reviewer:             []fakeAttempt{{report: findingsReport}},
			implementer:          []fakeAttempt{{edits: map[string]string{"fix.go": "package feature\n", "fail-check": "x"}, report: fixReport}, {removals: []string{"fail-check"}, report: fixReport}},
			wantFiles:            "fix.go",
			wantReviewerFailures: [][]string{{"Ninguna"}},
			wantFailures: [][]string{
				{"`findings`", "Falta el comentario del paquete."},
				{"`findings`", "Falta el comentario del paquete.", "`gate`", "make factory-gate", "check: algo salió mal", `"summary": "Corrige los Findings."`},
			},
			wantAttempts: []driver.RunAttempt{
				reviewedBy("reviewer", 1, "ok"),
				failedReviewGate("implementer", 1),
				reviewedBy("implementer", 2, "ok"),
			},
			wantRounds: 1,
		},
		{
			name:                 "Gate exhausted in the correction round",
			reviewer:             []fakeAttempt{{report: findingsReport}},
			implementer:          []fakeAttempt{{edits: map[string]string{"fail-check": "x"}, report: fixReport}, {report: fixReport}},
			wantErr:              []string{"Stage review, Attempt 2", "se agotaron los 2 Attempts del Implementer", "`gate`", "make factory-gate", "Qué hacer"},
			wantReviewerFailures: [][]string{{"Ninguna"}},
			wantFailures:         [][]string{{"`findings`"}, {"`findings`", "`gate`"}},
			wantAttempts: []driver.RunAttempt{
				reviewedBy("reviewer", 1, "ok"),
				failedReviewGate("implementer", 1),
				failedReviewGate("implementer", 2),
			},
			wantRounds: 1,
		},
		{
			name:                 "open_question in the correction round",
			reviewer:             []fakeAttempt{{report: findingsReport}},
			implementer:          []fakeAttempt{{edits: fixEdits, report: openQuestionReport}},
			wantErr:              []string{"Stage review, Attempt 1", "`open_question`", "Qué hacer", "needs-info", "ready-for-agent", "make factory ISSUE=42"},
			wantReviewerFailures: [][]string{{"Ninguna"}},
			wantFailures:         [][]string{{"`findings`"}},
			wantAttempts:         []driver.RunAttempt{reviewedBy("reviewer", 1, "ok"), reviewedBy("implementer", 1, "open_question")},
			wantOpenQuestions:    1,
			wantLabels:           []string{"needs-info"},
			wantComment:          "¿Qué devuelve Run sin issue?",
			wantRounds:           1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				env.runtime.script(driver.RoleImplementer, append([]fakeAttempt{implementationDone}, tt.implementer...)...)
				env.runtime.script(driver.RoleReviewer, tt.reviewer...)

				err := driver.Run(t.Context(), env.opts)

				reviewers := env.runtime.received(driver.RoleReviewer)
				require.Len(t, reviewers, len(tt.wantReviewerFailures), "Attempts of the Reviewer")
				for k, want := range tt.wantReviewerFailures {
					for _, piece := range want {
						require.Contains(t, section(t, reviewers[k].Brief, "Falla"), piece, "Brief of the Reviewer in Attempt %d", k+1)
					}
				}
				fixes := env.runtime.received(driver.RoleImplementer)[1:]
				require.Len(t, fixes, len(tt.wantFailures), "Attempts of the Implementer in the correction round")
				for k, want := range tt.wantFailures {
					for _, piece := range want {
						require.Contains(t, section(t, fixes[k].Brief, "Falla"), piece, "Brief of the correction in Attempt %d", k+1)
					}
				}

				summary := summaryOf(t, env)
				wantAttempts := append([]driver.RunAttempt{attemptWith(1, "ok")}, tt.wantAttempts...)
				if tt.wantErr == nil {
					wantAttempts = append(wantAttempts, prWritten)
				}
				require.Equal(t, wantAttempts, summary.Attempts)
				require.Equal(t, tt.wantOpenQuestions, summary.OpenQuestions)
				require.Equal(t, tt.wantBlocked, summary.Blocked)
				require.Equal(t, tt.wantRounds, summary.CorrectionRounds)

				issue, ierr := env.github.Issue(t.Context(), issueNumber)
				require.NoError(t, ierr)
				wantLabels := tt.wantLabels
				if wantLabels == nil {
					wantLabels = []string{"ready-for-agent"}
				}
				require.Equal(t, wantLabels, issue.Labels)
				var others []string
				for _, c := range env.github.comments() {
					if !strings.Contains(c, summaryMarker) {
						others = append(others, c)
					}
				}
				if tt.wantComment == "" {
					require.Empty(t, others)
				} else {
					require.Len(t, others, 1)
					require.Contains(t, others[0], tt.wantComment)
				}
				pr, ok, prErr := env.github.FindPullRequest(t.Context(), runBranch)
				require.NoError(t, prErr)
				require.True(t, ok)
				require.Equal(t, tt.wantErr != nil, pr.Draft, "the pull request stays in draft only if the Run stops")

				if tt.wantErr == nil {
					require.NoError(t, err)
					require.Equal(t, "done", remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"))
					require.Equal(t, tt.wantFiles, filesOf(t, env, runBranch))
					require.Equal(t, "feature.go", filesOf(t, env, runBranch+"~1"))
					require.Equal(t, "Driver", remoteLog(t, env, "%an"))
					return
				}
				require.Error(t, err)
				for _, piece := range tt.wantErr {
					require.ErrorContains(t, err, piece)
				}
				require.Equal(t, "feature.go", filesOf(t, env, runBranch), "nothing of the round reached the branch")
				require.Empty(t, remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"))
				require.Equal(t, 1, strings.Count(runGit(t, env.repo.dir, "log", "--all", "--format=%an"), "Driver"),
					"the Driver committed nothing of the round, not even locally")
			})
		})
	}
}

// reviewModeSection is the section of the Brief of the Reviewer that says the
// mode of the review and the size of the diff.
const reviewModeSection = "Modo de review"

// The modes of the review, as the Brief of the Reviewer names them.
const (
	singleAgentMode = "`un agente`"
	twoAxesMode     = "`dos ejes`"
)

// setSingleAgentMaxLines rewrites the config of env with maxLines as
// review.single_agent_max_lines.
func (env *preflightEnv) setSingleAgentMaxLines(t *testing.T, maxLines int) {
	t.Helper()
	env.opts.ConfigPath = writeConfig(t, configWith(env.runtimeExe,
		serialImplementers+fmt.Sprintf(`"review": {"single_agent_max_lines": %d}, `, maxLines)))
}

// requireReviewMode checks that the section «Modo de review» of brief says
// mode, with lines changed lines in files files.
func requireReviewMode(t *testing.T, brief, mode string, lines, files int) {
	t.Helper()
	got := section(t, brief, reviewModeSection)
	other := twoAxesMode
	if mode == twoAxesMode {
		other = singleAgentMode
	}
	require.Contains(t, got, "Modo: "+mode)
	require.NotContains(t, got, other)
	require.Contains(t, got, fmt.Sprintf("Líneas cambiadas desde el punto fijo: %d ", lines))
	require.Contains(t, got, fmt.Sprintf("Archivos del diff: %d.", files))
}

func TestReview_TheBriefSaysTheModeAndTheSizeOfTheDiff(t *testing.T) {
	t.Parallel()

	threeLines := "package feature\n\nfunc A() {}\n"
	tests := []struct {
		name string
		// maxLines is review.single_agent_max_lines; nil leaves review out
		// of the config.
		maxLines  *int
		edits     map[string]string
		wantMode  string
		wantLines int
		wantFiles int
	}{
		{
			name:      "below the default threshold",
			edits:     featureEdits,
			wantMode:  singleAgentMode,
			wantLines: 1, wantFiles: 1,
		},
		{
			name:      "above the threshold",
			maxLines:  new(2),
			edits:     map[string]string{"feature.go": threeLines},
			wantMode:  twoAxesMode,
			wantLines: 3, wantFiles: 1,
		},
		{
			name:      "exactly at the threshold",
			maxLines:  new(3),
			edits:     map[string]string{"feature.go": threeLines},
			wantMode:  singleAgentMode,
			wantLines: 3, wantFiles: 1,
		},
		{
			name:      "threshold zero, always two axes",
			maxLines:  new(0),
			edits:     featureEdits,
			wantMode:  twoAxesMode,
			wantLines: 1, wantFiles: 1,
		},
		{
			name:      "a binary file adds no lines",
			maxLines:  new(1),
			edits:     map[string]string{"feature.go": "package feature\n", "logo.bin": "\x00\x01\x02\x00\n\x00\n\x00\n"},
			wantMode:  singleAgentMode,
			wantLines: 1, wantFiles: 2,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			if tt.maxLines != nil {
				env.setSingleAgentMaxLines(t, *tt.maxLines)
			}
			env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: tt.edits, report: doneReport})

			require.NoError(t, driver.Run(t.Context(), env.opts))

			invs := env.runtime.received(driver.RoleReviewer)
			require.Len(t, invs, 1)
			requireReviewMode(t, invs[0].Brief, tt.wantMode, tt.wantLines, tt.wantFiles)
		})
	}
}

// A Resume that invokes the Reviewer again counts the lines from the fixed
// point again: the commit of the HumanEngineer takes the diff above the
// threshold, so the review of the Resume has two axes.
func TestReview_AResumeThatInvokesTheReviewerAgainRecomputesTheMode(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.setSingleAgentMaxLines(t, 1)
	stopInTheCorrection(t, env, fakeAttempt{report: findingsReport})
	first := env.runtime.received(driver.RoleReviewer)
	require.Len(t, first, 1)
	requireReviewMode(t, first[0].Brief, singleAgentMode, 1, 1)
	pushHumanCommit(t, env)
	rt := freshRuntime(env)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	resumed := rt.received(driver.RoleReviewer)
	require.Len(t, resumed, 1, "the Resume reviews the commit of the HumanEngineer")
	requireReviewMode(t, resumed[0].Brief, twoAxesMode, 2, 2)
}

// reviewerBrief runs a happy Direct Run and returns the Brief of the first
// review round.
func reviewerBrief(t *testing.T) string {
	t.Helper()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RoleReviewer)
	require.Len(t, invs, 1)
	return invs[0].Brief
}

func TestBrief_PromptOfTheReviewer(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")

	require.Contains(t, role, "**Reviewer**")
	agents := strings.Index(role, "`AGENTS.md`")
	require.GreaterOrEqual(t, agents, 0, "names AGENTS.md")
	require.Less(t, agents, strings.Index(role, "`mattpocock-skills:code-review`"), "names AGENTS.md before the skill")
	require.Contains(t, role, "punto fijo")
	require.Contains(t, role, "issue como spec")
	require.Contains(t, role, "un test que falle si ese comportamiento falta", "every behavior of the spec has a test")
	require.Contains(t, role, "test que pasaría con una implementación vacía no cuenta", "every behavior of the spec has a test")
	require.NotContains(t, role, "ambigüedad del spec", "the rule of the Spec axis is the one of the Autonomy Policy")
	require.Contains(t, role, "No editás código")
	for _, forbidden := range []string{"git commit", "git checkout", "git push", "gh", "etiquetas"} {
		require.Contains(t, role, forbidden, "lists the forbidden side effect %s", forbidden)
	}
}

// The Reviewer does not edit, so its prompt says the shape of the commands
// without the sentence about editing.
func TestBrief_PromptOfTheReviewer_SaysTheShapeOfTheCommandsAndToNameOnlyTheSeenOnes(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")

	require.Equal(t, 1, strings.Count(role, readOnlyCommandShape), "says the shape of the commands once")
	require.NotContains(t, role, "Para editar usás Edit y Write.", "the Reviewer does not edit")
	_, report, ok := strings.Cut(role, "\n## Report\n")
	require.True(t, ok, "has a section Report")
	require.Contains(t, report, seenCommandsOnly, "the Report names only the commands whose result was seen")
}

// The Reviewer does not run make: the Driver runs the Gate before the review.
func TestBrief_PromptOfTheReviewer_DoesNotOfferMake(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")

	require.NotContains(t, role, "`make <target>`", "make is not a command it may run")
	require.NotContains(t, role, "correr `make` y", "make is not allowed")
	require.NotContains(t, modeRule(t, role, twoAxesMode), "**Gate**", "in two axes the main agent does not run the Gate")
	require.Contains(t, role, "No corrés `make`, ni vos ni tus subagentes")
	require.Contains(t, role, "los comandos de calidad de `AGENTS.md` no te tocan")
	require.Contains(t, role, "Si el **Brief** trae la sección «Gate», el **Gate** dio verde sobre el commit que revisás; "+
		"si no la trae, no afirmes nada sobre el **Gate**.")
	require.Contains(t, role, "Una sospecha que solo se confirmaría corriendo un test va como **Finding** si el código la sostiene, "+
		"y su `summary` dice que el test no se corrió.")
}

// The Reviewer closes the review only after going through every decision of
// the spec, so that none is left unmarked.
func TestBrief_PromptOfTheReviewer_GoesThroughEveryImplementationDecision(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")

	require.Contains(t, specRules(t, role), "Recorré cada Implementation Decision del issue padre y de cada ticket, una por una: "+
		"cada una termina cubierta en el código o como un **Finding**.", "a rule of the axis Spec")
}

// specRules returns the subsection of the rules of the axis Spec of role, the
// prompt of the Reviewer.
func specRules(t *testing.T, role string) string {
	t.Helper()
	_, rules, ok := strings.Cut(role, "\n### Reglas del eje Spec\n")
	require.True(t, ok, "has a subsection with the rules of the axis Spec")
	rules, _, ok = strings.Cut(rules, "\n## ")
	require.True(t, ok, "the rules of the axis Spec are followed by another section")
	return rules
}

// modeRule returns the rule of role, the prompt of the Reviewer, for mode.
func modeRule(t *testing.T, role, mode string) string {
	t.Helper()
	_, rule, ok := strings.Cut(role, "\n- **Modo "+mode+"**:")
	require.True(t, ok, "has a rule for the mode %s", mode)
	rule, _, _ = strings.Cut(rule, "\n- ")
	return rule
}

// In two axes the Reviewer only orchestrates, and the walk through the
// Implementation Decisions belongs to the axis Spec.
func TestBrief_PromptOfTheReviewer_InTwoAxesTheMainAgentDoesNotReadCode(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")
	rule := modeRule(t, role, twoAxesMode)

	require.Contains(t, rule, "no leés código ni estándares", "the main agent does not read code")
	require.Contains(t, rule, "solo orquestás")
	require.Contains(t, rule, "pasale al subagente del eje Spec las «Reglas del eje Spec»",
		"the walk through the Implementation Decisions goes to the axis Spec")
	require.Contains(t, specRules(t, role), "Recorré cada Implementation Decision")
	_, before, ok := strings.Cut(role, "\n## Antes de revisar\n")
	require.True(t, ok)
	before, _, _ = strings.Cut(before, "\n## ")
	require.Contains(t, before, "En modo "+twoAxesMode+" no leas los context pointers: los leen los subagentes de cada eje.",
		"the main agent does not read the context pointers in two axes")
}

// In a single agent the Reviewer replaces the subagents of the skill with two
// passes of its own.
func TestBrief_PromptOfTheReviewer_InASingleAgentReplacesStep4WithTwoPasses(t *testing.T) {
	t.Parallel()

	rule := modeRule(t, section(t, reviewerBrief(t), "Role"), singleAgentMode)

	require.Contains(t, rule, "smell baseline")
	require.Contains(t, rule, "reemplazá su paso 4 (los subagentes en paralelo) por dos pasadas propias")
	require.Contains(t, rule, "sin subagentes")
	standards := strings.Index(rule, "primero Standards")
	require.GreaterOrEqual(t, standards, 0, "Standards first")
	require.Less(t, standards, strings.Index(rule, "después Spec"), "then Spec")
	require.Contains(t, rule, "`axis`", "every Finding keeps its axis")
}

// The Brief already says the size of the diff, so nobody runs the whole diff
// just to see that it is not empty.
func TestBrief_PromptOfTheReviewer_DoesNotRunTheWholeDiffToSeeItIsNotEmpty(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")

	require.Contains(t, role, "En ningún modo corras `git diff` entero solo para confirmar que no está vacío: "+
		"la sección «Modo de review» ya trae su tamaño.")
}

// The answers of the HumanEngineer are part of the spec, and the subagent of
// the axis Spec only knows what the Reviewer passes to it.
func TestBrief_PromptOfTheReviewer_TakesTheAnswersAsPartOfTheSpec(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")

	require.Contains(t, role, "el issue como spec, junto con las secciones «Acuerdos del triage» y «Preguntas y respuestas» si el **Brief** las trae")
	require.Contains(t, role, "pasásela completa al subagente del eje Spec", "the subagent does not see the Brief")
	require.Contains(t, role, "una respuesta prevalece sobre el cuerpo del issue")
	require.Contains(t, role, "Recorré del mismo modo cada respuesta de la sección «Preguntas y respuestas»")
}

// The Reviewer waits for the subagents of its skill and delivers a single
// Report: a turn after a subagent in the background ended in a partial Report
// or in prose.
func TestBrief_PromptOfTheReviewer_WaitsForItsSubagentsAndDeliversASingleReport(t *testing.T) {
	t.Parallel()

	role := section(t, reviewerBrief(t), "Role")
	_, howTo, ok := strings.Cut(role, "\n## Cómo revisar\n")
	require.True(t, ok, "has a section Cómo revisar")
	howTo, _, ok = strings.Cut(howTo, "\n## ")
	require.True(t, ok, "Cómo revisar is followed by another section")

	require.Contains(t, howTo, "Lanzá los subagentes en primer plano y esperá su resultado", "waits for its subagents")
	require.Contains(t, howTo, "No uses `ScheduleWakeup` ni lances subagentes en segundo plano",
		"forbids ScheduleWakeup and subagents in the background")
	require.Contains(t, howTo, "un solo **Report**, con todos los **Findings**, una sola vez",
		"delivers a single Report at the end")
}
