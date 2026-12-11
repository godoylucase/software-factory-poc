package driver_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
	"github.com/godoylucase/event-handlers/factory/workspace"
)

// runBranch is the branch of the Run of the issue of the tests.
var runBranch = layout("").Branch()

// doneReport is a valid done Report of the Implementer with two Behavior
// Changes.
const doneReport = `{
  "status": "done",
  "summary": "Agrega feature.go con su test.",
  "behavior_changes": [
    {"description": "Run devuelve un error nuevo"},
    {"description": "Config acepta un campo más"}
  ],
  "open_questions": []
}`

// featureEdits is the work of an Implementer that leaves the Gate green.
var featureEdits = map[string]string{"feature.go": "package feature\n"}

// remoteLog returns the format of the last commit of the run branch in the
// remote.
func remoteLog(t *testing.T, env *preflightEnv, format string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, env.repo.remote, "log", "-1", "--format="+format, runBranch))
}

// implementationLog returns the format of the commit of the Implementer in
// the remote: the one under the review commit at the top of the run branch.
func implementationLog(t *testing.T, env *preflightEnv, format string) string {
	t.Helper()
	return remoteLogOf(t, env, runBranch+"~1", format)
}

// summaryMarker is the fixed marker of the Run Summary comment.
const summaryMarker = "<!-- factory:run-summary -->"

// runSummaries returns the comments of the issue that carry the marker of the
// Run Summary.
func runSummaries(env *preflightEnv) []string {
	var out []string
	for _, c := range env.github.comments() {
		if strings.Contains(c, summaryMarker) {
			out = append(out, c)
		}
	}
	return out
}

// summaryJSON is the JSON embedded in the Run Summary comment.
type summaryJSON struct {
	Mode     string           `json:"mode"`
	Tickets  []int            `json:"tickets"`
	Attempts []map[string]any `json:"attempts"`
	// OpenQuestions and Blocked count the Reports with open_question and
	// with blocked.
	OpenQuestions int              `json:"open_questions"`
	Blocked       int              `json:"blocked"`
	Tokens        []map[string]any `json:"tokens"`
	Exits         []map[string]any `json:"exits"`
	Warnings      []string         `json:"warnings"`
}

// runSummaryJSON decodes the JSON embedded in the only Run Summary comment.
func runSummaryJSON(t *testing.T, env *preflightEnv) summaryJSON {
	t.Helper()
	summaries := runSummaries(env)
	require.Len(t, summaries, 1, "one Run Summary comment")
	_, rest, ok := strings.Cut(summaries[0], "```json\n")
	require.True(t, ok, "the Run Summary embeds a JSON block:\n%s", summaries[0])
	block, _, ok := strings.Cut(rest, "\n```")
	require.True(t, ok)
	var data summaryJSON
	require.NoError(t, json.Unmarshal([]byte(block), &data))
	return data
}

func TestRun_DoneWithTheGateGreenOpensADraftPullRequest(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Contains(t, branches(t, env.repo.remote), runBranch, "pushed the run branch")
	require.Equal(t, mainHead, implementationLog(t, env, "%P"), "the run branch starts from origin/main")
	require.Equal(t, "feature.go", strings.TrimSpace(runGit(t, env.repo.remote,
		"diff-tree", "--no-commit-id", "--name-only", "-r", runBranch+"~1")), "committed the work of the Implementer")
	require.Contains(t, implementationLog(t, env, "%B"), "Refs #42")
	require.Equal(t, "42", implementationLog(t, env, "%(trailers:key=Factory-Run,valueonly)"))
	require.Equal(t, "Run devuelve un error nuevo\nConfig acepta un campo más",
		implementationLog(t, env, "%(trailers:key=Behavior-Change,valueonly)"))

	pr, ok, err := env.github.FindPullRequest(t.Context(), runBranch)
	require.NoError(t, err)
	require.True(t, ok, "opened the pull request")
	require.Contains(t, env.github.published(), "create draft PR "+runBranch, "opened in draft")
	require.Equal(t, "main", pr.Base)
	require.Contains(t, pr.Body, "Closes #42")
	require.Contains(t, env.out.String(), pr.URL)
}

