package minikv_test

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

func mustMerge(t *testing.T, db *minikv.DB) {
	t.Helper()
	if err := db.Merge(); err != nil {
		t.Fatalf("Merge: %v", err)
	}
}

// wantNames checks that dir holds exactly the files with these names.
func wantNames(t *testing.T, dir string, want ...string) {
	t.Helper()
	slices.Sort(want)
	if got := dirNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("the store directory holds %q, want %q", got, want)
	}
}

// recordSize is the size in bytes of r in a data file.
func recordSize(r record) int64 {
	return int64(13 + len(r.key) + len(r.value))
}

// wantMerged checks the directory of a store on which Merge has just
// succeeded, and returns the number of data files besides the newest.
//
// The directory must hold data files, the right hint file of every one but
// the newest, and nothing else. The data files besides the newest must be
// numbered from 1 without gaps and hold no tombstone and no key twice:
// exactly one put for every key of the store whose record is not in the
// newest file. If want is not nil, the files together must hold exactly
// want. If limit is not zero, it is the limit that every file of the store
// was written with: none of the merged files may be over it unless it
// holds a single record, and none may end where its next record would
// still have fitted.
func wantMerged(t *testing.T, dir string, limit int64, want map[string]string) (older int) {
	t.Helper()
	var numbers []int
	for _, name := range dataFileNames(t, dir) {
		var number int
		if _, err := fmt.Sscanf(name, "%06d.data", &number); err != nil || name != fileName(number) {
			t.Fatalf("the store directory holds %s, which is not the name of a data file", name)
		}
		numbers = append(numbers, number)
	}
	if len(numbers) == 0 {
		t.Fatalf("the store directory holds no data file: %q", dirNames(t, dir))
	}
	older = len(numbers) - 1
	var names []string
	for i, number := range numbers {
		names = append(names, fileName(number))
		if i < older {
			if number != i+1 {
				t.Fatalf("the data files are %q, want the merged ones numbered from 1 without gaps", dataFileNames(t, dir))
			}
			names = append(names, hintName(number))
		}
	}
	wantNames(t, dir, names...)

	newest := readRecords(t, filepath.Join(dir, fileName(numbers[older])))
	var all []record
	inOlder := make(map[string]string)
	var size int64 // of the merged file before the current one
	for i := range older {
		path := filepath.Join(dir, fileName(i+1))
		records := readRecords(t, path)
		if len(records) == 0 {
			t.Fatalf("%s holds no record", path)
		}
		if limit != 0 && i > 0 && size+recordSize(records[0]) <= limit {
			t.Fatalf("%s is %d bytes, and the first record of %s, %d bytes, would have fitted in the limit of %d",
				fileName(i), size, path, recordSize(records[0]), limit)
		}
		size = int64(len(fileHeader))
		for _, r := range records {
			if r.tombstone {
				t.Fatalf("%s holds a tombstone: %v", path, r)
			}
			if _, ok := inOlder[string(r.key)]; ok {
				t.Fatalf("%s holds %v, and an earlier record of the merged files has that key too", path, r)
			}
			inOlder[string(r.key)] = string(r.value)
			size += recordSize(r)
		}
		if limit != 0 && size > limit && len(records) > 1 {
			t.Fatalf("%s is %d bytes with %d records, over the limit of %d", path, size, len(records), limit)
		}
		wantHint(t, dir, i+1)
		all = append(all, records...)
	}
	all = append(all, newest...)

	state := replayRecords(all)
	if want != nil {
		if len(state) != len(want) {
			t.Fatalf("the data files hold %d keys, want %d", len(state), len(want))
		}
		for key, value := range want {
			if got, ok := state[key]; !ok || got != value {
				t.Fatalf("the data files hold %q for %q (there: %v), want %q", got, key, ok, value)
			}
		}
	}
	inNewest := make(map[string]bool)
	for _, r := range newest {
		inNewest[string(r.key)] = true
	}
	for key, value := range inOlder {
		if inNewest[key] {
			t.Fatalf("the merged files hold a record of %q, which the newest file replaces or deletes", key)
		}
		if state[key] != value {
			t.Fatalf("the merged files hold %q for %q, want %q", value, key, state[key])
		}
	}
	for key := range state {
		if _, ok := inOlder[key]; !ok && !inNewest[key] {
			t.Fatalf("no data file holds a record of %q", key)
		}
	}
	return older
}

// dataSize returns the size in bytes of the data files in dir together.
func dataSize(t *testing.T, dir string) (size int64) {
	t.Helper()
	for _, name := range dataFileNames(t, dir) {
		size += int64(len(mustReadFile(t, filepath.Join(dir, name))))
	}
	return size
}

// Every record in these tests is a put of a 2-byte key and a 2-byte value,
// 17 bytes, or a tombstone of a 2-byte key, 15 bytes. The file header is 5
// and the limit 39, so a file holds two records.

func TestMergeKeepsTheLatestValueOfEachKey(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	mustPut(t, db, "k1", "v3") // 000002.data
	mustPut(t, db, "k3", "v4")
	mustDelete(t, db, "k2") // 000003.data
	mustPut(t, db, "k4", "v5")
	mustPut(t, db, "k5", "v6") // 000004.data, the newest
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
		[]record{putRecord("k1", "v3"), putRecord("k3", "v4")},
		[]record{tombstone("k2"), putRecord("k4", "v5")},
		[]record{putRecord("k5", "v6")})
	want := map[string]string{"k1": "v3", "k3": "v4", "k4": "v5", "k5": "v6"}
	wantState(t, db, want)

	mustMerge(t, db)

	// Three records are left of the six in the older files. They fill
	// 000001.data and start 000002.data; 000003.data is gone, and the
	// newest file keeps its number.
	wantState(t, db, want)
	wantNotFound(t, db, "k2")
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(4))
	wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k1", "v3"), putRecord("k3", "v4")})
	wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("k4", "v5")})
	wantRecords(t, filepath.Join(dir, fileName(4)), []record{putRecord("k5", "v6")})
	wantHint(t, dir, 1)
	wantHint(t, dir, 2)
	wantMerged(t, dir, 39, want)

	// The store carries on in the newest file and rolls over from it.
	mustPut(t, db, "k2", "v7")
	mustPut(t, db, "k1", "v8") // 000005.data
	want["k2"], want["k1"] = "v7", "v8"
	wantState(t, db, want)
	wantRecords(t, filepath.Join(dir, fileName(4)), []record{putRecord("k5", "v6"), putRecord("k2", "v7")})
	wantRecords(t, filepath.Join(dir, fileName(5)), []record{putRecord("k1", "v8")})
	wantHint(t, dir, 4)
	mustClose(t, db)

	// The next Open finds the same store, from the hint files that Merge
	// wrote: it has none to write.
	before := readDir(t, dir)
	db = mustOpenWith(t, dir, 39)
	wantState(t, db, want)
	wantDirUnchanged(t, dir, before)

	// A second merge takes the merged files and the ones closed since.
	mustMerge(t, db)
	wantState(t, db, want)
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(5))
	wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k3", "v4"), putRecord("k4", "v5")})
	wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("k5", "v6"), putRecord("k2", "v7")})
	wantMerged(t, dir, 39, want)
	mustClose(t, db)

	db = mustOpenWith(t, dir, 39)
	defer db.Close()
	wantState(t, db, want)
}

