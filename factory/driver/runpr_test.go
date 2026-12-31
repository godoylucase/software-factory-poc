package driver

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// prWriter is a done Report of the PR Writer for the tests of the body.
var prWriter = prWriterReport{
	Status:      "done",
	Title:       "feat: agrega feature",
	Summary:     "Agrega **feature.go**.",
	Evidence:    "- `feature_test.go` cubre el caso nuevo.",
	MergeDanger: "Run devuelve un error nuevo.",
}

// requireCloses checks that body closes exactly want, and nothing among
// notWant.
func requireCloses(t *testing.T, body string, want, notWant []int) {
	t.Helper()
	for _, c := range want {
		require.Contains(t, body, fmt.Sprintf("Closes #%d\n", c), body)
	}
	for _, c := range notWant {
		require.NotContains(t, body, fmt.Sprintf("Closes #%d\n", c), body)
	}
	require.Equal(t, len(want), strings.Count(body, "Closes #"), body)
}

func TestRunPR_DraftBody(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		state      prState
		intro      string
		closes     []int
		notCloses  []int
		questions  []int
		noQuestion []int
	}{
		{
			name:   "a Direct Run with the issue implemented closes the issue",
			state:  prState{direct: true, issue: 42, tickets: []int{42}, done: []int{42}},
			intro:  "PR del **Direct Run** del issue #42",
			closes: []int{42},
		},
		{
			name:      "a Breakdown without tickets done closes nothing",
			state:     prState{issue: 42, tickets: []int{101, 102}},
			intro:     "PR del **Run** con **Breakdown** del issue #42",
			notCloses: []int{42, 101, 102},
		},
		{
			name:      "a Breakdown with some tickets done closes each of them and not the issue",
			state:     prState{issue: 42, tickets: []int{101, 102, 103}, done: []int{101, 103}},
			intro:     "PR del **Run** con **Breakdown** del issue #42",
			closes:    []int{101, 103},
			notCloses: []int{42, 102},
		},
		{
			name:   "a Breakdown with every ticket done closes each of them and the issue",
			state:  prState{issue: 42, tickets: []int{101, 102}, done: []int{101, 102}},
			intro:  "PR del **Run** con **Breakdown** del issue #42",
			closes: []int{101, 102, 42},
		},
		{
			name:       "the open questions list only the tickets in needs-info not done",
			state:      prState{issue: 42, tickets: []int{101, 102, 103}, done: []int{101}, needsInfo: []int{101, 102}},
			intro:      "PR del **Run** con **Breakdown** del issue #42",
			closes:     []int{101},
			notCloses:  []int{42, 102, 103},
			questions:  []int{102},
			noQuestion: []int{101, 103},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			body := draftBody(tt.state)
			require.True(t, strings.HasPrefix(body, tt.intro), body)
			requireCloses(t, body, tt.closes, tt.notCloses)
			if len(tt.questions) == 0 {
				require.NotContains(t, body, "Preguntas abiertas", body)
				return
			}
			_, section, ok := strings.Cut(body, "## Preguntas abiertas\n\n")
			require.True(t, ok, body)
			for _, q := range tt.questions {
				require.Contains(t, section, fmt.Sprintf("- #%d\n", q))
			}
			for _, q := range tt.noQuestion {
				require.NotContains(t, section, fmt.Sprintf("#%d", q))
			}
		})
	}
}

