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
	"testing"

	"minikv"
)

const dataFileName = "000001.data"

// fileHeader is what every data file starts with: the magic bytes and the
// format version.
var fileHeader = []byte{'M', 'K', 'V', 'D', 0x01}

// record is what one Put or Delete wrote to the data file, or should have
// written. A Delete writes a tombstone, which has no value.
type record struct {
	key, value []byte
	tombstone  bool
	// batch is zero for a record that stands for itself, inBatch for a
	// record of a batch that is not its last, and endsBatch for the last.
	batch byte
}

// The flags of a record that say what it is to a batch.
const (
	inBatch   = 0x02
	endsBatch = 0x06
)

// asBatch returns the records as Write must write them for one batch: each
// marked as a record of a batch and the last one as its end, unless there
// is only one.
func asBatch(records ...record) []record {
	if len(records) < 2 {
		return records
	}
	for i := range records {
		records[i].batch = inBatch
	}
	records[len(records)-1].batch = endsBatch
	return records
}

func putRecord(key, value string) record {
	return record{key: []byte(key), value: []byte(value)}
}

func tombstone(key string) record {
	return record{key: []byte(key), tombstone: true}
}

func (r record) String() string {
	batch := map[byte]string{inBatch: " (in a batch)", endsBatch: " (ends a batch)"}[r.batch]
	if r.tombstone {
		return fmt.Sprintf("delete %q%s", r.key, batch)
	}
	return fmt.Sprintf("put %q = %q%s", r.key, r.value, batch)
}

// sameRecord reports whether a and b are the same record, flags included.
func sameRecord(a, b record) bool {
	return bytes.Equal(a.key, b.key) && bytes.Equal(a.value, b.value) && a.tombstone == b.tombstone && a.batch == b.batch
}

func mustOpen(t *testing.T, dir string) *minikv.DB {
	t.Helper()
	db, err := minikv.Open(dir, nil)
	if err != nil {
		t.Fatalf("Open(%q): %v", dir, err)
	}
	return db
}

func mustClose(t *testing.T, db *minikv.DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// crc32c is a bit-by-bit CRC-32C, written here so that the tests do not
// check the store's checksums with the code that made them.
func crc32c(data []byte) uint32 {
	crc := ^uint32(0)
	for _, b := range data {
		crc ^= uint32(b)
		for bit := 0; bit < 8; bit++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0x82f63b78
			} else {
				crc >>= 1
			}
		}
	}
	return ^crc
}

// readRecords parses the data file at path and returns its records in file
// order. It fails the test unless the file is a header followed by complete
// records with correct checksums, no flag set other than the tombstone flag
// and the two batch flags, no value in a tombstone, and no batch that is
// not complete: after a record of a batch that does not end it comes
// another record of a batch.
func readRecords(t *testing.T, path string) []record {
	t.Helper()
	data := mustReadFile(t, path)
	if !bytes.HasPrefix(data, fileHeader) {
		t.Fatalf("%s starts with % x, want the file header % x", path, data[:min(len(data), len(fileHeader))], fileHeader)
	}

	var records []record
	for offset := len(fileHeader); offset < len(data); {
		rest := data[offset:]
		if len(rest) < 13 {
			t.Fatalf("%s: %d stray bytes at offset %d, too few for a record header", path, len(rest), offset)
		}
		keyLen := int(binary.LittleEndian.Uint32(rest[5:]))
		valueLen := int(binary.LittleEndian.Uint32(rest[9:]))
		size := 13 + keyLen + valueLen
		if len(rest) < size {
			t.Fatalf("%s: record at offset %d needs %d bytes, the file has %d left", path, offset, size, len(rest))
		}
		if got, want := binary.LittleEndian.Uint32(rest), crc32c(rest[4:size]); got != want {
			t.Fatalf("%s: record at offset %d has checksum %08x, want %08x", path, offset, got, want)
		}
		flags := rest[4]
		batch := flags &^ 0x01
		if batch != 0 && batch != inBatch && batch != endsBatch {
			t.Fatalf("%s: record at offset %d has flags %02x, want 00 or 01, with 02 or 06 for a record of a batch", path, offset, flags)
		}
		tombstone := flags&0x01 != 0
		if tombstone && valueLen != 0 {
			t.Fatalf("%s: tombstone at offset %d has a value of %d bytes", path, offset, valueLen)
		}
		if len(records) > 0 && records[len(records)-1].batch == inBatch && batch == 0 {
			t.Fatalf("%s: the record at offset %d is not in a batch, and the batch before it has no end", path, offset)
		}
		records = append(records, record{key: rest[13 : 13+keyLen], value: rest[13+keyLen : size], tombstone: tombstone, batch: batch})
		offset += size
	}
	if len(records) > 0 && records[len(records)-1].batch == inBatch {
		t.Fatalf("%s ends in a batch that has no end", path)
	}
	return records
}

