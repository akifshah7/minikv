package minikv

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"testing"
	"unsafe"
)

// wantIndexKeys lists the keys of ix and requires exactly the keys of
// model, in byte order, and that the index has then taken in every change.
func wantIndexKeys(t *testing.T, ix *index, model map[string]location, when string) {
	t.Helper()
	want := slices.Sorted(maps.Keys(model))
	got := make([]string, 0, len(want))
	for _, key := range ix.keys() {
		got = append(got, string(key))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s: keys() = %q, want %q", when, got, want)
	}
	if !ix.ordered || !slices.Equal(ix.sorted, want) || len(ix.pending) != 0 {
		t.Fatalf("%s: after keys(): ordered %v, sorted %q, pending %q; want %q and nothing pending",
			when, ix.ordered, ix.sorted, ix.pending, want)
	}
	for key, l := range model {
		if got, ok := ix.get([]byte(key)); !ok || got != l {
			t.Fatalf("%s: get(%q) = %v, %v; want %v", when, key, got, ok, l)
		}
	}
	if len(ix.locations) != len(model) {
		t.Fatalf("%s: the index holds %d keys, want %d", when, len(ix.locations), len(model))
	}
}

// TestIndexKeysAgainstMap runs random puts, removes and location updates
// against an index and a map, and lists the keys at random moments: after
// nearly every change, after a few, and after hundreds.
func TestIndexKeysAgainstMap(t *testing.T) {
	for _, test := range []struct {
		name string
		// distinct is the number of keys the run picks from, and
		// listEvery is how many steps pass between listings on average.
		distinct, listEvery int
	}{
		{"few keys, listed often", 40, 2},
		{"few keys, listed now and then", 40, 30},
		{"more keys, listed often", 400, 3},
		{"many keys, listed now and then", 3000, 400},
		{"many keys, listed at the end", 3000, 1 << 30},
	} {
		t.Run(test.name, func(t *testing.T) {
			random := rand.New(rand.NewPCG(7, uint64(test.distinct+test.listEvery)))
			ix := newIndex()
			model := make(map[string]location)
			randomKey := func() string {
				// Keys of different lengths, so that one is a
				// prefix of another, and the empty key.
				n := random.IntN(test.distinct)
				if n == 0 {
					return ""
				}
				return fmt.Sprintf("%x", n*n)
			}
			for step := range 30_000 {
				key := randomKey()
				l := location{file: 1 + random.IntN(9), offset: int64(step)}
				switch op := random.IntN(10); {
				case op < 5:
					ix.put([]byte(key), l)
					model[key] = l
				case op < 9:
					ix.remove([]byte(key))
					delete(model, key)
				default:
					// What Merge does: new locations for keys
					// that the index holds.
					var entries []indexEntry
					for key := range model {
						if len(entries) == 5 {
							break
						}
						entries = append(entries, indexEntry{key: key, at: l})
						model[key] = l
					}
					ix.set(entries)
				}
				if random.IntN(test.listEvery) == 0 {
					wantIndexKeys(t, ix, model, fmt.Sprintf("step %d", step))
				}
			}
			wantIndexKeys(t, ix, model, "at the end")
		})
	}
}

