package driver

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
)

// implement runs the Stage of implementation: it invokes the Implementer,
// within the Attempts of the config, until it is done with the Gate of the
// ticket green, and then commits, pushes and opens the draft pull request.
// Without done nothing is committed. worktree is the worktree of the Run,
// fresh from the base. It returns the pull request and the worktree of the
// Run.
func (r *run) implement(ctx context.Context, worktree string) (PullRequest, string, error) {
	var report implementerReport
	worktree, err := r.runAttempts(ctx, r.implementerRound(StageImplementation, string(StageImplementation), r.base, nil, nil, &report), worktree)
	if err != nil {
		return PullRequest{}, "", err
	}
	pr, err := r.publishImplementation(ctx, worktree, report)
	return pr, worktree, err
}

// implementerRound is a round of the Implementer in stage on ticket (nil in
// a Direct Run): the implementation itself, or the correction of the
// Findings in the review, which are its initial Falla (nil without one). Its
// worktree is recreated from start, and its Attempts decode the Report into
// report.
func (r *run) implementerRound(stage Stage, audit, start string, ticket *Issue, initial *fault, report *implementerReport) attemptRound {
	return attemptRound{
		stage:   stage,
		role:    RoleImplementer,
		audit:   audit,
		ticket:  ticket,
		initial: initial,
		kind:    &implementerAttempt{r: r, stage: stage, ticket: ticket, start: start, rep: report},
	}
}

// implementerAttempt is an Attempt of the Implementer with the Gate of the
// ticket: the implementation of a Direct Run, the ticket of a Breakdown or
// the correction of the Findings. It is accepted when the Report is done and
// the Gate is green.
type implementerAttempt struct {
	r     *run
	stage Stage
	// ticket is the sub-issue of a Breakdown; nil in a Direct Run.
	ticket *Issue
	// start is the commit a recreated worktree starts from.
	start string
	// rep receives the Report of the Attempt.
	rep *implementerReport
}

func (k *implementerAttempt) report() any { return k.rep }

// check finds nothing: the Implementer edits the worktree.
func (k *implementerAttempt) check(context.Context, attempt) (*fault, error) {
	return nil, nil
}

// settle asks on GitHub with open_question; otherwise the Gate of the ticket
// has to be green.
func (k *implementerAttempt) settle(ctx context.Context, a attempt) (attemptResult, error) {
	if k.rep.Status == statusOpenQuestion {
		return k.ask(ctx, a)
	}
	return k.runGate(ctx, a)
}

// recreate recreates the worktree from start: the worktree of the ticket, or
// the worktree of the Run.
func (k *implementerAttempt) recreate(ctx context.Context) (string, error) {
	if k.ticket != nil {
		return k.r.prepareTicketWorktree(ctx, k.stage, k.ticket.Number, k.start)
	}
	return k.r.prepareWorktree(ctx, k.stage, k.start)
}

// ask comments the open questions of Attempt a on the ticket, or on the
// issue in a Direct Run, and returns the error that stops it.
func (k *implementerAttempt) ask(ctx context.Context, a attempt) (attemptResult, error) {
	k.r.measure(func(s *runSummary) { s.OpenQuestions++ })
	if k.ticket != nil {
		return endedWith(outcomeOpenQuestion), k.r.askTicketQuestions(ctx, k.stage, *k.ticket, a.n, *k.rep)
	}
	return endedWith(outcomeOpenQuestion), k.r.askOpenQuestions(ctx, k.stage, a.n, *k.rep)
}

// runGate runs the Gate of the ticket on the worktree of Attempt a, which
// fails with it red.
func (k *implementerAttempt) runGate(ctx context.Context, a attempt) (attemptResult, error) {
	gate, err := k.r.gate(ctx, k.r.attemptAttrs(a.round, a.n), a.worktree, filepath.Join(a.dir, GateDir))
	if err != nil {
		return attemptResult{}, attemptErr(k.stage, a.n, "%v", err)
	}
	if gate != nil {
		return a.fail(fault{kind: faultGate, gate: gate}), nil
	}
	return endedWith(outcomeOK), nil
}

// publishImplementation commits the work of the Implementer, pushes the branch
// of the Run and opens its draft pull request.
func (r *run) publishImplementation(ctx context.Context, worktree string, report implementerReport) (PullRequest, error) {
	if err := r.record(ctx, worktree, implementationEntry(r.issue, report)); err != nil {
		return PullRequest{}, stageErr(StageImplementation, "%v", err)
	}
	if err := r.push(ctx, StageImplementation, worktree); err != nil {
		return PullRequest{}, err
	}
	return r.openDraftPullRequest(ctx)
}

