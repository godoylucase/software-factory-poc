package driver_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// cachedTokens are the tokens of an Attempt whose runtime reports the cache.
func cachedTokens(uncached, cacheWrite, cacheRead, output int) *driver.Tokens {
	return &driver.Tokens{UncachedInput: uncached, CacheWrite: &cacheWrite, CacheRead: &cacheRead, Output: output}
}

// implementerTokens is the row of tokens of the Implementer in the Run
// Summary, with the model of the default config; nil counts are null.
func implementerTokens(uncached, cacheWrite, cacheRead, output *int) driver.RunTokens {
	return driver.RunTokens{
		Role: driver.RoleImplementer, Runtime: "claude", Model: "claude-opus-5-5",
		TokenCounts: driver.TokenCounts{UncachedInput: uncached, CacheWrite: cacheWrite, CacheRead: cacheRead, Output: output},
	}
}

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
	// runtime that does not return the Report. The Response still carries
	// tokens.
	err error
	// add makes the agent stage every change with git add after its edits,
	// as an Implementer that marks the conflicts of a merge resolved.
	add bool
	// abortMerge makes the agent abort the merge in progress before its
	// edits: a forbidden side effect that leaves HEAD and the branch as they
	// were.
	abortMerge bool
	// hold makes the Attempt wait, before it touches the worktree, until the
	// test closes it, so a test fixes the order in which parallel tickets
	// finish without depending on the clock.
	hold chan struct{}
	// before runs at the start of the Attempt, as something the agent does
	// outside its worktree.
	before func() error
	// took advances the clock of the runtime by this much before the Attempt
	// returns, as an agent that takes that long.
	took time.Duration
	// turns and tools are what the runtime reports of the agent: nil is not
	// reported.
	turns *int
	tools map[string]int
}

// fakeStart is the time of the fake clock of the tests until something
// advances it.
var fakeStart = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// fakeClock is the clock of the tests: it only moves when advance moves it,
// so the durations of a Run do not depend on the real clock.
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
	// step is how much each read moves the clock, after it returns: zero
	// unless a test needs what happens between two reads, as a Gate, to take
	// time.
	step time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: fakeStart}
}

// Now returns the time of the clock, and then moves it by step.
func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now
	c.now = c.now.Add(c.step)
	return now
}

// advance moves the clock by d.
func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// fakeRuntime is the runtime of the tests. It answers each invocation of a
// Role with the next scripted attempt of that Role, so attempts[role][k] is the
// Attempt k+1 of role, and records every invocation (with its Brief) and the
// deadline of its context. The Implementer of a ticket with a script of its
// own answers from it instead, so tickets in parallel get their own edits.
type fakeRuntime struct {
	attempts map[driver.Role][]fakeAttempt
	// fallbacks answer every invocation of a Role that has no scripted
	// Attempt at all.
	fallbacks map[driver.Role]fakeAttempt
	// tickets are the scripts of the Implementer by ticket, the Ticket of
	// its Invocation.
	tickets map[int][]fakeAttempt

	mu          sync.Mutex
	invocations []driver.Invocation
	deadlines   []time.Time
	// inFlight counts the invocations that have not returned yet, and
	// maxInFlight is the most there ever were at once.
	inFlight    int
	maxInFlight int
	// checkup is what Check finds: nothing unless a test says so.
	checkup driver.Checkup
	// checks are the directories of every Check, in order.
	checks []string
	// protected is what ProtectedDirs returns: nothing unless a test says
	// so.
	protected []string
	// clock is the clock that the took of an Attempt advances.
	clock *fakeClock
}

// ProtectedDirs returns the directories the test chose.
func (r *fakeRuntime) ProtectedDirs() []string {
	return r.protected
}

// Check records dir and returns the checkup the test chose.
func (r *fakeRuntime) Check(_ context.Context, dir string) driver.Checkup {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checks = append(r.checks, dir)
	return r.checkup
}

