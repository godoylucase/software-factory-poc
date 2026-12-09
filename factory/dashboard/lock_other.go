//go:build !unix || aix || solaris

package dashboard

// lockHeld is false where there is no flock: the Driver cannot take the lock
// there either, so no Run looks alive.
func lockHeld(string) bool { return false }
