package driver

import (
	"context"
	"time"
)

// Runtime invokes Atomic Agents. It is the seam between the Driver and a
// headless runtime (claude -p, and the fake of the tests): one Invocation is
// one Attempt of a Role.
type Runtime interface {
	// Invoke runs the Atomic Agent of inv.Role on inv.Worktree with inv.Brief
	// and returns its raw Report. The Driver validates the Report against
	// inv.Schema by itself: Invoke does not have to.
	Invoke(ctx context.Context, inv Invocation) (Response, error)
}

// Invocation is what the Driver hands to a Runtime for one Attempt.
type Invocation struct {
	Role Role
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
}

// Response is what a Runtime returns for one Attempt.
type Response struct {
	// Report is the raw Report, not validated yet.
	Report []byte
	// Tokens are the tokens of the Attempt, or nil if the runtime did not
	// report them.
	Tokens *Tokens
}

// Tokens are the input and output tokens of one Attempt.
type Tokens struct {
	Input  int `json:"input"`
	Output int `json:"output"`
}
