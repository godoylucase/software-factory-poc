package driver

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// mainBranch is the remote branch a Run starts from.
const mainBranch = "origin/main"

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

// prepareWorktree (re)creates the worktree of the Run under
// .factory/issue-<n>/worktrees/, on the branch of the Run reset to
// startPoint.
func (r *run) prepareWorktree(ctx context.Context, stage Stage, startPoint string) (string, error) {
	worktree := filepath.Join(r.issueDir(), "worktrees", "run")
	if err := removeWorktree(ctx, r.repoDir, worktree); err != nil {
		return "", stageErr(stage, "no se pudo limpiar el worktree %s: %v", worktree, err)
	}
	if err := git(ctx, r.repoDir, "worktree", "add", "--quiet", "-B", r.branch(), worktree, startPoint); err != nil {
		return "", stageErr(stage, "no se pudo crear el worktree %s sobre %s: %v", worktree, startPoint, err)
	}
	return worktree, nil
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
