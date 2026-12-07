package main_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// repoRoot is the root of the repo, where the Makefile is.
var repoRoot = filepath.Join("..", "..", "..")

// makeFactoryDeadline bounds each `make factory` of these tests: a regression
// that starts a real Driver fails in seconds, with a clear message, instead of
// at the timeout of go test.
const makeFactoryDeadline = 30 * time.Second

// makeFactoryWaitDelay is how long a `make factory` cut by its deadline has to
// close its output before the test stops reading it.
const makeFactoryWaitDelay = 5 * time.Second

func TestMakeFactory_RejectsAMissingOrInvalidIssue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		args []string
	}{
		{"without ISSUE", nil},
		{"with an empty ISSUE", []string{"ISSUE="}},
		{"with a non-numeric ISSUE", []string{"ISSUE=abc"}},
		{"with a non-positive ISSUE", []string{"ISSUE=0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(t.Context(), makeFactoryDeadline)
			defer cancel()
			args := append([]string{"--no-print-directory", "-C", repoRoot, "factory"}, tt.args...)
			cmd := exec.CommandContext(ctx, "make", args...) //nolint:gosec // the test cases choose the make arguments
			// Run under `make ... ISSUE=<n>`, MAKEFLAGS would hand that ISSUE to
			// this make and the case without ISSUE would start a real Driver.
			// The mark of a Run stays: if an ISSUE gets through some other
			// way, the guard stops that Driver.
			cmd.Env = withoutMakeVars(os.Environ())
			// make runs in its own process group, so the deadline also cuts the
			// go run and the Driver under it. WaitDelay stops CombinedOutput
			// from waiting on a pipe that an orphan still holds open.
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
			cmd.WaitDelay = makeFactoryWaitDelay

			out, err := cmd.CombinedOutput()

			require.NoError(t, ctx.Err(), "make factory did not finish within %s: it probably started a Driver", makeFactoryDeadline)
			require.Error(t, err, "make factory must fail")
			require.Contains(t, string(out), "uso: make factory ISSUE=<número de issue>")
		})
	}
}
