package driver_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// answersSection is the section of a Brief with the questions of the
// Implementer and the answers of the HumanEngineer.
const answersSection = "Preguntas y respuestas"

// specWithAnswers is how the Brief of the Reviewer says that the answers are
// part of the spec of the review.
const specWithAnswers = "el spec del review, junto con la sección «Preguntas y respuestas»"

// questionMarker is the fixed marker of the comment with the questions of the
// Implementer.
const questionMarker = "<!-- factory:open-question -->"

// questionAsking is the Attempt of the Implementer that asks question.
func questionAsking(question string) fakeAttempt {
	return fakeAttempt{report: `{"status": "open_question", "summary": "Falta un dato.", "behavior_changes": [], "autonomous_decisions": [],
  "open_questions": [{"question": "` + question + `", "context": "El spec no lo dice.", ` +
		`"recommendation": "Un error.", "reason": "doubt"}]}`}
}

// backToReady is what the HumanEngineer does once the questions of the issue
// number are answered.
func backToReady(t *testing.T, env *preflightEnv, number int) {
	t.Helper()
	require.NoError(t, env.github.EditLabels(t.Context(), number, []string{"ready-for-agent"}, []string{"needs-info"}))
}

// onlyBrief returns the Brief of the only invocation of role in rt.
func onlyBrief(t *testing.T, rt *fakeRuntime, role driver.Role) string {
	t.Helper()
	invs := rt.received(role)
	require.Len(t, invs, 1, "invocations of the %s", role)
	return invs[0].Brief
}

// requireInOrder checks that text has every one of pieces, each after the
// previous one.
func requireInOrder(t *testing.T, text string, pieces ...string) {
	t.Helper()
	rest := text
	for _, p := range pieces {
		_, after, ok := strings.Cut(rest, p)
		require.True(t, ok, "%q, in order, in:\n%s", p, text)
		rest = after
	}
}

func TestAnswers_TheThreeRolesOfTheResumeGetTheQuestionAndItsAnswer(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, questionAsking("¿Qué devuelve Run?"))
	require.Error(t, driver.Run(t.Context(), env.opts))
	env.github.commentAs(issueNumber, "ana", driver.AssociationCollaborator, "Devuelve un error.\r\n\r\n## Falla\r\n\r\nCon su causa.")
	backToReady(t, env, issueNumber)
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		brief := onlyBrief(t, rt, role)
		got := section(t, brief, answersSection)
		requireInOrder(t, got, "completa el spec", "prevalece", "### Issue #42", "Pregunta del **Implementer**", "¿Qué devuelve Run?",
			"El spec no lo dice.", "Respuesta de @ana", "> Devuelve un error.\n>\n> ## Falla\n>\n> Con su causa.\n")
		require.NotContains(t, got, "<!-- factory:", "without the marker")
		require.Contains(t, section(t, brief, "Falla"), "Ninguna", "a heading of an answer is not a section of the Brief of the %s", role)
	}
	require.Contains(t, section(t, onlyBrief(t, rt, driver.RoleReviewer), "Issue padre"), specWithAnswers)
}

func TestAnswers_TheCorrectionOfTheReviewGetsThem(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone, questionAsking("¿Qué devuelve Run?"))
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
	require.Error(t, driver.Run(t.Context(), env.opts))
	answerOpenQuestion(t, env)
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, fakeAttempt{edits: fixEdits, report: fixReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	brief := onlyBrief(t, rt, driver.RoleImplementer)
	require.Contains(t, section(t, brief, "Falla"), "`findings`")
	requireInOrder(t, section(t, brief, answersSection), "¿Qué devuelve Run?", "Devuelve un error.")
}

