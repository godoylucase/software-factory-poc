package driver

import (
	"io"
	"os"
	"sync"
)

// transcriptFile is the file of the audit of an Attempt where the runtime
// writes its events as they occur, so the HumanEngineer can follow it with
// tail -f.
const transcriptFile = "events.jsonl"

// transcript is the Invocation.Transcript of one Attempt. Its Write never
// fails: it keeps the first error, which close returns, and discards
// everything after it, so a transcript that cannot be written does not change
// the Attempt.
type transcript struct {
	mu   sync.Mutex
	file *os.File
	err  error
}

// openTranscript creates the transcript at path. If it cannot, the transcript
// discards the events and close returns the error.
func openTranscript(path string) *transcript {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600) //nolint:gosec // the Driver chooses the path of its audit
	return &transcript{file: f, err: err}
}

var _ io.Writer = (*transcript)(nil)

func (t *transcript) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	// After close, the file is nil and the events go nowhere.
	if t.err == nil && t.file != nil {
		_, t.err = t.file.Write(p)
	}
	return len(p), nil
}

// close closes the file of the transcript and returns the first error of the
// transcript: of its creation, of a write or of closing it.
func (t *transcript) close() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.file != nil {
		if err := t.file.Close(); t.err == nil {
			t.err = err
		}
		t.file = nil
	}
	return t.err
}
