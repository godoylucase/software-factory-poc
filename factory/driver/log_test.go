package driver_test

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// driverLogPath is the log of the Driver for the issue of env.
func driverLogPath(env *preflightEnv) string {
	return layout(env.repo.dir).Log()
}

// driverLogFile returns driver.log of the issue of env as the Driver wrote it.
func driverLogFile(t *testing.T, env *preflightEnv) string {
	t.Helper()
	data, err := os.ReadFile(driverLogPath(env))
	require.NoError(t, err, "the Driver writes driver.log")
	return string(data)
}

// driverLog returns driver.log of the issue of env in the text format of the
// terminal, line by line, so the tests read its attributes as key=value.
func driverLog(t *testing.T, env *preflightEnv) string {
	t.Helper()
	return asText(t, driverLogFile(t, env))
}

// driverLines returns the lines of driver.log of the issue of env as the
// decoder of the Driver reads them.
func driverLines(t *testing.T, env *preflightEnv) []driver.LogLine {
	t.Helper()
	var lines []driver.LogLine
	for raw := range strings.Lines(driverLogFile(t, env)) {
		l, ok := driver.ParseLogLine(raw)
		require.True(t, ok, "the decoder reads %s", raw)
		lines = append(lines, l)
	}
	return lines
}

// asText writes log, lines of JSON objects, in the text format of log/slog,
// with the attributes in their order. It fails on a line that is not a JSON
// object.
func asText(t *testing.T, log string) string {
	t.Helper()
	var b strings.Builder
	h := slog.NewTextHandler(&b, nil)
	for line := range strings.Lines(log) {
		dec := json.NewDecoder(strings.NewReader(line))
		dec.UseNumber()
		open, err := dec.Token()
		require.NoError(t, err, "a line of driver.log is JSON: %s", line)
		require.Equal(t, json.Delim('{'), open, "a line of driver.log is a JSON object: %s", line)
		var (
			when  time.Time
			level slog.Level
			msg   string
			attrs []slog.Attr
		)
		for dec.More() {
			token, err := dec.Token()
			require.NoError(t, err)
			key, ok := token.(string)
			require.True(t, ok, "a key of %s", line)
			var v any
			require.NoError(t, dec.Decode(&v))
			s, _ := v.(string)
			switch key {
			case slog.TimeKey:
				when, err = time.Parse(time.RFC3339Nano, s)
				require.NoError(t, err)
			case slog.LevelKey:
				require.NoError(t, level.UnmarshalText([]byte(s)))
			case slog.MessageKey:
				msg = s
			default:
				attrs = append(attrs, slog.Any(key, v))
			}
		}
		r := slog.NewRecord(when, level, msg, 0)
		r.AddAttrs(attrs...)
		require.NoError(t, h.Handle(t.Context(), r))
	}
	return b.String()
}

// logLine returns the only line of log that contains every one of parts.
func logLine(t *testing.T, log string, parts ...string) string {
	t.Helper()
	var found []string
	for line := range strings.Lines(log) {
		matches := true
		for _, p := range parts {
			if !strings.Contains(line, p) {
				matches = false
				break
			}
		}
		if matches {
			found = append(found, line)
		}
	}
	require.Len(t, found, 1, "one line with %q in the log:\n%s", parts, log)
	return found[0]
}

func TestRun_LogsToTheTerminalAndToDriverLogWithTimeAndLevel(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	pr := runPullRequest(t, env)
	terminal := env.out.String()
	line := logLine(t, terminal, "preflight del issue #42 en verde")
	require.Contains(t, line, "time=", "the line has its time")
	require.Contains(t, line, "level=INFO", "the line has its level")
	require.Contains(t, logLine(t, terminal, pr.URL), "level=INFO")
	require.NotContains(t, terminal, `{"time"`, "the terminal stays in text")

	file := logLine(t, driverLogFile(t, env), "preflight del issue #42 en verde")
	var fields map[string]any
	require.NoError(t, json.Unmarshal([]byte(file), &fields), "driver.log is JSON: %s", file)
	require.NotEmpty(t, fields["time"], "the line has its time")
	require.Equal(t, "INFO", fields["level"], "the line has its level")
	require.Equal(t, line, asText(t, file), "the same line as the terminal")
}

