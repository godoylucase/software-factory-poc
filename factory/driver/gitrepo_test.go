package driver_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// scriptedMakefile is the Makefile of the temporary repos. It includes
// factory.mk, as the client contract asks. Its factory-gate,
// the Gate of the ticket, runs check and test-integration; each fails when
// the file fail-<target> is in the tree, so a test makes the Gate red on a
// commit by committing that file. check also fails when outsideRed is in the
// checkout of the HumanEngineer, four levels above a worktree of the Driver:
// that turns the Gate red without touching the branch.
const scriptedMakefile = `include factory/factory.mk

check:
	@if [ -f fail-check ] || [ -f ../../../../` + outsideRed + ` ]; then echo "check: algo salió mal"; exit 1; fi
	@echo "check: verde"

test-integration:
	@if [ -f fail-test-integration ]; then echo "test-integration: algo salió mal"; exit 1; fi
	@echo "test-integration: verde"

` + factoryGateRule

// factoryGateRule is the rule of factory-gate in scriptedMakefile.
const factoryGateRule = "factory-gate: check test-integration\n"

// outsideRed is the file of the checkout that turns check red in the
// worktrees of the Driver.
const outsideRed = "fail-check-outside"

// clientFiles are the files of the client contract in the temporary repos,
// besides the scripted Makefile: with them, main meets the contract the
// preflight checks.
var clientFiles = map[string]string{
	"factory/factory.mk":  "# factory.mk de los tests: el Makefile solo tiene que incluirlo.\n",
	"AGENTS.md":           "# Agentes\n\n- **Breakdown**: `/to-tickets` sigue la [regla](factory/docs/to-tickets.md).\n",
	"CLAUDE.md":           "@AGENTS.md\n",
	"CODING_STANDARDS.md": "# Estándares\n",
	"GLOSSARY.md":         "# Glosario\n",
	"AUTONOMY.md":         "# Autonomía\n",
	".gitignore":          ".factory/\n",
}

// testRepo is a real git repo for a test: a bare remote and a clone of it,
// whose main has the scripted Makefile and the files of the client contract.
type testRepo struct {
	dir    string
	remote string
}

// newTestRepo creates the bare remote and the clone, with main pushed.
func newTestRepo(t *testing.T) testRepo {
	t.Helper()
	root := t.TempDir()
	r := testRepo{dir: filepath.Join(root, "repo"), remote: filepath.Join(root, "remote.git")}

	runGit(t, root, "init", "--bare", "--initial-branch=main", r.remote)
	runGit(t, root, "clone", r.remote, r.dir)
	// The Driver runs git with the config of the machine; the identity of its
	// commits and the absence of signing come from the config of the clone.
	runGit(t, r.dir, "config", "user.name", "Driver")
	runGit(t, r.dir, "config", "user.email", "driver@example.com")
	runGit(t, r.dir, "config", "commit.gpgsign", "false")
	runGit(t, r.dir, "checkout", "-B", "main")
	for name, content := range clientFiles {
		path := filepath.Join(r.dir, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
		runGit(t, r.dir, "add", name)
	}
	r.commitFile(t, "Makefile", scriptedMakefile, "chore: cliente de la factory con el Makefile guionado")
	runGit(t, r.dir, "push", "origin", "main")
	return r
}

// commitFile writes name in the clone and commits it on the current branch.
func (r testRepo) commitFile(t *testing.T, name, content, msg string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(r.dir, name), []byte(content), 0o600))
	runGit(t, r.dir, "add", name)
	runGit(t, r.dir, "commit", "-m", msg)
}

// pushRunBranch creates the branch of the Run from main in the remote with
// the file name committed on top, and leaves the clone on main.
func (r testRepo) pushRunBranch(t *testing.T, name string) {
	t.Helper()
	branch := runBranch
	runGit(t, r.dir, "checkout", "-b", branch, "main")
	r.commitFile(t, name, "x", "test: "+name)
	runGit(t, r.dir, "push", "origin", branch)
	runGit(t, r.dir, "checkout", "main")
	runGit(t, r.dir, "branch", "-D", branch)
}

// rejectPushes installs a pre-receive hook in the remote that rejects every
// push of a commit whose message contains text.
func (r testRepo) rejectPushes(t *testing.T, text string) {
	t.Helper()
	hooks := filepath.Join(r.remote, "hooks")
	// The local config wins over a core.hooksPath of the machine.
	runGit(t, r.remote, "config", "core.hooksPath", hooks)
	script := `#!/bin/sh
while read -r old new ref; do
	if git log -1 --format=%B "$new" | grep -qF '` + text + `'; then
		echo "rechazado por el remoto"
		exit 1
	fi
done
`
	require.NoError(t, writeExecutable(filepath.Join(hooks, "pre-receive"), script))
}

// writeExecutable writes an executable script while no other test of the
// package can fork. A process forked during the write inherits the open file
// until its exec, and Linux refuses to run a file that is open for writing
// ("text file busy").
func writeExecutable(path, script string) error {
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	return os.WriteFile(path, []byte(script), 0o700) //nolint:gosec // the hook must be executable
}

// branches lists the branches of the git repo at dir.
func branches(t *testing.T, dir string) []string {
	t.Helper()
	out := runGit(t, dir, "for-each-ref", "--format=%(refname:short)", "refs/heads")
	return strings.Fields(out)
}

// worktrees lists the worktrees of the git repo at dir.
func worktrees(t *testing.T, dir string) []string {
	t.Helper()
	var paths []string
	for line := range strings.Lines(runGit(t, dir, "worktree", "list", "--porcelain")) {
		if p, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree "); ok {
			paths = append(paths, p)
		}
	}
	return paths
}

// withoutGitConfig returns env without the variables that set the config of
// git, such as GIT_CONFIG_COUNT and GIT_CONFIG_PARAMETERS.
func withoutGitConfig(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, "GIT_CONFIG") {
			out = append(out, kv)
		}
	}
	return out
}

// runGit runs git in dir with a fixed identity and without the global or
// system config of the machine nor the one of the environment, and returns
// its output.
func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...) //nolint:gosec // the tests choose the git arguments
	cmd.Dir = dir
	cmd.Env = append(withoutGitConfig(os.Environ()),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
	)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
	return string(out)
}

// Some terminals set safe.bareRepository=explicit through the environment,
// which makes git refuse the bare remote of testRepo.
func TestRunGit_IgnoresTheGitConfigOfTheEnvironment(t *testing.T) {
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "safe.bareRepository")
	t.Setenv("GIT_CONFIG_VALUE_0", "explicit")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'safe.bareRepository'='explicit'")

	repo := newTestRepo(t)

	require.Equal(t, []string{"main"}, branches(t, repo.remote))
}
