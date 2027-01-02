// Package claudecli is the real runtime of the Driver: an adapter of
// driver.Runtime that invokes each Atomic Agent with `claude -p`.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

var _ driver.Runtime = (*Runtime)(nil)

// Runtime is a driver.Runtime that runs claude in headless mode.
type Runtime struct {
	executable string
}

// New returns a Runtime that runs the claude at cfg.Executable (looked up in
// PATH if it has no slash).
func New(cfg driver.RuntimeConfig) *Runtime {
	return &Runtime{executable: cfg.Executable}
}

// readOnlyGit are the git commands every Role may run.
var readOnlyGit = []string{
	"Bash(git status)", "Bash(git status *)", "Bash(git diff)", "Bash(git diff *)",
	"Bash(git log)", "Bash(git log *)", "Bash(git show)", "Bash(git show *)",
	"Bash(git merge-base *)",
}

// forbidden are the side effects no Role may have. The Driver checks them
// after every Attempt: these rules are an extra defense, not the control.
var forbidden = []string{
	"Bash(git commit *)", "Bash(git checkout *)", "Bash(git switch *)",
	"Bash(git reset *)", "Bash(git stash *)", "Bash(git merge *)", "Bash(git rebase *)",
	"Bash(git push *)", "Bash(gh *)",
}

// singlePass are the tools no Role needs, because an Atomic Agent answers in a
// single pass: a wakeup gives it another turn after its Report, and that turn
// may end in a partial Report or in prose.
var singlePass = []string{"ScheduleWakeup"}

// permissions are the permission mode and the tool rules of an Atomic Agent.
type permissions struct {
	mode       string
	allowed    []string
	disallowed []string
}

// skills are the tools every Role may use besides git: its skills and its
// subagents.
var skills = []string{"Skill", "Agent"}

// runMake is make, which runs code with every permission of whoever launches
// the Driver. Only an Atomic Agent that edits runs it: the Driver runs the
// Gate for the others.
var runMake = []string{"Bash(make)", "Bash(make *)"}

// stageGit is git add, with which an Atomic Agent that edits marks a merge
// conflict resolved. Its prompt says when to use it.
var stageGit = []string{"Bash(git add *)"}

// editing are the permissions of an Atomic Agent that edits the worktree: it
// runs make, reads git and stages files.
var editing = permissions{
	mode:       "acceptEdits",
	allowed:    slices.Concat(skills, runMake, readOnlyGit, stageGit),
	disallowed: slices.Concat(forbidden, singlePass),
}

// readOnly are the permissions of an Atomic Agent that does not edit the
// worktree: it reads git and does not run make. dontAsk denies whatever is
// not allowed.
var readOnly = permissions{
	mode:       "dontAsk",
	allowed:    slices.Concat(skills, readOnlyGit),
	disallowed: slices.Concat(forbidden, singlePass, []string{"Edit", "Write", "NotebookEdit"}),
}

// refusedKeywords are the top-level keywords of a schema that claude refuses:
// its validator does not know $schema of draft 2020-12, and the API does not
// take allOf, anyOf or oneOf at the top level.
var refusedKeywords = []string{"$schema", "allOf", "anyOf", "oneOf"}

// claudeSchema returns the schema of the Report without the keywords claude
// refuses. What it drops does not get lost: the Driver validates the Report
// against the whole schema.
func claudeSchema(schema []byte) ([]byte, error) {
	var keywords map[string]json.RawMessage
	if err := json.Unmarshal(schema, &keywords); err != nil {
		return nil, fmt.Errorf("el schema del Report es ilegible: %w", err)
	}
	dropped := false
	for _, k := range refusedKeywords {
		if _, ok := keywords[k]; ok {
			delete(keywords, k)
			dropped = true
		}
	}
	if !dropped {
		return schema, nil
	}
	out, err := json.Marshal(keywords)
	if err != nil {
		return nil, fmt.Errorf("el schema del Report no se pudo reescribir: %w", err)
	}
	return out, nil
}

