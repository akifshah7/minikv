package minikv_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"minikv"
)

func mustVerify(t *testing.T, db *minikv.DB) minikv.Verification {
	t.Helper()
	v, err := db.Verify()
	if err != nil {
		t.Fatalf("Verify: %v", err)
	}
	return v
}

// wantWhole checks that Verify finds the given numbers of data files and
// of records, all good.
func wantWhole(t *testing.T, db *minikv.DB, files, records int) {
	t.Helper()
	if v := mustVerify(t, db); v.Files != files || v.Records != int64(records) || len(v.Damage) != 0 {
		t.Fatalf("Verify found %d records in %d data files and damage %+v, want %d records in %d files and no damage", v.Records, v.Files, v.Damage, records, files)
	}
}

// placedRecord is a record with the place that it has in the data files of
// a store.
type placedRecord struct {
	record
	path   string
	offset int64
	size   int64
	// current says that the store reads this record for its key: it is a
	// put, and no later record is of the same key.
	current bool
}

// placedRecords returns the records of the data files in dir, which must
// hold nothing but good records, in the order in which the store reads
// them, and the number of data files.
func placedRecords(t *testing.T, dir string) (placed []placedRecord, files int) {
	t.Helper()
	names := dataFileNames(t, dir)
	last := make(map[string]int)
	for _, name := range names {
		path := filepath.Join(dir, name)
		offset := int64(len(fileHeader))
		for _, r := range readRecords(t, path) {
			size := int64(13 + len(r.key) + len(r.value))
			if i, ok := last[string(r.key)]; ok {
				placed[i].current = false
			}
			last[string(r.key)] = len(placed)
			placed = append(placed, placedRecord{record: r, path: path, offset: offset, size: size, current: !r.tombstone})
			offset += size
		}
	}
	return placed, len(names)
}

// flipByte turns every bit of the byte at offset in the file at path
// around, behind the back of whatever has the file open. The file keeps
// the time of its last change, as it does when a disk goes bad: nothing
// says that it changed.
func flipByte(t *testing.T, path string, offset int64) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var b [1]byte
	if _, err := f.ReadAt(b[:], offset); err != nil {
		t.Fatal(err)
	}
	b[0] ^= 0xff
	if _, err := f.WriteAt(b[:], offset); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, info.ModTime()); err != nil {
		t.Fatal(err)
	}
}

// touch gives the file at path another time of its last change than it
// has, as a program does that writes to it.
func touch(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, info.ModTime().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
}

// wantDamage checks that Verify finds exactly the parts of want, which
// need not say what is wrong with each, and records good records.
func wantDamage(t *testing.T, db *minikv.DB, records int, want ...minikv.Damage) minikv.Verification {
	t.Helper()
	v := mustVerify(t, db)
	same := len(v.Damage) == len(want) && v.Records == int64(records)
	for i := 0; same && i < len(want); i++ {
		got := v.Damage[i]
		same = got.File == want[i].File && got.Offset == want[i].Offset && got.Size == want[i].Size && got.Problem != "" &&
			(want[i].Problem == "" || strings.Contains(got.Problem, want[i].Problem)) &&
			slices.EqualFunc(got.Keys, want[i].Keys, bytes.Equal)
	}
	if !same {
		t.Fatalf("Verify found %d good records and\n%s\nwant %d good records and\n%s", v.Records, showDamage(v.Damage), records, showDamage(want))
	}
	return v
}

func showDamage(damage []minikv.Damage) string {
	var lines []string
	for _, d := range damage {
		lines = append(lines, fmt.Sprintf("  %s, %d bytes at offset %d, keys %q: %s", filepath.Base(d.File), d.Size, d.Offset, d.Keys, d.Problem))
	}
	if len(lines) == 0 {
		return "  no damage"
	}
	return strings.Join(lines, "\n")
}

// keysOf returns keys as Verify returns them.
func keysOf(keys ...string) [][]byte {
	var out [][]byte
	for _, key := range keys {
		out = append(out, []byte(key))
	}
	return out
}

