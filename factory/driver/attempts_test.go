package driver_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// gateRedEdits is the work of an Implementer that leaves the Gate red on its
// second target.
var gateRedEdits = map[string]string{"feature.go": "package feature\n", "fail-test-integration": "x"}

// gateRed is an Attempt that is done with the Gate red.
var gateRed = fakeAttempt{edits: gateRedEdits, report: doneReport}

// fixGateRed is the Attempt that fixes gateRed.
var fixGateRed = fakeAttempt{removals: []string{"fail-test-integration"}, report: doneReport}

// outOfSchema is an Attempt whose Report does not fulfil the schema.
var outOfSchema = fakeAttempt{edits: featureEdits, report: `{"status": "done"}`}

// sideEffectCommit is an Attempt that commits its own work.
var sideEffectCommit = fakeAttempt{edits: map[string]string{"agent.go": "package agent\n"}, commit: true, report: doneReport}

// retryableRuntimeError is an Attempt whose runtime fails without returning
// the Report, with an error that is not a timeout and that another Attempt
// might not repeat.
var retryableRuntimeError = fakeAttempt{
	edits: featureEdits,
	err:   &driver.RetryableError{Err: errors.New("claude terminó con error (error_max_turns)")},
}

// stoppingRuntimeError is an Attempt whose runtime fails without returning
// the Report, with an error that every Attempt would repeat, and that still
// reports its tokens.
var stoppingRuntimeError = fakeAttempt{
	edits:  featureEdits,
	err:    errors.New("claude (implementer): exit status 1: Error: --json-schema is not a valid JSON Schema"),
	tokens: cachedTokens(1, 3, 7, 4),
}

// previousReport heads the Report of the previous Attempt in the Falla
// section of a Brief.
const previousReport = "Report del Attempt anterior"

// otherEdits is the work of an Implementer, different from featureEdits.
var otherEdits = map[string]string{"other.go": "package other\n"}

const blockedReport = `{
  "status": "blocked", "summary": "No puedo avanzar.", "blocked_reason": "make check no encuentra golangci-lint",
  "behavior_changes": [], "autonomous_decisions": [], "open_questions": []
}`

const openQuestionReport = `{
  "status": "open_question", "summary": "Falta un dato.", "behavior_changes": [], "autonomous_decisions": [],
  "open_questions": [{"question": "¿Qué devuelve Run sin issue?", "context": "El spec no lo dice.",
    "recommendation": "Un error que nombre el issue.", "reason": "doubt"}]
}`

// gateFailure is what the Falla section of a Brief says after a red Gate on
// test-integration in Attempt attempt.
func gateFailure(attempt int) []string {
	return []string{
		"`gate`",
		"make factory-gate",
		"test-integration: algo salió mal",
		filepath.Join(layout("").GateDir(implementation(attempt, 0)), "factory-gate.log"),
		`"summary": "Agrega feature.go con su test."`,
	}
}

// failedAttempt is the record of a failed Attempt of the Implementer, which
// lasted nothing on the fake clock.
func failedAttempt(n int, cause driver.FailureCause) driver.RunAttempt {
	return driver.RunAttempt{Stage: driver.StageImplementation, Attempt: n, Role: driver.RoleImplementer, Outcome: "failed", Cause: cause, Seconds: new(int64(0))}
}

// failedGate is the record of an Attempt of the Implementer with the Gate red
// on test-integration: the Run Summary names factory-gate.
func failedGate(n int) driver.RunAttempt {
	a := failedAttempt(n, "gate")
	a.Target = "factory-gate"
	return a
}

// attemptWith is the record of an Attempt of the Implementer with outcome,
// which lasted nothing on the fake clock.
func attemptWith(n int, outcome driver.Outcome) driver.RunAttempt {
	return driver.RunAttempt{Stage: driver.StageImplementation, Attempt: n, Role: driver.RoleImplementer, Outcome: outcome, Seconds: new(int64(0))}
}