// isolation returns the flags that keep an Atomic Agent that runs in dir away
// from the personal configuration of whoever launches the Driver: no MCP
// servers but those of the .mcp.json of dir, if there is one; only the
// settings of the project, so neither the plugins, the hooks nor the CLAUDE.md
// of the user; and the plugin mattpocock-skills, explicit from where this
// claude installed it, so the Roles still invoke its skills by name.
func (r *Runtime) isolation(ctx context.Context, dir string) ([]string, error) {
	pluginDir, err := activePluginDir(ctx, r.executable, dir)
	if err != nil {
		return nil, err
	}
	flags := []string{
		"--strict-mcp-config",
		"--setting-sources", "project",
		"--plugin-dir", pluginDir,
	}
	mcp, ok, err := mcpConfigPath(dir)
	if err != nil {
		return nil, err
	}
	if ok {
		flags = append(flags, "--mcp-config", mcp)
	}
	return flags, nil
}

// thinkingSummaries are the settings that ask claude for the summarized
// reasoning: without them the API omits it, and the thinking blocks of the
// transcript arrive with their signature and no text.
const thinkingSummaries = `{"showThinkingSummaries":true}`

// waitDelay is how long Invoke waits for the output of claude once claude has
// exited: a descendant that keeps the output open does not hold Invoke longer.
const waitDelay = 5 * time.Second

// Invoke implements driver.Runtime. The Brief goes whole on the standard input
// and claude runs in inv.Worktree, isolated as isolation says. Without an
// enabled plugin mattpocock-skills, Invoke does not launch claude and returns
// an error every Attempt would repeat. The Driver applies the timeout through ctx,
// so Invoke does not apply inv.Timeout: when ctx is done, it ends claude and
// every process it started, as cut says, and returns once none of them is
// alive. Its error then wraps the error of ctx (context.DeadlineExceeded on a
// timeout), even if claude exits with 0 or writes a result event. Otherwise it
// reads the output of claude whatever its exit code, as parse says.
func (r *Runtime) Invoke(ctx context.Context, inv driver.Invocation) (driver.Response, error) {
	perms := readOnly
	if inv.Edits {
		perms = editing
	}
	schema, err := claudeSchema(inv.Schema)
	if err != nil {
		return driver.Response{}, fmt.Errorf("claude (%s): %w", inv.Role, err)
	}
	isolation, err := r.isolation(ctx, inv.Worktree)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return driver.Response{}, fmt.Errorf("claude (%s): no se lanzó el proceso: %w", inv.Role, ctxErr)
		}
		return driver.Response{}, fmt.Errorf("claude (%s): %w", inv.Role, err)
	}
	args := make([]string, 0, 19+len(isolation)+len(perms.allowed)+len(perms.disallowed))
	args = append(args,
		"-p",
		"--output-format", "stream-json", "--verbose",
		"--no-session-persistence",
	)
	args = append(args, isolation...)
	args = append(args,
		"--model", inv.Model,
		"--effort", inv.Effort,
		"--settings", thinkingSummaries,
		"--json-schema", string(schema),
		"--permission-prompts", "none",
		"--permission-mode", perms.mode,
	)
	args = append(args, "--allowedTools")
	args = append(args, perms.allowed...)
	args = append(args, "--disallowedTools")
	args = append(args, perms.disallowed...)

	if err := ctx.Err(); err != nil {
		return driver.Response{}, fmt.Errorf("claude (%s): no se lanzó el proceso: %w", inv.Role, err)
	}
	cmd := exec.Command(r.executable, args...) //nolint:gosec,noctx // the config chooses the executable and the Driver the arguments; cut applies ctx
	cmd.Dir = inv.Worktree
	// claude runs in its own process group, which receives the signal that
	// cuts it.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = waitDelay
	cmd.Stdin = strings.NewReader(inv.Brief)
	stdout := &events{transcript: inv.Transcript, tools: map[string]int{}}
	if stdout.transcript == nil {
		stdout.transcript = io.Discard
	}
	var stderr bytes.Buffer
	cmd.Stdout = stdout
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return parse(inv.Role, nil, nil, err, "")
	}
	exited := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		close(exited)
		done <- err
	}()
	select {
	case runErr := <-done:
		// ctx may end as claude exits on its own, and select may then see
		// claude exit first: the Attempt is still a cut.
		if ctx.Err() == nil {
			stdout.flush()
			res, err := parse(inv.Role, stdout.result, stdout.report, runErr, strings.TrimSpace(stderr.String()))
			if err == nil {
				res.Tools = stdout.tools
			}
			return res, err
		}
		// The cut still kills what claude left in its process group.
		cut(context.WithoutCancel(ctx), cmd.Process.Pid, exited)
	case <-ctx.Done():
		// The cut runs on a context that keeps the values of ctx but not its
		// end. Invoke waits for Wait through exited and drops its error: the
		// error of a cut claude says nothing the error of ctx does not.
		cut(context.WithoutCancel(ctx), cmd.Process.Pid, exited)
		<-exited
	}
	stdout.flush()
	return driver.Response{}, fmt.Errorf("claude (%s): se cortó el proceso: %w", inv.Role, ctx.Err())
}

