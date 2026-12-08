package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// usage is the message the factory command prints when its issue is missing
// or invalid.
const usage = "uso: make factory ISSUE=<número de issue>"

func TestFactory_RejectsAMissingOrInvalidIssue(t *testing.T) {
	t.Parallel()
	// Built once: go run would hide the exit code of the command.
	bin := filepath.Join(t.TempDir(), "factory")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".") //nolint:gosec // the test chooses the output path
	out, err := build.CombinedOutput()
	require.NoError(t, err, "go build: %s", out)

	tests := []struct {
		name string
		args []string
	}{
		{"without -issue", nil},
		{"with an empty -issue", []string{"-issue", ""}},
		{"with a non-numeric -issue", []string{"-issue", "abc"}},
		{"with a zero -issue", []string{"-issue", "0"}},
		{"with a negative -issue", []string{"-issue", "-1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			// A config that does not exist and an empty repo: if the issue got
			// through, the Driver would stop at its preflight instead of
			// touching a real repo.
			dir := t.TempDir()
			args := append([]string{"-repo", dir, "-config", filepath.Join(dir, "missing.json")}, tt.args...)
			cmd := exec.CommandContext(t.Context(), bin, args...) //nolint:gosec // the test cases choose the arguments
			// The Gate of a Run sets the mark, which would stop the command
			// before it reads its flags.
			cmd.Env = withoutRunMark(withoutMakeVars(os.Environ()))

			out, err := cmd.CombinedOutput()

			var exitErr *exec.ExitError
			require.ErrorAs(t, err, &exitErr, "the factory command must fail: %s", out)
			require.Equal(t, 2, exitErr.ExitCode(), "a usage error exits with 2: %s", out)
			require.Contains(t, string(out), usage)
		})
	}
}
