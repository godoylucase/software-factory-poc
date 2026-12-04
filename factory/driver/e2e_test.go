package driver_test

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// TestRun_EndToEnd runs a Direct Run from the preflight to the pull request
// ready, with a Gate red once in the implementation and a round of
// corrections in the review, and checks everything the Run leaves.
func TestRun_EndToEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.runtime.script(driver.RoleImplementer,
			fakeAttempt{edits: gateRedEdits, report: doneReport, tokens: &driver.Tokens{Input: 80, Output: 8}},
			fakeAttempt{removals: []string{"fail-test-integration"}, report: doneReport, tokens: &driver.Tokens{Input: 100, Output: 10}},
			fakeAttempt{edits: fixEdits, report: fixReport, tokens: &driver.Tokens{Input: 50, Output: 5}},
		)
		env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport, tokens: &driver.Tokens{Input: 30, Output: 3}})
		env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterWith("feat(driver): agrega feature"), tokens: &driver.Tokens{Input: 20, Output: 2}})
		mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))
		start := time.Now()

		err := driver.Run(t.Context(), env.opts)

		require.NoError(t, err, "exit code 0")
		require.Contains(t, env.out.String(), "preflight del issue #42 en verde")

		// git: two commits of the Driver on top of main.
		commits := strings.Fields(runGit(t, env.repo.remote, "rev-list", "--reverse", "main.."+runBranch))
		require.Len(t, commits, 2)
		require.Equal(t, mainHead, remoteLogOf(t, env, commits[0], "%P"))
		require.Equal(t, "feature.go", filesOf(t, env, commits[0]))
		require.Equal(t, "fix.go", filesOf(t, env, commits[1]))
		for _, c := range commits {
			require.Contains(t, remoteLogOf(t, env, c, "%B"), "Refs #42")
			require.Equal(t, "42", remoteLogOf(t, env, c, "%(trailers:key=Factory-Run,valueonly)"))
		}
		require.Empty(t, remoteLogOf(t, env, commits[0], "%(trailers:key=Factory-Review,valueonly)"))
		require.Equal(t, "done", remoteLogOf(t, env, commits[1], "%(trailers:key=Factory-Review,valueonly)"))
		require.Len(t, worktrees(t, env.repo.dir), 1, "removed the worktree")

		// The Brief of the PR Writer carries the Behavior Changes of both
		// commits.
		changes := section(t, env.runtime.received(driver.RolePRWriter)[0].Brief, "Behavior Changes")
		for _, bc := range []string{"Run devuelve un error nuevo", "Config acepta un campo más", "Run reintenta una vez más"} {
			require.Contains(t, changes, bc)
		}

		// GitHub: the pull request ready, the labels untouched and one
		// comment, the Run Summary.
		pr := runPullRequest(t, env)
		require.False(t, pr.Draft)
		require.Equal(t, "feat(driver): agrega feature", pr.Title)
		require.Contains(t, pr.Body, "Closes #42")
		issue, err := env.github.Issue(t.Context(), issueNumber)
		require.NoError(t, err)
		require.Equal(t, []string{"ready-for-agent"}, issue.Labels)
		require.Len(t, env.github.comments(), 1)

		summary := runSummaryJSON(t, env)
		require.Equal(t, []map[string]any{
			failedGate(1), attemptWith(2, "ok"),
			reviewedBy("reviewer", 1, "ok"), reviewedBy("implementer", 1, "ok"),
			prWritten,
		}, summary.Attempts)
		require.Empty(t, summary.Warnings)
		require.Equal(t, map[string]any{
			"role": "implementer", "runtime": "claude", "model": "claude-opus-5-5",
			"input": float64(230), "output": float64(23),
		}, summary.Tokens[0], "the tokens of every Attempt of the Implementer")
		require.Len(t, summary.Tokens, 3)
		require.Equal(t, map[string]int{"standards": 1, "spec": 1}, reviewSummaryOf(t, env).Findings)
		resume := resumeSummaryOf(t, env)
		require.Equal(t, 0, resume.Resumes)
		require.Equal(t, []map[string]any{exit("pr", "pr_ready")}, resume.Exits)
		require.True(t, resume.StartedAt.Equal(start))
		require.NotNil(t, resume.WallClockSeconds)
		require.Equal(t, int64(0), *resume.WallClockSeconds, "no time passes on the fake clock")
	})
}
