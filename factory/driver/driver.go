// Package driver is the deterministic Driver of the software factory: it
// takes an issue ready-for-agent through a Direct Run, from the preflight to
// the pull request ready for review, or through a Run with a Breakdown: it
// publishes its tickets as sub-issues, runs them in parallel, integrates them
// one at a time and then reviews and writes the pull request as a Direct Run. It keeps no state of its own: every
// start recomputes the Run from GitHub and git, so running it again is a
// Resume.
package driver

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Options are the inputs of a Run.
type Options struct {
	// Issue is the number of the issue of the Run.
	Issue int
	// Runtime is the value of FACTORY_RUNTIME; empty means DefaultRuntime.
	Runtime RuntimeName
	// RepoDir is the checkout of the HumanEngineer. The Driver fetches from
	// its origin and keeps its audit under RepoDir/.factory/, but never
	// touches its working tree.
	RepoDir string
	// ConfigPath is the path of the versioned config of the Driver.
	ConfigPath string
	// NewGitHub builds the GitHub of the Run from the validated config.
	NewGitHub func(GitHubConfig) GitHub
	// NewRuntime builds the Runtime of the Atomic Agents from the name of the
	// runtime of the Run and its validated config. An error fails the
	// preflight.
	NewRuntime func(name RuntimeName, cfg RuntimeConfig) (Runtime, error)
	// CheckRuntime checks, with the adapter of each runtime of the config,
	// what the preflight checks of it on the base of the Run, as
	// factory-doctor does on the checkout.
	CheckRuntime RuntimeCheck
	// Out is the terminal: it receives the log of the Run, which also goes
	// to .factory/issue-<n>/driver.log; nil discards it.
	Out io.Writer
}

// run is a Run in progress, after its preflight.
type run struct {
	runSetup
	repoDir string
	log     *runLog
	// summaryMu guards summary while the tickets of a Breakdown run in
	// parallel: see measure.
	summaryMu sync.Mutex
	summary   *runSummary
	// resume is the number of the Resume of this invocation, 0 for the first
	// one: its Attempts keep their audit under attemptsDir.
	resume int
	// worktreesMu serializes the git commands that create and remove
	// worktrees and branches in repoDir, which the tickets in parallel share.
	worktreesMu sync.Mutex
	// closes are the issues the pull request closes once it is ready: the
	// tickets done and the issue in a Run with a Breakdown; nil in a Direct
	// Run, whose pull request closes the issue.
	closes []int
}

func (r *run) issueDir() string {
	return issueDir(r.repoDir, r.issue.Number)
}

// issueDir is the folder of the audit of issue in the checkout repoDir.
func issueDir(repoDir string, issue int) string {
	return filepath.Join(repoDir, ".factory", fmt.Sprintf("issue-%d", issue))
}

// attemptsDir is the folder of the audit of the Attempts of this invocation.
func (r *run) attemptsDir() string {
	return resumeDir(r.issueDir(), r.resume)
}

func resumeDir(issueDir string, resume int) string {
	return filepath.Join(issueDir, "attempts", fmt.Sprintf("resume-%d", resume))
}

// firstFree returns the first number from from on whose folder dir does not
// exist yet. It only looks at which folders exist, never at what they hold.
func firstFree(from int, dir func(int) string) int {
	n := from
	// Any other error of Stat also ends the search: the folder cannot be told
	// apart, and writing the audit there fails the Run anyway.
	for {
		if _, err := os.Stat(dir(n)); err != nil {
			return n
		}
		n++
	}
}

func (r *run) branch() string {
	return fmt.Sprintf("factory/issue-%d", r.issue.Number)
}

// Run runs the Run of opts.Issue. It returns an error that says why the Run
// stopped and what the HumanEngineer has to do, and logs it with level error.
func Run(ctx context.Context, opts Options) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	log := openLog(ctx, out, issueDir(opts.RepoDir, opts.Issue))
	defer log.close()
	err := runIssue(ctx, opts, log)
	if err != nil {
		log.ErrorContext(ctx, fmt.Sprintf("el Run del issue #%d frenó: %v", opts.Issue, err))
	}
	return err
}

// runIssue is Run on log.
func runIssue(ctx context.Context, opts Options, log *runLog) error {
	st, err := preflight(ctx, opts, log)
	if err != nil {
		return err
	}
	log.InfoContext(ctx, fmt.Sprintf("preflight del issue #%d en verde (base %s).", opts.Issue, st.base))

	r := &run{runSetup: st, repoDir: opts.RepoDir, log: log}
	done, err := r.recompute(ctx)
	if err != nil {
		return fmt.Errorf("no se pudo recalcular el Run desde GitHub y git: %w", err)
	}
	if done.ready() {
		log.InfoContext(ctx, fmt.Sprintf("El PR del Run ya está listo para review: %s. No hay nada que hacer.", done.pr.URL))
		return nil
	}
	if st.breakdown != nil {
		return r.runBreakdown(ctx)
	}

	r.loadSummary(ctx, newRunSummary(modeDirect, r.issue.Number, []int{r.issue.Number}))
	r.publishSummary(ctx)
	pr, err := r.advance(ctx, done)
	r.summary.exit(err)
	r.publishSummary(ctx)
	if err != nil {
		return err
	}
	log.InfoContext(ctx, "PR listo para review: "+pr.URL)
	return nil
}

// advance runs the Stages the Run has not done yet, on a worktree recreated
// from the branch: implementation, review and PR. It returns the pull request
// ready.
func (r *run) advance(ctx context.Context, done progress) (PullRequest, error) {
	first := StageImplementation
	switch {
	case done.reviewed:
		first = StagePR
	case done.implemented:
		first = StageReview
	}
	worktree, err := r.prepareWorktree(ctx, first, r.base)
	if err != nil {
		return PullRequest{}, err
	}
	var pr PullRequest
	if done.implemented || done.reviewed {
		pr, err = r.openDraftPullRequest(ctx)
	} else {
		pr, worktree, err = r.implement(ctx, worktree)
	}
	if err != nil {
		return PullRequest{}, err
	}
	if !done.reviewed {
		if err := r.review(ctx, worktree, pr); err != nil {
			return PullRequest{}, err
		}
	}
	return pr, r.finishPullRequest(ctx, worktree, pr)
}
