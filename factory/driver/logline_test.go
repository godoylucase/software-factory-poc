package driver_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// requireDecoded checks that l, the line raw of driver.log as the decoder
// reads it, has every attribute of raw with its value.
func requireDecoded(t *testing.T, raw string, l driver.LogLine) {
	t.Helper()
	var fields map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(raw), &fields), "a line of driver.log is a JSON object: %s", raw)
	for key, value := range fields {
		var got any
		switch key {
		case "time":
			var want time.Time
			require.NoError(t, json.Unmarshal(value, &want))
			require.True(t, want.Equal(l.Time), "time of %s", raw)
			continue
		case "level":
			got = l.Level
		case "msg":
			got = l.Msg
		case "stage":
			got = l.Stage
		case "role":
			got = l.Role
		case "ticket":
			got = l.Ticket
		case "attempt":
			got = l.Attempt
		case "resume":
			got = l.Resume
		case "operation":
			got = l.Operation
		case "outcome":
			got = l.Outcome
		case "cause":
			got = l.Cause
		case "target":
			got = l.Target
		case "error":
			got = l.Error
		case "duration_ms":
			got = l.DurationMS
		default:
			require.Failf(t, "an attribute the decoder does not read", "%q in %s", key, raw)
		}
		encoded, err := json.Marshal(got)
		require.NoError(t, err)
		require.JSONEq(t, string(value), string(encoded), "%s of %s", key, raw)
	}
}

func TestParseLogLine_ReadsEveryLineTheDriverWritesWithItsAttributes(t *testing.T) {
	t.Parallel()

	tests := map[string]func(t *testing.T, env *preflightEnv) context.Context{
		"a red Gate and a failed Attempt": func(t *testing.T, env *preflightEnv) context.Context {
			t.Helper()
			env.runtime.script(driver.RoleImplementer,
				fakeAttempt{edits: featureEdits, report: `{"status": "done"}`},
				fakeAttempt{edits: map[string]string{"feature.go": "package feature\n", "fail-check": "x"}, report: doneReport},
				fakeAttempt{removals: []string{"fail-check"}, report: doneReport})
			return t.Context()
		},
		"an Attempt cut by the cancellation of the Run": func(t *testing.T, env *preflightEnv) context.Context {
			t.Helper()
			ctx, cancel := context.WithCancel(t.Context())
			t.Cleanup(cancel)
			env.runtime.script(driver.RoleImplementer, fakeAttempt{
				before:  func() error { cancel(); return nil },
				timeout: true,
			})
			return ctx
		},
	}
	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			ctx := arrange(t, env)

			_ = driver.Run(ctx, env.opts)

			raw := driverLogFile(t, env)
			require.NotEmpty(t, raw)
			for line := range strings.Lines(raw) {
				l, ok := driver.ParseLogLine(line)
				require.True(t, ok, "the decoder reads %s", line)
				requireDecoded(t, line, l)
			}
		})
	}
}

func TestParseLogLine_ReadsJSONAndTheTextOfAPreviousDriver(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 10, 0, 0, 0, time.FixedZone("", -3*3600))

	tests := map[string]struct {
		line string
		want driver.LogLine
	}{
		"the end of an Attempt in text": {
			line: `time=2026-12-09T10:00:00.000-03:00 level=INFO msg="termina el Attempt" stage=implementation role=implementer ticket=42 attempt=1 resume=0 outcome=failed cause=schema` + "\n",
			want: driver.LogLine{
				Time: at, Level: "INFO", Msg: driver.MsgAttemptEnds,
				Stage: driver.StageImplementation, Role: driver.RoleImplementer,
				Ticket: new(42), Attempt: new(1), Resume: new(0), Outcome: "failed", Cause: "schema",
			},
		},
		"a stop in text": {
			line: `time=2026-12-09T10:00:00.000-03:00 level=ERROR msg="el Run del issue #42 frenó: Stage pr: x"`,
			want: driver.LogLine{Time: at, Level: "ERROR", Msg: "el Run del issue #42 frenó: Stage pr: x"},
		},
		"the end of an Operation in JSON": {
			line: `{"time":"2026-12-09T10:00:00.000-03:00","level":"INFO","msg":"termina la Operation","operation":"push","stage":"review","ticket":42,"resume":1,"duration_ms":1500,"outcome":"ok"}` + "\r\n",
			want: driver.LogLine{
				Time: at, Level: "INFO", Msg: driver.MsgOperationEnds, Operation: driver.OpPush,
				Stage: driver.StageReview, Ticket: new(42), Resume: new(1), DurationMS: new(int64(1500)), Outcome: "ok",
			},
		},
		"a line in JSON without attributes": {
			line: `{"time":"2026-12-09T10:00:00.000-03:00","level":"WARN","msg":"un aviso"}`,
			want: driver.LogLine{Time: at, Level: "WARN", Msg: "un aviso"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			got, ok := driver.ParseLogLine(tt.line)

			require.True(t, ok)
			require.True(t, tt.want.Time.Equal(got.Time), got.Time)
			got.Time = tt.want.Time
			require.Equal(t, tt.want, got)
		})
	}
}

