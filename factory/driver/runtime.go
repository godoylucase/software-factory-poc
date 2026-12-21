package driver

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

// Runtime invokes Atomic Agents. It is the seam between the Driver and a
// headless runtime (claude -p, and the fake of the tests): one Invocation is
// one Attempt of a Role.
type Runtime interface {
	// Invoke runs the Atomic Agent of inv.Role on inv.Worktree with inv.Brief
	// and returns its raw Report. The Driver validates the Report against
	// inv.Schema by itself: Invoke does not have to.
	//
	// An error means the runtime returned no Report. Besides an error of ctx,
	// it is a failed Attempt with cause runtime: a *RetryableError if another
	// Attempt may return the Report, and any other error if every Attempt
	// would repeat it, which stops the Run. The Response of an error carries
	// no Report, but it carries the Tokens if the runtime reported them.
	Invoke(ctx context.Context, inv Invocation) (Response, error)
	// Check checks what the runtime needs, besides its executable, for the
	// client in dir. The Driver found the executable before calling it.
	Check(ctx context.Context, dir string) Checkup
	// ProtectedDirs are the directories of a worktree, relative to its root
	// and ending in /, whose files an Atomic Agent of the runtime cannot
	// edit, whatever its permissions. The preflight rejects an issue that
	// names a path under one: its Run would stop when a Role has to edit it.
	ProtectedDirs() []string
}

// Adapters say how the Driver builds each adapter. Building cannot fail.
type Adapters struct {
	NewGitHub func(GitHubConfig) GitHub
	// Runtimes has one constructor per runtime with an adapter: its keys are
	// the only list of valid runtimes.
	Runtimes map[RuntimeName]func(RuntimeConfig) Runtime
}

// runtimes builds the adapter of every runtime of cfg that has one.
func (a Adapters) runtimes(cfg Config) map[RuntimeName]Runtime {
	built := make(map[RuntimeName]Runtime, len(cfg.Runtimes))
	for name, rc := range cfg.Runtimes {
		if newRuntime, ok := a.Runtimes[name]; ok {
			built[name] = newRuntime(rc)
		}
	}
	return built
}

// RetryableError is an error of Runtime.Invoke after which another Attempt
// may return the Report, such as an outage of the API. The Runtime decides
// it: the Driver does not read the output of any runtime.
type RetryableError struct {
	Err error
}

func (e *RetryableError) Error() string {
	return e.Err.Error()
}

func (e *RetryableError) Unwrap() error {
	return e.Err
}

// Invocation is what the Driver hands to a Runtime for one Attempt.
type Invocation struct {
	Role Role
	// Edits says that the Atomic Agent may edit the worktree. The Runtime
	// only translates it to the permissions of its runtime: the Driver checks
	// the worktree after the Attempt.
	Edits bool
	// Ticket is the number of the ticket of the Attempt: the issue of the Run
	// in a Direct Run and in the review and PR Stages, the sub-issue in the
	// implementation and the integration of a ticket of a Breakdown.
	Ticket int
	// Brief is the Brief of the Attempt, which opens with the instructions
	// of the Role.
	Brief string
	// Schema is the JSON Schema of the Report of the Role.
	Schema []byte
	Model  string
	Effort string
	// Timeout is the timeout of the Role. The Driver applies it through the
	// context of Invoke, so a Runtime does not have to.
	Timeout  time.Duration
	Worktree string
	// Transcript receives the events of the Attempt (messages, tool calls and
	// their results) as they occur, one JSON object per line. Only the Driver
	// knows where it goes. Its Write never fails: a transcript that cannot be
	// written does not change the Attempt. nil discards the events.
	Transcript io.Writer
}

// Response is what a Runtime returns for one Attempt.
type Response struct {
	// Report is the raw Report, not validated yet.
	Report []byte
	// Tokens are the tokens of the Attempt, or nil if the runtime did not
	// report them.
	Tokens *Tokens
	// Turns are the turns of the Attempt, or nil if the runtime did not report
	// them.
	Turns *int
	// Tools are the tools the Attempt used, as the number of uses by name of
	// tool, or nil if the runtime did not report them. Empty means it used
	// none.
	Tools map[string]int
}

// Tokens are the input and output tokens of one Attempt. The input comes in
// three kinds, each billed on its own: the uncached tokens, the ones that
// write the cache and the ones read from it. A runtime that does not report
// the cache records the whole input as UncachedInput, with CacheWrite and
// CacheRead nil. Its JSON, the tokens.json of the Attempt, is the one of its
// Counts.
type Tokens struct {
	UncachedInput int
	CacheWrite    *int
	CacheRead     *int
	Output        int
}

// Counts returns t as TokenCounts.
func (t Tokens) Counts() TokenCounts {
	return TokenCounts{UncachedInput: &t.UncachedInput, CacheWrite: t.CacheWrite, CacheRead: t.CacheRead, Output: &t.Output}
}

// MarshalJSON writes t as its Counts.
func (t Tokens) MarshalJSON() ([]byte, error) {
	return json.Marshal(t.Counts())
}

// TokenCounts are the tokens as the Driver writes them, in the tokens.json of
// an Attempt and in each row of tokens of the Run Summary, for whoever reads
// them. A count is nil when it is unknown: in null, or missing, as the input
// of a previous Driver, which added it all up in input.
type TokenCounts struct {
	UncachedInput *int `json:"uncached_input"`
	CacheWrite    *int `json:"cache_write"`
	CacheRead     *int `json:"cache_read"`
	Output        *int `json:"output"`
}

// Add returns the sum of t and u, count by count: a count unknown in either
// is unknown.
func (t TokenCounts) Add(u TokenCounts) TokenCounts {
	return TokenCounts{
		UncachedInput: addCount(t.UncachedInput, u.UncachedInput),
		CacheWrite:    addCount(t.CacheWrite, u.CacheWrite),
		CacheRead:     addCount(t.CacheRead, u.CacheRead),
		Output:        addCount(t.Output, u.Output),
	}
}

// addCount returns total plus n: nil, unknown, if either is.
func addCount(total, n *int) *int {
	if total == nil || n == nil {
		return nil
	}
	sum := *total + *n
	return &sum
}
