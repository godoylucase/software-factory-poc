package claudecli_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/claudecli"
	"github.com/godoylucase/event-handlers/factory/driver"
)

const schema = `{"type":"object","required":["status"]}`

// successOutput is what claude -p --output-format json prints for a Report
// with structured output and usage.
const successOutput = `{"type":"result","subtype":"success","is_error":false,` +
	`"result":"{\"status\": \"done\"}","structured_output":{"status":"done","summary":"listo"},` +
	`"usage":{"input_tokens":6,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":128}}`

func newRuntime(f *fakeClaude) *claudecli.Runtime {
	return claudecli.New(driver.RuntimeConfig{Executable: f.path})
}

// invocation is a valid Invocation of role on a new worktree.
func invocation(t *testing.T, role driver.Role) driver.Invocation {
	t.Helper()
	return driver.Invocation{
		Role:     role,
		Brief:    "## Role\n\nSos el Implementer.\n",
		Schema:   []byte(schema),
		Model:    "claude-opus-5-5",
		Effort:   "medium",
		Timeout:  time.Minute,
		Worktree: t.TempDir(),
	}
}

func TestRuntime_Invoke_TranslatesTheInvocationOfTheImplementer(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	inv := invocation(t, driver.RoleImplementer)

	_, err := newRuntime(f).Invoke(t.Context(), inv)

	require.NoError(t, err)
	require.Equal(t, []string{
		"-p",
		"--output-format", "json",
		"--no-session-persistence",
		"--model", "claude-opus-5-5",
		"--effort", "medium",
		"--json-schema", schema,
		"--permission-prompts", "none",
		"--permission-mode", "acceptEdits",
		"--allowedTools", "Skill", "Agent", "Bash(make)", "Bash(make *)",
		"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)",
		"Bash(git log)", "Bash(git log *)", "Bash(git show)", "Bash(git show *)",
		"Bash(git merge-base *)",
		"--disallowedTools", "Bash(git commit *)", "Bash(git checkout *)", "Bash(git switch *)",
		"Bash(git reset *)", "Bash(git stash *)", "Bash(git merge *)", "Bash(git rebase *)",
		"Bash(git push *)", "Bash(gh *)",
	}, f.args(t))
	require.Equal(t, inv.Brief, f.stdin(t), "the Brief travels whole as the prompt, on stdin")
	worktree, err := filepath.EvalSymlinks(inv.Worktree)
	require.NoError(t, err)
	require.Equal(t, worktree, f.cwd(t), "claude runs in the worktree")
}

func TestRuntime_Invoke_TheReviewerAndThePRWriterRunMakeButCannotEditFiles(t *testing.T) {
	t.Parallel()

	for _, role := range []driver.Role{driver.RoleReviewer, driver.RolePRWriter} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, successOutput)
			inv := invocation(t, role)
			inv.Model, inv.Effort = "claude-sonnet-5-5", "high"

			_, err := newRuntime(f).Invoke(t.Context(), inv)

			require.NoError(t, err)
			require.Equal(t, []string{
				"-p",
				"--output-format", "json",
				"--no-session-persistence",
				"--model", "claude-sonnet-5-5",
				"--effort", "high",
				"--json-schema", schema,
				"--permission-prompts", "none",
				"--permission-mode", "dontAsk",
				"--allowedTools", "Skill", "Agent", "Bash(make)", "Bash(make *)",
				"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)",
				"Bash(git log)", "Bash(git log *)", "Bash(git show)", "Bash(git show *)",
				"Bash(git merge-base *)",
				"--disallowedTools", "Bash(git commit *)", "Bash(git checkout *)", "Bash(git switch *)",
				"Bash(git reset *)", "Bash(git stash *)", "Bash(git merge *)", "Bash(git rebase *)",
				"Bash(git push *)", "Bash(gh *)", "Edit", "Write", "NotebookEdit",
			}, f.args(t))
		})
	}
}

func TestRuntime_Invoke_ReadsTheReportAndTheTokens(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report), "the structured output is the Report")
	require.Equal(t, &driver.Tokens{Input: 1106, Output: 128}, res.Tokens,
		"the input tokens add up the uncached, cache creation and cache read tokens")
}

