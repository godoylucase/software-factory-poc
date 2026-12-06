package driver

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

// errTicketQuestion is what the round of the Implementer of a ticket returns
// when its Report comes back with open_question: the Driver already asked on
// the sub-issue, so the Run skips the ticket and its dependents and goes on.
var errTicketQuestion = errors.New("el Implementer del ticket devolvió open_question")

// tickets is the state of the tickets of a Run with a Breakdown in this
// start: the sub-issues as GitHub has them, which ones are done on the
// integration branch in the remote and which ones this start skipped.
type tickets struct {
	// subs are the sub-issues of the issue, by number.
	subs []SubIssue
	// outside are the states on GitHub of the blockers that are not tickets
	// of the Run.
	outside map[int]string
	// done are the tickets with a commit Refs #<t> and Factory-Run: <n> on
	// the integration branch in the remote.
	done map[int]bool
	// skipped are the tickets whose Implementer returned open_question in
	// this start.
	skipped map[int]bool
	// reviewed says that the integration branch has the commit with
	// Factory-Review: done.
	reviewed bool
	// tip is the commit at the top of the integration branch in the remote.
	tip string
}

// sub returns the sub-issue number, and whether it is a ticket of the Run.
func (ts *tickets) sub(number int) (SubIssue, bool) {
	i := slices.IndexFunc(ts.subs, func(s SubIssue) bool { return s.Number == number })
	if i < 0 {
		return SubIssue{}, false
	}
	return ts.subs[i], true
}

// closed says whether the issue number, a ticket of the Run or not, is
// closed on GitHub.
func (ts *tickets) closed(number int) bool {
	if s, ok := ts.sub(number); ok {
		return s.State == StateClosed
	}
	return ts.outside[number] == StateClosed
}

// blockers returns the blockers of s that are neither closed nor done: s is
// unblocked when there is none.
func (ts *tickets) blockers(s SubIssue) []int {
	var out []int
	for _, b := range s.BlockedBy {
		if !ts.done[b] && !ts.closed(b) {
			out = append(out, b)
		}
	}
	return out
}

// next returns the ticket that runs next: the lowest number that is not
// done, not skipped, unblocked and ready-for-agent.
func (ts *tickets) next() (SubIssue, bool) {
	for _, s := range ts.subs {
		if !ts.done[s.Number] && !ts.skipped[s.Number] &&
			slices.Contains(s.Labels, readyLabel) && len(ts.blockers(s)) == 0 {
			return s, true
		}
	}
	return SubIssue{}, false
}

// doneNumbers returns the numbers of the tickets done, in order.
func (ts *tickets) doneNumbers() []int {
	var out []int
	for _, s := range ts.subs {
		if ts.done[s.Number] {
			out = append(out, s.Number)
		}
	}
	return out
}

// pending returns the tickets that are not done, open or closed: while there
// is one, the Run does not reach the review.
func (ts *tickets) pending() []SubIssue {
	var out []SubIssue
	for _, s := range ts.subs {
		if !ts.done[s.Number] {
			out = append(out, s)
		}
	}
	return out
}

// allDone says that every ticket of the Run is done.
func (ts *tickets) allDone() bool {
	return len(ts.pending()) == 0
}

// setLabels replaces the labels of the ticket number in memory.
func (ts *tickets) setLabels(number int, labels []string) {
	for i := range ts.subs {
		if ts.subs[i].Number == number {
			ts.subs[i].Labels = labels
		}
	}
}

// runBreakdown runs a Run with a Breakdown: it publishes the tickets, runs
// them one at a time, integrating each one in the integration branch, and,
// with all of them done, runs the review and the Stage of PR as a Direct Run.
// The Run Summary records the mode, the tickets and the exit.
func (r *run) runBreakdown(ctx context.Context, out io.Writer) error {
	r.summary = r.loadSummary(ctx, out, newRunSummary(modeBreakdown, r.issue.Number, r.ticketNumbers()))
	r.summary.publish(ctx, r.github, out)
	pr, err := r.advanceBreakdown(ctx, out)
	r.summary.Tickets = r.ticketNumbers()
	r.summary.exit(err)
	r.summary.publish(ctx, r.github, out)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "PR listo para review: %s\n", pr.URL)
	return err
}

