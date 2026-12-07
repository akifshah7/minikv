package minikv_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"minikv"
)

func hintName(number int) string {
	return fmt.Sprintf("%06d.hint", number)
}

// hintHeader is what every hint file starts with: the magic bytes and the
// format version.
var hintHeader = []byte{'M', 'K', 'V', 'H', 0x01}

// hintEntry is what a hint file says about one record of its data file.
type hintEntry struct {
	key       []byte
	tombstone bool
	valueLen  int
	offset    int64 // of the record in the data file
}

func (e hintEntry) String() string {
	if e.tombstone {
		return fmt.Sprintf("delete %q at offset %d", e.key, e.offset)
	}
	return fmt.Sprintf("put %q with a value of %d bytes at offset %d", e.key, e.valueLen, e.offset)
}

// readHint parses the hint file at path and returns its entries in file
// order and the size it records for its data file. It fails the test
// unless the file is a header, whole entries and a trailer with the right
// number of entries and the right checksum. Like readRecords it is written
// separately from the store's code.
func readHint(t *testing.T, path string) (entries []hintEntry, dataSize int64) {
	t.Helper()
	data := mustReadFile(t, path)
	if !bytes.HasPrefix(data, hintHeader) {
		t.Fatalf("%s starts with % x, want the hint file header % x", path, data[:min(len(data), len(hintHeader))], hintHeader)
	}
	if len(data) < len(hintHeader)+20 {
		t.Fatalf("%s is %d bytes, too short for a header and a trailer", path, len(data))
	}
	trailer := data[len(data)-20:]
	if got, want := binary.LittleEndian.Uint32(trailer[16:]), crc32c(data[:len(data)-4]); got != want {
		t.Fatalf("%s has checksum %08x, want %08x", path, got, want)
	}

	for offset := len(hintHeader); offset < len(data)-20; {
		rest := data[offset : len(data)-20]
		if len(rest) < 17 {
			t.Fatalf("%s: %d stray bytes at offset %d, too few for an entry", path, len(rest), offset)
		}
		flags := rest[0]
		keyLen := int(binary.LittleEndian.Uint32(rest[1:]))
		valueLen := int(binary.LittleEndian.Uint32(rest[5:]))
		if len(rest) < 17+keyLen {
			t.Fatalf("%s: entry at offset %d has a key of %d bytes, the file has %d left", path, offset, keyLen, len(rest)-17)
		}
		if flags > 1 {
			t.Fatalf("%s: entry at offset %d has flags %02x, want 00 or 01", path, offset, flags)
		}
		if flags == 1 && valueLen != 0 {
			t.Fatalf("%s: tombstone at offset %d has a value length of %d", path, offset, valueLen)
		}
		entries = append(entries, hintEntry{
			key:       rest[17 : 17+keyLen],
			tombstone: flags == 1,
			valueLen:  valueLen,
			offset:    int64(binary.LittleEndian.Uint64(rest[9:])),
		})
		offset += 17 + keyLen
	}
	if count := binary.LittleEndian.Uint64(trailer); count != uint64(len(entries)) {
		t.Fatalf("%s says it has %d entries and has %d", path, count, len(entries))
	}
	return entries, int64(binary.LittleEndian.Uint64(trailer[8:]))
}

// wantHint checks that the data file with the given number in dir has a
// hint file, and that it says exactly what the data file holds: an entry
// for every record, in order, with the offset of that record, and the size
// of the file.
func wantHint(t *testing.T, dir string, number int) {
	t.Helper()
	dataPath := filepath.Join(dir, fileName(number))
	path := filepath.Join(dir, hintName(number))

	var want []hintEntry
	offset := int64(len(fileHeader))
	for _, r := range readRecords(t, dataPath) {
		want = append(want, hintEntry{key: r.key, tombstone: r.tombstone, valueLen: len(r.value), offset: offset})
		offset += int64(13 + len(r.key) + len(r.value))
	}

	got, dataSize := readHint(t, path)
	if dataSize != offset {
		t.Fatalf("%s says its data file is %d bytes, and it is %d", path, dataSize, offset)
	}
	if len(got) != len(want) {
		t.Fatalf("%s has %d entries, want %d", path, len(got), len(want))
	}
	for i := range want {
		if !bytes.Equal(got[i].key, want[i].key) || got[i].tombstone != want[i].tombstone ||
			got[i].valueLen != want[i].valueLen || got[i].offset != want[i].offset {
			t.Fatalf("%s: entry %d is %v, want %v", path, i, got[i], want[i])
		}
	}
}

