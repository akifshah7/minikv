//go:build darwin || dragonfly || freebsd || linux || netbsd || openbsd

package minikv

import (
	"os"
	"syscall"
)

// tryLock takes an exclusive lock on f without waiting, and reports whether
// it could not because the lock is held through another open of the file,
// in this program or another one.
func tryLock(f *os.File) (held bool, err error) {
	for {
		switch err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err {
		case nil:
			return false, nil
		case syscall.EWOULDBLOCK:
			return true, nil
		case syscall.EINTR:
			continue
		default:
			return false, err
		}
	}
}
