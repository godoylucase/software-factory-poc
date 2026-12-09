package driver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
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
	if err := r.commit(ctx, StageImplementation, worktree, r.implementationCommitMessage(ticket, report)); err != nil {
		return err
	}
	in := &integration{ticket: ticket, worktree: worktree, tip: ts.tip}
	if err := in.readHead(ctx); err != nil {
		return err
	}
	first, err := r.mergeTip(ctx, in, report)
	if err != nil {
		return err
	}
	if first != "" {
		if err := r.fixIntegration(ctx, in, first); err != nil {
			return err
		}
	}
	if err := git(ctx, in.worktree, "merge-base", "--is-ancestor", in.tip, in.head); err != nil {
		return stageErr(StageIntegration, "el commit del ticket #%d no avanza por fast-forward desde %s: %v", ticket.Number, in.tip, err)
	}
	// Without --force the remote takes the push only as a fast-forward.
	if err := r.push(ctx, StageIntegration, in.worktree); err != nil {
		return err
	}
	ts.tip = in.head
	ts.done[ticket.Number] = true
	if err := r.removeTicketWorktree(ctx, in.worktree, ticket.Number); err != nil {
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
// conflicts, with the merge left half way, or the Gate red; empty if the
// ticket is ready to integrate.
func (r *run) mergeTip(ctx context.Context, in *integration, report implementerReport) (string, error) {
	if git(ctx, in.worktree, "merge-base", "--is-ancestor", in.tip, in.head) == nil {
		return "", nil
	}
	previous, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", stageErr(StageIntegration, "no se pudo serializar el Report del ticket #%d: %v", in.ticket.Number, err)
	}
	conflicts, err := r.startMerge(ctx, in, in.worktree)
	if err != nil {
		return "", err
	}
	if len(conflicts) > 0 {
		in.merging, in.conflicts = true, conflicts
		return r.conflictBrief(in) + previousReportBrief(previous), nil
	}
	if err := r.commit(ctx, StageIntegration, in.worktree, r.mergeCommitMessage(in, nil)); err != nil {
		return "", err
	}
	if err := in.readHead(ctx); err != nil {
		return "", err
	}
	logDir := filepath.Join(r.attemptsDir(), MergeGateFolder(in.ticket.Number), GateDir)
	gate, err := r.gate(ctx, r.outsideAttemptAttrs(StageIntegration, RoleImplementer, &in.ticket), in.worktree, logDir)
	if err != nil {
		return "", stageErr(StageIntegration, "%v", err)
	}
	if gate != nil {
		return r.mergeGateBrief(in, gate) + previousReportBrief(previous), nil
	}
	return "", nil
}

