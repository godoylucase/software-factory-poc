package driver

// Worktrees is the module of worktrees of a Run, for the external tests that
// run it on the real git repos of gitrepo_test.go.
type Worktrees = worktrees

// NewWorktrees is the module of worktrees of the Run of issue in the
// checkout repoDir.
func NewWorktrees(repoDir string, issue int) *Worktrees {
	return newWorktrees(repoDir, issue)
}

// StageWorktreeErr is the error that prepareWorktree and
// prepareTicketWorktree give the HumanEngineer for err, a failure of
// Worktrees.
func StageWorktreeErr(stage Stage, err error) error {
	return stageWorktreeErr(stage, err)
}

// PreflightWorktreeErr is the error that the preflight gives the
// HumanEngineer for err, a failure of the worktree of the preflight on base.
func PreflightWorktreeErr(base string, err error) error {
	return preflightWorktreeErr(base, err)
}