// The bytes of a hint file, written out by hand. The data file holds a put
// of k1 at offset 5 and a tombstone for k2 at offset 22, and is 37 bytes.
func TestHintFileLayout(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 37)
	defer db.Close()
	mustPut(t, db, "k1", "v1")
	mustDelete(t, db, "k2")
	if names := dirNames(t, dir); !slices.Equal(names, []string{fileName(1)}) {
		t.Fatalf("before the data file is full the store directory holds %q, want only %s", names, fileName(1))
	}
	mustPut(t, db, "k3", "v3") // does not fit, and starts the next file

	want := []byte{
		'M', 'K', 'V', 'H', 0x01, // magic number and version

		0x00,                   // flags: a put
		0x02, 0x00, 0x00, 0x00, // key length
		0x02, 0x00, 0x00, 0x00, // value length
		0x05, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // offset of the record
		'k', '1',

		0x01,                   // flags: a tombstone
		0x02, 0x00, 0x00, 0x00, // key length
		0x00, 0x00, 0x00, 0x00, // value length
		0x16, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // offset of the record
		'k', '2',

		0x02, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // number of entries
		0x25, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, // size of the data file
	}
	want = binary.LittleEndian.AppendUint32(want, crc32c(want))

	if got := mustReadFile(t, filepath.Join(dir, hintName(1))); !bytes.Equal(got, want) {
		t.Fatalf("%s is\n% x, want\n% x", hintName(1), got, want)
	}
	if names, want := dirNames(t, dir), []string{fileName(1), hintName(1), fileName(2)}; !slices.Equal(names, want) {
		t.Fatalf("the store directory holds %q, want %q", names, want)
	}
}

// Keys that are empty, binary and longer than any buffer, values that are
// empty and large, and a record that is larger than the file limit: the
// hint file has the right entry for each.
func TestHintFileOfUnusualRecords(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 1000)
	defer db.Close()

	longKey := strings.Repeat("long key ", 20_000) // 180 KB
	records := [][]record{
		{putRecord("", "empty key"), putRecord("empty value", ""), putRecord("\x00\xff\n", "\x00"), tombstone(""), tombstone("never put")},
		{putRecord(longKey, "v")},
		{tombstone(longKey)},
		{putRecord("large value", strings.Repeat("x", 300_000))},
		{putRecord("last", "")},
	}
	for _, file := range records {
		for _, r := range file {
			if r.tombstone {
				mustDelete(t, db, string(r.key))
			} else {
				mustPut(t, db, string(r.key), string(r.value))
			}
		}
	}
	wantFiles(t, dir, records...)
}

// The hint file lists every record of its data file, also those that an
// earlier session wrote before the file was full.
func TestHintFileCoversEarlierSessions(t *testing.T) {
	dir := t.TempDir()
	var puts []record
	for i := 1; i <= 7; i++ {
		db := mustOpenWith(t, dir, 64) // room for the header and three records
		key, value := fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i)
		mustPut(t, db, key, value)
		puts = append(puts, putRecord(key, value))
		mustClose(t, db)
	}
	wantFiles(t, dir, puts[0:3], puts[3:6], puts[6:7])
}

// Closing the store does not write a hint file for the newest data file,
// which the next session goes on adding to.
func TestNoHintFileForTheNewestDataFile(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 64)
	mustPut(t, db, "k1", "v1")
	mustClose(t, db)
	wantFiles(t, dir, []record{putRecord("k1", "v1")})

	db = mustOpen(t, dir)
	mustClose(t, db)
	wantFiles(t, dir, []record{putRecord("k1", "v1")})
}

