package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// runtimeConfig is a valid config whose gh and claude are the executables in
// the placeholders.
const runtimeConfig = `{
  "github": {"executable": "GH", "repo": "owner/repo"},
  "runtimes": {"claude": {"executable": "CLAUDE"}},
  "roles": {
    "implementer": {"claude": {"model": "m", "effort": "medium", "timeout": "1m"}},
    "reviewer": {"claude": {"model": "m", "effort": "medium", "timeout": "1m"}},
    "pr_writer": {"claude": {"model": "m", "effort": "medium", "timeout": "1m"}}
  },
  "gate": {"failure_log_lines": 10}
}`

// runFactory runs the factory command on issue 42 with the given value of
// FACTORY_RUNTIME (unset if empty), a fake claude and a gh that is not logged
// in. The preflight checks gh and the adapter of every runtime of the config
// together, so a Run that stops only on gh had an adapter for claude. It
// returns the combined output.
func runFactory(t *testing.T, runtime string) string {
	t.Helper()
	return runFactoryIn(t, t.TempDir(), runtime)
}

// runFactoryIn is runFactory with dir as the checkout of the Run.
func runFactoryIn(t *testing.T, dir, runtime string) string {
	t.Helper()
	gh := filepath.Join(dir, "gh")
	require.NoError(t, os.WriteFile(gh, []byte("#!/bin/sh\necho 'You are not logged into any GitHub hosts.' >&2\nexit 1\n"), 0o700)) //nolint:gosec // the fake gh must be executable
	claude := filepath.Join(dir, "claude")
	require.NoError(t, os.WriteFile(claude, []byte("#!/bin/sh\nexit 0\n"), 0o700)) //nolint:gosec // the fake claude must be executable
	config := filepath.Join(dir, "config.json")
	require.NoError(t, os.WriteFile(config, []byte(strings.NewReplacer("GH", gh, "CLAUDE", claude).Replace(runtimeConfig)), 0o600))

	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-issue", "42", "-repo", dir, "-config", config) //nolint:gosec // the test chooses the arguments
	// The environment of the child only: the test does not touch the one of
	// its own process.
	env := withoutRunMark(os.Environ())
	cmd.Env = make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, "FACTORY_RUNTIME=") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	if runtime != "" {
		cmd.Env = append(cmd.Env, "FACTORY_RUNTIME="+runtime)
	}

	out, err := cmd.CombinedOutput()

	require.Error(t, err, "the preflight must fail on a gh that is not logged in")
	return string(out)
}

func TestFactory_BuildsTheClaudeRuntimeByDefault(t *testing.T) {
	t.Parallel()

	out := runFactory(t, "")

	require.Contains(t, out, "`gh` no está autenticado", "the preflight went on to gh")
	require.Contains(t, out, "faltan 1 requisito", "the claude runtime has an adapter")
}

func TestFactory_BuildsTheClaudeRuntime(t *testing.T) {
	t.Parallel()

	out := runFactory(t, "claude")

	require.Contains(t, out, "`gh` no está autenticado", "the preflight went on to gh")
	require.Contains(t, out, "faltan 1 requisito", "the claude runtime has an adapter")
}

func TestFactory_LogsAFailedPreflightOnTheTerminalAndInDriverLog(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	out := runFactoryIn(t, dir, "")

	log, err := os.ReadFile(workspace.ForIssue(dir, 42).Log())
	require.NoError(t, err)
	for name, text := range map[string]string{"terminal": out, "driver.log": string(log)} {
		require.Equal(t, 1, strings.Count(text, "`gh` no está autenticado"), "%s says it once:\n%s", name, text)
	}
	require.Contains(t, out, "level=ERROR")
	var levels []string
	for raw := range strings.Lines(string(log)) {
		l, ok := driver.ParseLogLine(raw)
		require.True(t, ok, raw)
		levels = append(levels, l.Level)
	}
	require.Contains(t, levels, "ERROR", "driver.log")
}

func TestFactory_AnInvalidIssueCreatesNoFile(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-issue", "0", "-repo", dir) //nolint:gosec // the test chooses the arguments
	cmd.Env = withoutRunMark(os.Environ())
	out, err := cmd.CombinedOutput()

	require.Error(t, err)
	require.Contains(t, string(out), "ISSUE debe ser un número de issue positivo")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, entries, "the error goes to the terminal only")
}

func TestFactory_StopsOnAnyOtherRuntime(t *testing.T) {
	t.Parallel()

	out := runFactory(t, "codex")

	// The log quotes the message, so the quotes around the runtime come escaped.
	require.Contains(t, out, `FACTORY_RUNTIME=\"codex\"`)
	require.NotContains(t, out, "no está autenticado", "the preflight stops before gh")
}

// TestFactory_ReadsFactoryJSONByDefault runs the factory command without
// -config from a directory without factory.json, and checks that the Driver
// looked for the config there: the config belongs to the client, at the root
// of its repo.
func TestFactory_ReadsFactoryJSONByDefault(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(t.Context(), "go", "run", ".", "-issue", "42", "-repo", t.TempDir()) //nolint:gosec // the test chooses the arguments
	cmd.Env = withoutRunMark(os.Environ())

	out, err := cmd.CombinedOutput()

	require.Error(t, err, "there is no factory.json in the directory of the command")
	require.Contains(t, string(out), "open factory.json", "the default config is factory.json")
}
