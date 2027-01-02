package claudecli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/claudecli"
	"github.com/godoylucase/software-factory-poc/factory/driver"
)

const schema = `{"type":"object","required":["status"]}`

// successResult is the result event of claude -p --output-format stream-json
// for a Report with structured output and usage.
const successResult = `{"type":"result","subtype":"success","is_error":false,` +
	`"result":"{\"status\": \"done\"}","structured_output":{"status":"done","summary":"listo"},` +
	`"usage":{"input_tokens":6,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":128}}`

// successOutput is what claude -p --output-format stream-json --verbose prints
// for successResult: its events, one per line, with system events after the
// result, as claude 2.1.319 does.
const successOutput = `{"type":"system","subtype":"init","session_id":"s"}` + "\n" +
	`{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"git status"}}]}}` + "\n" +
	`{"type":"user","message":{"content":[{"type":"tool_result","content":"nothing to commit"}]}}` + "\n" +
	successResult + "\n" +
	`{"type":"system","subtype":"hook_response"}` + "\n"

// tokens are the tokens of an Attempt whose runtime reports the cache.
func tokens(uncached, cacheWrite, cacheRead, output int) *driver.Tokens {
	return &driver.Tokens{UncachedInput: uncached, CacheWrite: &cacheWrite, CacheRead: &cacheRead, Output: output}
}

// lines is a transcript that records what it receives.
type lines struct {
	mu  sync.Mutex
	buf bytes.Buffer
	// onLine, if set, runs after every write with what the transcript holds.
	onLine func(got string)
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.buf.Write(p)
	if l.onLine != nil {
		l.onLine(l.buf.String())
	}
	return len(p), nil
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

// failingWriter is a transcript that cannot be written.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("disco lleno") }

func newRuntime(f *fakeClaude) *claudecli.Runtime {
	return claudecli.New(driver.RuntimeConfig{Executable: f.path})
}

// invocation is a valid Invocation of role on a new worktree, which edits it
// if role does, as the Driver says.
func invocation(t *testing.T, role driver.Role) driver.Invocation {
	t.Helper()
	return driver.Invocation{
		Role:     role,
		Edits:    role.Edits(),
		Brief:    "## Role\n\nSos el Implementer.\n",
		Schema:   []byte(schema),
		Model:    "claude-opus-5-5",
		Effort:   "medium",
		Timeout:  time.Minute,
		Worktree: t.TempDir(),
	}
}

// TestRuntime_Invoke_TranslatesAnInvocationThatEdits checks that an
// Invocation with Edits lets claude edit the worktree and stage files with
// git add, whatever its Role: the Driver decides which Role edits.
func TestRuntime_Invoke_TranslatesAnInvocationThatEdits(t *testing.T) {
	t.Parallel()

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, successOutput)
			inv := invocation(t, role)
			inv.Edits = true

			_, err := newRuntime(f).Invoke(t.Context(), inv)

			require.NoError(t, err)
			require.Equal(t, []string{
				"-p",
				"--output-format", "stream-json", "--verbose",
				"--no-session-persistence",
				"--strict-mcp-config",
				"--setting-sources", "project",
				"--plugin-dir", pluginInstallPath,
				"--model", "claude-opus-5-5",
				"--effort", "medium",
				"--settings", `{"showThinkingSummaries":true}`,
				"--json-schema", schema,
				"--permission-prompts", "none",
				"--permission-mode", "acceptEdits",
				"--allowedTools", "Skill", "Agent", "Bash(make)", "Bash(make *)",
				"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)",
				"Bash(git log)", "Bash(git log *)", "Bash(git show)", "Bash(git show *)",
				"Bash(git merge-base *)", "Bash(git add *)",
				"--disallowedTools", "Bash(git commit *)", "Bash(git checkout *)", "Bash(git switch *)",
				"Bash(git reset *)", "Bash(git stash *)", "Bash(git merge *)", "Bash(git rebase *)",
				"Bash(git push *)", "Bash(gh *)", "ScheduleWakeup",
			}, f.args(t))
			require.Equal(t, inv.Brief, f.stdin(t), "the Brief travels whole as the prompt, on stdin")
			worktree, err := filepath.EvalSymlinks(inv.Worktree)
			require.NoError(t, err)
			require.Equal(t, worktree, f.cwd(t), "claude runs in the worktree")
		})
	}
}