func TestParseLogLine_RejectsALineOfAnotherFormat(t *testing.T) {
	t.Parallel()

	for _, line := range []string{
		"", "arranca el Run", "time=no-es-una-hora level=INFO msg=x", `{"time":"no-es-una-hora","level":"INFO","msg":"x"}`,
		`{"time":"2026-12-09T10:00:00Z","level":"INFO","msg":"x"`, `{"time":"2026-12-09T10:00:00Z","level":"INFO"}`,
	} {
		_, ok := driver.ParseLogLine(line)

		require.False(t, ok, line)
	}
}

// ranOperation is an Operation of driver.log as the tests compare it: its
// attributes (Ticket 0 and Resume -1 for none) and how it ended.
type ranOperation struct {
	Op      driver.Operation
	Stage   driver.Stage
	Ticket  int
	Resume  int
	Outcome driver.Outcome
	Cause   driver.FailureCause
}

// op is an Operation that ended ok.
func op(o driver.Operation, stage driver.Stage, ticket, resume int) ranOperation {
	return ranOperation{Op: o, Stage: stage, Ticket: ticket, Resume: resume, Outcome: driver.OutcomeOK}
}

// operationsOf pairs every start of an Operation in lines with its end, which
// has its outcome and its duration, and returns them in the order they
// started.
func operationsOf(t *testing.T, lines []driver.LogLine) []ranOperation {
	t.Helper()
	var ran []ranOperation
	open := map[ranOperation][]int{}
	for _, l := range lines {
		if l.Msg != driver.MsgOperationStarts && l.Msg != driver.MsgOperationEnds {
			continue
		}
		k := ranOperation{Op: l.Operation, Stage: l.Stage, Resume: -1}
		if l.Ticket != nil {
			k.Ticket = *l.Ticket
		}
		if l.Resume != nil {
			k.Resume = *l.Resume
		}
		if l.Msg == driver.MsgOperationStarts {
			require.Contains(t, driver.Operations(), l.Operation, "an Operation of the list")
			require.Empty(t, l.Outcome, "the start of an Operation has no result")
			require.Nil(t, l.DurationMS, "the start of an Operation has no duration")
			open[k] = append(open[k], len(ran))
			ran = append(ran, k)
			continue
		}
		require.NotEmpty(t, open[k], "the end of %+v follows its start", k)
		i := open[k][0]
		open[k] = open[k][1:]
		require.NotEmpty(t, l.Outcome, "the end of %+v has its outcome", k)
		require.NotNil(t, l.DurationMS, "the end of %+v has its duration", k)
		require.GreaterOrEqual(t, *l.DurationMS, int64(0))
		ran[i].Outcome, ran[i].Cause = l.Outcome, l.Cause
	}
	for k, pending := range open {
		require.Empty(t, pending, "every start of %+v has its end", k)
	}
	return ran
}

func TestRun_LogsTheStartAndTheEndOfEveryOperationOfADirectRun(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	require.NoError(t, driver.Run(t.Context(), env.opts))

	require.Equal(t, []ranOperation{
		op(driver.OpPreflight, "", 42, -1),
		op(driver.OpFetchBase, "", 42, -1),
		op(driver.OpCreateWorktree, "", 42, -1),
		op(driver.OpRemoveWorktree, "", 42, -1),
		op(driver.OpPublishRunSummary, "", 42, 0),
		op(driver.OpCreateWorktree, driver.StageImplementation, 42, 0),
		op(driver.OpPush, driver.StageImplementation, 42, 0),
		op(driver.OpSyncPR, driver.StageImplementation, 42, 0),
		op(driver.OpFetchBase, driver.StageReview, 42, 0),
		op(driver.OpPush, driver.StageReview, 42, 0),
		op(driver.OpFetchBase, driver.StagePR, 42, 0),
		op(driver.OpSyncPR, driver.StagePR, 42, 0),
		op(driver.OpRemoveWorktree, driver.StagePR, 42, 0),
		op(driver.OpPublishRunSummary, "", 42, 0),
	}, operationsOf(t, driverLines(t, env)))
	log := driverLog(t, env)
	logLine(t, log, "empieza la Operation", "operation=push", "stage=implementation", "ticket=42", "resume=0")
	logLine(t, log, "termina la Operation", "operation=push", "stage=implementation", "ticket=42", "resume=0", "outcome=ok", "duration_ms=")
}

