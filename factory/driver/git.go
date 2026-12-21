package driver

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// git runs git in dir. Its error carries the standard error of git.
func git(ctx context.Context, dir string, args ...string) error {
	_, err := gitOutput(ctx, dir, args...)
	return err
}

// gitOutput runs git in dir and returns its trimmed standard output.
func gitOutput(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...) //nolint:gosec // the Driver chooses the git arguments
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// prepareWorktree (re)creates the worktree of the Run on the branch of the
// Run reset to startPoint, with the error of stage.
func (r *run) prepareWorktree(ctx context.Context, stage Stage, startPoint string) (string, error) {
	var worktree string
	err := r.operation(ctx, OpCreateWorktree, stage, 0, func() error {
		var err error
		worktree, err = r.worktrees.Run(ctx, startPoint)
		return err
	})
	if err != nil {
		return "", stageWorktreeErr(stage, err)
	}
	return worktree, nil
}

// prepareTicketWorktree (re)creates the worktree of ticket t, on its branch
// reset to startPoint, with the error of stage.
func (r *run) prepareTicketWorktree(ctx context.Context, stage Stage, t int, startPoint string) (string, error) {
	var worktree string
	err := r.operation(ctx, OpCreateWorktree, stage, t, func() error {
		var err error
		worktree, err = r.worktrees.Ticket(ctx, t, startPoint)
		return err
	})
	if err != nil {
		return "", stageWorktreeErr(stage, err)
	}
	return worktree, nil
}

// head is where HEAD of a worktree is: its commit and its branch.
type head struct {
	commit string
	// branch is the branch HEAD is on, or HEAD if it is detached.
	branch string
}

func (h head) String() string {
	return fmt.Sprintf("%s en %s", h.branch, h.commit)
}

// changed says what changed from before to h.
func (h head) changed(before head) string {
	if h.branch != before.branch {
		return "la rama"
	}
	return "HEAD"
}

func headOf(ctx context.Context, worktree string) (head, error) {
	commit, err := gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return head{}, err
	}
	branch, err := gitOutput(ctx, worktree, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return head{}, err
	}
	return head{commit: commit, branch: branch}, nil
}
