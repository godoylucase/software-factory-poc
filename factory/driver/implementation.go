package driver

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// implement runs the Stage of implementation: it invokes the Implementer,
// within the Attempts of the config, until it is done with the Gate of the
// ticket green, and then commits, pushes and syncs the draft pull request.
// Without done nothing is committed. worktree is the worktree of the Run,
// fresh from the base. It returns the pull request and the worktree of the
// Run.
func (r *run) implement(ctx context.Context, worktree string) (PullRequest, string, error) {
	var report implementerReport
	worktree, err := r.runAttempts(ctx, r.implementerRound(StageImplementation, r.base, nil, nil, &report), worktree)
	if err != nil {
		return PullRequest{}, "", err
	}
	pr, err := r.publishImplementation(ctx, worktree, report)
	return pr, worktree, err
}

// implementerRound is a round of the Implementer in stage on ticket (nil in
// a Direct Run): the implementation itself, or the correction of the
// Findings in the review, which are its initial Failure (nil without one) and
// which its done Report accounts for one by one. Its worktree is recreated
// from start, and its Attempts decode the Report into report.
func (r *run) implementerRound(stage Stage, start string, ticket *Issue, initial *fault, report *implementerReport) attemptRound {
	kind := &implementerAttempt{r: r, stage: stage, ticket: ticket, start: start, rep: report}
	if initial != nil && initial.kind == faultFindings {
		kind.findings = len(initial.findings)
	}
	return attemptRound{
		stage:   stage,
		role:    RoleImplementer,
		ticket:  ticket,
		initial: initial,
		kind:    kind,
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
	// findings is how many Findings the correction of the review corrects,
	// which a done Report accounts for one by one; 0 in the other rounds.
	findings int
}

func (k *implementerAttempt) report() any { return k.rep }

// check finds nothing: the Implementer edits the worktree.
func (k *implementerAttempt) check(context.Context, attempt) (*fault, error) {
	return nil, nil
}

// settle asks on GitHub with open_question; otherwise, in the correction of
// the review, the Report has to account for every Finding, or the Attempt
// fails by schema, and the Gate of the ticket has to be green.
func (k *implementerAttempt) settle(ctx context.Context, a attempt) (attemptResult, error) {
	if k.rep.Status == statusOpenQuestion {
		return k.ask(ctx, a)
	}
	if k.findings > 0 {
		if err := k.rep.checkFindings(k.findings); err != nil {
			return a.fail(fault{kind: faultSchema, err: err, reportPath: filepath.Join(a.dir, workspace.ReportFile)}), nil
		}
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
	if k.ticket != nil {
		return endedWith(OutcomeOpenQuestion), k.r.askTicketQuestions(ctx, k.stage, *k.ticket, a.n, *k.rep)
	}
	return endedWith(OutcomeOpenQuestion), k.r.askOpenQuestions(ctx, k.stage, a.n, *k.rep)
}

// runGate runs the Gate of the ticket on the worktree of Attempt a, which
// fails with it red.
func (k *implementerAttempt) runGate(ctx context.Context, a attempt) (attemptResult, error) {
	gate, err := k.r.gate(ctx, a.round, a.n, a.worktree)
	if err != nil {
		return attemptResult{}, attemptErr(k.stage, a.n, "%v", err)
	}
	if gate != nil {
		return a.fail(fault{kind: faultGate, gate: gate}), nil
	}
	return endedWith(OutcomeOK), nil
}

// publishImplementation commits the work of the Implementer, pushes the branch
// of the Run and has its pull request open in draft, or regenerate its body
// if it is already open.
func (r *run) publishImplementation(ctx context.Context, worktree string, report implementerReport) (PullRequest, error) {
	if err := r.record(ctx, worktree, implementationEntry(r.issue, report)); err != nil {
		return PullRequest{}, stageErr(StageImplementation, "%v", err)
	}
	if err := r.push(ctx, StageImplementation, 0, worktree); err != nil {
		return PullRequest{}, err
	}
	pr, err := r.syncPR(ctx, StageImplementation, r.directPRState(true))
	return pr, err
}

// implementationEntry is the entry of the Run Ledger of the commit of the
// Implementer of ticket (the issue in a Direct Run): its title, the summary,
// the Behavior Changes and the Autonomous Decisions of report, the accepted
// one.
func implementationEntry(ticket Issue, report implementerReport) ledgerEntry {
	return ledgerEntry{
		ref:       ticket.Number,
		subject:   ticket.Title,
		body:      report.Summary,
		changes:   report.BehaviorChanges,
		origin:    StageImplementation,
		decisions: report.AutonomousDecisions,
	}
}

// askQuestions records the open questions of report in the Run Summary,
// comments them on the issue number after intro, with questionMarker, each
// with what the Implementer recommends and why it asks, and moves the issue
// from ready-for-agent to needs-info.
func (r *run) askQuestions(ctx context.Context, stage Stage, attempt, number int, intro string, report implementerReport) error {
	asked := make([]RunQuestion, 0, len(report.OpenQuestions))
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s\n\n", questionMarker, intro)
	for _, q := range report.OpenQuestions {
		asked = append(asked, q.asked())
		fmt.Fprintf(&b, "- **%s**\n", oneLine(q.Question))
		if c := strings.TrimSpace(q.Context); c != "" {
			fmt.Fprintf(&b, "\n  %s\n", oneLine(c))
		}
		fmt.Fprintf(&b, "\n  Recomendación: %s\n\n  Por qué pregunta: %s.\n", oneLine(q.Recommendation), reasonText(q.Reason))
	}
	r.summary.ticketAsked(number, asked)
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
		"Contestalas con un comentario en este issue, volvé a poner `%s` y corré `make factory ISSUE=%d` para retomar el **Run**.",
		stage, n, readyLabel, r.issue.Number)
	if err := r.askQuestions(ctx, stage, n, r.issue.Number, intro, report); err != nil {
		return err
	}
	return withCause(ExitOpenQuestion, stopErr(stage, n,
		fmt.Sprintf("el Implementer devolvió `open_question`: %s", oneLine(report.Summary)),
		fmt.Sprintf("contestá la pregunta con un comentario en el issue #%d, que pasó a %s, volvé a ponerle %s y corré `make factory ISSUE=%d` para retomar el Run",
			r.issue.Number, needsInfoLabel, readyLabel, r.issue.Number)))
}