// A hint file that is already there when its data file is closed, whatever
// is in it, is replaced by the right one.
func TestRolloverReplacesAnExistingHintFile(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	defer db.Close()
	mustPut(t, db, "k1", "v1")
	for _, name := range []string{hintName(1), hintName(1) + ".tmp"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("left by something else"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	mustPut(t, db, "k2", "v2")
	mustPut(t, db, "k3", "v3")
	wantFiles(t, dir, []record{putRecord("k1", "v1"), putRecord("k2", "v2")}, []record{putRecord("k3", "v3")})
}

// A store works the same without a hint file, so a hint file that cannot be
// written does not fail the Put or Delete that closed the data file. The
// store carries on, without that hint file and without leaving a part of
// one behind.
func TestRolloverSurvivesAHintFileThatCannotBeWritten(t *testing.T) {
	// Each of these puts a directory where a file has to go.
	for _, test := range []struct {
		name  string
		block func(t *testing.T, dir string) (left []string)
	}{
		{"the temporary file cannot be created", func(t *testing.T, dir string) []string {
			if err := os.Mkdir(filepath.Join(dir, hintName(1)+".tmp"), 0o755); err != nil {
				t.Fatal(err)
			}
			return []string{hintName(1) + ".tmp"}
		}},
		{"the temporary file cannot be renamed", func(t *testing.T, dir string) []string {
			if err := os.MkdirAll(filepath.Join(dir, hintName(1), "in the way"), 0o755); err != nil {
				t.Fatal(err)
			}
			return []string{hintName(1)}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			db := mustOpenWith(t, dir, 39)
			mustPut(t, db, "k1", "v1")
			left := test.block(t, dir)

			mustPut(t, db, "k2", "v2")
			mustPut(t, db, "k3", "v3") // closes 000001.data
			mustDelete(t, db, "k1")
			mustPut(t, db, "k4", "v4") // closes 000002.data
			want := map[string]string{"k2": "v2", "k3": "v3", "k4": "v4"}
			wantState(t, db, want)
			mustClose(t, db)

			// The first data file has no hint file, the second has.
			names := append([]string{fileName(1), fileName(2), hintName(2), fileName(3)}, left...)
			slices.Sort(names)
			if got := dirNames(t, dir); !slices.Equal(got, names) {
				t.Fatalf("the store directory holds %q, want %q", got, names)
			}
			wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k1", "v1"), putRecord("k2", "v2")})
			wantRecords(t, filepath.Join(dir, fileName(2)), []record{putRecord("k3", "v3"), tombstone("k1")})
			wantHint(t, dir, 2)

			db = mustOpenWith(t, dir, 39)
			defer db.Close()
			wantState(t, db, want)
		})
	}
}

// copyStore writes the files of a store, by name, into a new directory.
func copyStore(t *testing.T, files map[string][]byte) (dir string) {
	t.Helper()
	dir = t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// wantOpens checks that the store in dir opens and holds exactly want, and
// that opening and reading it changes nothing but the hint files that Open
// is there to put right.
func wantOpens(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	before := readDir(t, dir)
	db, err := minikv.Open(dir, nil)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	wantState(t, db, want)
	mustClose(t, db)
	wantOnlyHintFilesPutRight(t, dir, before)
}

// wantOnlyHintFilesPutRight checks what an Open that succeeded did to the
// files in dir, which held before when it started. Every data file but the
// newest must now have its right hint file, whether it had one or not.
// Everything else must be as it was, and nothing else may have appeared.
func wantOnlyHintFilesPutRight(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	var numbers []int
	for name := range before {
		var number int
		if _, err := fmt.Sscanf(name, "%06d.data", &number); err == nil && name == fileName(number) {
			numbers = append(numbers, number)
		}
	}
	slices.Sort(numbers)
	older := make(map[string]bool) // the hint files Open looks after
	for _, number := range numbers[:len(numbers)-1] {
		older[hintName(number)] = true
	}

	after := readDir(t, dir)
	for name, content := range before {
		if got, ok := after[name]; !older[name] && (!ok || !bytes.Equal(got, content)) {
			t.Fatalf("%s changed: it was %d bytes and is %d now", name, len(content), len(got))
		}
	}
	for name := range after {
		if _, ok := before[name]; !ok && !older[name] {
			t.Fatalf("%s appeared in the store directory", name)
		}
	}
	for _, number := range numbers[:len(numbers)-1] {
		wantHint(t, dir, number)
	}
}

// rawHint builds the bytes of a hint file by hand from entries, a number
// of entries and a size of the data file that need not agree with each
// other. Its checksum is right.
func rawHint(entries []hintEntry, count, dataSize uint64) []byte {
	return sealHint(hintHeader, entries, count, dataSize)
}

func sealHint(header []byte, entries []hintEntry, count, dataSize uint64) []byte {
	raw := slices.Clone(header)
	for _, e := range entries {
		flags := byte(0)
		if e.tombstone {
			flags = 1
		}
		raw = append(raw, flags)
		raw = binary.LittleEndian.AppendUint32(raw, uint32(len(e.key)))
		raw = binary.LittleEndian.AppendUint32(raw, uint32(e.valueLen))
		raw = binary.LittleEndian.AppendUint64(raw, uint64(e.offset))
		raw = append(raw, e.key...)
	}
	raw = binary.LittleEndian.AppendUint64(raw, count)
	raw = binary.LittleEndian.AppendUint64(raw, dataSize)
	return binary.LittleEndian.AppendUint32(raw, crc32c(raw))
}

// withChecksum replaces the last four bytes of a hint file by the checksum
// of the bytes before them.
func withChecksum(hint []byte) []byte {
	return binary.LittleEndian.AppendUint32(slices.Clone(hint[:len(hint)-4]), crc32c(hint[:len(hint)-4]))
}

// The store of threeFiles has, in 000001.data, puts of k1, k2 and k3 at
// offsets 5, 22 and 39 and is 56 bytes; in 000002.data a put of k1 at 5, a
// tombstone for k2 at 22 and a put of k4 at 37, and is 54 bytes; and in
// 000003.data, the newest, a put of k5 at 5 and a tombstone for k3 at 22,
// and is 37 bytes. It holds k1, k4 and k5.

// A store opens the same with all its hint files, with none, and with some.
func TestOpenIsTheSameWithAndWithoutHintFiles(t *testing.T) {
	source, records := threeFiles(t)
	want := replayRecords(records)
	files := readDir(t, source)

	for _, hints := range [][]int{{1, 2}, {}, {1}, {2}} {
		t.Run(fmt.Sprintf("hint files %v", hints), func(t *testing.T) {
			dir := copyStore(t, files)
			for _, number := range []int{1, 2} {
				if !slices.Contains(hints, number) {
					if err := os.Remove(filepath.Join(dir, hintName(number))); err != nil {
						t.Fatal(err)
					}
				}
			}
			wantOpens(t, dir, want)

			// And it carries on the same.
			db := mustOpenWith(t, dir, 64)
			mustPut(t, db, "k6", "v7")
			mustDelete(t, db, "k1")
			mustClose(t, db)
			after := replayRecords(append(slices.Clone(records), putRecord("k6", "v7"), tombstone("k1")))
			wantOpens(t, dir, after)
		})
	}
}

// Open takes what a good hint file says and does not read the records of
// its data file. Here the hint file of the first data file names three
// other keys of the same length. The store then lists those keys. It does
// not hand out the values of k1, k2 and k3 for them: Get reads the record,
// finds another key in it, and fails.
func TestOpenTakesTheIndexFromTheHintFile(t *testing.T) {
	dir, _ := threeFiles(t)
	lying := rawHint([]hintEntry{
		{key: []byte("kA"), valueLen: 2, offset: 5},
		{key: []byte("kB"), valueLen: 2, offset: 22},
		{key: []byte("kC"), valueLen: 2, offset: 39},
	}, 3, 56)
	if err := os.WriteFile(filepath.Join(dir, hintName(1)), lying, 0o644); err != nil {
		t.Fatal(err)
	}

	db := mustOpen(t, dir)
	defer db.Close()
	wantKeys(t, db, "k1", "k4", "k5", "kA", "kB", "kC")
	for _, key := range []string{"kA", "kB", "kC"} {
		wantGetError(t, db, key, fileName(1), "not the record")
	}
	wantValue(t, db, "k1", "v4")
	wantValue(t, db, "k4", "v5")
	wantValue(t, db, "k5", "v6")
}

// A hint file that is cut short, damaged, or not what this version writes
// is not used: Open scans the data file instead and the store is the same.
// Open then replaces the hint file by the right one, which wantOpens
// checks.
func TestOpenScansWhenTheHintFileIsNoGood(t *testing.T) {
	source, records := threeFiles(t)
	want := replayRecords(records)
	files := readDir(t, source)

	open := func(t *testing.T, number int, hint []byte) {
		t.Helper()
		dir := copyStore(t, files)
		if err := os.WriteFile(filepath.Join(dir, hintName(number)), hint, 0o644); err != nil {
			t.Fatal(err)
		}
		wantOpens(t, dir, want)
	}

	for _, number := range []int{1, 2} {
		good := files[hintName(number)]
		t.Run(fmt.Sprintf("%s cut short", hintName(number)), func(t *testing.T) {
			for length := 0; length < len(good); length++ {
				open(t, number, good[:length])
			}
		})
		t.Run(fmt.Sprintf("%s with a damaged byte", hintName(number)), func(t *testing.T) {
			for i := range good {
				damaged := slices.Clone(good)
				damaged[i] ^= 0x10
				open(t, number, damaged)
			}
		})
		t.Run(fmt.Sprintf("%s with more after it", hintName(number)), func(t *testing.T) {
			open(t, number, append(slices.Clone(good), 0x00))
			open(t, number, slices.Concat(good, good))
		})
		t.Run(fmt.Sprintf("%s is a directory", hintName(number)), func(t *testing.T) {
			dir := copyStore(t, files)
			path := filepath.Join(dir, hintName(number))
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatal(err)
			}
			db := mustOpen(t, dir)
			defer db.Close()
			wantState(t, db, want)
		})
	}

	// Hint files for 000002.data with a right checksum and something
	// else wrong. They name other keys than the data file has, so that
	// using one of them would show.
	kA := hintEntry{key: []byte("kA"), valueLen: 2, offset: 5}
	kB := hintEntry{key: []byte("kB"), tombstone: true, offset: 22}
	kC := hintEntry{key: []byte("kC"), valueLen: 2, offset: 37}
	with := func(e hintEntry, change func(*hintEntry)) hintEntry {
		change(&e)
		return e
	}
	// Without anything wrong it is used, and it does show.
	good := rawHint([]hintEntry{kA, kB, kC}, 3, 54)
	t.Run("control", func(t *testing.T) {
		dir := copyStore(t, files)
		if err := os.WriteFile(filepath.Join(dir, hintName(2)), good, 0o644); err != nil {
			t.Fatal(err)
		}
		db := mustOpen(t, dir)
		defer db.Close()
		wantKeys(t, db, "k1", "k2", "k5", "kA", "kC")
		wantValue(t, db, "k1", "v1")
	})
	flagged := func(i int, flags byte) []byte {
		hint := slices.Clone(good)
		hint[5+19*i] = flags
		return withChecksum(hint)
	}
	keyLength := func(i int, length uint32) []byte {
		hint := slices.Clone(good)
		binary.LittleEndian.PutUint32(hint[5+19*i+1:], length)
		return withChecksum(hint)
	}
	for _, test := range []struct {
		name string
		hint []byte
	}{
		{"another magic number", sealHint([]byte("MKVD\x01"), []hintEntry{kA, kB, kC}, 3, 54)},
		{"another version", sealHint([]byte("MKVH\x02"), []hintEntry{kA, kB, kC}, 3, 54)},
		{"one entry more than it says", rawHint([]hintEntry{kA, kB, kC}, 2, 54)},
		{"one entry fewer than it says", rawHint([]hintEntry{kA, kB, kC}, 4, 54)},
		{"last entry missing", rawHint([]hintEntry{kA, kB}, 2, 54)},
		{"first entry missing", rawHint([]hintEntry{kB, kC}, 2, 54)},
		{"an entry twice", rawHint([]hintEntry{kA, kB, kB, kC}, 4, 54)},
		{"entries out of order", rawHint([]hintEntry{kB, kA, kC}, 3, 54)},
		{"an offset one too high", rawHint([]hintEntry{kA, with(kB, func(e *hintEntry) { e.offset++ }), kC}, 3, 54)},
		{"first offset inside the file header", rawHint([]hintEntry{with(kA, func(e *hintEntry) { e.offset = 4 }), kB, kC}, 3, 54)},
		{"a value one byte longer", rawHint([]hintEntry{kA, kB, with(kC, func(e *hintEntry) { e.valueLen++ })}, 3, 54)},
		{"a key one byte longer", rawHint([]hintEntry{kA, kB, with(kC, func(e *hintEntry) { e.key = []byte("kCx") })}, 3, 54)},
		{"records that end before the size it says", rawHint([]hintEntry{kA, kB, kC}, 3, 55)},
		{"records that end after the size it says", rawHint([]hintEntry{kA, kB, kC}, 3, 53)},
		{"an unknown flag", flagged(0, 0x02)},
		{"an unknown flag on a tombstone", flagged(1, 0x03)},
		{"a tombstone with a value length", flagged(2, 0x01)},
		{"a key length past the end of the file", keyLength(2, 0xffffffff)},
		{"a key length into the trailer", keyLength(2, 3)},
		{"a key length of zero", keyLength(0, 0)},
		{"no entries, for a data file of that size", rawHint(nil, 0, 54)},
		{"only a header and a checksum", withChecksum([]byte("MKVH\x01????"))},
		// Good hint files, but of a data file that was shorter.
		{"a good hint file of the first two records", rawHint([]hintEntry{kA, kB}, 2, 37)},
		{"a good hint file of an empty data file", rawHint(nil, 0, 5)},
	} {
		t.Run(test.name, func(t *testing.T) {
			open(t, 2, test.hint)
		})
	}
}

// An older data file that is longer than its hint file says was added to
// after the hint file was written. Open scans it, finds the records that
// the hint file does not have, and writes a hint file that has them.
func TestOpenScansADataFileThatGrewAfterItsHintFile(t *testing.T) {
	dir, records := threeFiles(t)
	path := filepath.Join(dir, fileName(1))
	if err := os.WriteFile(path, slices.Concat(mustReadFile(t, path), rawRecord(0x00, "k9", "v9"), rawRecord(0x01, "k9", ""), rawRecord(0x00, "k8", "v8")), 0o644); err != nil {
		t.Fatal(err)
	}
	want := replayRecords(records)
	want["k8"] = "v8"
	wantOpens(t, dir, want)
}

// An older data file that is shorter than its hint file says has lost its
// end. Open fails and names both files, wherever the cut is: also on the
// boundary between two records, where the file looks whole by itself.
func TestOpenFailsWhenADataFileIsShorterThanItsHintFileSays(t *testing.T) {
	source, _ := threeFiles(t)
	files := readDir(t, source)

	for _, number := range []int{1, 2} {
		whole := files[fileName(number)]
		for length := 0; length < len(whole); length++ {
			dir := copyStore(t, files)
			path := filepath.Join(dir, fileName(number))
			if err := os.WriteFile(path, whole[:length], 0o644); err != nil {
				t.Fatal(err)
			}
			before := readDir(t, dir)

			db, err := minikv.Open(dir, nil)
			if err == nil {
				db.Close()
				t.Fatalf("%s cut to %d bytes: Open succeeded", fileName(number), length)
			}
			for _, mention := range []string{path, hintName(number), fmt.Sprintf("is %d bytes", length), fmt.Sprintf("was %d bytes", len(whole)), "its end is missing"} {
				if !strings.Contains(err.Error(), mention) {
					t.Fatalf("%s cut to %d bytes: error %q does not mention %q", fileName(number), length, err, mention)
				}
			}
			wantDirUnchanged(t, dir, before)
		}
	}
}

// The newest data file is always scanned. A hint file with its number,
// which the store never writes, is not used and does no harm, whatever it
// says.
func TestOpenDoesNotUseAHintFileOfTheNewestDataFile(t *testing.T) {
	source, records := threeFiles(t)
	want := replayRecords(records)
	files := readDir(t, source)

	for _, test := range []struct {
		name string
		hint []byte
	}{
		{"of a longer data file", files[hintName(1)]},
		{"of a shorter data file", rawHint([]hintEntry{{key: []byte("k5"), valueLen: 2, offset: 5}}, 1, 22)},
		{"with other keys", rawHint([]hintEntry{{key: []byte("kX"), valueLen: 2, offset: 5}, {key: []byte("kY"), tombstone: true, offset: 22}}, 2, 37)},
		{"with no entries", rawHint(nil, 0, 5)},
		{"not a hint file", []byte("something else")},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := copyStore(t, files)
			if err := os.WriteFile(filepath.Join(dir, hintName(3)), test.hint, 0o644); err != nil {
				t.Fatal(err)
			}
			wantOpens(t, dir, want)
		})
	}
}

