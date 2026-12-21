package driver

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// runLog is the log of a Run: every line goes to the terminal, in the text
// format of log/slog, and to driver.log, in JSON with the schema of LogLine,
// with its time and its level. The log is never a Gate: if
// driver.log cannot be opened or written, it warns on the terminal and the
// Run goes on with the terminal only. The Driver never reads driver.log.
type runLog struct {
	*slog.Logger
	file *os.File
}

// openLog opens the log of the Run of issue on out, appending to the
// driver.log at path.
func openLog(ctx context.Context, out io.Writer, path string) *runLog {
	terminal := slog.New(slog.NewTextHandler(out, nil))
	file, err := openLogFile(path)
	if err != nil {
		terminal.WarnContext(ctx, fmt.Sprintf("no se pudo abrir %s (%v): el log sigue solo en la terminal y el Run sigue igual", path, err))
		return &runLog{Logger: terminal}
	}
	w := &logWriter{file: file, path: path, terminal: terminal}
	handler := slog.NewMultiHandler(terminal.Handler(), slog.NewJSONHandler(w, nil))
	return &runLog{Logger: slog.New(handler), file: file}
}

// operationFailed runs fn, the Operation op, between two lines of log with
// attrs, the attributes it runs with: one when it starts and one with its
// outcome and its duration when it ends. The outcome is LogOutcomeError if fn
// returns an error, OutcomeFailed with the cause failed returns for the value
// of fn if it is not empty, and OutcomeOK if not. The error of fn is the one
// it returns, and the line that says why the Run stops, if it does, says it:
// the end line only says that it failed. The lines only inform: the Driver
// never reads them to decide.
func operationFailed[T any](ctx context.Context, log *slog.Logger, op Operation, attrs []any, fn func() (T, error), failed func(T) FailureCause) (T, error) {
	start := append([]any{slog.String(AttrOperation, string(op))}, attrs...)
	log.InfoContext(ctx, MsgOperationStarts, start...)
	began := time.Now()
	v, err := fn()
	end := slices.Clip(start)
	switch cause := failed(v); {
	case err != nil:
		end = append(end, slog.String(AttrOutcome, string(LogOutcomeError)))
	case cause != "":
		end = append(end, slog.String(AttrOutcome, string(OutcomeFailed)), slog.String(AttrCause, string(cause)))
	default:
		end = append(end, slog.String(AttrOutcome, string(OutcomeOK)))
	}
	end = append(end, slog.Int64(AttrDurationMS, time.Since(began).Milliseconds()))
	log.InfoContext(ctx, MsgOperationEnds, end...)
	return v, err
}

// operationValue is operationFailed for an Operation that only fails with an
// error: it returns the value of fn and its error.
func operationValue[T any](ctx context.Context, log *slog.Logger, op Operation, attrs []any, fn func() (T, error)) (T, error) {
	return operationFailed(ctx, log, op, attrs, fn, func(T) FailureCause { return "" })
}

// operation is operationValue for an Operation without a value.
func operation(ctx context.Context, log *slog.Logger, op Operation, attrs []any, fn func() error) error {
	_, err := operationValue(ctx, log, op, attrs, func() (struct{}, error) { return struct{}{}, fn() })
	return err
}

// operation runs fn, the Operation op of r, as the free operation, with the
// attributes of stage on ticket (0 for the issue of the Run).
func (r *run) operation(ctx context.Context, op Operation, stage Stage, ticket int, fn func() error) error {
	return operation(ctx, r.log.Logger, op, r.stageAttrs(stage, ticket), fn)
}

// stageAttrs are the attributes of an Operation of r in stage on ticket (0
// for the issue of the Run), in this Resume.
func (r *run) stageAttrs(stage Stage, ticket int) []any {
	if ticket == 0 {
		ticket = r.issue.Number
	}
	return []any{slog.String(AttrStage, string(stage)), slog.Int(AttrTicket, ticket), slog.Int(AttrResume, r.resume)}
}

// issueAttrs are the attributes of an Operation of the preflight of issue,
// which runs outside a Stage and before the Resume is known: only its ticket.
func issueAttrs(issue int) []any {
	return []any{slog.Int(AttrTicket, issue)}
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