// TestIndexSortsOnceAndThenMerges looks inside the index: nothing is kept
// in order until the keys are first listed, the sorted keys are then kept,
// and only keys that came or went are waiting to be merged in.
func TestIndexSortsOnceAndThenMerges(t *testing.T) {
	ix := newIndex()
	model := make(map[string]location)
	put := func(key string) {
		ix.put([]byte(key), location{file: 1})
		model[key] = location{file: 1}
	}
	remove := func(key string) {
		ix.remove([]byte(key))
		delete(model, key)
	}
	wantPending := func(when string, want ...string) {
		t.Helper()
		if !slices.Equal(ix.pending, want) {
			t.Fatalf("%s: pending %q, want %q", when, ix.pending, want)
		}
	}

	// As Open fills it: nothing is sorted and nothing waits.
	for i := range 200 {
		put(fmt.Sprintf("key-%03d", i))
	}
	remove("key-007")
	remove("no such key")
	put("key-007")
	if ix.ordered || ix.sorted != nil || ix.pending != nil {
		t.Fatalf("before the first listing: ordered %v, %d sorted, %d pending; want nothing",
			ix.ordered, len(ix.sorted), len(ix.pending))
	}

	wantIndexKeys(t, ix, model, "first listing")
	first := ix.sorted

	// Listing again, and changes that leave the set of keys as it is,
	// keep the very same slice.
	put("key-100")
	remove("no such key")
	ix.set([]indexEntry{{key: "key-050", at: location{file: 3}}})
	model["key-050"] = location{file: 3}
	wantPending("after changes that add and remove no key")
	wantIndexKeys(t, ix, model, "second listing")
	if unsafe.SliceData(ix.sorted) != unsafe.SliceData(first) || len(ix.sorted) != len(first) {
		t.Fatal("the keys were put in order again though none came or went")
	}

	// A new key and a removed one wait, and the sorted keys stay as they
	// are until the next listing.
	before := slices.Clone(first)
	put("key-0505")
	remove("key-199")
	put("a")
	wantPending("after two new keys and a removed one", "key-0505", "key-199", "a")
	if !slices.Equal(first, before) {
		t.Fatal("the sorted keys changed before they were listed")
	}
	wantIndexKeys(t, ix, model, "third listing")
	if !slices.Equal(first, before) {
		t.Fatal("merging changed the slice of the listing before, which a caller may still hold")
	}

	// The same key coming and going is looked at once, whatever happened
	// to it in between.
	put("b")
	remove("b")
	remove("key-000")
	put("key-000")
	remove("key-001")
	put("key-001")
	remove("key-001")
	wantPending("after keys that came and went", "b", "b", "key-000", "key-000", "key-001", "key-001", "key-001")
	wantIndexKeys(t, ix, model, "fourth listing")
}

// TestIndexSortedKeysShareTheBytesOfTheMap checks that a key that was put
// once is one string in the map and in the sorted keys, not two.
func TestIndexSortedKeysShareTheBytesOfTheMap(t *testing.T) {
	ix := newIndex()
	check := func(when string, want int) {
		t.Helper()
		inMap := make(map[string]*byte)
		for key := range ix.locations {
			inMap[key] = unsafe.StringData(key)
		}
		if len(ix.inOrder()) != want {
			t.Fatalf("%s: %d keys in order, want %d", when, len(ix.sorted), want)
		}
		for _, key := range ix.sorted {
			if unsafe.StringData(key) != inMap[key] {
				t.Fatalf("%s: the sorted key %q has bytes of its own", when, key)
			}
		}
	}
	for i := range 100 {
		ix.put(fmt.Appendf(nil, "key-%03d", i), location{file: 1})
	}
	check("sorted from the map", 100)
	for i := range 100 {
		ix.put(fmt.Appendf(nil, "new-%03d", i*7%100), location{file: 2})
		ix.remove(fmt.Appendf(nil, "key-%03d", i*2))
	}
	check("merged", 150)
}

