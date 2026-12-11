package driver

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// Internal test: a write that fails once the transcript is open cannot be
// reached through Run. The Driver holds the file open during the Attempt, and
// what can be done to its path from outside (remove it, change its
// permissions) does not make a write on the open file fail.
func TestTranscript_AWriteThatFailsDoesNotFailTheRuntimeAndCloseReturnsIt(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), workspace.TranscriptFile)
	tr := openTranscript(path)
	require.NoError(t, tr.file.Close())
	// A file opened read only: every write fails and closing it does not.
	readOnly, err := os.Open(path) //nolint:gosec // the test opens the transcript it just made
	require.NoError(t, err)
	tr.file = readOnly
	event := []byte(`{"type":"system"}` + "\n")

	n, err := tr.Write(event)
	require.NoError(t, err, "the runtime does not see the failure of the transcript")
	require.Equal(t, len(event), n)
	n, err = tr.Write(event)
	require.NoError(t, err, "nor of the writes after it")
	require.Equal(t, len(event), n)

	err = tr.close()

	pathErr, ok := errors.AsType[*fs.PathError](err)
	require.True(t, ok, "close returns the error of the write: %v", err)
	require.Equal(t, "write", pathErr.Op)
}
