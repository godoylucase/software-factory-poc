package driver

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// testMerge is the merge of the integration branch in the branch of ticket
// #101 with shared.go in conflict.
var testMerge = &mergeState{
	branch:    "factory/issue-42",
	tip:       "aaa111",
	ticket:    101,
	head:      "bbb222",
	conflicts: []string{"shared.go", "other.go"},
}

// testGate is a red Gate.
var testGate = &gateFailure{
	target:  "factory-gate",
	err:     errors.New("exit status 2"),
	logPath: "/audit/gate/factory-gate.log",
	tail:    "FAIL x\nFAIL y",
}

// testReport is the Report of the previous Attempt, with spaces around it.
const testReport = "\n  {\"status\": \"done\"}  \n"

// testReportBrief is the text of testReport in the Falla.
const testReportBrief = "\n\nReport del Attempt anterior:\n\n```json\n{\"status\": \"done\"}\n```\n"

const testSides = "- Rama de integración `factory/issue-42`: `aaa111`\n- Rama del ticket `factory/ticket-101`: `bbb222`\n\n"

const testConflictTodo = "Resolvé cada conflicto editando los archivos y marcalos resueltos con `git add <archivo>`. " +
	"No commitees: el **Driver** commitea el merge cuando no quedan rutas sin resolver ni marcadores de conflicto, " +
	"y después corre el **Gate** del ticket."

func TestFault_TheBriefAndTheDetailOfEachTypeAndOrigin(t *testing.T) {
	t.Parallel()
	line := 7
	tests := []struct {
		name       string
		fault      fault
		wantBrief  string
		wantDetail string
	}{
		{
			name:  "gate of an Attempt",
			fault: fault{kind: faultGate, origin: originAttempt, attempt: 2, gate: testGate},
			wantBrief: "Falla `gate` del Attempt 2: el **Gate** del ticket quedó en rojo en `make factory-gate`.\n\n" +
				"Log completo: `/audit/gate/factory-gate.log`\n\nÚltimas líneas del log:\n\n```text\nFAIL x\nFAIL y\n```",
			wantDetail: "el Gate del ticket está en rojo: falló `make factory-gate` (exit status 2). " +
				"Log completo: /audit/gate/factory-gate.log\nFAIL x\nFAIL y",
		},
		{
			name:  "gate of the merge",
			fault: fault{kind: faultGate, origin: originMerge, gate: testGate, merge: testMerge},
			wantBrief: "Falla `gate`: antes de integrar el ticket, el **Driver** mergeó sin archivos en conflicto la punta de la rama de integración " +
				"en la rama del ticket y el **Gate** del ticket quedó en rojo en `make factory-gate`. " +
				"Corregí el ticket para que el **Gate** dé verde con lo que ya está integrado; no commitees.\n\n" + testSides +
				"Log completo: `/audit/gate/factory-gate.log`\n\nÚltimas líneas del log:\n\n```text\nFAIL x\nFAIL y\n```",
			wantDetail: "el Gate del ticket está en rojo: falló `make factory-gate` (exit status 2). " +
				"Log completo: /audit/gate/factory-gate.log\nFAIL x\nFAIL y",
		},
		{
			name: "conflict of an Attempt",
			fault: fault{
				kind: faultConflict, origin: originAttempt, attempt: 1, merge: testMerge,
				problems: []string{"`shared.go` sigue sin resolver", "`other.go` tiene marcadores de conflicto"},
			},
			wantBrief: "Falla `conflict` del Attempt 1: el merge de la rama de integración en la rama del ticket sigue sin resolver:\n\n" +
				"- `shared.go` sigue sin resolver\n- `other.go` tiene marcadores de conflicto\n\n" + testSides +
				"Archivos en conflicto del merge:\n\n- `shared.go`\n- `other.go`\n\n" + testConflictTodo,
			wantDetail: "el merge de factory/issue-42 en la rama del ticket #101 sigue sin resolver: " +
				"`shared.go` sigue sin resolver; `other.go` tiene marcadores de conflicto",
		},
		{
			name:  "conflict of the merge",
			fault: fault{kind: faultConflict, origin: originMerge, merge: testMerge},
			wantBrief: "Falla `conflict`: antes de integrar el ticket, el **Driver** mergeó la punta de la rama de integración " +
				"en la rama del ticket y el merge dejó archivos en conflicto. El merge quedó a medias en tu worktree.\n\n" + testSides +
				"Archivos en conflicto:\n\n- `shared.go`\n- `other.go`\n\n" + testConflictTodo,
			wantDetail: "",
		},
		{
			name: "findings of the Reviewer",
			fault: fault{kind: faultFindings, origin: originReview, findings: []finding{
				{Axis: axisStandards, File: "a.go", Line: &line, Summary: "Falta\nun comentario.", Suggestion: "Agregalo."},
				{Axis: axisSpec, File: "b_test.go", Summary: "Sin test.", Suggestion: "Agregá\nun test."},
			}},
			wantBrief: "Falla `findings`: el **Reviewer** devolvió 2 **Findings** sobre los cambios del **Run**. " +
				"Corregilos todos, sin excepción, y dejá el **Gate** del ticket en verde. " +
				"En `findings` de tu **Report**, contá qué hiciste con cada uno, por su número.\n\n" +
				"El runtime no declara carpetas protegidas.\n\n" +
				"1. Eje standards, `a.go:7`: Falta un comentario.\n   Sugerencia: Agregalo.\n" +
				"2. Eje spec, `b_test.go`: Sin test.\n   Sugerencia: Agregá un test.\n",
			wantDetail: "",
		},
		{
			name:       "schema of an Attempt",
			fault:      fault{kind: faultSchema, origin: originAttempt, attempt: 3, role: RoleReviewer, err: errors.New("falta status"), reportPath: "/audit/report.json"},
			wantBrief:  "Falla `schema` del Attempt 3: tu **Report** no cumple el schema de tu **Role** (falta status).",
			wantDetail: "el Report del Reviewer está fuera de schema (falta status); Report completo: /audit/report.json",
		},
		{
			name:  "side_effect of an Attempt of a Role that edits code",
			fault: fault{kind: faultSideEffect, origin: originAttempt, attempt: 1, role: RoleImplementer, effect: "el Implementer cambió HEAD"},
			wantBrief: "Falla `side_effect` del Attempt 1: el Implementer cambió HEAD. " +
				"Commit, checkout y los demás efectos laterales prohibidos son trabajo del **Driver**. " +
				"Tu worktree se recreó a partir de la rama, así que las ediciones de ese Attempt se perdieron.",
			wantDetail: "el Implementer cambió HEAD",
		},
		{
			name:  "side_effect of an Attempt of a read-only Role",
			fault: fault{kind: faultSideEffect, origin: originAttempt, attempt: 2, role: RoleReviewer, readOnly: true, effect: "el Reviewer dejó cambios"},
			wantBrief: "Falla `side_effect` del Attempt 2: el Reviewer dejó cambios. " +
				"El **Reviewer** no edita código ni tiene otro efecto lateral. Tu worktree se recreó a partir de la rama.",
			wantDetail: "el Reviewer dejó cambios",
		},
		{
			name:       "timeout of an Attempt",
			fault:      fault{kind: faultTimeout, origin: originAttempt, attempt: 1, role: RoleImplementer, timeout: 90 * time.Second},
			wantBrief:  "Falla `timeout` del Attempt 1: venció el timeout de 1m30s del Implementer sin que devolviera su **Report**.",
			wantDetail: "venció el timeout de 1m30s del Implementer",
		},
		{
			name:       "runtime of an Attempt",
			fault:      fault{kind: faultRuntime, origin: originAttempt, attempt: 2, role: RoleImplementer, runtime: "claude", err: errors.New("se cayó")},
			wantBrief:  "Falla `runtime` del Attempt 2: el runtime terminó sin devolver tu **Report** (se cayó).",
			wantDetail: "el runtime claude no devolvió el Report del Implementer: se cayó",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.wantBrief, tt.fault.brief())
			require.Equal(t, tt.wantDetail, tt.fault.detail())
		})
		t.Run(tt.name+" with the previous Report", func(t *testing.T) {
			t.Parallel()
			f := tt.fault
			f.report = []byte(testReport)
			require.Equal(t, tt.wantBrief+testReportBrief, f.brief(), "the Report goes after the Falla")
			require.Equal(t, tt.wantDetail, f.detail(), "the detail does not carry the Report")
		})
	}
}

