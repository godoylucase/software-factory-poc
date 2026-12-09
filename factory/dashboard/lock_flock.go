//go:build unix && !aix && !solaris

package dashboard

import (
	"errors"
	"os"
	"syscall"
)

// lockHeld says whether a Driver holds the lock at path: it tries to take
// it without waiting and lets it go at once. It opens the file read-only and
// never creates it, so a Run without a lock is not alive.
func lockHeld(path string) bool {
	f, err := os.Open(path) //nolint:gosec // a file of the .factory/ the Dashboard shows
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	fd := int(f.Fd())
	if err := syscall.Flock(fd, syscall.LOCK_SH|syscall.LOCK_NB); err != nil {
		return errors.Is(err, syscall.EWOULDBLOCK)
	}
	_ = syscall.Flock(fd, syscall.LOCK_UN)
	return false
}