// A tombstone is dropped with the records it deleted, and the key must
// stay deleted: in the store that merged and in the one opened afterwards.
func TestMergeDoesNotBringBackDeletedKeys(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	mustPut(t, db, "a1", "x1")
	mustPut(t, db, "a2", "x2")
	mustDelete(t, db, "a1") // 000002.data: deleted in an older file
	mustPut(t, db, "a3", "x3")
	mustPut(t, db, "a4", "x4") // 000003.data
	mustPut(t, db, "a5", "x5")
	mustDelete(t, db, "a2") // 000004.data, the newest: deleted there
	mustPut(t, db, "a6", "x6")
	want := map[string]string{"a3": "x3", "a4": "x4", "a5": "x5", "a6": "x6"}

	reopen := func() {
		t.Helper()
		mustClose(t, db)
		db = mustOpenWith(t, dir, 39)
	}
	check := func() {
		t.Helper()
		wantState(t, db, want)
		wantNotFound(t, db, "a1")
		wantNotFound(t, db, "a2")
	}

	mustMerge(t, db)
	check()
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(4))
	wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("a3", "x3"), putRecord("a4", "x4")})
	wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("a5", "x5")})
	// The tombstone in the newest file stays, the record it deleted is
	// gone.
	wantRecords(t, filepath.Join(dir, fileName(4)), []record{tombstone("a2"), putRecord("a6", "x6")})
	wantMerged(t, dir, 39, want)
	reopen()
	check()

	// Once that file is closed, the next merge drops its tombstone too.
	mustPut(t, db, "a7", "x7") // 000005.data
	want["a7"] = "x7"
	mustMerge(t, db)
	check()
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(5))
	wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("a3", "x3"), putRecord("a4", "x4")})
	wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("a5", "x5"), putRecord("a6", "x6")})
	wantMerged(t, dir, 39, want)
	reopen()
	check()
	mustClose(t, db)
}

// When nothing in the older files is current any more, they all go.
func TestMergeRemovesFilesThatHoldNothingCurrent(t *testing.T) {
	for _, test := range []struct {
		name string
		last func(t *testing.T, db *minikv.DB) // fills the newest file
		want map[string]string
	}{
		{"every key overwritten", func(t *testing.T, db *minikv.DB) {
			mustPut(t, db, "k1", "v5")
			mustPut(t, db, "k2", "v6")
		}, map[string]string{"k1": "v5", "k2": "v6"}},
		{"every key deleted", func(t *testing.T, db *minikv.DB) {
			mustDelete(t, db, "k1")
			mustDelete(t, db, "k2")
		}, map[string]string{}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			db := mustOpenWith(t, dir, 39)
			mustPut(t, db, "k1", "v1")
			mustPut(t, db, "k2", "v2")
			mustPut(t, db, "k1", "v3") // 000002.data
			mustPut(t, db, "k2", "v4")
			test.last(t, db) // 000003.data
			newest := mustReadFile(t, filepath.Join(dir, fileName(3)))

			mustMerge(t, db)
			wantState(t, db, test.want)
			wantNames(t, dir, fileName(3))
			if got := mustReadFile(t, filepath.Join(dir, fileName(3))); !bytes.Equal(got, newest) {
				t.Fatalf("Merge changed the newest data file")
			}

			// With no older file left, another merge has nothing to do.
			mustMerge(t, db)
			wantNames(t, dir, fileName(3))

			mustPut(t, db, "k3", "v7") // 000004.data
			test.want["k3"] = "v7"
			wantNames(t, dir, fileName(3), hintName(3), fileName(4))
			mustClose(t, db)
			db = mustOpenWith(t, dir, 39)
			defer db.Close()
			wantState(t, db, test.want)
		})
	}
}

func TestMergeWithNothingToMerge(t *testing.T) {
	t.Run("a store with one data file", func(t *testing.T) {
		dir := t.TempDir()
		db := mustOpen(t, dir)
		defer db.Close()
		mustMerge(t, db) // an empty store
		mustPut(t, db, "k1", "v1")
		mustPut(t, db, "k1", "v2")
		mustDelete(t, db, "k2")
		before := readDir(t, dir)
		mustMerge(t, db)
		wantDirUnchanged(t, dir, before)
		wantState(t, db, map[string]string{"k1": "v2"})
	})

	t.Run("a store in memory", func(t *testing.T) {
		db := minikv.New()
		mustPut(t, db, "k1", "v1")
		mustMerge(t, db)
		wantState(t, db, map[string]string{"k1": "v1"})
	})
}

// openStoreWithARecordToDrop returns the store of openTwoFileStore with two
// more puts, which give Merge something to do: k3 a second time, which
// fills 000002.data and leaves the first record of k3 out of date, and k4
// in 000003.data, the newest file.
func openStoreWithARecordToDrop(t *testing.T) (db *minikv.DB, dir string) {
	t.Helper()
	db, dir = openTwoFileStore(t)
	mustPut(t, db, "k3", "v3")
	mustPut(t, db, "k4", "v4")
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
		[]record{putRecord("k3", "v3"), putRecord("k3", "v3")},
		[]record{putRecord("k4", "v4")})
	return db, dir
}

// wantNoMerge calls Merge on a store in which it has nothing to drop, and
// checks that it does nothing: no step, no sync, and the directory and the
// store as they were.
func wantNoMerge(t *testing.T, db *minikv.DB, dir string, want map[string]string) {
	t.Helper()
	before := readDir(t, dir)
	db.AfterMergeStep(func(what string) {
		t.Errorf("Merge had nothing to drop, and yet: %s", what)
	})
	mustMerge(t, db)
	db.AfterMergeStep(nil)
	wantDirUnchanged(t, dir, before)
	wantState(t, db, want)
}

// When every record in the older files is the current one of its key, a
// merge would copy them all and drop nothing, so Merge leaves the files
// alone.
func TestMergeWithNothingToDrop(t *testing.T) {
	t.Run("a store that was only put into", func(t *testing.T) {
		dir := t.TempDir()
		db := mustOpenWith(t, dir, 39)
		want := make(map[string]string)
		for i := 1; i <= 5; i++ {
			key, value := fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i)
			mustPut(t, db, key, value)
			want[key] = value
		}
		wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(3))
		wantNoMerge(t, db, dir, want)

		// Opened again, the index comes from the hint files. And the
		// files stay also when another limit would fill them differently.
		for _, limit := range []int64{39, 1000, 1} {
			mustClose(t, db)
			db = mustOpenWith(t, dir, limit)
			wantNoMerge(t, db, dir, want)
		}
		mustClose(t, db)
	})

	t.Run("a store that was just merged", func(t *testing.T) {
		db, dir := openStoreWithARecordToDrop(t)
		want := map[string]string{"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4"}
		mustMerge(t, db)
		wantMerged(t, dir, 39, want)
		wantNoMerge(t, db, dir, want)

		// New keys leave nothing to drop either, in the files that fill
		// up behind the merged ones.
		mustPut(t, db, "k5", "v5")
		mustPut(t, db, "k6", "v6")
		want["k5"], want["k6"] = "v5", "v6"
		wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(3), hintName(3), fileName(4))
		wantNoMerge(t, db, dir, want)
		mustClose(t, db)
		db = mustOpenWith(t, dir, 39)
		defer db.Close()
		wantNoMerge(t, db, dir, want)

		// And the next record that is out of date is dropped.
		mustPut(t, db, "k1", "v7")
		want["k1"] = "v7"
		mustMerge(t, db)
		wantState(t, db, want)
		wantMerged(t, dir, 39, want)
	})
}

