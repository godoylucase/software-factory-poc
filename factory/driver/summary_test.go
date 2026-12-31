package driver_test

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// summaryWorld is a Run Summary loaded on a fake GitHub with the issue of the
// tests, with its log.
type summaryWorld struct {
	github *fakeGitHub
	log    *syncBuffer
	// claimed is the count of Resumes the Run Summary gave to claim.
	claimed int
	summary *driver.Summary
	// clock is the clock of the Run Summary, which starts at fakeStart.
	clock *fakeClock
}

// syncBuffer is a buffer safe for the writes of the log from several
// goroutines.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// newSummaryWorld loads the Run Summary of a Direct Run of the issue of the
// tests from gh, whose Driver claims the Resume resume, or the count it gets
// if resume is negative.
func newSummaryWorld(t *testing.T, gh *fakeGitHub, mode string, tickets []int, resume int) *summaryWorld {
	t.Helper()
	return newSummaryWorldAt(t, gh, newFakeClock(), mode, tickets, resume)
}

// newSummaryWorldAt is newSummaryWorld on clock, which tells the start of
// this invocation.
func newSummaryWorldAt(t *testing.T, gh *fakeGitHub, clock *fakeClock, mode string, tickets []int, resume int) *summaryWorld {
	t.Helper()
	w := &summaryWorld{github: gh, log: &syncBuffer{}, clock: clock}
	w.summary = driver.LoadSummary(t.Context(), gh, slog.New(slog.NewTextHandler(w.log, nil)), clock.Now, mode, issueNumber, tickets,
		func(resumes int) int {
			w.claimed = resumes
			if resume < 0 {
				return resumes
			}
			return resume
		})
	return w
}

// githubWithIssue is a fake GitHub with the issue of the tests.
func githubWithIssue() *fakeGitHub {
	gh := newFakeGitHub()
	gh.addIssue(driver.Issue{Number: issueNumber})
	return gh
}

// published publishes the Run Summary of w and reads it back from the issue
// with driver.ParseRunSummary.
func (w *summaryWorld) published(t *testing.T) driver.RunSummary {
	t.Helper()
	w.summary.Publish(t.Context())
	body, ok, err := w.github.FindComment(t.Context(), issueNumber, driver.SummaryMarker)
	require.NoError(t, err)
	require.True(t, ok, "publishes the Run Summary comment")
	s, err := driver.ParseRunSummary(body)
	require.NoError(t, err)
	return s
}

func TestSummary_AStartWithoutAPreviousRunSummaryStartsEmpty(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "breakdown", []int{101, 102}, -1)

	got := w.published(t)

	require.Equal(t, 0, w.claimed)
	require.Equal(t, "breakdown", got.Mode)
	require.Equal(t, issueNumber, got.Issue)
	require.Equal(t, []int{101, 102}, got.Tickets)
	require.Empty(t, got.Attempts)
	require.Equal(t, map[string]int{"standards": 0, "spec": 0}, got.Findings)
	require.Equal(t, 0, got.Resumes)
	require.Empty(t, got.Exits)
	require.Nil(t, got.WallClockSeconds)
	require.Empty(t, got.Warnings)
	require.False(t, got.StartedAt.IsZero())
}

func TestSummary_CountsTheAttemptsThatEndedBlockedOrWithOpenQuestions(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 0)
	attempts := []driver.RunAttempt{
		{Stage: driver.StageImplementation, Attempt: 1, Role: driver.RoleImplementer, Outcome: "failed", Cause: "gate", Target: "factory-gate"},
		{Stage: driver.StageImplementation, Attempt: 2, Role: driver.RoleImplementer, Outcome: "open_question"},
		{Stage: driver.StageImplementation, Ticket: 101, Attempt: 1, Role: driver.RoleImplementer, Outcome: "open_question"},
		{Stage: driver.StageReview, Attempt: 1, Role: driver.RoleReviewer, Outcome: "blocked"},
		{Stage: driver.StagePR, Resume: 1, Attempt: 1, Role: driver.RolePRWriter, Outcome: "ok"},
	}
	for _, a := range attempts {
		w.summary.AttemptEnded(a)
	}

	got := w.published(t)

	require.Equal(t, attempts, got.Attempts, "every Attempt, in order")
	require.Equal(t, 2, got.OpenQuestions)
	require.Equal(t, 1, got.Blocked)
}

