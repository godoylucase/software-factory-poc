package stats_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/stats"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// reportWithCache runs the measurement on gh with opts and returns what it
// prints and what it warns.
func reportWithCache(t *testing.T, gh *fakeGitHub, opts stats.Options) (string, string) {
	t.Helper()
	var out, warnings bytes.Buffer
	opts.Warnings = &warnings
	require.NoError(t, stats.Report(t.Context(), gh, opts, &out))
	return out.String(), warnings.String()
}

// mergedWithOwnCommit adds to gh the Run of issue 10, with one Resume, an own
// commit and its PR #20 merged, and the Run of issue 11, merged without
// Interventions.
func mergedWithOwnCommit(gh *fakeGitHub) {
	gh.run(10, summary(day, 1, "gate", "pr_ready"), merged(20))
	gh.commits[20] = []stats.Commit{driverCommit("aaaaaaaaaa", 10), ownCommit("bbbbbbbbbb", "arreglo a mano")}
	gh.run(11, summaryWithTokens(tokens("implementer", "claude", "opus", new(10), new(20), new(30), new(40))), merged(21))
	gh.commits[21] = []stats.Commit{driverCommit("dddddddddd", 11)}
}

func TestReport_CacheDoesNotAskAgainForAMergedRun(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	mergedWithOwnCommit(gh)
	withoutCache := report(t, gh, stats.Options{})
	opts := stats.Options{CacheDir: t.TempDir()}
	first, warnings := reportWithCache(t, gh, opts)
	require.Empty(t, warnings)
	gh.calls = 0

	second, warnings := reportWithCache(t, gh, opts)

	require.Empty(t, warnings)
	require.Equal(t, 1, gh.calls, "solo lista los comentarios")
	require.Equal(t, withoutCache, first)
	require.Equal(t, withoutCache, second)
	require.Contains(t, second, "- #10 (PR #20): Resume 1 (gate), commit propio bbbbbbb\n")
}

func TestReport_CacheMeasuresAgainWhatCanChange(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "gate"), open(20))
	gh.run(11, summary(day, 0, "pr_ready"), closed(21))
	gh.run(12, summary(day, 0, "blocked"), noPR)
	opts := stats.Options{CacheDir: t.TempDir()}
	_, warnings := reportWithCache(t, gh, opts)
	require.Empty(t, warnings)
	gh.calls = 0

	_, _ = reportWithCache(t, gh, opts)

	// The comments, the PR of each Run, the commits of the closed PR and
	// the issue without PR.
	require.Equal(t, 6, gh.calls)

	gh.prs[workspace.RunBranch(10)] = merged(20)
	out, _ := reportWithCache(t, gh, opts)
	require.Contains(t, out, "Autonomous Runs: 1 de 2 Runs terminados")
	gh.calls = 0

	again, _ := reportWithCache(t, gh, opts)

	require.Equal(t, out, again)
	require.Equal(t, 5, gh.calls, "el Run #10, ya mergeado, no se vuelve a pedir")
}

func TestReport_CacheMeasuresAgainAnUpdatedRunSummary(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "pr_ready"), merged(20))
	opts := stats.Options{CacheDir: t.TempDir()}
	first, _ := reportWithCache(t, gh, opts)
	require.Contains(t, first, "Autonomous Runs: 1 de 1 Runs terminados (100%).")
	gh.commits[20] = []stats.Commit{ownCommit("cccccccccc", "arreglo a mano")}
	gh.edit(10, summary(day, 1, "gate", "pr_ready"), "2026-12-02T10:00:00Z")

	out, _ := reportWithCache(t, gh, opts)

	require.Contains(t, out, "- #10 (PR #20): Resume 1 (gate), commit propio ccccccc\n")
	require.Equal(t, report(t, gh, stats.Options{}), out)
}

func TestReport_CacheDoesNotKeepAMeasurementWithWarnings(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "pr_ready"), merged(20))
	gh.commits[20] = []stats.Commit{{
		SHA:     "1234567890abcdef1234567890abcdef12345678",
		Parents: []string{"abcdef1234567890abcdef1234567890abcdef12", "fedcba0987654321fedcba0987654321fedcba09"},
		Message: "Merge branch 'main' into " + workspace.RunBranch(10),
	}}
	opts := stats.Options{Dir: newRepo(t), CacheDir: t.TempDir()}
	first, _ := reportWithCache(t, gh, opts)
	require.Contains(t, first, "queda sin verificar")
	gh.calls = 0

	second, _ := reportWithCache(t, gh, opts)

	require.Equal(t, first, second)
	require.Equal(t, 3, gh.calls, "vuelve a pedir el PR y sus commits")
}