// One record that is not current, anywhere in the older files, is enough
// for Merge to rewrite them. The store is that of openTwoFileStore, in
// which 000002.data, the newest file, has room for one more record.
func TestMergeWithOneRecordToDrop(t *testing.T) {
	next := func(t *testing.T, db *minikv.DB) { mustPut(t, db, "k4", "v4") } // 000003.data
	for _, test := range []struct {
		name   string
		change func(t *testing.T, db *minikv.DB)
		want   map[string]string
	}{
		{"a key of an older file put again, into the newest file",
			func(t *testing.T, db *minikv.DB) { mustPut(t, db, "k1", "v9") },
			map[string]string{"k1": "v9", "k2": "v2", "k3": "v3"}},
		{"a key of an older file deleted, with the tombstone in the newest file",
			func(t *testing.T, db *minikv.DB) { mustDelete(t, db, "k1") },
			map[string]string{"k2": "v2", "k3": "v3"}},
		{"a key twice in one older file",
			func(t *testing.T, db *minikv.DB) { mustPut(t, db, "k3", "v9"); next(t, db) },
			map[string]string{"k1": "v1", "k2": "v2", "k3": "v9", "k4": "v4"}},
		{"a key of an older file put again, into a later older file",
			func(t *testing.T, db *minikv.DB) { mustPut(t, db, "k1", "v9"); next(t, db) },
			map[string]string{"k1": "v9", "k2": "v2", "k3": "v3", "k4": "v4"}},
		{"the tombstone of a key that was never there, in an older file",
			func(t *testing.T, db *minikv.DB) { mustDelete(t, db, "k0"); next(t, db) },
			map[string]string{"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4"}},
		{"an older file that holds nothing current",
			func(t *testing.T, db *minikv.DB) { mustDelete(t, db, "k3"); next(t, db) },
			map[string]string{"k1": "v1", "k2": "v2", "k4": "v4"}},
	} {
		for _, reopen := range []bool{false, true} {
			name := test.name
			if reopen {
				name += ", opened again"
			}
			t.Run(name, func(t *testing.T) {
				db, dir := openTwoFileStore(t)
				defer func() { db.Close() }()
				test.change(t, db)
				if reopen {
					mustClose(t, db)
					db = mustOpenWith(t, dir, 39)
				}
				steps := 0
				db.AfterMergeStep(func(string) { steps++ })
				mustMerge(t, db)
				if steps == 0 {
					t.Fatal("Merge did nothing")
				}
				wantState(t, db, test.want)
				wantMerged(t, dir, 39, test.want)
			})
		}
	}
}

func TestMergeAfterCloseFails(t *testing.T) {
	db, dir := openTwoFileStore(t)
	mustClose(t, db)
	before := readDir(t, dir)
	if err := db.Merge(); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Merge on a closed store: %v, want an error that wraps os.ErrClosed", err)
	}
	wantDirUnchanged(t, dir, before)
}

// Merge gives back the space of what was overwritten and deleted.
func TestMergeShrinksTheStore(t *testing.T) {
	const limit = 2000
	dir := t.TempDir()
	db := mustOpenWith(t, dir, limit)
	defer db.Close()
	want := make(map[string]string)
	for round := range 20 {
		for i := range 40 {
			key, value := fmt.Sprintf("key-%02d", i), fmt.Sprintf("value-%02d-of-round-%02d", i, round)
			mustPut(t, db, key, value)
			want[key] = value
		}
	}
	for i := range 20 {
		key := fmt.Sprintf("key-%02d", 2*i)
		mustDelete(t, db, key)
		delete(want, key)
	}
	before := dataSize(t, dir)

	mustMerge(t, db)
	wantState(t, db, want)
	wantMerged(t, dir, limit, want)

	// 20 keys are left of 800 puts and 20 deletes of about 40 bytes
	// each. The newest file is not merged and can be up to the limit.
	after := dataSize(t, dir)
	if after > 20*40+limit || after >= before/8 {
		t.Fatalf("the data files are %d bytes after Merge and were %d before", after, before)
	}
}

// Records that do not look like the others: an empty key, an empty value,
// bytes that are not text, and a value larger than the limit and than any
// buffer.
func TestMergeOfUnusualRecords(t *testing.T) {
	const limit = 200
	dir := t.TempDir()
	db := mustOpenWith(t, dir, limit)
	want := map[string]string{
		"":                              "the value of the empty key",
		"empty":                         "",
		"\x00\xff\n binary":             "\x00\x01\xfe\xff",
		"large":                         strings.Repeat("0123456789abcdef", 200<<10/16),
		strings.Repeat("long key ", 30): "v",
	}
	for round := range 3 {
		for _, key := range sortedKeys(map[string][]byte{"": nil, "empty": nil, "\x00\xff\n binary": nil, "large": nil, strings.Repeat("long key ", 30): nil}) {
			value := want[key]
			if round < 2 {
				value = fmt.Sprintf("round %d", round) // replaced later
			}
			mustPut(t, db, key, value)
		}
		mustPut(t, db, "deleted", "for a while")
		mustDelete(t, db, "deleted")
	}
	mustPut(t, db, "newest", "closes the file before it")
	want["newest"] = "closes the file before it"

	mustMerge(t, db)
	wantState(t, db, want)
	wantMerged(t, dir, limit, nil)
	mustClose(t, db)

	db = mustOpenWith(t, dir, limit)
	defer db.Close()
	wantState(t, db, want)
}

// The limit is not stored, so the files that Merge reads can have been
// written with another one than it writes with.

// With a larger limit, many files become few, and the numbers between the
// merged files and the newest one stay free.
func TestMergeWithALargerLimitThanTheFilesWereWrittenWith(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 1) // every record in a file of its own
	want := make(map[string]string)
	for i := range 20 {
		key, value := fmt.Sprintf("k%d", i%8), fmt.Sprintf("v%d", i)
		mustPut(t, db, key, value)
		want[key] = value
	}
	mustClose(t, db)

	db = mustOpenWith(t, dir, 100)
	mustMerge(t, db)
	wantState(t, db, want)
	// 000020.data holds k3. The other seven keys, 17 or 18 bytes each,
	// take two files of up to 100 bytes.
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(20))
	wantMerged(t, dir, 100, want)

	mustPut(t, db, "k9", strings.Repeat("v", 60)) // 000020.data
	mustPut(t, db, "k8", "v")                     // 000021.data
	want["k9"], want["k8"] = strings.Repeat("v", 60), "v"
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(20), hintName(20), fileName(21))
	mustClose(t, db)

	db = mustOpenWith(t, dir, 100)
	defer db.Close()
	wantState(t, db, want)
}

