package driver_test

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// autonomySection is the section of the Brief that names the Autonomy Policy.
const autonomySection = "Autonomy Policy"

// requireAutonomyPolicy checks that brief names the Autonomy Policy by its
// path in a section of its own, without copying it.
func requireAutonomyPolicy(t *testing.T, brief, who string) {
	t.Helper()
	require.Contains(t, sections(brief), autonomySection, "the Brief of %s has the section", who)
	text := section(t, brief, autonomySection)
	require.Contains(t, text, "`AUTONOMY.md`", "the Brief of %s names the path", who)
	require.NotContains(t, brief, clientFiles["AUTONOMY.md"], "the Brief of %s does not copy the policy", who)
}

func TestAutonomy_TheImplementerAndTheReviewerGetThePolicyAndThePRWriterDoesNot(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: doneReport},
		fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	impl := env.runtime.received(driver.RoleImplementer)
	require.Len(t, impl, 2)
	requireAutonomyPolicy(t, impl[0].Brief, "the implementation")
	requireAutonomyPolicy(t, impl[1].Brief, "the correction")
	reviewer := env.runtime.received(driver.RoleReviewer)
	require.NotEmpty(t, reviewer)
	requireAutonomyPolicy(t, reviewer[0].Brief, "the Reviewer")
	writer := env.runtime.received(driver.RolePRWriter)
	require.NotEmpty(t, writer)
	require.NotContains(t, sections(writer[0].Brief), autonomySection, "the PR Writer does not get the policy")
	require.NotContains(t, writer[0].Brief, "AUTONOMY.md")
}

func TestAutonomy_TheImplementerOfTheIntegrationGetsThePolicy(t *testing.T) {
	t.Parallel()
	var brief string
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101,
			held(ticketDoneWith("a", map[string]string{"Makefile": gateRedWithB}), a),
			fixesGate)
		env.runtime.scriptTicket(102, held(ticketDone("b"), b))

		require.NoError(t, runBThenA(t, env, a, b))

		invs := env.runtime.received(driver.RoleImplementer)
		require.Len(t, invs, 3)
		for _, inv := range invs[:2] {
			requireAutonomyPolicy(t, inv.Brief, "the implementation of a ticket")
		}
		brief = invs[2].Brief
	})

	require.Contains(t, section(t, brief, "Falla"), "Falla `gate`", "the Attempt of the integration")
	requireAutonomyPolicy(t, brief, "the integration")
}

func TestAutonomy_AnAttemptThatChangesThePolicyFailsAndTheNextStartsWithTheOriginal(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		attempt fakeAttempt
	}{
		{
			name:    "edits it",
			attempt: fakeAttempt{edits: map[string]string{"agent.go": "package agent\n", "AUTONOMY.md": "# Autonomía\n\nTodo se decide solo.\n"}, report: doneReport},
		},
		{
			name:    "deletes it",
			attempt: fakeAttempt{edits: map[string]string{"agent.go": "package agent\n"}, removals: []string{"AUTONOMY.md"}, report: doneReport},
		},
		{
			name: "moves it",
			attempt: fakeAttempt{
				edits:    map[string]string{"agent.go": "package agent\n", "docs/AUTONOMY.md": clientFiles["AUTONOMY.md"]},
				removals: []string{"AUTONOMY.md"},
				report:   doneReport,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			env.runtime.script(driver.RoleImplementer, tt.attempt, fakeAttempt{edits: otherEdits, report: doneReport})

			require.NoError(t, driver.Run(t.Context(), env.opts))

			invs := env.runtime.received(driver.RoleImplementer)
			require.Len(t, invs, 2)
			failure := section(t, invs[1].Brief, "Falla")
			require.Contains(t, failure, "`side_effect`")
			require.Contains(t, failure, "`AUTONOMY.md`")
			require.Contains(t, failure, "recreó")
			require.Equal(t, []driver.RunAttempt{failedAttempt(1, "side_effect"), attemptWith(2, "ok")}, summaryOf(t, env).Attempts[:2])
			require.Equal(t, "other.go", filesOf(t, env, runBranch+"~1"), "the edits of the failed Attempt are gone")
			require.Equal(t, clientFiles["AUTONOMY.md"], runGit(t, env.repo.remote, "show", runBranch+":AUTONOMY.md"),
				"the next Attempt starts with the original policy")
		})
	}
}

func TestAutonomy_EditingAFileOfTheSameNameInAnotherFolderDoesNotFail(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{
		edits:  map[string]string{"feature.go": "package feature\n", "docs/AUTONOMY.md": "# Otra autonomía\n"},
		report: doneReport,
	})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Len(t, env.runtime.received(driver.RoleImplementer), 1, "one Attempt, accepted")
	require.Equal(t, attemptWith(1, "ok"), summaryOf(t, env).Attempts[0])
}

func TestAutonomy_AResumeWhoseBranchBroughtAChangeFromTheBaseDoesNotFail(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	// The branch of the Run has a policy other than the one of main, as a
	// branch that merged the base after the policy changed there.
	env.repo.pushRunBranch(t, "AUTONOMY.md")
	_, err := env.github.CreateDraftPullRequest(t.Context(), driver.NewPullRequest{Branch: runBranch, Base: "main"})
	require.NoError(t, err)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Len(t, env.runtime.received(driver.RoleImplementer), 1, "one Attempt, accepted")
	require.Equal(t, attemptWith(1, "ok"), summaryOf(t, env).Attempts[0])
}

func TestAutonomy_ThePromptOfTheImplementerSendsToThePolicy(t *testing.T) {
	t.Parallel()

	role := section(t, implementerBrief(t, func(*preflightEnv) {}), "Role")

	require.NotContains(t, role, "un seam nuevo es un `open_question`", "the new seam is a rule of the policy")
	require.NotContains(t, role, "No abras otros")
	require.NotContains(t, role, "falta un dato del spec", "what the spec does not fix is up to the policy")
	require.Contains(t, role, "«"+autonomySection+"»", "sends to the section of the Brief")
	require.Contains(t, role, "gana la regla más estricta", "the stricter rule wins")
	require.Contains(t, role, "juntá todas las preguntas", "gathers every question before stopping")
	require.Contains(t, role, "`AUTONOMY.md`", "the policy is a forbidden side effect")
	_, effects, ok := strings.Cut(role, "\n## Efectos laterales\n")
	require.True(t, ok)
	effects, _, _ = strings.Cut(effects, "\n## ")
	require.Contains(t, effects, "`AUTONOMY.md`", "changing the policy is forbidden")
	require.Contains(t, role, "Cuando dos tickets se contradicen", "keeps the fixed rule of the contradiction")
}

func TestAutonomy_ThePromptOfTheReviewerPassesThePolicyToTheSpecAxis(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	role := section(t, env.runtime.received(driver.RoleReviewer)[0].Brief, "Role")
	require.Contains(t, role, "«"+autonomySection+"»")
	require.Contains(t, role, "pasale al subagente del eje Spec la ruta de la **Autonomy Policy**", "two axes")
	require.Contains(t, role, "En modo `un agente`, leela entera en tu pasada Spec", "a single agent")
}
