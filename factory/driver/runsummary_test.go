package driver_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

// fullRunSummary is a Run Summary with every field filled in: the one of
// testdata/run_summary.golden.
func fullRunSummary() driver.RunSummary {
	return driver.RunSummary{
		Mode:    "breakdown",
		Issue:   7,
		Tickets: []int{101, 102},
		Attempts: []driver.RunAttempt{
			{
				Stage: driver.StageImplementation, Ticket: 101, Attempt: 1, Role: driver.RoleImplementer,
				Outcome: driver.OutcomeFailed, Cause: driver.CauseGate, Target: "factory-gate",
				Seconds: new(int64(95)), Turns: new(12), Tools: map[string]int{"Bash": 4, "Edit": 2},
			},
			{
				Stage: driver.StageImplementation, Ticket: 102, Attempt: 1, Role: driver.RoleImplementer, Outcome: driver.OutcomeOpenQuestion,
				Seconds: new(int64(40)),
			},
			// An Attempt of a previous Driver, which did not record them.
			{Stage: driver.StageReview, Resume: 1, Attempt: 1, Role: driver.RoleReviewer, Outcome: driver.OutcomeOK},
		},
		Gates: []driver.RunGate{
			{Stage: driver.StageImplementation, Ticket: 101, Attempt: 1, Seconds: 30, Outcome: driver.OutcomeFailed, Target: "factory-gate"},
			{Stage: driver.StagePR, Resume: 1, Seconds: 31, Outcome: driver.OutcomeOK},
		},
		Stages: []driver.RunStage{
			{Stage: driver.StageImplementation, Seconds: 95},
			{Stage: driver.StageReview, Resume: 1, Seconds: 125},
		},
		OpenQuestions: 1,
		Questions: []driver.RunQuestions{{Ticket: 102, Questions: []driver.RunQuestion{
			{Question: "¿Qué devuelve?", Recommendation: "Un error.", Reason: "doubt"},
			{Question: "¿Y sin issue?", Recommendation: "Lo mismo.", Reason: "contradiction"},
		}}},
		Decisions: []driver.RunDecision{
			{RecordedDecision: driver.RecordedDecision{Ticket: 101, Origin: driver.StageImplementation, AutonomousDecision: driver.AutonomousDecision{
				Decision: "nombre del flag", Chosen: "--dry", Discarded: "--noop", Reason: "es el de make",
			}}},
			{RecordedDecision: driver.RecordedDecision{Ticket: 101, Origin: driver.StageIntegration, AutonomousDecision: driver.AutonomousDecision{
				Decision: "orden", Chosen: "el de a", Discarded: "el de b", Reason: "a ya estaba.",
			}}},
			{Resume: 1, RecordedDecision: driver.RecordedDecision{Ticket: 7, Origin: driver.StageReview, AutonomousDecision: driver.AutonomousDecision{
				Decision: "mensaje", Chosen: "en español", Discarded: "en inglés", Reason: "lo pide AGENTS.md",
			}}},
		},
		Findings:         map[string]int{"standards": 1, "spec": 1},
		CorrectionRounds: 1,
		ReviewFindings: []driver.RunFinding{
			{Resume: 1, Axis: "standards", File: "a.go", Line: new(3), Summary: "nombre"},
			{Resume: 1, Axis: "spec", File: "b.go", Summary: "falta un test"},
		},
		Tokens: []driver.RunTokens{
			{Role: driver.RoleImplementer, Runtime: "claude", Model: "opus", TokenCounts: driver.TokenCounts{
				UncachedInput: new(100), CacheWrite: new(10), CacheRead: new(1000), Output: new(50),
			}},
			{Role: driver.RoleReviewer, Runtime: "claude", Model: "opus"},
		},
		Resumes: 1,
		Exits: []driver.RunExit{
			// An exit of a previous Driver, which did not record its times.
			{Stage: driver.StageImplementation, Cause: driver.ExitCause(driver.CauseGate), Target: "factory-gate"},
			{
				Stage: driver.StagePR, Cause: driver.ExitPRReady,
				StartedAt: new(time.Date(2026, 12, 1, 10, 50, 0, 0, time.UTC)), ExitedAt: new(time.Date(2026, 12, 1, 11, 2, 5, 0, time.UTC)),
			},
		},
		StartedAt:        time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		WallClockSeconds: new(int64(3725)),
		Warnings:         []string{"un aviso"},
	}
}

