package dashboard_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/software-factory-poc/factory/driver"
	"github.com/godoylucase/software-factory-poc/factory/workspace"
)

// t0 is the time of the first line of every log of the tests.
var t0 = time.Date(2026, 12, 9, 10, 0, 0, 0, time.Local)

// line is one line of a driver.log built by the tests.
type line struct {
	level slog.Level
	msg   string
	args  []any
}

func info(msg string, args ...any) line { return line{level: slog.LevelInfo, msg: msg, args: args} }

func errorLine(msg string) line { return line{level: slog.LevelError, msg: msg} }

// The lines the Driver writes when a start begins and when it exits.
var (
	preflightOK = info("preflight del issue #42 en verde (base origin/main).")
	attemptOn   = info("empieza el Attempt", "stage", "implementation", "role", "implementer", "ticket", 42, "attempt", 1, "resume", 0)
	attemptOff  = info("termina el Attempt", "stage", "implementation", "role", "implementer", "ticket", 42, "attempt", 1, "resume", 0, "outcome", "ok")
	stopped     = errorLine("el Run del issue #42 frenó: Stage implementation, Attempt 2: el Gate del ticket quedó en rojo. Qué hacer: revisá el worktree y volvé a correr `make factory ISSUE=42` para retomar el Run")
	prReady     = info("PR listo para review: https://github.com/acme/app/pull/7")
	prWasReady  = info("El PR del Run ya está listo para review: https://github.com/acme/app/pull/7. No hay nada que hacer.")
)

// writeLog writes lines as the driver.log of issue in the checkout, with the
// text format of a previous Driver, one second apart from start.
func writeLog(t *testing.T, checkout string, issue int, start time.Time, lines ...line) {
	t.Helper()
	writeMixedLog(t, checkout, issue, start, lines, nil)
}

// writeJSONLog writes lines as the driver.log of issue in the checkout, in
// JSON as the Driver writes it, one second apart from start.
func writeJSONLog(t *testing.T, checkout string, issue int, start time.Time, lines ...line) {
	t.Helper()
	writeMixedLog(t, checkout, issue, start, nil, lines)
}

// writeMixedLog writes as the driver.log of issue in the checkout the lines
// text, with the text format of a previous Driver, and then the lines json,
// in JSON, as a log that a Resume of a newer Driver appended to: one second
// apart from start.
func writeMixedLog(t *testing.T, checkout string, issue int, start time.Time, text, json []line) {
	t.Helper()
	var b bytes.Buffer
	textHandler, jsonHandler := slog.NewTextHandler(&b, nil), slog.NewJSONHandler(&b, nil)
	for i, l := range slices.Concat(text, json) {
		r := slog.NewRecord(start.Add(time.Duration(i)*time.Second), l.level, l.msg, 0)
		r.Add(l.args...)
		var h slog.Handler = jsonHandler
		if i < len(text) {
			h = textHandler
		}
		require.NoError(t, h.Handle(context.Background(), r))
	}
	writeAudit(t, checkout, issue, workspace.LogFile, b.String())
}

// attemptOf is Attempt n of role in stage on ticket, in the Resume resume; n
// 0 is the Gate outside an Attempt.
func attemptOf(stage driver.Stage, role driver.Role, ticket, n, resume int) workspace.Attempt {
	return workspace.Attempt{Stage: string(stage), Role: string(role), Ticket: ticket, N: n, Resume: resume}
}

// implementation is Attempt n of the Implementer of a Direct Run of issue 42
// in the Resume resume.
func implementation(n, resume int) workspace.Attempt {
	return attemptOf(driver.StageImplementation, driver.RoleImplementer, 42, n, resume)
}

// inAttempt is the path of the file name in the folder of Attempt a of the
// Run of issue 42, relative to the folder of the issue, as writeAudit takes
// it. The tests ask workspace for the paths: its own table pins them to their
// literal values.
func inAttempt(t *testing.T, a workspace.Attempt, name string) string {
	t.Helper()
	ws := workspace.ForIssue("", 42)
	rel, err := filepath.Rel(ws.Dir(), filepath.Join(ws.AttemptDir(a), name))
	require.NoError(t, err)
	return rel
}

// inGate is the path of the log of the target of the Gate of Attempt a of the
// Run of issue 42, relative to the folder of the issue.
func inGate(t *testing.T, a workspace.Attempt, target string) string {
	t.Helper()
	return inAttempt(t, a, filepath.Join(workspace.GateFolder, target+".log"))
}

// writeAudit writes content as the file name of the audit of issue in the
// checkout.
func writeAudit(t *testing.T, checkout string, issue int, name, content string) {
	t.Helper()
	dir := issueDir(checkout, issue)
	require.NoError(t, os.MkdirAll(dir, 0o750))
	root, err := os.OpenRoot(dir)
	require.NoError(t, err)
	defer func() { _ = root.Close() }()
	require.NoError(t, root.MkdirAll(filepath.Dir(name), 0o750))
	require.NoError(t, root.WriteFile(name, []byte(content), 0o600))
}

// issueDir is the folder of the audit of issue in the checkout.
func issueDir(checkout string, issue int) string {
	return workspace.ForIssue(checkout, issue).Dir()
}

// unreadable takes the permissions off path until the test ends.
func unreadable(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root lee un archivo sin permisos")
	}
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, 0o000))
	t.Cleanup(func() { _ = os.Chmod(path, info.Mode().Perm()) })
}
