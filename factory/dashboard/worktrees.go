package dashboard

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// gitTimeout bounds `git worktree list`, so a stuck git never stalls the
// page.
const gitTimeout = 5 * time.Second

// worktrees are the worktrees of the repo of checkout, as `git worktree list`
// gives them, without config. If git cannot list them (checkout is not a
// repo, or git is missing), the only worktree is checkout itself.
func worktrees(ctx context.Context, checkout string) []string {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", checkout, "worktree", "list", "--porcelain").Output() //nolint:gosec // checkout is the directory the HumanEngineer opened the Dashboard on
	if err != nil {
		return []string{checkout}
	}
	var paths []string
	for l := range strings.SplitSeq(string(out), "\n") {
		if path, ok := strings.CutPrefix(l, "worktree "); ok {
			paths = append(paths, path)
		}
	}
	if len(paths) == 0 {
		return []string{checkout}
	}
	return paths
}
