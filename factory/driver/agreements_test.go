package driver_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// agreementsSection is the section of a Brief with what the triage agreed in
// the comments of the issues.
const agreementsSection = "Acuerdos del triage"

// specWithAgreements is how the Brief of the Reviewer says that the agreements
// of the triage are part of the spec of the review.
const specWithAgreements = "junto con la sección «Acuerdos del triage»"

// agentBrief is a comment of the triage with the heading of an Agent Brief and
// text.
func agentBrief(text string) string {
	return "## Agent Brief\n\n" + text + "\n\n### Acuerdos\n\n- Una decisión."
}

// crlf is text with the line endings of the web of GitHub.
func crlf(text string) string {
	return strings.ReplaceAll(text, "\n", "\r\n")
}

// allRoles are the three Roles that get a Brief.
var allRoles = []driver.Role{driver.RoleImplementer, driver.RoleReviewer, driver.RolePRWriter}

// happyRun runs env to the pull request, with an Implementer that is done.
func happyRun(t *testing.T, env *preflightEnv) {
	t.Helper()
	env.runtime.script(driver.RoleImplementer, implementationDone)
	require.NoError(t, driver.Run(t.Context(), env.opts))
}

func TestAgreements_TheThreeRolesGetTheAgentBriefOfAComment(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, "ana", driver.AssociationCollaborator, agentBrief("Devuelve `failed` con su `cause`."))

	happyRun(t, env)

	for _, role := range allRoles {
		brief := onlyBrief(t, env.runtime, role)
		requireInOrder(t, brief, "\n## Issue padre\n", "\n## "+agreementsSection+"\n", "\n## Falla\n")
		require.NotContains(t, brief, "\n## "+answersSection+"\n", "the Brief of the %s", role)
		got := section(t, brief, agreementsSection)
		requireInOrder(t, got, "Agent Brief", "prevalece", "### Issue #42", "Comentario de @ana",
			"> ## Agent Brief\n>\n> Devuelve `failed` con su `cause`.\n>\n> ### Acuerdos\n")
		require.Contains(t, section(t, brief, "Falla"), "Ninguna", "a heading of the Agent Brief is not a section of the Brief of the %s", role)
	}
	reviewer := onlyBrief(t, env.runtime, driver.RoleReviewer)
	require.Contains(t, section(t, reviewer, "Issue padre"), specWithAgreements)
	require.NotContains(t, section(t, reviewer, "Issue padre"), answersSection, "the spec does not name a section that is not there")
	require.Equal(t, 1, env.github.commentsRead(issueNumber), "the comments of the issue are read once per start")
}

func TestAgreements_TheCommentsThatEnter(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "nota-anterior: opción descartada")
	env.github.commentAs(issueNumber, "ana", driver.AssociationMember, "### agent brief\n\nbrief-del-triage")
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, summaryMarker+"\n## Run Summary\n\nestado-de-la-factory")
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "nota-posterior: corrige el brief")
	// Naming the Agent Brief in a sentence does not start the agreements.
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "Ojo que el Agent Brief de arriba ya vale.")

	happyRun(t, env)

	got := section(t, onlyBrief(t, env.runtime, driver.RoleImplementer), agreementsSection)
	requireInOrder(t, got, "Comentario de @ana", "brief-del-triage", "Comentario de @lucia", "nota-posterior", "Agent Brief de arriba")
	for _, out := range []string{"nota-anterior", "estado-de-la-factory", "Run Summary", "<!-- factory:"} {
		require.NotContains(t, got, out)
	}
}

func TestAgreements_ANameInASentenceIsNoAgentBrief(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "Dejo el Agent Brief más tarde.\n\nmencion-del-brief")

	happyRun(t, env)

	for _, role := range allRoles {
		brief := onlyBrief(t, env.runtime, role)
		require.NotContains(t, brief, "\n## "+agreementsSection+"\n", "the Brief of the %s", role)
		require.NotContains(t, brief, "mencion-del-brief", "the Brief of the %s", role)
	}
}

func TestAgreements_TheHeadingIsTheWholeLine(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "## Agent Brief de otro issue\n\nencabezado-con-mas-texto")

	happyRun(t, env)

	for _, role := range allRoles {
		brief := onlyBrief(t, env.runtime, role)
		require.NotContains(t, brief, "\n## "+agreementsSection+"\n", "the Brief of the %s", role)
		require.NotContains(t, brief, "encabezado-con-mas-texto", "the Brief of the %s", role)
	}
}

