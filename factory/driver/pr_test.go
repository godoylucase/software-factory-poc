package driver_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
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
	return filepath.Join(env.repo.dir, ".factory", "issue-42", "worktrees", "run")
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

	gateLog := filepath.Join(env.repo.dir, ".factory", "issue-42", "attempts", "resume-0", "pr", "gate", "check.log")
	log, err := os.ReadFile(gateLog) //nolint:gosec // the test reads the audit the Driver made
	require.NoError(t, err, "runs the Gate one last time")
	require.Contains(t, string(log), "check: verde")
}

// evidenceOf is the Evidence section of body: from its heading to the Merge
// Danger.
func evidenceOf(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "## Evidence")
	end := strings.Index(body, "## Merge Danger")
	require.GreaterOrEqual(t, start, 0, body)
	require.Less(t, start, end, body)
	return body[start:end]
}

func TestPR_TheBodyHasEachHeadingOnce(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: `{
  "status": "done",
  "title": "feat: agrega feature",
  "summary": "## Summary\n\nAgrega **feature.go**.\n\n### Detalle\n\nUn subtítulo propio.",
  "evidence": "## Evidence\n\n- ` + "`feature_test.go`" + ` cubre el caso nuevo.",
  "merge_danger": "## Merge Danger\n\nRun devuelve un error nuevo."
}`})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	body := runPullRequest(t, env).Body
	for _, heading := range []string{"## Summary", "## Evidence", "## Merge Danger"} {
		require.Equal(t, 1, strings.Count(body, heading), "%s once in\n%s", heading, body)
	}
	require.Contains(t, body, "## Summary\n\nAgrega **feature.go**.\n\n### Detalle\n\nUn subtítulo propio.", "keeps the other headings")
	require.Contains(t, body, "## Evidence\n\n- `feature_test.go` cubre el caso nuevo.")
	require.Contains(t, body, "## Merge Danger\n\nRun devuelve un error nuevo.")
}

func TestPR_TheEvidenceNamesTheGreenTargetsOfTheFinalGate(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	pr := runPullRequest(t, env)
	require.False(t, pr.Draft)
	evidence := evidenceOf(t, pr.Body)
	require.Contains(t, evidence, "- `feature_test.go` cubre el caso nuevo.", "keeps what the PR Writer wrote")
	require.Contains(t, evidence, "**Gate** final")
	require.Contains(t, evidence, "verde")
	require.Contains(t, evidence, "`make check`")
	require.Contains(t, evidence, "`make test-integration`")
}

func TestPR_TheEvidenceNamesTheTargetsOfTheConfiguredGate(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	config := configWith(env.runtimeExe, "")
	onlyIntegration := strings.Replace(config, `"targets": ["check", "test-integration"]`, `"targets": ["test-integration"]`, 1)
	require.NotEqual(t, config, onlyIntegration, "the fixture has the default Gate")
	env.opts.ConfigPath = writeConfig(t, onlyIntegration)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	evidence := evidenceOf(t, runPullRequest(t, env).Body)
	require.Contains(t, evidence, "verde: `make test-integration`.", "names exactly the targets of gate.targets")
	require.NotContains(t, evidence, "`make check`", "no target outside gate.targets")
}

func TestPR_WithTheFinalGateRedTheBodyDoesNotClaimItIsGreen(t *testing.T) {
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
	require.NotContains(t, pr.Body, "verde", pr.Body)
	evidence := evidenceOf(t, pr.Body)
	require.Contains(t, evidence, "- `feature_test.go` cubre el caso nuevo.")
	require.Contains(t, evidence, "**Gate** final")
	require.Contains(t, evidence, "rojo")
	require.Contains(t, evidence, "`make check`", "names the target that failed")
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
	pointers := section(t, inv.Brief, "Context pointers")
	require.Less(t, strings.Index(pointers, "`AGENTS.md`"), strings.Index(pointers, "`CODING_STANDARDS.md`"))

	dir := filepath.Join(env.repo.dir, ".factory", "issue-42", "attempts", "resume-0", "pr-pr_writer-1")
	brief, err := os.ReadFile(filepath.Join(dir, "brief.md")) //nolint:gosec // the test reads the audit it just made
	require.NoError(t, err)
	require.Equal(t, inv.Brief, string(brief), "keeps the audit of the PR Writer")
}

func TestBrief_PromptOfThePRWriter(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport})
	require.NoError(t, driver.Run(t.Context(), env.opts))

	role := section(t, env.runtime.received(driver.RolePRWriter)[0].Brief, "Role")

	require.Contains(t, role, "**PR Writer**")
	require.Contains(t, role, "«Reglas para los Roles»", "names the rules of the Roles in AGENTS.md")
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
	for _, forbidden := range []string{"git commit", "git checkout", "git push", "gh", "etiquetas"} {
		require.Contains(t, role, forbidden, "lists the forbidden side effect %s", forbidden)
	}
}

