//go:build unix && !aix && !solaris

package dashboard_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

// readOnce makes path a FIFO that gives content to the first open that reads
// it, and turns it into an empty file before that read ends: a file the
// Dashboard reads twice shows content only once, and nothing the second
// time. It returns whether that first read happened.
func readOnce(t *testing.T, path, content string) func() bool {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, syscall.Mkfifo(path, 0o600))
	empty := path + ".empty"
	require.NoError(t, os.WriteFile(empty, nil, 0o600))
	// Content waits in the FIFO from the start. The open of a FIFO to only
	// read or only write waits in the kernel for the other end, and a signal
	// that interrupts that wait closes the end that opened: the one on the
	// other side reads an empty file, or the content is lost. Open to read
	// and write, the end of readOnce never waits, and with it open the one of
	// the reader never waits either.
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // the path is built by the test
	require.NoError(t, err)
	_, err = f.WriteString(content)
	require.NoError(t, err)
	var read atomic.Bool
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		// The reader gets its end of file once f closes, after path is the
		// empty file.
		defer func() { _ = f.Close() }()
		if !drained(f, stop) {
			return
		}
		read.Store(true)
		_ = os.Rename(empty, path)
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
	})
	return read.Load
}

// fifoPoll is how long readOnce waits between two looks at its FIFO. It waits
// on the real clock, not on synctest: it watches a kernel FIFO that another
// goroutine or process empties, and poll can wait for the FIFO to have data
// but not for it to become empty, so readOnce has to look at it again after a
// real interval.
const fifoPoll = time.Millisecond

// drained waits until someone has read everything written to the FIFO f;
// false if stop closes first. f is also an end that writes, so f has
// something to read only while what was written waits in the FIFO.
func drained(f *os.File, stop <-chan struct{}) bool {
	conn, err := f.SyscallConn()
	if err != nil {
		return false
	}
	for {
		var n int
		var pollErr error
		err := conn.Control(func(fd uintptr) {
			n, pollErr = unix.Poll([]unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}, 0) //nolint:gosec // a descriptor fits in an int32
		})
		if err == nil && pollErr == nil && n == 0 {
			return true
		}
		select {
		case <-stop:
			return false
		case <-time.After(fifoPoll):
		}
	}
}

// The test sends signals to the whole process, so it does not run beside the
// others: a signal can interrupt the open of a FIFO, and the first read still
// gets the content of readOnce, and the second one nothing.
//
//nolint:paralleltest // it sends signals to the whole process
func TestReadOnce_GivesItsContentOnceWhileSignalsArrive(t *testing.T) {
	stop := make(chan struct{})
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					_ = syscall.Kill(os.Getpid(), syscall.SIGURG)
					runtime.Gosched()
				}
			}
		})
	}
	defer wg.Wait()
	defer close(stop)
	dir := t.TempDir()

	for i := range 1000 {
		path := filepath.Join(dir, strconv.Itoa(i))
		read := readOnce(t, path, "el Brief")
		require.False(t, read(), "read %d: nothing read it yet", i)

		first, err := os.ReadFile(path) //nolint:gosec // the path is built by the test
		require.NoError(t, err)
		second, err := os.ReadFile(path) //nolint:gosec // the path is built by the test
		require.NoError(t, err)

		require.Equal(t, "el Brief", string(first), "read %d", i)
		require.Empty(t, second, "read %d", i)
		require.True(t, read(), "read %d", i)
	}
}