// FuzzOpenHint opens the store of threeFiles with arbitrary bytes as the
// hint file of its second data file, once as they are and once followed by
// their checksum, so that the checks behind the checksum get fuzzed too.
//
// Whatever the hint file says, Open must not panic, it may only fail by
// finding the data file shorter than the hint file says, and Get must not
// return a value that was never put under the key: it returns one that
// was, or an error. Open must not change a file, except to replace the
// hint file by the right one, and then the store must be the right one.
func FuzzOpenHint(f *testing.F) {
	kA := hintEntry{key: []byte("kA"), valueLen: 2, offset: 5}
	kB := hintEntry{key: []byte("kB"), tombstone: true, offset: 22}
	kC := hintEntry{key: []byte("kC"), valueLen: 2, offset: 37}
	for _, seed := range [][]byte{
		rawHint([]hintEntry{{key: []byte("k1"), valueLen: 2, offset: 5}, {key: []byte("k2"), tombstone: true, offset: 22}, {key: []byte("k4"), valueLen: 2, offset: 37}}, 3, 54),
		rawHint([]hintEntry{kA, kB, kC}, 3, 54),
		rawHint([]hintEntry{kA, kB}, 2, 37),
		rawHint([]hintEntry{kA, kB, kC, kC}, 4, 71),
		rawHint(nil, 0, 5),
	} {
		f.Add(seed[:len(seed)-4]) // without its checksum
		f.Add(seed)
	}
	f.Add([]byte{})
	f.Add([]byte("MKVH\x01"))

	// The store is written once and copied for every input.
	var once sync.Once
	var files map[string][]byte
	var want map[string]string
	put := make(map[string][]string) // every value that was put under a key
	f.Fuzz(func(t *testing.T, content []byte) {
		once.Do(func() {
			source, records := threeFiles(t)
			files = readDir(t, source)
			want = replayRecords(records)
			for _, r := range records {
				if !r.tombstone {
					put[string(r.key)] = append(put[string(r.key)], string(r.value))
				}
			}
		})

		for _, hint := range [][]byte{content, binary.LittleEndian.AppendUint32(slices.Clone(content), crc32c(content))} {
			dir := copyStore(t, files)
			if err := os.WriteFile(filepath.Join(dir, hintName(2)), hint, 0o644); err != nil {
				t.Fatal(err)
			}
			before := readDir(t, dir)

			db, err := minikv.Open(dir, nil)
			if err != nil {
				if !strings.Contains(err.Error(), "its end is missing") {
					t.Fatalf("Open failed with %q", err)
				}
				wantDirUnchanged(t, dir, before)
				continue
			}
			for _, key := range db.Keys() {
				value, err := db.Get(key)
				if err == nil && !slices.Contains(put[string(key)], string(value)) {
					t.Fatalf("Get(%q) = %q, which was never put under that key", key, value)
				}
				if errors.Is(err, minikv.ErrNotFound) {
					t.Fatalf("Get(%q) does not find a key that Keys lists", key)
				}
			}
			// Open either used the hint file and left it, or scanned
			// the data file and wrote the right hint file. Then the
			// store must be right too.
			after := readDir(t, dir)
			if got := after[hintName(2)]; !bytes.Equal(got, hint) {
				if !bytes.Equal(got, files[hintName(2)]) {
					t.Fatalf("Open replaced the hint file by\n% x, want\n% x", got, files[hintName(2)])
				}
				wantState(t, db, want)
			}
			mustClose(t, db)
			if len(after) != len(before) {
				t.Fatalf("the store directory holds %q after Open", dirNames(t, dir))
			}
			for name, content := range before {
				if name != hintName(2) && !bytes.Equal(after[name], content) {
					t.Fatalf("Open changed %s", name)
				}
			}
		}
	})
}

