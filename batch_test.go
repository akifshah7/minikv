package minikv_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

// batchOf returns a batch with a put for every record and a delete for
// every tombstone, in that order.
func batchOf(records ...record) *minikv.Batch {
	b := new(minikv.Batch)
	for _, r := range records {
		if r.tombstone {
			b.Delete(r.key)
		} else {
			b.Put(r.key, r.value)
		}
	}
	return b
}

func mustWrite(t *testing.T, db *minikv.DB, records ...record) {
	t.Helper()
	if err := db.Write(batchOf(records...)); err != nil {
		t.Fatalf("Write(%v): %v", records, err)
	}
}

// rawRecords builds the bytes of the records by hand, one after the other,
// with their batch flags.
func rawRecords(records ...record) []byte {
	var raw []byte
	for _, r := range records {
		flags := r.batch
		if r.tombstone {
			flags |= 0x01
		}
		raw = append(raw, rawRecord(flags, string(r.key), string(r.value))...)
	}
	return raw
}

func TestWriteMakesThePutsAndDeletesOfABatch(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		mustPut(t, db, "a", "old")
		mustPut(t, db, "b", "old")
		mustPut(t, db, "gone", "x")
		mustWrite(t, db, putRecord("a", "1"), tombstone("gone"), putRecord("c", "3"), tombstone("never-there"), putRecord("", "empty key"), putRecord("empty", ""))
		want := map[string]string{"a": "1", "b": "old", "c": "3", "": "empty key", "empty": ""}
		wantState(t, db, want)
		wantNotFound(t, db, "gone")

		db = reopen(db)
		wantState(t, db, want)
		wantNotFound(t, db, "gone")

		// Puts and deletes go on after it, and after one of them another
		// batch.
		mustDelete(t, db, "a")
		mustPut(t, db, "gone", "back")
		mustWrite(t, db, tombstone("gone"), putRecord("a", "2"))
		delete(want, "gone")
		want["a"] = "2"
		wantState(t, db, want)
		db = reopen(db)
		wantState(t, db, want)
		mustClose(t, db)
	})
}

// The puts and deletes of a batch are made in the order in which they were
// added, so the last one of a key is the one that counts.
func TestWriteMakesABatchInOrder(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		mustPut(t, db, "deleted-then-put", "old")
		mustPut(t, db, "put-then-deleted", "old")
		mustWrite(t, db,
			putRecord("twice", "first"),
			tombstone("deleted-then-put"),
			putRecord("put-then-deleted", "new"),
			putRecord("new-then-deleted", "new"),
			putRecord("twice", "second"),
			putRecord("deleted-then-put", "new"),
			tombstone("put-then-deleted"),
			tombstone("new-then-deleted"),
			putRecord("thrice", "1"), putRecord("thrice", "2"), putRecord("thrice", "3"))
		want := map[string]string{"twice": "second", "deleted-then-put": "new", "thrice": "3"}
		wantState(t, db, want)
		db = reopen(db)
		wantState(t, db, want)
		mustClose(t, db)
	})
}

func TestWriteOfAnEmptyBatchWritesNothing(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	defer db.Close()
	mustPut(t, db, "k", "v")
	before := readDir(t, dir)

	var empty minikv.Batch
	if err := db.Write(&empty); err != nil {
		t.Fatalf("Write of an empty batch: %v", err)
	}
	emptied := batchOf(putRecord("k", "other"), tombstone("k"))
	emptied.Reset()
	if err := db.Write(emptied); err != nil {
		t.Fatalf("Write of a batch that was reset: %v", err)
	}
	wantDirUnchanged(t, dir, before)
	wantState(t, db, map[string]string{"k": "v"})

	mem := minikv.New()
	mustPut(t, mem, "k", "v")
	if err := mem.Write(&empty); err != nil {
		t.Fatalf("Write of an empty batch in memory: %v", err)
	}
	wantState(t, mem, map[string]string{"k": "v"})
}

