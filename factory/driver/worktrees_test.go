package driver_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// twoCommits commits on main of repo, after the one it has, and returns both
// commits, the old one first.
func twoCommits(t *testing.T, repo testRepo) (before, after string) {
	t.Helper()
	before = strings.TrimSpace(runGit(t, repo.dir, "rev-parse", "main"))
	repo.commitFile(t, "next.txt", "x", "test: un commit más")
	after = strings.TrimSpace(runGit(t, repo.dir, "rev-parse", "main"))
	return before, after
}

// requireOn checks that the worktree at path is on branch at commit, without
// what an earlier worktree left there.
func requireOn(t *testing.T, path, branch, commit string) {
	t.Helper()
	require.Equal(t, branch, strings.TrimSpace(runGit(t, path, "rev-parse", "--abbrev-ref", "HEAD")), "the branch")
	require.Equal(t, commit, strings.TrimSpace(runGit(t, path, "rev-parse", "HEAD")), "reset to the new start point")
	require.NoFileExists(t, filepath.Join(path, "leftover.txt"), "a recreated worktree")
	require.Empty(t, strings.TrimSpace(runGit(t, path, "status", "--porcelain")), "a clean worktree")
}

func TestWorktrees_RecreateTheWorktreeOfTheRunOnANewStartPoint(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	before, after := twoCommits(t, repo)
	w := driver.NewWorktrees(repo.dir, 42)

	first, err := w.Run(t.Context(), before)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(first, "leftover.txt"), []byte("x"), 0o600))
	second, err := w.Run(t.Context(), after)

	require.NoError(t, err)
	require.Equal(t, layout(repo.dir).RunWorktree(), first)
	require.Equal(t, first, second, "the same worktree")
	requireOn(t, second, runBranch, after)
	require.Len(t, worktrees(t, repo.dir), 2, "the checkout and the worktree of the Run")
}

func TestWorktrees_RemoveRunLeavesTheBranchOfTheRun(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	path, err := w.Run(t.Context(), "main")
	require.NoError(t, err)

	require.NoError(t, w.RemoveRun(t.Context()))

	require.NoDirExists(t, path)
	require.Len(t, worktrees(t, repo.dir), 1, "only the checkout")
	require.Contains(t, branches(t, repo.dir), runBranch, "the branch of the Run stays")
}

func TestWorktrees_RecreateTheWorktreeOfATicketOnANewStartPoint(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	before, after := twoCommits(t, repo)
	w := driver.NewWorktrees(repo.dir, 42)

	first, err := w.Ticket(t.Context(), 101, before)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(first, "leftover.txt"), []byte("x"), 0o600))
	second, err := w.Ticket(t.Context(), 101, after)

	require.NoError(t, err)
	require.Equal(t, layout(repo.dir).TicketWorktree(101), first)
	require.Equal(t, first, second, "the same worktree")
	requireOn(t, second, workspace.TicketBranch(101), after)
}

func TestWorktrees_RemoveTicketRemovesItsWorktreeAndItsBranch(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	path, err := w.Ticket(t.Context(), 101, "main")
	require.NoError(t, err)
	require.Contains(t, branches(t, repo.dir), workspace.TicketBranch(101))

	require.NoError(t, w.RemoveTicket(t.Context(), 101))

	require.NoDirExists(t, path)
	require.Len(t, worktrees(t, repo.dir), 1, "only the checkout")
	require.NotContains(t, branches(t, repo.dir), workspace.TicketBranch(101))
}

func TestWorktrees_TheCleanupOfThePreflightLeavesNoWorktree(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	mainHead := strings.TrimSpace(runGit(t, repo.dir, "rev-parse", "main"))
	w := driver.NewWorktrees(repo.dir, 42)

	path, err := w.Preflight(t.Context(), "main")
	require.NoError(t, err)
	require.Equal(t, layout(repo.dir).PreflightWorktree(), path)
	require.Equal(t, "HEAD", strings.TrimSpace(runGit(t, path, "rev-parse", "--abbrev-ref", "HEAD")), "detached")
	require.Equal(t, mainHead, strings.TrimSpace(runGit(t, path, "rev-parse", "HEAD")), "on the base")
	require.Len(t, worktrees(t, repo.dir), 2)
	require.NoError(t, w.RemovePreflight(t.Context()))

	require.NoDirExists(t, path)
	require.Len(t, worktrees(t, repo.dir), 1, "git keeps no record of the worktree")
	require.Equal(t, []string{"main"}, branches(t, repo.dir), "creates no branch")
}