// The types of the events of `claude -p --output-format stream-json`, the
// lines the adapter writes in the transcript of an Attempt, and the type of a
// block of their content that uses a tool. The Dashboard reads the transcript
// with them.
const (
	// EventResult ends the output: the Report, the usage, the turns and the
	// error.
	EventResult = "result"
	// EventAssistant is an event of the model, one per block of its message.
	EventAssistant = "assistant"
	// EventUser is an event of the user: the results of the tools.
	EventUser = "user"
	// BlockToolUse is a block of an assistant event that uses a tool.
	BlockToolUse = "tool_use"
)

// events is the stdout of `claude -p --output-format stream-json`: one event
// per line. It writes each line in the transcript as it arrives and keeps the
// last result event, which is not always the last line, and the last
// structured output, which is not always in the last result event.
type events struct {
	// transcript receives every line. Its errors are ignored: a transcript
	// that cannot be written does not change the Attempt.
	transcript io.Writer
	// partial is the start of a line that has not ended yet.
	partial []byte
	// result is the last line whose type is EventResult; nil if none came.
	result []byte
	// report is the last structured output of a result event that has one;
	// nil if none came. claude gives the role another turn when a background
	// subagent ends after the structured output, and that turn may end in a
	// result without one.
	report json.RawMessage
	// tools count the tool_use blocks of the assistant events by name of
	// tool. stream-json sends one assistant event per block of content, so
	// each block counts once.
	tools map[string]int
}

func (e *events) Write(p []byte) (int, error) {
	n := len(p)
	for {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			e.partial = append(e.partial, p...)
			return n, nil
		}
		e.partial = append(e.partial, p[:i+1]...)
		e.line(e.partial)
		e.partial = nil
		p = p[i+1:]
	}
}

// flush handles the last line of the output if it did not end with a newline.
func (e *events) flush() {
	if len(e.partial) > 0 {
		e.line(e.partial)
		e.partial = nil
	}
}

