package driver_test

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// ticketsOf returns the ticket of every invocation of role, in order.
func ticketsOf(rt *fakeRuntime, role driver.Role) []int {
	invs := rt.received(role)
	out := make([]int, 0, len(invs))
	for _, inv := range invs {
		out = append(out, inv.Ticket)
	}
	return out
}

func TestInvocation_ADirectRunCarriesTheIssueAsTheTicketInEveryStage(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, implementationDone, fakeAttempt{edits: fixEdits, report: fixReport})
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: findingsReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, []int{42, 42}, ticketsOf(env.runtime, driver.RoleImplementer), "the implementation and the correction of the Findings")
	require.Equal(t, []int{42}, ticketsOf(env.runtime, driver.RoleReviewer), "the review")
	require.Equal(t, []int{42}, ticketsOf(env.runtime, driver.RolePRWriter), "the PR")
}

func TestInvocation_ABreakdownCarriesTheSubIssueInTheImplementationAndTheIntegration(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101, held(ticketDoneWith("a", sharedBy("a")), a), resolves(resolvedShared))
		env.runtime.scriptTicket(102, held(ticketDoneWith("b", sharedBy("b")), b))

		require.NoError(t, runBThenA(t, env, a, b))

		var integration int
		for _, inv := range env.runtime.received(driver.RoleImplementer) {
			switch inv.Worktree {
			case ticketWorktree(env, 101):
				require.Equal(t, 101, inv.Ticket, "the sub-issue of the worktree of ticket a")
			case ticketWorktree(env, 102):
				require.Equal(t, 102, inv.Ticket, "the sub-issue of the worktree of ticket b")
			default:
				require.Equal(t, 42, inv.Ticket, "the issue of the Run outside a ticket")
			}
			if inv.Ticket == 101 && strings.Contains(section(t, inv.Brief, "Falla"), "Falla `conflict`") {
				integration++
			}
		}
		require.Equal(t, 1, integration, "the integration of ticket a carries its sub-issue")
		require.ElementsMatch(t, []int{101, 102, 101}, ticketsOf(env.runtime, driver.RoleImplementer))
		require.Equal(t, []int{42}, ticketsOf(env.runtime, driver.RoleReviewer), "the review")
		require.Equal(t, []int{42}, ticketsOf(env.runtime, driver.RolePRWriter), "the PR")
	})
}
