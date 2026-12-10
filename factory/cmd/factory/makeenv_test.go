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
	// The environment of the child only: the test does not touch the one of
	// its own process.
	env := append(withoutRunMark(withoutMakeVars(os.Environ())),
		"MAKEFLAGS=ISSUE=42", "MFLAGS=-s", "MAKELEVEL=1", "MAKEOVERRIDES=${-*-command-variables-*-}", "ISSUE=42")

	ghEnv := ghEnvOfFactory(t, env)

	// Only the names: the values may hold credentials that must not reach a
	// failure message.
	names := make([]string, 0, len(ghEnv))
	for _, line := range ghEnv {
		name, _, _ := strings.Cut(line, "=")
		names = append(names, name)
	}
	for _, name := range makeVars {
		require.NotContains(t, names, name, "gh inherited %s from make", name)
	}
}

// TestFactory_MarksTheEnvironmentOfItsChildren checks that the processes the
// Driver launches inherit FACTORY_RUN with the issue of the Run, so a Driver
// that one of them launches refuses to start.
func TestFactory_MarksTheEnvironmentOfItsChildren(t *testing.T) {
	t.Parallel()

	ghEnv := ghEnvOfFactory(t, withoutRunMark(os.Environ()))

	var marks []string
	for _, line := range ghEnv {
		if strings.HasPrefix(line, runMark+"=") {
			marks = append(marks, line)
		}
	}
	require.Equal(t, []string{runMark + "=42"}, marks, "gh inherits the mark of the Run")
}

// ghEnvOfFactory runs the factory command on issue 42 with env, against a gh
// that is not logged in, checks that the preflight got to gh, and returns the
// environment gh received, one NAME=value per entry.
func ghEnvOfFactory(t *testing.T, env []string) []string {
	t.Helper()
	dir := t.TempDir()
	envFile := filepath.Join(dir, "gh.env")
	gh := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(gh, []byte("#!/bin/sh\nenv > '"+envFile+"'\necho 'You are not logged into any GitHub hosts.' >&2\nexit 1\n"), 0o700)) //nolint:gosec // the fake gh must be executable
	claude := filepath.Join(dir, "claude")
	require.NoError(t, os.WriteFile(claude, []byte("#!/bin/sh\nexit 0\n"), 0o700)) //nolint:gosec // the fake claude must be executable
	config := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(config, []byte(strings.NewReplacer("GH", gh, "CLAUDE", claude).Replace(runtimeConfig)), 0o600))

	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-issue", "42", "-repo", dir, "-config", config) //nolint:gosec // the test chooses the arguments
	cmd.Env = env

	out, err := cmd.CombinedOutput()

	require.Error(t, err, "the preflight must fail on a gh that is not logged in")
	require.Contains(t, string(out), "`gh` no está autenticado", "the preflight got to gh")
	content, err := os.ReadFile(envFile) //nolint:gosec // the test chooses the path, under t.TempDir
	require.NoError(t, err, "the Driver launched gh")
	var lines []string
	for line := range strings.Lines(string(content)) {
		lines = append(lines, strings.TrimSuffix(line, "\n"))
	}
	return lines
}

// TestFactory_RefusesToStartInsideAnotherRun runs the factory command with the
// mark of another Run in its environment, as its Gate or one of its Atomic
// Agents would, and checks that it stops before it runs gh or claude.
func TestFactory_RefusesToStartInsideAnotherRun(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	called := filepath.Join(dir, "called")
	fake := []byte("#!/bin/sh\necho \"$0\" >> '" + called + "'\nexit 1\n")
	gh := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(gh, fake, 0o700)) //nolint:gosec // the fake gh must be executable
	claude := filepath.Join(dir, "claude")
	require.NoError(t, os.WriteFile(claude, fake, 0o700)) //nolint:gosec // the fake claude must be executable
	config := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(config, []byte(strings.NewReplacer("GH", gh, "CLAUDE", claude).Replace(runtimeConfig)), 0o600))

	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-issue", "42", "-repo", dir, "-config", config) //nolint:gosec // the test chooses the arguments
	cmd.Env = append(withoutRunMark(os.Environ()), runMark+"=7")

	out, err := cmd.CombinedOutput()

	require.Error(t, err, "a Driver inside another Run must fail")
	require.Contains(t, string(out), runMark, "the message names the mark")
	require.Contains(t, string(out), "#7", "the message names the issue of the mark")
	require.Contains(t, string(out), "un Run no puede lanzar otro", "the message says a Run cannot launch another")
	require.Contains(t, string(out), "unset "+runMark, "the message says how to clear a stale mark")
	require.NoFileExists(t, called, "the Driver must not run gh or claude")
	require.NoDirExists(t, filepath.Join(dir, ".factory"), "the error goes to the terminal only")
}

// runMark is the variable the Driver leaves in the environment of every
// process it launches. The Gate of a Run runs these tests with it set.
const runMark = "FACTORY_RUN"

// withoutRunMark returns env without the mark of a Run, for the tests that
// expect the factory command to start.
func withoutRunMark(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, runMark+"=") {
			out = append(out, kv)
		}
	}
	return out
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
