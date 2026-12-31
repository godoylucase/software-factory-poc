package driver_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// outcome is an entry of the findings of a Report of the correction: what the
// Implementer did with a Finding, by its number in the Brief.
type outcome struct {
	Finding int    `json:"finding"`
	Action  string `json:"action"`
	Kind    string `json:"kind"`
}

// corrected is the entry of Finding n, corrected with action.
func corrected(n int, action string) outcome {
	return outcome{Finding: n, Action: action, Kind: "correction"}
}

// decided is the entry of Finding n, settled with an Autonomous Decision
// that action tells.
func decided(n int, action string) outcome {
	return outcome{Finding: n, Action: action, Kind: "autonomous_decision"}
}

// bothCorrected are the entries of the two Findings of findingsReport,
// corrected, as fixReport has them.
var bothCorrected = []outcome{corrected(1, "Agrega el comentario del paquete."), corrected(2, "Agrega el test del reintento.")}

// correctedComment is the comment of the Findings of findingsReport in the
// Resume 0, corrected in commit as fixReport says.
func correctedComment(commit string) string {
	return findingsMarkerOf("0") + "\n## Findings del Reviewer\n\nEstado: corregidos en " + commit + ".\n\n" +
		findingsListWith("Agrega el comentario del paquete. (corrección)", "Agrega el test del reintento. (corrección)")
}

// fixedWith is a done Report of the correction with outcomes and decisions.
func fixedWith(t *testing.T, outcomes []outcome, decisions ...decision) string {
	t.Helper()
	if decisions == nil {
		decisions = []decision{}
	}
	raw, err := json.Marshal(map[string]any{
		"status": "done", "summary": "Corrige los Findings.", "behavior_changes": []any{},
		"autonomous_decisions": decisions, "open_questions": []any{}, "findings": outcomes,
	})
	require.NoError(t, err)
	return string(raw)
}

// findingsListWith is findingsList with what was done with each Finding: the
// one of Standards is the first in the Brief, the one of Spec the second.
func findingsListWith(standards, spec string) string {
	return "### Standards\n\n" +
		"1. `feature.go:1`: Falta el comentario del paquete.\n   Sugerencia: Agregá un comentario de paquete.\n" +
		"   Qué se hizo: " + standards + "\n\n" +
		"### Spec\n\n" +
		"2. `feature_test.go`: El reintento no tiene un test que falle si falta.\n   Sugerencia: Agregá un test del reintento.\n" +
		"   Qué se hizo: " + spec + "\n"
}

func TestFindingsOutcomes_TheCommentSaysWhatWasDoneWithEachFinding(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	pending := decisionNamed("pendiente")
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixedWith(t,
		[]outcome{decided(1, "Queda pendiente: pide editar `.claude/`."), corrected(2, "Agrega el test del reintento.")}, pending)})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	pr := runPullRequest(t, env)
	require.False(t, pr.Draft, "a pending Finding does not stop the Run")
	commit := strings.TrimSpace(runGit(t, env.repo.remote, "rev-parse", "--short", runBranch))
	want := findingsMarkerOf("0") + "\n## Findings del Reviewer\n\nEstado: corregidos en " + commit + ".\n\n" +
		findingsListWith("Queda pendiente: pide editar `.claude/`. (**Autonomous Decision**)", "Agrega el test del reintento. (corrección)")
	require.Equal(t, []string{want}, visibleComments(t, env.github.pullRequestComments(pr.Number)),
		"each entry next to its Finding, instead of the general summary")
	require.Contains(t, prDecisions(t, env), pending.Decision, "the pending Finding is in sight on the pull request")
}

func TestFindingsOutcomes_AResumeSaysWhatWasDoneWithTheRetakenFindings(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	stopInTheCorrection(t, env, fakeAttempt{report: findingsReport})
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixedWith(t,
		[]outcome{corrected(2, "Agrega el test."), corrected(1, "Agrega el comentario.")})})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, rt.received(driver.RoleReviewer), "the Resume retakes the published Findings")
	comments := env.github.pullRequestComments(runPullRequest(t, env).Number)
	require.Len(t, comments, 1)
	require.True(t, strings.HasSuffix(visible(t, comments[0]), findingsListWith("Agrega el comentario. (corrección)", "Agrega el test. (corrección)")),
		comments[0])
}

