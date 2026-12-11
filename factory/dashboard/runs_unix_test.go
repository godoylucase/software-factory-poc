//go:build unix && !aix && !solaris

package dashboard_test

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/dashboard"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// lockHolderEnv names the lock the test binary takes when it runs as the
// process of TestReadRuns_SeesTheRunInterruptedOnceItsDriverIsKilled.
const lockHolderEnv = "FACTORY_TEST_DASHBOARD_LOCK_HOLDER"

// holdLock takes the lock of issue in the checkout, as a running Driver
// does, until the test ends.
func holdLock(t *testing.T, checkout string, issue int) {
	t.Helper()
	path := workspace.ForIssue(checkout, issue).Lock()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // the path is built by the test
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	require.NoError(t, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
}

// statuses is the issue and the status of every Run, in order.
func statuses(runs []dashboard.Run) [][2]any {
	got := make([][2]any, 0, len(runs))
	for _, r := range runs {
		got = append(got, [2]any{r.Issue, r.Status.String()})
	}
	return got
}

func TestReadRuns_GivesTheStatusOfEveryRunInOrderOfUrgency(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	// PR listo, the oldest.
	writeLog(t, checkout, 1, t0, preflightOK, attemptOn, attemptOff, prReady)
	// PR listo on a Resume that found it ready.
	writeLog(t, checkout, 2, t0.Add(time.Hour), preflightOK, prWasReady)
	// En curso: its Driver holds the lock.
	writeLog(t, checkout, 3, t0, preflightOK, attemptOn)
	holdLock(t, checkout, 3)
	// Frenado.
	writeLog(t, checkout, 4, t0, preflightOK, attemptOn, attemptOff, stopped)
	// Interrumpido: its last start has no exit and nobody holds the lock.
	writeLog(t, checkout, 5, t0, preflightOK, attemptOn, attemptOff, stopped, preflightOK, attemptOn)
	writeAudit(t, checkout, 5, workspace.LockFile, "")
	// En curso although its last start already exited: the lock wins.
	writeLog(t, checkout, 6, t0.Add(time.Hour), preflightOK, stopped)
	holdLock(t, checkout, 6)
	// Interrumpido after a pull request that was ready.
	writeLog(t, checkout, 7, t0.Add(time.Hour), preflightOK, prReady, preflightOK)

	runs := dashboard.ReadRuns(t.Context(), checkout)

	require.Equal(t, [][2]any{
		{4, "frenado"},
		{7, "interrumpido"},
		{5, "interrumpido"},
		{6, "en curso"},
		{3, "en curso"},
		{2, "PR listo"},
		{1, "PR listo"},
	}, statuses(runs))
}

func TestHandler_ShowsARunningRun(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)
	holdLock(t, checkout, 42)
	srv := newServer(t, checkout)

	_, body := get(t, srv, "/", nil)

	require.Contains(t, body, ">en curso<")
}

func TestHandler_ARunningRunStaysRunningWhateverGitHubSays(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeConfig(t, checkout, validConfig)
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)
	holdLock(t, checkout, 42)
	gh := newFakeGitHub()
	gh.label("needs-info", 42)
	gh.pullRequest(workspace.RunBranch(42), "trunk", dashboard.PullRequest{State: dashboard.PullRequestMerged})
	srv := newServerWith(t, checkout, gh)

	_, body := get(t, srv, "/runs", nil)

	require.Equal(t, [][2]string{{"42", "en curso"}}, rows(t, body))
}

func TestReadRuns_GivesTheLastActivityOfTheLog(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn, attemptOff, prReady)

	runs := dashboard.ReadRuns(t.Context(), checkout)

	require.Len(t, runs, 1)
	require.True(t, t0.Add(3*time.Second).Equal(runs[0].LastActivity), "the time of the last line: %s", runs[0].LastActivity)
	require.Equal(t, "PR listo para review: https://github.com/acme/app/pull/7", runs[0].LastEvent)
}

func TestReadRuns_SeesTheRunInterruptedOnceItsDriverIsKilled(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)
	// A real process of the operating system, because what is seen is that
	// the system lets the lock go when it kills the Driver.
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestReadRuns_LockHolderProcess$") //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), lockHolderEnv+"="+workspace.ForIssue(checkout, 42).Lock())
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err, "the process takes the lock")
	require.Equal(t, "tomado\n", line)

	require.Equal(t, [][2]any{{42, "en curso"}}, statuses(dashboard.ReadRuns(t.Context(), checkout)))

	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait(), "the process dies killed")

	require.Equal(t, [][2]any{{42, "interrumpido"}}, statuses(dashboard.ReadRuns(t.Context(), checkout)))
}

// TestReadRuns_LockHolderProcess is not a test: it is the real process that
// takes the lock, as a Driver does, and waits until it is killed.
func TestReadRuns_LockHolderProcess(t *testing.T) {
	t.Parallel()
	path := os.Getenv(lockHolderEnv)
	if path == "" {
		t.Skip("only runs as the process of another test")
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // the path comes from the test that launched this process
	require.NoError(t, err)
	require.NoError(t, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
	_, err = os.Stdout.WriteString("tomado\n")
	require.NoError(t, err)
	// Referenced after the wait, so the garbage collector never closes the
	// file, which would let the lock go.
	defer runtime.KeepAlive(f)
	// The real clock, because this is a process of the operating system
	// waiting to be killed. A bare `select {}` would end it as a deadlock of
	// the runtime, letting the lock go before the test reads it.
	time.Sleep(time.Hour)
}

func TestReadRuns_DoesNotWriteInDotFactory(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)
	writeAudit(t, checkout, 7, workspace.TicketsFile, "{}")
	before := tree(t, checkout)

	dashboard.ReadRuns(t.Context(), checkout)

	require.Equal(t, before, tree(t, checkout), "no file is created nor changed, not even the lock")
}

// tree is every path under root with its size and modification time.
func tree(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		got[path] = info.ModTime().String() + "/" + info.Mode().String()
		if !d.IsDir() {
			got[path] += fmt.Sprintf("/%d", info.Size())
		}
		return nil
	}))
	return got
}