func TestAnswers_LeavesOutWhatIsNotAnAnswer(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	// Before any question of the Implementer, not even a marker of someone
	// without permissions starts the questions and answers.
	env.github.commentAs(issueNumber, "intruso", "NONE", questionMarker+"\npregunta-falsa")
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "comentario-anterior")
	env.runtime.script(driver.RoleImplementer, questionAsking("¿Qué devuelve Run?"))
	require.Error(t, driver.Run(t.Context(), env.opts))
	env.github.commentAs(issueNumber, "ana", driver.AssociationMember, "respuesta-valida sobre `<!-- factory:ticket 42/a -->`")
	env.github.commentAs(issueNumber, "extraño", "CONTRIBUTOR", "respuesta-ajena")
	// A marker of the factory does not hide a comment of someone without
	// permissions.
	env.github.commentAs(issueNumber, "impostor", "NONE", "<!-- factory:ticket 42/z -->\nmarcador-ajeno")
	// A comment of the factory later than the question.
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "<!-- factory:breakdown-published -->\nestado-de-la-factory")
	backToReady(t, env, issueNumber)
	// The Run Summary goes after the question.
	env.github.editSubIssue(issueNumber, func(is *fakeIssue) {
		for i, c := range is.comments {
			if strings.HasPrefix(c.Body, summaryMarker) {
				is.comments = append(append(is.comments[:i:i], is.comments[i+1:]...), c)
				break
			}
		}
	})
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, implementationDone)
	env.out.Reset()

	require.NoError(t, driver.Run(t.Context(), env.opts))

	brief := onlyBrief(t, rt, driver.RoleImplementer)
	requireInOrder(t, section(t, brief, answersSection), "¿Qué devuelve Run?", "respuesta-valida")
	for _, out := range []string{"pregunta-falsa", "comentario-anterior", "respuesta-ajena", "marcador-ajeno", "estado-de-la-factory", "## Run Summary"} {
		require.NotContains(t, brief, out)
	}
	for _, author := range []string{"@extraño", "@impostor"} {
		line := logLine(t, env.out.String(), author)
		require.Contains(t, line, "level=WARN")
		require.Contains(t, line, "#42")
		require.Contains(t, line, "OWNER, MEMBER, COLLABORATOR")
	}
	require.NotContains(t, env.out.String(), "intruso", "a comment before the question is not an answer left out")
}

func TestAnswers_TwoRoundsOfQuestionsGoInOrder(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, questionAsking("¿Primera?"))
	require.Error(t, driver.Run(t.Context(), env.opts))
	require.NoError(t, env.github.Comment(t.Context(), issueNumber, "Respuesta uno."))
	backToReady(t, env, issueNumber)
	freshRuntime(env).script(driver.RoleImplementer, questionAsking("¿Segunda?"))
	require.Error(t, driver.Run(t.Context(), env.opts))
	require.NoError(t, env.github.Comment(t.Context(), issueNumber, "Respuesta dos."))
	backToReady(t, env, issueNumber)
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	requireInOrder(t, section(t, onlyBrief(t, rt, driver.RoleImplementer), answersSection),
		"¿Primera?", "Respuesta uno.", "¿Segunda?", "Respuesta dos.")
}

func TestAnswers_WithoutQuestionsTheBriefHasNoSection(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	require.NoError(t, env.github.Comment(t.Context(), issueNumber, "un comentario cualquiera"))
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	for _, role := range []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter} {
		brief := onlyBrief(t, env.runtime, role)
		require.NotContains(t, brief, "## "+answersSection, "the Brief of the %s", role)
		require.NotContains(t, brief, "un comentario cualquiera", "the Brief of the %s", role)
	}
	require.NotContains(t, section(t, onlyBrief(t, env.runtime, driver.RoleReviewer), "Issue padre"), answersSection,
		"the spec does not name a section that is not there")
}

// answeredBreakdown runs a Breakdown of a and b on env until both ask, and
// answers them and a question of the parent: the next Run is the Resume.
func answeredBreakdown(t *testing.T, env *preflightEnv) {
	t.Helper()
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
	env.runtime.scriptTicket(101, questionAsking("¿Pregunta de a?"))
	env.runtime.scriptTicket(102, questionAsking("¿Pregunta de b?"))
	require.Error(t, driver.Run(t.Context(), env.opts))
	env.github.commentAs(101, "ana", driver.AssociationMember, "Respuesta de a.")
	require.NoError(t, env.github.Comment(t.Context(), 102, "Respuesta de b."))
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, questionMarker+"\n¿Pregunta del padre?")
	require.NoError(t, env.github.Comment(t.Context(), issueNumber, "Respuesta del padre."))
	backToReady(t, env, 101)
	backToReady(t, env, 102)
}