// verifyStore makes a store in three small data files, with keys that were
// replaced and deleted, and a batch. It returns the store, still open, and
// what it holds. The first file holds four puts, of which the store reads
// the last, and the newest file ends in a put that the store reads.
func verifyStore(t *testing.T) (dir string, w *minikv.DB, want map[string]string) {
	t.Helper()
	dir = t.TempDir()
	w = mustOpenWith(t, dir, 100)
	t.Cleanup(func() { w.Close() })
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "a longer value")
	mustPut(t, w, "k3", "v3")
	mustPut(t, w, "k1", "v1 again")
	mustDelete(t, w, "k2") // 000002.data
	mustWrite(t, w, putRecord("k4", "v4"), tombstone("k3"), putRecord("k5", "v5"))
	mustPut(t, w, "a longer key", "v6")
	mustPut(t, w, "k4", "") // 000003.data
	mustPut(t, w, "k7", "v7")
	mustPut(t, w, "k5", "v5 again")
	want = map[string]string{"k1": "v1 again", "k4": "", "k5": "v5 again", "a longer key": "v6", "k7": "v7"}
	wantState(t, w, want)
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), putRecord("k2", "a longer value"), putRecord("k3", "v3"), putRecord("k1", "v1 again")},
		slices.Concat([]record{tombstone("k2")}, asBatch(putRecord("k4", "v4"), tombstone("k3"), putRecord("k5", "v5")), []record{putRecord("a longer key", "v6")}),
		[]record{putRecord("k4", ""), putRecord("k7", "v7"), putRecord("k5", "v5 again")})
	return dir, w, want
}

func TestVerifyOfAStoreThatIsWhole(t *testing.T) {
	wantWhole(t, minikv.New(), 0, 0)

	dir, w, want := verifyStore(t)
	placed, files := placedRecords(t, dir)
	before := readDir(t, dir)
	wantWhole(t, w, files, len(placed))
	wantDirUnchanged(t, dir, before)
	wantState(t, w, want)

	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantWhole(t, r, files, len(placed))
	wantDirUnchanged(t, dir, before)

	// A store that was opened from its hint files, and one without them.
	mustClose(t, w)
	if _, err := w.Verify(); !errors.Is(err, os.ErrClosed) || !strings.HasPrefix(err.Error(), "minikv: ") {
		t.Fatalf("Verify of a store that is closed: %v, want an error that is os.ErrClosed", err)
	}
	w = mustOpen(t, dir)
	wantWhole(t, w, files, len(placed))
	wantDirUnchanged(t, dir, before)
	mustClose(t, w)
	for number := 1; number < files; number++ {
		removeHints(t, dir, number)
	}
	w = mustOpen(t, dir)
	defer w.Close()
	wantWhole(t, w, files, len(placed))

	// A new store, and a reader of a directory without one.
	empty := mustOpen(t, t.TempDir())
	defer empty.Close()
	wantWhole(t, empty, 1, 0)
	early := mustOpenReadOnly(t, t.TempDir())
	defer early.Close()
	wantWhole(t, early, 0, 0)
}

// TestVerifyFindsEveryFlippedByte turns every byte of every record of a
// store around, one at a time, with the store open. Verify must find the
// record that the byte is in, the whole of it and nothing else, and name
// its key if the store reads that record for the key: those are the keys
// that Get fails for. A store that is open for reading only finds the
// same. With the byte back, nothing is wrong.
func TestVerifyFindsEveryFlippedByte(t *testing.T) {
	dir, w, want := verifyStore(t)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	placed, files := placedRecords(t, dir)
	current := 0
	for _, p := range placed {
		if p.current {
			current++
		}
	}
	if current != len(want) || current == len(placed) {
		t.Fatalf("%d of the %d records are the record of a key, want %d and fewer than all", current, len(placed), len(want))
	}

	flipped := 0
	for _, p := range placed {
		for at := p.offset; at < p.offset+p.size; at++ {
			flipByte(t, p.path, at)
			flipped++
			damage := minikv.Damage{File: p.path, Offset: p.offset, Size: p.size}
			if p.current {
				damage.Keys = keysOf(string(p.key))
			}
			for _, db := range []*minikv.DB{w, r} {
				v := wantDamage(t, db, len(placed)-1, damage)
				if v.Files != files {
					t.Fatalf("Verify read %d data files, want %d", v.Files, files)
				}
				for key, value := range want {
					got, err := db.Get([]byte(key))
					if lost := p.current && key == string(p.key); (err != nil) != lost || (!lost && string(got) != value) {
						t.Fatalf("Get(%q) = %q, %v, with damage in the record of %q (the store reads it: %v)", key, got, err, p.key, p.current)
					}
				}
			}
			flipByte(t, p.path, at)
			if t.Failed() {
				t.Fatalf("failed with the byte at offset %d of %s flipped, in the record %v at offset %d", at, filepath.Base(p.path), p.record, p.offset)
			}
		}
	}
	t.Logf("%d bytes flipped in %d records of %d data files", flipped, len(placed), files)
	wantWhole(t, w, files, len(placed))
	wantWhole(t, r, files, len(placed))
	wantState(t, w, want)
}