func TestRunSummary_TheCommentKeepsItsTextAndItsJSON(t *testing.T) {
	t.Parallel()
	// The golden file is written by hand: the names of the JSON, their order
	// and the readable block are what the Run Summaries already published
	// have, and what the Dashboard reads.
	want, err := os.ReadFile(filepath.Join("testdata", "run_summary.golden"))
	require.NoError(t, err)

	got, err := fullRunSummary().Comment()

	require.NoError(t, err)
	require.Equal(t, string(want), got)
}

func TestParseRunSummary_ReadsTheCommentTheDriverWrites(t *testing.T) {
	t.Parallel()
	want := fullRunSummary()

	body, err := want.Comment()
	require.NoError(t, err)
	require.Contains(t, body, driver.SummaryMarker)

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Equal(t, want, got)
}

func TestParseRunSummary_TheFindingsOfAPreviousDriverWithoutThemAreUnknown(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		reviewFindings string
		wantUnknown    bool
	}{
		"without review_findings":      {reviewFindings: "", wantUnknown: true},
		"with review_findings in null": {reviewFindings: `,"review_findings":null`, wantUnknown: true},
		"with review_findings empty":   {reviewFindings: `,"review_findings":[]`, wantUnknown: false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			body := driver.SummaryMarker + "\n```json\n" +
				`{"mode":"direct","issue":1,"started_at":"2026-12-01T10:00:00Z"` + tt.reviewFindings + "}\n```\n"

			got, err := driver.ParseRunSummary(body)

			require.NoError(t, err)
			require.Equal(t, tt.wantUnknown, got.ReviewFindingsUnknown)
			require.Equal(t, []driver.RunFinding{}, got.ReviewFindings)
		})
	}
}

func TestParseRunSummary_TheTimesOfAPreviousDriverWithoutThemAreNull(t *testing.T) {
	t.Parallel()
	body := driver.SummaryMarker + "\n```json\n" +
		`{"mode":"direct","issue":1,"started_at":"2026-12-01T10:00:00Z",` +
		`"attempts":[{"stage":"implementation","resume":0,"attempt":1,"role":"implementer","outcome":"ok"}],` +
		`"exits":[{"stage":"pr","cause":"pr_ready"}]}` + "\n```\n"

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Nil(t, got.Gates, "the Gates are unknown")
	require.Nil(t, got.Stages, "the Stages are unknown")
	require.Equal(t, []driver.RunAttempt{{Stage: driver.StageImplementation, Attempt: 1, Role: driver.RoleImplementer, Outcome: driver.OutcomeOK}},
		got.Attempts, "the duration, the turns and the tools in null")
	require.Equal(t, []driver.RunExit{{Stage: driver.StagePR, Cause: driver.ExitPRReady}}, got.Exits, "the times of the exit in null")
}

func TestParseRunSummary_ReadsTheQuestionsOfAPreviousDriverWithoutRecommendationNorReason(t *testing.T) {
	t.Parallel()
	// A previous Driver wrote each question as text, without what the
	// Implementer recommends nor why it asks.
	body := driver.SummaryMarker + "\n```json\n" +
		`{"mode":"breakdown","issue":7,"started_at":"2026-12-01T10:00:00Z",` +
		`"questions":[{"ticket":102,"questions":["¿Qué devuelve?","¿Y sin issue?"]}]}` + "\n```\n"

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Equal(t, []driver.RunQuestions{{Ticket: 102, Questions: []driver.RunQuestion{
		{Question: "¿Qué devuelve?"}, {Question: "¿Y sin issue?"},
	}}}, got.Questions)
	comment, err := got.Comment()
	require.NoError(t, err)
	require.Contains(t, comment, "- #102: **¿Qué devuelve?**\n- #102: **¿Y sin issue?**\n", "without recommendation nor reason")
	require.NotContains(t, comment, `"recommendation"`, "the unknown data are not written")
}

