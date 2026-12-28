package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// prWriterReport is a valid done Report of the PR Writer.
const prWriterReport = `{
  "status": "done",
  "title": "feat: agrega feature",
  "summary": "Agrega **feature.go**.",
  "evidence": "- ` + "`feature_test.go`" + ` cubre el caso nuevo.",
  "merge_danger": "Run devuelve un error nuevo."
}`

// prWriterBlocked is a valid blocked Report of the PR Writer.
const prWriterBlocked = `{"status": "blocked", "summary": "x", "blocked_reason": "no hay diff"}`

// prWriterWith returns a done Report of the PR Writer with title.
func prWriterWith(title string) string {
	return strings.Replace(prWriterReport, "feat: agrega feature", title, 1)
}

// runPullRequest returns the pull request of the run branch.
func runPullRequest(t *testing.T, env *preflightEnv) driver.PullRequest {
	t.Helper()
	pr, ok, err := env.github.FindPullRequest(t.Context(), runBranch)
	require.NoError(t, err)
	require.True(t, ok, "the pull request of the Run")
	return pr
}

// runWorktree is the worktree of the Run under the checkout.
func runWorktree(env *preflightEnv) string {
	return layout(env.repo.dir).RunWorktree()
}

func TestPR_TheDriverWritesThePullRequestAndMarksItReady(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err, "exit code 0 only with the pull request ready")
	pr := runPullRequest(t, env)
	require.False(t, pr.Draft, "ready for review")
	require.Equal(t, "feat: agrega feature", pr.Title)
	summary := strings.Index(pr.Body, "## Summary\n\nAgrega **feature.go**.")
	evidence := strings.Index(pr.Body, "## Evidence\n\n- `feature_test.go` cubre el caso nuevo.")
	danger := strings.Index(pr.Body, "## Merge Danger\n\nRun devuelve un error nuevo.")
	require.GreaterOrEqual(t, summary, 0, pr.Body)
	require.Less(t, summary, evidence, pr.Body)
	require.Less(t, evidence, danger, pr.Body)
	require.Contains(t, pr.Body[danger:], "Closes #42", "the Driver regenerates Closes #<n>")
	require.Contains(t, env.out.String(), pr.URL)
	require.Contains(t, env.out.String(), "listo")

	require.NoDirExists(t, runWorktree(env), "removes the worktree")
	require.Len(t, worktrees(t, env.repo.dir), 1, "only the checkout is left")
	require.Equal(t, "done", remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"), "the PR Writer commits nothing")

	writes := env.github.published()
	ready := strings.Index(strings.Join(writes, "\n"), "ready PR")
	edit := strings.Index(strings.Join(writes, "\n"), "edit PR")
	require.GreaterOrEqual(t, edit, 0, writes)
	require.Less(t, edit, ready, "edits the pull request before marking it ready")

	gateLog := filepath.Join(layout(env.repo.dir).GateDir(prGate(0)), "factory-gate.log")
	log, err := os.ReadFile(gateLog) //nolint:gosec // the test reads the audit the Driver made
	require.NoError(t, err, "runs the Gate one last time")
	require.Contains(t, string(log), "check: verde")
}

// TestPR_WithTheFinalGateRedThePullRequestStaysInDraft runs the Stage of PR
// with the final Gate red: the Driver writes the title and the body, whose
// layout runpr_test.go checks, but does not mark the pull request ready.
func TestPR_WithTheFinalGateRedThePullRequestStaysInDraft(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	// The PR Writer writes outside its worktree, so the worktree stays clean
	// and only the final Gate turns red.
	env.runtime.script(driver.RolePRWriter, fakeAttempt{edits: map[string]string{"../../../../" + outsideRed: "x"}, report: prWriterReport})

	require.Error(t, driver.Run(t.Context(), env.opts))

	pr := runPullRequest(t, env)
	require.True(t, pr.Draft, "the pull request stays in draft")
	require.Equal(t, "feat: agrega feature", pr.Title)
	require.Contains(t, pr.Body, "está en rojo: falló `make factory-gate`", "writes the final body")
	require.NotContains(t, strings.Join(env.github.published(), "\n"), "ready PR", "never marks it ready")
}