func TestRunPR_FinalBody(t *testing.T) {
	t.Parallel()
	repeated := prWriterReport{
		Status:      "done",
		Title:       "feat: agrega feature",
		Summary:     "## Summary\n\nAgrega **feature.go**.\n\n### Detalle\n\nUn subtítulo propio.",
		Evidence:    "## Evidence\n\n- `feature_test.go` cubre el caso nuevo.",
		MergeDanger: "## Merge Danger\n\nRun devuelve un error nuevo.",
	}
	red := &gateFailure{target: gateTarget, err: errors.New("exit status 2")}
	tests := []struct {
		name      string
		state     prState
		writer    prWriterReport
		gate      *gateFailure
		contains  []string
		absent    []string
		closes    []int
		notCloses []int
	}{
		{
			name:   "each heading once even if the PR Writer repeats it",
			state:  prState{direct: true, issue: 42, tickets: []int{42}, done: []int{42}},
			writer: repeated,
			contains: []string{
				"## Summary\n\nAgrega **feature.go**.\n\n### Detalle\n\nUn subtítulo propio.",
				"## Evidence\n\n- `feature_test.go` cubre el caso nuevo.",
				"## Merge Danger\n\nRun devuelve un error nuevo.",
			},
			closes: []int{42},
		},
		{
			name:     "the Evidence names factory-gate green",
			state:    prState{direct: true, issue: 42, tickets: []int{42}, done: []int{42}},
			writer:   prWriter,
			contains: []string{"El **Gate** final del **Driver** quedó en verde: `make factory-gate`."},
			absent:   []string{"`make check`"},
			closes:   []int{42},
		},
		{
			name:     "with the final Gate red the body does not claim it is green",
			state:    prState{direct: true, issue: 42, tickets: []int{42}, done: []int{42}},
			writer:   prWriter,
			gate:     red,
			contains: []string{"El **Gate** final del **Driver** está en rojo: falló `make factory-gate`."},
			absent:   []string{"verde"},
			closes:   []int{42},
		},
		{
			name:     "a Breakdown closes every ticket and the issue",
			state:    prState{issue: 42, tickets: []int{101, 102}, done: []int{101, 102}},
			writer:   prWriter,
			contains: []string{"## Summary\n\nAgrega **feature.go**."},
			closes:   []int{101, 102, 42},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			body := finalBody(tt.state, tt.writer, tt.gate)
			for _, heading := range []string{"## Summary", "## Evidence", "## Merge Danger"} {
				require.Equal(t, 1, strings.Count(body, heading), "%s once in\n%s", heading, body)
			}
			summary := strings.Index(body, "## Summary")
			evidence := strings.Index(body, "## Evidence")
			danger := strings.Index(body, "## Merge Danger")
			require.Less(t, summary, evidence, body)
			require.Less(t, evidence, danger, body)
			for _, s := range tt.contains {
				require.Contains(t, body, s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, body, s)
			}
			require.Contains(t, body[evidence:danger], "`make factory-gate`", "the Evidence names the final Gate")
			requireCloses(t, body[danger:], tt.closes, tt.notCloses)
		})
	}
}

// wantDecisionsHeading heads the section of the Autonomous Decisions in the
// body of the pull request.
const wantDecisionsHeading = "## Decisiones tomadas sin preguntar" //nolint:misspell // «Decisiones» es español, como el cuerpo del PR

// decisionsOf returns the section of the Autonomous Decisions of body, which
// goes right after the Summary and before the Evidence.
func decisionsOf(t *testing.T, body string) string {
	t.Helper()
	summary := strings.Index(body, "## Summary")
	decisions := strings.Index(body, wantDecisionsHeading)
	evidence := strings.Index(body, "## Evidence")
	require.GreaterOrEqual(t, summary, 0, body)
	require.Less(t, summary, decisions, "after the Summary:\n%s", body)
	require.Less(t, decisions, evidence, "before the Evidence:\n%s", body)
	require.Equal(t, 1, strings.Count(body, wantDecisionsHeading), body)
	return body[decisions:evidence]
}

