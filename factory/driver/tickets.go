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
// done, not skipped, not running, unblocked and ready-for-agent.
func (ts *tickets) next(running map[int]bool) (SubIssue, bool) {
	for _, s := range ts.subs {
		if !ts.done[s.Number] && !ts.skipped[s.Number] && !running[s.Number] &&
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
// up to concurrency.implementers of them in parallel, integrating each one in
// the integration branch in the order they finish, and,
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
	if err := r.runTickets(ctx, out, ts); err != nil {
		return PullRequest{}, err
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

// implemented is what the implementation of a ticket left: its worktree and
// the Report of its Implementer, or the error that skips the ticket
// (errTicketQuestion) or stops the Run.
type implemented struct {
	ticket   Issue
	worktree string
	report   implementerReport
	err      error
}

// runTickets runs the tickets of the frontier, up to
// concurrency.implementers at once, each on its own branch and worktree, and
// integrates them one at a time, in the order they finish.
//
// Decision: a ticket holds its place until it is integrated, so the Attempts
// of the Implementer in its integration count within
// concurrency.implementers, and the single lane of the integration runs on
// this loop. That keeps the limit the spec sets on the Attempts in flight
// (never more than concurrency.implementers): an integration on a lane of
// its own would put one more Implementer in flight. The price is that, while
// a ticket resolves a conflict or a red Gate, no ticket takes its place.
//
// When a ticket or its integration stops the Run, no ticket starts anymore:
// the ones running finish their Attempts and are integrated if they are
// done, and then it returns every error that stopped a ticket, the first one
// first, so its cause is the exit of the Run Summary.
func (r *run) runTickets(ctx context.Context, out io.Writer, ts *tickets) error {
	limit := r.cfg.Concurrency.Implementers
	running := map[int]bool{}
	results := make(chan implemented)
	var errs []error
	for {
		for len(errs) == 0 && len(running) < limit {
			s, ok := ts.next(running)
			if !ok {
				break
			}
			ticket, worktree, err := r.startTicket(ctx, out, ts, s)
			if err != nil {
				errs = append(errs, err)
				break
			}
			running[ticket.Number] = true
			tip := ts.tip
			go func() { results <- r.implementTicket(ctx, ticket, worktree, tip) }()
		}
		if len(running) == 0 {
			return errors.Join(errs...)
		}
		done := <-results
		if err := r.finishTicket(ctx, ts, done); err != nil {
			errs = append(errs, err)
		}
		delete(running, done.ticket.Number)
	}
}

// startTicket reads ticket s and creates its branch and its worktree from the
// top of the integration branch.
func (r *run) startTicket(ctx context.Context, out io.Writer, ts *tickets, s SubIssue) (Issue, string, error) {
	issue, err := r.github.Issue(ctx, s.Number)
	if err != nil {
		return Issue{}, "", stageErr(StageImplementation, "no se pudo leer el ticket #%d: %v", s.Number, err)
	}
	if _, err := fmt.Fprintf(out, "ticket #%d: %s\n", issue.Number, oneLine(issue.Title)); err != nil {
		return Issue{}, "", err
	}
	worktree, err := r.prepareTicketWorktree(ctx, StageImplementation, issue.Number, ts.tip)
	if err != nil {
		return Issue{}, "", err
	}
	return issue, worktree, nil
}

// implementTicket runs the Implementer of ticket on worktree, created from
// tip, within the Attempts of the implementation, until it is done with the
// Gate green. It runs in parallel with other tickets.
func (r *run) implementTicket(ctx context.Context, ticket Issue, worktree, tip string) implemented {
	done := implemented{ticket: ticket}
	round := r.implementerRound(StageImplementation, fmt.Sprintf("ticket-%d", ticket.Number), tip, "", &done.report)
	round.ticket = &ticket
	done.worktree, done.err = r.runAttempts(ctx, round, worktree)
	return done
}

// finishTicket takes the ticket of done after its implementation: it skips
// it after an open_question or integrates it and regenerates the body of the
// pull request. Any other error stops the Run and leaves the worktree to
// audit.
func (r *run) finishTicket(ctx context.Context, ts *tickets, done implemented) error {
	if errors.Is(done.err, errTicketQuestion) {
		return r.skipTicket(ctx, ts, done.ticket.Number)
	}
	if done.err != nil {
		return done.err
	}
	err := r.integrate(ctx, ts, done.ticket, done.worktree, done.report)
	if errors.Is(err, errTicketQuestion) {
		return r.skipTicket(ctx, ts, done.ticket.Number)
	}
	if err != nil {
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

// askTicketQuestions comments the open questions of the Implementer of
// ticket in Attempt attempt of stage (the implementation or the integration)
// on its sub-issue, moves it from ready-for-agent to needs-info and records
// them in the Run Summary. It returns errTicketQuestion, so the Run skips the
// ticket and goes on.
func (r *run) askTicketQuestions(ctx context.Context, stage Stage, ticket Issue, attempt int, report implementerReport) error {
	questions := make([]string, 0, len(report.OpenQuestions))
	for _, q := range report.OpenQuestions {
		questions = append(questions, oneLine(q.Question))
	}
	r.measure(func(s *runSummary) {
		s.Questions = append(s.Questions, ticketQuestions{Ticket: ticket.Number, Questions: questions})
	})
	intro := fmt.Sprintf("El **Implementer** tiene preguntas sobre el spec de este ticket (Stage %s, Attempt %d del **Run** del issue #%d). "+
		"Contestalas, volvé a poner `%s` y corré `make factory ISSUE=%d` para retomar el **Run**.",
		stage, attempt, r.issue.Number, readyLabel, r.issue.Number)
	if err := r.askQuestions(ctx, stage, attempt, ticket.Number, intro, report); err != nil {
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
		r.measure(func(sum *runSummary) {
			for _, q := range sum.Questions {
				if q.Ticket == s.Number {
					last = q.Questions
				}
			}
		})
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
	r.worktreesMu.Lock()
	defer r.worktreesMu.Unlock()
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
func (r *run) removeTicketWorktree(ctx context.Context, worktree string, t int) error {
	r.worktreesMu.Lock()
	defer r.worktreesMu.Unlock()
	if err := removeWorktree(ctx, r.repoDir, worktree); err != nil {
		return err
	}
	return git(ctx, r.repoDir, "branch", "--quiet", "-D", ticketBranch(t))
}
