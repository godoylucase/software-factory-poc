package driver

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
)

// StagePublication is the Deterministic Stage that publishes the tickets of
// the Breakdown of the issue as its sub-issues. It has no Attempts.
const StagePublication Stage = "publication"

// publishBreakdown runs a Run with a Breakdown: it publishes the tickets and
// stops, because this version of the Driver does not run them yet. The Run
// Summary records the mode, the tickets and the exit.
func (r *run) publishBreakdown(ctx context.Context, out io.Writer) error {
	r.summary = r.loadSummary(ctx, out, newRunSummary(modeBreakdown, r.issue.Number, r.ticketNumbers()))
	r.summary.publish(ctx, r.github, out)
	err := r.publishTickets(ctx)
	r.summary.Tickets = r.ticketNumbers()
	r.summary.exit(err)
	r.summary.publish(ctx, r.github, out)
	return err
}

// publishTickets is the Stage of publication. Until the issue has the comment
// with publishedMarker, it creates, in the order of the file, every ticket of
// the local Breakdown without a sub-issue with its marker, then adds every
// blocked_by that is not a dependency yet, and leaves that comment. So a
// publication cut half way is completed by the Resume without duplicating
// sub-issues; without the local Breakdown it cannot be completed, and the
// Stage stops. Once published, GitHub rules: it creates and adds nothing,
// whatever was edited or deleted on GitHub or in .factory/.
func (r *run) publishTickets(ctx context.Context) error {
	n := r.issue.Number
	bd := r.breakdown
	if !bd.done {
		if bd.tickets == nil {
			path := ticketsPath(r.repoDir, n)
			return stageStopErr(StagePublication,
				fmt.Sprintf("la publicación del Breakdown del issue #%d quedó incompleta (sub-issues %s, sin el comentario de publicación) y falta el Breakdown local %s para completarla",
					n, issueRefs(r.ticketNumbers()), path),
				fmt.Sprintf("restaurá %s (o volvé a correr /to-tickets %d con los mismos ids) y volvé a correr `make factory ISSUE=%d`: el Resume completa la publicación sin duplicar sub-issues", path, n, n))
		}
		if err := r.createTickets(ctx); err != nil {
			return err
		}
	}
	return &stop{stage: StagePublication, cause: exitPublished, msg: fmt.Sprintf(
		"Stage %s: el Breakdown del issue #%d está publicado en sub-issues (%s), pero esta versión del Driver todavía no corre los tickets de un Breakdown. Qué hacer: correlos con la v1 (/implement-spec %d)",
		StagePublication, n, issueRefs(r.ticketNumbers()), n)}
}

// createTickets creates the tickets of the local Breakdown that have no
// sub-issue, adds the missing dependencies and marks the Breakdown as
// published.
func (r *run) createTickets(ctx context.Context) error {
	n := r.issue.Number
	retry := fmt.Sprintf("volvé a correr `make factory ISSUE=%d`: el Resume completa la publicación sin duplicar sub-issues", n)
	bd := r.breakdown
	for _, t := range bd.tickets {
		if _, ok := bd.published[t.ID]; ok {
			continue
		}
		body := strings.TrimRight(t.Body, "\n") + "\n\n" + ticketMarkerOf(n, t.ID) + "\n"
		number, err := r.github.CreateSubIssue(ctx, n, NewIssue{Title: t.Title, Body: body, Labels: []string{readyLabel}})
		if err != nil {
			return stageStopErr(StagePublication, fmt.Sprintf("no se pudo crear el sub-issue del ticket %q: %v", t.ID, err), retry)
		}
		bd.published[t.ID] = SubIssue{Number: number, Body: body, Labels: []string{readyLabel}, State: StateOpen}
	}
	for _, t := range bd.tickets {
		sub := bd.published[t.ID]
		for _, b := range t.BlockedBy {
			blocker := bd.published[b].Number
			if slices.Contains(sub.BlockedBy, blocker) {
				continue
			}
			if err := r.github.AddDependency(ctx, sub.Number, blocker); err != nil {
				return stageStopErr(StagePublication, fmt.Sprintf("no se pudo marcar #%d (ticket %q) como bloqueado por #%d (ticket %q): %v",
					sub.Number, t.ID, blocker, b, err), retry)
			}
		}
	}
	body := fmt.Sprintf("%s\nBreakdown publicado en %d sub-issues: %s. Desde ahora manda GitHub: el Driver no vuelve a crear tickets del Breakdown ni a marcar sus bloqueos.\n",
		publishedMarker, len(bd.tickets), issueRefs(r.ticketNumbers()))
	if err := r.github.UpsertComment(ctx, n, publishedMarker, body); err != nil {
		return stageStopErr(StagePublication, fmt.Sprintf("no se pudo marcar el Breakdown como publicado: %v", err), retry)
	}
	return nil
}

// ticketNumbers returns the numbers of the tickets. Before the Breakdown is
// published, they are the published tickets in the order of the local
// Breakdown. Once published, or without a local Breakdown, GitHub rules: they
// are every sub-issue of the issue, by number.
func (r *run) ticketNumbers() []int {
	bd := r.breakdown
	numbers := []int{}
	if bd.done || bd.tickets == nil {
		for _, sub := range bd.published {
			numbers = append(numbers, sub.Number)
		}
		numbers = append(numbers, bd.unmarked...)
		slices.Sort(numbers)
		return numbers
	}
	for _, t := range bd.tickets {
		if sub, ok := bd.published[t.ID]; ok {
			numbers = append(numbers, sub.Number)
		}
	}
	return numbers
}