func TestRun_LogsTheStartAndTheEndOfEachAttempt(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer,
		fakeAttempt{edits: featureEdits, report: `{"status": "done"}`},
		fakeAttempt{edits: featureEdits, report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	log := driverLog(t, env)
	implementation := []string{"stage=implementation", "role=implementer", "ticket=42"}
	logLine(t, log, append([]string{"empieza el Attempt", "attempt=1", "level=INFO"}, implementation...)...)
	logLine(t, log, append([]string{"termina el Attempt", "attempt=1", "outcome=failed", "cause=schema"}, implementation...)...)
	logLine(t, log, append([]string{"empieza el Attempt", "attempt=2"}, implementation...)...)
	ok := logLine(t, log, append([]string{"termina el Attempt", "attempt=2", "outcome=ok"}, implementation...)...)
	require.NotContains(t, ok, "cause=", "an Attempt that did not fail has no cause")
	logLine(t, log, "empieza el Attempt", "stage=review", "role=reviewer", "attempt=1")
	logLine(t, log, "termina el Attempt", "stage=review", "role=reviewer", "attempt=1", "outcome=ok")
	logLine(t, log, "empieza el Attempt", "stage=pr", "role=pr_writer", "attempt=1")
	logLine(t, log, "termina el Attempt", "stage=pr", "role=pr_writer", "attempt=1", "outcome=ok")
}

func TestRun_LogsTheEndOfAnAttemptCutByTheCancellationOfTheRun(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	env.runtime.script(driver.RoleImplementer, fakeAttempt{
		before:  func() error { cancel(); return nil },
		timeout: true,
	})

	err := driver.Run(ctx, env.opts)

	require.Error(t, err)
	log := driverLog(t, env)
	logLine(t, log, "empieza el Attempt", "stage=implementation", "attempt=1")
	require.Contains(t, logLine(t, log, "termina el Attempt", "stage=implementation", "attempt=1"), "outcome=error")
	logLine(t, log, "se canceló el Run", "level=ERROR", "frenó")
}

func TestRun_ASecondStartAppendsToDriverLog(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	require.NoError(t, driver.Run(t.Context(), env.opts))
	first := driverLog(t, env)

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	log := driverLog(t, env)
	require.True(t, strings.HasPrefix(log, first), "keeps what the first start wrote:\n%s", log)
	logLine(t, strings.TrimPrefix(log, first), "nada que hacer")
}

func TestRun_LogsAFailedPreflightWithLevelError(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.addIssue(driver.Issue{Number: issueNumber, Body: readyBody, Labels: []string{"needs-triage"}})

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	line := logLine(t, driverLog(t, env), "ready-for-agent")
	require.Contains(t, line, "level=ERROR")
	require.Contains(t, line, "#42")
}

func TestRun_LogsWhyTheRunStopsWithLevelError(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: blockedReport})

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	log := driverLog(t, env)
	require.Contains(t, logLine(t, log, "golangci-lint", "level=ERROR"), "blocked")
	logLine(t, log, "termina el Attempt", "outcome=blocked")
	require.Contains(t, env.out.String(), "golangci-lint", "the terminal says it too")
}

func TestRun_LogsEachWarningOfTheRunSummary(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	// The fake runtime reports no tokens: the Run Summary warns once per Role.
	warnings := summaryOf(t, env).Warnings
	require.Len(t, warnings, 3)
	log := driverLog(t, env)
	for _, w := range warnings {
		require.Contains(t, logLine(t, log, w), "level=WARN")
	}
}

func TestRun_LogsAWarningIfThePreviousRunSummaryCannotBeRead(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	require.NoError(t, env.github.UpsertComment(t.Context(), issueNumber, summaryMarker, summaryMarker+"\nroto, sin JSON"))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.Contains(t, logLine(t, driverLog(t, env), "Run Summary anterior"), "level=WARN")
}

func TestRun_LogsTheTicketOfEachAttemptOfABreakdown(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	writeTickets(t, env, ticketsJSON(ticket("a")))
	env.runtime.script(driver.RoleImplementer, ticketDone("a"))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	log := driverLog(t, env)
	logLine(t, log, "ticket #101: Ticket a", "level=INFO")
	implementer := []string{"stage=implementation", "role=implementer", "ticket=101", "attempt=1"}
	logLine(t, log, append([]string{"empieza el Attempt"}, implementer...)...)
	logLine(t, log, append([]string{"termina el Attempt", "outcome=ok"}, implementer...)...)
	logLine(t, log, "termina el Attempt", "stage=review", "ticket=42")
}

func TestRun_LogsAWarningIfTheRunSummaryCannotBePublished(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	env.github.upsertErr = errors.New("HTTP 502")

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	// It fails to publish twice: right after the preflight and at the exit.
	var warnings []string
	for line := range strings.Lines(driverLog(t, env)) {
		if strings.Contains(line, "Run Summary") && strings.Contains(line, "HTTP 502") {
			warnings = append(warnings, line)
		}
	}
	require.Len(t, warnings, 2)
	for _, w := range warnings {
		require.Contains(t, w, "level=WARN")
	}
}

func TestRun_GoesOnIfDriverLogCannotBeOpened(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	// A folder where the file goes: the Driver cannot open it.
	require.NoError(t, os.MkdirAll(driverLogPath(env), 0o750))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.False(t, runPullRequest(t, env).Draft, "the Run still reaches the pull request ready")
	require.Contains(t, logLine(t, env.out.String(), "driver.log"), "level=WARN", "warns on the terminal")
	logLine(t, env.out.String(), "preflight del issue #42 en verde")
}