func TestRuntime_Invoke_ReturnsTheAbsenceOfTokens(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stdout string
	}{
		{"without usage", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"}}`},
		{"with a null usage", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"},"usage":null}`},
		{"with a usage without input tokens", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"},"usage":{"output_tokens":3}}`},
		{"with a usage without output tokens", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"},"usage":{"input_tokens":3}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, tt.stdout)

			res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.NoError(t, err)
			require.Nil(t, res.Tokens)
			require.JSONEq(t, `{"status":"done"}`, string(res.Report))
		})
	}
}

func TestRuntime_Invoke_WithoutStructuredOutputTheResultIsTheReport(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		stdout     string
		wantReport string
	}{
		{
			name:       "a result that is not JSON",
			stdout:     `{"type":"result","is_error":false,"result":"Listo, terminé.","usage":{"input_tokens":1,"output_tokens":2}}`,
			wantReport: "Listo, terminé.",
		},
		{
			name:       "a result with JSON",
			stdout:     `{"type":"result","is_error":false,"result":"{\"status\":\"maybe\"}","structured_output":null,"usage":{"input_tokens":1,"output_tokens":2}}`,
			wantReport: `{"status":"maybe"}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, tt.stdout)

			res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.NoError(t, err, "a Report out of schema is not an error of the adapter: the Driver validates it")
			require.Equal(t, tt.wantReport, string(res.Report))
			require.Equal(t, &driver.Tokens{Input: 1, Output: 2}, res.Tokens)
		})
	}
}

func TestRuntime_Invoke_ReturnsTheErrorsOfTheExecutable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		script  func(t *testing.T, f *fakeClaude)
		wantMsg []string
	}{
		{
			name:    "a non-zero exit code",
			script:  func(t *testing.T, f *fakeClaude) { t.Helper(); f.fail(t, 1, "Error: Invalid API key") },
			wantMsg: []string{"exit status 1", "Error: Invalid API key"},
		},
		{
			name: "a non-zero exit code with a JSON output",
			script: func(t *testing.T, f *fakeClaude) {
				t.Helper()
				f.respond(t, successOutput)
				f.fail(t, 2, "")
			},
			wantMsg: []string{"exit status 2"},
		},
		{
			name:    "an output that is not JSON",
			script:  func(t *testing.T, f *fakeClaude) { t.Helper(); f.respond(t, "no soy JSON") },
			wantMsg: []string{"salida ilegible"},
		},
		{
			name:    "an empty output",
			script:  func(*testing.T, *fakeClaude) {},
			wantMsg: []string{"salida ilegible"},
		},
		{
			name: "an output that says it is an error",
			script: func(t *testing.T, f *fakeClaude) {
				t.Helper()
				f.respond(t, `{"type":"result","subtype":"error_max_turns","is_error":true,"result":"Reached max turns","usage":{"input_tokens":1,"output_tokens":2}}`)
			},
			wantMsg: []string{"error_max_turns", "Reached max turns"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			tt.script(t, f)

			res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.Error(t, err)
			for _, msg := range tt.wantMsg {
				require.ErrorContains(t, err, msg)
			}
			require.Equal(t, driver.Response{}, res, "an error of the adapter carries no Report")
		})
	}
}

func TestRuntime_Invoke_RejectsAnUnknownRole(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)

	_, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.Role("tester")))

	require.ErrorContains(t, err, `"tester"`)
	require.False(t, f.called(), "claude does not run for an unknown Role")
}

func TestRuntime_Invoke_DoesNotApplyTheTimeoutOfTheInvocation(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	inv := invocation(t, driver.RoleImplementer)
	// The Driver applies the timeout: an Invocation.Timeout shorter than claude
	// takes to answer does not cut it.
	inv.Timeout = time.Nanosecond

	res, err := newRuntime(f).Invoke(t.Context(), inv)

	require.NoError(t, err)
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report))
}

func TestRuntime_Invoke_CutsTheProcessWhenTheDeadlineOfTheContextExpires(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	f.hang(t)
	inv := invocation(t, driver.RoleImplementer)
	inv.Timeout = time.Hour

	// Real clock: claude is a real process, which does not run in a synctest
	// bubble. The fake claude hangs for 30 seconds, so returning well before
	// that means the adapter cut it when the deadline the Driver set expired.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	start := time.Now()
	res, err := newRuntime(f).Invoke(ctx, inv)

	require.ErrorIs(t, err, context.DeadlineExceeded, "the Driver tells a timeout from the other errors")
	require.Equal(t, driver.Response{}, res)
	require.Less(t, time.Since(start), 10*time.Second)
	for _, name := range []string{"pid", "childpid"} {
		pid := f.pid(t, name)
		require.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) },
			5*time.Second, 50*time.Millisecond, "the process in %s is still alive", name)
	}
}

func TestRuntime_Invoke_CutsTheProcessWhenTheContextIsCanceled(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.hang(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() {
		// Real clock, as in TestRuntime_Invoke_CutsTheProcessWhenTheDeadlineOfTheContextExpires:
		// cancel once the fake claude started its child.
		for !f.started() {
			select {
			case <-ctx.Done():
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		cancel()
	}()

	start := time.Now()
	_, err := newRuntime(f).Invoke(ctx, invocation(t, driver.RoleImplementer))

	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, time.Since(start), 10*time.Second)
	pid := f.pid(t, "childpid")
	require.Eventually(t, func() bool { return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) },
		5*time.Second, 50*time.Millisecond, "the child of claude is still alive")
}

func TestRuntime_Invoke_PassesClaudeTheSchemaWithoutWhatItRefuses(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	inv := invocation(t, driver.RoleImplementer)
	// The validator of claude does not know draft 2020-12, and the API refuses
	// allOf, anyOf and oneOf at the top level of the schema. The Driver
	// validates the Report against the whole schema by itself.
	inv.Schema = []byte(`{
		"$schema": "https://json-schema.org/draft/2020-12/schema",
		"type": "object",
		"required": ["status"],
		"properties": {"status": {"enum": ["done", "blocked"]}},
		"allOf": [{"if": {"properties": {"status": {"const": "blocked"}}}, "then": {"required": ["blocked_reason"]}}],
		"anyOf": [{"required": ["status"]}],
		"oneOf": [{"required": ["status"]}]
	}`)

	_, err := newRuntime(f).Invoke(t.Context(), inv)

	require.NoError(t, err)
	args := f.args(t)
	i := slices.Index(args, "--json-schema")
	require.GreaterOrEqual(t, i, 0, "claude receives a schema")
	require.JSONEq(t, `{
		"type": "object",
		"required": ["status"],
		"properties": {"status": {"enum": ["done", "blocked"]}}
	}`, args[i+1])
}

func TestRuntime_Invoke_RejectsASchemaThatIsNotJSON(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	inv := invocation(t, driver.RoleImplementer)
	inv.Schema = []byte(`{"type":`)

	_, err := newRuntime(f).Invoke(t.Context(), inv)

	require.ErrorContains(t, err, "schema")
	require.False(t, f.called(), "claude does not run without a schema")
}