// TestRuntime_Invoke_AnInvocationThatDoesNotEditCannotEditFilesNorRunMake
// checks that an Invocation without Edits keeps claude from editing files,
// from staging them with git add and from running make, whatever its Role: the
// Driver runs the Gate.
func TestRuntime_Invoke_AnInvocationThatDoesNotEditCannotEditFilesNorRunMake(t *testing.T) {
	t.Parallel()

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, successOutput)
			inv := invocation(t, role)
			inv.Edits = false
			inv.Model, inv.Effort = "claude-sonnet-5-5", "high"

			_, err := newRuntime(f).Invoke(t.Context(), inv)

			require.NoError(t, err)
			require.Equal(t, []string{
				"-p",
				"--output-format", "stream-json", "--verbose",
				"--no-session-persistence",
				"--strict-mcp-config",
				"--setting-sources", "project",
				"--plugin-dir", pluginInstallPath,
				"--model", "claude-sonnet-5-5",
				"--effort", "high",
				"--settings", `{"showThinkingSummaries":true}`,
				"--json-schema", schema,
				"--permission-prompts", "none",
				"--permission-mode", "dontAsk",
				"--allowedTools", "Skill", "Agent",
				"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)",
				"Bash(git log)", "Bash(git log *)", "Bash(git show)", "Bash(git show *)",
				"Bash(git merge-base *)",
				"--disallowedTools", "Bash(git commit *)", "Bash(git checkout *)", "Bash(git switch *)",
				"Bash(git reset *)", "Bash(git stash *)", "Bash(git merge *)", "Bash(git rebase *)",
				"Bash(git push *)", "Bash(gh *)", "ScheduleWakeup", "Edit", "Write", "NotebookEdit",
			}, f.args(t))
		})
	}
}

// flagValue returns the value that follows flag in args, and whether flag is
// there.
func flagValue(args []string, flag string) (string, bool) {
	i := slices.Index(args, flag)
	if i < 0 || i+1 >= len(args) {
		return "", i >= 0
	}
	return args[i+1], true
}

func TestRuntime_Invoke_ListsThePluginsInTheWorktree(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	inv := invocation(t, driver.RoleImplementer)

	_, err := newRuntime(f).Invoke(t.Context(), inv)

	require.NoError(t, err)
	worktree, err := filepath.EvalSymlinks(inv.Worktree)
	require.NoError(t, err)
	require.Equal(t, worktree, f.pluginCwd(t), "the plugins of the scopes of the project count")
}

func TestRuntime_Invoke_PassesThePluginDirOfTheEnabledPlugin(t *testing.T) {
	t.Parallel()
	tested := claudecli.TestedPluginVersion
	tests := []struct {
		name    string
		plugins string
		want    string
	}{
		{
			name: "the only enabled entry",
			plugins: `[{"id":"other@market","version":"1.0.0","enabled":true,"installPath":"/other"},` +
				`{"id":"mattpocock-skills@mattpocock","version":"1.0.0","scope":"project","enabled":false,"installPath":"/disabled"},` +
				`{"id":"mattpocock-skills@mattpocock","version":"2.0.0","scope":"user","enabled":true,"installPath":"/enabled"}]`,
			want: "/enabled",
		},
		{
			name: "the tested version among two enabled entries",
			plugins: `[{"id":"mattpocock-skills@mattpocock","version":"2.0.0","scope":"project","enabled":true,"installPath":"/newer"},` +
				`{"id":"mattpocock-skills@mattpocock","version":"` + tested + `","scope":"user","enabled":true,"installPath":"/tested"}]`,
			want: "/tested",
		},
		{
			name: "the first of two enabled entries without the tested version",
			plugins: `[{"id":"mattpocock-skills@mattpocock","version":"2.0.0","scope":"project","enabled":true,"installPath":"/first"},` +
				`{"id":"mattpocock-skills@mattpocock","version":"3.0.0","scope":"user","enabled":true,"installPath":"/second"}]`,
			want: "/first",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.plugins(t, tt.plugins)
			f.respond(t, successOutput)

			_, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.NoError(t, err)
			got, ok := flagValue(f.args(t), "--plugin-dir")
			require.True(t, ok, "claude receives the plugin explicitly")
			require.Equal(t, tt.want, got)
		})
	}
}