// Damage in more than one place: every part is found, and where Verify
// cannot tell where a record ends, the part goes on to the next good
// record.
func TestVerifyFindsDamageInSeveralPlaces(t *testing.T) {
	dir, w, _ := verifyStore(t)
	placed, _ := placedRecords(t, dir)
	first := filepath.Join(dir, fileName(1))
	// 000001.data: k1 = v1, k2 = a longer value, k3 = v3, k1 = v1 again.
	// The store reads only the last of them.
	var in []placedRecord
	for _, p := range placed {
		if p.path == first {
			in = append(in, p)
		}
	}
	if len(in) != 4 || in[0].current || in[1].current || in[2].current || !in[3].current {
		t.Fatalf("%s holds %v, want four records of which the store reads the last", first, in)
	}
	other := placed[len(placed)-1]
	if !other.current || other.path == first {
		t.Fatalf("the last record is %+v, want one that the store reads, in the newest file", other)
	}

	// The values of two records that follow each other and that the
	// store no longer reads: one part, since the lengths of the first
	// are not vouched for by a good record behind it.
	flipByte(t, first, in[0].offset+in[0].size-1)
	flipByte(t, first, in[1].offset+in[1].size-1)
	twoRecords := minikv.Damage{File: first, Offset: in[0].offset, Size: in[0].size + in[1].size, Problem: "its checksum is"}
	wantDamage(t, w, len(placed)-2, twoRecords)

	// With the record after them damaged too, in a length, and the
	// record of a key that the index knows the size of.
	flipByte(t, first, in[2].offset+9)
	flipByte(t, first, in[3].offset+in[3].size-1)
	twoRecords.Size += in[2].size
	lastOfFirst := minikv.Damage{File: first, Offset: in[3].offset, Size: in[3].size, Problem: "its checksum is", Keys: keysOf("k1")}
	wantDamage(t, w, len(placed)-4, twoRecords, lastOfFirst)

	// And one in the newest file, in the key.
	flipByte(t, other.path, other.offset+13)
	inNewest := minikv.Damage{File: other.path, Offset: other.offset, Size: other.size, Keys: keysOf(string(other.key))}
	wantDamage(t, w, len(placed)-5, twoRecords, lastOfFirst, inNewest)

	// A reader that is opened now finds the first two. A last record of
	// the newest file that is not whole is a write in progress to it, and
	// not read.
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantDamage(t, r, len(placed)-5, twoRecords, lastOfFirst)
}

