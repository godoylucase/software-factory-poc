package driver

import (
	"context"
	"fmt"
	"strings"
)

// push pushes the commit worktree is on to the branch of the Run, from the
// work on ticket (0 for the issue of the Run). Once pushed, it copies to the
// Run Summary the Autonomous Decisions of the commits that reached the branch
// of the Run with the push: a commit that never reaches it, as the one of a
// Run that stops before pushing, records none.
func (r *run) push(ctx context.Context, stage Stage, ticket int, worktree string) error {
	before, beforeErr := r.remoteHead(ctx, worktree)
	err := r.operation(ctx, OpPush, stage, ticket, func() error {
		return git(ctx, worktree, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch())
	})
	if err != nil {
		return stageErr(stage, "no se pudo pushear %s: %v", r.branch(), err)
	}
	if beforeErr != nil {
		r.summary.warn(fmt.Sprintf("no se pudo leer la rama %s antes de pushear (%v): "+
			"las Autonomous Decisions de este push no figuran en el Run Summary", r.branch(), beforeErr))
		return nil
	}
	r.decisionsPushed(ctx, worktree, before)
	return nil
}

// remoteHead returns the commit the branch of the Run is on in origin, or the
// base ref of the config if the branch does not exist yet.
func (r *run) remoteHead(ctx context.Context, worktree string) (string, error) {
	out, err := gitOutput(ctx, worktree, "ls-remote", "origin", "refs/heads/"+r.branch())
	if err != nil {
		return "", err
	}
	sha, _, _ := strings.Cut(strings.TrimSpace(out), "\t")
	if sha == "" {
		return r.cfg.baseRef(), nil
	}
	return sha, nil
}

// decisionsPushed copies to the Run Summary the Autonomous Decisions of the
// commits of the Driver between before and the commit worktree is on. The
// measurement is never a Gate: if it cannot read them, it warns.
func (r *run) decisionsPushed(ctx context.Context, worktree, before string) {
	l, err := ReadLedger(ctx, worktree, before, r.issue.Number, "HEAD")
	if err != nil {
		r.summary.warn(fmt.Sprintf("no se pudo leer el Run Ledger de lo que se pusheó (%v): "+
			"sus Autonomous Decisions no figuran en el Run Summary", err))
		return
	}
	if len(l.Decisions) > 0 {
		r.summary.decided(l.Decisions)
	}
}
