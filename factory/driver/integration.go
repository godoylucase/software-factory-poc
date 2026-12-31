package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// integration is the integration of a ticket in progress on its worktree.
type integration struct {
	ticket   Issue
	worktree string
	// tip is the top of the integration branch the Driver merges into the
	// branch of the ticket.
	tip string
	// head is the last commit of the Driver on the branch of the ticket.
	head string
	// merging says that the merge of tip is still in progress: it had
	// conflicts and the Driver has not committed it.
	merging bool
	// conflicts are the paths the merge left in conflict.
	conflicts []string
}

// integrate commits the work of the Implementer of ticket on its worktree
// and merges the top of the integration branch into the branch of the
// ticket, so the integration branch moves by fast-forward. A merge with
// conflicts, or with the Gate of the ticket red, goes back to the
// Implementer within the Attempts of the integration. Then it pushes the
// branch of the ticket as the integration branch and removes the worktree
// and the branch of the ticket.
func (r *run) integrate(ctx context.Context, ts *tickets, ticket Issue, worktree string, report implementerReport) error {
	if err := r.record(ctx, worktree, implementationEntry(ticket, report)); err != nil {
		return stageErr(StageImplementation, "%v", err)
	}
	in := &integration{ticket: ticket, worktree: worktree, tip: ts.tip}
	if err := in.readHead(ctx); err != nil {
		return err
	}
	first, err := r.mergeTip(ctx, in, report)
	if err != nil {
		return err
	}
	if first != nil {
		if err := r.fixIntegration(ctx, in, first); err != nil {
			return err
		}
	}
	if err := git(ctx, in.worktree, "merge-base", "--is-ancestor", in.tip, in.head); err != nil {
		return stageErr(StageIntegration, "el commit del ticket #%d no avanza por fast-forward desde %s: %v", ticket.Number, in.tip, err)
	}
	// Without --force the remote takes the push only as a fast-forward.
	if err := r.push(ctx, StageIntegration, ticket.Number, in.worktree); err != nil {
		return err
	}
	ts.tip = in.head
	ts.done[ticket.Number] = true
	err = r.operation(ctx, OpRemoveWorktree, StageIntegration, ticket.Number, func() error {
		return r.worktrees.RemoveTicket(ctx, ticket.Number)
	})
	if err != nil {
		return stageErr(StageIntegration, "el ticket #%d quedó integrado, pero no se pudo borrar su worktree %s: %v", ticket.Number, in.worktree, err)
	}
	return nil
}

// readHead reads the commit the branch of the ticket is on.
func (in *integration) readHead(ctx context.Context) error {
	head, err := gitOutput(ctx, in.worktree, "rev-parse", "HEAD")
	if err != nil {
		return stageErr(StageIntegration, "no se pudo leer el HEAD del ticket #%d: %v", in.ticket.Number, err)
	}
	in.head = head
	return nil
}

// mergeTip merges the top of the integration branch into the branch of the
// ticket, unless the branch already has it. Without conflicts it commits the
// merge and runs the Gate of the ticket. It returns the Falla of the first
// Attempt of the integration, with the Report of the implementation: the
// conflicts, with the merge left half way, or the Gate red; nil if the
// ticket is ready to integrate.
func (r *run) mergeTip(ctx context.Context, in *integration, report implementerReport) (*fault, error) {
	if git(ctx, in.worktree, "merge-base", "--is-ancestor", in.tip, in.head) == nil {
		return nil, nil
	}
	previous, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, stageErr(StageIntegration, "no se pudo serializar el Report del ticket #%d: %v", in.ticket.Number, err)
	}
	conflicts, err := r.startMerge(ctx, in, in.worktree)
	if err != nil {
		return nil, err
	}
	if len(conflicts) > 0 {
		in.merging, in.conflicts = true, conflicts
		return &fault{kind: faultConflict, origin: originMerge, merge: r.mergeOf(in), report: previous}, nil
	}
	if err := r.record(ctx, in.worktree, r.mergeEntry(in, nil)); err != nil {
		return nil, stageErr(StageIntegration, "%v", err)
	}
	if err := in.readHead(ctx); err != nil {
		return nil, err
	}
	gate, err := r.gateOutsideAttempt(ctx, StageIntegration, RoleImplementer, &in.ticket, in.worktree)
	if err != nil {
		return nil, stageErr(StageIntegration, "%v", err)
	}
	if gate != nil {
		return &fault{kind: faultGate, origin: originMerge, gate: gate, merge: r.mergeOf(in), report: previous}, nil
	}
	return nil, nil
}

