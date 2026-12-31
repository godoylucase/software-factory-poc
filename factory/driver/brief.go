package driver

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"text/template"
	"time"

	"github.com/godoylucase/software-factory-poc/factory/roles"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// briefData fills the template of a Brief.
type briefData struct {
	// Instructions are the instructions of the Role, which open the Brief.
	Instructions string
	// FixedPoint is the commit the Reviewer reviews from; empty for the
	// Implementer.
	FixedPoint string
	// BaseRef is the remote-tracking ref of the base branch of the Run, the
	// one the fixed point is computed against.
	BaseRef string
	// Diff is the size of the diff since the fixed point; only the Reviewer
	// gets it.
	Diff diffSize
	// ReviewMode is how the Reviewer reviews Diff; empty for the other
	// Roles.
	ReviewMode reviewMode
	// GreenGate is the commit the Reviewer reviews if the Driver ran the Gate
	// green on it in this invocation; empty if it did not, or for the other
	// Roles.
	GreenGate string
	// BehaviorChanges are the Behavior-Change: trailers of the commits of
	// the Run; only the PR Writer gets them.
	BehaviorChanges []string
	Attempt         int
	MaxAttempts     int
	Ticket          Issue
	// Parent is the issue of the Run.
	Parent Issue
	// Direct says that the Run is a Direct Run, so the ticket is the issue.
	Direct bool
	// Agreements are the agreements of the triage in the comments of the
	// issues, as roundComments writes them; empty if there are none.
	Agreements string
	// Answers are the questions of the Implementer and the answers of the
	// HumanEngineer, as roundComments writes them; empty if there are none.
	Answers string
	// Failure is what the Attempt has to fix, as failureBrief writes it;
	// empty in the first Attempt.
	Failure string
	// ContextPointers are the paths of the repo the Brief points at, in the
	// order of the config.
	ContextPointers []string
	// AutonomyPolicy is the path of the Autonomy Policy of the client,
	// relative to the worktree; the Brief of the PR Writer does not name it.
	AutonomyPolicy string
	// Decisions are the Autonomous Decisions of the Run Ledger, as
	// decisionsBrief writes them; only the Reviewer and the Implementer of
	// the correction get them, so empty leaves the section out.
	Decisions string
}