// With a smaller limit, the records would need more files than there are
// numbers below the newest file. A merged file then takes records past the
// limit: it never gets a number above that of the file its records come
// from.
func TestMergeWithASmallerLimitThanTheFilesWereWrittenWith(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	want := make(map[string]string)
	var first []record
	for i := range 10 {
		key, value := fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i)
		mustPut(t, db, key, value)
		want[key] = value
		first = append(first, putRecord(key, value))
	}
	mustPut(t, db, "k0", "v0") // an overwritten record, so that the merge has something to drop
	mustClose(t, db)

	db = mustOpenWith(t, dir, 39)
	mustPut(t, db, "ka", "va") // 000002.data: the first file is over the limit already
	mustPut(t, db, "kb", "vb")
	mustPut(t, db, "kc", "vc") // 000003.data
	mustPut(t, db, "kd", "vd")
	mustPut(t, db, "ke", "ve") // 000004.data
	for _, key := range []string{"ka", "kb", "kc", "kd", "ke"} {
		want[key] = "v" + key[1:]
	}

	mustMerge(t, db)
	wantState(t, db, want)
	// The ten records of the old first file are all in the new first
	// file. From there on the files are filled as usual.
	wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(3), hintName(3), fileName(4))
	wantRecords(t, filepath.Join(dir, fileName(1)), append(first[1:], putRecord("k0", "v0")))
	wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("ka", "va"), putRecord("kb", "vb")})
	wantRecords(t, filepath.Join(dir, fileName(3)), []record{putRecord("kc", "vc"), putRecord("kd", "vd")})
	wantMerged(t, dir, 0, want)
	mustClose(t, db)

	db = mustOpenWith(t, dir, 39)
	defer db.Close()
	wantState(t, db, want)
}

// Merge checks every record that it copies. One that is damaged makes it
// fail, name the file and the offset, and leave the store and its files as
// they were.
func TestMergeFailsOnADamagedRecordThatItKeeps(t *testing.T) {
	db, dir := openStoreWithARecordToDrop(t)
	defer db.Close()
	path := filepath.Join(dir, fileName(1))
	intact := mustReadFile(t, path)

	// k2 is at offset 22 of 000001.data, 17 bytes long.
	for i := 22; i < 39; i++ {
		writeAt(t, path, int64(i), []byte{intact[i] ^ 0x40})
		before := readDir(t, dir)
		err := db.Merge()
		if err == nil {
			t.Fatalf("byte %d damaged: Merge succeeded", i)
		}
		for _, mention := range []string{fileName(1), "offset 22"} {
			if !strings.Contains(err.Error(), mention) {
				t.Fatalf("byte %d damaged: Merge failed with %q, which does not mention %q", i, err, mention)
			}
		}
		wantDirUnchanged(t, dir, before)
		wantValue(t, db, "k1", "v1")
		wantValue(t, db, "k3", "v3")
		wantGetError(t, db, "k2", fileName(1), "offset 22")
		writeAt(t, path, int64(i), intact[i:i+1])
	}

	mustMerge(t, db)
	want := map[string]string{"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4"}
	wantState(t, db, want)
	wantMerged(t, dir, 39, want)
}

// A damaged record that the store no longer needs does not stop Merge,
// which does not read it, and is gone afterwards.
func TestMergeDropsADamagedRecordThatItDoesNotKeep(t *testing.T) {
	for _, test := range []struct {
		name    string
		replace func(t *testing.T, db *minikv.DB)
		want    map[string]string
	}{
		{"overwritten", func(t *testing.T, db *minikv.DB) { mustPut(t, db, "k2", "v9") },
			map[string]string{"k1": "v1", "k2": "v9", "k3": "v3"}},
		{"deleted", func(t *testing.T, db *minikv.DB) { mustDelete(t, db, "k2") },
			map[string]string{"k1": "v1", "k3": "v3"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			db, dir := openTwoFileStore(t)
			defer db.Close()
			test.replace(t, db)
			// The length of the key, in the record of k2.
			writeAt(t, filepath.Join(dir, fileName(1)), 22+5, []byte{0xff})

			mustMerge(t, db)
			wantState(t, db, test.want)
			wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k1", "v1")})
			wantMerged(t, dir, 39, test.want)
		})
	}
}

func TestMergeFailsWhenAnOlderFileIsGone(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()
	mustPut(t, db, "k4", "v4")
	mustPut(t, db, "k5", "v5") // 000003.data
	if err := os.Remove(filepath.Join(dir, fileName(2))); err != nil {
		t.Fatal(err)
	}
	before := readDir(t, dir)

	err := db.Merge()
	if err == nil || !strings.Contains(err.Error(), fileName(2)) {
		t.Fatalf("Merge: %v, want an error that names %s", err, fileName(2))
	}
	wantDirUnchanged(t, dir, before)
	wantValue(t, db, "k1", "v1")
	wantValue(t, db, "k5", "v5")
}

// Files with the temporary names that Merge writes under, which are there
// when it starts, are replaced and do not stay.
func TestMergeReplacesLeftoverTemporaryFiles(t *testing.T) {
	db, dir := openStoreWithARecordToDrop(t)
	defer db.Close()
	for _, name := range []string{fileName(1) + ".tmp", hintName(1) + ".tmp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("left over ", 100)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4"}

	mustMerge(t, db)
	wantState(t, db, want)
	wantMerged(t, dir, 39, want)
}

// tempNames returns the names in dir that end in .tmp.
func tempNames(t *testing.T, dir string) (names []string) {
	t.Helper()
	for _, name := range dirNames(t, dir) {
		if strings.HasSuffix(name, ".tmp") {
			names = append(names, name)
		}
	}
	return names
}

