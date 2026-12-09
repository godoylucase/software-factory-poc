//go:build unix && !aix && !solaris

package driver

import (
	"errors"
	"syscall"
	"time"
)

// lockWait is how long the Driver keeps trying to take the lock when it finds
// it taken. Whoever watches .factory/ holds it for an instant to see whether
// the Run is alive: waiting a little keeps that instant from leaving the Run
// without the lock. A lock a live Driver holds is still taken after it.
const lockWait = 100 * time.Millisecond

// lockRetry is how often the Driver tries again within lockWait.
const lockRetry = 10 * time.Millisecond

// takeLock takes the lock at path with flock and returns what lets it go. If
// it is taken, it tries again for lockWait before giving up. The operating
// system lets it go too when the process dies.
func takeLock(path string) (release func(), err error) {
	f, err := openLock(path)
	if err != nil {
		return nil, err
	}
	fd := int(f.Fd())
	deadline := time.Now().Add(lockWait)
	for {
		err = syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil || !errors.Is(err, syscall.EWOULDBLOCK) || time.Now().After(deadline) {
			break
		}
		time.Sleep(lockRetry)
	}
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		// The file is close-on-exec, but a process the Driver forks shares it
		// until its exec: unlocking first lets the lock go even then.
		_ = syscall.Flock(fd, syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}
