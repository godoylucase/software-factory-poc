package driver

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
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
	commits, err := r.driverCommits(ctx)
	if err != nil {
		return progress{}, err
	}
	for _, c := range commits {
		switch {
		case c.ref != r.issue.Number:
		case c.review:
			p.reviewed = true
		default:
			p.implemented = true
		}
	}
	return p, nil
}

// refsSubject matches the subject of a commit of the Driver: Refs #<x>,
// where x is the issue of the Run or one of its tickets.
var refsSubject = regexp.MustCompile(`^Refs #([0-9]+)([^0-9]|$)`)

// driverCommit is a commit of the Driver for the Run on its base: its
// subject is Refs #<ref> and it carries Factory-Run: <n>.
type driverCommit struct {
	// ref is the issue of its subject: the issue of the Run or a ticket.
	ref int
	// review says that it carries Factory-Review: done.
	review bool
}

// driverCommits returns the commits of the Driver for the Run between the
// base branch of the config and its base, the newest first; none if the base
// is the base branch.
func (r *run) driverCommits(ctx context.Context) ([]driverCommit, error) {
	baseBranch := r.cfg.baseRef()
	if r.base == baseBranch {
		return nil, nil
	}
	// One line per commit: its Factory-Run and Factory-Review trailers and
	// its subject.
	log, err := gitOutput(ctx, r.repoDir, "log",
		"--format=%(trailers:key="+trailerRun+",valueonly,separator=%x2C)|%(trailers:key="+trailerReview+",valueonly,separator=%x2C)|%s",
		baseBranch+".."+r.base)
	if err != nil {
		return nil, fmt.Errorf("no se pudieron leer los commits de %s: %w", r.base, err)
	}
	var out []driverCommit
	for line := range strings.Lines(log) {
		parts := strings.SplitN(strings.TrimSpace(line), "|", 3)
		if len(parts) != 3 || parts[0] != strconv.Itoa(r.issue.Number) {
			continue
		}
		m := refsSubject.FindStringSubmatch(parts[2])
		if m == nil {
			continue
		}
		ref, err := strconv.Atoi(m[1])
		if err != nil {
			continue
		}
		out = append(out, driverCommit{ref: ref, review: parts[1] == reviewDone})
	}
	return out, nil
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
// tickets are the ones of fresh.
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