// TestIndexPendingStaysSmall puts and removes far more keys than the index
// holds without listing them in between.
func TestIndexPendingStaysSmall(t *testing.T) {
	t.Run("one key over and over", func(t *testing.T) {
		ix := newIndex()
		model := make(map[string]location)
		for i := range 10 {
			key := fmt.Sprintf("key-%d", i)
			ix.put([]byte(key), location{file: 1})
			model[key] = location{file: 1}
		}
		wantIndexKeys(t, ix, model, "before")
		for i := range 100_000 {
			ix.put([]byte("again"), location{file: 2})
			ix.remove([]byte("again"))
			if len(ix.pending) > len(model)+pendingSlack {
				t.Fatalf("after %d rounds %d keys are pending", i+1, len(ix.pending))
			}
		}
		ix.put([]byte("again"), location{file: 2})
		model["again"] = location{file: 2}
		wantIndexKeys(t, ix, model, "after")
	})

	t.Run("many new keys", func(t *testing.T) {
		ix := newIndex()
		model := make(map[string]location)
		ix.put([]byte("first"), location{file: 1})
		model["first"] = location{file: 1}
		wantIndexKeys(t, ix, model, "before")
		for i := range 50_000 {
			key := fmt.Sprintf("%x", uint32(i)*2654435761)
			ix.put([]byte(key), location{file: 2})
			model[key] = location{file: 2}
			if len(ix.pending) > 1+pendingSlack {
				t.Fatalf("after %d new keys %d are pending", i+1, len(ix.pending))
			}
		}
		wantIndexKeys(t, ix, model, "after")
		// Up to the limit they are merged in, not sorted from scratch.
		for i := range pendingSlack {
			key := fmt.Sprintf("more-%d", i)
			ix.put([]byte(key), location{file: 3})
			model[key] = location{file: 3}
		}
		if len(ix.pending) != pendingSlack {
			t.Fatalf("%d keys are pending, want %d", len(ix.pending), pendingSlack)
		}
		wantIndexKeys(t, ix, model, "after more")
	})
}

// TestIndexKeysAreCopies changes what keys returned and lists again.
func TestIndexKeysAreCopies(t *testing.T) {
	ix := newIndex()
	model := make(map[string]location)
	for _, key := range []string{"b", "a", "c"} {
		ix.put([]byte(key), location{file: 1})
		model[key] = location{file: 1}
	}
	for range 2 {
		keys := ix.keys()
		keys[0][0] = 'X'
		keys[1] = nil
		_ = append(keys[:0], []byte("extra"))
		wantIndexKeys(t, ix, model, "after changing the result")
	}
}

// benchIndexKeys is the number of keys in the benchmark store of
// BenchmarkOpen with 128-byte values.
const benchIndexKeys = 160_000

// benchIndexKey returns the 16-byte key number i of the index benchmarks.
// The keys are not in byte order by number.
func benchIndexKey(i int) []byte {
	return fmt.Appendf(nil, "%016x", uint64(i)*0x9e3779b97f4a7c15)
}

func filledBenchIndex(n int) *index {
	ix := newIndex()
	for i := range n {
		ix.put(benchIndexKey(i), location{file: 1, offset: int64(i)})
	}
	return ix
}

// BenchmarkIndexFill is what Open does with the index: every key put once,
// and no key listed.
func BenchmarkIndexFill(b *testing.B) {
	keys := make([][]byte, benchIndexKeys)
	for i := range keys {
		keys[i] = benchIndexKey(i)
	}
	b.ReportAllocs()
	for b.Loop() {
		ix := newIndex()
		for i, key := range keys {
			ix.put(key, location{file: 1, offset: int64(i)})
		}
	}
}

// BenchmarkIndexOverwrite puts keys that the index holds, after the keys
// were listed once.
func BenchmarkIndexOverwrite(b *testing.B) {
	ix := filledBenchIndex(benchIndexKeys)
	ix.keys()
	keys := make([][]byte, benchIndexKeys)
	for i := range keys {
		keys[i] = benchIndexKey(i)
	}
	random := rand.New(rand.NewPCG(1, 2))
	b.ReportAllocs()
	for b.Loop() {
		ix.put(keys[random.IntN(len(keys))], location{file: 2})
	}
}

// BenchmarkIndexKeys lists the keys of an index that does not change.
func BenchmarkIndexKeys(b *testing.B) {
	ix := filledBenchIndex(benchIndexKeys)
	b.ReportAllocs()
	for b.Loop() {
		ix.keys()
	}
}

// BenchmarkIndexPutThenKeys puts one new key and lists the keys, over and
// over.
func BenchmarkIndexPutThenKeys(b *testing.B) {
	ix := filledBenchIndex(benchIndexKeys)
	next := benchIndexKeys
	b.ReportAllocs()
	for b.Loop() {
		ix.put(benchIndexKey(next), location{file: 2})
		next++
		ix.keys()
	}
}