// rewriteRecord changes the record at offset in the file at path, which
// is size bytes long, with change, and gives it the checksum of its new
// bytes.
func rewriteRecord(t *testing.T, path string, offset, size int64, change func(record []byte)) {
	t.Helper()
	data := mustReadFile(t, path)
	record := data[offset : offset+size]
	change(record)
	binary.LittleEndian.PutUint32(record, crc32c(record[4:]))
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Records that have the checksum of their bytes and are still not what
// the store writes: one with a flag that this version does not know, and
// a delete with a value. Their lengths are good, so each is a part of its
// own, also when they follow each other.
func TestVerifyFindsARecordWithAGoodChecksumThatIsNoRecord(t *testing.T) {
	dir, w, _ := verifyStore(t)
	placed, _ := placedRecords(t, dir)
	// 000003.data: k4 = "", k7 = v7, k5 = v5 again.
	first, second := placed[len(placed)-3], placed[len(placed)-2]
	rewriteRecord(t, first.path, first.offset, first.size, func(record []byte) { record[4] = 0x08 })
	rewriteRecord(t, second.path, second.offset, second.size, func(record []byte) { record[4] = 0x01 })
	wantDamage(t, w, len(placed)-2,
		minikv.Damage{File: first.path, Offset: first.offset, Size: first.size, Problem: "it has flags 08, which this version does not know", Keys: keysOf("k4")},
		minikv.Damage{File: second.path, Offset: second.offset, Size: second.size, Problem: "it is the record of a delete with a value of 2 bytes", Keys: keysOf("k7")})
}

// A value can hold the bytes of a good record. If the record that it is
// in is damaged somewhere else, the part is that whole record, and what is
// in its value is not counted as a record.
func TestVerifyDoesNotReadTheValueOfADamagedRecordAsARecord(t *testing.T) {
	dir := t.TempDir()
	w := mustOpen(t, dir)
	defer w.Close()
	mustPut(t, w, "k1", "v1")
	inner := mustReadFile(t, filepath.Join(dir, fileName(1)))[5:]
	if err := w.Put([]byte("outer"), slices.Concat(inner, inner)); err != nil {
		t.Fatal(err)
	}
	mustPut(t, w, "k2", "v2")
	placed, _ := placedRecords(t, dir)
	outer := placed[1]
	wantWhole(t, w, 1, 3)

	flipByte(t, outer.path, outer.offset+13) // in the key
	wantDamage(t, w, 2, minikv.Damage{File: outer.path, Offset: outer.offset, Size: outer.size, Problem: "its checksum is", Keys: keysOf("outer")})
}

// A write that failed and could not be taken out of the file again is
// behind what the store has written, and not a part of it: Verify does
// not read it, and neither does a reader, to which it is a write in
// progress.
func TestVerifyLeavesOutAWriteThatFailed(t *testing.T) {
	dir := t.TempDir()
	w := mustOpen(t, dir)
	defer w.Close()
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	w.FailAppends(func([]byte) *minikv.AppendFault {
		return &minikv.AppendFault{Err: errors.New("the disk is full, says the test"), Written: 32, Stuck: true}
	})
	if err := w.Write(batchOf(putRecord("k3", "v3"), tombstone("k1"), putRecord("k4", "v4"))); err == nil {
		t.Fatal("the write did not fail")
	}
	if size := len(mustReadFile(t, filepath.Join(dir, fileName(1)))); size != 5+17+17+32 {
		t.Fatalf("the data file is %d bytes long, want the two records and 32 bytes of the batch", size)
	}
	wantWhole(t, w, 1, 2)
	wantWhole(t, r, 1, 2)
	wantFreshReader(t, dir, map[string]string{"k1": "v1", "k2": "v2"})
}

// A length that is damaged and takes its record past the end of the file,
// and a file that is cut off in the middle of a record.
func TestVerifyFindsARecordThatDoesNotFit(t *testing.T) {
	dir, w, _ := verifyStore(t)
	placed, _ := placedRecords(t, dir)
	first := filepath.Join(dir, fileName(1))
	var in []placedRecord
	for _, p := range placed {
		if p.path == first {
			in = append(in, p)
		}
	}
	last := in[len(in)-1]

	// The highest byte of the length of the value of the second record.
	flipByte(t, first, in[1].offset+12)
	wantDamage(t, w, len(placed)-1, minikv.Damage{File: first, Offset: in[1].offset, Size: in[1].size, Problem: "past the end of the file"})
	flipByte(t, first, in[1].offset+12)

	// The file ends in the value of its last record, and then in its
	// header.
	for _, cut := range []struct {
		left    int64
		problem string
	}{
		{last.size - 1, "past the end of the file"},
		{12, "the file ends 12 bytes into the header of a record"},
		{1, "the file ends 1 byte into the header of a record"},
	} {
		if err := os.Truncate(first, last.offset+cut.left); err != nil {
			t.Fatal(err)
		}
		wantDamage(t, w, len(placed)-1, minikv.Damage{File: first, Offset: last.offset, Size: cut.left, Problem: cut.problem, Keys: keysOf("k1")})
	}
	if err := os.Truncate(first, last.offset); err != nil {
		t.Fatal(err)
	}
	// Nothing is left of the record: no part of the file is bad, and the
	// store has a key whose record is not there.
	wantDamage(t, w, len(placed)-1, minikv.Damage{File: first, Offset: last.offset, Size: last.size, Problem: "the file ends before the record does", Keys: keysOf("k1")})
}

// A data file whose header is damaged or that is gone, with the store
// open: all of it is one part, with every key that the store reads from
// that file.
func TestVerifyFindsAFileThatIsNoDataFile(t *testing.T) {
	dir, w, _ := verifyStore(t)
	placed, files := placedRecords(t, dir)
	for number := 1; number <= files; number++ {
		path := filepath.Join(dir, fileName(number))
		var keys []string
		good := 0
		for _, p := range placed {
			if p.path != path {
				good++
			} else if p.current {
				keys = append(keys, string(p.key))
			}
		}
		slices.Sort(keys)
		size := int64(len(mustReadFile(t, path)))
		for at := range int64(len(fileHeader)) {
			flipByte(t, path, at)
			wantDamage(t, w, good, minikv.Damage{File: path, Offset: 0, Size: size, Keys: keysOf(keys...)})
			flipByte(t, path, at)
		}
		wantWhole(t, w, files, len(placed))

		if number < files {
			if len(keys) == 0 {
				t.Fatalf("the store reads no record of %s", path)
			}
			held := filepath.Join(t.TempDir(), "held")
			if err := os.Rename(path, held); err != nil {
				t.Fatal(err)
			}
			v := wantDamage(t, w, good, minikv.Damage{File: path, Problem: "the file is missing", Keys: keysOf(keys...)})
			if v.Files != files {
				t.Fatalf("Verify counted %d data files with one missing, want %d", v.Files, files)
			}
			if err := os.Rename(held, path); err != nil {
				t.Fatal(err)
			}
			wantWhole(t, w, files, len(placed))
		}
	}
}

// A data file whose records are all good, but not where the store has
// them: the records of the file were put in another order behind a hint
// file that still fits its size. Verify names the keys, and the place
// where the store looks for each.
func TestVerifyFindsARecordThatIsNotWhereTheStoreHasIt(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 45)
	mustPut(t, w, "k1", "v1")  // 17 bytes at offset 5
	mustPut(t, w, "k2", "v22") // 18 bytes at offset 22
	mustPut(t, w, "k3", "v3")  // 000002.data
	mustClose(t, w)
	first := filepath.Join(dir, fileName(1))
	wantRecords(t, first, []record{putRecord("k1", "v1"), putRecord("k2", "v22")})
	data := mustReadFile(t, first)
	swapped := slices.Concat(data[:5], data[22:40], data[5:22])
	if err := os.WriteFile(first, swapped, 0o644); err != nil {
		t.Fatal(err)
	}
	wantRecords(t, first, []record{putRecord("k2", "v22"), putRecord("k1", "v1")})

	w = mustOpen(t, dir)
	defer w.Close()
	wantDamage(t, w, 3,
		minikv.Damage{File: first, Offset: 5, Size: 17, Problem: "the store has the record of a key here, but ", Keys: keysOf("k1")},
		minikv.Damage{File: first, Offset: 22, Size: 18, Problem: "the store has the record of a key here, but ", Keys: keysOf("k2")})
	for _, key := range []string{"k1", "k2"} {
		if value, err := w.Get([]byte(key)); err == nil {
			t.Fatalf("Get(%q) = %q, want an error", key, value)
		}
	}
}

