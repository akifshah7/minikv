// Package minikv is a small embedded key-value store.
//
// So far it keeps everything in memory: nothing is written to disk, and the
// data is gone when the process exits.
package minikv

import (
	"bytes"
	"errors"
	"slices"
)

// ErrNotFound is returned by Get when nothing is stored under the key.
var ErrNotFound = errors.New("minikv: key not found")

// DB is a key-value store. Create one with New.
//
// A DB is not yet safe for use from more than one goroutine at a time.
type DB struct {
	values map[string][]byte
}

// New returns an empty store that lives in memory only.
func New() *DB {
	return &DB{values: make(map[string][]byte)}
}

// Put stores value under key, replacing any value already there. The store
// keeps its own copy of both, so the caller may reuse the slices afterwards.
//
// The error is always nil for now. It is part of the signature because
// writing to disk can fail.
func (db *DB) Put(key, value []byte) error {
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
// The error is always nil for now, for the same reason as in Put.
func (db *DB) Delete(key []byte) error {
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