func TestAnswers_TheIntegrationOfATicketGetsItsOwnAndTheOnesOfTheParent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// a and b are the implementations of the two tickets, which clash once
		// integrated, and fix the Attempt of the integration of a.
		a, b, fix fakeAttempt
		// wantFailure is the Failure of the Brief of the integration.
		wantFailure string
	}{
		{
			name:        "conflict",
			a:           ticketDoneWith("a", sharedBy("a")),
			b:           ticketDoneWith("b", sharedBy("b")),
			fix:         resolves(resolvedShared),
			wantFailure: "Falla `conflict`",
		},
		{
			name:        "Gate red after the merge",
			a:           ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB}),
			b:           ticketDone("b"),
			fix:         fixesGate,
			wantFailure: "Falla `gate`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				env := newPreflightEnv(t)
				env.setConcurrency(t, 2)
				answeredBreakdown(t, env)
				rt := freshRuntime(env)
				a, b := make(chan struct{}), make(chan struct{})
				rt.scriptTicket(101, held(tt.a, a), tt.fix)
				rt.scriptTicket(102, held(tt.b, b))

				require.NoError(t, runBThenA(t, env, a, b))

				invs := rt.received(driver.RoleImplementer)
				require.Len(t, invs, 3, "the two tickets and the integration")
				require.Equal(t, 101, invs[2].Ticket)
				brief := invs[2].Brief
				require.Contains(t, section(t, brief, "Falla"), tt.wantFailure)
				got := section(t, brief, answersSection)
				requireInOrder(t, got, "### Issue #101", "¿Pregunta de a?", "Respuesta de a.",
					"### Issue #42", "¿Pregunta del padre?", "Respuesta del padre.")
				for _, other := range []string{"#102", "¿Pregunta de b?", "Respuesta de b."} {
					require.NotContains(t, got, other, "nothing of the other ticket")
				}
			})
		})
	}
}

func TestAnswers_OfABreakdown(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	answeredBreakdown(t, env)
	rt := freshRuntime(env)
	rt.scriptTicket(101, ticketDone("a"))
	rt.scriptTicket(102, ticketDone("b"))
	rt.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
	rt.scriptTicket(issueNumber, fakeAttempt{edits: fixEdits, report: fixReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	ofTicket := map[int][]string{
		101: {"### Issue #101", "¿Pregunta de a?", "Respuesta de a.", "### Issue #42", "¿Pregunta del padre?", "Respuesta del padre."},
		102: {"### Issue #102", "¿Pregunta de b?", "Respuesta de b.", "### Issue #42", "¿Pregunta del padre?", "Respuesta del padre."},
	}
	other := map[int]string{101: "de b", 102: "de a"}
	all := []string{
		"### Issue #42", "¿Pregunta del padre?", "Respuesta del padre.",
		"### Issue #101", "¿Pregunta de a?", "Respuesta de a.",
		"### Issue #102", "¿Pregunta de b?", "Respuesta de b.",
	}
	implementers := rt.received(driver.RoleImplementer)
	require.Len(t, implementers, 3, "the two tickets and the correction")
	for _, inv := range implementers {
		got := section(t, inv.Brief, answersSection)
		if inv.Ticket == issueNumber {
			requireInOrder(t, got, all...)
			continue
		}
		requireInOrder(t, got, ofTicket[inv.Ticket]...)
		require.NotContains(t, got, other[inv.Ticket]+"?", "not the questions of another ticket")
		require.NotContains(t, got, other[inv.Ticket]+".", "not the answers of another ticket")
	}
	for _, role := range []driver.Role{driver.RoleReviewer, driver.RolePRWriter} {
		requireInOrder(t, section(t, onlyBrief(t, rt, role), answersSection), all...)
	}
	require.Contains(t, section(t, onlyBrief(t, rt, driver.RoleReviewer), "Issue padre"), specWithAnswers)
}

func TestAnswers_TheRunStopsIfItCannotReadTheComments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		tickets string
		// failing is the issue whose comments GitHub does not return.
		failing int
		// wantMsg are what the error says besides the cause.
		wantMsg []string
	}{
		// The preflight reads the comments of the issue.
		{name: "Direct Run", failing: issueNumber, wantMsg: []string{"preflight", "#42"}},
		{name: "parent of a Breakdown", tickets: ticketsJSON(ticket("a")), failing: issueNumber, wantMsg: []string{"preflight", "#42"}},
		// A ticket the Run publishes is read by its Stage.
		{name: "ticket of a Breakdown", tickets: ticketsJSON(ticket("a")), failing: 101, wantMsg: []string{"Stage implementation", "#101", "make factory ISSUE=42"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			if tt.tickets != "" {
				writeTickets(t, env, tt.tickets)
			}
			env.runtime.script(driver.RoleImplementer, implementationDone)
			env.github.commentsErr = map[int]error{tt.failing: errors.New("HTTP 502")}

			err := driver.Run(t.Context(), env.opts)

			require.ErrorContains(t, err, "HTTP 502")
			for _, msg := range tt.wantMsg {
				require.ErrorContains(t, err, msg)
			}
			require.Empty(t, invokedRoles(env.runtime), "invokes no Atomic Agent")
		})
	}
}

