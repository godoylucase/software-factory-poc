package driver

import (
	"context"
)

// push pushes the commit worktree is on to the branch of the Run, from the
// work on ticket (0 for the issue of the Run).
func (r *run) push(ctx context.Context, stage Stage, ticket int, worktree string) error {
	err := r.operation(ctx, OpPush, stage, ticket, func() error {
		return git(ctx, worktree, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch())
	})
	if err != nil {
		return stageErr(stage, "no se pudo pushear %s: %v", r.branch(), err)
	}
	return nil
}
