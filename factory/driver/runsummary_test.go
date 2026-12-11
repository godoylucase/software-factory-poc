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
			},
			{Stage: driver.StageImplementation, Ticket: 102, Attempt: 1, Role: driver.RoleImplementer, Outcome: driver.OutcomeOpenQuestion},
			{Stage: driver.StageReview, Resume: 1, Attempt: 1, Role: driver.RoleReviewer, Outcome: driver.OutcomeOK},
		},
		OpenQuestions:    1,
		Questions:        []driver.RunQuestions{{Ticket: 102, Questions: []string{"¿Qué devuelve?", "¿Y sin issue?"}}},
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
			{Stage: driver.StageImplementation, Cause: driver.ExitCause(driver.CauseGate), Target: "factory-gate"},
			{Stage: driver.StagePR, Cause: driver.ExitPRReady},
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
