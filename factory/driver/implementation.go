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
	worktree, err := r.runAttempts(ctx, r.implementerRound(StageImplementation, string(StageImplementation), r.base, "", &report), worktree)
	if err != nil {
		return PullRequest{}, "", err
	}
	pr, err := r.publishImplementation(ctx, worktree, report)
	return pr, worktree, err
}

// implementerRound is a round of the Implementer in stage: the
// implementation itself, or the correction of findings in the review. Its
// Attempts are accepted when the Report is done and the Gate of the ticket is
// green; they decode the Report into report.
func (r *run) implementerRound(stage Stage, audit, start, findings string, report *implementerReport) attemptRound {
	return attemptRound{
		stage:    stage,
		role:     RoleImplementer,
		audit:    audit,
		start:    start,
		findings: findings,
		report:   report,
		accept:   r.acceptImplementer(stage, report, nil),
	}
}

// acceptImplementer decides on an Attempt of the Implementer in stage whose
// Report, decoded into report, is not blocked: open_question asks on GitHub;
// otherwise before, if set, can fail the Attempt, and then the Gate of the
// ticket has to be green.
func (r *run) acceptImplementer(stage Stage, report *implementerReport,
	before func(ctx context.Context, a attempt) (*attemptFailure, error),
) func(ctx context.Context, a attempt) (*attemptFailure, error) {
	return func(ctx context.Context, a attempt) (*attemptFailure, error) {
		if report.Status == statusOpenQuestion {
			r.record(a, outcomeOpenQuestion, nil)
			r.measure(func(s *runSummary) { s.OpenQuestions++ })
			if a.round.ticket != nil {
				return nil, r.askTicketQuestions(ctx, stage, *a.round.ticket, a.n, *report)
			}
			return nil, r.askOpenQuestions(ctx, stage, a.n, *report)
		}
		if before != nil {
			if failure, err := before(ctx, a); failure != nil || err != nil {
				return failure, err
			}
		}
		gate, err := runGate(ctx, a.worktree, r.cfg.Gate, filepath.Join(a.dir, "gate"))
		if err != nil {
			return nil, attemptErr(stage, a.n, "%v", err)
		}
		if gate != nil {
			return r.fail(a, gateAttemptFailure(gate, gateFailureBrief(a.n, gate))), nil
		}
		r.record(a, outcomeOK, nil)
		return nil, nil
	}
}

// gateAttemptFailure is the failure of a red Gate, with brief as the Falla
// of the next Attempt.
func gateAttemptFailure(gate *gateFailure, brief string) attemptFailure {
	return attemptFailure{
		cause:  causeGate,
		target: gate.target,
		detail: fmt.Sprintf("el Gate del ticket está en rojo: falló `make %s` (%v). Log completo: %s\n%s",
			gate.target, gate.err, gate.logPath, gate.tail),
		brief: brief,
	}
}

// gateFailureBrief is the Falla `gate` of the Brief after a red Gate in
// Attempt n: the last lines of the log and the path to the whole log.
func gateFailureBrief(n int, gate *gateFailure) string {
	return fmt.Sprintf("Falla `gate` del Attempt %d: el **Gate** del ticket quedó en rojo en `make %s`.\n\n"+
		"Log completo: `%s`\n\nÚltimas líneas del log:\n\n```text\n%s\n```",
		n, gate.target, gate.logPath, gate.tail)
}

// publishImplementation commits the work of the Implementer, pushes the branch
// of the Run and opens its draft pull request.
func (r *run) publishImplementation(ctx context.Context, worktree string, report implementerReport) (PullRequest, error) {
	if err := r.commit(ctx, StageImplementation, worktree, r.implementationCommitMessage(r.issue, report)); err != nil {
		return PullRequest{}, err
	}
	if err := r.push(ctx, StageImplementation, worktree); err != nil {
		return PullRequest{}, err
	}
	return r.openDraftPullRequest(ctx)
}

// implementationCommitMessage is the message of the commit of the
// Implementer of ticket (the issue in a Direct Run): Refs #<ticket>, the
// trailer Factory-Run: <n> and a Behavior-Change: trailer for each Behavior
// Change.
func (r *run) implementationCommitMessage(ticket Issue, report implementerReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: %s\n\n%s\n\n", ticket.Number, oneLine(ticket.Title), strings.TrimSpace(report.Summary))
	writeTrailers(&b, r.issue.Number, report.BehaviorChanges)
	return b.String()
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
		Base:   strings.TrimPrefix(mainBranch, "origin/"),
		Title:  r.issue.Title,
		Body:   body,
	})
	if err != nil {
		return PullRequest{}, stageErr(StageImplementation, "no se pudo abrir el PR en draft: %v", err)
	}
	return pr, nil
}
