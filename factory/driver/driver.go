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
	"time"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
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
	// Adapters build the GitHub of the Run and the Runtime of each runtime of
	// the config from the validated config.
	Adapters Adapters
	// Out is the terminal: it receives the log of the Run, which also goes
	// to .factory/issue-<n>/driver.log; nil discards it.
	Out io.Writer
	// Clock tells the time the Run Summary measures; nil means time.Now. The
	// wall clock of the Run is real time, what the Retro measures: only the
	// tests change it.
	Clock Clock
}

// run is a Run in progress, after its preflight.
type run struct {
	runSetup
	repoDir string
	log     *runLog
	// summary is the Run Summary of this start, which records the events of
	// the Run.
	summary *summary
	// resume is the number of the Resume of this invocation, 0 for the first
	// one: its Attempts keep their audit under attemptsDir.
	resume int
	// answers are the questions and answers of the issues, for the Briefs.
	answers answersCache
	// clock is the clock of the Run, and started the start of this
	// invocation on it.
	clock   Clock
	started time.Time
}

// attemptsDir is the folder of the audit of the Attempts of this invocation.
func (r *run) attemptsDir() string {
	return r.ws.ResumeDir(r.resume)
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
	return r.ws.Branch()
}

// Run runs the Run of opts.Issue. It returns an error that says why the Run
// stopped and what the HumanEngineer has to do, and logs it with level error.
// While it runs it holds the lock of the issue, which only informs that the
// Run is alive.
func Run(ctx context.Context, opts Options) error {
	out := opts.Out
	if out == nil {
		out = io.Discard
	}
	ws := workspace.ForIssue(opts.RepoDir, opts.Issue)
	log := openLog(ctx, out, ws.Log())
	defer log.close()
	release := holdLock(ctx, log, ws.Lock())
	defer release()
	err := runIssue(ctx, opts, log)
	if err != nil {
		log.ErrorContext(ctx, StoppedMessage(opts.Issue, err))
	}
	return err
}

// runIssue is Run on log.
func runIssue(ctx context.Context, opts Options, log *runLog) error {
	clock := opts.Clock
	if clock == nil {
		clock = time.Now
	}
	started := clock()
	st, err := operationValue(ctx, log.Logger, OpPreflight, issueAttrs(opts.Issue), func() (runSetup, error) {
		return preflight(ctx, opts, log)
	})
	if err != nil {
		return err
	}
	log.InfoContext(ctx, fmt.Sprintf("preflight del issue #%d en verde (base %s).", opts.Issue, st.base))

	r := &run{runSetup: st, repoDir: opts.RepoDir, log: log, clock: clock, started: started}
	done, err := r.recompute(ctx)
	if err != nil {
		return fmt.Errorf("no se pudo recalcular el Run desde GitHub y git: %w", err)
	}
	if done.ready() {
		log.InfoContext(ctx, MsgPRAlreadyReady+done.pr.URL+". No hay nada que hacer.")
		return nil
	}
	if st.breakdown != nil {
		return r.runBreakdown(ctx)
	}

	r.loadSummary(ctx, modeDirect, []int{r.issue.Number})
	r.summary.publish(ctx)
	pr, err := r.advance(ctx, done)
	r.summary.exited(err)
	r.summary.publish(ctx)
	if err != nil {
		return err
	}
	log.InfoContext(ctx, MsgPRReady+pr.URL)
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
		pr, err = r.syncPR(ctx, first, r.directPRState(true))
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
	return pr, r.finishPullRequest(ctx, worktree, pr, r.directPRState(true))
}
