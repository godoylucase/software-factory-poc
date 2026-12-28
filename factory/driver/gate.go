package driver

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// gateFailure is a red Gate: the make target that failed and its log.
type gateFailure struct {
	target  string
	err     error
	logPath string
	// tail is the end of the log, as many lines as the config says.
	tail string
}

// runGate runs the Gate of the ticket, make gateTarget, in dir and keeps its
// log in logDir/<gateTarget>.log. It returns the failure when the Gate is
// red, or nil if it is green. Its error is for what keeps it from running the
// Gate at all.
func runGate(ctx context.Context, dir string, gate GateConfig, logDir string) (*gateFailure, error) {
	if err := os.MkdirAll(logDir, 0o750); err != nil {
		return nil, fmt.Errorf("no se pudo crear %s: %w", logDir, err)
	}
	cmd := exec.CommandContext(ctx, "make", gateTarget)
	cmd.Dir = dir
	log, runErr := cmd.CombinedOutput()
	logPath := filepath.Join(logDir, gateTarget+".log")
	if err := os.WriteFile(logPath, log, 0o600); err != nil {
		return nil, fmt.Errorf("no se pudo guardar el log del Gate en %s: %w", logPath, err)
	}
	if runErr != nil {
		return &gateFailure{target: gateTarget, err: runErr, logPath: logPath, tail: tail(log, gate.FailureLogLines)}, nil
	}
	return nil, nil
}

// gate runs the Gate of the ticket in dir, as runGate, for Attempt n of round
// (0 for a Gate outside an Attempt), and keeps its log in the folder of its
// Gate. It records it in the Run Summary with its duration and its result,
// unless it could not run, and it runs between two lines of the log with the
// attributes of its Attempt: one when it starts and one with its result when
// it ends. They only inform: the Driver never reads them to decide.
func (r *run) gate(ctx context.Context, round attemptRound, n int, dir string) (*gateFailure, error) {
	attrs := r.attemptAttrs(round, n)
	r.log.InfoContext(ctx, MsgGateStarts, attrs...)
	started := r.startWork(round.stage)
	failure, err := runGate(ctx, dir, r.cfg.Gate, r.ws.GateDir(r.audit(round, n)))
	rec := RunGate{
		Stage: round.stage, Resume: r.resume, Ticket: round.ticketNumber(), Attempt: n,
		Seconds: r.endWork(round.stage, started), Outcome: OutcomeOK,
	}
	end := slices.Clip(attrs)
	switch {
	case err != nil:
		end = append(end, slog.String(AttrOutcome, string(LogOutcomeError)), slog.String(AttrError, err.Error()))
	case failure != nil:
		rec.Outcome, rec.Target = OutcomeFailed, failure.target
		end = append(end, slog.String(AttrOutcome, string(OutcomeFailed)), slog.String(AttrTarget, failure.target))
	default:
		end = append(end, slog.String(AttrOutcome, string(OutcomeOK)))
	}
	if err == nil {
		r.summary.gateEnded(rec)
	}
	if err == nil && failure == nil {
		r.gates.passed(ctx, dir)
	} else {
		r.gates.forget(dir)
	}
	r.log.InfoContext(ctx, MsgGateEnds, end...)
	return failure, err
}

// greenGates are the commits on which this invocation of the Driver ran the
// Gate of the ticket green. A Gate runs on a worktree that may still have the
// work of the Implementer uncommitted: that worktree is pending until the
// Driver commits it, and the commit is green then. It is safe for concurrent
// use: the tickets of a Breakdown run their Gates in parallel.
type greenGates struct {
	mu sync.Mutex
	// pending are the worktrees whose Gate was green on changes not yet
	// committed.
	pending map[string]bool
	// commits are the full hashes of the green commits.
	commits map[string]bool
}

// passed records that the Gate was green on worktree: on its HEAD, if it is
// clean, or on what the next commit of worktree records. A worktree git
// cannot read is not recorded: the Driver does not claim what it does not
// know.
func (g *greenGates) passed(ctx context.Context, worktree string) {
	status, err := gitOutput(ctx, worktree, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		g.forget(worktree)
		return
	}
	if status != "" {
		g.mu.Lock()
		defer g.mu.Unlock()
		if g.pending == nil {
			g.pending = map[string]bool{}
		}
		g.pending[worktree] = true
		return
	}
	g.forget(worktree)
	g.commitOn(ctx, worktree)
}

// committed records, after a commit on worktree, that its HEAD is green if
// the Gate was green on what it records.
func (g *greenGates) committed(ctx context.Context, worktree string) {
	g.mu.Lock()
	pending := g.pending[worktree]
	delete(g.pending, worktree)
	g.mu.Unlock()
	if pending {
		g.commitOn(ctx, worktree)
	}
}

// commitOn records the HEAD of worktree as green.
func (g *greenGates) commitOn(ctx context.Context, worktree string) {
	head, err := gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.commits == nil {
		g.commits = map[string]bool{}
	}
	g.commits[head] = true
}

// forget drops what is pending on worktree: its last Gate was not green.
func (g *greenGates) forget(worktree string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.pending, worktree)
}

// green says whether this invocation ran the Gate green on commit, a full
// hash.
func (g *greenGates) green(commit string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.commits[commit]
}

// gateOutsideAttempt runs the Gate of the ticket in dir, as gate, outside an
// Attempt of role in stage on ticket (nil for the issue of the Run): the one
// after the merge of a ticket and the final one. Its Attempt is 0, in the
// lines of the log, in its folder and in the Run Summary.
func (r *run) gateOutsideAttempt(ctx context.Context, stage Stage, role Role, ticket *Issue, dir string) (*gateFailure, error) {
	return r.gate(ctx, attemptRound{stage: stage, role: role, ticket: ticket}, 0, dir)
}

// tail returns the last n lines of log.
func tail(log []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(log), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
