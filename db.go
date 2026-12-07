// Package minikv is a small embedded key-value store.
//
// A store from Open keeps its data in numbered data files in a directory:
// it appends a record to the newest file for every Put and Delete, starts
// the next file when that one is full, and reads all the files back when it
// is opened again. All keys and values are also held in memory, and Get and
// Keys are answered from there. A store from New keeps everything in memory
// only.
package minikv

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"slices"
)

// ErrNotFound is returned by Get when nothing is stored under the key.
var ErrNotFound = errors.New("minikv: key not found")

// DB is a key-value store. Create one with Open or New.
//
// A DB is not yet safe for use from more than one goroutine at a time.
type DB struct {
	values map[string][]byte

	// The rest is for a store from Open. In a store from New, active is
	// nil.

	dir         string
	maxFileSize int64
	// active is the newest data file, the one that takes a record for
	// every Put and Delete. The older files are never written again.
	active *dataFile
}

// New returns an empty store that lives in memory only.
func New() *DB {
	return &DB{values: make(map[string][]byte)}
}

// Open returns the store kept in the directory dir, which is created if it
// does not exist. options may be nil, which asks for the default of every
// setting.
//
// The store is a sequence of numbered data files, 000001.data, 000002.data
// and so on. Open reads them all in number order, so the store holds what
// the puts and deletes of earlier sessions left in it, and new records go
// to the end of the newest file. When that file is full, the next one is
// started; see Options.MaxFileSize. Files in dir that are not data files
// are ignored.
//
// A record at the very end of the newest file that is incomplete or fails
// its checksum is taken for a write that a crash cut short, and Open
// removes it from the file. Damage anywhere else makes Open fail with an
// error that names the file and the offset, and leaves the files as they
// are.
//
// Call Close when done with the store.
func Open(dir string, options *Options) (*DB, error) {
	maxFileSize, err := options.maxFileSize()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	numbers, err := listDataFiles(dir)
	if err != nil {
		return nil, err
	}

	db := &DB{values: make(map[string][]byte), dir: dir, maxFileSize: maxFileSize}
	if len(numbers) == 0 {
		db.active, err = createDataFile(dir, 1)
		if err != nil {
			return nil, err
		}
		return db, nil
	}
	newest := numbers[len(numbers)-1]
	for _, number := range numbers[:len(numbers)-1] {
		if err := replayOldDataFile(dir, number, db.values); err != nil {
			return nil, err
		}
	}
	db.active, err = openNewestDataFile(dir, newest, db.values)
	if err != nil {
		return nil, err
	}
	return db, nil
}

// Close syncs the newest data file to disk and closes it. The store must
// not be used afterwards. Closing a store from New does nothing.
func (db *DB) Close() error {
	if db.active == nil {
		return nil
	}
	return db.active.close()
}

// appendRecord writes record to the end of the newest data file. If the
// record would take that file past the size limit, it starts the next file
// first and writes the record there.
func (db *DB) appendRecord(record []byte) error {
	// A file with no record in it takes any record, so that a record
	// larger than the limit has somewhere to go.
	empty := db.active.size <= int64(fileHeaderSize)
	if !empty && db.active.size+int64(len(record)) > db.maxFileSize {
		if err := db.rollover(); err != nil {
			return err
		}
	}
	return db.active.append(record)
}

// rollover syncs and closes the newest data file and starts the next one.
func (db *DB) rollover() error {
	if err := db.active.sync(); err != nil {
		return err
	}
	next, err := createDataFile(db.dir, db.active.number+1)
	if err != nil {
		return err
	}
	old := db.active
	db.active = next
	if err := old.f.Close(); err != nil {
		return fmt.Errorf("minikv: %w", err)
	}
	return nil
}

// Put stores value under key, replacing any value already there. The store
// keeps its own copy of both, so the caller may reuse the slices afterwards.
//
// In a store from Open, Put first appends a record to the newest data file
// and returns once the operating system has it. If that fails, Put returns the
// error and the store keeps the value it had.
func (db *DB) Put(key, value []byte) error {
	if db.active != nil {
		record, err := encodeRecord(key, value)
		if err != nil {
			return err
		}
		if err := db.appendRecord(record); err != nil {
			return err
		}
	}
	db.values[string(key)] = bytes.Clone(value)
	return nil
}

// Get returns the value stored under key, or ErrNotFound if there is none.
// The returned slice is a copy that the caller may modify.
func (db *DB) Get(key []byte) ([]byte, error) {
	value, ok := db.values[string(key)]
	if !ok {
		return nil, ErrNotFound
	}
	return bytes.Clone(value), nil
}

// Delete removes key and its value. Deleting a key that is not in the store
// is not an error.
//
// In a store from Open, Delete first appends a tombstone record to the
// newest data file and returns once the operating system has it. If that fails, Delete
// returns the error and the key stays as it was.
func (db *DB) Delete(key []byte) error {
	if db.active != nil {
		// Also for a key that is not in the store.
		record, err := encodeTombstone(key)
		if err != nil {
			return err
		}
		if err := db.appendRecord(record); err != nil {
			return err
		}
	}
	delete(db.values, string(key))
	return nil
}

// Keys returns every key in the store, sorted in byte order. The result is
// empty when the store is. The returned slices are copies that the caller
// may modify.
func (db *DB) Keys() [][]byte {
	keys := make([][]byte, 0, len(db.values))
	for key := range db.values {
		keys = append(keys, []byte(key))
	}
	slices.SortFunc(keys, bytes.Compare)
	return keys
}