func TestFault_AnEmptyPreviousReportAddsNothing(t *testing.T) {
	t.Parallel()
	f := fault{kind: faultTimeout, origin: originAttempt, attempt: 1, role: RoleImplementer, timeout: time.Second, report: []byte(" \n ")}

	require.Equal(t, "Falla `timeout` del Attempt 1: venció el timeout de 1s del Implementer sin que devolviera su **Report**.", f.brief())
}

func TestFault_TheFailureSectionOfARound(t *testing.T) {
	t.Parallel()
	findings := &fault{kind: faultFindings, origin: originReview, findings: []finding{{Axis: axisSpec, File: "a.go", Summary: "S.", Suggestion: "G."}}}
	merge := &fault{kind: faultConflict, origin: originMerge, merge: testMerge}
	previous := &fault{kind: faultTimeout, origin: originAttempt, attempt: 1, role: RoleImplementer, timeout: time.Second, report: []byte(testReport)}

	tests := []struct {
		name     string
		initial  *fault
		previous *fault
		want     string
	}{
		{name: "the first Attempt without a Falla", want: ""},
		{name: "after an Attempt", previous: previous, want: previous.brief()},
		{name: "the Findings in the first Attempt", initial: findings, want: findings.brief()},
		{
			name: "the Findings and then the Falla of the previous Attempt", initial: findings, previous: previous,
			want: findings.brief() + "\n\n" + previous.brief(),
		},
		{name: "the merge in the first Attempt", initial: merge, want: merge.brief()},
		{name: "the merge is replaced by the Falla of the previous Attempt", initial: merge, previous: previous, want: previous.brief()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, failureBrief(tt.initial, tt.previous))
		})
	}
}

func TestFault_TheCauseOfAFailedAttemptIsItsType(t *testing.T) {
	t.Parallel()
	for kind, cause := range map[faultKind]FailureCause{
		faultGate: CauseGate, faultConflict: CauseConflict, faultSchema: CauseSchema,
		faultSideEffect: CauseSideEffect, faultTimeout: CauseTimeout, faultRuntime: CauseRuntime,
	} {
		require.Equal(t, cause, fault{kind: kind}.cause())
	}
	require.Empty(t, fault{kind: faultFindings, origin: originReview}.cause(), "a Falla findings is never the cause of a failed Attempt")
	require.Equal(t, "factory-gate", fault{kind: faultGate, gate: testGate}.target())
	require.Empty(t, fault{kind: faultTimeout}.target())
}