// A batch keeps its own copies of what is added to it, and Write leaves
// the batch as it is: it can be added to, written again and reset.
func TestBatchKeepsItsCopiesAndCanBeUsedAgain(t *testing.T) {
	onBothKinds(t, func(t *testing.T, db *minikv.DB, reopen func(*minikv.DB) *minikv.DB) {
		var b minikv.Batch
		if b.Len() != 0 {
			t.Fatalf("a new batch has Len %d", b.Len())
		}
		key, value := []byte("k1"), []byte("v1")
		b.Put(key, value)
		copy(key, "XX")
		copy(value, "YY")
		b.Delete(key)
		copy(key, "ZZ")
		if b.Len() != 2 {
			t.Fatalf("a batch of a put and a delete has Len %d", b.Len())
		}
		wantKeys(t, db) // nothing before Write

		mustPut(t, db, "XX", "to be deleted")
		if err := db.Write(&b); err != nil {
			t.Fatal(err)
		}
		wantState(t, db, map[string]string{"k1": "v1"})

		// Written again, with one more: the delete of XX is no longer the
		// last of the batch.
		mustPut(t, db, "XX", "again")
		mustDelete(t, db, "k1")
		b.Put([]byte("k2"), []byte("v2"))
		if err := db.Write(&b); err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"k1": "v1", "k2": "v2"}
		wantState(t, db, want)

		b.Reset()
		if b.Len() != 0 {
			t.Fatalf("a batch that was reset has Len %d", b.Len())
		}
		b.Delete([]byte("k2"))
		if err := db.Write(&b); err != nil {
			t.Fatal(err)
		}
		delete(want, "k2")
		wantState(t, db, want)
		db = reopen(db)
		wantState(t, db, want)
		mustClose(t, db)
	})
}

// The bytes of a batch in the data file, with the records written out by
// hand: 02 on every record of a batch, 06 on its last, next to the 01 of a
// tombstone. A batch of one is the record that a Put or a Delete writes.
func TestBatchRecordLayout(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	db := mustOpen(t, dir)
	mustPut(t, db, "k0", "v0")
	mustWrite(t, db, putRecord("k1", "v1"), tombstone("k0"), putRecord("k3", "v3"))
	mustWrite(t, db, putRecord("single", "put"))
	mustWrite(t, db, tombstone("single"))
	mustWrite(t, db, putRecord("k4", ""), tombstone("k1"))
	mustClose(t, db)

	want := slices.Concat(fileHeader,
		rawRecord(0x00, "k0", "v0"),
		rawRecord(0x02, "k1", "v1"), rawRecord(0x03, "k0", ""), rawRecord(0x06, "k3", "v3"),
		rawRecord(0x00, "single", "put"),
		rawRecord(0x01, "single", ""),
		rawRecord(0x02, "k4", ""), rawRecord(0x07, "k1", ""))
	if got := mustReadFile(t, path); !bytes.Equal(got, want) {
		t.Fatalf("the data file is\n% x\nwant\n% x", got, want)
	}
	// The same through the helpers that the other tests use.
	wantRecords(t, path, slices.Concat(
		[]record{putRecord("k0", "v0")},
		asBatch(putRecord("k1", "v1"), tombstone("k0"), putRecord("k3", "v3")),
		[]record{putRecord("single", "put"), tombstone("single")},
		asBatch(putRecord("k4", ""), tombstone("k1"))))

	db = mustOpen(t, dir)
	defer db.Close()
	wantState(t, db, map[string]string{"k3": "v3", "k4": ""})
}

// batchLog is a small log of single records and batches for the tests that
// cut and damage it: what was written, the bytes of the file, and where
// each write starts.
type batchLog struct {
	// writes are the records of each Put, Delete or Write, in order.
	writes [][]record
	data   []byte
	// starts[i] is the offset of the first record of write i; the last
	// entry is the file size.
	starts []int
}

func writeBatchLog(t *testing.T) batchLog {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	db := mustOpen(t, dir)

	log := batchLog{writes: [][]record{
		asBatch(putRecord("a", "1"), putRecord("b", "two"), tombstone("never-put")),
		{putRecord("c", "by itself")},
		asBatch(putRecord("a", "three, an overwrite"), tombstone("b")),
		asBatch(tombstone("c"), putRecord("", "empty key"), putRecord("empty-value", ""), putRecord("c", "back")),
		{tombstone("a")},
		asBatch(putRecord("d", "a batch of one")),
		asBatch(putRecord("last", "batch"), tombstone("d"), putRecord("e", "5")),
	}}
	const batchOfOne = 5
	for i, records := range log.writes {
		log.starts = append(log.starts, len(mustReadFile(t, path)))
		switch r := records[0]; {
		case len(records) > 1 || i == batchOfOne:
			mustWrite(t, db, records...)
		case r.tombstone:
			mustDelete(t, db, string(r.key))
		default:
			mustPut(t, db, string(r.key), string(r.value))
		}
	}
	mustClose(t, db)
	log.data = mustReadFile(t, path)
	log.starts = append(log.starts, len(log.data))
	wantRecords(t, path, slices.Concat(log.writes...))
	return log
}