// fixIntegration invokes the Implementer of the ticket, within the Attempts
// of the integration and with first as the Falla of the first Attempt, until
// the merge has no conflicts left and the Gate of the ticket is green. It
// commits the merge, once resolved, and then what the Implementer changed
// after it.
func (r *run) fixIntegration(ctx context.Context, in *integration, first string) error {
	var fix implementerReport
	round := attemptRound{
		stage:  StageIntegration,
		role:   RoleImplementer,
		audit:  fmt.Sprintf("ticket-%d-integration", in.ticket.Number),
		start:  in.head,
		ticket: &in.ticket,
		first:  first,
		report: &fix,
		recreate: func(ctx context.Context) (string, error) {
			return r.recreateIntegration(ctx, in)
		},
		accept: r.acceptImplementer(StageIntegration, &fix, func(ctx context.Context, a attempt) (attemptResult, error) {
			return r.resolveMerge(ctx, in, a, fix)
		}),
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
	if status == "" {
		return nil
	}
	if err := r.commit(ctx, StageIntegration, in.worktree, r.integrationFixCommitMessage(in, fix)); err != nil {
		return err
	}
	return in.readHead(ctx)
}

// resolveMerge is the Gate of conflicts of Attempt a of the integration:
// while the merge is in progress, it has to stay in progress, and no path can
// be left unresolved nor with conflict markers. Then it commits the merge.
// An Implementer that aborted the merge had a forbidden side effect: the next
// Attempt starts from the merge recreated, with its conflicts. A result
// without outcome lets the Attempt go on to the Gate of the ticket.
func (r *run) resolveMerge(ctx context.Context, in *integration, a attempt, fix implementerReport) (attemptResult, error) {
	if !in.merging {
		return attemptResult{}, nil
	}
	if !mergeInProgress(ctx, a.worktree, in) {
		return a.fail(a.sideEffect(fmt.Sprintf("el %s abortó el merge de %s en la rama del ticket #%d, que el **Driver** dejó a medias",
			a.round.role.title(), r.branch(), in.ticket.Number))), nil
	}
	problems, err := unresolved(ctx, a.worktree, in.conflicts)
	if err != nil {
		return attemptResult{}, attemptErr(StageIntegration, a.n, "%v", err)
	}
	if len(problems) > 0 {
		return a.fail(attemptFailure{
			cause:  causeConflict,
			detail: fmt.Sprintf("el merge de %s en la rama del ticket #%d sigue sin resolver: %s", r.branch(), in.ticket.Number, strings.Join(problems, "; ")),
			brief:  r.conflictAttemptBrief(a.n, in, problems),
		}), nil
	}
	if err := r.commit(ctx, StageIntegration, a.worktree, r.mergeCommitMessage(in, &fix)); err != nil {
		return attemptResult{}, err
	}
	in.merging = false
	return attemptResult{}, in.readHead(ctx)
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
// left half way; empty if it merged without conflicts.
func (r *run) startMerge(ctx context.Context, in *integration, worktree string) ([]string, error) {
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

// mergeSides says which commits of each side the merge of in joins.
func (r *run) mergeSides(in *integration) string {
	return fmt.Sprintf("- Rama de integración `%s`: `%s`\n- Rama del ticket `%s`: `%s`\n\n",
		r.branch(), in.tip, ticketBranch(in.ticket.Number), in.head)
}

// conflictTodo says what the Implementer does with a Falla `conflict`.
const conflictTodo = "Resolvé cada conflicto editando los archivos y marcalos resueltos con `git add <archivo>`. " +
	"No commitees: el **Driver** commitea el merge cuando no quedan rutas sin resolver ni marcadores de conflicto, " +
	"y después corre el **Gate** del ticket."

// conflictList lists the paths in conflict of the merge of in.
func conflictList(in *integration) string {
	var b strings.Builder
	for _, p := range in.conflicts {
		fmt.Fprintf(&b, "- `%s`\n", p)
	}
	return b.String()
}

// conflictBrief is the Falla `conflict` of the first Attempt of the
// integration: the merge left half way, its sides and its paths in conflict.
func (r *run) conflictBrief(in *integration) string {
	return fmt.Sprintf("Falla `conflict`: antes de integrar el ticket, el **Driver** mergeó la punta de la rama de integración "+
		"en la rama del ticket y el merge dejó archivos en conflicto. El merge quedó a medias en tu worktree.\n\n%s"+
		"Archivos en conflicto:\n\n%s\n%s", r.mergeSides(in), conflictList(in), conflictTodo)
}

// conflictAttemptBrief is the Falla `conflict` of the Attempt after Attempt
// n, which left problems in the merge.
func (r *run) conflictAttemptBrief(n int, in *integration, problems []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Falla `conflict` del Attempt %d: el merge de la rama de integración en la rama del ticket sigue sin resolver:\n\n", n)
	for _, p := range problems {
		fmt.Fprintf(&b, "- %s\n", p)
	}
	fmt.Fprintf(&b, "\n%sArchivos en conflicto del merge:\n\n%s\n%s", r.mergeSides(in), conflictList(in), conflictTodo)
	return b.String()
}

// mergeGateBrief is the Falla `gate` of the first Attempt of the
// integration: the Gate of the ticket red after a merge without conflicts.
func (r *run) mergeGateBrief(in *integration, gate *gateFailure) string {
	return fmt.Sprintf("Falla `gate`: antes de integrar el ticket, el **Driver** mergeó sin archivos en conflicto la punta de la rama de integración "+
		"en la rama del ticket y el **Gate** del ticket quedó en rojo en `make %s`. "+
		"Corregí el ticket para que el **Gate** dé verde con lo que ya está integrado; no commitees.\n\n%s"+
		"Log completo: `%s`\n\nÚltimas líneas del log:\n\n```text\n%s\n```",
		gate.target, r.mergeSides(in), gate.logPath, gate.tail)
}

// mergeCommitMessage is the message of the merge of the integration branch
// into the branch of the ticket: Refs #<t> and Factory-Run: <n> and, when
// the Implementer resolved its conflicts, the summary and the Behavior
// Changes of fix.
func (r *run) mergeCommitMessage(in *integration, fix *implementerReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: integra %s en el ticket\n\nMergea la punta %s de %s en %s.\n\n",
		in.ticket.Number, r.branch(), in.tip, r.branch(), ticketBranch(in.ticket.Number))
	var changes []behaviorChange
	if fix != nil {
		fmt.Fprintf(&b, "%s\n\n", strings.TrimSpace(fix.Summary))
		changes = fix.BehaviorChanges
	}
	writeTrailers(&b, r.issue.Number, changes)
	return b.String()
}

// integrationFixCommitMessage is the message of what the Implementer changed
// after the merge to turn the Gate of the ticket green.
func (r *run) integrationFixCommitMessage(in *integration, fix implementerReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Refs #%d: corrige el ticket después de integrar %s\n\n%s\n\n",
		in.ticket.Number, r.branch(), strings.TrimSpace(fix.Summary))
	writeTrailers(&b, r.issue.Number, fix.BehaviorChanges)
	return b.String()
}
