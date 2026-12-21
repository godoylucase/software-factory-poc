package driver_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// TestRun_RecordsTheTimesTheTurnsAndTheToolsOfEachAttemptAndEachGate runs a
// Direct Run whose Implementer takes two Attempts, the first one with the
// Gate red, on the fake clock.
func TestRun_RecordsTheTimesTheTurnsAndTheToolsOfEachAttemptAndEachGate(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{
			edits: gateRedEdits, report: doneReport, tokens: cachedTokens(1, 1, 1, 1),
			took: 2 * time.Minute, turns: new(5), tools: map[string]int{"Bash": 3, "Edit": 1},
		},
		fakeAttempt{
			removals: []string{"fail-test-integration"}, report: doneReport, tokens: cachedTokens(1, 1, 1, 1),
			took: 3 * time.Minute, turns: new(7), tools: map[string]int{},
		},
	)
	// The Reviewer and the PR Writer report their tokens but not their turns
	// nor their tools.
	env.runtime.script(driver.RoleReviewer, fakeAttempt{report: noFindingsReport, tokens: cachedTokens(1, 1, 1, 1)})
	env.runtime.script(driver.RolePRWriter, fakeAttempt{report: prWriterReport, tokens: cachedTokens(1, 1, 1, 1)})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	summary := summaryOf(t, env)
	first := failedGate(1)
	first.Seconds, first.Turns, first.Tools = new(int64(120)), new(5), map[string]int{"Bash": 3, "Edit": 1}
	second := attemptWith(2, "ok")
	second.Seconds, second.Turns, second.Tools = new(int64(180)), new(7), map[string]int{}
	require.Equal(t, []driver.RunAttempt{first, second, reviewedBy("reviewer", 1, "ok"), prWritten}, summary.Attempts,
		"the runtime does not report the turns and the tools of the Reviewer and the PR Writer: null")
	require.Empty(t, summary.Warnings, "turns and tools the runtime does not report are no warning")
	require.Equal(t, []driver.RunGate{
		{Stage: driver.StageImplementation, Attempt: 1, Outcome: "failed", Target: "factory-gate"},
		{Stage: driver.StageImplementation, Attempt: 2, Outcome: "ok"},
		{Stage: driver.StagePR, Attempt: 0, Outcome: "ok"},
	}, summary.Gates, "the Gates of the Attempts and the final one, with Attempt 0")
	require.Equal(t, []driver.RunStage{
		{Stage: driver.StageImplementation, Seconds: 300},
		{Stage: driver.StageReview, Seconds: 0},
		{Stage: driver.StagePR, Seconds: 0},
	}, summary.Stages)
	require.Equal(t, []driver.RunExit{{
		Stage: driver.StagePR, Cause: driver.ExitPRReady,
		StartedAt: new(fakeStart), ExitedAt: new(fakeStart.Add(5 * time.Minute)),
	}}, summary.Exits)
	require.Equal(t, new(int64(300)), summary.WallClockSeconds)
}

// TestRun_TheSecondsOfAnAttemptIncludeTheSecondsOfItsGate runs a Direct Run
// on a clock that each read moves one second, so every Gate lasts the second
// between its start and its end. The Attempt reads the clock when it starts
// and when it ends, and its Gate reads it twice in between: the Attempt lasts
// what its agent took, the second until its Gate starts, its Gate and the
// second until it ends.
func TestRun_TheSecondsOfAnAttemptIncludeTheSecondsOfItsGate(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.clock.step = time.Second
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: gateRedEdits, report: doneReport, took: 2 * time.Minute},
		fakeAttempt{removals: []string{"fail-test-integration"}, report: doneReport, took: 3 * time.Minute},
	)

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	summary := summaryOf(t, env)
	require.Len(t, summary.Gates, 3)
	for _, g := range summary.Gates {
		require.Equal(t, int64(1), g.Seconds, "the Gate %+v lasts the second between its two reads of the clock", g)
	}
	var implementation []int64
	for _, a := range summary.Attempts {
		if a.Stage == driver.StageImplementation {
			implementation = append(implementation, *a.Seconds)
		}
	}
	gate := summary.Gates[0].Seconds
	require.Equal(t, []int64{120 + 1 + gate + 1, 180 + 1 + gate + 1}, implementation,
		"each Attempt lasts what its agent took and its Gate")
}

// TestRun_AStageWithTicketsInParallelLastsLessThanItsAttempts runs two
// tickets in parallel that take ten minutes each: the implementation lasts
// twenty minutes of wall clock, not thirty.
func TestRun_AStageWithTicketsInParallelLastsLessThanItsAttempts(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		a, b := ticketDone("a"), ticketDone("b")
		a.took, b.took = 10*time.Minute, 10*time.Minute
		sc := scenario{
			implementers: 2,
			tickets:      ticketsJSON(ticket("a"), ticket("b")),
			attempts:     map[int][]fakeAttempt{101: {a}, 102: {b}},
			holds:        map[int]string{101: "a", 102: "b"},
			releases:     []string{"b", "a"},
			wantStarted:  []int{101, 102},
		}

		env, err := sc.run(t)

		require.NoError(t, err)
		summary := summaryOf(t, env)
		var sum int64
		for _, at := range summary.Attempts {
			if at.Stage == driver.StageImplementation {
				sum += *at.Seconds
			}
		}
		require.Equal(t, int64(30*60), sum, "ticket b lasts ten minutes and ticket a, which waits for it, twenty")
		require.Equal(t, []driver.RunStage{
			{Stage: driver.StageImplementation, Seconds: 20 * 60},
			{Stage: driver.StageIntegration, Seconds: 0},
			{Stage: driver.StageReview, Seconds: 0},
			{Stage: driver.StagePR, Seconds: 0},
		}, summary.Stages, "one row per Stage, the tickets in parallel counted once")
		require.Equal(t, []driver.RunGate{
			{Stage: driver.StageImplementation, Ticket: 102, Attempt: 1, Outcome: "ok"},
			{Stage: driver.StageImplementation, Ticket: 101, Attempt: 1, Outcome: "ok"},
			{Stage: driver.StageIntegration, Ticket: 101, Attempt: 0, Outcome: "ok"},
			{Stage: driver.StagePR, Attempt: 0, Outcome: "ok"},
		}, summary.Gates, "the Gate after the merge of a ticket and the final one, with Attempt 0")
	})
}