// TestTornBatch cuts a file with batches in it at every possible length, as
// a crash in the middle of a write would. The store must open with exactly
// the writes that are complete before the cut: of a batch that is cut
// anywhere, between two of its records included, nothing may be left, in
// the store or in the file.
func TestTornBatch(t *testing.T) {
	log := writeBatchLog(t)

	for length := 0; length <= len(log.data); length++ {
		// complete is the number of writes that end at or before the cut.
		complete := 0
		for complete < len(log.writes) && log.starts[complete+1] <= length {
			complete++
		}
		wantFile := fileHeader
		if length >= len(fileHeader) {
			wantFile = log.data[:log.starts[complete]]
		}
		kept := slices.Concat(log.writes[:complete]...)
		want := replayRecords(kept)

		dir, path := writeDataFile(t, log.data[:length])
		db, err := minikv.Open(dir, nil)
		if err != nil {
			t.Fatalf("cut at %d bytes: Open: %v", length, err)
		}
		wantState(t, db, want)
		if got := mustReadFile(t, path); !bytes.Equal(got, wantFile) {
			t.Fatalf("cut at %d bytes: after Open the file is %d bytes, want the first %d bytes of the log", length, len(got), len(wantFile))
		}

		// The next batch goes where the torn one was.
		mustWrite(t, db, putRecord("after-cut", "x"), tombstone("a"))
		mustClose(t, db)
		want["after-cut"] = "x"
		delete(want, "a")
		db = mustOpen(t, dir)
		wantState(t, db, want)
		mustClose(t, db)
		wantRecords(t, path, slices.Concat(kept, asBatch(putRecord("after-cut", "x"), tombstone("a"))))
		if t.Failed() {
			t.Fatalf("failed with the file cut at %d bytes", length)
		}
	}
}

// A last record that fails its checksum is a write that was cut short, and
// when it is a record of a batch, the batch goes with it. Damage to an
// earlier record of that batch is damage, with good records behind it:
// Open fails and leaves the file alone.
func TestDamageInTheLastBatch(t *testing.T) {
	log := writeBatchLog(t)
	lastWrite := len(log.writes) - 1
	batchStart, size := log.starts[lastWrite], len(log.data)
	lastRecord := size - len(rawRecords(log.writes[lastWrite][len(log.writes[lastWrite])-1]))
	kept := slices.Concat(log.writes[:lastWrite]...)

	for at := lastRecord; at < size; at++ {
		damaged := slices.Clone(log.data)
		damaged[at] ^= 0x80
		dir, path := writeDataFile(t, damaged)
		db, err := minikv.Open(dir, nil)
		if err != nil {
			t.Fatalf("byte %d flipped: Open: %v", at, err)
		}
		wantState(t, db, replayRecords(kept))
		mustClose(t, db)
		if got := mustReadFile(t, path); !bytes.Equal(got, log.data[:batchStart]) {
			t.Fatalf("byte %d flipped: the file is %d bytes after Open, want the %d before the batch", at, len(got), batchStart)
		}
	}

	// The offset of the record that each byte before the last record of
	// the batch belongs to.
	recordAt := batchStart
	next := batchStart + len(rawRecords(log.writes[lastWrite][0]))
	for at, i := batchStart, 0; at < lastRecord; at++ {
		if at == next {
			i++
			recordAt, next = at, at+len(rawRecords(log.writes[lastWrite][i]))
		}
		damaged := slices.Clone(log.data)
		damaged[at] ^= 0x01
		dir, path := writeDataFile(t, damaged)
		wantOpenFails(t, dir, path, damaged, fmt.Sprintf("offset %d:", recordAt))
	}
}