func TestSummary_TokensThatTheRuntimeDidNotReportAreNullWithAWarning(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 2)
	w.summary.TokensSpent(driver.RoleImplementer, "claude", "opus", 2, 1, cachedTokens(10, 20, 30, 4))
	w.summary.TokensSpent(driver.RoleImplementer, "claude", "opus", 2, 2, cachedTokens(1, 2, 3, 5))
	w.summary.TokensSpent(driver.RoleReviewer, "claude", "opus", 2, 1, cachedTokens(7, 0, 0, 3))
	w.summary.TokensSpent(driver.RoleReviewer, "claude", "opus", 2, 2, nil)

	got := w.published(t)

	require.Equal(t, []driver.RunTokens{
		{Role: driver.RoleImplementer, Runtime: "claude", Model: "opus", TokenCounts: driver.TokenCounts{
			UncachedInput: new(11), CacheWrite: new(22), CacheRead: new(33), Output: new(9),
		}},
		{Role: driver.RoleReviewer, Runtime: "claude", Model: "opus"},
	}, got.Tokens, "each count adds up on its own; nil tokens leave every count of the Role in null")
	warning := "el runtime claude no informó los tokens del Attempt 2 del Resume 2 del reviewer: sus tokens quedan en null"
	require.Equal(t, []string{warning}, got.Warnings)
	require.Contains(t, logLineOf(t, w.log.String(), warning), "level=WARN")
}

func TestSummary_RecordsTheFindingsByAxisAndOneByOne(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 0)
	w.summary.Reviewed(1,
		driver.ReviewerFinding{Axis: "standards", File: "a.go", Line: new(3), Summary: "nombre", Suggestion: "renombralo"},
		driver.ReviewerFinding{Axis: "spec", File: "b.go", Summary: "falta un test", Suggestion: "agregalo"},
		driver.ReviewerFinding{Axis: "spec", File: "c.go", Summary: "otro", Suggestion: "x"},
	)
	w.summary.CorrectionStarted()

	got := w.published(t)

	require.Equal(t, map[string]int{"standards": 1, "spec": 2}, got.Findings)
	require.Equal(t, []driver.RunFinding{
		{Resume: 1, Axis: "standards", File: "a.go", Line: new(3), Summary: "nombre"},
		{Resume: 1, Axis: "spec", File: "b.go", Summary: "falta un test"},
		{Resume: 1, Axis: "spec", File: "c.go", Summary: "otro"},
	}, got.ReviewFindings, "without the suggestion")
	require.Equal(t, 1, got.CorrectionRounds)
}

func TestSummary_RecordsTheQuestionsAndThePublishedTickets(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "breakdown", []int{}, 0)
	questions := []driver.RunQuestion{
		{Question: "¿Qué devuelve?", Recommendation: "Un error.", Reason: "doubt"},
		{Question: "¿Y sin issue?", Recommendation: "Lo mismo.", Reason: "ask_always"},
	}
	w.summary.TicketAsked(102, questions...)
	w.summary.TicketsPublished(101, 102)

	got := w.published(t)

	require.Equal(t, []driver.RunQuestions{{Ticket: 102, Questions: questions}}, got.Questions)
	require.Equal(t, []int{101, 102}, got.Tickets)
}

func TestSummary_AWarningGoesToTheRunSummaryAndToTheLog(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 0)

	w.summary.Warn("no se pudo escribir el transcript")

	require.Equal(t, []string{"no se pudo escribir el transcript"}, w.published(t).Warnings)
	require.Contains(t, logLineOf(t, w.log.String(), "no se pudo escribir el transcript"), "level=WARN")
}

