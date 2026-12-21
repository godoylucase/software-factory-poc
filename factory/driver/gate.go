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
	started := r.clock()
	r.summary.workStarted(round.stage, started)
	failure, err := runGate(ctx, dir, r.cfg.Gate, r.ws.GateDir(r.audit(round, n)))
	ended := r.clock()
	r.summary.workEnded(round.stage, ended)
	rec := RunGate{Stage: round.stage, Resume: r.resume, Attempt: n, Seconds: seconds(ended.Sub(started)), Outcome: OutcomeOK}
	if round.ticket != nil {
		rec.Ticket = round.ticket.Number
	}
	end := slices.Clip(attrs)
	switch {
	case err != nil:
		end = append(end, slog.String("outcome", "error"), slog.String("error", err.Error()))
	case failure != nil:
		rec.Outcome, rec.Target = OutcomeFailed, failure.target
		end = append(end, slog.String("outcome", string(OutcomeFailed)), slog.String("target", failure.target))
	default:
		end = append(end, slog.String("outcome", string(OutcomeOK)))
	}
	if err == nil {
		r.summary.gateEnded(rec)
	}
	r.log.InfoContext(ctx, MsgGateEnds, end...)
	return failure, err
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
