package driver_test

import (
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

func TestRun_LogsTheStartAndTheEndOfTheGateOfEachAttemptAndOfThePullRequest(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: map[string]string{"feature.go": "package feature\n", "fail-check": "x"}, report: doneReport},
		fakeAttempt{removals: []string{"fail-check"}, report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	log := driverLog(t, env)
	implementation := []string{"stage=implementation", "role=implementer", "ticket=42", "resume=0", "level=INFO"}
	logLine(t, log, append([]string{"empieza el Gate", "attempt=1"}, implementation...)...)
	red := logLine(t, log, append([]string{"termina el Gate", "attempt=1", "outcome=failed"}, implementation...)...)
	require.Contains(t, red, "target=factory-gate", "the end of a red Gate names its target")
	logLine(t, log, append([]string{"empieza el Gate", "attempt=2"}, implementation...)...)
	logLine(t, log, append([]string{"termina el Gate", "attempt=2", "outcome=ok"}, implementation...)...)
	final := []string{"stage=pr", "role=pr_writer", "ticket=42", "attempt=0", "resume=0", "level=INFO"}
	start := logLine(t, log, append([]string{"empieza el Gate"}, final...)...)
	require.NotContains(t, start, "outcome=", "the start of the Gate has no result")
	logLine(t, log, append([]string{"termina el Gate", "outcome=ok"}, final...)...)
}

func TestRun_LogsTheStartAndTheEndOfTheGateAfterTheMergeOfATicket(t *testing.T) {
	t.Parallel()
	var log string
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
		log = driverLog(t, env)
	})

	merge := []string{"stage=integration", "role=implementer", "ticket=101", "attempt=0", "resume=0", "level=INFO"}
	logLine(t, log, append([]string{"empieza el Gate"}, merge...)...)
	require.Contains(t, logLine(t, log, append([]string{"termina el Gate", "outcome=failed"}, merge...)...), "target=factory-gate")
	logLine(t, log, "termina el Gate", "stage=integration", "ticket=101", "attempt=1", "outcome=ok")
	logLine(t, log, "termina el Gate", "stage=implementation", "ticket=102", "attempt=1", "outcome=ok")
	logLine(t, log, "termina el Gate", "stage=pr", "ticket=42", "outcome=ok")
}
