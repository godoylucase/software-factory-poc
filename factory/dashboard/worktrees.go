package dashboard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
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

// inRepo says whether wt is checkout or a worktree of its repo, the same
// worktrees that worktrees lists. It does not run git: it reads the files
// git keeps of the worktrees, so it costs a few reads.
func inRepo(checkout, wt string) bool {
	if !filepath.IsAbs(wt) {
		return false
	}
	if filepath.Clean(wt) == filepath.Clean(checkout) {
		return true
	}
	common, ok := commonDir(checkout)
	if !ok {
		return false
	}
	other, ok := commonDir(wt)
	return ok && other == common
}

// commonDir is the folder of git that the worktrees of the repo of wt share,
// with its symbolic links resolved; false if wt is not the root of a
// worktree. The .git of the main worktree is that folder. The .git of
// another one is a file that names its folder inside it, and that folder
// names the worktree back and the shared folder.
func commonDir(wt string) (string, bool) {
	dotGit := filepath.Join(wt, ".git")
	info, err := os.Stat(dotGit) //nolint:gosec // only the .git of a worktree the page names, which is only read
	if err != nil {
		return "", false
	}
	if info.IsDir() {
		return resolved(dotGit)
	}
	gitDir, ok := readGitPath(dotGit, "gitdir: ")
	if !ok {
		return "", false
	}
	back, ok := readGitPath(filepath.Join(gitDir, "gitdir"), "")
	if !ok {
		return "", false
	}
	self, okSelf := resolved(dotGit)
	b, okBack := resolved(back)
	if !okSelf || !okBack || b != self {
		return "", false
	}
	common, ok := readGitPath(filepath.Join(gitDir, "commondir"), "")
	if !ok {
		return "", false
	}
	return resolved(common)
}

// readGitPath is the path that the file of git at path holds after prefix,
// relative to the folder of the file if it is not absolute; false if the
// file cannot be read or does not start with prefix.
func readGitPath(path, prefix string) (string, bool) {
	raw, err := os.ReadFile(path) //nolint:gosec // a file of git of a worktree of the repo the Dashboard shows
	if err != nil {
		return "", false
	}
	p, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), prefix)
	if !ok || p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(filepath.Dir(path), p)
	}
	return p, true
}

// resolved is path with its symbolic links resolved; false if it does not
// exist.
func resolved(path string) (string, bool) {
	p, err := filepath.EvalSymlinks(path)
	return p, err == nil
}
