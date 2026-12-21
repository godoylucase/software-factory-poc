//go:build unix && !aix && !solaris

package dashboard_test

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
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
	var read atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		// The open of a FIFO to write waits for one to read it.
		w, err := os.OpenFile(path, os.O_WRONLY, 0) //nolint:gosec // the path is built by the test
		if err != nil {
			return
		}
		read.Store(true)
		_, _ = w.WriteString(content)
		_ = os.Rename(empty, path)
		_ = w.Close()
	}()
	t.Cleanup(func() {
		// Without a read, a reader of its own lets the goroutine end. Once
		// read, path is an empty file and this open does nothing.
		r, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // the path is built by the test
		<-done
		if err == nil {
			_ = r.Close()
		}
	})
	return read.Load
}
