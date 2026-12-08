package driver

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// logFile is the log of the Driver, under .factory/issue-<n>/: one per issue,
// appended to by every start.
const logFile = "driver.log"

// runLog is the log of a Run: every line goes to the terminal and to
// driver.log, with its time and its level. The log is never a Gate: if
// driver.log cannot be opened or written, it warns on the terminal and the
// Run goes on with the terminal only. The Driver never reads driver.log.
type runLog struct {
	*slog.Logger
	file *os.File
}

// openLog opens the log of the Run of issue on out, appending to driver.log
// of issueDir.
func openLog(ctx context.Context, out io.Writer, issueDir string) *runLog {
	terminal := slog.New(slog.NewTextHandler(out, nil))
	path := filepath.Join(issueDir, logFile)
	file, err := openLogFile(path)
	if err != nil {
		terminal.WarnContext(ctx, fmt.Sprintf("no se pudo abrir %s (%v): el log sigue solo en la terminal y el Run sigue igual", path, err))
		return &runLog{Logger: terminal}
	}
	w := &logWriter{file: file, path: path, terminal: terminal}
	handler := slog.NewMultiHandler(terminal.Handler(), slog.NewTextHandler(w, nil))
	return &runLog{Logger: slog.New(handler), file: file}
}

func openLogFile(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600) //nolint:gosec // the path is built by the Driver
}

// close closes driver.log; a failure to close it is not a Gate either.
func (l *runLog) close() {
	if l.file != nil {
		_ = l.file.Close()
	}
}

// logWriter writes the lines of the log to driver.log. From the first write
// that fails it warns once on the terminal and drops the rest: it never fails
// the line, which the terminal already got.
type logWriter struct {
	file     *os.File
	path     string
	terminal *slog.Logger
	failed   bool
}

// Write is only called by its handler, which serializes its calls.
func (w *logWriter) Write(p []byte) (int, error) {
	if w.failed {
		return len(p), nil
	}
	if _, err := w.file.Write(p); err != nil {
		w.failed = true
		w.terminal.Warn(fmt.Sprintf("no se pudo escribir %s (%v): el log sigue solo en la terminal y el Run sigue igual", w.path, err))
	}
	return len(p), nil
}
