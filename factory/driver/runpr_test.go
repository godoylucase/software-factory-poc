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
