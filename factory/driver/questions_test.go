package driver_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// threeQuestions is an open_question Report with one question for each
// reason to ask: a doubt, a rule of «Preguntar siempre» and a contradiction.
const threeQuestions = `{
  "status": "open_question", "summary": "Faltan datos.", "behavior_changes": [], "autonomous_decisions": [],
  "open_questions": [
    {"question": "¿Qué devuelve Run sin issue?", "context": "El spec no lo dice.", "recommendation": "Un error que nombre el issue.", "reason": "doubt"},
    {"question": "¿Sumo una dependencia?", "context": "", "recommendation": "No: alcanza la stdlib.", "reason": "ask_always"},
    {"question": "¿Cuál de los dos tickets vale?", "context": "Se contradicen.", "recommendation": "El del ticket #2, aunque ninguno me convence.", "reason": "contradiction"}
  ]
}`

// threeQuestionsAsked is how the Run Summary records the questions of
// threeQuestions.
var threeQuestionsAsked = []driver.RunQuestion{
	{Question: "¿Qué devuelve Run sin issue?", Recommendation: "Un error que nombre el issue.", Reason: "doubt"},
	{Question: "¿Sumo una dependencia?", Recommendation: "No: alcanza la stdlib.", Reason: "ask_always"},
	{Question: "¿Cuál de los dos tickets vale?", Recommendation: "El del ticket #2, aunque ninguno me convence.", Reason: "contradiction"},
}

func TestQuestions_TheCommentAndTheRunSummaryCarryTheRecommendationAndTheReason(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		tickets string
		// asked is the issue where the questions go.
		asked int
	}{
		"Direct Run":            {asked: issueNumber},
		"ticket of a Breakdown": {tickets: ticketsJSON(ticket("a")), asked: 101},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			if tt.tickets != "" {
				writeTickets(t, env, tt.tickets)
			}
			env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: threeQuestions})

			require.Error(t, driver.Run(t.Context(), env.opts))

			var comment string
			for _, c := range env.github.commentsOf(tt.asked) {
				if strings.HasPrefix(c, questionMarker) {
					comment = c
				}
			}
			requireInOrder(t, comment,
				"¿Qué devuelve Run sin issue?", "El spec no lo dice.", "Recomendación: Un error que nombre el issue.", "Por qué pregunta: duda.",
				"¿Sumo una dependencia?", "Recomendación: No: alcanza la stdlib.", "Por qué pregunta: «Preguntar siempre».",
				"¿Cuál de los dos tickets vale?", "Recomendación: El del ticket #2, aunque ninguno me convence.", "Por qué pregunta: contradicción.")

			require.Equal(t, []driver.RunQuestions{{Ticket: tt.asked, Questions: threeQuestionsAsked}}, summaryOf(t, env).Questions)
			requireInOrder(t, runSummaries(env)[0], "### Preguntas abiertas",
				"**¿Qué devuelve Run sin issue?** Recomienda: Un error que nombre el issue. Pregunta por: duda.",
				"**¿Sumo una dependencia?** Recomienda: No: alcanza la stdlib. Pregunta por: «Preguntar siempre».",
				"**¿Cuál de los dos tickets vale?** Recomienda: El del ticket #2, aunque ninguno me convence. Pregunta por: contradicción.")
		})
	}
}

func TestQuestions_AQuestionWithoutItsRecommendationOrItsReasonFailsBySchema(t *testing.T) {
	t.Parallel()
	tests := map[string]string{
		"without recommendation":    `{"question": "¿Qué?", "context": "", "reason": "doubt"}`,
		"with recommendation empty": `{"question": "¿Qué?", "context": "", "recommendation": "", "reason": "doubt"}`,
		"without reason":            `{"question": "¿Qué?", "context": "", "recommendation": "Esto."}`,
		"with another reason":       `{"question": "¿Qué?", "context": "", "recommendation": "Esto.", "reason": "porque sí"}`,
	}
	for name, q := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			bad := `{"status": "open_question", "summary": "Falta un dato.", "behavior_changes": [], "autonomous_decisions": [], ` +
				`"open_questions": [` + q + `]}`
			env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: bad}, fakeAttempt{report: doneReport})

			require.NoError(t, driver.Run(t.Context(), env.opts))

			invs := env.runtime.received(driver.RoleImplementer)
			require.Len(t, invs, 2)
			require.Contains(t, section(t, invs[1].Brief, "Falla"), "`schema`")
			first := summaryOf(t, env).Attempts[0]
			require.Equal(t, driver.OutcomeFailed, first.Outcome)
			require.Equal(t, driver.CauseSchema, first.Cause)
			for _, c := range env.github.comments() {
				require.False(t, strings.HasPrefix(c, questionMarker), "asks nothing")
			}
		})
	}
}
