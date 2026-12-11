//go:build unix && !aix && !solaris

package driver

import (
	"bufio"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// lockHolderEnv names the lock the test binary takes when it runs as the
// process of TestLock_IsFreeOnceTheProcessThatHoldsItIsKilled.
const lockHolderEnv = "FACTORY_TEST_LOCK_HOLDER"

// TestLock_HolderProcess is not a test: it is the real process that takes
// the lock, with the code of the Driver, and waits until it is killed.
func TestLock_HolderProcess(t *testing.T) {
	t.Parallel()
	path := os.Getenv(lockHolderEnv)
	if path == "" {
		t.Skip("only runs as the process of another test")
	}
	release, err := takeLock(path)
	require.NoError(t, err)
	// Referenced after the wait, so the garbage collector never closes the
	// file, which would let the lock go.
	defer runtime.KeepAlive(release)
	_, err = os.Stdout.WriteString("tomado\n")
	require.NoError(t, err)
	// The real clock, because this is a process of the operating system
	// waiting to be killed. A bare `select {}` would end it as a deadlock of
	// the runtime, letting the lock go before the test reads it.
	time.Sleep(time.Hour)
}

// isFree says whether the lock at path can be taken, with the code of the
// Driver, and lets it go at once.
func isFree(t *testing.T, path string) bool {
	t.Helper()
	release, err := takeLock(path)
	if err != nil {
		require.ErrorIs(t, err, syscall.EWOULDBLOCK)
		return false
	}
	release()
	return true
}

func TestLock_IsFreeOnceTheProcessThatHoldsItIsKilled(t *testing.T) {
	t.Parallel()
	path := workspace.ForIssue(t.TempDir(), 42).Lock()
	// A real process of the operating system, because what is tested is that
	// the system lets the lock go when it kills the process.
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestLock_HolderProcess$") //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), lockHolderEnv+"="+path)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err, "the process takes the lock")
	require.Equal(t, "tomado\n", line)
	require.False(t, isFree(t, path), "the lock is taken while the process lives")

	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait(), "the process dies killed")

	require.True(t, isFree(t, path), "the lock is free once the process is killed")
}

func TestLock_TakesALockHeldForAnInstantWhenItStarts(t *testing.T) {
	t.Parallel()
	path := workspace.ForIssue(t.TempDir(), 42).Lock()
	// Another open file of the lock, as whoever watches .factory/ has while
	// it sees whether the Run is alive.
	f, err := openLock(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	fd := int(f.Fd())
	require.NoError(t, syscall.Flock(fd, syscall.LOCK_SH|syscall.LOCK_NB))
	// The real clock, because flock is a lock of the operating system: the
	// watcher has to let it go while takeLock waits for it in real time.
	released := make(chan struct{})
	time.AfterFunc(20*time.Millisecond, func() {
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		close(released)
	})

	release, err := takeLock(path)

	<-released
	require.NoError(t, err, "a lock held for an instant does not leave the Run without it")
	release()
}
