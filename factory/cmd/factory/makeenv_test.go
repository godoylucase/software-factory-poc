package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// makeVars are the variables make passes to the commands of a recipe. The
// ISSUE of `make factory ISSUE=<n>` reaches them twice: inside MAKEFLAGS and,
// as every variable set on the command line, as ISSUE itself.
var makeVars = []string{"MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES", "ISSUE"}

// TestFactory_DoesNotPassTheMakeVariablesToItsChildren runs the factory command
// as `make factory ISSUE=<n>` does, with the variables of make in its
// environment, and checks that the processes it launches do not inherit them.
// If they did, a `make` inside the Gate or an Atomic Agent would see the ISSUE
// of the Run: a test that runs `make factory` without ISSUE would start a
// Driver on that issue, which runs its own Gate, and so on.
func TestFactory_DoesNotPassTheMakeVariablesToItsChildren(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	envFile := filepath.Join(dir, "gh.env")
	gh := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(gh, []byte("#!/bin/sh\nenv > '"+envFile+"'\necho 'You are not logged into any GitHub hosts.' >&2\nexit 1\n"), 0o700)) //nolint:gosec // the fake gh must be executable
	claude := filepath.Join(dir, "claude")
	require.NoError(t, os.WriteFile(claude, []byte("#!/bin/sh\nexit 0\n"), 0o700)) //nolint:gosec // the fake claude must be executable
	config := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(config, []byte(strings.NewReplacer("GH", gh, "CLAUDE", claude).Replace(runtimeConfig)), 0o600))

	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-issue", "42", "-repo", dir, "-config", config) //nolint:gosec // the test chooses the arguments
	// The environment of the child only: the test does not touch the one of
	// its own process.
	cmd.Env = append(withoutMakeVars(os.Environ()),
		"MAKEFLAGS=ISSUE=42", "MFLAGS=-s", "MAKELEVEL=1", "MAKEOVERRIDES=${-*-command-variables-*-}", "ISSUE=42")

	out, err := cmd.CombinedOutput()

	require.Error(t, err, "the preflight must fail on a gh that is not logged in")
	require.Contains(t, string(out), "gh no está autenticado", "the preflight got to gh")
	env, err := os.ReadFile(envFile) //nolint:gosec // the test chooses the path, under t.TempDir
	require.NoError(t, err, "the Driver launched gh")
	// Only the names: the values may hold credentials that must not reach a
	// failure message.
	var names []string
	for line := range strings.Lines(string(env)) {
		name, _, _ := strings.Cut(line, "=")
		names = append(names, name)
	}
	for _, name := range makeVars {
		require.NotContains(t, names, name, "gh inherited %s from make", name)
	}
}

// withoutMakeVars returns env without the variables of make.
func withoutMakeVars(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.Contains(makeVars, name) {
			out = append(out, kv)
		}
	}
	return out
}