func TestRun_LogsTheStartAndTheEndOfEveryOperationOfABreakdown(t *testing.T) {
	t.Parallel()
	var ran []ranOperation
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b", "a")))
		env.runtime.scriptTicket(101, ticketDone("a"))
		env.runtime.scriptTicket(102, ticketDone("b"))
		require.NoError(t, driver.Run(t.Context(), env.opts))
		ran = operationsOf(t, driverLines(t, env))
	})

	require.ElementsMatch(t, []ranOperation{
		op(driver.OpPreflight, "", 42, -1),
		op(driver.OpFetchBase, "", 42, -1),
		op(driver.OpCreateWorktree, "", 42, -1),
		op(driver.OpRemoveWorktree, "", 42, -1),
		op(driver.OpPublishRunSummary, "", 42, 0),
		// The two sub-issues, and then the dependency of b on a.
		op(driver.OpPublishTicket, driver.StagePublication, 42, 0),
		op(driver.OpPublishTicket, driver.StagePublication, 42, 0),
		op(driver.OpPublishTicket, driver.StagePublication, 42, 0),
		// b starts from a, already integrated: neither one merges.
		op(driver.OpCreateWorktree, driver.StageImplementation, 101, 0),
		op(driver.OpPush, driver.StageIntegration, 101, 0),
		op(driver.OpRemoveWorktree, driver.StageIntegration, 101, 0),
		op(driver.OpSyncPR, driver.StageIntegration, 42, 0),
		op(driver.OpCreateWorktree, driver.StageImplementation, 102, 0),
		op(driver.OpPush, driver.StageIntegration, 102, 0),
		op(driver.OpRemoveWorktree, driver.StageIntegration, 102, 0),
		op(driver.OpSyncPR, driver.StageIntegration, 42, 0),
		op(driver.OpCreateWorktree, driver.StageReview, 42, 0),
		op(driver.OpSyncPR, driver.StageReview, 42, 0),
		op(driver.OpFetchBase, driver.StageReview, 42, 0),
		op(driver.OpPush, driver.StageReview, 42, 0),
		op(driver.OpFetchBase, driver.StagePR, 42, 0),
		op(driver.OpSyncPR, driver.StagePR, 42, 0),
		op(driver.OpRemoveWorktree, driver.StagePR, 42, 0),
		op(driver.OpPublishRunSummary, "", 42, 0),
	}, ran)
}

func TestRun_LogsAMergeOfATicketWithConflictsAsFailed(t *testing.T) {
	t.Parallel()
	var ran []ranOperation
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101, held(ticketDoneWith("a", sharedBy("a")), a), resolves(resolvedShared))
		env.runtime.scriptTicket(102, held(ticketDoneWith("b", sharedBy("b")), b))
		require.NoError(t, runBThenA(t, env, a, b))
		ran = operationsOf(t, driverLines(t, env))
	})

	merge := op(driver.OpMergeTicket, driver.StageIntegration, 101, 0)
	merge.Outcome, merge.Cause = driver.OutcomeFailed, driver.CauseConflict
	require.Equal(t, []ranOperation{merge}, named(ran, driver.OpMergeTicket), "#102 is integrated without a merge; #101 merges it and conflicts")
}

// named are the Operations of ran that are o, in order.
func named(ran []ranOperation, o driver.Operation) []ranOperation {
	var out []ranOperation
	for _, r := range ran {
		if r.Op == o {
			out = append(out, r)
		}
	}
	return out
}

func TestRun_LogsAMergeOfATicketWithoutConflictsAsOK(t *testing.T) {
	t.Parallel()
	var ran []ranOperation
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101, held(ticketDone("a"), a))
		env.runtime.scriptTicket(102, held(ticketDone("b"), b))
		require.NoError(t, runBThenA(t, env, a, b))
		ran = operationsOf(t, driverLines(t, env))
	})

	require.Equal(t, []ranOperation{op(driver.OpMergeTicket, driver.StageIntegration, 101, 0)}, named(ran, driver.OpMergeTicket))
}

func TestRun_LogsTheErrorOfAnOperationTheRunGoesOnAfter(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	env.github.upsertErr = errors.New("HTTP 502")

	require.NoError(t, driver.Run(t.Context(), env.opts))

	failed := op(driver.OpPublishRunSummary, "", 42, 0)
	failed.Outcome = driver.LogOutcomeError
	require.Equal(t, []ranOperation{failed, failed}, named(operationsOf(t, driverLines(t, env)), driver.OpPublishRunSummary),
		"it fails to publish right after the preflight and at the exit")
}

func TestRun_LogsTheErrorOfTheOperationThatStopsTheRun(t *testing.T) {
	t.Parallel()
	env := newPublicationEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b", "a")))
	env.github.dependencyErr = errors.New("HTTP 502")

	require.ErrorContains(t, driver.Run(t.Context(), env.opts), "HTTP 502")

	published := op(driver.OpPublishTicket, driver.StagePublication, 42, 0)
	dependency := published
	dependency.Outcome = driver.LogOutcomeError
	require.Equal(t, []ranOperation{published, published, dependency}, named(operationsOf(t, driverLines(t, env)), driver.OpPublishTicket),
		"the two sub-issues, and the dependency of b on a that failed")
}
