package driver

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sync"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// worktrees creates, recreates and removes the worktrees of a Run in the
// checkout, with the paths and the branches of workspace: the one of the Run,
// the one of each ticket, with its branch, and the one of the preflight. The
// tickets in parallel share them, so every operation holds the same mutex.
type worktrees struct {
	repoDir string
	ws      workspace.Issue
	// mu serializes the git commands that create and remove worktrees and
	// branches in repoDir.
	mu sync.Mutex
}

func newWorktrees(repoDir string, issue int) *worktrees {
	return &worktrees{repoDir: repoDir, ws: workspace.ForIssue(repoDir, issue)}
}

// worktreeError is a worktree that could not be (re)created: the old one
// could not be removed, or the new one could not be added on startPoint. The
// caller turns it into its message for the HumanEngineer.
type worktreeError struct {
	path       string
	startPoint string
	// add says that the new worktree could not be added; false, that the old
	// one could not be removed.
	add bool
	err error
}

func (e *worktreeError) Error() string {
	if e.add {
		return fmt.Sprintf("no se pudo crear el worktree %s sobre %s: %v", e.path, e.startPoint, e.err)
	}
	return fmt.Sprintf("no se pudo limpiar el worktree %s: %v", e.path, e.err)
}

func (e *worktreeError) Unwrap() error { return e.err }

// Run (re)creates the worktree of the Run on its branch, reset to startPoint.
func (w *worktrees) Run(ctx context.Context, startPoint string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.recreate(ctx, w.ws.RunWorktree(), startPoint, "-B", w.ws.Branch())
}

// RemoveRun removes the worktree of the Run; its branch stays.
func (w *worktrees) RemoveRun(ctx context.Context) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return removeWorktree(ctx, w.repoDir, w.ws.RunWorktree())
}

// Ticket (re)creates the worktree of ticket t on its branch, reset to
// startPoint.
func (w *worktrees) Ticket(ctx context.Context, t int, startPoint string) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.recreate(ctx, w.ws.TicketWorktree(t), startPoint, "-B", workspace.TicketBranch(t))
}

// RemoveTicket removes the worktree of ticket t and its branch.
func (w *worktrees) RemoveTicket(ctx context.Context, t int) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := removeWorktree(ctx, w.repoDir, w.ws.TicketWorktree(t)); err != nil {
		return err
	}
	return git(ctx, w.repoDir, "branch", "--quiet", "-D", workspace.TicketBranch(t))
}

// Preflight (re)creates the worktree of the preflight, detached on base. Its
// cleanup removes it and its record in git, and never fails: a worktree left
// behind is removed by the next preflight.
func (w *worktrees) Preflight(ctx context.Context, base string) (path string, cleanup func(), err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	path, err = w.recreate(ctx, w.ws.PreflightWorktree(), base, "--detach")
	if err != nil {
		return "", nil, err
	}
	cleanup = func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		_ = removeWorktree(context.WithoutCancel(ctx), w.repoDir, path)
	}
	return path, cleanup, nil
}

// recreate removes the worktree at path, if there is one, and adds it again
// on startPoint with the options of git worktree add opts. w.mu is held.
func (w *worktrees) recreate(ctx context.Context, path, startPoint string, opts ...string) (string, error) {
	if err := removeWorktree(ctx, w.repoDir, path); err != nil {
		return "", &worktreeError{path: path, startPoint: startPoint, err: err}
	}
	args := append([]string{"worktree", "add", "--quiet"}, opts...)
	args = append(args, path, startPoint)
	if err := git(ctx, w.repoDir, args...); err != nil {
		return "", &worktreeError{path: path, startPoint: startPoint, add: true, err: err}
	}
	return path, nil
}

// removeWorktree removes the worktree at path, if there is one.
func removeWorktree(ctx context.Context, repoDir, path string) error {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return git(ctx, repoDir, "worktree", "prune")
	}
	if err := git(ctx, repoDir, "worktree", "remove", "--force", path); err != nil {
		if err := os.RemoveAll(path); err != nil {
			return err
		}
		return git(ctx, repoDir, "worktree", "prune")
	}
	return nil
}

// stageWorktreeErr is the error of stage for err, a failure of worktrees: the
// text of a worktreeError is already the one for the HumanEngineer.
func stageWorktreeErr(stage Stage, err error) error {
	return stageErr(stage, "%v", err)
}