// The web of GitHub ends the lines of a comment with \r\n.
func TestAgreements_TheHeadingMayEndWithCRLF(t *testing.T) {
	t.Parallel()

	t.Run("in a comment", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.github.commentAs(issueNumber, "ana", driver.AssociationMember, crlf(agentBrief("brief-de-la-web")))

		happyRun(t, env)

		for _, role := range allRoles {
			got := section(t, onlyBrief(t, env.runtime, role), agreementsSection)
			require.Contains(t, got, "brief-de-la-web", "the Brief of the %s", role)
		}
	})

	t.Run("in the body", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.github.addIssue(driver.Issue{
			Number: issueNumber, Title: "Algo", Labels: []string{"ready-for-agent"},
			Body: crlf("## Agent Brief\n\nbrief-del-cuerpo\n\n## Testing Decisions\n\n- Tests externos.\n"),
		})
		env.github.commentAs(issueNumber, "ana", driver.AssociationMember, agentBrief("brief-repetido"))

		happyRun(t, env)

		for _, role := range allRoles {
			require.NotContains(t, onlyBrief(t, env.runtime, role), "brief-repetido", "the Brief of the %s", role)
		}
	})
}

func TestAgreements_OnlyTheLastAgentBriefEnters(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("brief-viejo"))
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "nota-del-viejo")
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("brief-nuevo"))

	happyRun(t, env)

	got := section(t, onlyBrief(t, env.runtime, driver.RoleImplementer), agreementsSection)
	require.Contains(t, got, "brief-nuevo")
	require.NotContains(t, got, "brief-viejo")
	require.NotContains(t, got, "nota-del-viejo")
}

func TestAgreements_LeaveOutAnAuthorWithoutPermissions(t *testing.T) {
	t.Parallel()

	t.Run("their Agent Brief", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.github.commentAs(issueNumber, "extraño", "CONTRIBUTOR", agentBrief("brief-ajeno"))
		env.github.commentAs(issueNumber, "extraño", "CONTRIBUTOR", "nota-ajena")

		happyRun(t, env)

		brief := onlyBrief(t, env.runtime, driver.RoleImplementer)
		require.NotContains(t, brief, "\n## "+agreementsSection+"\n")
		require.NotContains(t, brief, "brief-ajeno")
		require.NotContains(t, brief, "nota-ajena")
		line := logLine(t, env.out.String(), "@extraño")
		require.Contains(t, line, "level=WARN")
		require.Contains(t, line, "#42")
		require.Contains(t, line, "OWNER, MEMBER, COLLABORATOR")
	})

	t.Run("their note after the Agent Brief", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("brief-valido"))
		env.github.commentAs(issueNumber, "intruso", "NONE", "nota-ajena")
		// A marker of the factory does not hide a comment of someone without
		// permissions.
		env.github.commentAs(issueNumber, "impostor", "NONE", "<!-- factory:ticket 42/z -->\nmarcador-ajeno")

		happyRun(t, env)

		got := section(t, onlyBrief(t, env.runtime, driver.RoleImplementer), agreementsSection)
		require.Contains(t, got, "brief-valido")
		require.NotContains(t, got, "nota-ajena")
		require.NotContains(t, got, "marcador-ajeno")
		for _, author := range []string{"@intruso", "@impostor"} {
			line := logLine(t, env.out.String(), author)
			require.Contains(t, line, "level=WARN")
			require.Contains(t, line, "#42")
		}
	})

	t.Run("their Agent Brief after a valid one", func(t *testing.T) {
		t.Parallel()
		env := newPreflightEnv(t)
		env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("brief-valido"))
		env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "nota-valida")
		env.github.commentAs(issueNumber, "extraño", "CONTRIBUTOR", agentBrief("brief-ajeno"))

		happyRun(t, env)

		brief := onlyBrief(t, env.runtime, driver.RoleImplementer)
		requireInOrder(t, section(t, brief, agreementsSection), "brief-valido", "nota-valida")
		require.NotContains(t, brief, "brief-ajeno")
		line := logLine(t, env.out.String(), "@extraño")
		require.Contains(t, line, "level=WARN")
		require.Contains(t, line, "#42")
	})
}

func TestAgreements_AnAgentBriefInTheBodyIsNotRepeated(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	addIssueNaming(env, "## Agent Brief\n\nbrief-del-cuerpo")
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("brief-del-comentario"))
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "nota-posterior")

	happyRun(t, env)

	brief := onlyBrief(t, env.runtime, driver.RoleImplementer)
	got := section(t, brief, agreementsSection)
	require.Contains(t, got, "nota-posterior")
	require.NotContains(t, brief, "brief-del-comentario")
}

