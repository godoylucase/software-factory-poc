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

// loadSummary sets the Run Summary of this start, from previousSummary, and
// the Resume of this invocation with claimAudit. The warning of a previous
// Run Summary that cannot be read goes through measure, like every other
// warning of the Run Summary.
func (r *run) loadSummary(ctx context.Context, fresh *runSummary) {
	s, warning := r.previousSummary(ctx, fresh)
	r.claimAudit(s)
	r.summary = s
	if warning != "" {
		r.measure(func(s *runSummary) { s.Warnings = append(s.Warnings, warning) })
	}
}

// previousSummary returns the previous Run Summary of the issue with one
// more Resume, or fresh if there is none. It reads the previous comment only
// to accumulate the measurement; if it cannot, it starts over from fresh and
// returns the warning, because the measurement is never a Gate: only the
// Resume follows the folders of attempts/ (see claimAudit). The mode and the
// tickets are the ones of fresh. A previous Run Summary that did not split the
// input reads with its input in null, with the warning.
func (r *run) previousSummary(ctx context.Context, fresh *runSummary) (*runSummary, string) {
	body, ok, err := r.github.FindComment(ctx, r.issue.Number, SummaryMarker)
	if err == nil && !ok {
		return fresh, ""
	}
	var prev *runSummary
	if err == nil {
		prev, err = parseSummary(body)
	}
	if err != nil {
		return fresh, fmt.Sprintf("no se pudo leer el Run Summary anterior (%v): la medición arranca de cero, "+
			"salvo el número de Resume, que sigue al de las carpetas de attempts/", err)
	}
	prev.Resumes++
	prev.Mode, prev.Tickets = fresh.Mode, fresh.Tickets
	if prev.unsplitTokens() {
		return prev, "el Run Summary anterior no separaba el cache: los tokens de entrada de este Run quedan incompletos, en null"
	}
	return prev, ""
}

// claimAudit sets the Resume of this invocation: the Resumes of s, or the
// first one after it whose audit folder does not exist yet, so an invocation
// never writes over the audit of another one even when the previous Run
// Summary could not be read. It only looks at which folders exist, never at
// what they hold, and the Resumes of s follow it.
func (r *run) claimAudit(s *runSummary) {
	resume := firstFree(s.Resumes, func(n int) string { return ResumeDir(r.issueDir(), n) })
	r.resume, s.Resumes = resume, resume
}