// A program that stops in the middle of writing a hint file or the files
// of a merge leaves files with temporary names. Open removes them, whatever
// their number, and nothing else.
func TestOpenRemovesLeftoverTemporaryFiles(t *testing.T) {
	// 000001.data and 000002.data with their hint files, and 000003.data.
	dir, records := threeFiles(t)
	want := replayRecords(records)
	store := readDir(t, dir)

	leftovers := []string{
		fileName(1) + ".tmp", hintName(1) + ".tmp", // of older files
		fileName(3) + ".tmp", hintName(3) + ".tmp", // of the newest file
		fileName(7) + ".tmp", hintName(7) + ".tmp", // of no file
		fileName(999999) + ".tmp",
	}
	for i, name := range leftovers {
		// Empty, a few bytes, and a whole data file.
		content := [][]byte{nil, []byte("left over"), store[fileName(1)]}[i%3]
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// These stay: a directory with such a name, and names that are not
	// quite the ones the store writes under.
	if err := os.Mkdir(filepath.Join(dir, fileName(2)+".tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	strays := []string{"000001.tmp", "1.data.tmp", "0000001.hint.tmp", "000001.data.tmp.bak", "000001.data.tmpx", "notes.tmp"}
	for _, name := range strays {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not from the store"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	names := append(slices.Clone(strays), fileName(2)+".tmp")
	for name := range store {
		names = append(names, name)
	}

	// An Open that fails removes nothing.
	damaged := filepath.Join(dir, fileName(3))
	writeAt(t, damaged, 0, []byte{'X'})
	before := dirNames(t, dir)
	if db, err := minikv.Open(dir, nil); err == nil {
		db.Close()
		t.Fatal("Open succeeded on a store whose newest file is not a data file")
	}
	if got := dirNames(t, dir); !slices.Equal(got, before) {
		t.Fatalf("after an Open that failed the store directory holds %q, want %q", got, before)
	}
	writeAt(t, damaged, 0, []byte{'M'})

	for range 2 {
		db := mustOpen(t, dir)
		wantState(t, db, want)
		mustClose(t, db)
		wantNames(t, dir, names...)
		for name, content := range store {
			if !bytes.Equal(mustReadFile(t, filepath.Join(dir, name)), content) {
				t.Fatalf("Open changed %s", name)
			}
		}
	}

	// A directory with nothing in it but such a file is an empty store.
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, fileName(1)+".tmp"), store[fileName(1)], 0o644); err != nil {
		t.Fatal(err)
	}
	db := mustOpen(t, dir)
	defer db.Close()
	wantState(t, db, map[string]string{})
	wantNames(t, dir, fileName(1))
}

// A merge that dies while it still writes the merged files has changed
// nothing but for its temporary files: the ones it finished, and one data
// file with its hint file that stop anywhere. The next Open must find the
// store as it was and remove them, so that the directory is as it was
// before the merge.
func TestOpenAfterAMergeThatDiedWhileWriting(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	for i := 1; i <= 6; i++ {
		mustPut(t, db, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i))
	}
	mustPut(t, db, "k1", "v7") // 000004.data
	mustDelete(t, db, "k4")
	want := map[string]string{"k1": "v7", "k2": "v2", "k3": "v3", "k5": "v5", "k6": "v6"}
	mustClose(t, db)
	before := readDir(t, dir)

	// The temporary files of a merge, as they are when all are written.
	db = mustOpenWith(t, dir, 39)
	var written map[string][]byte
	db.AfterMergeStep(func(what string) {
		if what == minikv.StepSyncedDir && written == nil {
			written = readDir(t, dir)
		}
	})
	mustMerge(t, db)
	mustClose(t, db)
	var merged []string // the temporary names of the merged data files
	for name := range written {
		if _, ok := before[name]; !ok && strings.HasSuffix(name, ".data.tmp") {
			merged = append(merged, name)
		}
	}
	slices.Sort(merged)
	if len(merged) != 2 || len(written) != len(before)+4 {
		t.Fatalf("the merge wrote %q, want two data files and two hint files under temporary names", merged)
	}

	directories := 0
	for i, name := range merged {
		hint := strings.TrimSuffix(name, ".data.tmp") + ".hint.tmp"
		// The files before this one are whole. This one stops after
		// size bytes, and its hint file, which is written with it, in
		// about the same place.
		for size := 0; size <= len(written[name]); size++ {
			left := maps.Clone(before)
			for _, whole := range merged[:i] {
				left[whole] = written[whole]
				wholeHint := strings.TrimSuffix(whole, ".data.tmp") + ".hint.tmp"
				left[wholeHint] = written[wholeHint]
			}
			left[name] = written[name][:size]
			left[hint] = written[hint][:len(written[hint])*size/len(written[name])]
			died := copyStore(t, left)
			directories++

			db := mustOpenWith(t, died, 39)
			wantState(t, db, want)
			mustClose(t, db)
			wantDirUnchanged(t, died, before)

			// The store merges as if nothing had happened.
			if size%10 == 0 {
				db := mustOpenWith(t, died, 39)
				mustMerge(t, db)
				wantState(t, db, want)
				mustClose(t, db)
				wantMerged(t, died, 39, want)
			}
		}
	}
	if directories < 60 {
		t.Fatalf("only %d directories were opened", directories)
	}
}

// The new files take the place of the old ones one at a time. If that
// stops half-way, the store must still hold everything, in the files that
// are there by then: here 000001.data is a merged file and the others are
// the old ones.
func TestMergeThatFailsHalfWayLosesNothing(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	for i := 1; i <= 6; i++ {
		mustPut(t, db, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i))
	}
	mustPut(t, db, "k1", "v7") // 000004.data
	mustPut(t, db, "k7", "v8")
	want := map[string]string{"k1": "v7", "k2": "v2", "k3": "v3", "k4": "v4", "k5": "v5", "k6": "v6", "k7": "v8"}
	old := readDir(t, dir)

	// A directory that is not empty where the hint file of 000002.data
	// is: Merge cannot remove it, so it cannot put the second merged
	// file in place.
	block := filepath.Join(dir, hintName(2))
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(block, "in the way"), 0o755); err != nil {
		t.Fatal(err)
	}

	check := func() {
		t.Helper()
		wantNames(t, dir, fileName(1), hintName(1), fileName(2), hintName(2), fileName(3), hintName(3), fileName(4))
		wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k2", "v2"), putRecord("k3", "v3")})
		wantHint(t, dir, 1)
		for _, name := range []string{fileName(2), fileName(3), hintName(3), fileName(4)} {
			if !bytes.Equal(mustReadFile(t, filepath.Join(dir, name)), old[name]) {
				t.Fatalf("%s changed", name)
			}
		}
		wantState(t, db, want)
	}
	if err := db.Merge(); err == nil {
		t.Fatal("Merge succeeded with a directory in the place of a hint file it has to remove")
	}
	check()

	// Writes and another merge that fails find the store in order, and
	// so does the next Open.
	mustPut(t, db, "k8", "v9") // 000005.data
	want["k8"] = "v9"
	wantState(t, db, want)
	if err := db.Merge(); err == nil {
		t.Fatal("the second Merge succeeded")
	}
	wantState(t, db, want)
	mustClose(t, db)
	db = mustOpenWith(t, dir, 39)
	defer db.Close()
	wantState(t, db, want)

	// With the directory out of the way the merge goes through.
	if err := os.RemoveAll(block); err != nil {
		t.Fatal(err)
	}
	mustMerge(t, db)
	wantState(t, db, want)
	wantMerged(t, dir, 39, want)
}

// TestAgainstMapWithMerges runs the model test with a limit that spreads
// the records over many files, and at random moments merges, reopens, or
// does both. After every merge the files must be what Merge promises, and
// at the end they must hold exactly what the map holds.
func TestAgainstMapWithMerges(t *testing.T) {
	const limit = 1000
	dir := t.TempDir()
	calls, merges, severalFiles := 0, 0, 0
	merge := func(db *minikv.DB) {
		t.Helper()
		mustMerge(t, db)
		merges++
		if wantMerged(t, dir, limit, nil) > 1 {
			severalFiles++
		}
	}
	step := func(db *minikv.DB) *minikv.DB {
		t.Helper()
		calls++
		if calls%3 != 0 {
			merge(db)
		}
		if calls%3 != 1 {
			mustClose(t, db)
			db = mustOpenWith(t, dir, limit)
		}
		return db
	}

	db, writes := runAgainstMap(t, mustOpenWith(t, dir, limit), step)
	merge(db)
	mustClose(t, db)
	wantMerged(t, dir, limit, replayRecords(writes))
	if merges < 100 || severalFiles < 100 {
		t.Fatalf("%d merges, %d of which left more than one merged file", merges, severalFiles)
	}
}