func TestRun_UsesTheBaseBranchOfTheConfig(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.opts.ConfigPath = writeConfig(t, strings.Replace(configWith(env.runtimeExe, ""),
		`"repo": "owner/repo"}`, `"repo": "owner/repo", "base_branch": "develop"}`, 1))
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	// develop and main diverge, so a Run that used main would be seen.
	runGit(t, env.repo.dir, "checkout", "-b", "develop", "main")
	env.repo.commitFile(t, "develop.txt", "x", "chore: develop")
	runGit(t, env.repo.dir, "push", "origin", "develop")
	runGit(t, env.repo.dir, "checkout", "main")
	env.repo.commitFile(t, "main.txt", "x", "chore: main sigue")
	runGit(t, env.repo.dir, "push", "origin", "main")
	developHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "develop"))
	mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, developHead, implementationLog(t, env, "%P"), "the run branch starts from origin/develop")
	for _, role := range []driver.Role{driver.RoleReviewer, driver.RolePRWriter} {
		fixedPoint := section(t, env.runtime.received(role)[0].Brief, "Punto fijo")
		require.Contains(t, fixedPoint, developHead, "the fixed point of the %s", role)
		require.Contains(t, fixedPoint, "`origin/develop`", "the fixed point of the %s", role)
		require.NotContains(t, fixedPoint, mainHead, "the fixed point of the %s", role)
		require.NotContains(t, fixedPoint, "origin/main", "the fixed point of the %s", role)
	}
	pr, ok, err := env.github.FindPullRequest(t.Context(), runBranch)
	require.NoError(t, err)
	require.True(t, ok, "opened the pull request")
	require.Equal(t, "develop", pr.Base)
}

func TestRun_DoneWithoutADiffIsAnEmptyCommit(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{report: doneReport})
	mainHead := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "main"))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Equal(t, mainHead, implementationLog(t, env, "%P"))
	require.Empty(t, strings.TrimSpace(runGit(t, env.repo.remote,
		"diff-tree", "--no-commit-id", "--name-only", "-r", runBranch+"~1")), "empty commit")
	require.Contains(t, implementationLog(t, env, "%B"), "Refs #42")
	require.Equal(t, "42", implementationLog(t, env, "%(trailers:key=Factory-Run,valueonly)"))
	_, ok, err := env.github.FindPullRequest(t.Context(), runBranch)
	require.NoError(t, err)
	require.True(t, ok)
}

func TestRun_RunSummary(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: doneReport, tokens: cachedTokens(200, 300, 700, 340)})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	writes := env.github.published()
	require.Equal(t, "upsert comment #42", writes[0], "creates the Run Summary right after the preflight, before the pull request")
	summary := runSummaries(env)[0]
	require.Contains(t, summary, "Direct Run", "readable block")
	data := runSummaryJSON(t, env)
	require.Equal(t, "direct", data.Mode)
	require.Equal(t, []int{42}, data.Tickets)
	require.Equal(t, []map[string]any{
		{"stage": "implementation", "resume": float64(0), "attempt": float64(1), "role": "implementer", "outcome": "ok"},
		{"stage": "review", "resume": float64(0), "attempt": float64(1), "role": "reviewer", "outcome": "ok"},
		prWritten,
	}, data.Attempts)
	require.Equal(t, implementerTokens(float64(200), float64(300), float64(700), float64(340)), data.Tokens[0],
		"the input split in uncached, cache write and cache read, with no total")
}

func TestRun_RunSummaryTableSplitsTheInputTokens(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: gateRedEdits, report: doneReport, tokens: cachedTokens(10, 20, 30, 4)},
		fakeAttempt{removals: []string{"fail-test-integration"}, report: doneReport, tokens: cachedTokens(1, 2, 3, 5)})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: noFindingsReport, tokens: &driver.Tokens{UncachedInput: 7, Output: 3}})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	data := runSummaryJSON(t, env)
	require.Equal(t, implementerTokens(float64(11), float64(22), float64(33), float64(9)), data.Tokens[0],
		"two Attempts of the same Role add up each field on its own")
	summary := runSummaries(env)[0]
	require.Contains(t, summary,
		"| Role | Runtime | Modelo | Nuevos | Escritura de cache | Lectura de cache | Salida |\n"+
			"| --- | --- | --- | --- | --- | --- | --- |\n"+
			"| implementer | claude | claude-opus-5-5 | 11 | 22 | 33 | 9 |\n"+
			"| reviewer | claude | claude-opus-5-5 | 7 | null | null | 3 |\n",
		"the seven columns, without a total, and null as null")
}

