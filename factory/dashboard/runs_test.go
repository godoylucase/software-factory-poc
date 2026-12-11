package dashboard_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

func TestReadRuns_ShowsWhatIsMissingAsUnknown(t *testing.T) {
	t.Parallel()

	tests := map[string]func(t *testing.T, checkout string){
		"a folder without driver.log": func(t *testing.T, checkout string) {
			t.Helper()
			writeAudit(t, checkout, 42, workspace.TicketsFile, "{}")
		},
		"an empty driver.log": func(t *testing.T, checkout string) {
			t.Helper()
			writeAudit(t, checkout, 42, workspace.LogFile, "")
		},
		"a driver.log of another format": func(t *testing.T, checkout string) {
			t.Helper()
			writeAudit(t, checkout, 42, workspace.LogFile, "arranca el Run\nlisto\n")
		},
		"a driver.log it cannot read": func(t *testing.T, checkout string) {
			t.Helper()
			writeLog(t, checkout, 42, t0, preflightOK, prReady)
			unreadable(t, workspace.ForIssue(checkout, 42).Log())
		},
		"a folder it cannot read": func(t *testing.T, checkout string) {
			t.Helper()
			writeLog(t, checkout, 42, t0, preflightOK, prReady)
			unreadable(t, issueDir(checkout, 42))
		},
	}
	for name, arrange := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			checkout := t.TempDir()
			arrange(t, checkout)

			runs := dashboard.ReadRuns(t.Context(), checkout)

			require.Len(t, runs, 1)
			require.Equal(t, 42, runs[0].Issue)
			require.Equal(t, "sin datos", runs[0].Status.String())
			require.True(t, runs[0].LastActivity.IsZero())
			require.Empty(t, runs[0].LastEvent)
		})
	}
}

func TestReadRuns_SkipsTheLinesItCannotParse(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, stopped)
	path := workspace.ForIssue(checkout, 42).Log()
	content, err := os.ReadFile(path) //nolint:gosec // a file of the test
	require.NoError(t, err)
	writeAudit(t, checkout, 42, workspace.LogFile, "una línea vieja\n"+string(content)+"time=no-es-una-hora level=INFO msg=x\n")

	runs := dashboard.ReadRuns(t.Context(), checkout)

	require.Len(t, runs, 1)
	require.Equal(t, "frenado", runs[0].Status.String())
}

func TestReadRuns_PutsTheRunsWithoutDataBeforeTheFinishedOnes(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 1, t0, preflightOK, prReady)
	writeAudit(t, checkout, 2, workspace.TicketsFile, "{}")
	writeLog(t, checkout, 3, t0, preflightOK, stopped)

	runs := dashboard.ReadRuns(t.Context(), checkout)

	require.Len(t, runs, 3)
	require.Equal(t, []int{3, 2, 1}, []int{runs[0].Issue, runs[1].Issue, runs[2].Issue})
}

func TestReadRuns_OnlyListsTheFoldersOfAnIssue(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, prReady)
	require.NoError(t, os.MkdirAll(filepath.Join(workspace.Root(checkout), "issue-abc"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(workspace.Root(checkout), "issue-0"), 0o750))
	require.NoError(t, os.MkdirAll(filepath.Join(workspace.Root(checkout), "otra"), 0o750))
	require.NoError(t, os.WriteFile(filepath.Join(workspace.Root(checkout), "issue-7"), nil, 0o600))

	runs := dashboard.ReadRuns(t.Context(), checkout)

	require.Len(t, runs, 1)
	require.Equal(t, 42, runs[0].Issue)
}

func TestReadRuns_IsEmptyWithoutDotFactory(t *testing.T) {
	t.Parallel()

	require.Empty(t, dashboard.ReadRuns(t.Context(), t.TempDir()))
}

func TestReadRuns_IsEmptyWhenItCannotReadDotFactory(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, prReady)
	unreadable(t, workspace.Root(checkout))

	require.Empty(t, dashboard.ReadRuns(t.Context(), checkout))
}
