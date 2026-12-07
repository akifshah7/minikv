package minikv

import (
	"fmt"
	"testing"
)

// With a file limit of 1 byte every record gets a file of its own. Reading
// from more files than the store keeps open must still find every value,
// and must not leave more files open than maxOpenReaders.
func TestReadersAreBounded(t *testing.T) {
	const files = 2*maxOpenReaders + 50
	dir := t.TempDir()
	options := &Options{MaxFileSize: 1}
	db, err := Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	key := func(i int) []byte { return fmt.Appendf(nil, "key-%d", i) }
	value := func(i int) string { return fmt.Sprintf("value-%d", i) }
	for i := range files {
		if err := db.Put(key(i), []byte(value(i))); err != nil {
			t.Fatal(err)
		}
	}
	if len(db.readers) != 0 {
		t.Fatalf("%d older files are open for reading before any Get", len(db.readers))
	}

	check := func(db *DB, i int) {
		t.Helper()
		got, err := db.Get(key(i))
		if err != nil || string(got) != value(i) {
			t.Fatalf("Get(%q) = %q, %v; want %q", key(i), got, err, value(i))
		}
		if len(db.readers) > maxOpenReaders {
			t.Fatalf("%d older files are open for reading, more than the %d allowed", len(db.readers), maxOpenReaders)
		}
	}
	readAll := func(db *DB) {
		t.Helper()
		for i := range files {
			check(db, i)
		}
		for i := files - 1; i >= 0; i-- {
			check(db, i)
		}
		// Stepping by 7 visits the files in an order that keeps asking
		// for ones that were closed to make room.
		for i := range 3 * files {
			check(db, i*7%files)
		}
		if len(db.readers) != maxOpenReaders {
			t.Fatalf("%d older files are open for reading after reading from %d, want %d", len(db.readers), files, maxOpenReaders)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if len(db.readers) != 0 {
			t.Fatalf("%d older files are still open for reading after Close", len(db.readers))
		}
	}
	readAll(db)

	// The same on a store that found the files when it opened.
	db, err = Open(dir, options)
	if err != nil {
		t.Fatal(err)
	}
	readAll(db)
}
