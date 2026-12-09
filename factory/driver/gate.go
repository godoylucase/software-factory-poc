package driver

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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

// tail returns the last n lines of log.
func tail(log []byte, n int) string {
	lines := strings.Split(strings.TrimRight(string(log), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
