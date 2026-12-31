package driver_test

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// decisionsSection is the section of the Brief with the Autonomous Decisions
// of the Run Ledger.
const decisionsSection = "Autonomous Decisions"

// requireBriefDecision checks that the section of the Autonomous Decisions
// of brief lists d once, with prefix (its number, its ticket and its origin)
// and its four data as they were written, except the line breaks.
func requireBriefDecision(t *testing.T, brief, prefix string, d decision) {
	t.Helper()
	text := section(t, brief, decisionsSection)
	flat := func(s string) string { return strings.ReplaceAll(s, "\n", " ") }
	entry := prefix + ": " + flat(d.Decision) + "\n" +
		"   - Elegido: " + flat(d.Chosen) + "\n" +
		"   - Descartado: " + flat(d.Discarded) + "\n" +
		"   - Por qué: " + flat(d.Reason) + "\n"
	require.Equal(t, 1, strings.Count(text, entry), "once:\n%s\nin:\n%s", entry, text)
}

func TestDecisions_TheReviewerAndTheCorrectionGetTheRecordedDecisions(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: doneWith(t, "Agrega feature.go.", trickyText)},
		fakeAttempt{edits: fixEdits, report: doneWith(t, "Corrige los Findings.")})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	reviewer := env.runtime.received(driver.RoleReviewer)[0].Brief
	requireBriefDecision(t, reviewer, "1. **#42**, en la implementación", trickyText)
	impl := env.runtime.received(driver.RoleImplementer)
	require.Len(t, impl, 2)
	require.NotContains(t, sections(impl[0].Brief), decisionsSection, "the implementation has none yet")
	requireBriefDecision(t, impl[1].Brief, "1. **#42**, en la implementación", trickyText)
}

func TestDecisions_WithoutDecisionsTheReviewerIsToldNinguna(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	text := section(t, env.runtime.received(driver.RoleReviewer)[0].Brief, decisionsSection)
	require.Contains(t, text, "Ninguna.")
}

func TestDecisions_AfterAResumeTheReviewerGetsTheRecordedDecisions(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	recorded := decisionNamed("registrada")
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneWith(t, "Agrega feature.go.", recorded)})
	env.runtime.script(driver.RoleReviewer, reviewerBlocked)
	require.Error(t, driver.Run(t.Context(), env.opts))
	rt := freshRuntime(env)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	requireBriefDecision(t, rt.received(driver.RoleReviewer)[0].Brief, "1. **#42**, en la implementación", recorded)
}

func TestDecisions_WithBreakdownTheReviewerGetsThemAllAndATicketOnlyItsOwn(t *testing.T) {
	t.Parallel()
	ofA, ofB, fix := decisionNamed("de a"), decisionNamed("de b"), decisionNamed("integración")
	var reviewer, integration, correction string
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		holdA, holdB := make(chan struct{}), make(chan struct{})
		a := ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB})
		a.report = doneWith(t, "Hace el ticket a.", ofA)
		b := ticketDone("b")
		b.report = doneWith(t, "Hace el ticket b.", ofB)
		env.runtime.scriptTicket(101, held(a, holdA),
			fakeAttempt{edits: map[string]string{"Makefile": scriptedMakefile}, report: doneWith(t, "Arregla el Gate.", fix)})
		env.runtime.scriptTicket(102, held(b, holdB))
		env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})
		env.runtime.scriptTicket(issueNumber, fakeAttempt{edits: fixEdits, report: doneWith(t, "Corrige los Findings.")})

		require.NoError(t, runBThenA(t, env, holdA, holdB))

		reviewer = env.runtime.received(driver.RoleReviewer)[0].Brief
		invs := env.runtime.received(driver.RoleImplementer)
		require.Len(t, invs, 4)
		integration, correction = invs[2].Brief, invs[3].Brief
	})

	for _, brief := range []string{reviewer, correction} {
		text := section(t, brief, decisionsSection)
		require.Contains(t, text, "**#101**, en la implementación: "+ofA.Decision)
		require.Contains(t, text, "**#102**, en la implementación: "+ofB.Decision)
		require.Contains(t, text, "**#101**, en la integración: "+fix.Decision)
	}
	require.Contains(t, section(t, integration, "Falla"), "Falla `gate`", "the Attempt of the integration of #101")
	require.NotContains(t, integration, ofB.Decision, "the Implementer of a ticket does not get the ones of another")
}

func TestDecisions_ThePromptOfTheReviewerHasTheNewRuleOfTheSpecAxis(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone)

	require.NoError(t, driver.Run(t.Context(), env.opts))

	role := section(t, env.runtime.received(driver.RoleReviewer)[0].Brief, "Role")
	require.NotContains(t, role, "Una ambigüedad del spec que el código resolvió por su cuenta", "the old rule is gone")
	require.Contains(t, role, "había que preguntar según la **Autonomy Policy**")
	require.Contains(t, role, "o una que no se contó")
	require.Contains(t, role, "Una permitida y contada no es un **Finding**")
	require.Contains(t, role, "pasale al subagente del eje Spec las decisiones de la sección «"+decisionsSection+"», completas", "two axes") //nolint:misspell // «decisiones» es español, como el prompt
	require.Contains(t, role, "En modo `un agente`, usalas en tu pasada Spec", "a single agent")
}

func TestDecisions_ThePromptOfTheImplementerSaysWhatToDoWithAFindingAboutADecision(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	require.Contains(t, role, "había que preguntarlo, devolvé `open_question`")
	require.Contains(t, role, "Si solo faltó contarlo, contala en `autonomous_decisions` y seguí")
	require.Contains(t, role, "«"+decisionsSection+"»")
}