func TestFindingsOutcomes_AReportThatDoesNotAccountForEveryFindingFailsBySchema(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		outcomes  []outcome
		decisions []decision
		wantErr   string
	}{
		{name: "without the list", wantErr: "falta el Finding 1"},
		{name: "a missing Finding", outcomes: []outcome{corrected(1, "Uno.")}, wantErr: "falta el Finding 2"},
		{
			name:     "a repeated Finding",
			outcomes: []outcome{corrected(1, "Uno."), corrected(2, "Dos."), corrected(1, "Otra vez.")},
			wantErr:  "repite el Finding 1",
		},
		{
			name:     "a Finding that does not exist",
			outcomes: []outcome{corrected(1, "Uno."), corrected(2, "Dos."), corrected(3, "Tres.")},
			wantErr:  "nombra el Finding 3, que no existe",
		},
		{
			name:     "a decision without decisions",
			outcomes: []outcome{corrected(1, "Uno."), decided(2, "Lo decidí.")},
			wantErr:  "el Finding 2 dice que fue una Autonomous Decision y `autonomous_decisions` está vacía",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			bad := fixedWith(t, tt.outcomes, tt.decisions...)
			if tt.outcomes == nil {
				bad = doneWith(t, "Corrige los Findings.")
			}
			env.runtime.script(driver.RoleImplementer, implementationDone,
				fakeAttempt{edits: fixEdits, report: bad}, fakeAttempt{edits: fixEdits, report: fixReport})
			env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

			require.NoError(t, driver.Run(t.Context(), env.opts))

			require.Contains(t, summaryOf(t, env).Attempts, failedReview("implementer", 1, "schema"))
			retry := correctionBriefs(env.runtime, 1)[1]
			failure := section(t, retry, "Falla")
			require.Contains(t, failure, "Falla `schema` del Attempt 1")
			require.Contains(t, failure, tt.wantErr)
			require.Contains(t, failure, "Falla `findings`", "the retry still gets the Findings")
		})
	}
}

func TestFindingsOutcomes_AResumeFailsBySchemaWhenItDoesNotAccountForEveryRetakenFinding(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	stopInTheCorrection(t, env, fakeAttempt{report: findingsReport})
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer,
		fakeAttempt{edits: fixEdits, report: fixedWith(t, []outcome{corrected(1, "Uno.")})},
		fakeAttempt{edits: fixEdits, report: fixReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Empty(t, rt.received(driver.RoleReviewer), "the Resume retakes the published Findings")
	failed := failedReview("implementer", 1, "schema")
	failed.Resume = 1
	require.Contains(t, summaryOf(t, env).Attempts, failed)
	briefs := correctionBriefs(rt, 0)
	require.Len(t, briefs, 2)
	require.Contains(t, section(t, briefs[1], "Falla"), "falta el Finding 2")
}

func TestFindingsOutcomes_TheBriefOfTheCorrectionNamesTheProtectedDirsOfTheRuntime(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.protected = []string{".claude/", ".git/"}
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	briefs := correctionBriefs(env.runtime, 1)
	require.Len(t, briefs, 1)
	require.Contains(t, section(t, briefs[0], "Falla"),
		"Carpetas protegidas del runtime, que un **Run** no puede editar: `.claude/`, `.git/`.")
	role := section(t, briefs[0], "Role")
	require.Contains(t, role, "pide editar una carpeta protegida del runtime, o el `AUTONOMY.md` de la raíz")
	require.Contains(t, role, "registrá una **Autonomous Decision** que diga qué quedó pendiente")
	require.NotContains(t, section(t, env.runtime.received(driver.RoleImplementer)[0].Brief, "Falla"), "Carpetas protegidas",
		"only the correction names them")
}