// advanceBreakdown publishes the Breakdown if it is not yet, runs the
// tickets of the frontier and, with all of them done, the review and the
// Stage of PR. It returns the pull request ready.
func (r *run) advanceBreakdown(ctx context.Context, out io.Writer) (PullRequest, error) {
	if err := r.publishTickets(ctx); err != nil {
		return PullRequest{}, err
	}
	ts, err := r.loadTickets(ctx)
	if err != nil {
		return PullRequest{}, err
	}
	for {
		s, ok := ts.next()
		if !ok {
			break
		}
		if err := r.runTicket(ctx, out, ts, s); err != nil {
			return PullRequest{}, err
		}
	}
	if !ts.allDone() {
		return PullRequest{}, r.pendingErr(ts)
	}
	r.closes = append(ts.doneNumbers(), r.issue.Number)

	first := StageReview
	if ts.reviewed {
		first = StagePR
	}
	worktree, err := r.prepareWorktree(ctx, first, ts.tip)
	if err != nil {
		return PullRequest{}, err
	}
	pr, err := r.openOrSyncBreakdownPR(ctx, ts)
	if err != nil {
		return PullRequest{}, err
	}
	if !ts.reviewed {
		if err := r.review(ctx, worktree); err != nil {
			return PullRequest{}, err
		}
	}
	return pr, r.finishPullRequest(ctx, worktree, pr)
}

// loadTickets reads the tickets of the Run from GitHub, now that the
// Breakdown is published, the state of their blockers outside the Run, and
// which of them are done from the commits of the Driver on the integration
// branch in the remote.
func (r *run) loadTickets(ctx context.Context) (*tickets, error) {
	n := r.issue.Number
	subs, err := r.github.SubIssues(ctx, n)
	if err != nil {
		return nil, stageErr(StageImplementation, "no se pudieron leer los sub-issues del issue #%d: %v", n, err)
	}
	ts := &tickets{subs: subs, outside: map[int]string{}, done: map[int]bool{}, skipped: map[int]bool{}}
	for _, s := range subs {
		for _, b := range s.BlockedBy {
			if _, ok := ts.sub(b); ok {
				continue
			}
			if _, ok := ts.outside[b]; ok {
				continue
			}
			blocker, err := r.github.Issue(ctx, b)
			if err != nil {
				return nil, stageErr(StageImplementation, "no se pudo leer el issue #%d, que bloquea al ticket #%d: %v", b, s.Number, err)
			}
			ts.outside[b] = blocker.State
		}
	}
	ts.tip, err = gitOutput(ctx, r.repoDir, "rev-parse", r.base)
	if err != nil {
		return nil, stageErr(StageImplementation, "no se pudo leer la punta de %s: %v", r.base, err)
	}
	commits, err := r.driverCommits(ctx)
	if err != nil {
		return nil, stageErr(StageImplementation, "%v", err)
	}
	for _, c := range commits {
		switch {
		case c.ref == n && c.review:
			ts.reviewed = true
		case c.ref != n:
			ts.done[c.ref] = true
		}
	}
	return ts, nil
}

// runTicket runs ticket s on its own branch and worktree, created from the
// top of the integration branch: the Implementer within the Attempts of the
// implementation, until it is done with the Gate green. Then it integrates
// the ticket. An open_question skips the ticket; any other stop stops the
// Run and leaves the worktree to audit.
func (r *run) runTicket(ctx context.Context, out io.Writer, ts *tickets, s SubIssue) error {
	issue, err := r.github.Issue(ctx, s.Number)
	if err != nil {
		return stageErr(StageImplementation, "no se pudo leer el ticket #%d: %v", s.Number, err)
	}
	if _, err := fmt.Fprintf(out, "ticket #%d: %s\n", issue.Number, oneLine(issue.Title)); err != nil {
		return err
	}
	worktree, err := r.prepareTicketWorktree(ctx, StageImplementation, issue.Number, ts.tip)
	if err != nil {
		return err
	}
	var report implementerReport
	round := r.implementerRound(StageImplementation, fmt.Sprintf("ticket-%d", issue.Number), ts.tip, "", &report)
	round.ticket = &issue
	worktree, err = r.runAttempts(ctx, round, worktree)
	if errors.Is(err, errTicketQuestion) {
		return r.skipTicket(ctx, ts, issue.Number)
	}
	if err != nil {
		return err
	}
	if err := r.integrate(ctx, ts, issue, worktree, report); err != nil {
		return err
	}
	_, err = r.openOrSyncBreakdownPR(ctx, ts)
	return err
}

