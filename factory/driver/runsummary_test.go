package driver_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
)

func TestParseRunSummary_ReadsTheCommentTheDriverWrites(t *testing.T) {
	t.Parallel()
	want := driver.RunSummary{
		Issue:     7,
		StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		Resumes:   1,
		Exits: []driver.RunExit{
			{Stage: driver.StageImplementation, Cause: "open_question"},
			{Stage: driver.StagePR, Cause: "pr_ready"},
		},
		Tokens: []driver.RunTokens{
			{Role: driver.RoleImplementer, Runtime: "claude", Model: "opus", TokenCounts: driver.TokenCounts{
				UncachedInput: new(100), CacheWrite: new(10), CacheRead: new(1000), Output: new(50),
			}},
			{Role: driver.RoleReviewer, Runtime: "claude", Model: "opus", TokenCounts: driver.TokenCounts{
				UncachedInput: new(9), Output: new(9),
			}},
		},
	}

	body, err := want.Comment()
	require.NoError(t, err)
	require.Contains(t, body, driver.SummaryMarker)

	got, err := driver.ParseRunSummary(body)

	require.NoError(t, err)
	require.Equal(t, want, got)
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

func TestParseRunSummary_RejectsABodyWithoutTheJSON(t *testing.T) {
	t.Parallel()

	_, err := driver.ParseRunSummary(driver.SummaryMarker + "\n## Run Summary\n\nsin JSON\n")

	require.ErrorContains(t, err, "no tiene el bloque JSON")
}
