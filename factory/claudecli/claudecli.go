// Package claudecli is the real runtime of the Driver: an adapter of
// driver.Runtime that invokes each Atomic Agent with `claude -p`.
package claudecli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/godoylucase/event-handlers/factory/driver"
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

// permissions are the permission mode and the tool rules of a Role.
type permissions struct {
	mode       string
	allowed    []string
	disallowed []string
}

// rolePermissions are the permissions of each Role. Every Role runs make and
// reads git; only the Implementer edits the worktree.
var rolePermissions = map[driver.Role]permissions{
	driver.RoleImplementer: {
		mode:       "acceptEdits",
		allowed:    slices.Concat(runMake, readOnlyGit),
		disallowed: forbidden,
	},
	driver.RoleReviewer: readOnly,
	driver.RolePRWriter: readOnly,
}

// runMake are the tools every Role may use besides git: its skills, its
// subagents and make.
var runMake = []string{"Skill", "Agent", "Bash(make)", "Bash(make *)"}

// readOnly are the permissions of a Role that does not edit code.
var readOnly = permissions{
	mode:       "dontAsk",
	allowed:    slices.Concat(runMake, readOnlyGit),
	disallowed: slices.Concat(forbidden, []string{"Edit", "Write", "NotebookEdit"}),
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

// waitDelay is how long Invoke waits for the output of claude after it cuts
// the process.
const waitDelay = 5 * time.Second

// Invoke implements driver.Runtime. The Brief goes whole on the standard input
// and claude runs in inv.Worktree. The Driver applies the timeout through ctx,
// so Invoke does not apply inv.Timeout: when ctx is done, it kills claude and
// every process it started, and its error wraps the error of ctx
// (context.DeadlineExceeded on a timeout). Otherwise it reads the output of
// claude whatever its exit code, as parse says.
func (r *Runtime) Invoke(ctx context.Context, inv driver.Invocation) (driver.Response, error) {
	perms, ok := rolePermissions[inv.Role]
	if !ok {
		return driver.Response{}, fmt.Errorf("claude: Role %q desconocido", inv.Role)
	}
	schema, err := claudeSchema(inv.Schema)
	if err != nil {
		return driver.Response{}, fmt.Errorf("claude (%s): %w", inv.Role, err)
	}
	args := make([]string, 0, 16+len(perms.allowed)+len(perms.disallowed))
	args = append(args,
		"-p",
		"--output-format", "json",
		"--no-session-persistence",
		"--model", inv.Model,
		"--effort", inv.Effort,
		"--json-schema", string(schema),
		"--permission-prompts", "none",
		"--permission-mode", perms.mode,
	)
	args = append(args, "--allowedTools")
	args = append(args, perms.allowed...)
	args = append(args, "--disallowedTools")
	args = append(args, perms.disallowed...)

	cmd := exec.CommandContext(ctx, r.executable, args...) //nolint:gosec // the config chooses the executable and the Driver the arguments
	cmd.Dir = inv.Worktree
	// claude runs in its own process group, so cutting it also cuts the tools
	// it started (make, the tests, subagents).
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = waitDelay
	cmd.Stdin = strings.NewReader(inv.Brief)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if ctxErr := ctx.Err(); runErr != nil && ctxErr != nil {
		return driver.Response{}, fmt.Errorf("claude (%s): se cortó el proceso: %w", inv.Role, ctxErr)
	}
	return parse(inv.Role, stdout.Bytes(), runErr, strings.TrimSpace(stderr.String()))
}

// resultType is the type of the output of `claude -p --output-format json`.
const resultType = "result"

// output is the part of the output of `claude -p --output-format json` the
// adapter reads.
type output struct {
	// Type is resultType in the output of a run of claude; any other output
	// is unreadable.
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	IsError bool   `json:"is_error"`
	// APIErrorStatus is the HTTP status of the error of the API that ended
	// claude; nil if there was none.
	APIErrorStatus   *int            `json:"api_error_status"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	Usage            *struct {
		InputTokens              *int `json:"input_tokens"`
		CacheCreationInputTokens int  `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int  `json:"cache_read_input_tokens"`
		OutputTokens             *int `json:"output_tokens"`
	} `json:"usage"`
}

// parse reads the stdout of claude, which ended with runErr and stderr. An
// output that is not a JSON object of type resultType (including null and {}),
// or that is an error of the API with a status of
// 4xx other than 408 and 429, is an error every Attempt would repeat; any
// other error with a JSON output is a *driver.RetryableError. The Response of
// an error carries the tokens of the output, if it has them.
func parse(role driver.Role, stdout []byte, runErr error, stderr string) (driver.Response, error) {
	var out output
	err := json.Unmarshal(stdout, &out)
	if err == nil && out.Type != resultType {
		err = fmt.Errorf("no es un resultado de claude (type %q)", out.Type)
	}
	if err != nil {
		if runErr != nil {
			return driver.Response{}, fmt.Errorf("claude (%s): %w: %s (salida ilegible: %w)", role, runErr, stderr, err)
		}
		return driver.Response{}, fmt.Errorf("claude (%s): salida ilegible: %w", role, err)
	}
	var tokens *driver.Tokens
	if u := out.Usage; u != nil && u.InputTokens != nil && u.OutputTokens != nil {
		tokens = &driver.Tokens{
			Input:  *u.InputTokens + u.CacheCreationInputTokens + u.CacheReadInputTokens,
			Output: *u.OutputTokens,
		}
	}
	if out.IsError || runErr != nil {
		err := outputErr(role, out, runErr, stderr)
		if repeatsEveryAttempt(out.APIErrorStatus) {
			return driver.Response{Tokens: tokens}, err
		}
		return driver.Response{Tokens: tokens}, &driver.RetryableError{Err: err}
	}
	// With --json-schema the Report is the structured output. Without it (or
	// if claude did not produce one), the result is the Report as is: the
	// Driver validates it against the schema and counts a Report out of schema
	// as a failed Attempt, which is not an error of the adapter.
	res := driver.Response{Report: []byte(out.Result), Tokens: tokens}
	if len(out.StructuredOutput) > 0 && !bytes.Equal(out.StructuredOutput, []byte("null")) {
		res.Report = out.StructuredOutput
	}
	return res, nil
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