// prAttempt is the record of Attempt n of the PR Writer with outcome and, if
// it failed, cause.
func prAttempt(n int, outcome, cause string) map[string]any {
	a := map[string]any{"stage": "pr", "resume": float64(0), "attempt": float64(n), "role": "pr_writer", "outcome": outcome}
	if cause != "" {
		a["cause"] = cause
	}
	return a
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
		wantAttempts []map[string]any
		wantBlocked  int
		wantTitle    string
		// wantExit is the record of the exit of the Run; nil skips it.
		wantExit map[string]any
		// unwantedErr are pieces the exit message must not carry.
		unwantedErr []string
	}{
		{
			name:         "invalid title and then a valid one",
			prWriter:     []fakeAttempt{{report: prWriterWith("Agrega feature")}, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`schema`", previousReport, `"title": "Agrega feature"`}},
			wantAttempts: []map[string]any{prAttempt(1, "failed", "schema"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "invalid title in every Attempt",
			prWriter:     []fakeAttempt{{report: prWriterWith("feature: agrega feature")}, {report: prWriterWith("feat agrega feature")}},
			wantErr:      []string{"Stage pr, Attempt 2", "se agotaron los 2 Attempts del PR Writer", "`schema`", "Qué hacer", "make factory ISSUE=42"},
			wantFailures: [][]string{{"Ninguna"}, {"`schema`"}},
			wantAttempts: []map[string]any{prAttempt(1, "failed", "schema"), prAttempt(2, "failed", "schema")},
		},
		{
			name:         "title with scope and breaking change",
			prWriter:     []fakeAttempt{{report: prWriterWith("feat(driver)!: agrega el Resume")}},
			wantFailures: [][]string{{"Ninguna"}},
			wantAttempts: []map[string]any{prAttempt(1, "ok", "")},
			wantTitle:    "feat(driver)!: agrega el Resume",
		},
		{
			name:         "PR Writer that leaves the worktree dirty and then is clean",
			prWriter:     []fakeAttempt{dirty, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`", "notes.md", "recreó", previousReport, "Agrega **feature.go**."}},
			wantAttempts: []map[string]any{prAttempt(1, "failed", "side_effect"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "PR Writer that leaves the worktree dirty in every Attempt",
			prWriter:     []fakeAttempt{dirty, dirty},
			wantErr:      []string{"Stage pr, Attempt 2", "se agotaron", "`side_effect`", "Qué hacer"},
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`"}},
			wantAttempts: []map[string]any{prAttempt(1, "failed", "side_effect"), prAttempt(2, "failed", "side_effect")},
		},
		{
			name:         "PR Writer that commits and then is clean",
			prWriter:     []fakeAttempt{{commit: true, report: prWriterReport}, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`side_effect`", "HEAD"}},
			wantAttempts: []map[string]any{prAttempt(1, "failed", "side_effect"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "timeout of the PR Writer and then done",
			prWriter:     []fakeAttempt{{timeout: true}, {report: prWriterReport}},
			wantFailures: [][]string{{"Ninguna"}, {"`timeout`", "10m0s"}},
			wantAttempts: []map[string]any{prAttempt(1, "failed", "timeout"), prAttempt(2, "ok", "")},
			wantTitle:    "feat: agrega feature",
		},
		{
			name:         "PR Writer blocked",
			prWriter:     []fakeAttempt{{report: prWriterBlocked}},
			wantErr:      []string{"Stage pr, Attempt 1", "el PR Writer devolvió `blocked`", "no hay diff", "Qué hacer"},
			wantFailures: [][]string{{"Ninguna"}},
			wantAttempts: []map[string]any{prAttempt(1, "blocked", "")},
			wantBlocked:  1,
		},
		{
			name: "final Gate red",
			// The PR Writer writes outside its worktree, so the worktree
			// stays clean and only the final Gate turns red.
			prWriter:     []fakeAttempt{{edits: map[string]string{"../../../../" + outsideRed: "x"}, report: prWriterReport}},
			wantErr:      []string{"Stage pr", "Gate final", "make check", "check: algo salió mal", "draft", "Qué hacer"},
			unwantedErr:  []string{"Attempt"},
			wantFailures: [][]string{{"Ninguna"}},
			wantAttempts: []map[string]any{prAttempt(1, "ok", "")},
			wantExit:     map[string]any{"stage": "pr", "cause": "gate", "target": "check"},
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
				summary := runSummaryJSON(t, env)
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
					require.Equal(t, []map[string]any{tt.wantExit}, resumeSummaryOf(t, env).Exits)
				}
				require.True(t, pr.Draft, "the pull request stays in draft")
				require.DirExists(t, runWorktree(env), "keeps the worktree for audit")
			})
		})
	}
}