func TestAgreements_EndBeforeTheFirstQuestion(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("brief-del-triage"))
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "nota-del-triage")
	env.runtime.script(driver.RoleImplementer, questionAsking("¿Qué devuelve Run?"))
	require.Error(t, driver.Run(t.Context(), env.opts))
	env.github.commentAs(issueNumber, "ana", driver.AssociationCollaborator, "Devuelve un error.")
	// An Agent Brief after the first question is an answer.
	env.github.commentAs(issueNumber, "ana", driver.AssociationCollaborator, agentBrief("brief-tardio"))
	backToReady(t, env, issueNumber)
	rt := freshRuntime(env)
	rt.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	for _, role := range allRoles {
		brief := onlyBrief(t, rt, role)
		requireInOrder(t, brief, "\n## "+agreementsSection+"\n", "\n## "+answersSection+"\n")
		agreements := section(t, brief, agreementsSection)
		requireInOrder(t, agreements, "brief-del-triage", "nota-del-triage")
		for _, out := range []string{"¿Qué devuelve Run?", "Devuelve un error.", "brief-tardio"} {
			require.NotContains(t, agreements, out, "the Brief of the %s", role)
		}
		answers := section(t, brief, answersSection)
		requireInOrder(t, answers, "completa el spec", "### Issue #42", "Pregunta del **Implementer**", "¿Qué devuelve Run?",
			"Respuesta de @ana", "Devuelve un error.", "Respuesta de @ana", "brief-tardio")
		for _, out := range []string{"brief-del-triage", "nota-del-triage"} {
			require.NotContains(t, answers, out, "the Brief of the %s", role)
		}
	}
	require.Contains(t, section(t, onlyBrief(t, rt, driver.RoleReviewer), "Issue padre"),
		"junto con la sección «Acuerdos del triage» y la sección «Preguntas y respuestas»")
}

func TestAgreements_WithoutAnAgentBriefTheBriefHasNoSection(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "un comentario cualquiera")

	happyRun(t, env)

	for _, role := range allRoles {
		brief := onlyBrief(t, env.runtime, role)
		require.NotContains(t, brief, "\n## "+agreementsSection+"\n", "the Brief of the %s", role)
		require.NotContains(t, brief, "un comentario cualquiera", "the Brief of the %s", role)
	}
	require.NotContains(t, section(t, onlyBrief(t, env.runtime, driver.RoleReviewer), "Issue padre"), agreementsSection)
}

// agreedBreakdown leaves on env a Breakdown of a and b already published as
// the sub-issues 101 and 102, each with an Agent Brief of its own, and an
// Agent Brief on the issue of the Run.
func agreedBreakdown(t *testing.T, env *preflightEnv) {
	t.Helper()
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
	for n, id := range map[int]string{101: "a", 102: "b"} {
		env.github.addSubIssue(driver.SubIssue{
			Number: n,
			Body:   "Cuerpo de " + id + ".\n\n<!-- factory:ticket 42/" + id + " -->\n",
			Labels: []string{"ready-for-agent"},
		})
		env.github.commentAs(n, fakeLogin, driver.AssociationOwner, agentBrief("acuerdo-de-"+id))
	}
	env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("acuerdo-del-padre"))
}

func TestAgreements_OfABreakdown(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	agreedBreakdown(t, env)
	env.runtime.scriptTicket(101, ticketDone("a"))
	env.runtime.scriptTicket(102, ticketDone("b"))

	require.NoError(t, driver.Run(t.Context(), env.opts))

	other := map[int]string{101: "acuerdo-de-b", 102: "acuerdo-de-a"}
	own := map[int]string{101: "acuerdo-de-a", 102: "acuerdo-de-b"}
	implementers := env.runtime.received(driver.RoleImplementer)
	require.Len(t, implementers, 2)
	for _, inv := range implementers {
		got := section(t, inv.Brief, agreementsSection)
		requireInOrder(t, got, "### Issue #", own[inv.Ticket], "### Issue #42", "acuerdo-del-padre")
		require.NotContains(t, got, other[inv.Ticket], "nothing of the other ticket")
	}
	for _, role := range []driver.Role{driver.RoleReviewer, driver.RolePRWriter} {
		requireInOrder(t, section(t, onlyBrief(t, env.runtime, role), agreementsSection),
			"### Issue #42", "acuerdo-del-padre", "### Issue #101", "acuerdo-de-a", "### Issue #102", "acuerdo-de-b")
	}
	for _, n := range []int{issueNumber, 101, 102} {
		require.Equal(t, 1, env.github.commentsRead(n), "the comments of #%d are read once per start", n)
	}
}