func TestWorktrees_TheCleanupOfThePreflightSaysWhyItCouldNotRemoveTheWorktree(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	path, err := w.Preflight(t.Context(), "main")
	require.NoError(t, err)
	// A folder of the worktree whose entries cannot be removed.
	blockRemoval(t, filepath.Join(path, "stuck"))

	err = w.RemovePreflight(t.Context())

	require.Error(t, err)
	require.DirExists(t, path)
}

// blockRemoval leaves at path a folder that is not a worktree and that
// neither git nor the file system can remove, so that recreating the worktree
// at path fails while cleaning it.
func blockRemoval(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(path, 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(path, "stuck.txt"), []byte("x"), 0o600))
	require.NoError(t, os.Chmod(path, 0o500))       //nolint:gosec // a folder whose entries cannot be removed
	t.Cleanup(func() { _ = os.Chmod(path, 0o750) }) //nolint:gosec // so that t.TempDir can remove it
}

func TestWorktrees_TheErrorOfAStageSaysTheWorktreeAndTheStartPointItCouldNotCreate(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	path := layout(repo.dir).RunWorktree()

	_, runErr := w.Run(t.Context(), "no-such-ref")
	_, ticketErr := w.Ticket(t.Context(), 101, "no-such-ref")

	require.Error(t, runErr)
	require.EqualError(t, driver.StageWorktreeErr(driver.StageImplementation, runErr),
		fmt.Sprintf("Stage implementation: no se pudo crear el worktree %s sobre no-such-ref: %v", path, errors.Unwrap(runErr)))
	require.Error(t, ticketErr)
	require.EqualError(t, driver.StageWorktreeErr(driver.StageIntegration, ticketErr),
		fmt.Sprintf("Stage integration: no se pudo crear el worktree %s sobre no-such-ref: %v",
			layout(repo.dir).TicketWorktree(101), errors.Unwrap(ticketErr)))
}

func TestWorktrees_TheErrorOfAStageSaysTheWorktreeItCouldNotClean(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	path := layout(repo.dir).TicketWorktree(101)
	blockRemoval(t, path)

	_, err := w.Ticket(t.Context(), 101, "main")

	require.Error(t, err)
	require.EqualError(t, driver.StageWorktreeErr(driver.StageImplementation, err),
		fmt.Sprintf("Stage implementation: no se pudo limpiar el worktree %s: %v", path, errors.Unwrap(err)))
}

func TestWorktrees_TheErrorOfThePreflightSaysTheBaseItCouldNotCreateTheWorktreeOn(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)

	_, err := w.Preflight(t.Context(), "origin/no-such-branch")

	require.Error(t, err)
	require.EqualError(t, driver.PreflightWorktreeErr("origin/no-such-branch", err),
		fmt.Sprintf("preflight: no se pudo crear el worktree del preflight sobre origin/no-such-branch: %v", errors.Unwrap(err)))
}

func TestWorktrees_TheErrorOfThePreflightSaysTheWorktreeItCouldNotClean(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	path := layout(repo.dir).PreflightWorktree()
	blockRemoval(t, path)

	_, err := w.Preflight(t.Context(), "main")

	require.Error(t, err)
	require.EqualError(t, driver.PreflightWorktreeErr("main", err),
		fmt.Sprintf("preflight: no se pudo limpiar el worktree del preflight %s: %v", path, errors.Unwrap(err)))
}

func TestWorktrees_TheTicketsInParallelShareTheRepo(t *testing.T) {
	t.Parallel()
	repo := newTestRepo(t)
	w := driver.NewWorktrees(repo.dir, 42)
	tickets := []int{101, 102, 103, 104, 105, 106}

	var wg sync.WaitGroup
	errs := make([]error, len(tickets))
	for i, ticket := range tickets {
		wg.Go(func() {
			if _, err := w.Ticket(t.Context(), ticket, "main"); err != nil {
				errs[i] = err
				return
			}
			errs[i] = w.RemoveTicket(t.Context(), ticket)
		})
	}
	wg.Wait()

	for i, err := range errs {
		require.NoError(t, err, fmt.Sprintf("ticket #%d", tickets[i]))
	}
	require.Len(t, worktrees(t, repo.dir), 1, "every worktree removed")
	require.Equal(t, []string{"main"}, branches(t, repo.dir), "every branch removed")
}