func TestSummary_TheExitWithThePullRequestReadyRecordsTheWallClock(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 0)
	w.clock.advance(90 * time.Second)

	w.summary.Exited(nil)

	got := w.published(t)
	require.Equal(t, []driver.RunExit{{
		Stage: driver.StagePR, Cause: "pr_ready",
		StartedAt: new(fakeStart), ExitedAt: new(fakeStart.Add(90 * time.Second)),
	}}, got.Exits)
	require.NotNil(t, got.WallClockSeconds)
	require.Equal(t, int64(90), *got.WallClockSeconds)
}

func TestSummary_TheExitWithAnErrorRecordsItsStageAndItsCause(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 0)

	w.summary.Exited(driver.StopErr(driver.StageReview, driver.ExitBlocked))
	w.summary.Exited(driver.GateStopErr(driver.StageImplementation, "factory-gate"))
	w.summary.Exited(errors.New("otra cosa"))

	got := w.published(t)
	at := new(fakeStart)
	require.Equal(t, []driver.RunExit{
		{Stage: driver.StageReview, Cause: driver.ExitBlocked, StartedAt: at, ExitedAt: at},
		{Stage: driver.StageImplementation, Cause: driver.ExitCause(driver.CauseGate), Target: "factory-gate", StartedAt: at, ExitedAt: at},
		{Cause: driver.ExitError, StartedAt: at, ExitedAt: at},
	}, got.Exits)
	require.Nil(t, got.WallClockSeconds)
}

func TestSummary_EachExitRecordsTheStartItExitedFromAndTheExitInUTC(t *testing.T) {
	t.Parallel()
	gh := githubWithIssue()
	// The clock of the machine is not in UTC.
	clock := &fakeClock{now: fakeStart.In(time.FixedZone("ART", -3*60*60))}
	first := newSummaryWorldAt(t, gh, clock, "direct", []int{issueNumber}, 0)
	clock.advance(10 * time.Minute)
	first.summary.Exited(driver.StopErr(driver.StageImplementation, driver.ExitOpenQuestion))
	first.published(t)
	clock.advance(2 * time.Hour)

	second := newSummaryWorldAt(t, gh, clock, "direct", []int{issueNumber}, -1)
	clock.advance(5 * time.Minute)
	second.summary.Exited(nil)
	got := second.published(t)

	require.Len(t, got.Exits, 2)
	require.Equal(t, fakeStart, *got.Exits[0].StartedAt)
	require.Equal(t, fakeStart.Add(10*time.Minute), *got.Exits[0].ExitedAt)
	require.Equal(t, fakeStart.Add(130*time.Minute), *got.Exits[1].StartedAt)
	require.Equal(t, fakeStart.Add(135*time.Minute), *got.Exits[1].ExitedAt)
	for _, e := range got.Exits {
		require.Equal(t, time.UTC, e.StartedAt.Location(), "the start in UTC")
		require.Equal(t, time.UTC, e.ExitedAt.Location(), "the exit in UTC")
	}
}

func TestSummary_RecordsTheGates(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "breakdown", []int{101}, 0)
	gates := []driver.RunGate{
		{Stage: driver.StageImplementation, Ticket: 101, Attempt: 1, Seconds: 30, Outcome: "failed", Target: "factory-gate"},
		{Stage: driver.StageIntegration, Ticket: 101, Seconds: 31, Outcome: "ok"},
	}
	for _, g := range gates {
		w.summary.GateEnded(g)
	}

	require.Equal(t, gates, w.published(t).Gates)
}

func TestSummary_AStageLastsFromItsFirstStartToItsLastEnd(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "breakdown", []int{101, 102}, 0)
	at := func(minutes int) time.Time { return fakeStart.Add(time.Duration(minutes) * time.Minute) }
	// Two tickets in parallel: 1 to 5 and 2 to 9, eleven minutes of Attempts
	// in eight minutes of wall clock; then the review, from 10 to 12.
	w.summary.WorkStarted(driver.StageImplementation, at(1))
	w.summary.WorkStarted(driver.StageImplementation, at(2))
	w.summary.WorkEnded(driver.StageImplementation, at(5))
	w.summary.WorkEnded(driver.StageImplementation, at(9))
	w.summary.WorkStarted(driver.StageReview, at(10))
	w.summary.WorkEnded(driver.StageReview, at(12))

	require.Equal(t, []driver.RunStage{
		{Stage: driver.StageImplementation, Seconds: 8 * 60},
		{Stage: driver.StageReview, Seconds: 2 * 60},
	}, w.published(t).Stages)
}

