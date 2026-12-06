package driver

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// The trailers of the commits of the Driver.
const (
	// trailerRun carries the issue of the Run on every commit of the Driver.
	trailerRun = "Factory-Run"
	// trailerReview carries reviewDone on the commit that ends the review.
	trailerReview = "Factory-Review"
	// trailerBehaviorChange carries each Behavior Change of the Implementer.
	trailerBehaviorChange = "Behavior-Change"
)

// reviewDone is the value of the Factory-Review trailer.
const reviewDone = "done"

// commit commits everything in the worktree with message. A commit without a
// diff is an empty commit.
func (r *run) commit(ctx context.Context, stage Stage, worktree, message string) error {
	if err := git(ctx, worktree, "add", "--all"); err != nil {
		return stageErr(stage, "no se pudo preparar el commit: %v", err)
	}
	cmd := exec.CommandContext(ctx, "git", "commit", "--quiet", "--allow-empty", "--file", "-")
	cmd.Dir = worktree
	cmd.Stdin = strings.NewReader(message)
	if out, err := cmd.CombinedOutput(); err != nil {
		return stageErr(stage, "no se pudo commitear: %v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// push pushes the commit worktree is on to the branch of the Run.
func (r *run) push(ctx context.Context, stage Stage, worktree string) error {
	if err := git(ctx, worktree, "push", "--quiet", "origin", "HEAD:refs/heads/"+r.branch()); err != nil {
		return stageErr(stage, "no se pudo pushear %s: %v", r.branch(), err)
	}
	return nil
}

// writeTrailers writes the trailers every commit of the Driver carries:
// Factory-Run: <run> and a Behavior-Change: trailer for each of changes.
func writeTrailers(b *strings.Builder, run int, changes []behaviorChange) {
	fmt.Fprintf(b, "%s: %d\n", trailerRun, run)
	for _, bc := range changes {
		fmt.Fprintf(b, "%s: %s\n", trailerBehaviorChange, oneLine(bc.Description))
	}
}
