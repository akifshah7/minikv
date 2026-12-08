package minikv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// lockFileName is the name of the file in the directory of a store that an
// open store holds a lock on. The file is empty and is never removed:
// removing it would let a program that had already opened it lock a file
// that is no longer in the directory, next to one that locks its successor.
const lockFileName = "LOCK"

// ErrLocked is the error of an Open, as errors.Is sees it, for a directory
// whose store is open already. An Open with Options.ReadOnly does not get
// it.
var ErrLocked = errors.New("minikv: the store is already open")

// dirLock is the lock that an open store holds on its directory.
type dirLock struct {
	f *os.File
}

// lockDir takes the lock on the store in dir, creating the lock file if it
// is not there. It does not wait: if the lock is held, it returns an error
// that is ErrLocked.
//
// The lock is the operating system's lock on the open lock file, so it goes
// when the program ends, however it ends, and a lock file that an earlier
// run left behind locks nothing.
func lockDir(dir string) (*dirLock, error) {
	path := filepath.Join(dir, lockFileName)
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	held, err := tryLock(f)
	switch {
	case err != nil:
		f.Close()
		return nil, fmt.Errorf("minikv: cannot lock %s: %w", path, err)
	case held:
		f.Close()
		return nil, fmt.Errorf("%w: %s is open in another program, or was opened in this one and not closed (%s is locked)",
			ErrLocked, dir, path)
	}
	return &dirLock{f: f}, nil
}

// release gives the lock up.
func (l *dirLock) release() {
	// Closing the file is what releases the lock, and nothing was written
	// through it.
	l.f.Close()
}