// mergeOf is the merge of in as it is now, for a Falla.
func (r *run) mergeOf(in *integration) *mergeState {
	return &mergeState{
		branch:    r.branch(),
		tip:       in.tip,
		ticket:    in.ticket.Number,
		head:      in.head,
		conflicts: slices.Clone(in.conflicts),
	}
}

// fixIntegration invokes the Implementer of the ticket, within the Attempts
// of the integration and with first as the Falla of the first Attempt, until
// the merge has no conflicts left and the Gate of the ticket is green. It
// commits the merge, once resolved, and then what the Implementer changed
// after it with the Autonomous Decisions of the accepted Report: an empty
// commit if it changed nothing after the merge and declares decisions.
func (r *run) fixIntegration(ctx context.Context, in *integration, first *fault) error {
	var fix implementerReport
	round := attemptRound{
		stage:   StageIntegration,
		role:    RoleImplementer,
		ticket:  &in.ticket,
		initial: first,
		kind: &mergeAttempt{
			in:   in,
			impl: &implementerAttempt{r: r, stage: StageIntegration, start: in.head, ticket: &in.ticket, rep: &fix},
		},
	}
	worktree, err := r.runAttempts(ctx, round, in.worktree)
	in.worktree = worktree
	if err != nil {
		return err
	}
	status, err := gitOutput(ctx, in.worktree, "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return stageErr(StageIntegration, "%v", err)
	}
	if status == "" && len(fix.AutonomousDecisions) == 0 {
		return nil
	}
	entry := r.integrationFixEntry(in, fix)
	if status == "" {
		entry = r.integrationDecisionsEntry(in, fix)
	}
	if err := r.record(ctx, in.worktree, entry); err != nil {
		return stageErr(StageIntegration, "%v", err)
	}
	return in.readHead(ctx)
}

// mergeAttempt is an Attempt of the Implementer in the integration of a
// ticket: it owns the integration in progress and, once the merge is
// resolved, goes on like an implementerAttempt, with the Gate of the ticket.
type mergeAttempt struct {
	in   *integration
	impl *implementerAttempt
}

func (k *mergeAttempt) report() any { return k.impl.report() }

func (k *mergeAttempt) check(ctx context.Context, a attempt) (*fault, error) {
	return k.impl.check(ctx, a)
}

// settle stops with open_question; otherwise, while the merge is in
// progress, it has to stay in progress with no path left unresolved nor with
// conflict markers, and then it commits the merge. Last, the Gate of the
// ticket has to be green.
func (k *mergeAttempt) settle(ctx context.Context, a attempt) (attemptResult, error) {
	if k.impl.rep.Status == statusOpenQuestion {
		return k.impl.ask(ctx, a)
	}
	if k.in.merging {
		f, err := k.resolveMerge(ctx, a)
		if err != nil {
			return attemptResult{}, err
		}
		if f != nil {
			return a.fail(*f), nil
		}
	}
	return k.impl.runGate(ctx, a)
}