func TestRunPR_TheDecisionsGoRightAfterTheSummary(t *testing.T) {
	t.Parallel()
	direct := prState{direct: true, issue: 42, tickets: []int{42}, done: []int{42}}
	implemented := RecordedDecision{Ticket: 101, Origin: StageImplementation, AutonomousDecision: AutonomousDecision{
		Decision: `qué devuelve "Run": ¿error?`, Chosen: "un error --> ErrNoIssue", Discarded: "cero", Reason: "el spec dice: frena",
	}}
	integrated := RecordedDecision{Ticket: 102, Origin: StageIntegration, AutonomousDecision: AutonomousDecision{
		Decision: "el orden", Chosen: "el de a", Discarded: "el de b", Reason: "a es más viejo",
	}}
	corrected := RecordedDecision{Ticket: 42, Origin: StageReview, AutonomousDecision: AutonomousDecision{
		Decision: "el log", Chosen: "slog", Discarded: "log", Reason: "es el estándar",
	}}
	tests := []struct {
		name     string
		state    func(prState) prState
		contains []string
		absent   []string
	}{
		{
			name:     "without decisions it says Ninguna",
			state:    func(s prState) prState { return s },
			contains: []string{wantDecisionsHeading + "\n\nNinguna.\n"},
			absent:   []string{"Driver** anterior", "Reviewer"},
		},
		{
			name: "with commits of a previous Driver it says so instead of Ninguna",
			state: func(s prState) prState {
				s.decisions.Unrecorded = true
				return s
			},
			contains: []string{"**Driver** anterior"},
			absent:   []string{"Ninguna"},
		},
		{
			name: "the decisions of the implementation and the integration, with their ticket, verbatim",
			state: func(s prState) prState {
				s.decisions.Decisions = []RecordedDecision{implemented, integrated}
				return s
			},
			contains: []string{
				"### En la implementación y la integración",
				"- **#101**, en la implementación: qué devuelve \"Run\": ¿error?\n" +
					"  - Elegido: un error --> ErrNoIssue\n  - Descartado: cero\n  - Por qué: el spec dice: frena\n",
				"- **#102**, en la integración: el orden\n",
				"### Al corregir el review\n\nNinguna.",
			},
			absent: []string{"no lo vio ningún"},
		},
		{
			name: "the decisions of the correction apart, which no Reviewer saw",
			state: func(s prState) prState {
				s.decisions.Decisions = []RecordedDecision{implemented, corrected}
				return s
			},
			contains: []string{
				"### Al corregir el review\n\nEsto no lo vio ningún **Reviewer**",
				"- **#42**: el log\n  - Elegido: slog\n",
			},
		},
		{
			name: "only decisions of the correction",
			state: func(s prState) prState {
				s.decisions.Decisions = []RecordedDecision{corrected}
				return s
			},
			contains: []string{"### En la implementación y la integración\n\nNinguna.", "- **#42**: el log"},
		},
		{
			name: "decisions and commits of a previous Driver",
			state: func(s prState) prState {
				s.decisions = DecisionLog{Decisions: []RecordedDecision{implemented}, Unrecorded: true}
				return s
			},
			contains: []string{"**Driver** anterior", "- **#101**, en la implementación"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			section := decisionsOf(t, finalBody(tt.state(direct), prWriter, nil))
			for _, s := range tt.contains {
				require.Contains(t, section, s)
			}
			for _, s := range tt.absent {
				require.NotContains(t, section, s)
			}
		})
	}
}

func TestRunPR_TheCorrectionComesAfterTheImplementation(t *testing.T) {
	t.Parallel()
	state := prState{direct: true, issue: 42, tickets: []int{42}, done: []int{42}, decisions: DecisionLog{Decisions: []RecordedDecision{
		{Ticket: 42, Origin: StageReview, AutonomousDecision: AutonomousDecision{Decision: "corrigió", Chosen: "x", Discarded: "y", Reason: "z"}},
		{Ticket: 42, Origin: StageImplementation, AutonomousDecision: AutonomousDecision{Decision: "implementó", Chosen: "x", Discarded: "y", Reason: "z"}},
	}}}

	section := decisionsOf(t, finalBody(state, prWriter, nil))

	implementation := strings.Index(section, "### En la implementación y la integración")
	implemented := strings.Index(section, "implementó")
	correction := strings.Index(section, "### Al corregir el review")
	corrected := strings.Index(section, "corrigió")
	require.Less(t, implementation, implemented, section)
	require.Less(t, implemented, correction, section)
	require.Less(t, correction, corrected, section)
}