// skipTicket skips the ticket number, whose Implementer asked on GitHub: it
// takes its labels from GitHub, where the question moved it to needs-info,
// and regenerates the body of the pull request, if there is one.
func (r *run) skipTicket(ctx context.Context, ts *tickets, number int) error {
	ts.skipped[number] = true
	asked, err := r.github.Issue(ctx, number)
	if err != nil {
		return stageErr(StageImplementation, "no se pudieron leer las etiquetas del ticket #%d después de la pregunta: %v", number, err)
	}
	ts.setLabels(number, asked.Labels)
	_, _, err = r.syncBreakdownPR(ctx, ts)
	return err
}

// integrate commits the work of the Implementer of ticket on its worktree,
// fast-forwards the integration branch to that commit, pushes it and removes
// the worktree and the branch of the ticket.
func (r *run) integrate(ctx context.Context, ts *tickets, ticket Issue, worktree string, report implementerReport) error {
	if err := r.commit(ctx, StageImplementation, worktree, r.implementationCommitMessage(ticket, report)); err != nil {
		return err
	}
	head, err := gitOutput(ctx, worktree, "rev-parse", "HEAD")
	if err != nil {
		return stageErr(StageImplementation, "no se pudo leer el HEAD del ticket #%d: %v", ticket.Number, err)
	}
	if err := git(ctx, worktree, "merge-base", "--is-ancestor", ts.tip, head); err != nil {
		return stageErr(StageImplementation, "el commit del ticket #%d no avanza por fast-forward desde %s: %v", ticket.Number, ts.tip, err)
	}
	// Without --force the remote takes the push only as a fast-forward.
	if err := r.push(ctx, StageImplementation, worktree); err != nil {
		return err
	}
	ts.tip = head
	ts.done[ticket.Number] = true
	if err := removeTicketWorktree(ctx, r.repoDir, worktree, ticket.Number); err != nil {
		return stageErr(StageImplementation, "el ticket #%d quedó integrado, pero no se pudo borrar su worktree %s: %v", ticket.Number, worktree, err)
	}
	return nil
}

// askTicketQuestions comments the open questions of the Implementer of
// ticket on its sub-issue, moves it from ready-for-agent to needs-info and
// records them in the Run Summary. It returns errTicketQuestion, so the Run
// skips the ticket and goes on.
func (r *run) askTicketQuestions(ctx context.Context, ticket Issue, attempt int, report implementerReport) error {
	questions := make([]string, 0, len(report.OpenQuestions))
	for _, q := range report.OpenQuestions {
		questions = append(questions, oneLine(q.Question))
	}
	r.summary.Questions = append(r.summary.Questions, ticketQuestions{Ticket: ticket.Number, Questions: questions})
	intro := fmt.Sprintf("El **Implementer** tiene preguntas sobre el spec de este ticket (Attempt %d del **Run** del issue #%d). "+
		"Contestalas, volvé a poner `%s` y corré `make factory ISSUE=%d` para retomar el **Run**.",
		attempt, r.issue.Number, readyLabel, r.issue.Number)
	if err := r.askQuestions(ctx, StageImplementation, attempt, ticket.Number, intro, report); err != nil {
		return err
	}
	return errTicketQuestion
}

// pendingErr is the error of a Run with tickets that are not done and that
// none can run: it says why each one waits. The pull request, if there is
// one, stays in draft and the review does not run.
func (r *run) pendingErr(ts *tickets) error {
	pending := ts.pending()
	reasons := make([]string, 0, len(pending))
	needsInfo := false
	for _, s := range pending {
		var why string
		switch {
		case slices.Contains(s.Labels, needsInfoLabel):
			needsInfo = true
			why = needsInfoLabel
		case !slices.Contains(s.Labels, readyLabel):
			why = "sin " + readyLabel
		default:
			why = "bloqueado por " + issueRefs(ts.blockers(s))
		}
		reasons = append(reasons, fmt.Sprintf("#%d (%s)", s.Number, why))
	}
	cause := exitError
	if needsInfo {
		cause = exitOpenQuestion
	}
	return withCause(cause, stageStopErr(StageImplementation,
		fmt.Sprintf("quedan tickets sin hacer y ninguno puede correr: %s; el PR queda en draft y el review no corre", strings.Join(reasons, ", ")),
		fmt.Sprintf("contestá las preguntas comentadas en los tickets en %s, volveles a poner %s y corré `make factory ISSUE=%d` para retomar el Run",
			needsInfoLabel, readyLabel, r.issue.Number)))
}

