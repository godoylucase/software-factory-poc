package driver_test

import (
	"context"
	"encoding/json"
	"slices"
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

// operationsOf checks that every Operation that starts in lines ends, with
// its duration, and returns the ones that ran.
func operationsOf(t *testing.T, lines []driver.LogLine) []driver.Operation {
	t.Helper()
	open := map[driver.Operation]int{}
	var ran []driver.Operation
	for _, l := range lines {
		switch l.Msg {
		case driver.MsgOperationStarts:
			require.NotEmpty(t, l.Operation)
			require.Contains(t, driver.Operations(), l.Operation, "an Operation of the list")
			require.Empty(t, l.Outcome, "the start of an Operation has no result")
			open[l.Operation]++
			if !slices.Contains(ran, l.Operation) {
				ran = append(ran, l.Operation)
			}
		case driver.MsgOperationEnds:
			require.Positive(t, open[l.Operation], "the end of %s follows its start", l.Operation)
			open[l.Operation]--
			require.Equal(t, string(driver.OutcomeOK), l.Outcome, "%s ends ok", l.Operation)
			require.NotNil(t, l.DurationMS, "the end of %s has its duration", l.Operation)
			require.GreaterOrEqual(t, *l.DurationMS, int64(0))
		}
	}
	for op, n := range open {
		require.Zero(t, n, "every start of %s has its end", op)
	}
	return ran
}

func TestRun_LogsTheStartAndTheEndOfEveryOperation(t *testing.T) {
	t.Parallel()
	direct := newPreflightEnv(t)
	direct.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	require.NoError(t, driver.Run(t.Context(), direct.opts))
	ran := operationsOf(t, driverLines(t, direct))

	var breakdown []driver.LogLine
	synctest.Test(t, func(t *testing.T) {
		env := newPreflightEnv(t)
		env.setConcurrency(t, 2)
		writeTickets(t, env, ticketsJSON(ticket("a"), ticket("b")))
		a, b := make(chan struct{}), make(chan struct{})
		env.runtime.scriptTicket(101, held(ticketDone("a"), a))
		env.runtime.scriptTicket(102, held(ticketDone("b"), b))
		require.NoError(t, runBThenA(t, env, a, b))
		breakdown = driverLines(t, env)
	})
	for _, op := range operationsOf(t, breakdown) {
		if !slices.Contains(ran, op) {
			ran = append(ran, op)
		}
	}

	require.ElementsMatch(t, driver.Operations(), ran, "a Direct Run and a Breakdown run every Operation")
	log := asText(t, driverLogFile(t, direct))
	logLine(t, log, "empieza la Operation", "operation=push", "stage=implementation", "ticket=42", "resume=0")
	logLine(t, log, "termina la Operation", "operation=push", "stage=implementation", "ticket=42", "resume=0", "outcome=ok", "duration_ms=")
	logLine(t, log, "empieza la Operation", "operation=preflight")
}