func TestParseRunSummary_TheDecisionsOfAPreviousDriverWithoutThemAreUnknown(t *testing.T) {
	t.Parallel()
	// A previous Driver did not record the Autonomous Decisions, and wrote
	// its questions as text.
	body := driver.SummaryMarker + "\n```json\n" +
		`{"mode":"breakdown","issue":7,"started_at":"2026-12-01T10:00:00Z",` +
		`"questions":[{"ticket":102,"questions":["¿Qué devuelve?"]}]}` + "\n```\n"

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Nil(t, got.Decisions, "unknown, not none")
	require.Equal(t, []driver.RunQuestions{{Ticket: 102, Questions: []driver.RunQuestion{{Question: "¿Qué devuelve?"}}}}, got.Questions)
	comment, err := got.Comment()
	require.NoError(t, err)
	require.Contains(t, comment, "### Autonomous Decisions\n\nSin registrar: el Run Summary es de un Driver anterior.\n\n")
	require.Contains(t, comment, `"decisions": null`, "stays unknown")
}

func TestParseRunSummary_MarksTheRowsOfADriverThatDidNotSplitTheInput(t *testing.T) {
	t.Parallel()
	// A previous Driver wrote the whole input in input; the current one
	// cannot write it.
	body := driver.SummaryMarker + "\n```json\n" +
		`{"mode":"direct","issue":1,"started_at":"2026-12-01T10:00:00Z","tokens":[` +
		`{"role":"implementer","runtime":"claude","model":"opus","input":1000,"output":200}]}` + "\n```\n"

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Len(t, got.Tokens, 1)
	require.True(t, got.Tokens[0].Unsplit)
	require.Nil(t, got.Tokens[0].UncachedInput)
}

func TestParseRunSummary_RejectsWhatIsNotTheRunSummaryOfARun(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		body    string
		wantErr string
	}{
		"without the JSON block": {
			body:    driver.SummaryMarker + "\n## Run Summary\n\nsin JSON\n",
			wantErr: "no tiene el bloque JSON",
		},
		"with the JSON block unclosed": {
			body:    driver.SummaryMarker + "\n```json\n{\"mode\":\"direct\"}",
			wantErr: "el bloque JSON no cierra",
		},
		"with the JSON unreadable": {
			body:    driver.SummaryMarker + "\n```json\n{roto\n```\n",
			wantErr: "el JSON es ilegible",
		},
		"without mode": {
			body:    driver.SummaryMarker + "\n```json\n" + `{"issue":1,"started_at":"2026-12-01T10:00:00Z"}` + "\n```\n",
			wantErr: "no es el Run Summary de un Run",
		},
		"with a mode that is not one": {
			body:    driver.SummaryMarker + "\n```json\n" + `{"mode":"otro","issue":1,"started_at":"2026-12-01T10:00:00Z"}` + "\n```\n",
			wantErr: "no es el Run Summary de un Run",
		},
		"without started_at": {
			body:    driver.SummaryMarker + "\n```json\n" + `{"mode":"direct","issue":1}` + "\n```\n",
			wantErr: "no es el Run Summary de un Run",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := driver.ParseRunSummary(tt.body)

			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestParseRunSummary_ReadsWhatItLacksAsEmpty(t *testing.T) {
	t.Parallel()
	body := driver.SummaryMarker + "\n```json\n" + `{"mode":"direct","issue":1,"started_at":"2026-12-01T10:00:00Z"}` + "\n```\n"

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Equal(t, driver.RunSummary{
		Mode:                  "direct",
		Issue:                 1,
		Tickets:               []int{},
		Attempts:              []driver.RunAttempt{},
		Questions:             []driver.RunQuestions{},
		Findings:              map[string]int{"standards": 0, "spec": 0},
		ReviewFindings:        []driver.RunFinding{},
		ReviewFindingsUnknown: true,
		Tokens:                []driver.RunTokens{},
		Exits:                 []driver.RunExit{},
		StartedAt:             time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		Warnings:              []string{},
	}, got)
}