// implementationEntry is the entry of the Run Ledger of the commit of the
// Implementer of ticket (the issue in a Direct Run): its title, the summary
// and the Behavior Changes of report.
func implementationEntry(ticket Issue, report implementerReport) ledgerEntry {
	return ledgerEntry{
		ref:     ticket.Number,
		subject: ticket.Title,
		body:    report.Summary,
		changes: report.BehaviorChanges,
	}
}

// askQuestions comments intro and the open questions of report on the issue
// number and moves it from ready-for-agent to needs-info.
func (r *run) askQuestions(ctx context.Context, stage Stage, attempt, number int, intro string, report implementerReport) error {
	var b strings.Builder
	b.WriteString(intro)
	b.WriteString("\n\n")
	for _, q := range report.OpenQuestions {
		fmt.Fprintf(&b, "- **%s**\n", oneLine(q.Question))
		if c := strings.TrimSpace(q.Context); c != "" {
			fmt.Fprintf(&b, "\n  %s\n", oneLine(c))
		}
	}
	if err := r.github.Comment(ctx, number, b.String()); err != nil {
		return attemptErr(stage, attempt, "el Implementer devolvió `open_question` y no se pudo comentar la pregunta en el issue #%d: %v", number, err)
	}
	if err := r.github.EditLabels(ctx, number, []string{needsInfoLabel}, []string{readyLabel}); err != nil {
		return attemptErr(stage, attempt, "el Implementer devolvió `open_question` y no se pudo pasar el issue #%d a %s: %v", number, needsInfoLabel, err)
	}
	return nil
}

// askOpenQuestions comments the open questions of the Implementer on the
// issue, moves it from ready-for-agent to needs-info and returns the error
// that stops the Run. The pull request, if there is one, stays in draft.
func (r *run) askOpenQuestions(ctx context.Context, stage Stage, n int, report implementerReport) error {
	intro := fmt.Sprintf("El **Implementer** tiene preguntas sobre el spec (Stage %s, Attempt %d). "+
		"Contestalas, volvé a poner `%s` y corré `make factory ISSUE=%d` para retomar el **Run**.",
		stage, n, readyLabel, r.issue.Number)
	if err := r.askQuestions(ctx, stage, n, r.issue.Number, intro, report); err != nil {
		return err
	}
	return withCause(exitOpenQuestion, stopErr(stage, n,
		fmt.Sprintf("el Implementer devolvió `open_question`: %s", oneLine(report.Summary)),
		fmt.Sprintf("contestá la pregunta comentada en el issue #%d, que pasó a %s, volvé a ponerle %s y corré `make factory ISSUE=%d` para retomar el Run",
			r.issue.Number, needsInfoLabel, readyLabel, r.issue.Number)))
}

// openDraftPullRequest opens the draft pull request of the Run with
// Closes #<n>, unless it is already open.
func (r *run) openDraftPullRequest(ctx context.Context) (PullRequest, error) {
	pr, ok, err := r.findPullRequest(ctx, StageImplementation)
	if err != nil || ok {
		return pr, err
	}
	return r.createDraftPullRequest(ctx,
		fmt.Sprintf("Closes #%d\n\nPR del **Direct Run** del issue #%d, abierto en draft por el **Driver** de la software factory.\n",
			r.issue.Number, r.issue.Number))
}

// findPullRequest returns the open pull request of the branch of the Run,
// and whether there is one.
func (r *run) findPullRequest(ctx context.Context, stage Stage) (PullRequest, bool, error) {
	pr, ok, err := r.github.FindPullRequest(ctx, r.branch())
	if err != nil {
		return PullRequest{}, false, stageErr(stage, "no se pudo buscar el PR de %s: %v", r.branch(), err)
	}
	return pr, ok, nil
}

// createDraftPullRequest opens the draft pull request of the Run with body.
func (r *run) createDraftPullRequest(ctx context.Context, body string) (PullRequest, error) {
	pr, err := r.github.CreateDraftPullRequest(ctx, NewPullRequest{
		Branch: r.branch(),
		Base:   r.cfg.GitHub.BaseBranch,
		Title:  r.issue.Title,
		Body:   body,
	})
	if err != nil {
		return PullRequest{}, stageErr(StageImplementation, "no se pudo abrir el PR en draft: %v", err)
	}
	return pr, nil
}
