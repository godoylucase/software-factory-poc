package driver

import (
	"context"
	"fmt"
	"io"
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
	if r.base == mainBranch {
		return p, nil
	}
	// One line per commit of the Driver for this issue, between main and the
	// branch: its Factory-Run and Factory-Review trailers.
	log, err := gitOutput(ctx, r.repoDir, "log", "-E",
		fmt.Sprintf("--grep=Refs #%d([^0-9]|$)", r.issue.Number),
		"--format=%(trailers:key="+trailerRun+",valueonly,separator=%x2C)|%(trailers:key="+trailerReview+",valueonly,separator=%x2C)",
		mainBranch+".."+r.base)
	if err != nil {
		return progress{}, fmt.Errorf("no se pudieron leer los commits de %s: %w", r.base, err)
	}
	for line := range strings.Lines(log) {
		run, review, _ := strings.Cut(strings.TrimSpace(line), "|")
		if run != strconv.Itoa(r.issue.Number) {
			continue
		}
		if review == reviewDone {
			p.reviewed = true
		} else {
			p.implemented = true
		}
	}
	return p, nil
}

// loadSummary returns the Run Summary of this start: the previous one of the
// issue with one more Resume, or fresh. It reads the previous comment only
// to accumulate the measurement; if it cannot, it warns and starts over,
// because the measurement is never a Gate. The mode and the tickets are the
// ones of fresh.
func (r *run) loadSummary(ctx context.Context, out io.Writer, fresh *runSummary) *runSummary {
	body, ok, err := r.github.FindComment(ctx, r.issue.Number, summaryMarker)
	if err == nil && !ok {
		return fresh
	}
	var prev *runSummary
	if err == nil {
		prev, err = parseSummary(body)
	}
	if err != nil {
		warning := fmt.Sprintf("no se pudo leer el Run Summary anterior (%v): la medición arranca de cero", err)
		fresh.Warnings = append(fresh.Warnings, warning)
		_, _ = fmt.Fprintf(out, "aviso: %s\n", warning)
		return fresh
	}
	prev.Resumes++
	prev.Mode, prev.Tickets = fresh.Mode, fresh.Tickets
	return prev
}
