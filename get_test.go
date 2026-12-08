package minikv_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minikv"
)

// The store of these tests: three puts of a 2-byte key and a 2-byte value,
// 17 bytes each, with a limit of 39 bytes for a file. The file header is 5,
// so k1 and k2 fill 000001.data, at offsets 5 and 22, and k3 is at offset 5
// of 000002.data, the newest file.
func openTwoFileStore(t *testing.T) (db *minikv.DB, dir string) {
	t.Helper()
	dir = t.TempDir()
	db = mustOpenWith(t, dir, 39)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	mustPut(t, db, "k3", "v3")
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
		[]record{putRecord("k3", "v3")})
	return db, dir
}

// writeAt overwrites the bytes of the file at path from offset on, behind
// the back of a store that has it open.
func writeAt(t *testing.T, path string, offset int64, data []byte) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteAt(data, offset); err != nil {
		t.Fatal(err)
	}
}

// wantGetError checks that Get of key fails with an error that is not
// ErrNotFound and mentions every one of mentions.
func wantGetError(t *testing.T, db *minikv.DB, key string, mentions ...string) {
	t.Helper()
	value, err := db.Get([]byte(key))
	if err == nil || errors.Is(err, minikv.ErrNotFound) {
		t.Fatalf("Get(%q) = %q, %v; want an error other than ErrNotFound", key, value, err)
	}
	if value != nil {
		t.Fatalf("Get(%q) returned %q together with the error %v", key, value, err)
	}
	for _, mention := range mentions {
		if !strings.Contains(err.Error(), mention) {
			t.Fatalf("Get(%q) failed with %q, which does not mention %q", key, err, mention)
		}
	}
}

// The store keeps no copy of a value: a record that is changed in the file
// while the store is open is what Get returns next. That holds for an older
// file and for the newest one.
func TestGetReadsTheValueFromTheFile(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()

	writeAt(t, filepath.Join(dir, fileName(1)), 22, rawRecord(0x00, "k2", "V2"))
	writeAt(t, filepath.Join(dir, fileName(2)), 5, rawRecord(0x00, "k3", "V3"))
	wantValue(t, db, "k1", "v1")
	wantValue(t, db, "k2", "V2")
	wantValue(t, db, "k3", "V3")
}

// Get must leave the data files as they are, in every file it reads from.
func TestGetLeavesTheFilesAlone(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()
	before := readDir(t, dir)

	for range 3 {
		wantValue(t, db, "k1", "v1")
		wantValue(t, db, "k2", "v2")
		wantValue(t, db, "k3", "v3")
		wantNotFound(t, db, "k4")
	}
	wantDirUnchanged(t, dir, before)
}

// Get always returns the value of the newest record of a key, wherever the
// older ones are, and nothing for a key whose newest record is a tombstone.
func TestGetFollowsOverwritesAndDeletesAcrossFiles(t *testing.T) {
	db, dir := openTwoFileStore(t)

	mustPut(t, db, "k1", "w1") // fills 000002.data
	mustDelete(t, db, "k2")    // starts 000003.data
	mustPut(t, db, "k3", "")
	mustPut(t, db, "k3", "a longer value than before")
	want := map[string]string{"k1": "w1", "k3": "a longer value than before"}
	wantState(t, db, want)
	wantNotFound(t, db, "k2")

	mustClose(t, db)
	db = mustOpenWith(t, dir, 39)
	defer db.Close()
	wantState(t, db, want)
	wantNotFound(t, db, "k2")
}

// A record that is damaged after Open has read it is caught by its checksum
// when Get reads it: Get fails and names the file and the offset. The other
// keys are not affected, and neither is the key once the damage is undone.
func TestGetFailsOnDamagedRecord(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()

	for _, damaged := range []struct {
		key    string
		file   int
		offset int64
		others []string
	}{
		{"k2", 1, 22, []string{"k1", "k3"}},
		{"k3", 2, 5, []string{"k1", "k2"}},
	} {
		path := filepath.Join(dir, fileName(damaged.file))
		intact := mustReadFile(t, path)
		for i := damaged.offset; i < damaged.offset+17; i++ {
			writeAt(t, path, i, []byte{intact[i] ^ 0x40})
			wantGetError(t, db, damaged.key, fileName(damaged.file), fmt.Sprintf("corrupt record at offset %d", damaged.offset))
			for _, key := range damaged.others {
				wantValue(t, db, key, "v"+key[1:])
			}
			writeAt(t, path, i, intact[i:i+1])
			wantValue(t, db, damaged.key, "v"+damaged.key[1:])
		}
	}
	wantKeys(t, db, "k1", "k2", "k3")
}

// A good record of another key where the record of the key was is not
// taken for the key's value.
func TestGetFailsOnRecordOfAnotherKey(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()

	path := filepath.Join(dir, fileName(1))
	for _, other := range [][]byte{
		rawRecord(0x00, "kX", "v2"),
		rawRecord(0x00, "k", "2v2"),
		rawRecord(0x00, "k2v", "2"),
		rawRecord(0x01, "k2", "v2"),
		rawRecord(0x08, "k2", "v2"),
		// The end of a batch on a record that is not in one.
		rawRecord(0x04, "k2", "v2"),
		rawRecord(0x03, "k2", "v2"),
	} {
		writeAt(t, path, 22, other)
		wantGetError(t, db, "k2", fileName(1), "offset 22", "not the record")
		wantValue(t, db, "k1", "v1")
	}
}

// A data file that has lost the record, or is gone altogether, makes Get
// fail for the keys in it and for no others.
func TestGetFailsWhenTheRecordIsGone(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()
	path := filepath.Join(dir, fileName(1))

	if err := os.Truncate(path, 30); err != nil {
		t.Fatal(err)
	}
	wantValue(t, db, "k1", "v1")
	wantGetError(t, db, "k2", fileName(1), "offset 22")
	wantValue(t, db, "k3", "v3")
}

func TestGetFailsWhenTheFileIsGone(t *testing.T) {
	db, dir := openTwoFileStore(t)
	defer db.Close()

	if err := os.Remove(filepath.Join(dir, fileName(1))); err != nil {
		t.Fatal(err)
	}
	wantGetError(t, db, "k1", fileName(1))
	wantGetError(t, db, "k2", fileName(1))
	wantValue(t, db, "k3", "v3")
}

// After Close, Get fails for keys in the newest file and in older ones,
// whether or not the older file was read from before, and for a key that
// the store does not hold.
func TestGetAfterCloseFails(t *testing.T) {
	db, _ := openTwoFileStore(t)
	wantValue(t, db, "k1", "v1")
	mustClose(t, db)

	for _, key := range []string{"k1", "k2", "k3", "k4"} {
		if value, err := db.Get([]byte(key)); !errors.Is(err, os.ErrClosed) || value != nil {
			t.Fatalf("Get(%q) after Close = %q, %v; want os.ErrClosed", key, value, err)
		}
	}
}

// The slice that Get returns belongs to the caller: changing it or growing
// it does not change what the next Get returns.
func TestGetReturnsACopy(t *testing.T) {
	db, _ := openTwoFileStore(t)
	defer db.Close()

	value, err := db.Get([]byte("k3"))
	if err != nil {
		t.Fatal(err)
	}
	value[0] = 'X'
	_ = append(value, "more"...)
	wantValue(t, db, "k3", "v3")
}
