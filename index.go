package minikv

import (
	"bytes"
	"cmp"
	"slices"
)

// location says where the record that holds a key's value is.
type location struct {
	// file is the number of the data file, and offset is where in it the
	// record starts, at its header.
	file   int
	offset int64
	// valueLen is the length of the value. With the key it gives the
	// size of the record.
	valueLen uint32
}

// recordSize returns the size in bytes of the record at l, which is the
// record of key.
func (l location) recordSize(key []byte) int64 {
	return recordHeaderSize + int64(len(key)) + int64(l.valueLen)
}

// index holds every key of a store from Open with the location of the
// record that has its current value. The values themselves stay in the data
// files.
//
// The store reaches the keys only through these methods, so that the map
// can give way to an ordered structure when range scans need one.
type index struct {
	locations map[string]location
}

func newIndex() *index {
	return &index{locations: make(map[string]location)}
}

// get returns the location of the record of key, and false if the store
// does not hold key.
func (ix *index) get(key []byte) (location, bool) {
	l, ok := ix.locations[string(key)]
	return l, ok
}

// put makes l the location of the record of key, whether or not key was in
// the index.
func (ix *index) put(key []byte, l location) {
	ix.locations[string(key)] = l
}

// remove takes key out of the index. A key that is not there is left so.
func (ix *index) remove(key []byte) {
	delete(ix.locations, string(key))
}

// indexEntry is a key with the location of its record.
type indexEntry struct {
	key string
	at  location
}

// before returns every key whose record is in a data file with a number
// below file, in the order of those records in the files.
func (ix *index) before(file int) []indexEntry {
	// Counted first: a list that grows as it fills is copied many times
	// over, and this one can be as large as the index.
	n := 0
	for _, l := range ix.locations {
		if l.file < file {
			n++
		}
	}
	entries := make([]indexEntry, 0, n)
	for key, l := range ix.locations {
		if l.file < file {
			entries = append(entries, indexEntry{key: key, at: l})
		}
	}
	slices.SortFunc(entries, func(a, b indexEntry) int {
		if c := cmp.Compare(a.at.file, b.at.file); c != 0 {
			return c
		}
		return cmp.Compare(a.at.offset, b.at.offset)
	})
	return entries
}

// set makes the location in each of entries the location of the record of
// its key.
func (ix *index) set(entries []indexEntry) {
	for _, entry := range entries {
		ix.locations[entry.key] = entry.at
	}
}

// keys returns a copy of every key, sorted in byte order.
func (ix *index) keys() [][]byte {
	keys := make([][]byte, 0, len(ix.locations))
	for key := range ix.locations {
		keys = append(keys, []byte(key))
	}
	slices.SortFunc(keys, bytes.Compare)
	return keys
}
