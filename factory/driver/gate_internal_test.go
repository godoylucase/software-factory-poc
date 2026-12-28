package driver

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// gatesRepo creates a git repo with one commit and returns its folder.
func gatesRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gatesGit(t, dir, "init", "--quiet")
	gatesCommit(t, dir, "a.txt")
	return dir
}

// gatesGit runs git with args in dir, as an author that needs no config.
func gatesGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...) //nolint:gosec // the test runs git with its own arguments
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

// gatesEdit writes name in dir without committing it.
func gatesEdit(t *testing.T, dir, name string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(name), 0o600))
}

// gatesCommit writes name in dir and commits it.
func gatesCommit(t *testing.T, dir, name string) {
	t.Helper()
	gatesEdit(t, dir, name)
	gatesGit(t, dir, "add", "-A")
	gatesGit(t, dir, "commit", "--quiet", "-m", name)
}

// gatesHead returns the full hash of the HEAD of dir.
func gatesHead(t *testing.T, dir string) string {
	t.Helper()
	head, err := gitOutput(t.Context(), dir, "rev-parse", "HEAD")
	require.NoError(t, err)
	return head
}

func TestGreenGates_AGreenGateOnACleanWorktreeIsGreenOnlyOnItsHead(t *testing.T) {
	t.Parallel()
	dir := gatesRepo(t)
	var g greenGates

	g.passed(t.Context(), dir)
	x := gatesHead(t, dir)
	gatesCommit(t, dir, "b.txt")
	g.committed(t.Context(), dir)
	y := gatesHead(t, dir)

	require.True(t, g.green(x), "the commit on which the Gate ran")
	require.False(t, g.green(y), "a later commit on which the Gate did not run")
}

func TestGreenGates_AGreenGateOnUncommittedChangesIsGreenOnTheNextCommit(t *testing.T) {
	t.Parallel()
	dir := gatesRepo(t)
	before := gatesHead(t, dir)
	var g greenGates

	gatesEdit(t, dir, "b.txt")
	g.passed(t.Context(), dir)
	require.False(t, g.green(before), "the Gate did not run on the HEAD before the changes")
	gatesCommit(t, dir, "b.txt")
	g.committed(t.Context(), dir)
	after := gatesHead(t, dir)

	require.True(t, g.green(after), "the commit that records what the Gate ran on")
	require.False(t, g.green(before))

	gatesCommit(t, dir, "c.txt")
	g.committed(t.Context(), dir)
	require.False(t, g.green(gatesHead(t, dir)), "only the next commit of the worktree")
}

func TestGreenGates_ARedGateForgetsWhatWasPending(t *testing.T) {
	t.Parallel()
	dir := gatesRepo(t)
	before := gatesHead(t, dir)
	var g greenGates

	gatesEdit(t, dir, "b.txt")
	g.passed(t.Context(), dir)
	g.forget(dir)
	gatesCommit(t, dir, "b.txt")
	g.committed(t.Context(), dir)

	require.False(t, g.green(gatesHead(t, dir)), "the last Gate on the changes was red")
	require.False(t, g.green(before))
}

func TestGreenGates_PendingIsPerWorktree(t *testing.T) {
	t.Parallel()
	dir, other := gatesRepo(t), gatesRepo(t)
	var g greenGates

	gatesEdit(t, dir, "b.txt")
	g.passed(t.Context(), dir)
	gatesCommit(t, other, "b.txt")
	g.committed(t.Context(), other)

	require.False(t, g.green(gatesHead(t, other)), "the Gate ran on another worktree")
	gatesCommit(t, dir, "b.txt")
	g.committed(t.Context(), dir)
	require.True(t, g.green(gatesHead(t, dir)))
}