// A merged file whose hint file cannot be written goes without one, as at
// rollover, and Merge succeeds. The hint file of the old data file with
// its number must not stay next to it: it is of another file.
func TestMergeSurvivesAHintFileThatCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	mustPut(t, db, "k1", "v3") // 000002.data
	mustPut(t, db, "k3", "v4")
	mustPut(t, db, "k2", "v5") // 000003.data
	mustPut(t, db, "k4", "v6")
	mustPut(t, db, "k5", "v7") // 000004.data
	want := map[string]string{"k1": "v3", "k2": "v5", "k3": "v4", "k4": "v6", "k5": "v7"}

	// A directory where the hint file of the first merged file is
	// written.
	block := filepath.Join(dir, hintName(1)+".tmp")
	if err := os.Mkdir(block, 0o755); err != nil {
		t.Fatal(err)
	}
	mustMerge(t, db)
	wantState(t, db, want)
	wantNames(t, dir, fileName(1), hintName(1)+".tmp", fileName(2), hintName(2), fileName(4))
	wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k1", "v3"), putRecord("k3", "v4")})
	wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("k2", "v5"), putRecord("k4", "v6")})
	wantHint(t, dir, 2)
	mustClose(t, db)

	// The next Open reads the file and writes the hint file.
	if err := os.Remove(block); err != nil {
		t.Fatal(err)
	}
	db = mustOpenWith(t, dir, 39)
	defer db.Close()
	wantState(t, db, want)
	wantMerged(t, dir, 39, want)
}

// dirChange is one change that Merge made to the directory of a store: the
// names that went, and the names that came or got another content.
type dirChange struct {
	what    string
	removed []string
	set     map[string][]byte
}

// changeBetween returns the change that turns the directory before into
// the directory after.
func changeBetween(what string, before, after map[string][]byte) dirChange {
	change := dirChange{what: what, set: make(map[string][]byte)}
	for name := range before {
		if _, ok := after[name]; !ok {
			change.removed = append(change.removed, name)
		}
	}
	for name, content := range after {
		if old, ok := before[name]; !ok || !bytes.Equal(old, content) {
			change.set[name] = content
		}
	}
	return change
}

// subsets returns ways to pick from n things, as n booleans each: every
// way there is for up to four things. For more, where that would be too
// many, it returns all of them, the last one alone, all but the first, and
// two picks made by rng.
func subsets(n int, rng *rand.Rand) (picks [][]bool) {
	if n <= 4 {
		for mask := range 1 << n {
			pick := make([]bool, n)
			for i := range pick {
				pick[i] = mask&(1<<i) != 0
			}
			picks = append(picks, pick)
		}
		return picks
	}
	all, last, allButFirst := slices.Repeat([]bool{true}, n), make([]bool, n), slices.Repeat([]bool{true}, n)
	last[n-1], allButFirst[0] = true, false
	picks = append(picks, all, last, allButFirst)
	for range 2 {
		pick := make([]bool, n)
		for i := range pick {
			pick[i] = rng.Intn(2) == 0
		}
		picks = append(picks, pick)
	}
	return picks
}

// mergeStoppingAtEveryStep runs Merge on db, the store in dir, and looks
// at what it would leave behind if it did not get to the end, for one of
// two reasons.
//
// The program dies. After every single change that Merge makes to the
// directory once the merged files are written, the directory as it is at
// that moment is what would be left.
//
// The power fails. Then only what was synced is sure to be on disk. Of the
// changes that Merge made to the directory since it last synced it, any
// may be missing, a later one no less than an earlier one. So after every
// change, every directory that is the last synced one with some of the
// changes since is what could be left; where Merge makes more than four
// changes without a sync, only some of those are tried, see subsets. Before the first change Merge must
// have synced the newest data file, whose records are the reason why older
// ones are dropped, and the directory, which nothing else in the store
// syncs.
//
// Each of these directories is copied, and wantStoreAfterDying checks the
// copy. mergeStoppingAtEveryStep returns how many there were.
func mergeStoppingAtEveryStep(t *testing.T, db *minikv.DB, dir string, limit int64, sameLimit bool, want map[string]string) (directories int) {
	t.Helper()
	return mergeStoppingAtEveryStepWith(t, db, dir, func(t *testing.T, left map[string][]byte) {
		wantStoreAfterDying(t, copyStore(t, left), limit, sameLimit, want)
	})
}

// mergeStoppingAtEveryStepWith is mergeStoppingAtEveryStep with another
// check: it calls check, in a subtest of its own, with the files of every
// directory that the merge could leave behind, by name.
func mergeStoppingAtEveryStepWith(t *testing.T, db *minikv.DB, dir string, check func(t *testing.T, left map[string][]byte)) (directories int) {
	t.Helper()
	var (
		newestSynced bool
		synced       map[string][]byte // the directory at the last sync
		last         map[string][]byte // the directory at the last call
		pending      []dirChange       // the changes since the last sync
		step         int
	)
	seen := make(map[string]bool)
	rng := rand.New(rand.NewSource(1))
	db.AfterMergeStep(func(what string) {
		now := readDir(t, dir)
		switch what {
		case minikv.StepSyncedNewest:
			newestSynced = true
		case minikv.StepSyncedDir:
			synced, pending = now, nil
		default:
			step++
			if !newestSynced {
				t.Fatalf("step %d: Merge %s before it synced the newest data file", step, what)
			}
			if synced == nil {
				t.Fatalf("step %d: Merge %s before it synced the directory", step, what)
			}
			pending = append(pending, changeBetween(what, last, now))
		}
		last = now
		if synced == nil {
			return
		}

		for _, pick := range subsets(len(pending), rng) {
			left := maps.Clone(synced)
			var lost []string
			for i, change := range pending {
				if !pick[i] {
					lost = append(lost, change.what)
					continue
				}
				for _, name := range change.removed {
					delete(left, name)
				}
				maps.Copy(left, change.set)
			}
			var print strings.Builder
			for _, name := range slices.Sorted(maps.Keys(left)) {
				fmt.Fprintf(&print, "%s %d %s ", name, len(left[name]), left[name])
			}
			if seen[print.String()] {
				continue
			}
			seen[print.String()] = true
			directories++

			name := fmt.Sprintf("step %d: %s", step, what)
			if len(lost) > 0 {
				name += ", then a power loss that undid: " + strings.Join(lost, ", ")
			}
			t.Run(name, func(t *testing.T) {
				check(t, left)
			})
		}
	})
	defer db.AfterMergeStep(nil)
	mustMerge(t, db)
	return directories
}

// wantStoreAfterDying checks that dir, which a merge left half done, opens
// as a store that holds exactly want, and that the store can go on from
// there. Open must leave the data files alone, give every one but the
// newest its hint file, and remove the temporary files of the merge that
// died. A merge of that store, a put and another Open must each find it in
// order, and the merge must leave the directory as wantMerged wants it.
// sameLimit says that the files were written with limit, so that the
// merged files must keep to it.
func wantStoreAfterDying(t *testing.T, dir string, limit int64, sameLimit bool, want map[string]string) {
	t.Helper()
	before := readDir(t, dir)
	db := mustOpenWith(t, dir, limit)
	wantState(t, db, want)
	data := dataFileNames(t, dir)
	for i, name := range data {
		if !bytes.Equal(mustReadFile(t, filepath.Join(dir, name)), before[name]) {
			t.Fatalf("Open changed %s", name)
		}
		if i < len(data)-1 {
			var number int
			fmt.Sscanf(name, "%06d.data", &number)
			wantHint(t, dir, number)
		}
	}
	if left := tempNames(t, dir); len(left) > 0 {
		t.Fatalf("Open left the temporary files %q", left)
	}

	mustMerge(t, db)
	wantState(t, db, want)
	if sameLimit {
		wantMerged(t, dir, limit, want)
	} else {
		wantMerged(t, dir, 0, want)
	}

	mustPut(t, db, "put after the merge", "v")
	mustClose(t, db)
	db = mustOpenWith(t, dir, limit)
	defer db.Close()
	wantValue(t, db, "put after the merge", "v")
	mustDelete(t, db, "put after the merge")
	wantState(t, db, want)
}