// removeHints removes the hint files with the given numbers from dir.
func removeHints(t *testing.T, dir string, numbers ...int) {
	t.Helper()
	for _, number := range numbers {
		if err := os.Remove(filepath.Join(dir, hintName(number))); err != nil {
			t.Fatal(err)
		}
	}
}

// Open writes the hint file of every older data file that it had to scan,
// and the next Open uses it: it no longer reads the records of that data
// file, so it does not see one that was damaged in between. Get does.
func TestOpenWritesTheHintFilesItHadToDoWithout(t *testing.T) {
	dir, records := threeFiles(t)
	want := replayRecords(records)
	removeHints(t, dir, 1, 2)
	wantOpens(t, dir, want)

	// The first record of the second file is the newest put of k1.
	path := filepath.Join(dir, fileName(2))
	writeAt(t, path, 5+13+2, []byte{'X'})
	db := mustOpen(t, dir)
	wantKeys(t, db, "k1", "k4", "k5")
	wantGetError(t, db, "k1", fileName(2), "corrupt record at offset 5")
	wantValue(t, db, "k4", "v5")
	mustClose(t, db)

	// Without the hint file Open reads the record again, and fails.
	removeHints(t, dir, 2)
	if db, err := minikv.Open(dir, nil); err == nil {
		db.Close()
		t.Fatal("Open succeeded on a damaged data file without a hint file")
	}
}