func wantRecords(t *testing.T, path string, want []record) {
	t.Helper()
	got := readRecords(t, path)
	if len(got) != len(want) {
		t.Fatalf("%s holds %d records, want %d", path, len(got), len(want))
	}
	for i := range want {
		if !sameRecord(got[i], want[i]) {
			t.Fatalf("%s: record %d is %v, want %v", path, i, got[i], want[i])
		}
	}
}

func TestCRC32CHelper(t *testing.T) {
	// The standard check value for CRC-32C.
	if got := crc32c([]byte("123456789")); got != 0xe3069283 {
		t.Fatalf("crc32c(\"123456789\") = %08x, want e3069283", got)
	}
}

func TestOpenCreatesDataFileWithHeader(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	path := filepath.Join(dir, dataFileName)

	if got := mustReadFile(t, path); !bytes.Equal(got, fileHeader) {
		t.Fatalf("new data file holds % x, want only the header % x", got, fileHeader)
	}
	mustClose(t, db)
	if got := mustReadFile(t, path); !bytes.Equal(got, fileHeader) {
		t.Fatalf("after Close the data file holds % x, want only the header % x", got, fileHeader)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	if want := []string{dataFileName, lockName}; !slices.Equal(names, want) {
		t.Fatalf("the store directory holds %q, want only %q", names, want)
	}
	if got := mustReadFile(t, filepath.Join(dir, lockName)); len(got) != 0 {
		t.Fatalf("the lock file holds % x, want it empty", got)
	}
}

func TestOpenCreatesMissingDirectory(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a", "b")
	db := mustOpen(t, dir)
	defer mustClose(t, db)
	if _, err := os.Stat(filepath.Join(dir, dataFileName)); err != nil {
		t.Fatal(err)
	}
}

func TestOpenFailsWhenDirectoryIsAFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if db, err := minikv.Open(path, nil); err == nil {
		db.Close()
		t.Fatal("Open succeeded on a path that is a regular file")
	}
}

// The file is compared with bytes written out by hand, and it is read while
// the store is still open: Put must have handed the record to the operating
// system by the time it returns.
func TestPutAppendsRecord(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	defer mustClose(t, db)
	mustPut(t, db, "key", "value")

	want := []byte{
		'M', 'K', 'V', 'D', 0x01, // file header
		0x24, 0x7c, 0x8b, 0x59, // checksum
		0x00,                   // flags
		0x03, 0x00, 0x00, 0x00, // key length
		0x05, 0x00, 0x00, 0x00, // value length
		'k', 'e', 'y',
		'v', 'a', 'l', 'u', 'e',
	}
	if got := mustReadFile(t, filepath.Join(dir, dataFileName)); !bytes.Equal(got, want) {
		t.Fatalf("data file after one Put\n got % x\nwant % x", got, want)
	}
	wantValue(t, db, "key", "value")
}

func TestEveryPutAppendsInOrder(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	path := filepath.Join(dir, dataFileName)

	puts := []record{
		putRecord("a", "1"),
		putRecord("b", "a value with spaces"),
		putRecord("a", "2"), // an overwrite is a new record, the old one stays
		putRecord("empty", ""),
		putRecord("", "empty key"),
		putRecord("\x00\xff\n", "\xfe\x00\x80"),
		putRecord("big", strings.Repeat("\xab", 100_000)),
	}
	for i, put := range puts {
		if err := db.Put(put.key, put.value); err != nil {
			t.Fatalf("Put(%q): %v", put.key, err)
		}
		wantRecords(t, path, puts[:i+1])
	}

	mustClose(t, db)
	wantRecords(t, path, puts)
}

// Like TestPutAppendsRecord, for the tombstone that Delete writes.
func TestDeleteAppendsTombstone(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	defer mustClose(t, db)
	mustPut(t, db, "key", "value")
	mustDelete(t, db, "key")

	want := []byte{
		'M', 'K', 'V', 'D', 0x01, // file header

		0x24, 0x7c, 0x8b, 0x59, // the put, as in TestPutAppendsRecord
		0x00,
		0x03, 0x00, 0x00, 0x00,
		0x05, 0x00, 0x00, 0x00,
		'k', 'e', 'y',
		'v', 'a', 'l', 'u', 'e',

		0xc8, 0xd9, 0xaf, 0x86, // checksum
		0x01,                   // flags: tombstone
		0x03, 0x00, 0x00, 0x00, // key length
		0x00, 0x00, 0x00, 0x00, // value length
		'k', 'e', 'y',
	}
	if got := mustReadFile(t, filepath.Join(dir, dataFileName)); !bytes.Equal(got, want) {
		t.Fatalf("data file after a Put and a Delete\n got % x\nwant % x", got, want)
	}
	wantNotFound(t, db, "key")
}