func TestRuntime_Invoke_StopsWithoutAnEnabledPlugin(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		plugins string
		// fails makes `plugin list --json` exit with 1.
		fails   bool
		wantMsg string
	}{
		{name: "not installed", plugins: `[{"id":"other@market","version":"1.0.0","enabled":true,"installPath":"/other"}]`, wantMsg: "mattpocock-skills"},
		{name: "disabled", plugins: `[{"id":"mattpocock-skills@mattpocock","version":"1.3.1","enabled":false,"installPath":"/p"}]`, wantMsg: "mattpocock-skills"},
		{name: "enabled without installPath", plugins: `[{"id":"mattpocock-skills@mattpocock","version":"1.3.1","enabled":true}]`, wantMsg: "installPath"},
		{name: "an unreadable list", plugins: `no es json`, wantMsg: "plugins"},
		{name: "a failing claude", fails: true, wantMsg: "unknown command plugin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.plugins(t, tt.plugins)
			if tt.fails {
				f.failPlugins(t, 1, "unknown command plugin")
			}
			f.respond(t, successOutput)

			res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.ErrorContains(t, err, tt.wantMsg)
			_, retry := errors.AsType[*driver.RetryableError](err)
			require.False(t, retry, "every Attempt would repeat it")
			require.Equal(t, driver.Response{}, res)
			require.False(t, f.called(), "claude does not run the Atomic Agent without the plugin")
		})
	}
}

func TestRuntime_Invoke_PassesTheMCPConfigOfTheWorktree(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// relative makes the Worktree relative to the working directory of the
		// test.
		relative bool
	}{
		{name: "an absolute worktree"},
		{name: "a relative worktree", relative: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, successOutput)
			inv := invocation(t, driver.RoleImplementer)
			mcp := filepath.Join(inv.Worktree, claudecli.MCPConfigFile)
			require.NoError(t, os.WriteFile(mcp, []byte(`{"mcpServers":{}}`), 0o600))
			if tt.relative {
				wd, err := os.Getwd()
				require.NoError(t, err)
				inv.Worktree, err = filepath.Rel(wd, inv.Worktree)
				require.NoError(t, err)
				require.False(t, filepath.IsAbs(inv.Worktree))
			}

			_, err := newRuntime(f).Invoke(t.Context(), inv)

			require.NoError(t, err)
			got, ok := flagValue(f.args(t), "--mcp-config")
			require.True(t, ok, "the MCP servers of the client reach the Atomic Agent")
			require.Equal(t, mcp, got, "the absolute path of the .mcp.json of the worktree")
			require.Contains(t, f.args(t), "--strict-mcp-config", "only the MCP servers of the client")
		})
	}
}

func TestRuntime_Invoke_WithoutMCPConfigTheAgentRunsWithoutMCP(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)

	_, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.NotContains(t, f.args(t), "--mcp-config")
	require.Contains(t, f.args(t), "--strict-mcp-config", "not even the MCP servers of the user")
}

func TestRuntime_Invoke_ReadsTheReportAndTheTokens(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report), "the structured output is the Report")
	require.Equal(t, tokens(6, 100, 1000, 128), res.Tokens,
		"the uncached, cache creation and cache read tokens, each on its own")
}

