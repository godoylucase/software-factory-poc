//go:build unix && !aix && !solaris

package driver_test

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/godoylucase/event-handlers/factory/driver"
)

// lockPath is the lock of the Driver for the issue of env.
func lockPath(env *preflightEnv) string {
	return filepath.Join(env.repo.dir, ".factory", "issue-42", "driver.lock")
}

// tryLock tries to take the lock at path without waiting, as whoever watches
// .factory/ does, and lets it go at once. It returns nil if it could take it.
func tryLock(path string) (err error) {
	f, err := os.OpenFile(path, os.O_RDWR, 0) //nolint:gosec // the test reads the audit the Driver made
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return err
	}
	// Unlocking before closing lets the lock go even if a process forked in
	// the meantime shares the file until its exec.
	return syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

// holdLock takes the lock at path, as another Driver would, until the test
// ends.
func holdLock(t *testing.T, path string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // the path is built by the test
	require.NoError(t, err)
	t.Cleanup(func() { _ = f.Close() })
	require.NoError(t, syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB))
}

func TestRun_HoldsTheLockWhileItRunsAndLetsItGoWhenItEnds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		attempt fakeAttempt
		wantErr bool
	}{
		{name: "with the pull request ready", attempt: fakeAttempt{edits: featureEdits, report: doneReport}},
		{name: "when the Run stops", attempt: fakeAttempt{edits: featureEdits, report: blockedReport}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env := newPreflightEnv(t)
			var whileRunning error
			attempt := tt.attempt
			attempt.before = func() error {
				whileRunning = tryLock(lockPath(env))
				return nil
			}
			env.runtime.script(driver.RoleImplementer, attempt)

			err := driver.Run(t.Context(), env.opts)

			require.Equal(t, tt.wantErr, err != nil, "%v", err)
			require.ErrorIs(t, whileRunning, syscall.EWOULDBLOCK, "the lock is taken while the Driver runs")
			require.NoError(t, tryLock(lockPath(env)), "the lock is free once the Driver ends")
		})
	}
}

func TestRun_LetsTheLockGoWhenThePreflightStops(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.github.addIssue(driver.Issue{Number: issueNumber, Body: readyBody, Labels: []string{"needs-triage"}})

	err := driver.Run(t.Context(), env.opts)

	require.Error(t, err)
	require.NoError(t, tryLock(lockPath(env)), "the lock exists and is free")
}

func TestRun_GoesOnIfTheLockIsAlreadyTaken(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	holdLock(t, lockPath(env))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err, "the lock does not keep another Driver from running")
	require.False(t, runPullRequest(t, env).Draft, "the Run still reaches the pull request ready")
	require.Contains(t, logLine(t, driverLog(t, env), "driver.lock"), "level=WARN")
}

func TestRun_GoesOnIfTheLockCannotBeCreated(t *testing.T) {
	t.Parallel()
	env := newPreflightEnv(t)
	env.runtime.script(driver.RoleImplementer, fakeAttempt{edits: featureEdits, report: doneReport})
	// A folder where the file goes: the Driver cannot open it.
	require.NoError(t, os.MkdirAll(lockPath(env), 0o750))

	err := driver.Run(t.Context(), env.opts)

	require.NoError(t, err)
	require.False(t, runPullRequest(t, env).Draft, "the Run still reaches the pull request ready")
	log := driverLog(t, env)
	require.Contains(t, logLine(t, log, "driver.lock"), "level=WARN", "warns in the log")
	logLine(t, log, "preflight del issue #42 en verde")
}
