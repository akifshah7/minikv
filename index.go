package minikv

import (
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
// The store reaches the keys only through these methods, so that the way
// the keys are kept in order can change without the store noticing.
type index struct {
	locations map[string]location

	// sorted is every key in byte order, as the index was when the keys
	// were last asked for in order. It does not exist until then, which
	// ordered says, so that filling the index in Open costs nothing extra.
	// It is never changed once made, only replaced by a new slice.
	sorted  []string
	ordered bool
	// pending is every key that was added to locations or removed from it
	// since sorted was made, in no order, and as often as that happened.
	// It says which keys to look at, not what happened to them: whether a
	// key belongs in sorted is what locations says.
	pending []string
}

// pendingSlack is how many keys pending may hold beyond the number in
// sorted before both are dropped. See changed.
const pendingSlack = 1024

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
	ix.putString(string(key), l)
}

func (ix *index) putString(key string, l location) {
	n := len(ix.locations)
	ix.locations[key] = l
	if len(ix.locations) != n {
		// The map took this string as its key, so pending and later
		// sorted share its bytes.
		ix.changed(key)
	}
}

// remove takes key out of the index. A key that is not there is left so.
func (ix *index) remove(key []byte) {
	n := len(ix.locations)
	delete(ix.locations, string(key))
	if len(ix.locations) != n && ix.ordered {
		ix.changed(string(key))
	}
}

// changed notes that key was added to locations or removed from it.
func (ix *index) changed(key string) {
	if !ix.ordered {
		return
	}
	// A key that is put and deleted over and over is noted every time.
	// Once pending is longer than sorted, sorting every key again costs
	// little more than sorting pending and merging it, so both go and
	// the next call of inOrder starts over. That keeps pending from
	// growing without end in a store whose keys are not listed again.
	if len(ix.pending) >= len(ix.sorted)+pendingSlack {
		ix.sorted, ix.pending, ix.ordered = nil, nil, false
		return
	}
	ix.pending = append(ix.pending, key)
}

// inOrder returns every key in byte order. The caller must not change the
// result, which stays as it is when the index changes later.
func (ix *index) inOrder() []string {
	if !ix.ordered {
		sorted := make([]string, 0, len(ix.locations))
		for key := range ix.locations {
			sorted = append(sorted, key)
		}
		slices.Sort(sorted)
		ix.sorted, ix.pending, ix.ordered = sorted, nil, true
		return ix.sorted
	}
	if len(ix.pending) == 0 {
		return ix.sorted
	}

	slices.Sort(ix.pending)
	pending := slices.Compact(ix.pending)
	merged := make([]string, 0, len(ix.sorted)+len(pending))
	rest := ix.sorted
	for _, key := range pending {
		// Everything below key stays, in one copy.
		i, found := slices.BinarySearch(rest, key)
		merged = append(merged, rest[:i]...)
		rest = rest[i:]
		if found {
			rest = rest[1:]
		}
		if _, ok := ix.locations[key]; ok {
			merged = append(merged, key)
		}
	}
	merged = append(merged, rest...)
	ix.sorted = merged
	clear(ix.pending)
	ix.pending = ix.pending[:0]
	return ix.sorted
}

// len returns the number of keys.
func (ix *index) len() int {
	return len(ix.locations)
}

// each calls visit for every key with the location of its record, in no
// order. visit must not change the index.
func (ix *index) each(visit func(key string, l location)) {
	for key, l := range ix.locations {
		visit(key, l)
	}
}

// offsetsIn returns the offsets of the records that the index has in the
// data file with the given number, lowest first, and an empty list that is
// not nil if it has none.
func (ix *index) offsetsIn(file int) []int64 {
	offsets := []int64{}
	for _, l := range ix.locations {
		if l.file == file {
			offsets = append(offsets, l.offset)
		}
	}
	slices.Sort(offsets)
	return offsets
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

// sizesBefore returns, for every data file with a number below file that
// holds the record of a key, the size in bytes of those records together.
func (ix *index) sizesBefore(file int) map[int]int64 {
	sizes := make(map[int]int64)
	for key, l := range ix.locations {
		if l.file < file {
			sizes[l.file] += recordHeaderSize + int64(len(key)) + int64(l.valueLen)
		}
	}
	return sizes
}

// set makes the location in each of entries the location of the record of
// its key.
func (ix *index) set(entries []indexEntry) {
	for _, entry := range entries {
		ix.putString(entry.key, entry.at)
	}
}

// between returns the keys from start up to but not including end, in byte
// order. An empty start stands for the first key and an empty end for no
// end. The caller must not change the result, which stays as it is when
// the index changes later.
func (ix *index) between(start, end []byte) []string {
	keys := ix.inOrder()
	if len(end) > 0 {
		i, _ := slices.BinarySearch(keys, string(end))
		keys = keys[:i]
	}
	if len(start) > 0 {
		i, _ := slices.BinarySearch(keys, string(start))
		keys = keys[i:]
	}
	return keys
}

// keys returns a copy of every key, sorted in byte order.
func (ix *index) keys() [][]byte {
	sorted := ix.inOrder()
	keys := make([][]byte, len(sorted))
	for i, key := range sorted {
		keys[i] = []byte(key)
	}
	return keys
}