// resolveMerge checks the merge in progress on the worktree of Attempt a and
// commits it once resolved. It returns the Falla of an unresolved merge, or
// the side_effect of an Implementer that aborted it, whose next Attempt
// starts from the merge recreated, with its conflicts; nil once committed.
func (k *mergeAttempt) resolveMerge(ctx context.Context, a attempt) (*fault, error) {
	r, in := k.impl.r, k.in
	if !mergeInProgress(ctx, a.worktree, in) {
		f := a.sideEffect(fmt.Sprintf("el %s abortó el merge de %s en la rama del ticket #%d, que el **Driver** dejó a medias",
			a.round.role.title(), r.branch(), in.ticket.Number))
		return &f, nil
	}
	problems, err := unresolved(ctx, a.worktree, in.conflicts)
	if err != nil {
		return nil, attemptErr(StageIntegration, a.n, "%v", err)
	}
	if len(problems) > 0 {
		return &fault{kind: faultConflict, merge: r.mergeOf(in), problems: problems}, nil
	}
	if err := r.record(ctx, a.worktree, r.mergeEntry(in, k.impl.rep)); err != nil {
		return nil, stageErr(StageIntegration, "%v", err)
	}
	in.merging = false
	return nil, in.readHead(ctx)
}

// recreate recreates the worktree of the ticket from the last commit of the
// Driver and, if the merge was in progress, starts it again with its
// conflicts.
func (k *mergeAttempt) recreate(ctx context.Context) (string, error) {
	return k.impl.r.recreateIntegration(ctx, k.in)
}

// recreateIntegration recreates the worktree of the ticket from the last
// commit of the Driver after a forbidden side effect and, if the merge was
// in progress, merges the top of the integration branch again, with its
// conflicts.
func (r *run) recreateIntegration(ctx context.Context, in *integration) (string, error) {
	worktree, err := r.prepareTicketWorktree(ctx, StageIntegration, in.ticket.Number, in.head)
	if err != nil {
		return "", err
	}
	in.worktree = worktree
	if !in.merging {
		return worktree, nil
	}
	conflicts, err := r.startMerge(ctx, in, worktree)
	if err != nil {
		return "", err
	}
	if len(conflicts) == 0 {
		return "", stageErr(StageIntegration, "el merge de %s en la rama del ticket #%d ya no deja archivos en conflicto al recrear el worktree", r.branch(), in.ticket.Number)
	}
	in.conflicts = conflicts
	return worktree, nil
}

// startMerge merges in.tip into the branch of the ticket on worktree without
// committing. It returns the paths the merge left in conflict, with the merge
// left half way; empty if it merged without conflicts. As an Operation, a
// merge with conflicts ends failed, with the cause conflict.
func (r *run) startMerge(ctx context.Context, in *integration, worktree string) ([]string, error) {
	return operationFailed(ctx, r.log.Logger, OpMergeTicket, r.stageAttrs(StageIntegration, in.ticket.Number),
		func() ([]string, error) { return r.merge(ctx, in, worktree) },
		func(conflicts []string) FailureCause {
			if len(conflicts) > 0 {
				return CauseConflict
			}
			return ""
		})
}

// merge is startMerge without its lines of the log.
func (r *run) merge(ctx context.Context, in *integration, worktree string) ([]string, error) {
	mergeErr := git(ctx, worktree, "merge", "--quiet", "--no-ff", "--no-commit", in.tip)
	if mergeErr == nil {
		return nil, nil
	}
	conflicts, err := unmergedPaths(ctx, worktree)
	if err != nil {
		return nil, stageErr(StageIntegration, "%v", err)
	}
	if len(conflicts) == 0 {
		return nil, stageErr(StageIntegration, "no se pudo mergear %s en la rama del ticket #%d: %v", r.branch(), in.ticket.Number, mergeErr)
	}
	return conflicts, nil
}

// mergeInProgress says whether the merge of in.tip is still in progress on
// worktree: MERGE_HEAD is there and points to in.tip.
func mergeInProgress(ctx context.Context, worktree string, in *integration) bool {
	head, err := gitOutput(ctx, worktree, "rev-parse", "-q", "--verify", "MERGE_HEAD")
	return err == nil && head == in.tip
}

// unmergedPaths returns the paths of the worktree that the index still has
// in conflict.
func unmergedPaths(ctx context.Context, worktree string) ([]string, error) {
	out, err := gitOutput(ctx, worktree, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil, err
	}
	return strings.Fields(out), nil
}