func TestRuntime_Invoke_ReadsTheTurnsAndTheToolsOfTheStream(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	// stream-json sends one assistant event per block of content: a message
	// with two tool_use blocks comes as two events, and a block of text as
	// another one. num_turns is in the result event.
	f.respond(t, `{"type":"system","subtype":"init","session_id":"s"}`+"\n"+
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"Miro el repo."}]}}`+"\n"+
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{}}]}}`+"\n"+
		`{"type":"assistant","message":{"id":"m1","content":[{"type":"tool_use","id":"t2","name":"Read","input":{}}]}}`+"\n"+
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1"}]}}`+"\n"+
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t2"}]}}`+"\n"+
		`{"type":"assistant","message":{"id":"m2","content":[{"type":"tool_use","id":"t3","name":"Bash","input":{}}]}}`+"\n"+
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t3"}]}}`+"\n"+
		`{"type":"result","subtype":"success","is_error":false,"num_turns":4,"result":"{\"status\": \"done\"}",`+
		`"usage":{"input_tokens":1,"output_tokens":2}}`+"\n")

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.Equal(t, new(4), res.Turns, "the num_turns of the result event")
	require.Equal(t, map[string]int{"Bash": 2, "Read": 1}, res.Tools, "one tool_use per block, by name")
}

func TestRuntime_Invoke_WithoutToolsTheToolsAreNoneAndWithoutNumTurnsTheTurnsAreUnknown(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successResult+"\n")

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.Nil(t, res.Turns, "a result without num_turns does not report the turns")
	require.Equal(t, map[string]int{}, res.Tools, "the stream says no tool was used")
}

func TestRuntime_Invoke_WritesEveryEventInTheTranscript(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	inv := invocation(t, driver.RoleImplementer)
	transcript := &lines{}
	inv.Transcript = transcript

	res, err := newRuntime(f).Invoke(t.Context(), inv)

	require.NoError(t, err)
	require.Equal(t, successOutput, transcript.String(), "every line, in order")
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report), "the result event is not the last line")
}

func TestRuntime_Invoke_WritesEachEventInTheTranscriptAsItArrives(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	first := `{"type":"system","subtype":"init"}` + "\n"
	// The fake claude prints first and does not go on until the transcript
	// receives it. It waits on the real clock: it is a separate process, which
	// does not advance with the fake clock of synctest.
	f.write(t, "first", first)
	f.write(t, "await", "")
	f.respond(t, successResult+"\n")
	inv := invocation(t, driver.RoleImplementer)
	// onLine runs in the goroutine that copies the standard output of claude,
	// where require cannot stop the test, so it hands its error to the test.
	goErr := make(chan error, 1)
	transcript := &lines{onLine: func(got string) {
		if got == first {
			goErr <- os.WriteFile(filepath.Join(f.dir, "go"), nil, 0o600)
		}
	}}
	inv.Transcript = transcript

	res, err := newRuntime(f).Invoke(t.Context(), inv)

	select {
	case err := <-goErr:
		require.NoError(t, err, "the transcript lets claude go on")
	default:
		require.Fail(t, "the transcript did not receive the first event alone")
	}
	require.NoError(t, err, "claude went on because the transcript received its first event before it ended")
	require.Equal(t, first+successResult+"\n", transcript.String())
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report))
}

func TestRuntime_Invoke_TheLastResultEventCounts(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, `{"type":"result","is_error":false,"result":"","structured_output":{"status":"blocked"},"usage":{"input_tokens":1,"output_tokens":1}}`+"\n"+
		`{"type":"assistant"}`+"\n"+successOutput)

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report))
	require.Equal(t, tokens(6, 100, 1000, 128), res.Tokens)
}

func TestRuntime_Invoke_AResultInProseDoesNotHideAnEarlierStructuredOutput(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	// claude 2.1.319 gives the role one more turn when a background subagent
	// ends after the structured output, and that turn may end in prose.
	f.respond(t, `{"type":"result","is_error":false,"result":"","structured_output":{"status":"blocked"},"usage":{"input_tokens":1,"output_tokens":1}}`+"\n"+
		`{"type":"result","is_error":false,"result":"","structured_output":{"status":"done","summary":"listo"},"usage":{"input_tokens":2,"output_tokens":2}}`+"\n"+
		`{"type":"assistant"}`+"\n"+
		`{"type":"result","is_error":false,"result":"La revisión terminó.","usage":{"input_tokens":3,"output_tokens":4}}`+"\n")

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleReviewer))

	require.NoError(t, err)
	require.JSONEq(t, `{"status":"done","summary":"listo"}`, string(res.Report),
		"the last structured output is the Report, not the prose of a later result")
	require.Equal(t, tokens(3, 0, 0, 4), res.Tokens, "the tokens are still those of the last result")
}