// An Open that fails changes nothing: it leaves no hint file for a data
// file that it had scanned before it gave up, and no part of one.
func TestOpenThatFailsWritesNoHintFiles(t *testing.T) {
	for _, test := range []struct {
		name   string
		damage func(t *testing.T, dir string)
	}{
		{"a later older file is damaged", func(t *testing.T, dir string) {
			removeHints(t, dir, 1, 2)
			writeAt(t, filepath.Join(dir, fileName(2)), 5+13+2, []byte{'X'})
		}},
		{"a later older file is shorter than its hint file says", func(t *testing.T, dir string) {
			removeHints(t, dir, 1)
			if err := os.Truncate(filepath.Join(dir, fileName(2)), 22); err != nil {
				t.Fatal(err)
			}
		}},
		{"the newest file is damaged", func(t *testing.T, dir string) {
			removeHints(t, dir, 1, 2)
			writeAt(t, filepath.Join(dir, fileName(3)), 5+13+2, []byte{'X'})
		}},
		{"the newest file is not a data file", func(t *testing.T, dir string) {
			removeHints(t, dir, 2)
			writeAt(t, filepath.Join(dir, fileName(3)), 0, []byte{'X'})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, _ := threeFiles(t)
			test.damage(t, dir)
			before := readDir(t, dir)

			db, err := minikv.Open(dir, nil)
			if err == nil {
				db.Close()
				t.Fatal("Open succeeded")
			}
			wantDirUnchanged(t, dir, before)
		})
	}
}

