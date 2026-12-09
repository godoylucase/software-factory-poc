package driver

import (
	"context"
)

// push pushes the commit worktree is on to the branch of the Run.
func (r *run) push(ctx context.Context, stage Stage, worktree string) error {
	if err := git(ctx, worktree, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch()); err != nil {
		return stageErr(stage, "no se pudo pushear %s: %v", r.branch(), err)
	}
	return nil
}