// modelUsageResult is a result event of claude 2.1.319 for an Attempt whose
// subagent used another model: usage leaves out the subagent and modelUsage
// carries what the whole invocation consumed, by model.
const modelUsageResult = `{"type":"result","subtype":"success","is_error":false,"result":"","structured_output":{"status":"done"},` +
	`"usage":{"input_tokens":6,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":128},` +
	`"modelUsage":{` +
	`"claude-opus-5-5":{"inputTokens":10,"outputTokens":200,"cacheReadInputTokens":3000,"cacheCreationInputTokens":400},` +
	`"claude-haiku-5-5":{"inputTokens":5,"outputTokens":7,"cacheReadInputTokens":60,"cacheCreationInputTokens":0}}}`

func TestRuntime_Invoke_TheTokensAddUpEveryModelOfTheInvocation(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, modelUsageResult+"\n")

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.Equal(t, tokens(10+5, 400+0, 3000+60, 200+7), res.Tokens,
		"modelUsage, subagents included, and not usage: each kind of input added up on its own")
}

func TestRuntime_Invoke_TheModelUsageOfTheLastResultEventCounts(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, `{"type":"result","is_error":false,"result":"","structured_output":{"status":"blocked"},`+
		`"usage":{"input_tokens":1,"output_tokens":1},`+
		`"modelUsage":{"claude-opus-5-5":{"inputTokens":50000,"outputTokens":900,"cacheReadInputTokens":0,"cacheCreationInputTokens":0}}}`+"\n"+
		`{"type":"assistant"}`+"\n"+modelUsageResult+"\n")

	res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.NoError(t, err)
	require.Equal(t, tokens(15, 400, 3060, 207), res.Tokens,
		"the last modelUsage already carries the whole invocation: the earlier one does not add up")
}

