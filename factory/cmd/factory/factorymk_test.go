package main_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// makeDeadline cuts a make that launched a real Driver by mistake.
const makeDeadline = 30 * time.Second

// clientMakefile is the Makefile of a client that includes factory.mk first,
// with the lines of its own in head before the include.
func clientMakefile(t *testing.T, head string) string {
	t.Helper()
	mk, err := filepath.Abs(filepath.Join("..", "..", "factory.mk"))
	require.NoError(t, err)
	// make reads factory.mk in another process: reading it here too makes a
	// change to it invalidate the cached result of the test.
	_, err = os.ReadFile(mk) //nolint:gosec // the path is the factory.mk of this module
	require.NoError(t, err)
	return head + "include " + mk + "\n\nhello:\n\t@echo hola desde el cliente\n"
}

// runMake runs make in a client whose Makefile is makefile, with env (the
// environment of the test without the variables of make if nil), and returns
// its combined output and error.
func runMake(t *testing.T, makefile string, env []string, args ...string) (string, error) {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "Makefile"), []byte(makefile), 0o600))
	makeExe, err := exec.LookPath("make")
	require.NoError(t, err)
	if env == nil {
		env = withoutMakeVars(os.Environ())
	}
	ctx, cancel := context.WithTimeout(t.Context(), makeDeadline)
	defer cancel()
	cmd := exec.CommandContext(ctx, makeExe, append([]string{"--no-print-directory", "-C", dir}, args...)...) //nolint:gosec // the test chooses the arguments
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	require.NoError(t, ctx.Err(), "make did not finish in %s: it probably launched a Driver\n%s", makeDeadline, out)
	return string(out), err
}

func TestFactoryMk_KeepsTheDefaultGoalOfTheClient(t *testing.T) {
	t.Parallel()

	out, err := runMake(t, clientMakefile(t, ""), nil)

	require.NoError(t, err, out)
	require.Contains(t, out, "hola desde el cliente", "make without a target runs the first target of the client")
	require.NotContains(t, out, usage)
}

// clientShells are the heads of client Makefiles that set a SHELL of their
// own, which the recipes of factory.mk must not use.
var clientShells = map[string]string{
	"with the default shell":         "",
	"with bash and pipefail":         "SHELL := /bin/bash\n.SHELLFLAGS := -eu -o pipefail -c\n",
	"with a shell that always fails": "SHELL := /usr/bin/false\n",
}

func TestFactoryMk_RejectsAMissingOrInvalidIssue(t *testing.T) {
	t.Parallel()

	issues := map[string][]string{
		"without ISSUE":            nil,
		"with an empty ISSUE":      {"ISSUE="},
		"with a non-numeric ISSUE": {"ISSUE=abc"},
		"with ISSUE zero":          {"ISSUE=0"},
		"with a leading zero":      {"ISSUE=042"},
		"with a quote in ISSUE":    {"ISSUE=4'2"},
		"with only a quote":        {"ISSUE='"},
	}
	for shellName, head := range clientShells {
		for issueName, args := range issues {
			t.Run(shellName+"/"+issueName, func(t *testing.T) {
				t.Parallel()

				out, err := runMake(t, clientMakefile(t, head), nil, append([]string{"factory"}, args...)...)

				require.Error(t, err, out)
				require.Contains(t, out, usage)
			})
		}
	}
}

func TestFactoryMk_InitDoesNotUseTheShellOfTheClient(t *testing.T) {
	t.Parallel()
	want, err := runMake(t, clientMakefile(t, ""), nil, "factory-init")
	require.NoError(t, err, want)
	require.Contains(t, want, "factory-init: factory.json creado")

	for shellName, head := range clientShells {
		t.Run(shellName, func(t *testing.T) {
			t.Parallel()

			out, err := runMake(t, clientMakefile(t, head), nil, "factory-init")

			require.NoError(t, err, out)
			require.Equal(t, want, out, "factory-init hace lo mismo que con el shell por defecto")
		})
	}
}

func TestFactoryMk_DoctorDoesNotUseTheShellOfTheClient(t *testing.T) {
	t.Parallel()

	for shellName, head := range clientShells {
		t.Run(shellName, func(t *testing.T) {
			t.Parallel()

			// The client has no factory.json: factory-doctor runs and lists it.
			out, err := runMake(t, clientMakefile(t, head), nil, "factory-doctor")

			require.Error(t, err, out)
			require.Contains(t, out, "factory-doctor: faltan", "factory-doctor corre y lista lo que falta")
			require.Contains(t, out, "`factory.json` es inválido")
		})
	}
}

func TestFactoryMk_SaysWhenGoIsMissing(t *testing.T) {
	t.Parallel()
	env := append(withoutMakeVars(os.Environ()), "PATH="+t.TempDir())

	out, err := runMake(t, clientMakefile(t, ""), env, "factory", "ISSUE=42")

	require.Error(t, err, out)
	require.Contains(t, out, "make factory necesita Go")
	require.NotContains(t, out, usage)
}

func TestFactoryMk_DashboardSaysWhenGoIsMissing(t *testing.T) {
	t.Parallel()
	env := append(withoutMakeVars(os.Environ()), "PATH="+t.TempDir())

	out, err := runMake(t, clientMakefile(t, ""), env, "factory-dashboard")

	require.Error(t, err, out)
	require.Contains(t, out, "make factory-dashboard necesita Go en la máquina, aunque el repo no use Go: instalalo desde https://go.dev/dl/ y volvé a correrlo.")
}

func TestFactoryMk_StatsSaysWhenGoIsMissing(t *testing.T) {
	t.Parallel()
	env := append(withoutMakeVars(os.Environ()), "PATH="+t.TempDir())

	out, err := runMake(t, clientMakefile(t, ""), env, "factory-stats", "SINCE=2026-12-08")

	require.Error(t, err, out)
	require.Contains(t, out, "make factory-stats necesita Go en la máquina, aunque el repo no use Go: instalalo desde https://go.dev/dl/ y volvé a correrlo.")
}