// decisionsBrief is the section of the Autonomous Decisions of the Brief:
// every decision of l, numbered, the oldest first, each one with its ticket,
// its origin and its four data verbatim. Without decisions it says Ninguna,
// and it warns when l has commits of a previous Driver.
func decisionsBrief(l Ledger) string {
	var b strings.Builder
	if l.Unrecorded {
		b.WriteString("El **Run** tiene commits de un **Driver** anterior, que no registraba las **Autonomous Decisions**: " +
			"lo de esos commits no figura acá.\n\n")
	}
	if len(l.Decisions) == 0 {
		b.WriteString("Ninguna.")
		return b.String()
	}
	for i, d := range l.Decisions {
		fmt.Fprintf(&b, "%d. **#%d**, %s: %s\n   - Elegido: %s\n   - Descartado: %s\n   - Por qué: %s\n",
			i+1, d.Ticket, decisionOrigin(d.Origin), d.Decision, d.Chosen, d.Discarded, d.Reason)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// decisionOrigin says where a decision from origin was taken.
func decisionOrigin(origin Stage) string {
	switch origin {
	case StageImplementation:
		return "en la implementación"
	case StageIntegration:
		return "en la integración"
	case StageReview:
		return "al corregir el review"
	default:
		return "de origen desconocido"
	}
}

func renderBrief(def roles.Definition, data briefData) (string, error) {
	tmpl, err := template.New("brief").Option("missingkey=error").Parse(def.BriefTemplate)
	if err != nil {
		return "", fmt.Errorf("la plantilla del Brief es inválida: %w", err)
	}
	var b bytes.Buffer
	if err := tmpl.Execute(&b, data); err != nil {
		return "", fmt.Errorf("no se pudo armar el Brief: %w", err)
	}
	return b.String(), nil
}

// faultKind is the type of a Falla.
type faultKind string

// The types of a Falla. Each type that can be the cause of a failed Attempt
// takes its value from that cause; findings is the only one that is not.
const (
	faultGate                 = faultKind(CauseGate)
	faultConflict             = faultKind(CauseConflict)
	faultSchema               = faultKind(CauseSchema)
	faultSideEffect           = faultKind(CauseSideEffect)
	faultTimeout              = faultKind(CauseTimeout)
	faultRuntime              = faultKind(CauseRuntime)
	faultFindings   faultKind = "findings"
)

// faultOrigin is where a Falla comes from.
type faultOrigin int

// The origins of a Falla.
const (
	// originAttempt is the previous Attempt, the one in fault.attempt.
	originAttempt faultOrigin = iota
	// originMerge is the merge the Driver made before the first Attempt of
	// the integration: a Falla conflict or gate.
	originMerge
	// originReview is the Findings of the Reviewer: a Falla findings.
	originReview
)

// fault is a Falla: what an Attempt has to fix, with the data its text needs.
// The Brief and the exit message get its text from brief and detail.
type fault struct {
	kind   faultKind
	origin faultOrigin
	// attempt is the number of the Attempt that failed, with originAttempt.
	attempt int
	// role is the Role of the Attempt that failed.
	role Role
	// readOnly says that role does not edit code, for a side_effect.
	readOnly bool
	// effect says what the forbidden side effect was, for a side_effect.
	effect string
	// err is the error of the runtime, for a runtime, or of the validation
	// of the Report, for a schema.
	err error
	// timeout is the timeout of role, for a timeout.
	timeout time.Duration
	// runtime is the name of the runtime, for a runtime.
	runtime RuntimeName
	// reportPath is the path to the whole Report, for a schema.
	reportPath string
	// gate is the red Gate, for a gate.
	gate *gateFailure
	// merge is the merge of the integration, for a conflict and for a gate
	// of the merge.
	merge *mergeState
	// problems are what is left of the conflicts after an Attempt, for a
	// conflict of an Attempt.
	problems []string
	// findings are the Findings of the Reviewer, for a findings.
	findings []finding
	// protected are the ProtectedDirs of the runtime, for a findings.
	protected []string
	// report is the Report the Falla carries, if any: the one of the
	// Attempt that failed, or the one of the implementation of the ticket
	// for a Falla of the merge.
	report []byte
}

// mergeState is the merge of the integration branch into the branch of a
// ticket, as a Falla tells it.
type mergeState struct {
	// branch is the integration branch.
	branch string
	// tip is the top of the integration branch, merged.
	tip    string
	ticket int
	// head is the last commit of the Driver on the branch of the ticket.
	head string
	// conflicts are the paths the merge left in conflict.
	conflicts []string
}

// cause is the cause of the failed Attempt that left f. A Falla findings is
// never one: its cause is empty.
func (f fault) cause() FailureCause {
	if f.kind == faultFindings {
		return ""
	}
	return FailureCause(f.kind)
}

// target is the make target that failed, for a gate; empty otherwise.
func (f fault) target() string {
	if f.gate == nil {
		return ""
	}
	return f.gate.target
}

// brief is the text of f in the Falla section of the Brief, with the Report
// it carries.
func (f fault) brief() string {
	var text string
	switch f.kind {
	case faultGate:
		text = f.gateBrief()
	case faultConflict:
		text = f.conflictBrief()
	case faultFindings:
		text = findingsBrief(f.findings, f.protected)
	case faultSchema:
		text = fmt.Sprintf("Falla `schema` del Attempt %d: tu **Report** no cumple el schema de tu **Role** (%v).", f.attempt, f.err)
	case faultSideEffect:
		text = f.sideEffectBrief()
	case faultTimeout:
		text = fmt.Sprintf("Falla `timeout` del Attempt %d: %s sin que devolviera su **Report**.", f.attempt, f.detail())
	case faultRuntime:
		text = fmt.Sprintf("Falla `runtime` del Attempt %d: el runtime terminó sin devolver tu **Report** (%v).", f.attempt, f.err)
	}
	return text + previousReportBrief(f.report)
}

// detail is the text of f in the exit message: what failed. A findings and a
// conflict of the merge never leave a failed Attempt, so their detail is
// empty.
func (f fault) detail() string {
	switch f.kind {
	case faultGate:
		return fmt.Sprintf("el Gate del ticket está en rojo: falló `make %s` (%v). Log completo: %s\n%s",
			f.gate.target, f.gate.err, f.gate.logPath, f.gate.tail)
	case faultConflict:
		if f.origin == originMerge {
			return ""
		}
		return fmt.Sprintf("el merge de %s en la rama del ticket #%d sigue sin resolver: %s",
			f.merge.branch, f.merge.ticket, strings.Join(f.problems, "; "))
	case faultSchema:
		return fmt.Sprintf("el Report del %s está fuera de schema (%v); Report completo: %s", f.role.title(), f.err, f.reportPath)
	case faultSideEffect:
		return f.effect
	case faultTimeout:
		return fmt.Sprintf("venció el timeout de %s del %s", f.timeout, f.role.title())
	case faultRuntime:
		return fmt.Sprintf("el runtime %s no devolvió el Report del %s: %v", f.runtime, f.role.title(), f.err)
	case faultFindings:
		return ""
	}
	return ""
}

// failureBrief is the Falla section of the Brief of an Attempt of a round
// whose initial Falla, if any, is initial, after previous, the Falla of the
// previous Attempt (nil in the first one). The Findings go with every
// Attempt, before previous; the Falla of the merge only with the first one.
func failureBrief(initial, previous *fault) string {
	var parts []string
	if initial != nil && (previous == nil || initial.origin == originReview) {
		parts = append(parts, initial.brief())
	}
	if previous != nil {
		parts = append(parts, previous.brief())
	}
	return strings.Join(parts, "\n\n")
}

// gateBrief is the Falla `gate`: the last lines of the log and the path to
// the whole log, after an Attempt or after the merge of the integration.
func (f fault) gateBrief() string {
	if f.origin == originMerge {
		return fmt.Sprintf("Falla `gate`: antes de integrar el ticket, el **Driver** mergeó sin archivos en conflicto la punta de la rama de integración "+
			"en la rama del ticket y el **Gate** del ticket quedó en rojo en `make %s`. "+
			"Corregí el ticket para que el **Gate** dé verde con lo que ya está integrado; no commitees.\n\n%s"+
			"Log completo: `%s`\n\nÚltimas líneas del log:\n\n```text\n%s\n```",
			f.gate.target, f.merge.sides(), f.gate.logPath, f.gate.tail)
	}
	return fmt.Sprintf("Falla `gate` del Attempt %d: el **Gate** del ticket quedó en rojo en `make %s`.\n\n"+
		"Log completo: `%s`\n\nÚltimas líneas del log:\n\n```text\n%s\n```",
		f.attempt, f.gate.target, f.gate.logPath, f.gate.tail)
}

// conflictTodo says what the Implementer does with a Falla `conflict`.
const conflictTodo = "Resolvé cada conflicto editando los archivos y marcalos resueltos con `git add <archivo>`. " +
	"No commitees: el **Driver** commitea el merge cuando no quedan rutas sin resolver ni marcadores de conflicto, " +
	"y después corre el **Gate** del ticket."

// conflictBrief is the Falla `conflict`: the merge left half way by the
// Driver, or what an Attempt left unresolved of it, with its sides and its
// paths in conflict.
func (f fault) conflictBrief() string {
	if f.origin == originMerge {
		return fmt.Sprintf("Falla `conflict`: antes de integrar el ticket, el **Driver** mergeó la punta de la rama de integración "+
			"en la rama del ticket y el merge dejó archivos en conflicto. El merge quedó a medias en tu worktree.\n\n%s"+
			"Archivos en conflicto:\n\n%s\n%s", f.merge.sides(), f.merge.conflictList(), conflictTodo)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Falla `conflict` del Attempt %d: el merge de la rama de integración en la rama del ticket sigue sin resolver:\n\n", f.attempt)
	for _, p := range f.problems {
		fmt.Fprintf(&b, "- %s\n", p)
	}
	fmt.Fprintf(&b, "\n%sArchivos en conflicto del merge:\n\n%s\n%s", f.merge.sides(), f.merge.conflictList(), conflictTodo)
	return b.String()
}

// sideEffectBrief is the Falla `side_effect`: the worktree was recreated.
func (f fault) sideEffectBrief() string {
	rule := "Commit, checkout y los demás efectos laterales prohibidos son trabajo del **Driver**. " +
		"Tu worktree se recreó a partir de la rama, así que las ediciones de ese Attempt se perdieron."
	if f.readOnly {
		rule = fmt.Sprintf("El **%s** no edita código ni tiene otro efecto lateral. Tu worktree se recreó a partir de la rama.",
			f.role.title())
	}
	return fmt.Sprintf("Falla `side_effect` del Attempt %d: %s. %s", f.attempt, f.effect, rule)
}

// findingsBrief is the Falla `findings` of the Brief of the Implementer in
// the correction round: every Finding of the Reviewer, numbered, and the
// protected directories of the runtime, which no Run can edit.
func findingsBrief(findings []finding, protected []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Falla `findings`: el **Reviewer** devolvió %d **Findings** sobre los cambios del **Run**. "+
		"Corregilos todos, sin excepción, y dejá el **Gate** del ticket en verde. "+
		"En `findings` de tu **Report**, contá qué hiciste con cada uno, por su número.\n\n", len(findings))
	if len(protected) == 0 {
		b.WriteString("El runtime no declara carpetas protegidas.\n\n")
	} else {
		dirs := make([]string, 0, len(protected))
		for _, d := range protected {
			dirs = append(dirs, "`"+d+"`")
		}
		fmt.Fprintf(&b, "Carpetas protegidas del runtime, que un **Run** no puede editar: %s.\n\n", strings.Join(dirs, ", "))
	}
	for i, f := range findings {
		where := f.File
		if f.Line != nil {
			where = fmt.Sprintf("%s:%d", f.File, *f.Line)
		}
		fmt.Fprintf(&b, "%d. Eje %s, `%s`: %s\n   Sugerencia: %s\n", i+1, f.Axis, where, oneLine(f.Summary), oneLine(f.Suggestion))
	}
	return b.String()
}

// sides says which commits of each side the merge joins.
func (m *mergeState) sides() string {
	return fmt.Sprintf("- Rama de integración `%s`: `%s`\n- Rama del ticket `%s`: `%s`\n\n",
		m.branch, m.tip, workspace.TicketBranch(m.ticket), m.head)
}

// conflictList lists the paths in conflict of the merge.
func (m *mergeState) conflictList() string {
	var b strings.Builder
	for _, p := range m.conflicts {
		fmt.Fprintf(&b, "- `%s`\n", p)
	}
	return b.String()
}

// previousReportBrief is the part of a Falla that carries report, the Report
// of the Attempt that failed; empty if there was none.
func previousReportBrief(report []byte) string {
	trimmed := strings.TrimSpace(string(report))
	if trimmed == "" {
		return ""
	}
	return fmt.Sprintf("\n\nReport del Attempt anterior:\n\n```json\n%s\n```\n", trimmed)
}

func writeAudit(dir, name string, data []byte) error {
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("no se pudo guardar la auditoría en %s: %w", path, err)
	}
	return nil
}

// oneLine joins the lines of s, so it fits in a subject or a trailer.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