// Where the store has the put of a key with an empty value, the file has
// a good record of that key and that size: the delete of the key.
func TestVerifyFindsADeleteWhereTheStoreHasAPut(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 45)
	mustPut(t, w, "k1", "")   // 15 bytes at offset 5
	mustPut(t, w, "k2", "v2") // 17 bytes at offset 20
	mustPut(t, w, "k3", "v3") // 000002.data
	mustClose(t, w)
	first := filepath.Join(dir, fileName(1))
	rewriteRecord(t, first, 5, 15, func(record []byte) { record[4] = 0x01 })
	wantRecords(t, first, []record{tombstone("k1"), putRecord("k2", "v2")})

	w = mustOpen(t, dir)
	defer w.Close()
	wantDamage(t, w, 3, minikv.Damage{File: first, Offset: 5, Size: 15,
		Problem: "the store has the record of a key here, but it is not the record that the store wrote there for this key", Keys: keysOf("k1")})
	if value, err := w.Get([]byte("k1")); err == nil {
		t.Fatalf("Get(k1) = %q, want an error", value)
	}
}

// A merge by the writer between the look of a reader and its reading of
// the files leaves that reader with files that are not the ones it knows.
// That is not damage: Verify reads the store again.
func TestVerifyInAReaderWhenAMergeComesAfterTheLook(t *testing.T) {
	dir, w, want := verifyStore(t)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, want)

	loads := countLoads(t)
	merged := false
	old := minikv.SetCatchUpStep(func(step string) {
		if step == minikv.StepLooked && !merged {
			merged = true
			mustMerge(t, w)
		}
	})
	defer minikv.SetCatchUpStep(old)
	v := mustVerify(t, r)
	placed, files := placedRecords(t, dir)
	if !merged || *loads != 1 || len(v.Damage) != 0 || v.Files != files || v.Records != int64(len(placed)) {
		t.Fatalf("merged: %v, the reader read its files again %d times, and Verify found %d records in %d files and damage %+v; want one more read, %d records in %d files and no damage",
			merged, *loads, v.Records, v.Files, v.Damage, len(placed), files)
	}
	wantState(t, r, want)
}

