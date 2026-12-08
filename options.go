package minikv

import "fmt"

// DefaultMaxFileSize is the size limit of a data file when Options does not
// set one: 64 MiB.
const DefaultMaxFileSize = 64 << 20

// Options are the settings of a store from Open. The zero value of every
// field asks for the default.
type Options struct {
	// MaxFileSize is the size in bytes that a data file may reach. A Put
	// or Delete whose record would take the newest file past it starts
	// the next numbered file instead. A record that is larger than the
	// limit by itself still gets written, alone in a file of its own.
	//
	// Zero means DefaultMaxFileSize. The limit is not stored with the
	// data: a store may be opened with a different one each time.
	MaxFileSize int64

	// Sync says when the records that Put, Delete and Write wrote are
	// synced to disk, so that a power loss cannot take them: once a
	// second in the background with SyncInterval, which is the zero value
	// and the default, before each of them returns with SyncAlways, and
	// when the operating system sees fit with SyncNever.
	//
	// In every mode a data file is synced when it is full and the next
	// one is started, Close syncs the newest one, and Merge syncs it
	// before it drops anything.
	//
	// A sync that fails stops the store: Put, Delete and Write return its
	// error from then on, also when it failed in the background, and so
	// does Close. Gets still work. The store has to be closed and opened
	// again, and holds then what is in its files.
	Sync SyncMode

	// ReadOnly opens the store for reading only, next to a program that
	// has it open for writing, or to none. Open then takes no lock,
	// creates nothing and changes nothing in the directory, which must
	// exist, and MaxFileSize and Sync are not used. Put, Delete, Write and
	// Merge fail with ErrReadOnly. A directory that holds no store yet is
	// an empty store, and shows what a program writes there later.
	//
	// Such a store shows what is in the files, not what they held when it
	// was opened: every Get, Keys and Scan first reads what the other
	// program has written since, and after a merge by that program it
	// reads the files again. It shows a batch whole or not at all, and a
	// record once the operating system has all of it. A Get costs three
	// more system calls for that.
	//
	// It repairs nothing. A record or a batch at the end of the newest
	// data file that is not whole is left where it is and not shown; if
	// it stays that way, because a crash cut it short, the next Open
	// without ReadOnly removes it.
	ReadOnly bool
}

// maxFileSize returns the limit that o asks for.
func (o *Options) maxFileSize() (int64, error) {
	switch {
	case o == nil || o.MaxFileSize == 0:
		return DefaultMaxFileSize, nil
	case o.MaxFileSize < 0:
		return 0, fmt.Errorf("minikv: MaxFileSize is %d, it cannot be negative", o.MaxFileSize)
	}
	return o.MaxFileSize, nil
}