// A hint file that Open cannot write does not fail Open. The store opens
// the same, the other hint files are written, and nothing is left behind.
func TestOpenSurvivesAHintFileThatCannotBeWritten(t *testing.T) {
	// Each of these puts a directory where a file has to go.
	for _, test := range []struct {
		name    string
		blocker string
	}{
		{"the temporary file cannot be created", filepath.Join(hintName(1)+".tmp", "in the way")},
		{"the temporary file cannot be renamed", filepath.Join(hintName(1), "in the way")},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir, records := threeFiles(t)
			removeHints(t, dir, 1, 2)
			if err := os.MkdirAll(filepath.Join(dir, test.blocker), 0o755); err != nil {
				t.Fatal(err)
			}
			names := append(dirNames(t, dir), hintName(2))
			slices.Sort(names)

			for range 2 {
				db := mustOpen(t, dir)
				wantState(t, db, replayRecords(records))
				mustClose(t, db)
				if got := dirNames(t, dir); !slices.Equal(got, names) {
					t.Fatalf("the store directory holds %q, want %q", got, names)
				}
				wantHint(t, dir, 2)
			}
		})
	}
}

// A temporary hint file that an earlier run left behind does not get in
// the way of writing the hint file, and is gone afterwards.
func TestOpenReplacesALeftoverTemporaryHintFile(t *testing.T) {
	dir, records := threeFiles(t)
	removeHints(t, dir, 1, 2)
	for _, number := range []int{1, 2} {
		if err := os.WriteFile(filepath.Join(dir, hintName(number)+".tmp"), []byte("the start of a hint file"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	db := mustOpen(t, dir)
	wantState(t, db, replayRecords(records))
	mustClose(t, db)
	wantFiles(t, dir, records[0:3], records[3:6], records[6:8])
}
