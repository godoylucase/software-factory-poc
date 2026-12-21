package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/stats"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// validConfig is a factory.json the Driver accepts, for acme/app.
const validConfig = `{
  "github": {"executable": "gh", "repo": "acme/app", "base_branch": "trunk"},
  "runtimes": {"claude": {"executable": "claude"}},
  "roles": {
    "implementer": {"claude": {"model": "m", "effort": "medium", "timeout": "60m"}},
    "reviewer": {"claude": {"model": "m", "effort": "high", "timeout": "45m"}},
    "pr_writer": {"claude": {"model": "m", "effort": "medium", "timeout": "15m"}}
  },
  "gate": {"failure_log_lines": 80}
}`

// writeConfig writes validConfig in a temporary directory and returns its
// path.
func writeConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "factory.json")
	require.NoError(t, os.WriteFile(path, []byte(validConfig), 0o600))
	return path
}

// startedGitHub is a GitHub with one Run, of issue 5, started on startedAt
// and merged without Interventions.
type startedGitHub struct {
	startedAt time.Time
}

func (g startedGitHub) CommentsWithMarker(context.Context, string) ([]stats.Comment, error) {
	body, err := driver.RunSummary{
		Mode: "direct", Issue: 5, StartedAt: g.startedAt,
		Exits: []driver.RunExit{{Stage: driver.StagePR, Cause: "pr_ready"}},
	}.Comment()
	if err != nil {
		return nil, err
	}
	return []stats.Comment{{Issue: 5, Body: body}}, nil
}

func (startedGitHub) LastPullRequest(context.Context, string) (stats.PullRequest, bool, error) {
	return stats.PullRequest{Number: 6, State: stats.PullRequestMerged}, true, nil
}

func (startedGitHub) Issue(_ context.Context, number int) (driver.Issue, error) {
	return driver.Issue{Number: number, State: driver.StateClosed}, nil
}

func (startedGitHub) PullRequestCommits(context.Context, int) ([]stats.Commit, error) {
	return nil, nil
}

func TestRun_PrintsTheMeasurement(t *testing.T) {
	t.Parallel()
	var built driver.GitHubConfig
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-config", writeConfig(t)}, &stdout, &stderr, func(cfg driver.GitHubConfig) stats.GitHub {
		built = cfg
		return startedGitHub{startedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	})

	require.Equal(t, 0, code, stderr.String())
	require.Equal(t, "acme/app", built.Repo)
	require.Contains(t, stdout.String(), "Autonomous Runs: 1 de 1 Runs terminados (100%).")
}

// cachedGitHub is startedGitHub with the id and the updated_at of its
// comment, so the cache can keep its Run.
type cachedGitHub struct{ startedGitHub }

func (g cachedGitHub) CommentsWithMarker(ctx context.Context, marker string) ([]stats.Comment, error) {
	comments, err := g.startedGitHub.CommentsWithMarker(ctx, marker)
	for i := range comments {
		comments[i].ID = int64(100 + i)
		comments[i].UpdatedAt = "2026-12-01T10:00:00Z"
	}
	return comments, err
}

func TestRun_KeepsTheCacheInTheFactoryFolderOfTheCheckout(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-config", writeConfig(t), "-dir", checkout}, &stdout, &stderr,
		func(driver.GitHubConfig) stats.GitHub {
			return cachedGitHub{startedGitHub{startedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}}
		})

	require.Equal(t, 0, code, stderr.String())
	require.FileExists(t, filepath.Join(workspace.StatsDir(checkout), stats.CacheFile))
}

func TestRun_WarnsInStderrWhenTheCacheCannotBeWritten(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	// .factory is a file, so the folder of the cache cannot be created.
	require.NoError(t, os.WriteFile(filepath.Join(checkout, ".factory"), nil, 0o600))
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-config", writeConfig(t), "-dir", checkout}, &stdout, &stderr,
		func(driver.GitHubConfig) stats.GitHub {
			return cachedGitHub{startedGitHub{startedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}}
		})

	require.Equal(t, 0, code)
	require.Contains(t, stdout.String(), "Autonomous Runs: 1 de 1 Runs terminados (100%).")
	require.Contains(t, stderr.String(), "factory-stats: no se pudo guardar la caché")
}

func TestRun_SinceLeavesOutTheRunsThatStartedBefore(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	gh := func(driver.GitHubConfig) stats.GitHub {
		return startedGitHub{startedAt: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)}
	}

	code := run(t.Context(), []string{"-config", writeConfig(t), "-since", "2026-06-01"}, &stdout, &stderr, gh)

	require.Equal(t, 0, code, stderr.String())
	require.Contains(t, stdout.String(), "Autonomous Runs: 0 de 0 Runs terminados")
}

// TestRun_SinceIsADayInUTC changes time.Local, so it does not run in
// parallel: the parallel tests of the package wait until it ends.
//
//nolint:paralleltest // it changes time.Local
func TestRun_SinceIsADayInUTC(t *testing.T) {
	tests := []struct {
		name string
		// local is the time zone of the machine.
		local     *time.Location
		startedAt time.Time
		want      string
	}{
		{
			name:      "the first second of the day in UTC is in, west of UTC",
			local:     time.FixedZone("UTC-3", -3*60*60),
			startedAt: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
			want:      "Autonomous Runs: 1 de 1 Runs terminados (100%).",
		},
		{
			name:      "the last second of the day before in UTC is out, east of UTC",
			local:     time.FixedZone("UTC+3", 3*60*60),
			startedAt: time.Date(2026, 5, 31, 23, 59, 59, 0, time.UTC),
			want:      "Autonomous Runs: 0 de 0 Runs terminados",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			local := time.Local
			time.Local = tt.local
			t.Cleanup(func() { time.Local = local })
			var stdout, stderr bytes.Buffer
			gh := func(driver.GitHubConfig) stats.GitHub { return startedGitHub{startedAt: tt.startedAt} }

			code := run(t.Context(), []string{"-config", writeConfig(t), "-since", "2026-06-01"}, &stdout, &stderr, gh)

			require.Equal(t, 0, code, stderr.String())
			require.Contains(t, stdout.String(), tt.want)
		})
	}
}

func TestRun_AMisspelledSinceStopsWithTheUsageWithoutAskingGitHub(t *testing.T) {
	t.Parallel()

	for _, since := range []string{"2026-13-01", "08/12/2026", "2026-12-8", "ayer"} {
		t.Run(since, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			asked := false

			code := run(t.Context(), []string{"-config", writeConfig(t), "-since", since}, &stdout, &stderr,
				func(driver.GitHubConfig) stats.GitHub {
					asked = true
					return startedGitHub{}
				})

			require.Equal(t, 2, code)
			require.Contains(t, stderr.String(), usage)
			require.False(t, asked, "no consulta GitHub")
			require.Empty(t, stdout.String())
		})
	}
}

func TestRun_FailsWhenItCannotListTheComments(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer

	code := run(t.Context(), []string{"-config", writeConfig(t)}, &stdout, &stderr,
		func(driver.GitHubConfig) stats.GitHub { return failingGitHub{} })

	require.Equal(t, 1, code)
	require.Contains(t, stderr.String(), "factory-stats: no se pudieron listar los comentarios del repo")
}

// failingGitHub cannot list the comments of the repository.
type failingGitHub struct{ startedGitHub }

func (failingGitHub) CommentsWithMarker(context.Context, string) ([]stats.Comment, error) {
	return nil, os.ErrDeadlineExceeded
}