func TestRun_RunSummaryRecordsTheCacheAsNullWhenTheRuntimeDoesNotReportIt(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport, tokens: &driver.Tokens{UncachedInput: 50, Output: 6}})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: noFindingsReport, tokens: cachedTokens(7, 0, 0, 3)})
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport, tokens: cachedTokens(5, 0, 0, 2)})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	data := runSummaryJSON(t, env)
	require.Equal(t, implementerTokens(float64(50), nil, nil, float64(6)), data.Tokens[0],
		"the whole input as uncached and the cache in null")
	require.Equal(t, []string{
		"el runtime claude no informó el cache del Attempt 1 del Resume 0 del implementer: su escritura y su lectura de cache quedan en null",
	}, data.Warnings)
}

func TestRun_RunSummaryRecordsNullWhenTheRuntimeReportsNoTokens(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: noFindingsReport, tokens: cachedTokens(7, 0, 0, 3)})
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport, tokens: cachedTokens(5, 0, 0, 2)})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	data := runSummaryJSON(t, env)
	require.Len(t, data.Tokens, 3)
	require.Equal(t, implementerTokens(nil, nil, nil, nil), data.Tokens[0], "null, not left out")
	require.Len(t, data.Warnings, 1)
	require.Contains(t, data.Warnings[0], "tokens")
	require.False(t, runPullRequest(t, env).Draft, "the Run still reaches the pull request ready")
}

func TestRun_RunSummaryRecordsAFailureOfTheRuntime(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		attempts []fakeAttempt
		// wantInvocations is the count of invocations of the Implementer.
		wantInvocations int
		wantAttempts    []map[string]any
		wantTokens      map[string]any
	}{
		{
			name:            "that every Attempt would repeat stops the Run in the first one",
			attempts:        []fakeAttempt{stoppingRuntimeError, {edits: featureEdits, report: doneReport}},
			wantInvocations: 1,
			wantAttempts:    []map[string]any{failedAttempt(1, "runtime")},
			wantTokens:      implementerTokens(float64(1), float64(3), float64(7), float64(4)),
		},
		{
			name: "that might not repeat uses up the Attempts",
			attempts: []fakeAttempt{
				{err: &driver.RetryableError{Err: errors.New("API Error: 529 Overloaded")}, tokens: cachedTokens(1, 2, 3, 1)},
				{err: &driver.RetryableError{Err: errors.New("API Error: 529 Overloaded")}, tokens: cachedTokens(2, 3, 4, 2)},
				{err: &driver.RetryableError{Err: errors.New("API Error: 529 Overloaded")}, tokens: cachedTokens(3, 4, 5, 3)},
			},
			wantInvocations: 3,
			wantAttempts:    []map[string]any{failedAttempt(1, "runtime"), failedAttempt(2, "runtime"), failedAttempt(3, "runtime")},
			wantTokens:      implementerTokens(float64(6), float64(9), float64(12), float64(6)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			env.runtime.script(driver.RoleImplementer, tt.attempts...)

			err := driver.Run(t.Context(), env.opts)

			require.Error(t, err)
			require.ErrorContains(t, err, "`runtime`")
			require.Len(t, env.runtime.received(driver.RoleImplementer), tt.wantInvocations, "invocations of the Implementer")
			data := runSummaryJSON(t, env)
			require.Equal(t, tt.wantAttempts, data.Attempts)
			require.Equal(t, []map[string]any{{"stage": "implementation", "cause": "runtime"}}, data.Exits)
			require.Equal(t, tt.wantTokens, data.Tokens[0], "the tokens of an Attempt that failed in the runtime count")
		})
	}
}

func TestRun_GoesOnIfTheRunSummaryCannotBePublished(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	env.github.upsertErr = errors.New("HTTP 502")

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Contains(t, env.out.String(), "Run Summary")
	require.Contains(t, env.out.String(), "HTTP 502")
	require.False(t, runPullRequest(t, env).Draft, "the Run still reaches the pull request ready")
}

func TestRun_KeepsTheAuditOfEachAttempt(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: doneReport, tokens: cachedTokens(10, 20, 30, 5)})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	dir := layout(env.repo.dir).AttemptDir(implementation(1, 0))
	read := func(name string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // the test reads the audit it just made
		require.NoError(t, err, name)
		return string(data)
	}
	require.Equal(t, env.runtime.received(driver.RoleImplementer)[0].Brief, read(workspace.BriefFile))
	require.Equal(t, doneReport, read(workspace.ReportFile))
	require.JSONEq(t, `{"uncached_input": 10, "cache_write": 20, "cache_read": 30, "output": 5}`, read(workspace.TokensFile))
	gateLog := read(filepath.Join(workspace.GateFolder, "factory-gate.log"))
	require.Contains(t, gateLog, "check: verde", "the Gate is make factory-gate, with what the Makefile runs inside")
	require.Contains(t, gateLog, "test-integration: verde")
}

