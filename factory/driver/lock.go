package driver

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// holdLock takes the lock of issueDir for the whole Run and returns what lets
// it go. The lock is never a Gate: if it cannot be taken, it warns in log and
// the Run goes on the same.
func holdLock(ctx context.Context, log *runLog, issueDir string) (release func()) {
	path := filepath.Join(issueDir, LockFile)
	release, err := takeLock(path)
	if err != nil {
		log.WarnContext(ctx, fmt.Sprintf("no se pudo tomar %s (%v): el Run sigue igual, pero no se ve vivo desde .factory/", path, err))
		return func() {}
	}
	return release
}

// openLock opens the file of the lock at path, creating it and its folder.
func openLock(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil { //nolint:gosec // the path is built by the Driver
		return nil, err
	}
	return os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600) //nolint:gosec // the path is built by the Driver
}