func TestSummary_AStageCutByAnExitLastsUntilTheExit(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		// end is when the Attempt of the review ends, or zero if it does
		// not.
		end  time.Duration
		err  error
		want int64
	}{
		"an Attempt that does not end": {err: errors.New("se canceló"), want: 10 * 60},
		"the Stage that stops the Run": {end: 4 * time.Minute, err: driver.StopErr(driver.StageReview, driver.ExitBlocked), want: 10 * 60},
		"the pull request ready":       {end: 4 * time.Minute, want: 4 * 60},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			w := newSummaryWorld(t, githubWithIssue(), "direct", []int{issueNumber}, 2)
			w.summary.WorkStarted(driver.StageReview, fakeStart)
			if tt.end != 0 {
				w.summary.WorkEnded(driver.StageReview, fakeStart.Add(tt.end))
			}
			w.clock.advance(10 * time.Minute)

			w.summary.Exited(tt.err)

			require.Equal(t, []driver.RunStage{{Stage: driver.StageReview, Resume: 2, Seconds: tt.want}}, w.published(t).Stages)
		})
	}
}

func TestSummary_AResumeOnARunSummaryOfAPreviousDriverKeepsItsRowsInNull(t *testing.T) {
	t.Parallel()
	gh := githubWithIssue()
	old := driver.SummaryMarker + "\n```json\n" +
		`{"mode":"direct","issue":42,"started_at":"2026-11-30T10:00:00Z",` +
		`"attempts":[{"stage":"implementation","resume":0,"attempt":1,"role":"implementer","outcome":"open_question"}],` +
		`"exits":[{"stage":"implementation","cause":"open_question"}],"resumes":0}` + "\n```\n"
	require.NoError(t, gh.UpsertComment(t.Context(), issueNumber, driver.SummaryMarker, old))
	w := newSummaryWorld(t, gh, "direct", []int{issueNumber}, -1)

	w.summary.WorkStarted(driver.StageImplementation, fakeStart)
	w.summary.GateEnded(driver.RunGate{Stage: driver.StageImplementation, Resume: 1, Attempt: 1, Outcome: "ok"})
	w.summary.AttemptEnded(driver.RunAttempt{
		Stage: driver.StageImplementation, Resume: 1, Attempt: 1, Role: driver.RoleImplementer, Outcome: "ok",
		Seconds: new(int64(60)), Turns: new(3), Tools: map[string]int{"Bash": 1},
	})
	w.summary.WorkEnded(driver.StageImplementation, fakeStart.Add(time.Minute))
	w.summary.Exited(nil)
	got := w.published(t)

	require.Len(t, got.Attempts, 2)
	require.Nil(t, got.Attempts[0].Seconds, "the old row stays in null")
	require.Nil(t, got.Attempts[0].Turns)
	require.Nil(t, got.Attempts[0].Tools)
	require.Equal(t, new(int64(60)), got.Attempts[1].Seconds, "the new row has its values")
	require.Equal(t, new(3), got.Attempts[1].Turns)
	require.Equal(t, map[string]int{"Bash": 1}, got.Attempts[1].Tools)
	require.Len(t, got.Gates, 1)
	require.Equal(t, []driver.RunStage{{Stage: driver.StageImplementation, Resume: 1, Seconds: 60}}, got.Stages)
	require.Len(t, got.Exits, 2)
	require.Nil(t, got.Exits[0].StartedAt, "the old exit stays in null")
	require.Nil(t, got.Exits[0].ExitedAt)
	require.NotNil(t, got.Exits[1].StartedAt, "the new exit has its times")
	require.NotNil(t, got.Exits[1].ExitedAt)
}