// TestRun_AttemptsOfTheImplementer is the table of scenarios of the Attempts
// of the Implementer. Each row runs a Direct Run inside a synctest bubble, so
// a timeout of the Implementer elapses on the fake clock.
func TestRun_AttemptsOfTheImplementer(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		attempts []fakeAttempt
		// withPR starts the Run on a branch already pushed with its draft
		// pull request, as a Resume does.
		withPR bool
		// wantErr are pieces of the exit message; nil means the Run reaches
		// the pull request ready.
		wantErr []string
		// wantFiles are the files of the commit of the Implementer.
		wantFiles string
		// wantFailures are pieces of the Falla section of the Brief of each
		// Attempt, from the first; their count is the count of Attempts.
		wantFailures [][]string
		wantAttempts []driver.RunAttempt
		// wantOpenQuestions and wantBlocked are the counts of the Run Summary.
		wantOpenQuestions, wantBlocked int
		wantLabels                     []string
		// wantComment is a piece of a comment on the issue other than the
		// Run Summary; empty means there is none.
		wantComment string
		// wantInWorktree is a file the worktree of the Run keeps for audit.
		wantInWorktree string
		// noReport says that the second Attempt gets no previous Report,
		// because the first one returned none.
		noReport bool
	}{
		{
			name:         "Gate red and then green",
			attempts:     []fakeAttempt{gateRed, fixGateRed},
			wantFiles:    "feature.go",
			wantFailures: [][]string{{"Ninguna"}, gateFailure(1)},
			wantAttempts: []driver.RunAttempt{failedGate(1), attemptWith(2, "ok")},
		},
		{
			name:           "Gate exhausted",
			attempts:       []fakeAttempt{gateRed, gateRed, gateRed},
			withPR:         true,
			wantErr:        []string{"Stage implementation, Attempt 3", "se agotaron los 3 Attempts", "`gate`", "make factory-gate", "Qué hacer", "make factory ISSUE=42"},
			wantFailures:   [][]string{{"Ninguna"}, gateFailure(1), gateFailure(2)},
			wantAttempts:   []driver.RunAttempt{failedGate(1), failedGate(2), failedGate(3)},
			wantInWorktree: "fail-test-integration",
		},
		{
			name:         "Report out of schema and then done",
			attempts:     []fakeAttempt{outOfSchema, {edits: featureEdits, report: doneReport}},
			wantFiles:    "feature.go",
			wantFailures: [][]string{{"Ninguna"}, {"`schema`", previousReport, `{"status": "done"}`}},
			wantAttempts: []driver.RunAttempt{failedAttempt(1, "schema"), attemptWith(2, "ok")},
		},
		{
			name: "Report out of schema in the last Attempt",
			attempts: []fakeAttempt{
				{edits: featureEdits, report: "listo, terminé"}, outOfSchema, outOfSchema,
			},
			wantErr:        []string{"Stage implementation, Attempt 3", "se agotaron", "`schema`", "Qué hacer"},
			wantFailures:   [][]string{{"Ninguna"}, {"`schema`"}, {"`schema`"}},
			wantAttempts:   []driver.RunAttempt{failedAttempt(1, "schema"), failedAttempt(2, "schema"), failedAttempt(3, "schema")},
			wantInWorktree: "feature.go",
		},
		{
			name:         "error of the runtime and then done",
			attempts:     []fakeAttempt{retryableRuntimeError, {report: doneReport}},
			wantFiles:    "feature.go",
			wantFailures: [][]string{{"Ninguna"}, {"`runtime`", "error_max_turns"}},
			wantAttempts: []driver.RunAttempt{failedAttempt(1, "runtime"), attemptWith(2, "ok")},
		},
		{
			name:           "error of the runtime in the last Attempt",
			attempts:       []fakeAttempt{retryableRuntimeError, retryableRuntimeError, retryableRuntimeError},
			wantErr:        []string{"Stage implementation, Attempt 3", "se agotaron", "`runtime`", "error_max_turns", "Qué hacer"},
			wantFailures:   [][]string{{"Ninguna"}, {"`runtime`"}, {"`runtime`"}},
			wantAttempts:   []driver.RunAttempt{failedAttempt(1, "runtime"), failedAttempt(2, "runtime"), failedAttempt(3, "runtime")},
			wantInWorktree: "feature.go",
		},
		{
			name:           "failure of the runtime that every Attempt would repeat",
			attempts:       []fakeAttempt{stoppingRuntimeError, {report: doneReport}},
			wantErr:        []string{"Stage implementation, Attempt 1", "`runtime`", "--json-schema is not a valid JSON Schema", "config del Driver", "adapter", "Qué hacer", "make factory ISSUE=42"},
			wantFailures:   [][]string{{"Ninguna"}},
			wantAttempts:   []driver.RunAttempt{failedAttempt(1, "runtime")},
			wantInWorktree: "feature.go",
		},
		{
			name:         "timeout and then done",
			attempts:     []fakeAttempt{{edits: featureEdits, timeout: true}, {report: doneReport}},
			wantFiles:    "feature.go",
			wantFailures: [][]string{{"Ninguna"}, {"`timeout`", "45m0s"}},
			noReport:     true,
			wantAttempts: []driver.RunAttempt{failedAttempt(1, "timeout"), attemptWith(2, "ok")},
		},
		{
			name:         "timeout in the last Attempt",
			attempts:     []fakeAttempt{{timeout: true}, {timeout: true}, {timeout: true}},
			wantErr:      []string{"Stage implementation, Attempt 3", "se agotaron", "`timeout`", "45m0s", "Qué hacer"},
			wantFailures: [][]string{{"Ninguna"}, {"`timeout`"}, {"`timeout`"}},
			wantAttempts: []driver.RunAttempt{failedAttempt(1, "timeout"), failedAttempt(2, "timeout"), failedAttempt(3, "timeout")},
		},
		{
			name:         "commit of the agent and then done from a recreated worktree",
			attempts:     []fakeAttempt{sideEffectCommit, {edits: otherEdits, report: doneReport}},
			wantFiles:    "other.go",
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`", "HEAD", "recreó", previousReport, `"summary": "Agrega feature.go con su test."`}},
			wantAttempts: []driver.RunAttempt{failedAttempt(1, "side_effect"), attemptWith(2, "ok")},
		},
		{
			name: "checkout of the agent and then done from a recreated worktree",
			attempts: []fakeAttempt{
				{edits: map[string]string{"agent.go": "package agent\n"}, checkout: "agente", report: doneReport},
				{edits: otherEdits, report: doneReport},
			},
			wantFiles:    "other.go",
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`", "la rama", "recreó"}},
			wantAttempts: []driver.RunAttempt{failedAttempt(1, "side_effect"), attemptWith(2, "ok")},
		},
		{
			name:           "side effect in the last Attempt",
			attempts:       []fakeAttempt{sideEffectCommit, sideEffectCommit, sideEffectCommit},
			wantErr:        []string{"Stage implementation, Attempt 3", "se agotaron", "`side_effect`", "Qué hacer"},
			wantFailures:   [][]string{{"Ninguna"}, {"`side_effect`"}, {"`side_effect`"}},
			wantAttempts:   []driver.RunAttempt{failedAttempt(1, "side_effect"), failedAttempt(2, "side_effect"), failedAttempt(3, "side_effect")},
			wantInWorktree: "agent.go",
		},
		{
			name:           "blocked",
			attempts:       []fakeAttempt{{edits: featureEdits, report: blockedReport}},
			wantErr:        []string{"Stage implementation, Attempt 1", "`blocked`", "make check no encuentra golangci-lint", "Qué hacer", "make factory ISSUE=42"},
			wantFailures:   [][]string{{"Ninguna"}},
			wantAttempts:   []driver.RunAttempt{attemptWith(1, "blocked")},
			wantBlocked:    1,
			wantInWorktree: "feature.go",
		},
		{
			name:              "open_question",
			attempts:          []fakeAttempt{gateRed, {edits: featureEdits, report: openQuestionReport}},
			withPR:            true,
			wantErr:           []string{"Stage implementation, Attempt 2", "`open_question`", "Qué hacer", "needs-info", "ready-for-agent", "make factory ISSUE=42"},
			wantFailures:      [][]string{{"Ninguna"}, gateFailure(1)},
			wantAttempts:      []driver.RunAttempt{failedGate(1), attemptWith(2, "open_question")},
			wantOpenQuestions: 1,
			wantLabels:        []string{"needs-info"},
			wantComment:       "¿Qué devuelve Run sin issue?",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				env.runtime.script(driver.RoleImplementer, tt.attempts...)
				if tt.withPR {
					env.repo.pushRunBranch(t, "README.md")
					_, err := env.github.CreateDraftPullRequest(t.Context(), driver.NewPullRequest{Branch: runBranch, Base: "main"})
					require.NoError(t, err)
				}
				remoteBefore := map[string]string{}
				for _, b := range branches(t, env.repo.remote) {
					remoteBefore[b] = strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", b))
				}

				err := driver.Run(t.Context(), env.opts)

				invs := env.runtime.received(driver.RoleImplementer)
				require.Equal(t, len(tt.wantFailures), len(invs), "Attempts")
				for k, want := range tt.wantFailures {
					failure := section(t, invs[k].Brief, "Falla")
					for _, piece := range want {
						require.Contains(t, failure, piece, "Brief of Attempt %d", k+1)
					}
				}
				if tt.noReport {
					require.NotContains(t, section(t, invs[1].Brief, "Falla"), previousReport, "there was no previous Report")
				}
				summary := summaryOf(t, env)
				wantAttempts := tt.wantAttempts
				if tt.wantErr == nil {
					wantAttempts = append(wantAttempts, reviewedBy("reviewer", 1, "ok"), prWritten)
				}
				require.Equal(t, wantAttempts, summary.Attempts)
				require.Equal(t, tt.wantOpenQuestions, summary.OpenQuestions, "open_question in the Run Summary")
				require.Equal(t, tt.wantBlocked, summary.Blocked, "blocked in the Run Summary")
				require.Contains(t, runSummaries(env)[0], fmt.Sprintf("Reports con `open_question`: %d. Reports con `blocked`: %d.",
					tt.wantOpenQuestions, tt.wantBlocked), "readable block")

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
					require.Empty(t, others, "comments other than the Run Summary")
				} else {
					require.Len(t, others, 1)
					require.Contains(t, others[0], tt.wantComment)
				}

				pr, prOK, prErr := env.github.FindPullRequest(t.Context(), runBranch)
				require.NoError(t, prErr)
				if tt.wantErr == nil {
					require.NoError(t, err)
					require.Equal(t, remoteBefore["main"], implementationLog(t, env, "%P"), "one commit on top of main")
					require.Equal(t, tt.wantFiles, filesOf(t, env, runBranch+"~1"))
					require.Contains(t, implementationLog(t, env, "%B"), "Refs #42")
					require.Equal(t, "Driver", implementationLog(t, env, "%an"), "committed by the Driver, not by the agent")
					require.True(t, prOK, "opened the pull request")
					require.False(t, pr.Draft, "the Run reaches the pull request ready")
					return
				}

				require.Error(t, err)
				for _, piece := range tt.wantErr {
					require.ErrorContains(t, err, piece)
				}
				remoteAfter := map[string]string{}
				for _, b := range branches(t, env.repo.remote) {
					remoteAfter[b] = strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", b))
				}
				require.Equal(t, remoteBefore, remoteAfter, "pushed nothing")
				require.NotContains(t, runGit(t, env.repo.dir, "log", "--all", "--format=%an"), "Driver",
					"the Driver committed nothing, not even locally")
				require.Equal(t, tt.withPR, prOK, "opened no pull request")
				if prOK {
					require.True(t, pr.Draft, "the pull request stays in draft")
				}
				if tt.wantInWorktree != "" {
					worktree := invs[len(invs)-1].Worktree
					require.Contains(t, worktrees(t, env.repo.dir), resolved(t, worktree), "keeps the worktree")
					_, statErr := os.Stat(filepath.Join(worktree, tt.wantInWorktree))
					require.NoError(t, statErr, "keeps what the agent left")
				}
			})
		})
	}
}

func TestRun_TheDriverAppliesTheTimeoutOfTheRole(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
		start := time.Now()

		require.NoError(t, driver.Run(t.Context(), env.opts))

		deadline, ok := env.runtime.deadline(0)
		require.True(t, ok, "the invocation has a deadline")
		require.WithinDuration(t, start.Add(45*time.Minute), deadline, time.Minute)
	})
}