func TestReport_ABrokenCacheMeasuresFromGitHub(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		// cacheDir prepares the folder of the cache in tmp and returns it.
		cacheDir func(t *testing.T, tmp string) string
		want     string
	}{
		{
			name: "corrupt",
			cacheDir: func(t *testing.T, tmp string) string {
				t.Helper()
				require.NoError(t, os.WriteFile(filepath.Join(tmp, stats.CacheFile), []byte("{no es JSON"), 0o600))
				return tmp
			},
			want: "está rota",
		},
		{
			name: "of another version",
			cacheDir: func(t *testing.T, tmp string) string {
				t.Helper()
				body := `{"version":999,"runs":{"1000":{"updated_at":"2026-12-01T10:00:00Z","pr":99,"own_commits":[]}}}`
				require.NoError(t, os.WriteFile(filepath.Join(tmp, stats.CacheFile), []byte(body), 0o600))
				return tmp
			},
			want: "es de otra versión",
		},
		{
			name: "that cannot be written",
			cacheDir: func(t *testing.T, tmp string) string {
				t.Helper()
				file := filepath.Join(tmp, "un-archivo")
				require.NoError(t, os.WriteFile(file, nil, 0o600))
				return filepath.Join(file, "stats")
			},
			want: "no se pudo guardar la caché",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gh := newFakeGitHub(t)
			mergedWithOwnCommit(gh)
			want := report(t, gh, stats.Options{})

			out, warnings := reportWithCache(t, gh, stats.Options{CacheDir: tt.cacheDir(t, t.TempDir())})

			require.Equal(t, want, out)
			require.Contains(t, warnings, tt.want)
		})
	}
}

func TestReport_ACacheWrittenBeforeTheDecisionsReadsThemFromTheRunSummary(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	// The Run of #10 recorded its decisions and the one of #11 is of a
	// previous Driver; both are in a cache written before factory-stats
	// counted the decisions, as the comments 1000 and 1001.
	gh.run(10, withDecisions(summary(day, 0, "pr_ready"), 3), merged(20))
	gh.runBody(11, oldSummary(), merged(21))
	dir := t.TempDir()
	body := `{"version":1,"runs":{` +
		`"1000":{"updated_at":"2026-12-01T10:00:00Z","pr":20,"own_commits":[]},` +
		`"1001":{"updated_at":"2026-12-01T10:00:00Z","pr":21,"own_commits":[]}}}`
	require.NoError(t, os.WriteFile(filepath.Join(dir, stats.CacheFile), []byte(body), 0o600))

	out, warnings := reportWithCache(t, gh, stats.Options{CacheDir: dir})

	require.Empty(t, warnings)
	require.Equal(t, 1, gh.calls, "both Runs come from the cache")
	require.Contains(t, out, "Autonomous Decisions por Run terminado:\n"+
		"- #10: 3\n"+
		"- #11: desconocida, su Run Summary no las registra\n\n")
}

func TestReport_DeletingTheCacheChangesNothing(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	mergedWithOwnCommit(gh)
	dir := filepath.Join(t.TempDir(), "stats")
	opts := stats.Options{CacheDir: dir}
	_, _ = reportWithCache(t, gh, opts)
	gh.calls = 0
	cached, _ := reportWithCache(t, gh, opts)
	require.Equal(t, 1, gh.calls, "la segunda corrida sale de la caché")
	require.NoError(t, os.RemoveAll(dir))

	out, warnings := reportWithCache(t, gh, opts)

	require.Empty(t, warnings)
	require.Equal(t, cached, out)
	require.FileExists(t, filepath.Join(dir, stats.CacheFile))
}

func TestReport_CacheMeasuresAgainARunWithoutDataOrClosedWithoutPR(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 0, "pr_ready"), merged(20))
	gh.commitErrs[20] = errGitHubDown
	gh.run(11, summary(day, 0), merged(21))
	gh.run(12, summary(day, 0, "blocked"), noPR)
	gh.issues[12] = driver.StateClosed
	opts := stats.Options{CacheDir: t.TempDir()}
	first, warnings := reportWithCache(t, gh, opts)
	require.Empty(t, warnings)
	require.Contains(t, first, "- #10 sin datos")
	require.Contains(t, first, "- #11 sin datos")
	require.Contains(t, first, "- #12 (sin PR): issue cerrado sin PR\n")
	gh.calls = 0

	second, _ := reportWithCache(t, gh, opts)

	// The comments, the PR and the commits of #10, the PR of #11 and the PR
	// and the issue of #12.
	require.Equal(t, 6, gh.calls)
	require.Equal(t, first, second)

	delete(gh.commitErrs, 20)
	out, _ := reportWithCache(t, gh, opts)
	require.Equal(t, report(t, gh, stats.Options{}), out)
}

func TestReport_SinceFiltersTheSameWithCache(t *testing.T) {
	t.Parallel()
	gh := newFakeGitHub(t)
	gh.run(10, summary(day, 1, "gate", "pr_ready"), merged(20))
	gh.run(11, summary(day.AddDate(0, 0, 10), 0, "pr_ready"), merged(21))
	dir := t.TempDir()
	_, _ = reportWithCache(t, gh, stats.Options{CacheDir: dir})
	since := stats.Options{Since: day.AddDate(0, 0, 5)}
	want := report(t, gh, since)
	require.Contains(t, want, "Autonomous Runs: 1 de 1 Runs terminados (100%).")

	since.CacheDir = dir
	out, _ := reportWithCache(t, gh, since)

	require.Equal(t, want, out)
}
