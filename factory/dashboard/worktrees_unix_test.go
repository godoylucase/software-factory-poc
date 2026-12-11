//go:build unix && !aix && !solaris

package dashboard_test

import (
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
)

// newRepo makes a git repo with one commit in a temporary directory and
// returns its root, with the symbolic links resolved as git shows it.
func newRepo(t *testing.T) string {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	git(t, root, "init", "-q")
	git(t, root, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "init")
	return root
}

// addWorktree adds a worktree of the repo on a new branch and returns its
// path.
func addWorktree(t *testing.T, repo, name string) string {
	t.Helper()
	parent, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	path := filepath.Join(parent, name)
	git(t, repo, "worktree", "add", "-q", "-b", name, path)
	return path
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...) //nolint:gosec // git on a repo of the test, with the arguments of the test
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func TestReadRuns_ReadsTheDotFactoryOfEveryWorktree(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	other := addWorktree(t, repo, "other")
	writeLog(t, repo, 1, t0, preflightOK, prReady)
	writeLog(t, other, 2, t0, preflightOK, stopped)

	runs := dashboard.ReadRuns(t.Context(), repo)

	require.Equal(t, [][2]any{{2, "frenado"}, {1, "PR listo"}}, statuses(runs))
	require.Equal(t, other, runs[0].Worktree)
	require.Equal(t, repo, runs[1].Worktree)
}

func TestReadRuns_ReadsEveryWorktreeFromAnyOfThem(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	other := addWorktree(t, repo, "other")
	writeLog(t, repo, 1, t0, preflightOK, prReady)

	runs := dashboard.ReadRuns(t.Context(), other)

	require.Equal(t, [][2]any{{1, "PR listo"}}, statuses(runs))
	require.Equal(t, repo, runs[0].Worktree)
}

func TestReadRuns_GivesOneRunPerIssueWithTheLiveWorktree(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	live := addWorktree(t, repo, "live")
	recent := addWorktree(t, repo, "recent")
	// The most recent activity, but not alive.
	writeLog(t, recent, 42, t0.Add(time.Hour), preflightOK, stopped)
	writeLog(t, repo, 42, t0, preflightOK, prReady)
	writeLog(t, live, 42, t0, preflightOK, attemptOn)
	holdLock(t, live, 42)

	runs := dashboard.ReadRuns(t.Context(), repo)

	require.Equal(t, [][2]any{{42, "en curso"}}, statuses(runs))
	require.Equal(t, live, runs[0].Worktree)
	require.Len(t, runs[0].Others, 2)
	require.Equal(t, recent, runs[0].Others[0].Worktree, "the others, the most recent first")
	require.Equal(t, "frenado", runs[0].Others[0].Status.String())
	require.Equal(t, repo, runs[0].Others[1].Worktree)
	require.Equal(t, "PR listo", runs[0].Others[1].Status.String())
}

func TestReadRuns_WithoutALiveWorktreeGivesTheMostRecent(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	recent := addWorktree(t, repo, "recent")
	writeLog(t, repo, 42, t0, preflightOK, attemptOn, attemptOff, stopped)
	writeLog(t, recent, 42, t0.Add(time.Hour), preflightOK, prReady)

	runs := dashboard.ReadRuns(t.Context(), repo)

	require.Equal(t, [][2]any{{42, "PR listo"}}, statuses(runs))
	require.Equal(t, recent, runs[0].Worktree)
	require.Len(t, runs[0].Others, 1)
	require.Equal(t, repo, runs[0].Others[0].Worktree)
}

func TestReadRuns_SkipsTheWorktreesItCannotRead(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	gone := addWorktree(t, repo, "gone")
	addWorktree(t, repo, "without-dot-factory")
	other := addWorktree(t, repo, "other")
	writeLog(t, gone, 7, t0, preflightOK, prReady)
	require.NoError(t, os.RemoveAll(gone))
	writeLog(t, other, 42, t0, preflightOK, prReady)

	runs := dashboard.ReadRuns(t.Context(), repo)

	require.Equal(t, [][2]any{{42, "PR listo"}}, statuses(runs))
	require.Equal(t, other, runs[0].Worktree)
}

func TestHandler_ShowsOneRowPerIssueAndTheOtherWorktreesInTheSelectorOfItsDetail(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	recent := addWorktree(t, repo, "recent")
	writeLog(t, repo, 42, t0, preflightOK, stopped)
	writeLog(t, recent, 42, t0.Add(time.Hour), preflightOK, prReady)
	srv := newServer(t, repo)

	_, list := get(t, srv, "/runs", nil)
	_, detail := get(t, srv, "/issues/42", nil)

	require.Equal(t, [][2]string{{"42", "PR listo"}}, rows(t, list), "one row per issue, with the chosen worktree")
	require.Equal(t, 1, strings.Count(list, `href="/issues/42?worktree=`+url.QueryEscape(recent)+`"`))
	require.NotContains(t, list, "<select", "the selector is in the detail")
	option := func(wt string) string {
		return `<option value="/issues/42?worktree=` + url.QueryEscape(wt) + `" title="` + wt + `"`
	}
	require.Contains(t, detail, `<select class="worktree-select`)
	require.Contains(t, detail, option(recent)+` selected>recent · PR listo</option>`, "the shown worktree is chosen")
	require.Contains(t, detail, option(repo)+`>`+filepath.Base(repo)+` · frenado</option>`, "the other one waits in the selector, with its status")
}

func TestHandler_AddsWhatGitHubSaysToAnIssueInSeveralWorktrees(t *testing.T) {
	t.Parallel()
	repo := newRepo(t)
	recent := addWorktree(t, repo, "recent")
	writeConfig(t, repo, validConfig)
	writeLog(t, repo, 42, t0, preflightOK, stopped)
	writeLog(t, recent, 42, t0.Add(time.Hour), preflightOK, prReady)
	gh := newFakeGitHub()
	gh.label("needs-info", 42)
	gh.label("ready-for-agent", 4)
	srv := newServerWith(t, repo, gh)

	_, body := get(t, srv, "/runs", nil)

	require.Equal(t, [][2]string{
		{"42", "necesita respuesta"},
		{"4", "listo"},
	}, rows(t, body), "the issue gets what GitHub says in one row")
	require.Contains(t, body, ">sin carpeta</td>", "an issue of GitHub without folder has no worktree")
}
