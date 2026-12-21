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

// gate runs the Gate of the ticket in dir, as runGate, between two lines of
// the log with attrs, the attributes of its Attempt: one when it starts and
// one with its result when it ends. They only inform: the Driver never reads
// them to decide.
func (r *run) gate(ctx context.Context, attrs []any, dir, logDir string) (*gateFailure, error) {
	r.log.InfoContext(ctx, MsgGateStarts, attrs...)
	failure, err := runGate(ctx, dir, r.cfg.Gate, logDir)
	end := slices.Clip(attrs)
	switch {
	case err != nil:
		end = append(end, slog.String(AttrOutcome, string(LogOutcomeError)), slog.String(AttrError, err.Error()))
	case failure != nil:
		end = append(end, slog.String(AttrOutcome, string(OutcomeFailed)), slog.String(AttrTarget, failure.target))
	default:
		end = append(end, slog.String(AttrOutcome, string(OutcomeOK)))
	}
	r.log.InfoContext(ctx, MsgGateEnds, end...)
	return failure, err
}

// gateOutsideAttempt runs the Gate of the ticket in dir, as gate, outside an
// Attempt of role in stage on ticket (nil for the issue of the Run): the one
// after the merge of a ticket and the final one. Its Attempt is 0, in the
// lines of the log and in its folder.
func (r *run) gateOutsideAttempt(ctx context.Context, stage Stage, role Role, ticket *Issue, dir string) (*gateFailure, error) {
	round := attemptRound{stage: stage, role: role, ticket: ticket}
	return r.gate(ctx, r.attemptAttrs(round, 0), dir, r.ws.GateDir(r.audit(round, 0)))
}

// tail returns the last n lines of log.
func tail(log []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(log), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