func TestEveryDeleteAppendsInOrder(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	path := filepath.Join(dir, dataFileName)

	mustPut(t, db, "a", "1")
	mustPut(t, db, "", "empty key")
	mustDelete(t, db, "a")
	mustDelete(t, db, "a")         // already deleted
	mustDelete(t, db, "never-put") // a missing key gets a tombstone too
	mustDelete(t, db, "")
	mustPut(t, db, "a", "2")
	want := []record{
		putRecord("a", "1"),
		putRecord("", "empty key"),
		tombstone("a"),
		tombstone("a"),
		tombstone("never-put"),
		tombstone(""),
		putRecord("a", "2"),
	}
	wantRecords(t, path, want)
	wantKeys(t, db, "a")
	wantValue(t, db, "a", "2")

	mustClose(t, db)
	wantRecords(t, path, want)
}

func TestDeleteOfKeyFromEarlierSessionAppendsTombstone(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "k", "v")
	mustClose(t, db)

	db = mustOpen(t, dir)
	mustDelete(t, db, "k")
	wantNotFound(t, db, "k")
	mustClose(t, db)
	wantRecords(t, filepath.Join(dir, dataFileName), []record{putRecord("k", "v"), tombstone("k")})
}

func TestReadsLeaveTheFileAlone(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	defer mustClose(t, db)
	path := filepath.Join(dir, dataFileName)

	mustPut(t, db, "k", "v")
	before := mustReadFile(t, path)
	wantValue(t, db, "k", "v")
	wantNotFound(t, db, "missing")
	wantKeys(t, db, "k")
	if after := mustReadFile(t, path); !bytes.Equal(before, after) {
		t.Fatalf("the data file changed\nbefore % x\n after % x", before, after)
	}
}

func TestReopenAppendsAfterExistingRecords(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)

	db := mustOpen(t, dir)
	mustPut(t, db, "first", "1")
	mustClose(t, db)

	db = mustOpen(t, dir)
	wantRecords(t, path, []record{putRecord("first", "1")})
	mustPut(t, db, "second", "2")
	mustClose(t, db)

	wantRecords(t, path, []record{putRecord("first", "1"), putRecord("second", "2")})
}

func TestOpenWritesHeaderToEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	db := mustOpen(t, dir)
	mustPut(t, db, "k", "v")
	mustClose(t, db)
	wantRecords(t, path, []record{putRecord("k", "v")})
}

func TestOpenRejectsForeignFile(t *testing.T) {
	tests := []struct {
		name    string
		content []byte
		want    string // must appear in the error
	}{
		{"wrong magic", []byte("hello, this is not a store"), "magic"},
		{"wrong magic in a header-sized file", []byte{'M', 'K', 'V', 'X', 0x01}, "magic"},
		{"version 0", []byte{'M', 'K', 'V', 'D', 0x00}, "version 0"},
		{"version 2", []byte{'M', 'K', 'V', 'D', 0x02, 0xff, 0xff}, "version 2"},
		{"shorter than the header", []byte{'M', 'K', 'V', 'X'}, "shorter"},
		{"one byte", []byte{'X'}, "shorter"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, dataFileName)
			if err := os.WriteFile(path, test.content, 0o644); err != nil {
				t.Fatal(err)
			}

			db, err := minikv.Open(dir, nil)
			if err == nil {
				db.Close()
				t.Fatal("Open succeeded")
			}
			for _, want := range []string{test.want, path} {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
			if got := mustReadFile(t, path); !bytes.Equal(got, test.content) {
				t.Errorf("Open changed the file it rejected: now % x, was % x", got, test.content)
			}
		})
	}
}

// A closed store is the one way these tests can make a write fail. The
// failed Put and Delete must return the error and change nothing.
func TestPutAndDeleteAfterCloseFail(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "before", "1")
	mustClose(t, db)

	if err := db.Put([]byte("after"), []byte("2")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Put after Close: got error %v, want os.ErrClosed", err)
	}
	if err := db.Put([]byte("before"), []byte("2")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Put after Close: got error %v, want os.ErrClosed", err)
	}
	if err := db.Delete([]byte("before")); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("Delete after Close: got error %v, want os.ErrClosed", err)
	}
	wantKeys(t, db, "before")
	wantRecords(t, filepath.Join(dir, dataFileName), []record{putRecord("before", "1")})

	// A closed store cannot read its values any more; a new one can.
	db = mustOpen(t, dir)
	defer db.Close()
	wantState(t, db, map[string]string{"before": "1"})
}

func TestCloseOfInMemoryStore(t *testing.T) {
	db := minikv.New()
	mustPut(t, db, "k", "v")
	mustClose(t, db)
}

// TestAgainstMapOnDisk runs the model test on a store from Open, closing and
// reopening it at random moments, then checks that the data file holds
// exactly the puts and deletes that were made, in order.
func TestAgainstMapOnDisk(t *testing.T) {
	dir := t.TempDir()
	reopens := 0
	reopen := func(db *minikv.DB) *minikv.DB {
		t.Helper()
		reopens++
		mustClose(t, db)
		return mustOpen(t, dir)
	}

	db, writes := runAgainstMap(t, mustOpen(t, dir), reopen)
	mustClose(t, db)
	wantRecords(t, filepath.Join(dir, dataFileName), writes)
	if reopens < 50 {
		t.Fatalf("the store was reopened only %d times", reopens)
	}
}