func (e *events) line(line []byte) {
	_, _ = e.transcript.Write(line)
	var ev struct {
		Type             string          `json:"type"`
		StructuredOutput json.RawMessage `json:"structured_output"`
		Message          *struct {
			Content []struct {
				Type string `json:"type"`
				Name string `json:"name"`
			} `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &ev) != nil {
		return
	}
	if ev.Type == EventAssistant && ev.Message != nil {
		for _, block := range ev.Message.Content {
			if block.Type == BlockToolUse {
				e.tools[block.Name]++
			}
		}
	}
	if ev.Type != EventResult {
		return
	}
	e.result = line
	if hasStructuredOutput(ev.StructuredOutput) {
		e.report = ev.StructuredOutput
	}
}

// output is the part of the result event of `claude -p --output-format
// stream-json` the adapter reads.
type output struct {
	Subtype string `json:"subtype"`
	IsError bool   `json:"is_error"`
	// NumTurns are the turns of the invocation; nil if it did not say.
	NumTurns *int `json:"num_turns"`
	// APIErrorStatus is the HTTP status of the error of the API that ended
	// claude; nil if there was none.
	APIErrorStatus *int   `json:"api_error_status"`
	Result         string `json:"result"`
	Usage          *struct {
		InputTokens              *int `json:"input_tokens"`
		CacheCreationInputTokens int  `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int  `json:"cache_read_input_tokens"`
		OutputTokens             *int `json:"output_tokens"`
	} `json:"usage"`
	// ModelUsage is what the whole invocation consumed, by model, subagents
	// included. Usage leaves out the subagents.
	ModelUsage map[string]struct {
		InputTokens              int `json:"inputTokens"`
		CacheCreationInputTokens int `json:"cacheCreationInputTokens"`
		CacheReadInputTokens     int `json:"cacheReadInputTokens"`
		OutputTokens             int `json:"outputTokens"`
	} `json:"modelUsage"`
}

// tokens is what the invocation of out consumed: the sum of every model of
// ModelUsage, or Usage if ModelUsage is missing or empty; nil if neither has
// them. The uncached, cache creation and cache read tokens each add up on
// their own.
func (out output) tokens() *driver.Tokens {
	if len(out.ModelUsage) > 0 {
		var uncached, cacheWrite, cacheRead, outTokens int
		for _, u := range out.ModelUsage {
			uncached += u.InputTokens
			cacheWrite += u.CacheCreationInputTokens
			cacheRead += u.CacheReadInputTokens
			outTokens += u.OutputTokens
		}
		return &driver.Tokens{UncachedInput: uncached, CacheWrite: &cacheWrite, CacheRead: &cacheRead, Output: outTokens}
	}
	if u := out.Usage; u != nil && u.InputTokens != nil && u.OutputTokens != nil {
		cacheWrite, cacheRead := u.CacheCreationInputTokens, u.CacheReadInputTokens
		return &driver.Tokens{
			UncachedInput: *u.InputTokens,
			CacheWrite:    &cacheWrite,
			CacheRead:     &cacheRead,
			Output:        *u.OutputTokens,
		}
	}
	return nil
}

// parse reads result, the last result event of claude, and report, the last
// structured output of its result events, of a claude that ended with runErr
// and stderr. An output without a readable result event, or a result that is
// an error of the API with a status of 4xx other than 408 and 429, is an error
// every Attempt would repeat; any other error with a result event is a
// *driver.RetryableError. The Response of an error carries the tokens of the
// result, if it has them.
func parse(role driver.Role, result []byte, report json.RawMessage, runErr error, stderr string) (driver.Response, error) {
	var out output
	err := errors.New("no trae un evento de tipo result")
	if result != nil {
		err = json.Unmarshal(result, &out)
	}
	if err != nil {
		if runErr != nil {
			return driver.Response{}, fmt.Errorf("claude (%s): %w: %s (salida ilegible: %w)", role, runErr, stderr, err)
		}
		return driver.Response{}, fmt.Errorf("claude (%s): salida ilegible: %w", role, err)
	}
	tokens := out.tokens()
	if out.IsError || runErr != nil {
		err := outputErr(role, out, runErr, stderr)
		if repeatsEveryAttempt(out.APIErrorStatus) {
			return driver.Response{Tokens: tokens}, err
		}
		return driver.Response{Tokens: tokens}, &driver.RetryableError{Err: err}
	}
	// With --json-schema the Report is the last structured output, even if a
	// later result event ends in prose. Without it (or if claude did not
	// produce one), the result is the Report as is: the Driver validates it
	// against the schema and counts a Report out of schema as a failed
	// Attempt, which is not an error of the adapter.
	res := driver.Response{Report: []byte(out.Result), Tokens: tokens, Turns: out.NumTurns}
	if hasStructuredOutput(report) {
		res.Report = report
	}
	return res, nil
}

// hasStructuredOutput reports whether so, the structured_output of a result
// event, carries one: it is neither missing nor null.
func hasStructuredOutput(so json.RawMessage) bool {
	return len(so) > 0 && !bytes.Equal(so, []byte("null"))
}

// repeatsEveryAttempt reports whether an error of the API with status would
// repeat in every Attempt: a 4xx other than 408 and 429. Without a status, the
// error might not repeat.
func repeatsEveryAttempt(status *int) bool {
	if status == nil {
		return false
	}
	s := *status
	return s >= http.StatusBadRequest && s < http.StatusInternalServerError &&
		s != http.StatusRequestTimeout && s != http.StatusTooManyRequests
}

// outputErr is the error of an output of claude that is an error, or that
// came with runErr: its subtype, its status, its result, the exit of claude
// and its stderr.
func outputErr(role driver.Role, out output, runErr error, stderr string) error {
	msg := fmt.Sprintf("claude (%s) terminó con error (%s", role, out.Subtype)
	if out.APIErrorStatus != nil {
		msg += fmt.Sprintf(", status %d de la API", *out.APIErrorStatus)
	}
	msg += ")"
	if out.Result != "" {
		msg += ": " + out.Result
	}
	if runErr == nil {
		return errors.New(msg)
	}
	if stderr != "" {
		return fmt.Errorf("%s: %w: %s", msg, runErr, stderr)
	}
	return fmt.Errorf("%s: %w", msg, runErr)
}
