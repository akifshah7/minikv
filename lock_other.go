//go:build !(darwin || dragonfly || freebsd || linux || netbsd || openbsd)

package minikv

import "os"

// tryLock is only written for systems that have flock. Elsewhere it locks
// nothing, and a store can be opened twice.
func tryLock(f *os.File) (held bool, err error) {
	return false, nil
}