func TestRuntime_Invoke_WithoutModelUsageTheTokensComeFromUsage(t *testing.T) {
	t.Parallel()

	usage := `"usage":{"input_tokens":6,"cache_creation_input_tokens":100,"cache_read_input_tokens":1000,"output_tokens":128}`
	tests := []struct {
		name   string
		stdout string
	}{
		{"without modelUsage", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"},` + usage + `}`},
		{"with a null modelUsage", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"},` + usage + `,"modelUsage":null}`},
		{"with an empty modelUsage", `{"type":"result","is_error":false,"result":"","structured_output":{"status":"done"},` + usage + `,"modelUsage":{}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, tt.stdout)

			res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.NoError(t, err)
			require.Equal(t, tokens(6, 100, 1000, 128), res.Tokens)
		})
	}
}

func TestRuntime_Invoke_ATranscriptThatFailsDoesNotChangeTheResponse(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stdout string
		// exit is the exit code of claude.
		exit      int
		wantErr   bool
		wantRetry bool
	}{
		{name: "a Report", stdout: successOutput},
		{
			name:      "a retryable error",
			stdout:    `{"type":"result","subtype":"success","is_error":true,"api_error_status":529,"result":"Overloaded","usage":{"input_tokens":5,"output_tokens":6}}` + "\n",
			exit:      1,
			wantErr:   true,
			wantRetry: true,
		},
		{name: "an output without a result", stdout: `{"type":"assistant"}` + "\n", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, tt.stdout)
			if tt.exit != 0 {
				f.fail(t, tt.exit, "")
			}
			inv := invocation(t, driver.RoleImplementer)
			want, errWithoutTranscript := newRuntime(f).Invoke(t.Context(), inv)
			inv.Transcript = failingWriter{}

			got, err := newRuntime(f).Invoke(t.Context(), inv)

			require.Equal(t, want, got)
			require.Equal(t, tt.wantErr, err != nil, "error: %v", err)
			require.Equal(t, fmt.Sprint(errWithoutTranscript), fmt.Sprint(err))
			_, retry := errors.AsType[*driver.RetryableError](err)
			require.Equal(t, tt.wantRetry, retry)
		})
	}
}

func TestRuntime_Invoke_KeepsTheTranscriptWhenTheProcessIsCut(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	first := `{"type":"assistant","message":{"content":[{"type":"text","text":"Leo el código."}]}}` + "\n"
	f.write(t, "first", first)
	f.respond(t, successOutput)
	f.hang(t)
	inv := invocation(t, driver.RoleImplementer)
	transcript := &lines{}
	inv.Transcript = transcript

	// Real clock, as in TestRuntime_Invoke_CutsTheProcessWhenTheDeadlineOfTheContextExpires.
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	_, err := newRuntime(f).Invoke(ctx, inv)

	require.ErrorIs(t, err, context.DeadlineExceeded)
	require.Equal(t, first, transcript.String(), "what claude wrote before the timeout")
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
			require.Equal(t, tokens(1, 0, 0, 2), res.Tokens)
		})
	}
}

func TestRuntime_Invoke_ReturnsTheErrorsOfTheExecutable(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		stdout string
		// exit is the exit code of claude, with stderr.
		exit    int
		stderr  string
		wantMsg []string
		// wantRetry says that another Attempt might return the Report.
		wantRetry  bool
		wantTokens *driver.Tokens
	}{
		{
			// claude 2.1.319 with an invalid --json-schema.
			name:    "a non-zero exit code without output",
			exit:    1,
			stderr:  "Error: --json-schema is not a valid JSON Schema",
			wantMsg: []string{"exit status 1", "Error: --json-schema is not a valid JSON Schema"},
		},
		{
			name:    "an output that is not JSON",
			stdout:  "no soy JSON",
			wantMsg: []string{"salida ilegible"},
		},
		{
			name:    "an output that is not JSON with a non-zero exit code",
			stdout:  "no soy JSON",
			exit:    3,
			stderr:  "Error: algo",
			wantMsg: []string{"salida ilegible", "exit status 3", "Error: algo"},
		},
		{
			name:    "an empty output",
			wantMsg: []string{"salida ilegible"},
		},
		{
			name:    "a JSON output that is not an object",
			stdout:  `["no","soy","un","resultado"]`,
			exit:    1,
			stderr:  "Error: algo",
			wantMsg: []string{"salida ilegible", "exit status 1", "Error: algo"},
		},
		{
			name:    "a null output with a non-zero exit code",
			stdout:  `null`,
			exit:    1,
			stderr:  "Error: algo",
			wantMsg: []string{"salida ilegible", "exit status 1", "Error: algo"},
		},
		{
			name:    "an empty object with a non-zero exit code",
			stdout:  `{}`,
			exit:    1,
			stderr:  "Error: algo",
			wantMsg: []string{"salida ilegible", "exit status 1", "Error: algo"},
		},
		{
			name:    "an object that is not a result of claude",
			stdout:  `{"type":"assistant","is_error":true,"result":"boom","usage":{"input_tokens":1,"output_tokens":2}}`,
			exit:    1,
			wantMsg: []string{"salida ilegible", "exit status 1"},
		},
		{
			name: "a stream of events without a result",
			stdout: `{"type":"system","subtype":"init"}` + "\n" +
				`{"type":"assistant","message":{"content":[]}}` + "\n",
			wantMsg: []string{"salida ilegible", "result"},
		},
		{
			name:    "an empty object with a zero exit code",
			stdout:  `{}`,
			wantMsg: []string{"salida ilegible"},
		},
		{
			// claude 2.1.319 with a model that does not exist.
			name: "an API error 404",
			stdout: `{"type":"result","subtype":"success","is_error":true,"api_error_status":404,"terminal_reason":"api_error",` +
				`"result":"There's an issue with the selected model (claude-nope).","usage":{"input_tokens":0,"output_tokens":0}}`,
			exit:       1,
			wantMsg:    []string{"404", "There's an issue with the selected model (claude-nope).", "exit status 1"},
			wantTokens: tokens(0, 0, 0, 0),
		},
		{
			name:       "an API error 400",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":400,"result":"Bad request","usage":{"input_tokens":1,"output_tokens":2}}`,
			exit:       1,
			wantMsg:    []string{"400", "Bad request", "exit status 1"},
			wantTokens: tokens(1, 0, 0, 2),
		},
		{
			name:       "an API error 499",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":499,"result":"Client closed","usage":{"input_tokens":2,"output_tokens":3}}`,
			exit:       1,
			wantMsg:    []string{"499", "Client closed", "exit status 1"},
			wantTokens: tokens(2, 0, 0, 3),
		},
		{
			name:       "an API error 500",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":500,"result":"Internal error","usage":{"input_tokens":4,"output_tokens":5}}`,
			exit:       1,
			wantMsg:    []string{"500", "Internal error", "exit status 1"},
			wantRetry:  true,
			wantTokens: tokens(4, 0, 0, 5),
		},
		{
			name:       "an API error 401",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":401,"result":"Invalid API key","usage":{"input_tokens":1,"output_tokens":2}}`,
			exit:       1,
			wantMsg:    []string{"401", "Invalid API key"},
			wantTokens: tokens(1, 0, 0, 2),
		},
		{
			name:       "an API error 408",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":408,"result":"Request timeout","usage":{"input_tokens":1,"output_tokens":2}}`,
			exit:       1,
			wantMsg:    []string{"408", "Request timeout"},
			wantRetry:  true,
			wantTokens: tokens(1, 0, 0, 2),
		},
		{
			name:       "an API error 429",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"result":"Rate limited","usage":{"input_tokens":3,"output_tokens":4}}`,
			exit:       1,
			wantMsg:    []string{"429", "Rate limited"},
			wantRetry:  true,
			wantTokens: tokens(3, 0, 0, 4),
		},
		{
			name:       "an API error 5xx",
			stdout:     `{"type":"result","subtype":"success","is_error":true,"api_error_status":529,"result":"Overloaded","usage":{"input_tokens":5,"output_tokens":6}}`,
			exit:       1,
			wantMsg:    []string{"529", "Overloaded"},
			wantRetry:  true,
			wantTokens: tokens(5, 0, 0, 6),
		},
		{
			name:       "an error without status",
			stdout:     `{"type":"result","subtype":"error_max_turns","is_error":true,"result":"Reached max turns","usage":{"input_tokens":1,"output_tokens":2}}`,
			wantMsg:    []string{"error_max_turns", "Reached max turns"},
			wantRetry:  true,
			wantTokens: tokens(1, 0, 0, 2),
		},
		{
			name:       "a non-zero exit code with a JSON output",
			stdout:     successOutput,
			exit:       2,
			wantMsg:    []string{"exit status 2"},
			wantRetry:  true,
			wantTokens: tokens(6, 100, 1000, 128),
		},
		{
			name: "an error with modelUsage",
			stdout: `{"type":"result","subtype":"error_max_turns","is_error":true,"result":"Reached max turns",` +
				`"usage":{"input_tokens":1,"output_tokens":2},` +
				`"modelUsage":{"claude-opus-5-5":{"inputTokens":30,"outputTokens":4,"cacheReadInputTokens":500,"cacheCreationInputTokens":70},` +
				`"claude-haiku-5-5":{"inputTokens":8,"outputTokens":1,"cacheReadInputTokens":0,"cacheCreationInputTokens":0}}}`,
			wantMsg:    []string{"error_max_turns", "Reached max turns"},
			wantRetry:  true,
			wantTokens: tokens(30+8, 70, 500, 5),
		},
		{
			// claude 2.1.319 with a model that does not exist.
			name: "an API error 404 with an empty modelUsage",
			stdout: `{"type":"result","subtype":"success","is_error":true,"api_error_status":404,` +
				`"result":"There's an issue with the selected model (claude-nope).","usage":{"input_tokens":0,"output_tokens":0},"modelUsage":{}}`,
			exit:       1,
			wantMsg:    []string{"404"},
			wantTokens: tokens(0, 0, 0, 0),
		},
		{
			name:      "an error without usage",
			stdout:    `{"type":"result","subtype":"error_during_execution","is_error":true,"result":"boom"}`,
			wantMsg:   []string{"error_during_execution", "boom"},
			wantRetry: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			if tt.stdout != "" {
				f.respond(t, tt.stdout)
			}
			if tt.exit != 0 {
				f.fail(t, tt.exit, tt.stderr)
			}

			res, err := newRuntime(f).Invoke(t.Context(), invocation(t, driver.RoleImplementer))

			require.Error(t, err)
			for _, msg := range tt.wantMsg {
				require.ErrorContains(t, err, msg)
			}
			_, retry := errors.AsType[*driver.RetryableError](err)
			require.Equal(t, tt.wantRetry, retry, "another Attempt might return the Report")
			require.Equal(t, driver.Response{Tokens: tt.wantTokens}, res, "an error of the adapter carries no Report, only its tokens")
		})
	}
}

func TestRuntime_Invoke_StopsWhenClaudeDoesNotStart(t *testing.T) {
	t.Parallel()
	rt := claudecli.New(driver.RuntimeConfig{Executable: filepath.Join(t.TempDir(), "claude")})

	res, err := rt.Invoke(t.Context(), invocation(t, driver.RoleImplementer))

	require.Error(t, err)
	_, retry := errors.AsType[*driver.RetryableError](err)
	require.False(t, retry, "every Attempt would repeat it")
	require.Equal(t, driver.Response{}, res)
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

func TestRuntime_Invoke_CutsTheChildrenOfClaudeInAProcessGroupOfTheirOwn(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		// signal is what the fake claude does with the signal that cuts it;
		// empty for the default action of the shell, which ends it.
		signal string
	}{
		{name: "claude ends with the signal"},
		{name: "claude exits with 0 and a result event", signal: "exit"},
		{name: "claude ignores the signal", signal: "ignore"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeClaude(t)
			f.respond(t, successOutput)
			f.detach(t)
			if tt.signal != "" {
				f.onSignal(t, tt.signal)
			}
			f.hang(t)

			// Real clock, as in TestRuntime_Invoke_CutsTheProcessWhenTheDeadlineOfTheContextExpires.
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			start := time.Now()
			res, err := newRuntime(f).Invoke(ctx, invocation(t, driver.RoleImplementer))

			require.ErrorIs(t, err, context.DeadlineExceeded, "a cut Attempt is a timeout however claude exits")
			require.Equal(t, driver.Response{}, res)
			require.Less(t, time.Since(start), 15*time.Second, "Invoke returns in a bounded time")
			pid, child := f.pid(t, "pid"), f.pid(t, "childpid")
			require.NotEqual(t, pid, f.pid(t, "childpgid"), "the child runs in a process group of its own")
			for _, p := range []int{pid, child} {
				require.ErrorIs(t, syscall.Kill(p, 0), syscall.ESRCH, "process %d is still alive when Invoke returns", p)
			}
			if tt.signal == "exit" {
				// The fake claude takes half a second to handle the signal: an
				// adapter that killed it outright would leave no trace.
				require.True(t, f.signaled(), "claude gets a signal it can handle and time to end")
			}
		})
	}
}

// exitedContext is a context whose deadline passes once the fake claude
// started, while its Done channel never closes. It stands for a deadline that
// expires as claude exits on its own, when Invoke may see claude exit before
// it sees ctx end.
type exitedContext struct {
	context.Context
	f *fakeClaude
}

func (c exitedContext) Done() <-chan struct{} { return nil }

func (c exitedContext) Err() error {
	if c.f.called() {
		return context.DeadlineExceeded
	}
	return nil
}

func TestRuntime_Invoke_CutsWhenTheContextEndsAsClaudeExits(t *testing.T) {
	t.Parallel()
	f := newFakeClaude(t)
	f.respond(t, successOutput)
	f.leave(t)

	res, err := newRuntime(f).Invoke(exitedContext{Context: t.Context(), f: f}, invocation(t, driver.RoleImplementer))

	require.ErrorIs(t, err, context.DeadlineExceeded, "an Attempt whose context ended is a cut even if claude exits with 0")
	require.Equal(t, driver.Response{}, res)
	child := f.pid(t, "childpid")
	require.ErrorIs(t, syscall.Kill(child, 0), syscall.ESRCH, "the child of claude is still alive when Invoke returns")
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