func TestPR_InvokesThePRWriterWithTheIssueTheFixedPointAndTheBehaviorChanges(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})
	mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := env.runtime.received(driver.RolePRWriter)
	require.Len(t, invs, 1)
	inv := invs[0]
	require.Equal(t, env.runtime.received(driver.RoleImplementer)[0].Worktree, inv.Worktree, "the worktree of the Run")
	require.Equal(t, "claude-sonnet-5-5", inv.Model)
	require.Equal(t, "low", inv.Effort)
	require.Equal(t, "10m0s", inv.Timeout.String())
	require.Contains(t, string(inv.Schema), "merge_danger")
	require.Contains(t, section(t, inv.Brief, "Ticket"), "#42: Algo")
	require.Contains(t, section(t, inv.Brief, "Ticket"), "- Tests externos.", "the issue")
	require.Contains(t, section(t, inv.Brief, "Punto fijo"), mainHead, "the diff is against the fixed point")
	changes := section(t, inv.Brief, "Behavior Changes")
	require.Contains(t, changes, "Run devuelve un error nuevo", "read from the Behavior-Change: trailers")
	require.Contains(t, changes, "Config acepta un campo más")
	require.Contains(t, section(t, inv.Brief, "Falla"), "Ninguna")

	dir := layout(env.repo.dir).AttemptDir(attemptOf(driver.StagePR, driver.RolePRWriter, 42, 1, 0))
	brief, err := os.ReadFile(filepath.Join(dir, workspace.BriefFile)) //nolint:gosec // the test reads the audit it just made
	require.NoError(t, err)
	require.Equal(t, inv.Brief, string(brief), "keeps the audit of the PR Writer")
}

func TestPR_TheBehaviorChangesOfAHumanCommitDoNotReachThePRWriter(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterBlocked})
	require.Error(t, driver.Run(t.Context(), env.opts))
	runGit(t, env.repo.dir, "fetch", "--quiet", "origin")
	runGit(t, env.repo.dir, "checkout", "--quiet", "--detach", "origin/"+runBranch)
	env.repo.commitFile(t, "human.txt", "x", "fix: retoque humano\n\nBehavior-Change: cambio del humano")
	runGit(t, env.repo.dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+runBranch)
	runGit(t, env.repo.dir, "checkout", "--quiet", "main")
	rt := freshRuntime(env)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	invs := rt.received(driver.RolePRWriter)
	require.Len(t, invs, 1)
	changes := section(t, invs[0].Brief, "Behavior Changes")
	require.Contains(t, changes, "Run devuelve un error nuevo", "the Behavior Changes of the Implementer")
	require.NotContains(t, changes, "cambio del humano", "a commit without Factory-Run: 42 declares no Behavior Change")
}

func TestBrief_PromptOfThePRWriter(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})
	require.NoError(t, driver.Run(t.Context(), env.opts))

	role := section(t, env.runtime.received(driver.RolePRWriter)[0].Brief, "Role")

	require.Contains(t, role, "**PR Writer**")
	agents := strings.Index(role, "`AGENTS.md`")
	require.GreaterOrEqual(t, agents, 0, "names AGENTS.md")
	for _, later := range []string{"`pr`", "`Behavior-Change:`"} {
		require.Less(t, agents, strings.Index(role, later), "names AGENTS.md before %s", later)
	}
	require.Contains(t, role, "Merge Danger")
	require.Contains(t, role, "Conventional Commits")
	require.Contains(t, role, "No editás código")
	require.Contains(t, role, "No afirmes nada sobre si los targets del **Gate** se corrieron ni sobre su resultado",
		"the Driver writes what the Evidence says about the Gate")
	require.Contains(t, role, "Tu Evidence cuenta qué prueba el diff", "the Evidence keeps telling what the diff proves")
	require.NotContains(t, role, "correr `make` y", "make is not allowed: the Driver runs the Gate")
	require.Contains(t, role, "ni corrés `make`")
	require.Contains(t, role, "los comandos de calidad de `AGENTS.md` no te tocan")
	require.Equal(t, 1, strings.Count(role, readOnlyCommandShape), "says the shape of the commands once")
	for _, forbidden := range []string{"git commit", "git checkout", "git push", "gh", "etiquetas"} {
		require.Contains(t, role, forbidden, "lists the forbidden side effect %s", forbidden)
	}
}

// prAttempt is the record of Attempt n of the PR Writer with outcome and, if
// it failed, cause.
func prAttempt(n int, outcome driver.Outcome, cause driver.FailureCause) driver.RunAttempt {
	return driver.RunAttempt{Stage: driver.StagePR, Attempt: n, Role: driver.RolePRWriter, Outcome: outcome, Cause: cause, Seconds: new(int64(0))}
}

