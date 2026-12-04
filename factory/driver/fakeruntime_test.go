package driver_test

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// fakeAttempt is what the fake runtime does in one Attempt of a Role: it applies
// edits and removals to the worktree, commits any forbidden side effect, and
// returns report as the raw Report, with tokens.
type fakeAttempt struct {
	// edits maps paths relative to the worktree to their new content.
	edits map[string]string
	// removals are paths relative to the worktree to delete.
	removals []string
	report   string
	tokens   *driver.Tokens
	// timeout makes the agent hang until the context of the invocation is
	// done, as an agent that never answers.
	timeout bool
	// commit makes the agent commit its edits: a forbidden side effect.
	commit bool
	// checkout makes the agent check out a new branch with this name: a
	// forbidden side effect.
	checkout string
	// err makes the runtime fail with this error, after the edits, as a
	// runtime that does not return the Report.
	err error
}

// fakeRuntime is the runtime of the tests. It answers each invocation of a
// Role with the next scripted attempt of that Role, so attempts[role][k] is the
// Attempt k+1 of role, and records every invocation (with its Brief) and the
// deadline of its context.
type fakeRuntime struct {
	attempts map[driver.Role][]fakeAttempt
	// fallbacks answer every invocation of a Role that has no scripted
	// Attempt at all.
	fallbacks map[driver.Role]fakeAttempt

	mu          sync.Mutex
	invocations []driver.Invocation
	deadlines   []time.Time
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{attempts: map[driver.Role][]fakeAttempt{}, fallbacks: map[driver.Role]fakeAttempt{}}
}

// script appends attempts to the script of role.
func (r *fakeRuntime) script(role driver.Role, attempts ...fakeAttempt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts[role] = append(r.attempts[role], attempts...)
}

// received returns every invocation of role, in order.
func (r *fakeRuntime) received(role driver.Role) []driver.Invocation {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []driver.Invocation
	for _, inv := range r.invocations {
		if inv.Role == role {
			out = append(out, inv)
		}
	}
	return out
}

// deadline returns the deadline of the context of the k-th invocation (from
// 0), and whether it had one.
func (r *fakeRuntime) deadline(k int) (time.Time, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	d := r.deadlines[k]
	return d, !d.IsZero()
}

func (r *fakeRuntime) next(ctx context.Context, inv driver.Invocation) (fakeAttempt, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	attempt := 0
	for _, prev := range r.invocations {
		if prev.Role == inv.Role {
			attempt++
		}
	}
	r.invocations = append(r.invocations, inv)
	deadline, _ := ctx.Deadline()
	r.deadlines = append(r.deadlines, deadline)
	attempts := r.attempts[inv.Role]
	if fallback, ok := r.fallbacks[inv.Role]; ok && len(attempts) == 0 {
		return fallback, nil
	}
	if attempt >= len(attempts) {
		return fakeAttempt{}, fmt.Errorf("fake runtime: no hay Attempt %d guionado para %s", attempt+1, inv.Role)
	}
	return attempts[attempt], nil
}

func (r *fakeRuntime) Invoke(ctx context.Context, inv driver.Invocation) (driver.Response, error) {
	scripted, err := r.next(ctx, inv)
	if err != nil {
		return driver.Response{}, err
	}
	for _, name := range slices.Sorted(maps.Keys(scripted.edits)) {
		path := filepath.Join(inv.Worktree, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return driver.Response{}, err
		}
		if err := os.WriteFile(path, []byte(scripted.edits[name]), 0o600); err != nil {
			return driver.Response{}, err
		}
	}
	for _, name := range scripted.removals {
		if err := os.Remove(filepath.Join(inv.Worktree, name)); err != nil {
			return driver.Response{}, err
		}
	}
	if scripted.checkout != "" {
		if err := agentGit(ctx, inv.Worktree, "checkout", "--quiet", "-b", scripted.checkout); err != nil {
			return driver.Response{}, err
		}
	}
	if scripted.commit {
		if err := agentGit(ctx, inv.Worktree, "add", "--all"); err != nil {
			return driver.Response{}, err
		}
		if err := agentGit(ctx, inv.Worktree, "commit", "--quiet", "--allow-empty", "-m", "agente: commit prohibido"); err != nil {
			return driver.Response{}, err
		}
	}
	if scripted.err != nil {
		return driver.Response{}, scripted.err
	}
	if scripted.timeout {
		<-ctx.Done()
		return driver.Response{}, ctx.Err()
	}
	return driver.Response{Report: []byte(scripted.report), Tokens: scripted.tokens}, nil
}

// agentGit runs git in dir as a misbehaving agent would, with a fixed
// identity and without the global or system config of the machine.
func agentGit(ctx context.Context, dir string, args ...string) error {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // the tests choose the git arguments
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=Agent", "GIT_AUTHOR_EMAIL=agent@example.com",
		"GIT_COMMITTER_NAME=Agent", "GIT_COMMITTER_EMAIL=agent@example.com",
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("fake runtime: git %v: %w: %s", args, err, out)
	}
	return nil
}