func TestSummary_AResumeOnARunSummaryWithoutDecisionsKeepsThemUnknown(t *testing.T) {
	t.Parallel()
	gh := githubWithIssue()
	old := driver.SummaryMarker + "\n```json\n" +
		`{"mode":"direct","issue":42,"started_at":"2026-11-30T10:00:00Z","resumes":0}` + "\n```\n"
	require.NoError(t, gh.UpsertComment(t.Context(), issueNumber, driver.SummaryMarker, old))
	w := newSummaryWorld(t, gh, "direct", []int{issueNumber}, -1)

	w.summary.Decided(driver.RecordedDecision{
		Ticket: issueNumber, Origin: driver.StageReview,
		AutonomousDecision: driver.AutonomousDecision{Decision: "d", Chosen: "c", Discarded: "x", Reason: "r"},
	})

	require.Nil(t, w.published(t).Decisions, "the decisions of the first start are unknown, so the count is too")
}

func TestSummary_RecordsTheDecisionsInTheResumeOfThisStart(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "breakdown", []int{101}, 2)

	implemented := driver.RecordedDecision{
		Ticket: 101, Origin: driver.StageImplementation,
		AutonomousDecision: driver.AutonomousDecision{Decision: "d1", Chosen: "c1", Discarded: "x1", Reason: "r1"},
	}
	integrated := driver.RecordedDecision{
		Ticket: 101, Origin: driver.StageIntegration,
		AutonomousDecision: driver.AutonomousDecision{Decision: "d2", Chosen: "c2", Discarded: "x2", Reason: "r2"},
	}

	w.summary.Decided(implemented, integrated)

	require.Equal(t, []driver.RunDecision{
		{Resume: 2, RecordedDecision: implemented},
		{Resume: 2, RecordedDecision: integrated},
	}, w.published(t).Decisions)
}

func TestSummary_AccumulatesThePreviousRunSummary(t *testing.T) {
	t.Parallel()
	gh := githubWithIssue()
	first := newSummaryWorld(t, gh, "direct", []int{issueNumber}, 0)
	first.summary.AttemptEnded(driver.RunAttempt{Stage: driver.StageImplementation, Attempt: 1, Role: driver.RoleImplementer, Outcome: "blocked"})
	first.summary.TokensSpent(driver.RoleImplementer, "claude", "opus", 0, 1, cachedTokens(1, 2, 3, 4))
	first.summary.Reviewed(0, driver.ReviewerFinding{Axis: "spec", File: "a.go", Summary: "s"})
	first.summary.Exited(driver.StopErr(driver.StageImplementation, "blocked"))
	before := first.published(t)

	second := newSummaryWorld(t, gh, "breakdown", []int{101}, -1)
	second.summary.AttemptEnded(driver.RunAttempt{Stage: driver.StageImplementation, Resume: 1, Attempt: 1, Role: driver.RoleImplementer, Outcome: "ok"})
	second.summary.TokensSpent(driver.RoleImplementer, "claude", "opus", 1, 1, cachedTokens(10, 20, 30, 40))
	got := second.published(t)

	require.Equal(t, 1, second.claimed, "the Resumes of the previous Run Summary plus one")
	require.Equal(t, 1, got.Resumes)
	require.Equal(t, "breakdown", got.Mode, "the mode of this start")
	require.Equal(t, []int{101}, got.Tickets, "the tickets of this start")
	require.True(t, got.StartedAt.Equal(before.StartedAt), "keeps the first start")
	require.Equal(t, append(before.Attempts, driver.RunAttempt{
		Stage: driver.StageImplementation, Resume: 1, Attempt: 1, Role: driver.RoleImplementer, Outcome: "ok",
	}), got.Attempts)
	require.Equal(t, 1, got.Blocked)
	require.Equal(t, []driver.RunTokens{{Role: driver.RoleImplementer, Runtime: "claude", Model: "opus", TokenCounts: driver.TokenCounts{
		UncachedInput: new(11), CacheWrite: new(22), CacheRead: new(33), Output: new(44),
	}}}, got.Tokens)
	require.Equal(t, before.ReviewFindings, got.ReviewFindings)
	require.Equal(t, before.Findings, got.Findings)
	require.Equal(t, before.Exits, got.Exits)
	require.Empty(t, got.Warnings)
}

