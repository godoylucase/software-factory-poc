//go:build !unix || aix || solaris

package driver

import "errors"

// takeLock fails where the Driver has no flock: the Run goes on without the
// lock.
func takeLock(string) (release func(), err error) {
	return nil, errors.New("este sistema operativo no tiene flock")
}