// TestPR_Scenarios is the table of scenarios of the Stage of PR. Each row runs
// a Direct Run inside a synctest bubble, so a timeout elapses on the fake
// clock.
func TestPR_Scenarios(t *testing.T) {
	t.Parallel()

	dirty := fakeAttempt{edits: map[string]string{"notes.md": "x"}, report: prWriterReport}
	tests := []struct {
		name     string
		prWriter []fakeAttempt
		// wantErr are pieces of the exit message; nil means the pull request
		// ends ready.
		wantErr []string
		// wantFailures are pieces of the Falla section of the Brief of each
		// Attempt of the PR Writer.
		wantFailures [][]string
		wantAttempts []driver.RunAttempt
		wantBlocked  int
		wantTitle    string
		// wantExit is the record of the exit of the Run; nil skips it.
		wantExit *driver.RunExit
		// unwantedErr are pieces the exit message must not carry.
		unwantedErr []string
	}{
		{
			name:         "invalid title and then a valid one",
			prWriter:     []fakeAttempt{{report: prWriterWith("Agrega feature")}, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`schema`", previousReport, `"title": "Agrega feature"`}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "failed", "schema"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "invalid title in every Attempt",
			prWriter:     []fakeAttempt{{report: prWriterWith("feature: agrega feature")}, {report: prWriterWith("feat agrega feature")}},
			wantErr:      []string{"Stage pr, Attempt 2", "se agotaron los 2 Attempts del PR Writer", "`schema`", "Qué hacer", "make factory ISSUE=42"},
			wantFailures: [][]string{{"Ninguna"}, {"`schema`"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "failed", "schema"), prAttempt(2, "failed", "schema")},
		},
		{
			name:         "title with scope and breaking change",
			prWriter:     []fakeAttempt{{report: prWriterWith("feat(driver)!: agrega el Resume")}},
			wantFailures: [][]string{{"Ninguna"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "ok", "")},
			wantTitle:    "feat(driver)!: agrega el Resume",
		},
		{
			name:         "PR Writer that leaves the worktree dirty and then is clean",
			prWriter:     []fakeAttempt{dirty, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`", "notes.md", "recreó", previousReport, "Agrega **feature.go**."}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "failed", "side_effect"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "PR Writer that leaves the worktree dirty in every Attempt",
			prWriter:     []fakeAttempt{dirty, dirty},
			wantErr:      []string{"Stage pr, Attempt 2", "se agotaron", "`side_effect`", "Qué hacer"},
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "failed", "side_effect"), prAttempt(2, "failed", "side_effect")},
		},
		{
			name:         "PR Writer that commits and then is clean",
			prWriter:     []fakeAttempt{{commit: true, report: prWriterReport}, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`", "HEAD"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "failed", "side_effect"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "timeout of the PR Writer and then done",
			prWriter:     []fakeAttempt{{timeout: true}, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`timeout`", "10m0s"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "failed", "timeout"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "PR Writer blocked",
			prWriter:     []fakeAttempt{{report: prWriterBlocked}},
			wantErr:      []string{"Stage pr, Attempt 1", "el PR Writer devolvió `blocked`", "no hay diff", "Qué hacer"},
			wantFailures: [][]string{{"Ninguna"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "blocked", "")},
			wantBlocked:  1,
		},
		{
			name: "final Gate red",
			// The PR Writer writes outside its worktree, so the worktree
			// stays clean and only the final Gate turns red.
			prWriter:     []fakeAttempt{{edits: map[string]string{"../../../../" + outsideRed: "x"}, report: prWriterReport}},
			wantErr:      []string{"Stage pr", "Gate final", "make factory-gate", "check: algo salió mal", "draft", "Qué hacer"},
			unwantedErr:  []string{"Attempt"},
			wantFailures: [][]string{{"Ninguna"}},
			wantAttempts: []driver.RunAttempt{prAttempt(1, "ok", "")},
			wantExit:     new(gateExit("pr")),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				env.runtime.script(driver.RoleImplementer, implementationDone)
				env.runtime.script(driver.RolePRWriter, tt.prWriter...)
				err := driver.Run(t.Context(), env.opts)

				invs := env.runtime.received(driver.RolePRWriter)
				require.Len(t, invs, len(tt.wantFailures), "Attempts of the PR Writer")
				for k, want := range tt.wantFailures {
					for _, piece := range want {
						require.Contains(t, section(t, invs[k].Brief, "Falla"), piece, "Brief of the PR Writer in Attempt %d", k+1)
					}
				}
				summary := summaryOf(t, env)
				require.Equal(t, tt.wantAttempts, summary.Attempts[len(summary.Attempts)-len(tt.wantAttempts):])
				require.Equal(t, tt.wantBlocked, summary.Blocked)
				require.Equal(t, "done", remoteLog(t, env, "%(trailers:key=Factory-Review,valueonly)"),
					"the PR Writer adds no commit to the branch")
				pr := runPullRequest(t, env)

				if tt.wantErr == nil {
					require.NoError(t, err)
					require.False(t, pr.Draft)
					require.Equal(t, tt.wantTitle, pr.Title)
					require.NoDirExists(t, runWorktree(env))
					return
				}
				require.Error(t, err)
				for _, piece := range tt.wantErr {
					require.ErrorContains(t, err, piece)
				}
				for _, piece := range tt.unwantedErr {
					require.NotContains(t, err.Error(), piece)
				}
				if tt.wantExit != nil {
					require.Equal(t, []driver.RunExit{*tt.wantExit}, summary.Exits)
				}
				require.True(t, pr.Draft, "the pull request stays in draft")
				require.DirExists(t, runWorktree(env), "keeps the worktree for audit")
			})
		})
	}
}