func TestSummary_RecordsTheResumeTheDriverClaims(t *testing.T) {
	t.Parallel()
	gh := githubWithIssue()
	newSummaryWorld(t, gh, "direct", []int{issueNumber}, 0).published(t)

	w := newSummaryWorld(t, gh, "direct", []int{issueNumber}, 4)

	require.Equal(t, 1, w.claimed)
	require.Equal(t, 4, w.published(t).Resumes, "the folders of attempts/ decide the Resume, not the Run Summary")
}

func TestSummary_StartsOverWithAWarningIfThePreviousOneCannotBeRead(t *testing.T) {
	t.Parallel()
	gh := githubWithIssue()
	require.NoError(t, gh.UpsertComment(t.Context(), issueNumber, driver.SummaryMarker, driver.SummaryMarker+"\nroto, sin JSON"))

	w := newSummaryWorld(t, gh, "direct", []int{issueNumber}, 3)
	got := w.published(t)

	require.Equal(t, 0, w.claimed, "starts over")
	require.Equal(t, 3, got.Resumes, "the Resume the Driver claims")
	require.Empty(t, got.Attempts)
	require.Len(t, got.Warnings, 1)
	require.Contains(t, got.Warnings[0], "no se pudo leer el Run Summary anterior (no tiene el bloque JSON)")
	require.Contains(t, logLineOf(t, w.log.String(), "Run Summary anterior"), "level=WARN")
}

func TestSummary_ConcurrentEventsLoseNone(t *testing.T) {
	t.Parallel()
	w := newSummaryWorld(t, githubWithIssue(), "breakdown", []int{}, 0)
	const n = 50
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			outcome := driver.OutcomeBlocked
			if i%2 == 1 {
				outcome = driver.OutcomeOpenQuestion
			}
			w.summary.AttemptEnded(driver.RunAttempt{Stage: driver.StageImplementation, Ticket: 100 + i, Attempt: 1, Role: driver.RoleImplementer, Outcome: outcome})
			w.summary.TokensSpent(driver.RoleImplementer, "claude", "opus", 0, 1, cachedTokens(1, 1, 1, 1))
			w.summary.Reviewed(0, driver.ReviewerFinding{Axis: "spec", File: "a.go", Summary: "s"})
			w.summary.CorrectionStarted()
			w.summary.TicketAsked(100+i, driver.RunQuestion{Question: "¿?", Recommendation: "Sí.", Reason: "doubt"})
			w.summary.Warn(fmt.Sprintf("aviso %d", i))
			w.summary.TicketsPublished(100 + i)
			w.summary.Exited(driver.StopErr(driver.StageImplementation, driver.ExitBlocked))
			w.summary.Publish(t.Context())
		})
	}
	wg.Wait()

	got := w.published(t)

	require.Len(t, got.Attempts, n)
	require.Equal(t, n/2, got.Blocked)
	require.Equal(t, n/2, got.OpenQuestions)
	require.Len(t, got.Exits, n)
	require.Len(t, got.Tickets, 1, "the tickets of one of the events, whole")
	require.GreaterOrEqual(t, got.Tickets[0], 100)
	require.Equal(t, []driver.RunTokens{{Role: driver.RoleImplementer, Runtime: "claude", Model: "opus", TokenCounts: driver.TokenCounts{
		UncachedInput: new(n), CacheWrite: new(n), CacheRead: new(n), Output: new(n),
	}}}, got.Tokens)
	require.Equal(t, n, got.Findings["spec"])
	require.Len(t, got.ReviewFindings, n)
	require.Equal(t, n, got.CorrectionRounds)
	require.Len(t, got.Questions, n)
	require.Len(t, got.Warnings, n)
}

// logLineOf returns the line of log that contains every piece.
func logLineOf(t *testing.T, log string, pieces ...string) string {
	t.Helper()
	for line := range strings.Lines(log) {
		match := true
		for _, p := range pieces {
			if !strings.Contains(line, p) {
				match = false
			}
		}
		if match {
			return line
		}
	}
	require.Failf(t, "no line of the log has the pieces", "%v in:\n%s", pieces, log)
	return ""
}