// unresolved says what is left of the conflicts of a merge on worktree: the
// paths the index still has in conflict and the paths of conflicts that
// keep conflict markers. Empty if the merge is resolved.
func unresolved(ctx context.Context, worktree string, conflicts []string) ([]string, error) {
	unmerged, err := unmergedPaths(ctx, worktree)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range unmerged {
		out = append(out, fmt.Sprintf("`%s` sigue sin resolver: no está marcado como resuelto con `git add`", p))
	}
	for _, p := range conflicts {
		data, err := os.ReadFile(filepath.Join(worktree, p)) //nolint:gosec // the paths come from git
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if hasConflictMarkers(string(data)) {
			out = append(out, fmt.Sprintf("`%s` tiene marcadores de conflicto", p))
		}
	}
	return out, nil
}

// The markers that open and close a conflict block of git.
const (
	conflictOpen  = "<<<<<<<"
	conflictClose = ">>>>>>>"
)

// hasConflictMarkers says whether content has a conflict block of git, or
// what is left of one: a line that opens or closes a block. The lines
// ||||||| and ======= are markers only inside a block, so they never decide
// alone: a line ======= by itself is legitimate content, such as the
// underline of a setext heading in Markdown.
func hasConflictMarkers(content string) bool {
	for line := range strings.Lines(content) {
		line = strings.TrimRight(line, "\r\n")
		if isMarker(line, conflictOpen) || isMarker(line, conflictClose) {
			return true
		}
	}
	return false
}

// isMarker says whether line is the conflict marker m: the marker alone or
// followed by a space and a label.
func isMarker(line, m string) bool {
	rest, ok := strings.CutPrefix(line, m)
	return ok && (rest == "" || strings.HasPrefix(rest, " "))
}

// mergeEntry is the entry of the Run Ledger of the merge of the integration
// branch into the branch of the ticket and, when the Implementer resolved
// its conflicts, the summary and the Behavior Changes of fix. It records no
// Autonomous Decision: the Attempt that resolves the merge is not accepted
// until the Gate is green, so fixIntegration records the decisions of the
// accepted Report after it.
func (r *run) mergeEntry(in *integration, fix *implementerReport) ledgerEntry {
	e := ledgerEntry{
		ref:     in.ticket.Number,
		subject: fmt.Sprintf("integra %s en el ticket", r.branch()),
		body:    fmt.Sprintf("Mergea la punta %s de %s en %s.", in.tip, r.branch(), workspace.TicketBranch(in.ticket.Number)),
		origin:  StageIntegration,
	}
	if fix != nil {
		e.body += "\n\n" + strings.TrimSpace(fix.Summary)
		e.changes = fix.BehaviorChanges
	}
	return e
}

// integrationFixEntry is the entry of the Run Ledger of what the Implementer
// changed after the merge to turn the Gate of the ticket green, with the
// Autonomous Decisions of fix, the accepted Report.
func (r *run) integrationFixEntry(in *integration, fix implementerReport) ledgerEntry {
	return ledgerEntry{
		ref:       in.ticket.Number,
		subject:   fmt.Sprintf("corrige el ticket después de integrar %s", r.branch()),
		body:      fix.Summary,
		changes:   fix.BehaviorChanges,
		origin:    StageIntegration,
		decisions: fix.AutonomousDecisions,
	}
}

// integrationDecisionsEntry is the entry of the Run Ledger of the Autonomous
// Decisions of fix, the accepted Report of the integration, when the
// Implementer changed nothing after the merge: an empty commit.
func (r *run) integrationDecisionsEntry(in *integration, fix implementerReport) ledgerEntry {
	return ledgerEntry{
		ref:       in.ticket.Number,
		subject:   fmt.Sprintf("registra lo decidido en la integración de %s", r.branch()),
		body:      fix.Summary,
		origin:    StageIntegration,
		decisions: fix.AutonomousDecisions,
	}
}