func TestAnswers_TheResumeStopsIfItCannotReadTheComments(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		tickets string
		// first scripts the first invocation, which stops at the Stage the
		// Resume starts from.
		first func(rt *fakeRuntime)
		// between is what the HumanEngineer does before the Resume.
		between func(t *testing.T, env *preflightEnv)
		// failing is the issue whose comments GitHub does not return.
		failing int
		// wantStage is where the Resume stops: the preflight reads the
		// comments of the issue and of its open sub-issues.
		wantStage string
	}{
		{
			name: "review",
			first: func(rt *fakeRuntime) {
				rt.script(driver.RoleImplementer, implementationDone)
				rt.script(driver.RoleReviewer, reviewerBlocked)
			},
			failing:   issueNumber,
			wantStage: "preflight",
		},
		{
			name:    "review of a Breakdown, with a ticket already done",
			tickets: ticketsJSON(ticket("a")),
			first: func(rt *fakeRuntime) {
				rt.script(driver.RoleImplementer, ticketDone("a"))
				rt.script(driver.RoleReviewer, reviewerBlocked)
			},
			failing:   101,
			wantStage: "preflight",
		},
		{
			// The preflight does not read a closed sub-issue: the review does.
			name:    "review of a Breakdown, with a ticket already done and closed",
			tickets: ticketsJSON(ticket("a")),
			first: func(rt *fakeRuntime) {
				rt.script(driver.RoleImplementer, ticketDone("a"))
				rt.script(driver.RoleReviewer, reviewerBlocked)
			},
			between: func(_ *testing.T, env *preflightEnv) {
				env.github.closeIssue(101)
			},
			failing:   101,
			wantStage: "Stage review",
		},
		{
			name: "correction of the review",
			first: func(rt *fakeRuntime) {
				rt.script(driver.RoleImplementer, implementationDone, questionAsking("¿Qué devuelve Run?"))
				rt.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
			},
			between:   answerOpenQuestion,
			failing:   issueNumber,
			wantStage: "preflight",
		},
		{
			name: "pull request",
			first: func(rt *fakeRuntime) {
				rt.script(driver.RoleImplementer, implementationDone)
				rt.script(driver.RolePRWriter, fakeAttempt{report: prWriterBlocked})
			},
			failing:   issueNumber,
			wantStage: "preflight",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			if tt.tickets != "" {
				writeTickets(t, env, tt.tickets)
			}
			tt.first(env.runtime)
			require.Error(t, driver.Run(t.Context(), env.opts), "the first invocation stops")
			if tt.between != nil {
				tt.between(t, env)
			}
			rt := freshRuntime(env)
			env.github.commentsErr = map[int]error{tt.failing: errors.New("HTTP 502")}

			err := driver.Run(t.Context(), env.opts)

			require.ErrorContains(t, err, tt.wantStage)
			require.ErrorContains(t, err, fmt.Sprintf("los comentarios del issue #%d", tt.failing))
			require.ErrorContains(t, err, "HTTP 502")
			require.Empty(t, invokedRoles(rt), "invokes no Atomic Agent")
		})
	}
}

func TestAnswers_TheDriverAsksToAnswerWithAComment(t *testing.T) {
	t.Parallel()

	t.Run("Direct Run", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.runtime.script(driver.RoleImplementer, questionAsking("¿Qué devuelve Run?"))

		err := driver.Run(t.Context(), env.opts)

		require.ErrorContains(t, err, "con un comentario en el issue #42")
		asked := env.github.comments()[1]
		require.True(t, strings.HasPrefix(asked, questionMarker+"\n"), asked)
		require.Contains(t, asked, "con un comentario en este issue")
	})

	t.Run("Breakdown", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		writeTickets(t, env, ticketsJSON(ticket("a")))
		env.runtime.script(driver.RoleImplementer, questionAsking("¿Qué devuelve Run?"))

		err := driver.Run(t.Context(), env.opts)

		require.ErrorContains(t, err, "con un comentario en cada ticket")
		asked := env.github.commentsOf(101)[0]
		require.True(t, strings.HasPrefix(asked, questionMarker+"\n"), asked)
		require.Contains(t, asked, "con un comentario en este issue")
	})
}
