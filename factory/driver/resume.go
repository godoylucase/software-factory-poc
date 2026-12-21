package driver

import (
	"context"
	"fmt"
)

// progress is what a Run already did, recomputed from GitHub and git at every
// start: the Driver keeps no state of its own and never reads .factory/ to
// decide.
type progress struct {
	// implemented says that the branch of the Run has the commit of the
	// Implementer: Refs #<n> with the trailer Factory-Run: <n> and without
	// Factory-Review.
	implemented bool
	// reviewed says that the branch has the commit with Factory-Review: done.
	reviewed bool
	// pr is the open pull request of the branch, if found.
	pr    PullRequest
	found bool
}

// ready says that the pull request of the Run is ready for review: the Run is
// over.
func (p progress) ready() bool {
	return p.found && !p.pr.Draft
}

// recompute recomputes the progress of the Run from the pull request of its
// branch and the commits of the Driver on its base.
func (r *run) recompute(ctx context.Context) (progress, error) {
	var p progress
	pr, found, err := r.github.FindPullRequest(ctx, r.branch())
	if err != nil {
		return progress{}, fmt.Errorf("no se pudo buscar el PR de %s: %w", r.branch(), err)
	}
	p.pr, p.found = pr, found
	ledger, err := r.readLedger(ctx)
	if err != nil {
		return progress{}, err
	}
	p.implemented, p.reviewed = ledger.Implemented, ledger.Reviewed
	return p, nil
}

// readLedger reads the Run Ledger of the Run on its base.
func (r *run) readLedger(ctx context.Context) (Ledger, error) {
	return ReadLedger(ctx, r.repoDir, r.cfg.baseRef(), r.issue.Number, r.base)
}

// loadSummary sets the Run Summary of this start of the Run in mode, with
// tickets, and the Resume of this invocation with claimAudit.
func (r *run) loadSummary(ctx context.Context, mode string, tickets []int) {
	r.summary = loadSummary(ctx, r.github, r.log.Logger, r.clock, r.started, mode, r.issue.Number, tickets, r.claimAudit)
}

// claimAudit sets and returns the Resume of this invocation: resumes, the
// Resumes of the Run Summary, or the first one after it whose audit folder
// does not exist yet, so an invocation never writes over the audit of another
// one even when the previous Run Summary could not be read. It only looks at
// which folders exist, never at what they hold, and the Run Summary follows
// it.
func (r *run) claimAudit(resumes int) int {
	r.resume = firstFree(resumes, r.ws.ResumeDir)
	return r.resume
}