func TestRun_InvokesTheImplementerInTheWorktreeOfTheRun(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	// A blocked PR Writer stops the Run before the Driver removes the
	// worktree, so the test can look at it.
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterBlocked})

	err := driver.Run(t.Context(), env.opts)

	require.ErrorContains(t, err, "`blocked`")
	invs := env.runtime.received(driver.RoleImplementer)
	require.Len(t, invs, 1)
	inv := invs[0]
	require.Equal(t, layout(env.repo.dir).RunWorktree(), inv.Worktree)
	require.Contains(t, worktrees(t, env.repo.dir), resolved(t, inv.Worktree), "a git worktree of the repo")
	require.Equal(t, runBranch, strings.TrimSpace(runGit(t, inv.Worktree, "branch", "--show-current")))
	require.Equal(t, "claude-opus-5-5", inv.Model)
	require.Equal(t, "medium", inv.Effort)
	require.Equal(t, "45m0s", inv.Timeout.String())
	var schema map[string]any
	require.NoError(t, json.Unmarshal(inv.Schema, &schema), "the schema of the Implementer")
	require.Contains(t, string(inv.Schema), "open_question")
	require.Contains(t, string(inv.Schema), "behavior_changes")
}

func TestRun_KeepsTheTranscriptOfEachAttemptOfEveryRole(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: `{"status":"done"}`},
		fakeAttempt{edits: featureEdits, report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	ws := layout(env.repo.dir)
	attempts := ws.ResumeDir(0)
	entries, err := os.ReadDir(attempts)
	require.NoError(t, err)
	var dirs []string
	for _, e := range entries {
		// Only the folders of the Attempts keep a Brief.
		if _, err := os.Stat(filepath.Join(attempts, e.Name(), workspace.BriefFile)); err == nil {
			dirs = append(dirs, filepath.Join(attempts, e.Name()))
		}
	}
	require.ElementsMatch(t, []string{
		ws.AttemptDir(implementation(1, 0)),
		ws.AttemptDir(implementation(2, 0)),
		ws.AttemptDir(attemptOf(driver.StageReview, driver.RoleReviewer, 42, 1, 0)),
		ws.AttemptDir(attemptOf(driver.StagePR, driver.RolePRWriter, 42, 1, 0)),
	}, dirs)
	for _, dir := range dirs {
		data, err := os.ReadFile(filepath.Join(dir, workspace.TranscriptFile)) //nolint:gosec // the test reads the audit it just made
		require.NoError(t, err, dir)
		brief, err := os.ReadFile(filepath.Join(dir, workspace.BriefFile)) //nolint:gosec // the test reads the audit it just made
		require.NoError(t, err, dir)
		require.Equal(t, fakeTranscript(string(brief)), string(data), "the events the runtime wrote in the Attempt %s", dir)
	}
}

func TestRun_ATranscriptThatCannotBeWrittenDoesNotChangeTheAttempt(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	reviewer := layout(env.repo.dir).AttemptDir(attemptOf(driver.StageReview, driver.RoleReviewer, 42, 1, 0))
	env.runtime.script(driver.RoleImplementer, fakeAttempt{
		edits:  featureEdits,
		report: doneReport,
		// A folder where the transcript of the Reviewer goes makes it
		// impossible to create.
		before: func() error {
			return os.MkdirAll(filepath.Join(reviewer, workspace.TranscriptFile), 0o750)
		},
	})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.False(t, runPullRequest(t, env).Draft, "the Run still reaches the pull request ready")
	data := runSummaryJSON(t, env)
	require.Contains(t, data.Attempts, reviewedBy("reviewer", 1, "ok"), "the Attempt of the Reviewer ends as it would with its transcript")
	var warnings []string
	for _, w := range data.Warnings {
		if strings.Contains(w, "transcript") {
			warnings = append(warnings, w)
		}
	}
	require.Len(t, warnings, 1, "warns about the transcript of the Reviewer only: %v", data.Warnings)
	require.Contains(t, warnings[0], filepath.Join(reviewer, workspace.TranscriptFile))
}

// resolved returns path with its symbolic links resolved, as git lists it.
func resolved(t *testing.T, path string) string {
	t.Helper()
	p, err := filepath.EvalSymlinks(path)
	require.NoError(t, err)
	return p
}