func TestAgreements_ThePreflightRejectsWhatTheyName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(t *testing.T, env *preflightEnv)
		wantMsg []string
	}{
		{
			name: "a path outside the checkout in the agreements of the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Los hosts están en "+existingOutside+"."))
			},
			wantMsg: []string{"comentario", "#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "a path outside the checkout in a note after the Agent Brief",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Algo."))
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "Mejor `"+existingOutside+"`.")
			},
			wantMsg: []string{"comentario", "#42", existingOutside, "afuera del checkout"},
		},
		{
			name: "a path outside the checkout in the agreements of an open sub-issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addSubIssue(driver.SubIssue{Number: 43, Body: "Algo.\n\n<!-- factory:ticket 42/a -->", State: driver.StateOpen})
				env.github.commentAs(43, fakeLogin, driver.AssociationOwner, agentBrief("Usá "+existingOutside+"."))
			},
			wantMsg: []string{"comentario", "#43", existingOutside, "afuera del checkout"},
		},
		{
			name: "a path the runtime protects in the agreements of the issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.runtime.protected = []string{".claude/"}
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Cambiá .claude/skills/x/SKILL.md."))
			},
			wantMsg: []string{"comentario", "#42", ".claude/skills/x/SKILL.md", "no pueden editar"},
		},
		{
			name: "a path the runtime protects in the agreements of an open sub-issue",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.runtime.protected = []string{".claude/"}
				env.github.addSubIssue(driver.SubIssue{Number: 43, Body: "Algo.\n\n<!-- factory:ticket 42/a -->", State: driver.StateOpen})
				env.github.commentAs(43, fakeLogin, driver.AssociationOwner, agentBrief("Cambiá .claude/skills/x/SKILL.md."))
			},
			wantMsg: []string{"comentario", "#43", ".claude/skills/x/SKILL.md", "no pueden editar"},
		},
		{
			name: "Testing Decisions only in a comment before the Agent Brief",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{Number: issueNumber, Title: "Algo", Body: "## What to build\n\nAlgo.\n", Labels: []string{"ready-for-agent"}})
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "Descartado.\n\n## Testing Decisions\n\n- Tests externos.")
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Algo."))
			},
			wantMsg: []string{"#42", "Testing Decisions"},
		},
		{
			name: "Testing Decisions only in a comment of an author without permissions",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addIssue(driver.Issue{Number: issueNumber, Title: "Algo", Body: "## What to build\n\nAlgo.\n", Labels: []string{"ready-for-agent"}})
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Algo."))
				env.github.commentAs(issueNumber, "extraño", "CONTRIBUTOR", "## Testing Decisions\n\n- Tests externos.")
			},
			wantMsg: []string{"#42", "Testing Decisions"},
		},
		{
			name: "comments of the issue that cannot be read",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.commentsErr = map[int]error{issueNumber: errors.New("HTTP 502")}
			},
			wantMsg: []string{"preflight", "comentarios", "#42", "HTTP 502"},
		},
		{
			name: "comments of an open sub-issue that cannot be read",
			arrange: func(_ *testing.T, env *preflightEnv) {
				env.github.addSubIssue(driver.SubIssue{Number: 43, Body: "Algo.\n\n<!-- factory:ticket 42/a -->", State: driver.StateOpen})
				env.github.commentsErr = map[int]error{43: errors.New("HTTP 502")}
			},
			wantMsg: []string{"preflight", "comentarios", "#43", "HTTP 502"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			tt.arrange(t, env)

			err := driver.Run(t.Context(), env.opts)

			require.ErrorContains(t, err, "preflight")
			for _, msg := range tt.wantMsg {
				require.ErrorContains(t, err, msg)
			}
			require.Empty(t, invokedRoles(env.runtime), "invokes no model")
			require.Empty(t, env.github.published(), "published on GitHub")
		})
	}
}

func TestAgreements_ThePreflightPasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		arrange func(env *preflightEnv)
	}{
		{
			name: "Testing Decisions only in the Agent Brief",
			arrange: func(env *preflightEnv) {
				env.github.addIssue(driver.Issue{Number: issueNumber, Title: "Algo", Body: "## What to build\n\nAlgo.\n", Labels: []string{"ready-for-agent"}})
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "## Agent Brief\n\nAlgo.\n\n### Testing Decisions\n\n- Tests externos.")
			},
		},
		{
			name: "a path outside the checkout in a comment before the Agent Brief",
			arrange: func(env *preflightEnv) {
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, "Descartado: "+existingOutside+".")
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Algo."))
			},
		},
		{
			name: "a path outside the checkout in a comment of an author without permissions",
			arrange: func(env *preflightEnv) {
				env.github.commentAs(issueNumber, fakeLogin, driver.AssociationOwner, agentBrief("Algo."))
				env.github.commentAs(issueNumber, "extraño", "CONTRIBUTOR", "Usá "+existingOutside+".")
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			tt.arrange(env)

			happyRun(t, env)

			require.Len(t, env.runtime.received(driver.RoleImplementer), 1, "the Run went past the preflight")
		})
	}
}

func TestAgreements_ThePromptOfTheReviewerHandsThemToTheSpecAxis(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)

	happyRun(t, env)

	role := section(t, onlyBrief(t, env.runtime, driver.RoleReviewer), "Role")
	requireInOrder(t, role, "Si el **Brief** trae la sección «Acuerdos del triage»", "pasásela completa al subagente del eje Spec")
	require.Contains(t, role, "Recorré del mismo modo cada acuerdo de la sección «Acuerdos del triage»")
}
