//go:build unix

package driver_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
)

func TestRun_GoesOnIfDriverLogCannotBeWritten(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	// driver.log is a pipe: the Driver opens it while the test reads it, and
	// the test stops reading in the first Attempt, so every write after it
	// fails.
	path := driverLogPath(env)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	require.NoError(t, syscall.Mkfifo(path, 0o600))
	// O_CLOEXEC: a subprocess that inherits the reader keeps the writes working.
	reader, err := syscall.Open(path, syscall.O_RDONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0)
	require.NoError(t, err)
	written := make(chan string, 1)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{
		before: func() error {
			data, err := readPending(reader)
			written <- data
			return errors.Join(err, syscall.Close(reader))
		},
		edits:  featureEdits,
		report: doneReport,
	})

	err = driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	pr := runPullRequest(t, env)
	require.False(t, pr.Draft, "the Run still reaches the pull request ready")
	logLine(t, asText(t, <-written), "empieza el Attempt", "attempt=1")
	out := env.out.String()
	require.Contains(t, logLine(t, out, "no se pudo escribir", "driver.log"), "level=WARN", "warns once on the terminal")
	logLine(t, out, "termina el Attempt", "stage=pr")
	require.Contains(t, out, pr.URL, "the rest of the log still goes to the terminal")
}

// readPending returns what the non-blocking pipe fd holds, without waiting for
// more: the Driver keeps the pipe open for the whole Run, so reading until EOF
// does not end. It reads with syscall because an os.File of a pipe waits for
// more data on Linux and not on macOS.
func readPending(fd int) (string, error) {
	var data []byte
	buf := make([]byte, 4096)
	for {
		n, err := syscall.Read(fd, buf)
		switch {
		case errors.Is(err, syscall.EAGAIN):
			return string(data), nil
		case err != nil:
			return string(data), err
		case n == 0:
			return string(data), nil
		}
		data = append(data, buf[:n]...)
	}
}