// If the program dies or the power fails while Merge puts the merged files
// in the place of the old ones, the directory must still open as the same
// store, whichever step was the last one and whichever of the steps that
// were not synced yet the power loss undid. Every store here is merged
// once, and every directory that could be left is opened; see
// mergeStoppingAtEveryStep.
func TestMergeLeavesAWholeStoreAtEveryStep(t *testing.T) {
	// model is a store with the map that says what it must hold.
	type model struct {
		t    *testing.T
		db   *minikv.DB
		want map[string]string
	}
	put := func(m *model, key, value string) {
		m.t.Helper()
		mustPut(m.t, m.db, key, value)
		m.want[key] = value
	}
	del := func(m *model, key string) {
		m.t.Helper()
		mustDelete(m.t, m.db, key)
		delete(m.want, key)
	}
	open := func(t *testing.T, dir string, limit int64) *model {
		return &model{t: t, db: mustOpenWith(t, dir, limit), want: make(map[string]string)}
	}
	// Four older files of two records, of which four records are
	// current, and a newest file that replaces one more.
	twoToAFile := func(t *testing.T, dir string) *model {
		m := open(t, dir, 39)
		for i := 1; i <= 6; i++ {
			put(m, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i))
		}
		put(m, "k1", "v7") // 000004.data
		del(m, "k4")
		put(m, "k7", "v8") // 000005.data
		put(m, "k2", "v9")
		return m
	}

	for _, test := range []struct {
		name      string
		limit     int64 // of the merge, and of the stores opened after it
		sameLimit bool  // the files were written with that limit too
		left      int   // how many directories the merge must be stopped with at least
		fill      func(t *testing.T, dir string) *model
	}{
		{"two records to a file", 39, true, 16, twoToAFile},

		{"a second merge", 39, true, 28, func(t *testing.T, dir string) *model {
			m := twoToAFile(t, dir)
			mustMerge(t, m.db) // leaves 000001, 000002 and 000005
			del(m, "k3")
			put(m, "k8", "va") // 000006.data
			put(m, "k5", "vb")
			del(m, "k6") // 000007.data
			put(m, "k6", "vc")
			put(m, "k9", "vd") // 000008.data
			return m
		}},

		{"nothing current in the older files", 39, true, 6, func(t *testing.T, dir string) *model {
			m := open(t, dir, 39)
			for round := range 3 {
				put(m, "k1", fmt.Sprintf("v%d", 2*round))
				put(m, "k2", fmt.Sprintf("v%d", 2*round+1))
			}
			return m
		}},

		// Every record in a file of its own, so that one merged file
		// takes the place of fourteen old ones, most of which are removed
		// one by one with newer values and tombstones in them.
		{"many files into few", 100, false, 70, func(t *testing.T, dir string) *model {
			m := open(t, dir, 1)
			for i := range 10 {
				put(m, fmt.Sprintf("k%d", i%6), fmt.Sprintf("v%d", i))
			}
			del(m, "k1")
			del(m, "k2")
			put(m, "k2", "back")
			del(m, "k5")
			put(m, "k0", "last")
			mustClose(t, m.db)
			m.db = mustOpenWith(t, dir, 100)
			return m
		}},

		// One old file that is far over the limit of the merge: its
		// records stay together in the first merged file.
		{"a smaller limit", 39, false, 12, func(t *testing.T, dir string) *model {
			m := open(t, dir, 0)
			for i := range 10 {
				put(m, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i))
			}
			put(m, "k0", "w0")
			del(m, "k5")
			mustClose(t, m.db)
			m.db = mustOpenWith(t, dir, 39)
			put(m, "ka", "va") // 000002.data
			del(m, "k6")
			put(m, "kc", "vc") // 000003.data
			put(m, "k7", "w7")
			put(m, "ke", "ve") // 000004.data
			return m
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			m := test.fill(t, dir)
			defer m.db.Close()
			left := mergeStoppingAtEveryStep(t, m.db, dir, test.limit, test.sameLimit, m.want)
			if left < test.left {
				t.Fatalf("the merge was stopped with %d directories, want at least %d", left, test.left)
			}
			wantState(t, m.db, m.want)
			if test.sameLimit {
				wantMerged(t, dir, test.limit, m.want)
			}
		})
	}

	// Random puts and deletes, merged three times on the way: each merge
	// takes the merged files of the one before and the files closed
	// since.
	t.Run("random", func(t *testing.T) {
		const limit = 400
		dir := t.TempDir()
		m := open(t, dir, limit)
		defer m.db.Close()
		rng := rand.New(rand.NewSource(1))
		left := 0
		for round := range 3 {
			for range 80 {
				key := fmt.Sprintf("key-%d", rng.Intn(30))
				if rng.Intn(3) == 0 {
					del(m, key)
				} else {
					put(m, key, fmt.Sprintf("value %d of round %d", rng.Intn(1000000), round))
				}
			}
			left += mergeStoppingAtEveryStep(t, m.db, dir, limit, true, m.want)
			wantState(t, m.db, m.want)
			wantMerged(t, dir, limit, m.want)
		}
		if left < 80 {
			t.Fatalf("the three merges were stopped with %d directories together", left)
		}
	})
}