// Damage that a program made, which also changed the time of the file: a
// reader takes a file that changed for a merge and reads the store again,
// and must still find the damage, also when the damage keeps it from
// reading the store again.
func TestVerifyInAReaderOfDamageInAFileThatChanged(t *testing.T) {
	dir, w, want := verifyStore(t)
	placed, _ := placedRecords(t, dir)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, want)
	loads := countLoads(t)

	// In the middle file, in a record that the store reads.
	var p placedRecord
	for _, p = range placed {
		if p.path == filepath.Join(dir, fileName(2)) && p.current {
			break
		}
	}
	flipByte(t, p.path, p.offset+p.size-1)
	touch(t, p.path)
	damage := minikv.Damage{File: p.path, Offset: p.offset, Size: p.size, Keys: keysOf(string(p.key))}
	wantDamage(t, r, len(placed)-1, damage)
	if *loads != 1 {
		t.Fatalf("the reader read its files again %d times, want once", *loads)
	}
	wantDamage(t, w, len(placed)-1, damage)
	flipByte(t, p.path, p.offset+p.size-1)

	// In the first record of the newest file, which a reader that reads
	// the store from the start fails on.
	first := placed[len(placed)-3]
	if first.path != filepath.Join(dir, fileName(3)) || first.offset != 5 {
		t.Fatalf("%+v is not the first record of the newest file", first)
	}
	flipByte(t, first.path, first.offset+first.size-1)
	touch(t, p.path)
	if db, err := minikv.Open(dir, &minikv.Options{ReadOnly: true}); err == nil {
		db.Close()
		t.Fatal("a reader opened the store with damage in the middle of its newest file")
	}
	damage = minikv.Damage{File: first.path, Offset: first.offset, Size: first.size, Keys: keysOf(string(first.key))}
	wantDamage(t, r, len(placed)-1, damage)
	wantDamage(t, r, len(placed)-1, damage)
	wantDamage(t, w, len(placed)-1, damage)
}

// A reader verifies over and over while a writer in another goroutine
// puts, deletes and merges. It must never find damage, and what it finds
// must be a store that the writer could have had.
func TestVerifyInAReaderWhileAWriterWritesAndMerges(t *testing.T) {
	const keys, writes = 40, 2000
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 2000)
	defer w.Close()
	for i := range keys {
		if err := w.Put(versionKey(i), version(0)); err != nil {
			t.Fatal(err)
		}
	}
	r := mustOpenReadOnly(t, dir)
	defer r.Close()

	done := make(chan error, 1)
	go func() {
		rng := rand.New(rand.NewPCG(7, 8))
		for v := 1; v <= writes; v++ {
			var err error
			switch n := rng.IntN(100); {
			case n < 2:
				err = w.Merge()
			case n < 20:
				err = w.Delete(versionKey(rng.IntN(keys)))
			default:
				err = w.Put(versionKey(rng.IntN(keys)), version(v))
			}
			if err != nil {
				done <- fmt.Errorf("write %d: %w", v, err)
				return
			}
		}
		done <- nil
	}()
	verifies := 0
	for running := true; running; verifies++ {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("the writer: %v", err)
			}
			running = false
		default:
		}
		v, err := r.Verify()
		if err != nil || len(v.Damage) != 0 || v.Files < 1 || v.Records < 1 {
			t.Fatalf("Verify number %d: %d records in %d files, error %v, damage:\n%s", verifies, v.Records, v.Files, err, showDamage(v.Damage))
		}
	}
	t.Logf("%d verifies while the writer made %d writes", verifies, writes)
	placed, files := placedRecords(t, dir)
	wantWhole(t, r, files, len(placed))
}
