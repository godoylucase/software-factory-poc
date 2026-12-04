package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// repoRoot is the root of the repo, where the Makefile is.
var repoRoot = filepath.Join("..", "..", "..")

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
			args := append([]string{"--no-print-directory", "-C", repoRoot, "factory"}, tt.args...)
			cmd := exec.CommandContext(t.Context(), "make", args...) //nolint:gosec // the test cases choose the make arguments
			// Run under `make ... ISSUE=<n>`, MAKEFLAGS would hand that ISSUE to
			// this make and the case without ISSUE would start a real Driver.
			cmd.Env = withoutMakeVars(os.Environ())

			out, err := cmd.CombinedOutput()

			require.Error(t, err, "make factory must fail")
			require.Contains(t, string(out), "uso: make factory ISSUE=<número de issue>")
		})
	}
}
