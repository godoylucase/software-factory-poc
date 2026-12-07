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
	// Out receives the progress messages of the Run; nil discards them.
	Out io.Writer
}

// run is a Run in progress, after its preflight.
type run struct {
	runSetup
	repoDir string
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
	return filepath.Join(r.repoDir, ".factory", fmt.Sprintf("issue-%d", r.issue.Number))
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
// stopped and what the HumanEngineer has to do.
func Run(ctx context.Context, opts Options) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	st, err := preflight(ctx, opts)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "preflight del issue #%d en verde (base %s).\n", opts.Issue, st.base); err != nil {
		return err
	}

	r := &run{runSetup: st, repoDir: opts.RepoDir}
	done, err := r.recompute(ctx)
	if err != nil {
		return fmt.Errorf("no se pudo recalcular el Run desde GitHub y git: %w", err)
	}
	if done.ready() {
		_, err := fmt.Fprintf(out, "El PR del Run ya está listo para review: %s. No hay nada que hacer.\n", done.pr.URL)
		return err
	}
	if st.breakdown != nil {
		return r.runBreakdown(ctx, out)
	}

	r.summary = r.loadSummary(ctx, out, newRunSummary(modeDirect, r.issue.Number, []int{r.issue.Number}))
	r.summary.publish(ctx, r.github, out)
	pr, err := r.advance(ctx, done)
	r.summary.exit(err)
	r.summary.publish(ctx, r.github, out)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "PR listo para review: %s\n", pr.URL)
	return err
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
		if err := r.review(ctx, worktree); err != nil {
			return PullRequest{}, err
		}
	}
	return pr, r.finishPullRequest(ctx, worktree, pr)
}
