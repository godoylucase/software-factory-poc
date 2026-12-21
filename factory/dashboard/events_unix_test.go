//go:build unix && !aix && !solaris

package dashboard_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHandler_SaysWhenTheLockOfARunChangesWithoutItsLog(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	writeLog(t, checkout, 42, t0, preflightOK, attemptOn)
	srv := newServer(t, checkout)
	list := openEvents(t, srv, "/events")
	detail := openEvents(t, srv, "/issues/42/events")

	// A Driver takes the lock and writes nothing in driver.log; its lock is
	// all that changes, as when a Driver dies without writing.
	holdLock(t, checkout, 42)

	changed := next(t, list)
	require.Equal(t, "runs", changed.Name)
	require.Equal(t, event{ID: changed.ID, Name: "detail", Data: "42"}, next(t, detail))
}