// A batch without its end can only be the last thing in the newest file.
// Anywhere else it is not a write that was cut short: Open fails, says
// where the batch starts, and changes nothing.
func TestOpenFailsOnABatchWithoutItsEndThatIsNotAtTheEnd(t *testing.T) {
	first := rawRecord(0x00, "k0", "v0") // at offset 5, the batch at 22
	member := func(key string) []byte { return rawRecord(0x02, key, "vv") }

	for _, test := range []struct {
		name  string
		after []byte // what follows the record at offset 5
		next  int    // the offset of the record that is not of the batch
	}{
		{"one record, then a put", slices.Concat(member("k1"), rawRecord(0x00, "k2", "v2")), 39},
		{"two records, then a tombstone", slices.Concat(member("k1"), member("k2"), rawRecord(0x01, "k3", "")), 56},
		{"a tombstone, then a put and a whole batch", slices.Concat(rawRecord(0x03, "k1", ""), rawRecord(0x00, "k2", "v2"), member("k3"), rawRecord(0x06, "k4", "v4")), 37},
	} {
		t.Run(test.name, func(t *testing.T) {
			content := slices.Concat(fileHeader, first, test.after)
			dir, path := writeDataFile(t, content)
			wantOpenFails(t, dir, path, content, "batch that starts at offset 22 ", fmt.Sprintf("record at offset %d ", test.next))
		})
	}

	// At the end of a data file that is not the newest, with and without
	// a hint file that says nothing of use.
	for _, hint := range []bool{false, true} {
		t.Run(fmt.Sprintf("at the end of an older file, hint file %v", hint), func(t *testing.T) {
			older := slices.Concat(fileHeader, first, member("k1"), member("k2"))
			dir, path := writeDataFile(t, older)
			newest := slices.Concat(fileHeader, rawRecord(0x06, "k3", "v3"), rawRecord(0x00, "k4", "v4"))
			if err := os.WriteFile(filepath.Join(dir, fileName(2)), newest, 0o644); err != nil {
				t.Fatal(err)
			}
			if hint {
				if err := os.WriteFile(filepath.Join(dir, hintName(1)), []byte("not a hint file"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			before := readDir(t, dir)
			wantOpenFails(t, dir, path, older, "batch that starts at offset 22 ", "not the newest")
			wantDirUnchanged(t, dir, before)
		})
	}
}

// Every record in the next tests is a put of a 2-byte key and a 2-byte
// value, 17 bytes, or a tombstone of a 2-byte key, 15 bytes. The file
// header is 5.

// A batch is never spread over two data files. One that does not fit in
// the newest file starts the next, and one that is larger than the limit
// has a file of its own, as a record has.
func TestBatchStaysInOneFile(t *testing.T) {
	const limit = 60
	dir := t.TempDir()
	db := mustOpenWith(t, dir, limit)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2") // 39 bytes
	two := []record{putRecord("k3", "v3"), putRecord("k1", "v4")}
	mustWrite(t, db, two...) // 34 more do not fit: 000002.data, 39 bytes
	fits := []record{tombstone("k2")}
	mustWrite(t, db, fits...) // 54 bytes
	large := []record{putRecord("k5", "v5"), tombstone("k3"), putRecord("k6", "v6"), putRecord("k7", "v7"), putRecord("k5", "v8")}
	mustWrite(t, db, large...) // 83 bytes, over the limit: 000003.data, alone
	mustPut(t, db, "k9", "v9") // 000004.data
	same := []record{putRecord("ka", "va"), tombstone("k9")}
	mustWrite(t, db, same...) // 54 bytes

	want := map[string]string{"k1": "v4", "k5": "v8", "k6": "v6", "k7": "v7", "ka": "va"}
	files := [][]record{
		{putRecord("k1", "v1"), putRecord("k2", "v2")},
		slices.Concat(asBatch(two...), fits),
		asBatch(large...),
		slices.Concat([]record{putRecord("k9", "v9")}, asBatch(same...)),
	}
	wantState(t, db, want)
	wantFiles(t, dir, files...)
	mustClose(t, db)

	// From the hint files, which say nothing about batches.
	before := readDir(t, dir)
	db = mustOpenWith(t, dir, limit)
	wantState(t, db, want)
	mustClose(t, db)
	wantDirUnchanged(t, dir, before)

	// And from the data files, which Open scans when the hint files are
	// gone, and writes the same hint files for.
	removeHints(t, dir, 1, 2, 3)
	db = mustOpenWith(t, dir, limit)
	wantState(t, db, want)
	mustClose(t, db)
	wantDirUnchanged(t, dir, before)

	// A file with no record in it takes any batch.
	dir = t.TempDir()
	db = mustOpenWith(t, dir, 20)
	mustWrite(t, db, large...)
	mustWrite(t, db, two...)
	mustClose(t, db)
	wantFiles(t, dir, asBatch(large...), asBatch(two...))
}

// Merge keeps the records that are current, and of a batch that may be
// some and not others. The copies stand for themselves: a merged file must
// not hold a part of a batch, which Open would refuse.
func TestMergeMakesTheRecordsOfABatchPlain(t *testing.T) {
	const limit = 60
	dir := t.TempDir()
	db := mustOpenWith(t, dir, limit)
	mustWrite(t, db, putRecord("k1", "v1"), putRecord("k2", "v2"))                        // 39 bytes
	mustPut(t, db, "k1", "v3")                                                            // 56 bytes
	mustWrite(t, db, putRecord("k3", "v4"), putRecord("k4", "v5"), putRecord("k5", "v6")) // 000002.data, 56 bytes
	mustWrite(t, db, tombstone("k4"), putRecord("k6", "v7"))                              // 000003.data
	want := map[string]string{"k1": "v3", "k2": "v2", "k3": "v4", "k5": "v6", "k6": "v7"}
	wantFiles(t, dir,
		slices.Concat(asBatch(putRecord("k1", "v1"), putRecord("k2", "v2")), []record{putRecord("k1", "v3")}),
		asBatch(putRecord("k3", "v4"), putRecord("k4", "v5"), putRecord("k5", "v6")),
		asBatch(tombstone("k4"), putRecord("k6", "v7")))

	mustMerge(t, db)
	wantState(t, db, want)
	wantMerged(t, dir, limit, want)
	wantFiles(t, dir,
		[]record{putRecord("k2", "v2"), putRecord("k1", "v3"), putRecord("k3", "v4")},
		[]record{putRecord("k5", "v6")},
		asBatch(tombstone("k4"), putRecord("k6", "v7")))
	mustClose(t, db)

	// Without the hint files Open reads the merged files themselves.
	removeHints(t, dir, 1, 2)
	db = mustOpenWith(t, dir, limit)
	defer db.Close()
	wantState(t, db, want)
}

// wantWritesToFail checks that Put, Delete and Write all fail on db with an
// error that mentions mention.
func wantWritesToFail(t *testing.T, db *minikv.DB, mention string) {
	t.Helper()
	for name, err := range map[string]error{
		"Put":    db.Put([]byte("k9"), []byte("v9")),
		"Delete": db.Delete([]byte("k1")),
		"Write":  db.Write(batchOf(putRecord("k8", "v8"), tombstone("k1"))),
	} {
		if err == nil || !strings.Contains(err.Error(), mention) {
			t.Fatalf("%s returned the error %v, want one that mentions %q", name, err, mention)
		}
	}
}

// A write that fails part-way, after any number of its bytes, leaves the
// data file and the store as they were, for a Put, a Delete and a batch,
// and the store goes on taking writes.
func TestWriteThatFailsLeavesNothingBehind(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "k1", "v1")
	mustWrite(t, db, putRecord("k2", "v2"), putRecord("k3", "v3"))
	want := map[string]string{"k1": "v1", "k2": "v2", "k3": "v3"}
	before := readDir(t, dir)
	batch := []record{putRecord("k1", "new"), tombstone("k2"), putRecord("k4", "v4"), tombstone("k3")}

	writes := []struct {
		name string
		do   func() error
	}{
		{"Put", func() error { return db.Put([]byte("k1"), []byte("new")) }},
		{"Delete", func() error { return db.Delete([]byte("k2")) }},
		{"Write", func() error { return db.Write(batchOf(batch...)) }},
	}
	full := errors.New("the disk is full, says the test")
	for _, write := range writes {
		// size is the number of bytes that the write is made of, which
		// the first round finds out. The last round fails with all of
		// them in the file.
		size := 0
		for written := 0; written <= size; written++ {
			db.FailAppends(func(record []byte) *minikv.AppendFault {
				size = len(record)
				return &minikv.AppendFault{Err: full, Written: written}
			})
			if err := write.do(); !errors.Is(err, full) {
				t.Fatalf("%s that fails after %d bytes returned the error %v, want the one of the write", write.name, written, err)
			}
			wantDirUnchanged(t, dir, before)
			wantState(t, db, want)
		}
		if size < 15 {
			t.Fatalf("%s wrote %d bytes, too few for a record", write.name, size)
		}
	}

	// The same writes go through once nothing makes them fail.
	db.FailAppends(nil)
	for _, write := range writes {
		if err := write.do(); err != nil {
			t.Fatalf("%s after the ones that failed: %v", write.name, err)
		}
	}
	want = map[string]string{"k1": "new", "k4": "v4"}
	wantState(t, db, want)
	mustClose(t, db)
	wantRecords(t, filepath.Join(dir, dataFileName), slices.Concat(
		[]record{putRecord("k1", "v1")},
		asBatch(putRecord("k2", "v2"), putRecord("k3", "v3")),
		[]record{putRecord("k1", "new"), tombstone("k2")},
		asBatch(batch...)))
	db = mustOpen(t, dir)
	defer db.Close()
	wantState(t, db, want)
}

// A write that fails after it has started the next data file leaves that
// file with no record in it, and the next write goes there.
func TestWriteThatFailsInANewFile(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	want := map[string]string{"k1": "v1", "k2": "v2"}

	full := errors.New("the disk is full, says the test")
	db.FailAppends(func([]byte) *minikv.AppendFault { return &minikv.AppendFault{Err: full, Written: 20} })
	if err := db.Write(batchOf(putRecord("k3", "v3"), tombstone("k1"))); !errors.Is(err, full) {
		t.Fatalf("Write returned the error %v, want the one of the write", err)
	}
	wantState(t, db, want)
	wantFiles(t, dir, []record{putRecord("k1", "v1"), putRecord("k2", "v2")}, nil)

	db.FailAppends(nil)
	mustWrite(t, db, putRecord("k3", "v3"), tombstone("k1"))
	mustClose(t, db)
	wantFiles(t, dir, []record{putRecord("k1", "v1"), putRecord("k2", "v2")}, asBatch(putRecord("k3", "v3"), tombstone("k1")))
	db = mustOpenWith(t, dir, 39)
	defer db.Close()
	wantState(t, db, map[string]string{"k2": "v2", "k3": "v3"})
}

// When the bytes of a write that failed cannot be taken out of the file
// again, the store takes no more writes: a record behind those bytes would
// be a record behind damage, or would end a batch that was never whole.
// It still reads, it starts no new file, and the next Open cuts the bytes
// off.
func TestWriteThatCannotBeUndoneStopsTheStore(t *testing.T) {
	batch := []record{putRecord("k2", "v2"), tombstone("k1"), putRecord("k3", "v3")}
	for _, test := range []struct {
		name    string
		write   func(db *minikv.DB) error
		written int
	}{
		{"a put, a part of the record", func(db *minikv.DB) error { return db.Put([]byte("k1"), []byte("new")) }, 9},
		{"a put, all but its last byte", func(db *minikv.DB) error { return db.Put([]byte("k1"), []byte("new")) }, 17},
		{"a delete, a part of the record", func(db *minikv.DB) error { return db.Delete([]byte("k1")) }, 14},
		{"a batch, a part of its first record", func(db *minikv.DB) error { return db.Write(batchOf(batch...)) }, 1},
		{"a batch, its first record", func(db *minikv.DB) error { return db.Write(batchOf(batch...)) }, 17},
		{"a batch, its first two records", func(db *minikv.DB) error { return db.Write(batchOf(batch...)) }, 32},
		{"a batch, all but its last byte", func(db *minikv.DB) error { return db.Write(batchOf(batch...)) }, 48},
	} {
		t.Run(test.name, func(t *testing.T) {
			// The batch fits in the first file, and with most of it
			// there the next record no longer does.
			const limit = 80
			dir := t.TempDir()
			path := filepath.Join(dir, dataFileName)
			db := mustOpenWith(t, dir, limit)
			mustPut(t, db, "k1", "v1")
			want := map[string]string{"k1": "v1"}
			before := mustReadFile(t, path)

			full := errors.New("the disk is full, says the test")
			var record []byte
			db.FailAppends(func(r []byte) *minikv.AppendFault {
				record = slices.Clone(r)
				return &minikv.AppendFault{Err: full, Written: test.written, Stuck: true}
			})
			err := test.write(db)
			if !errors.Is(err, full) || !strings.Contains(err.Error(), "no more writes") {
				t.Fatalf("the write returned the error %v, want the one of the write and that the store takes no more writes", err)
			}
			db.FailAppends(nil)
			left := slices.Concat(before, record[:test.written])
			for range 2 {
				wantWritesToFail(t, db, "takes no more writes")
				wantState(t, db, want)
				wantNames(t, dir, dataFileName)
				if got := mustReadFile(t, path); !bytes.Equal(got, left) {
					t.Fatalf("the data file is %d bytes, want the %d it had and the %d that could not be removed", len(got), len(before), test.written)
				}
			}
			// An empty batch writes nothing, so it has nothing to fail on.
			if err := db.Write(new(minikv.Batch)); err != nil {
				t.Fatalf("Write of an empty batch: %v", err)
			}
			mustClose(t, db)

			db = mustOpenWith(t, dir, limit)
			defer db.Close()
			wantState(t, db, want)
			if got := mustReadFile(t, path); !bytes.Equal(got, before) {
				t.Fatalf("the data file is %d bytes after the next Open, want the %d it had before the write that failed", len(got), len(before))
			}
			mustWrite(t, db, batch...)
			wantState(t, db, map[string]string{"k2": "v2", "k3": "v3"})
		})
	}
}

func TestWriteAfterCloseFails(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "before", "1")
	mustClose(t, db)

	for _, b := range []*minikv.Batch{batchOf(putRecord("after", "2"), tombstone("before")), batchOf(putRecord("after", "2")), new(minikv.Batch)} {
		if err := db.Write(b); !errors.Is(err, os.ErrClosed) {
			t.Fatalf("Write of %d puts and deletes after Close: got error %v, want os.ErrClosed", b.Len(), err)
		}
	}
	wantKeys(t, db, "before")
	wantRecords(t, filepath.Join(dir, dataFileName), []record{putRecord("before", "1")})
}

// runBatchesAgainstMap runs a long random sequence of batches, with single
// puts and deletes between them, against both db, which must be empty, and
// a plain map, and compares the two after every write. It makes steps
// writes. At random moments it replaces the store by the one that step returns for it, if step is
// not nil. It returns the store it ended with and the records of every
// write, in order.
//
// readers are stores that are open for reading only on the directory of
// db. Each of them is compared with the map whenever db is.
func runBatchesAgainstMap(t *testing.T, db *minikv.DB, steps int, step func(*minikv.DB) *minikv.DB, readers ...*minikv.DB) (*minikv.DB, [][]record) {
	t.Helper()
	rng := rand.New(rand.NewPCG(1, 2))
	model := make(map[string]string)
	var writes [][]record

	randomRecord := func() record {
		key := fmt.Sprintf("key-%d", rng.IntN(30))
		if rng.IntN(3) == 0 {
			return tombstone(key)
		}
		value := make([]byte, rng.IntN(40))
		for i := range value {
			value[i] = byte(rng.IntN(256))
		}
		return putRecord(key, string(value))
	}
	check := func(when string) {
		t.Helper()
		for n, db := range append([]*minikv.DB{db}, readers...) {
			if n > 0 {
				when = fmt.Sprintf("%s, reader %d", when, n)
			}
			for i := range 30 {
				key := fmt.Sprintf("key-%d", i)
				got, err := db.Get([]byte(key))
				want, ok := model[key]
				switch {
				case !ok && !errors.Is(err, minikv.ErrNotFound):
					t.Fatalf("%s: Get(%q) = %x, %v; want ErrNotFound", when, key, got, err)
				case ok && (err != nil || string(got) != want):
					t.Fatalf("%s: Get(%q) = %x, %v; want %x", when, key, got, err, want)
				}
			}
			if got := len(db.Keys()); got != len(model) {
				t.Fatalf("%s: the store has %d keys, want %d", when, got, len(model))
			}
		}
	}

	for n := 0; n < steps; n++ {
		if step != nil && rng.IntN(40) == 0 {
			db = step(db)
			check(fmt.Sprintf("after step %d", n))
		}
		var records []record
		switch kind := rng.IntN(10); {
		case kind < 2:
			records = []record{randomRecord()}
			r := records[0]
			var err error
			if r.tombstone {
				err = db.Delete(r.key)
			} else {
				err = db.Put(r.key, r.value)
			}
			if err != nil {
				t.Fatalf("write %d, %v: %v", n, r, err)
			}
		default:
			for range rng.IntN(7) {
				records = append(records, randomRecord())
			}
			mustWrite(t, db, records...)
			records = asBatch(records...)
		}
		for _, r := range records {
			if r.tombstone {
				delete(model, string(r.key))
			} else {
				model[string(r.key)] = string(r.value)
			}
		}
		if len(records) > 0 {
			writes = append(writes, records)
		}
		check(fmt.Sprintf("after write %d", n))
	}
	return db, writes
}

func TestBatchesAgainstMap(t *testing.T) {
	runBatchesAgainstMap(t, minikv.New(), 4000, nil)
}

// TestBatchesAgainstMapAcrossFiles runs the model test of batches with a
// limit that spreads them over many files, closing and reopening at random
// moments, every tenth time without the hint files. The files together
// must hold exactly the records that were written, in order and marked as
// the batches they were written in, and no batch may be in two files.
func TestBatchesAgainstMapAcrossFiles(t *testing.T) {
	const limit = 3000
	dir := t.TempDir()
	reopens := 0
	reopen := func(db *minikv.DB) *minikv.DB {
		t.Helper()
		mustClose(t, db)
		if reopens++; reopens%10 == 0 {
			for _, name := range dirNames(t, dir) {
				if strings.HasSuffix(name, ".hint") {
					if err := os.Remove(filepath.Join(dir, name)); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
		return mustOpenWith(t, dir, limit)
	}

	db, writes := runBatchesAgainstMap(t, mustOpenWith(t, dir, limit), 4000, reopen)
	mustClose(t, db)

	// readRecords, which allRecords uses, does not take a file that ends
	// in a batch without its end.
	got, files := allRecords(t, dir)
	if files < 100 || reopens < 50 {
		t.Fatalf("the store has only %d data files, and was reopened only %d times", files, reopens)
	}
	want := slices.Concat(writes...)
	if len(got) != len(want) {
		t.Fatalf("the data files hold %d records, want %d", len(got), len(want))
	}
	for i := range want {
		if !sameRecord(got[i], want[i]) {
			t.Fatalf("record %d is %v, want %v", i, got[i], want[i])
		}
	}
}

// TestBatchesAgainstMapWithMerges runs the model test of batches and
// merges, reopens, or does both at random moments.
func TestBatchesAgainstMapWithMerges(t *testing.T) {
	const limit = 600
	dir := t.TempDir()
	calls := 0
	step := func(db *minikv.DB) *minikv.DB {
		t.Helper()
		calls++
		if calls%3 != 0 {
			mustMerge(t, db)
			wantMerged(t, dir, 0, nil)
		}
		if calls%3 != 1 {
			mustClose(t, db)
			db = mustOpenWith(t, dir, limit)
		}
		return db
	}

	db, writes := runBatchesAgainstMap(t, mustOpenWith(t, dir, limit), 2000, step)
	mustMerge(t, db)
	mustClose(t, db)
	wantMerged(t, dir, limit, replayRecords(slices.Concat(writes...)))
	if calls < 30 {
		t.Fatalf("only %d merges and reopens", calls)
	}
}

// A batch whose records are larger than what Open reads at a time, whole
// and cut in three places.
func TestLargeBatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	db := mustOpen(t, dir)
	mustPut(t, db, "before", "1")
	before := len(mustReadFile(t, path))
	large := func(c string) string { return strings.Repeat(c, 150_000) }
	batch := []record{putRecord("a", large("a")), tombstone("before"), putRecord("b", large("b")), putRecord("c", large("c")), putRecord("after", "2")}
	mustWrite(t, db, batch...)
	want := map[string]string{"a": large("a"), "b": large("b"), "c": large("c"), "after": "2"}
	wantState(t, db, want)
	mustClose(t, db)
	db = mustOpen(t, dir)
	wantState(t, db, want)
	mustClose(t, db)
	data := mustReadFile(t, path)
	wantRecords(t, path, slices.Concat([]record{putRecord("before", "1")}, asBatch(batch...)))

	secondRecord := before + len(rawRecords(batch[0]))
	for _, length := range []int{before + 100_000, secondRecord, secondRecord + 15 + 200_000, len(data) - 1} {
		dir, path := writeDataFile(t, data[:length])
		db := mustOpen(t, dir)
		wantState(t, db, map[string]string{"before": "1"})
		mustClose(t, db)
		if got := mustReadFile(t, path); !bytes.Equal(got, data[:before]) {
			t.Fatalf("cut at %d bytes: after Open the file is %d bytes, want the %d before the batch", length, len(got), before)
		}
	}
}

func ExampleDB_Write() {
	db := minikv.New()
	db.Put([]byte("pending"), []byte("alice to bob: 10"))

	// All three or none of them.
	var b minikv.Batch
	b.Put([]byte("alice"), []byte("90"))
	b.Put([]byte("bob"), []byte("110"))
	b.Delete([]byte("pending"))
	if err := db.Write(&b); err != nil {
		fmt.Println(err)
		return
	}

	for _, key := range db.Keys() {
		value, _ := db.Get(key)
		fmt.Printf("%s = %s\n", key, value)
	}
	// Output:
	// alice = 90
	// bob = 110
}