// syncBreakdownPR regenerates the body of the draft pull request of a Run
// with a Breakdown, if there is one: Closes #<t> for each ticket done,
// Closes #<n> only if all of them are, and the open questions. It returns the
// pull request and whether there is one.
func (r *run) syncBreakdownPR(ctx context.Context, ts *tickets) (PullRequest, bool, error) {
	pr, found, err := r.findPullRequest(ctx, StageImplementation)
	if err != nil || !found {
		return pr, found, err
	}
	body := r.breakdownPRBody(ts)
	if err := r.github.EditPullRequest(ctx, pr.Number, pr.Title, body); err != nil {
		return PullRequest{}, false, stageErr(StageImplementation, "no se pudo regenerar el cuerpo del PR %s: %v", pr.URL, err)
	}
	pr.Body = body
	return pr, true, nil
}

// openOrSyncBreakdownPR regenerates the body of the draft pull request of a
// Run with a Breakdown, as syncBreakdownPR, or opens it with that body if
// there is none.
func (r *run) openOrSyncBreakdownPR(ctx context.Context, ts *tickets) (PullRequest, error) {
	pr, found, err := r.syncBreakdownPR(ctx, ts)
	if err != nil || found {
		return pr, err
	}
	return r.createDraftPullRequest(ctx, r.breakdownPRBody(ts))
}

// breakdownPRBody is the body the Driver keeps on the draft pull request of
// a Run with a Breakdown until the PR Writer writes it.
func (r *run) breakdownPRBody(ts *tickets) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PR del **Run** con **Breakdown** del issue #%d, abierto en draft por el **Driver** de la software factory.\n\n", r.issue.Number)
	closes := ts.doneNumbers()
	if ts.allDone() {
		closes = append(closes, r.issue.Number)
	}
	b.WriteString(closesLines(closes))
	if questions := r.openQuestions(ts); questions != "" {
		fmt.Fprintf(&b, "\n## Preguntas abiertas\n\n%s", questions)
	}
	return b.String()
}

// openQuestions lists, for each ticket in needs-info that is not done, the
// last questions its Implementer asked, as the Run Summary records them.
func (r *run) openQuestions(ts *tickets) string {
	var b strings.Builder
	for _, s := range ts.pending() {
		if !slices.Contains(s.Labels, needsInfoLabel) {
			continue
		}
		fmt.Fprintf(&b, "- #%d", s.Number)
		var last []string
		for _, q := range r.summary.Questions {
			if q.Ticket == s.Number {
				last = q.Questions
			}
		}
		if len(last) > 0 {
			fmt.Fprintf(&b, ": %s", strings.Join(last, " "))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// closesLines is a Closes #<x> line for each number.
func closesLines(numbers []int) string {
	var b strings.Builder
	for _, n := range numbers {
		fmt.Fprintf(&b, "Closes #%d\n", n)
	}
	return b.String()
}

// ticketWorktree is the worktree of ticket t of the Run.
func (r *run) ticketWorktree(t int) string {
	return filepath.Join(r.issueDir(), "worktrees", fmt.Sprintf("ticket-%d", t))
}

// ticketBranch is the local branch of ticket t.
func ticketBranch(t int) string {
	return fmt.Sprintf("factory/ticket-%d", t)
}

// prepareTicketWorktree (re)creates the worktree of ticket t, on its branch
// reset to startPoint.
func (r *run) prepareTicketWorktree(ctx context.Context, stage Stage, t int, startPoint string) (string, error) {
	worktree := r.ticketWorktree(t)
	if err := removeWorktree(ctx, r.repoDir, worktree); err != nil {
		return "", stageErr(stage, "no se pudo limpiar el worktree %s: %v", worktree, err)
	}
	if err := git(ctx, r.repoDir, "worktree", "add", "--quiet", "-B", ticketBranch(t), worktree, startPoint); err != nil {
		return "", stageErr(stage, "no se pudo crear el worktree %s sobre %s: %v", worktree, startPoint, err)
	}
	return worktree, nil
}

// removeTicketWorktree removes the worktree of ticket t and its branch.
func removeTicketWorktree(ctx context.Context, repoDir, worktree string, t int) error {
	if err := removeWorktree(ctx, repoDir, worktree); err != nil {
		return err
	}
	return git(ctx, repoDir, "branch", "--quiet", "-D", ticketBranch(t))
}