// Merge drops the tombstones. If it stops half-way, a key that was deleted
// must not come back: no directory that it can leave behind may hold a put
// of the key without the tombstone that came after it. That rests on the
// order of the steps, in which the file with the value always goes before
// the file with its tombstone, and on the syncs that keep that order
// through a power loss.
//
// Every store here has the key d1, which was put and then deleted, in
// another place with respect to the files that the merge replaces and the
// ones it removes. Each is merged once, and every directory that the merge
// can leave if the program dies or the power fails is looked at twice: its
// records are read with the tests' own parser, and it is opened.
func TestMergeThatStopsDoesNotBringBackDeletedKeys(t *testing.T) {
	const deleted = "d1"
	// A store with two records to a file, and what it must hold.
	type model struct {
		t    *testing.T
		db   *minikv.DB
		want map[string]string
	}
	open := func(t *testing.T, dir string) *model {
		return &model{t: t, db: mustOpenWith(t, dir, 39), want: make(map[string]string)}
	}
	// ops makes the puts and deletes that the words say: "a1=v1" puts,
	// "-d1" deletes.
	ops := func(m *model, words ...string) {
		m.t.Helper()
		for _, word := range words {
			if key, ok := strings.CutPrefix(word, "-"); ok {
				mustDelete(m.t, m.db, key)
				delete(m.want, key)
				continue
			}
			key, value, _ := strings.Cut(word, "=")
			mustPut(m.t, m.db, key, value)
			m.want[key] = value
		}
	}

	for _, test := range []struct {
		name string
		// files is the data files that the store must have before the
		// merge, in the words of ops, to show where the value and the
		// tombstone are; the last one is the newest.
		files [][]string
		// merged is how many of the older files a merged file replaces;
		// the others are removed.
		merged int
		// stays says that the tombstone is not dropped by this merge.
		stays bool
		fill  func(t *testing.T, dir string) *model
	}{
		{
			name: "the value and the tombstone in files that are replaced",
			files: [][]string{
				{"d1=x1", "a1=v1"}, {"a2=v2", "a3=v3"}, {"-d1", "a4=v4"}, {"a5=v5", "a6=v6"}, {"a7=v7", "a8=v8"}, {"a9=v9"},
			},
			merged: 4,
			fill: func(t *testing.T, dir string) *model {
				m := open(t, dir)
				ops(m, "d1=x1", "a1=v1", "a2=v2", "a3=v3", "-d1", "a4=v4", "a5=v5", "a6=v6", "a7=v7", "a8=v8", "a9=v9")
				return m
			},
		},
		{
			name: "the value in a file that is replaced, the tombstone in one that is removed",
			files: [][]string{
				{"d1=x1", "a1=v1"}, {"a1=v2", "a2=v3"}, {"-d1", "a2=v4"}, {"a3=v5"},
			},
			merged: 1,
			fill: func(t *testing.T, dir string) *model {
				m := open(t, dir)
				ops(m, "d1=x1", "a1=v1", "a1=v2", "a2=v3", "-d1", "a2=v4", "a3=v5")
				return m
			},
		},
		{
			name: "the value and the tombstone in files that are removed",
			files: [][]string{
				{"a1=v1", "a2=v2"}, {"d1=x1", "a1=v3"}, {"a2=v4", "-d1"}, {"a3=v5"},
			},
			merged: 1,
			fill: func(t *testing.T, dir string) *model {
				m := open(t, dir)
				ops(m, "a1=v1", "a2=v2", "d1=x1", "a1=v3", "a2=v4", "-d1", "a3=v5")
				return m
			},
		},
		{
			name: "the value and the tombstone in the same file",
			files: [][]string{
				{"d1=x1", "-d1"}, {"a1=v1", "a2=v2"}, {"a3=v3"},
			},
			merged: 1,
			fill: func(t *testing.T, dir string) *model {
				m := open(t, dir)
				ops(m, "d1=x1", "-d1", "a1=v1", "a2=v2", "a3=v3")
				return m
			},
		},
		{
			name: "the tombstone in the newest file",
			files: [][]string{
				{"d1=x1", "a1=v1"}, {"a2=v2", "a3=v3"}, {"-d1", "a4=v4"},
			},
			merged: 2,
			stays:  true,
			fill: func(t *testing.T, dir string) *model {
				m := open(t, dir)
				ops(m, "d1=x1", "a1=v1", "a2=v2", "a3=v3", "-d1", "a4=v4")
				return m
			},
		},
		{
			// The first value is in a file that an earlier merge wrote.
			name: "put and deleted twice",
			files: [][]string{
				{"d1=x1", "a1=v1"}, {"a2=v2", "a3=v3"}, {"a4=v4", "-d1"}, {"d1=x2", "a5=v5"}, {"-d1", "a6=v6"}, {"a7=v7"},
			},
			merged: 3,
			fill: func(t *testing.T, dir string) *model {
				m := open(t, dir)
				ops(m, "d1=x1", "a1=v1", "a2=v2", "a3=v3", "a4=v4")
				mustMerge(t, m.db)
				ops(m, "-d1", "d1=x2", "a5=v5", "-d1", "a6=v6", "a7=v7")
				return m
			},
		},
		{
			// A merge that died after its first file was in place left
			// the value twice: in that merged file, and in the old
			// file it was copied from. The key is deleted afterwards.
			name: "the value twice, after a merge that died",
			files: [][]string{
				{"a1=v2", "d1=x1"}, {"d1=x1", "a2=v3"}, {"a3=v4", "a4=v5"}, {"a5=v6", "-d1"}, {"a6=v7"},
			},
			merged: 3,
			fill: func(t *testing.T, dir string) *model {
				first := t.TempDir()
				m := open(t, first)
				ops(m, "a1=v1", "a1=v2", "d1=x1", "a2=v3", "a3=v4", "a4=v5", "a5=v6")
				var died map[string][]byte
				m.db.AfterMergeStep(func(what string) {
					if what == "put the merged "+fileName(1)+" in place" {
						died = readDir(t, first)
					}
				})
				mustMerge(t, m.db)
				mustClose(t, m.db)
				if died == nil {
					t.Fatal("the first merge did not put a merged 000001.data in place")
				}
				for name, content := range died {
					if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
						t.Fatal(err)
					}
				}
				m.db = mustOpenWith(t, dir, 39)
				wantState(t, m.db, m.want)
				ops(m, "-d1", "a6=v7")
				return m
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			m := test.fill(t, dir)
			defer m.db.Close()
			wantNotFound(t, m.db, deleted)

			// The store is the one that the test is about.
			data := dataFileNames(t, dir)
			if len(data) != len(test.files) {
				t.Fatalf("the store has the data files %q, want %d", data, len(test.files))
			}
			for i, words := range test.files {
				var want []record
				for _, word := range words {
					if key, ok := strings.CutPrefix(word, "-"); ok {
						want = append(want, tombstone(key))
					} else {
						key, value, _ := strings.Cut(word, "=")
						want = append(want, putRecord(key, value))
					}
				}
				wantRecords(t, filepath.Join(dir, data[i]), want)
			}

			// How many of the directories that the merge can leave have
			// both a put of the key and a tombstone for it, and how
			// many have neither any more.
			both, neither := 0, 0
			directories := mergeStoppingAtEveryStepWith(t, m.db, dir, func(t *testing.T, left map[string][]byte) {
				died := copyStore(t, left)

				// What the files say, in the order the store reads
				// them: after the last put of the key there must be a
				// tombstone.
				puts, tombstones, last := 0, 0, record{tombstone: true}
				for _, name := range dataFileNames(t, died) {
					for _, r := range readRecords(t, filepath.Join(died, name)) {
						if string(r.key) != deleted {
							continue
						}
						last = r
						if r.tombstone {
							tombstones++
						} else {
							puts++
						}
					}
				}
				if !last.tombstone {
					t.Fatalf("the data files hold %d puts of %q and %d tombstones for it, and the last record of the key is %v: the key is back",
						puts, deleted, tombstones, last)
				}
				switch {
				case puts > 0 && tombstones > 0:
					both++
				case puts == 0 && tombstones == 0:
					neither++
				}
				if test.stays && tombstones == 0 {
					t.Fatalf("the tombstone for %q, which is in the newest file, is gone", deleted)
				}

				// What the store says.
				db := mustOpenWith(t, died, 39)
				wantNotFound(t, db, deleted)
				mustClose(t, db)
				wantStoreAfterDying(t, died, 39, true, m.want)
			})

			wantNotFound(t, m.db, deleted)
			wantState(t, m.db, m.want)
			if got := wantMerged(t, dir, 39, m.want); got != test.merged {
				t.Fatalf("the merge left %d merged files, want %d", got, test.merged)
			}
			// The merge must have been stopped while the tombstone was
			// still there, and after it had gone.
			if both == 0 || (neither == 0) != test.stays {
				t.Fatalf("of %d directories, %d hold a put of %q and a tombstone for it and %d hold neither", directories, both, deleted, neither)
			}
			t.Logf("%d directories: %d with a put and a tombstone, %d with neither", directories, both, neither)
		})
	}
}