// checked returns the directories of every Check, in order.
func (r *fakeRuntime) checked() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.checks)
}

func newFakeRuntime(clock *fakeClock) *fakeRuntime {
	return &fakeRuntime{
		attempts:  map[driver.Role][]fakeAttempt{},
		fallbacks: map[driver.Role]fakeAttempt{},
		tickets:   map[int][]fakeAttempt{},
		clock:     clock,
	}
}

// script appends attempts to the script of role.
func (r *fakeRuntime) script(role driver.Role, attempts ...fakeAttempt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.attempts[role] = append(r.attempts[role], attempts...)
}

// scriptTicket appends attempts to the script of the Implementer of ticket,
// in the implementation and in the integration.
func (r *fakeRuntime) scriptTicket(ticket int, attempts ...fakeAttempt) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.tickets[ticket] = append(r.tickets[ticket], attempts...)
}

// peak returns the most invocations that were in flight at once.
func (r *fakeRuntime) peak() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.maxInFlight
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
	ticket := 0
	if inv.Role == driver.RoleImplementer {
		if len(r.tickets[inv.Ticket]) > 0 {
			ticket = inv.Ticket
		}
	}
	attempt := 0
	for _, prev := range r.invocations {
		if prev.Role == inv.Role && (ticket == 0 || prev.Ticket == ticket) {
			attempt++
		}
	}
	r.invocations = append(r.invocations, inv)
	deadline, _ := ctx.Deadline()
	r.deadlines = append(r.deadlines, deadline)
	attempts := r.attempts[inv.Role]
	if ticket != 0 {
		attempts = r.tickets[ticket]
	}
	if fallback, ok := r.fallbacks[inv.Role]; ok && len(attempts) == 0 {
		return fallback, nil
	}
	if attempt >= len(attempts) {
		return fakeAttempt{}, fmt.Errorf("fake runtime: no hay Attempt %d guionado para %s", attempt+1, inv.Role)
	}
	return attempts[attempt], nil
}

func (r *fakeRuntime) Invoke(ctx context.Context, inv driver.Invocation) (driver.Response, error) {
	r.mu.Lock()
	r.inFlight++
	r.maxInFlight = max(r.maxInFlight, r.inFlight)
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.inFlight--
		r.mu.Unlock()
	}()
	scripted, err := r.next(ctx, inv)
	if err != nil {
		return driver.Response{}, err
	}
	if inv.Transcript != nil {
		_, _ = io.WriteString(inv.Transcript, fakeTranscript(inv.Brief))
	}
	if scripted.before != nil {
		if err := scripted.before(); err != nil {
			return driver.Response{}, err
		}
	}
	if scripted.hold != nil {
		select {
		case <-scripted.hold:
		case <-ctx.Done():
			return driver.Response{}, ctx.Err()
		}
	}
	if scripted.abortMerge {
		if err := agentGit(ctx, inv.Worktree, "merge", "--abort"); err != nil {
			return driver.Response{}, err
		}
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
	if scripted.add {
		if err := agentGit(ctx, inv.Worktree, "add", "--all"); err != nil {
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
	r.clock.advance(scripted.took)
	if scripted.err != nil {
		return driver.Response{Tokens: scripted.tokens}, scripted.err
	}
	if scripted.timeout {
		<-ctx.Done()
		return driver.Response{}, ctx.Err()
	}
	return driver.Response{Report: []byte(scripted.report), Tokens: scripted.tokens, Turns: scripted.turns, Tools: scripted.tools}, nil
}

// fakeTranscript is what the fake runtime writes in the transcript of the
// Attempt with brief: two events that tell the Attempt from the others.
func fakeTranscript(brief string) string {
	return fmt.Sprintf("{\"type\":\"system\",\"brief\":\"%x\"}\n{\"type\":\"assistant\"}\n", sha256.Sum256([]byte(brief)))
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
