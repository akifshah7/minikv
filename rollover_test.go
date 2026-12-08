package minikv_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

func fileName(number int) string {
	return fmt.Sprintf("%06d.data", number)
}

func mustOpenWith(t *testing.T, dir string, maxFileSize int64) *minikv.DB {
	t.Helper()
	db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: maxFileSize})
	if err != nil {
		t.Fatalf("Open(%q) with MaxFileSize %d: %v", dir, maxFileSize, err)
	}
	return db
}

// lockName is the name of the file that an open store holds its lock on.
const lockName = "LOCK"

// dirNames returns the names of everything in dir, sorted, but for the lock
// file, which every directory that was opened has.
func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() != lockName {
			names = append(names, entry.Name())
		}
	}
	return names
}

// wantFiles checks that dir holds exactly the data files 000001.data,
// 000002.data and so on, one for each element of want, that each file holds
// exactly the records of its element, and that every data file but the
// newest has its hint file.
func wantFiles(t *testing.T, dir string, want ...[]record) {
	t.Helper()
	var names []string
	for i := range want {
		names = append(names, fileName(i+1))
		if i < len(want)-1 {
			names = append(names, hintName(i+1))
		}
	}
	if got := dirNames(t, dir); !slices.Equal(got, names) {
		t.Fatalf("the store directory holds %q, want %q", got, names)
	}
	for i, records := range want {
		wantRecords(t, filepath.Join(dir, fileName(i+1)), records)
		if i < len(want)-1 {
			wantHint(t, dir, i+1)
		}
	}
}

// dataFileNames returns the names of the data files in dir, sorted.
func dataFileNames(t *testing.T, dir string) []string {
	t.Helper()
	var names []string
	for _, name := range dirNames(t, dir) {
		if strings.HasSuffix(name, ".data") {
			names = append(names, name)
		}
	}
	return names
}

// readDir returns the content of every file in dir, by name.
func readDir(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := make(map[string][]byte)
	for _, name := range dirNames(t, dir) {
		files[name] = mustReadFile(t, filepath.Join(dir, name))
	}
	return files
}

// wantDirUnchanged checks that dir holds the same files with the same
// content as when before was read.
func wantDirUnchanged(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	after := readDir(t, dir)
	if len(after) != len(before) {
		t.Fatalf("the store directory holds %q, want the %d files it held before", dirNames(t, dir), len(before))
	}
	for name, content := range before {
		if !bytes.Equal(after[name], content) {
			t.Fatalf("%s changed: it was %d bytes and is %d now", name, len(content), len(after[name]))
		}
	}
}

// allRecords returns the records of every data file in dir, in the order
// the store reads them, and the number of files. Besides the data files,
// which must be numbered from 1 without gaps, dir must hold the hint file
// of each one but the newest, and nothing else.
func allRecords(t *testing.T, dir string) (records []record, files int) {
	t.Helper()
	data := dataFileNames(t, dir)
	var names []string
	for i := range data {
		names = append(names, fileName(i+1))
		if i < len(data)-1 {
			names = append(names, hintName(i+1))
		}
	}
	if got := dirNames(t, dir); !slices.Equal(got, names) {
		t.Fatalf("the store directory holds %q, want %q", got, names)
	}
	for i := range data {
		records = append(records, readRecords(t, filepath.Join(dir, fileName(i+1)))...)
		if i < len(data)-1 {
			wantHint(t, dir, i+1)
		}
	}
	return records, len(data)
}

// Every record in these tests is a put of a 2-byte key and a 2-byte value:
// 17 bytes. The file header is 5.
func TestRolloverStartsTheNextFile(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 64) // room for the header and three records

	var puts []record
	for i := 1; i <= 7; i++ {
		key, value := fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i)
		mustPut(t, db, key, value)
		puts = append(puts, putRecord(key, value))
	}
	wantFiles(t, dir, puts[0:3], puts[3:6], puts[6:7])
	for _, name := range dataFileNames(t, dir) {
		if size := len(mustReadFile(t, filepath.Join(dir, name))); size > 64 {
			t.Errorf("%s is %d bytes, over the limit of 64", name, size)
		}
	}

	// Everything is still found, whichever file it is in.
	for _, put := range puts {
		wantValue(t, db, string(put.key), string(put.value))
	}
	mustClose(t, db)
	wantFiles(t, dir, puts[0:3], puts[3:6], puts[6:7])
}

func TestFileMayReachTheLimitButNotPassIt(t *testing.T) {
	a, b, c := putRecord("k1", "v1"), putRecord("k2", "v2"), putRecord("k3", "v3")
	tests := []struct {
		limit int64
		want  [][]record
	}{
		{39, [][]record{{a, b}, {c}}}, // header and two records are exactly 39 bytes
		{38, [][]record{{a}, {b}, {c}}},
		{56, [][]record{{a, b, c}}},
		{55, [][]record{{a, b}, {c}}},
	}
	for _, test := range tests {
		dir := t.TempDir()
		db := mustOpenWith(t, dir, test.limit)
		for _, put := range []record{a, b, c} {
			mustPut(t, db, string(put.key), string(put.value))
		}
		mustClose(t, db)
		wantFiles(t, dir, test.want...)
	}
}

// A record that is larger than the limit goes into a file of its own. No
// file is left with only a header.
func TestRecordLargerThanTheLimit(t *testing.T) {
	small1, small2 := putRecord("k1", "v1"), putRecord("k2", "v2")
	big := putRecord("big", strings.Repeat("x", 100))

	dir := t.TempDir()
	db := mustOpenWith(t, dir, 30)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "big", string(big.value))
	mustPut(t, db, "k2", "v2")
	wantFiles(t, dir, []record{small1}, []record{big}, []record{small2})
	wantValue(t, db, "big", string(big.value))
	mustClose(t, db)

	// The same when it is the first record of the store, or every record.
	dir = t.TempDir()
	db = mustOpenWith(t, dir, 1)
	mustPut(t, db, "big", string(big.value))
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	mustClose(t, db)
	wantFiles(t, dir, []record{big}, []record{small1}, []record{small2})
}

func TestDeleteRollsOverToo(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 40)
	mustPut(t, db, "k1", "v1")   // 17 bytes
	mustDelete(t, db, "k1")      // 15 bytes, file 1 is now 37
	mustDelete(t, db, "k2")      // does not fit
	mustDelete(t, db, "k3")      // file 2 is now 35
	mustPut(t, db, "k1", "back") // 19 bytes, does not fit
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), tombstone("k1")},
		[]record{tombstone("k2"), tombstone("k3")},
		[]record{putRecord("k1", "back")})
	wantKeys(t, db, "k1")
	mustClose(t, db)
}

// Once the store has moved on to the next file, it never writes to an older
// one again, whatever happens to the keys in it.
func TestOlderFilesAreNeverWrittenAgain(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 64)
	for i := 1; i <= 7; i++ {
		mustPut(t, db, fmt.Sprintf("k%d", i), "v1")
	}
	file1, file2 := filepath.Join(dir, fileName(1)), filepath.Join(dir, fileName(2))
	before1, before2 := mustReadFile(t, file1), mustReadFile(t, file2)

	unchanged := func(when string) {
		t.Helper()
		if !bytes.Equal(mustReadFile(t, file1), before1) || !bytes.Equal(mustReadFile(t, file2), before2) {
			t.Fatalf("%s: an older data file changed", when)
		}
	}

	mustPut(t, db, "k1", "v2") // overwrites a key whose record is in file 1
	mustDelete(t, db, "k2")    // and deletes another
	mustDelete(t, db, "k4")    // and one in file 2
	unchanged("after overwrites and deletes")
	mustClose(t, db)
	unchanged("after Close")

	db = mustOpenWith(t, dir, 64)
	unchanged("after reopening")
	for i := 1; i <= 7; i++ {
		mustPut(t, db, fmt.Sprintf("k%d", i), "v3")
	}
	mustClose(t, db)
	unchanged("after a second session")

	// With a much larger limit the store still only adds to the newest.
	db = mustOpenWith(t, dir, 1<<20)
	mustPut(t, db, "k1", "v4")
	mustClose(t, db)
	unchanged("after a session with a larger limit")
}

func TestReopenReadsEveryFileInOrder(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 1) // every record in a file of its own
	want := make(map[string]string)
	for round := 0; round < 3; round++ {
		for i := 0; i < 8; i++ {
			key, value := fmt.Sprintf("key-%d", i), fmt.Sprintf("round-%d", round)
			// Later files overwrite and delete what earlier ones hold.
			if (i+round)%4 == 3 {
				mustDelete(t, db, key)
				delete(want, key)
			} else {
				mustPut(t, db, key, value)
				want[key] = value
			}
		}
	}
	wantState(t, db, want)
	mustClose(t, db)
	if _, files := allRecords(t, dir); files != 24 {
		t.Fatalf("the store has %d data files, want 24", files)
	}

	for _, limit := range []int64{1, 64, 0} {
		db = mustOpenWith(t, dir, limit)
		wantState(t, db, want)
		mustClose(t, db)
	}
}

func TestReopenContinuesInTheNewestFile(t *testing.T) {
	dir := t.TempDir()
	var puts []record
	put := func(db *minikv.DB, i int) {
		t.Helper()
		key, value := fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i)
		mustPut(t, db, key, value)
		puts = append(puts, putRecord(key, value))
	}

	db := mustOpenWith(t, dir, 64)
	for i := 1; i <= 4; i++ {
		put(db, i)
	}
	mustClose(t, db)
	wantFiles(t, dir, puts[0:3], puts[3:4])

	// File 2 has room for two more records.
	db = mustOpenWith(t, dir, 64)
	for i := 5; i <= 7; i++ {
		put(db, i)
	}
	mustClose(t, db)
	wantFiles(t, dir, puts[0:3], puts[3:6], puts[6:7])

	// A newest file that is already over a smaller limit takes no more.
	db = mustOpenWith(t, dir, 20)
	put(db, 8)
	mustClose(t, db)
	wantFiles(t, dir, puts[0:3], puts[3:6], puts[6:7], puts[7:8])
}

func TestMaxFileSizeDefaultsAndLimits(t *testing.T) {
	if minikv.DefaultMaxFileSize != 64<<20 {
		t.Errorf("DefaultMaxFileSize = %d, want 64 MiB", minikv.DefaultMaxFileSize)
	}

	// nil options and a zero MaxFileSize both mean the default, which a
	// megabyte of records does not reach.
	for _, options := range []*minikv.Options{nil, {}} {
		dir := t.TempDir()
		db, err := minikv.Open(dir, options)
		if err != nil {
			t.Fatal(err)
		}
		value := strings.Repeat("x", 100_000)
		for i := 0; i < 10; i++ {
			mustPut(t, db, fmt.Sprintf("k%d", i), value)
		}
		mustClose(t, db)
		if got := dirNames(t, dir); !slices.Equal(got, []string{fileName(1)}) {
			t.Errorf("options %v: the store directory holds %q, want one data file", options, got)
		}
	}

	dir := filepath.Join(t.TempDir(), "store")
	db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: -1})
	if err == nil {
		db.Close()
		t.Fatal("Open succeeded with a negative MaxFileSize")
	}
	if !strings.Contains(err.Error(), "MaxFileSize") {
		t.Errorf("error %q does not mention MaxFileSize", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("Open created the directory before refusing the options (Stat: %v)", err)
	}
}

// Files left by a compaction or by hand: the numbers need not be
// consecutive, and the store carries on from the highest.
func TestOpenAcceptsGapsInTheNumbers(t *testing.T) {
	dir := t.TempDir()
	write := func(number int, records ...[]byte) {
		t.Helper()
		content := slices.Concat(append([][]byte{fileHeader}, records...)...)
		if err := os.WriteFile(filepath.Join(dir, fileName(number)), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(2, rawRecord(0, "a", "from 2"), rawRecord(0, "b", "from 2"))
	write(5, rawRecord(0, "a", "from 5"), rawRecord(1, "b", ""))
	write(12, rawRecord(0, "c", "from 12"))

	db := mustOpenWith(t, dir, 41)
	wantState(t, db, map[string]string{"a": "from 5", "c": "from 12"})
	mustPut(t, db, "d", "1") // takes file 12 to exactly 41 bytes
	mustPut(t, db, "e", "2") // does not
	mustClose(t, db)

	// The files written by hand had no hint files. Open wrote them for
	// the two it had to scan, and the store for the one it filled and
	// closed.
	want := []string{fileName(2), hintName(2), fileName(5), hintName(5), fileName(12), hintName(12), fileName(13)}
	if got := dirNames(t, dir); !slices.Equal(got, want) {
		t.Fatalf("the store directory holds %q, want %q", got, want)
	}
	wantRecords(t, filepath.Join(dir, fileName(12)), []record{putRecord("c", "from 12"), putRecord("d", "1")})
	wantRecords(t, filepath.Join(dir, fileName(13)), []record{putRecord("e", "2")})
	for _, number := range []int{2, 5, 12} {
		wantHint(t, dir, number)
	}
}

func TestOpenIgnoresFilesThatAreNotDataFiles(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 30)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	mustClose(t, db)

	strays := []string{
		"notes.txt", "000007.hint", "000001.hint.bak", "000002.data.bak", ".data",
		// Not quite the temporary names that Open removes.
		"000003.tmp", "3.data.tmp", "000003.data.tmp.bak", "000003.hint.tmp2", "000000.hint.tmp", ".data.tmp",
		"3.data", "0000003.data", "000000.data", "-00001.data", "+00003.data", "00003a.data", "000003.DATA",
	}
	for _, name := range strays {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("not a data file"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	before := readDir(t, dir)
	if err := os.Mkdir(filepath.Join(dir, "subdir"), 0o755); err != nil {
		t.Fatal(err)
	}

	db = mustOpenWith(t, dir, 30)
	wantState(t, db, map[string]string{"k1": "v1", "k2": "v2"})
	mustPut(t, db, "k3", "v3")
	mustClose(t, db)

	for _, name := range append(strays, fileName(1), fileName(2)) {
		if !bytes.Equal(mustReadFile(t, filepath.Join(dir, name)), before[name]) {
			t.Errorf("%s was changed", name)
		}
	}
	wantRecords(t, filepath.Join(dir, fileName(3)), []record{putRecord("k3", "v3")})
}

// threeFiles writes a store of three data files with three, three and two
// records, and returns its directory and the records.
func threeFiles(t *testing.T) (dir string, records []record) {
	t.Helper()
	dir = t.TempDir()
	db := mustOpenWith(t, dir, 64)
	records = []record{
		putRecord("k1", "v1"), putRecord("k2", "v2"), putRecord("k3", "v3"),
		putRecord("k1", "v4"), tombstone("k2"), putRecord("k4", "v5"),
		putRecord("k5", "v6"), tombstone("k3"),
	}
	for _, r := range records {
		if r.tombstone {
			mustDelete(t, db, string(r.key))
		} else {
			mustPut(t, db, string(r.key), string(r.value))
		}
	}
	mustClose(t, db)
	// The second file's tombstone is two bytes shorter than a put.
	wantFiles(t, dir, records[0:3], records[3:6], records[6:8])
	return dir, records
}

// Only the newest file can end in a torn write. An older file that is cut
// short or damaged, even in its last record, makes Open fail when Open has
// to scan it, which it does when the file has no hint file.
//
// With its hint file Open does not read the records of an older file. It
// still fails for a file that is shorter than its hint file says, or that
// has another file header. A record that only fails its checksum is found
// when Get reads it, and not at all if the store no longer needs it.
func TestOpenFailsOnDamageInAnOlderFile(t *testing.T) {
	const cut = "its end is missing"
	tests := []struct {
		name   string
		file   int
		damage func(content []byte) []byte
		want   string // must appear in the error when the file is scanned

		// With the hint file: what must appear in the error, or if Open
		// succeeds, the keys whose values cannot be read.
		wantWithHint string
		unreadable   []string
	}{
		{"last byte missing", 1, func(c []byte) []byte { return c[:len(c)-1] }, "offset 39", cut, nil},
		{"last record cut in its header", 2, func(c []byte) []byte { return c[:5+17+15+4] }, "offset 37", cut, nil},
		// The last record of the first file is the put of k3, which the
		// third file deletes.
		{"last record fails its checksum", 1, func(c []byte) []byte { c[len(c)-1] ^= 1; return c }, "offset 39", "", nil},
		// The first record of the second file is the newest put of k1.
		{"first record fails its checksum", 2, func(c []byte) []byte { c[5+13] ^= 1; return c }, "offset 5:", "", []string{"k1"}},
		{"only a header", 1, func(c []byte) []byte { return c[:5] }, "", cut, nil},
		{"empty", 2, func(c []byte) []byte { return nil }, "file header", cut, nil},
		{"header cut short", 1, func(c []byte) []byte { return c[:3] }, "file header", cut, nil},
		{"wrong magic", 2, func(c []byte) []byte { c[0] = 'X'; return c }, "magic", "magic", nil},
		{"unknown version", 1, func(c []byte) []byte { c[4] = 2; return c }, "version 2", "version 2", nil},
	}
	for _, test := range tests {
		damaged := func(t *testing.T) (dir, path string, records []record) {
			t.Helper()
			dir, records = threeFiles(t)
			path = filepath.Join(dir, fileName(test.file))
			if err := os.WriteFile(path, test.damage(mustReadFile(t, path)), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir, path, records
		}
		wantError := func(t *testing.T, dir string, mentions ...string) {
			t.Helper()
			before := readDir(t, dir)
			db, err := minikv.Open(dir, nil)
			if err == nil {
				db.Close()
				t.Fatal("Open succeeded")
			}
			for _, want := range mentions {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q does not mention %q", err, want)
				}
			}
			wantDirUnchanged(t, dir, before)
		}

		t.Run(test.name+"/scanned", func(t *testing.T) {
			dir, path, records := damaged(t)
			if err := os.Remove(filepath.Join(dir, hintName(test.file))); err != nil {
				t.Fatal(err)
			}
			if test.name != "only a header" {
				wantError(t, dir, path, test.want)
				return
			}
			// Not damage: the file is whole, it just has no records.
			// Open writes it a hint file that says so.
			wantOpens(t, dir, replayRecords(records[3:]))
			if entries, size := readHint(t, filepath.Join(dir, hintName(test.file))); len(entries) != 0 || size != 5 {
				t.Fatalf("the hint file has %d entries for a data file of %d bytes, want none and 5", len(entries), size)
			}
		})

		t.Run(test.name+"/with its hint file", func(t *testing.T) {
			dir, path, records := damaged(t)
			if test.wantWithHint != "" {
				wantError(t, dir, path, test.wantWithHint)
				return
			}
			before := readDir(t, dir)
			db := mustOpen(t, dir)
			want := replayRecords(records)
			var keys []string
			for key := range want {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			wantKeys(t, db, keys...)
			for _, key := range keys {
				if slices.Contains(test.unreadable, key) {
					wantGetError(t, db, key, fileName(test.file), "corrupt record")
				} else {
					wantValue(t, db, key, want[key])
				}
			}
			mustClose(t, db)
			wantDirUnchanged(t, dir, before)
		})
	}
}

// TestTornWriteInNewestOfSeveralFiles cuts the newest of three files at
// every length. The store must open with the records of the older files
// and the complete ones of the newest, and leave the older files alone.
func TestTornWriteInNewestOfSeveralFiles(t *testing.T) {
	source, records := threeFiles(t)
	files := readDir(t, source)
	newest := files[fileName(3)]
	starts := []int{5, 5 + 17, len(newest)} // of the two records in the newest file

	for length := 0; length <= len(newest); length++ {
		complete := 0
		for complete < 2 && starts[complete+1] <= length {
			complete++
		}
		want := replayRecords(records[:6+complete])

		dir := t.TempDir()
		for name, content := range files {
			if name == fileName(3) {
				content = content[:length]
			}
			if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
				t.Fatal(err)
			}
		}

		db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: 64})
		if err != nil {
			t.Fatalf("cut at %d bytes: Open: %v", length, err)
		}
		wantState(t, db, want)
		wantFiles(t, dir, records[0:3], records[3:6], records[6:6+complete])

		mustPut(t, db, "k9", "v9")
		mustClose(t, db)
		want["k9"] = "v9"
		db = mustOpenWith(t, dir, 64)
		wantState(t, db, want)
		mustClose(t, db)
		wantFiles(t, dir, records[0:3], records[3:6], append(slices.Clone(records[6:6+complete]), putRecord("k9", "v9")))
		for _, name := range []string{fileName(1), fileName(2)} {
			if !bytes.Equal(mustReadFile(t, filepath.Join(dir, name)), files[name]) {
				t.Fatalf("cut at %d bytes: %s changed", length, name)
			}
		}
	}
}

// TestAgainstMapAcrossFiles runs the model test with a limit that spreads
// the records over many files, closing and reopening at random moments,
// then checks that the files together hold exactly the puts and deletes
// that were made, in order.
func TestAgainstMapAcrossFiles(t *testing.T) {
	const limit = 4000
	dir := t.TempDir()
	reopen := func(db *minikv.DB) *minikv.DB {
		t.Helper()
		mustClose(t, db)
		return mustOpenWith(t, dir, limit)
	}

	db, writes := runAgainstMap(t, mustOpenWith(t, dir, limit), reopen)
	mustClose(t, db)

	got, files := allRecords(t, dir)
	if files < 100 {
		t.Fatalf("the store has only %d data files", files)
	}
	if len(got) != len(writes) {
		t.Fatalf("the data files hold %d records, want %d", len(got), len(writes))
	}
	for i := range writes {
		if !bytes.Equal(got[i].key, writes[i].key) || !bytes.Equal(got[i].value, writes[i].value) || got[i].tombstone != writes[i].tombstone {
			t.Fatalf("record %d is %v, want %v", i, got[i], writes[i])
		}
	}
	for _, name := range dataFileNames(t, dir) {
		if size := len(mustReadFile(t, filepath.Join(dir, name))); size > limit {
			t.Fatalf("%s is %d bytes, over the limit of %d", name, size, limit)
		}
	}
}

// wantFullFileAndStartedFile checks that dir holds 000001.data with the
// records k1 and k2 and its hint file, and 000002.data with exactly the
// bytes of started, which are those of a file that has no record yet.
func wantFullFileAndStartedFile(t *testing.T, dir string, started []byte) {
	t.Helper()
	if got, want := dirNames(t, dir), []string{fileName(1), hintName(1), fileName(2)}; !slices.Equal(got, want) {
		t.Fatalf("the store directory holds %q, want %q", got, want)
	}
	wantRecords(t, filepath.Join(dir, fileName(1)), []record{putRecord("k1", "v1"), putRecord("k2", "v2")})
	wantHint(t, dir, 1)
	if got := mustReadFile(t, filepath.Join(dir, fileName(2))); !bytes.Equal(got, started) {
		t.Fatalf("%s holds % x, want % x", fileName(2), got, started)
	}
}

// When the header of the next data file cannot be written, as on a disk
// that is full, the write that needed the file fails and the store holds
// what it held. The file stays, as the newest and without a header or with
// a part of one, and the next write completes it and goes there: it does
// not fail because the file exists, and no third file is started. A store
// that is open for reading only next to it follows all of that.
func TestHeaderOfTheNextDataFileThatCannotBeWritten(t *testing.T) {
	header := []byte("MKVD\x01")
	full := errors.New("the disk is full, says the test")
	for written := 0; written <= len(header); written++ {
		for _, stuck := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d bytes written, stuck %v", written, stuck), func(t *testing.T) {
				dir := t.TempDir()
				db := mustOpenWith(t, dir, 39) // two records of 17 bytes
				mustPut(t, db, "k1", "v1")
				mustPut(t, db, "k2", "v2")
				want := map[string]string{"k1": "v1", "k2": "v2"}
				reader := mustOpenReadOnly(t, dir)
				defer reader.Close()

				// What the write of the header leaves in the file when
				// it cannot be taken out again.
				var left []byte
				if stuck {
					left = header[:written]
				}
				db.FailHeaders(func() *minikv.AppendFault {
					return &minikv.AppendFault{Err: full, Written: written, Stuck: stuck}
				})
				for try := 1; try <= 3; try++ {
					if len(left) == len(header) && try > 1 {
						// The header is whole and in the file.
						break
					}
					if err := db.Put([]byte("k3"), []byte("v3")); !errors.Is(err, full) {
						t.Fatalf("try %d: Put returned the error %v, want the one of the write of the header", try, err)
					}
					wantFullFileAndStartedFile(t, dir, left)
					wantState(t, db, want)
					wantState(t, reader, want)
					if v, err := db.Verify(); err != nil || len(v.Damage) != 0 || v.Files != 2 || v.Records != 2 {
						t.Fatalf("try %d: Verify returned %+v and the error %v, want 2 good records in 2 files", try, v, err)
					}
				}
				wantFreshReader(t, dir, want)

				db.FailHeaders(nil)
				mustPut(t, db, "k3", "v3")
				mustDelete(t, db, "k1")
				want = map[string]string{"k2": "v2", "k3": "v3"}
				wantState(t, db, want)
				wantState(t, reader, want)
				mustClose(t, db)
				wantFiles(t, dir,
					[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
					[]record{putRecord("k3", "v3"), tombstone("k1")})
				wantOpens(t, dir, want)
			})
		}
	}
}

// A store that is closed while the newest data file has no header, or a
// part of one, opens again as the store it was, and Open completes the
// header.
func TestReopenWithTheHeaderOfTheNewestFileMissing(t *testing.T) {
	full := errors.New("the disk is full, says the test")
	for _, test := range []struct {
		name  string
		fault minikv.AppendFault
		left  string
	}{
		{"no byte of it", minikv.AppendFault{Err: full, Written: 3}, ""},
		{"two bytes of it", minikv.AppendFault{Err: full, Written: 2, Stuck: true}, "MK"},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			db := mustOpenWith(t, dir, 39)
			mustPut(t, db, "k1", "v1")
			mustPut(t, db, "k2", "v2")
			db.FailHeaders(func() *minikv.AppendFault { return &test.fault })
			if err := db.Write(batchOf(putRecord("k3", "v3"), tombstone("k1"))); !errors.Is(err, full) {
				t.Fatalf("Write returned the error %v, want the one of the write of the header", err)
			}
			mustClose(t, db)
			wantFullFileAndStartedFile(t, dir, []byte(test.left))

			db = mustOpenWith(t, dir, 39)
			wantState(t, db, map[string]string{"k1": "v1", "k2": "v2"})
			mustWrite(t, db, putRecord("k3", "v3"), tombstone("k1"))
			mustClose(t, db)
			wantFiles(t, dir,
				[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
				asBatch(putRecord("k3", "v3"), tombstone("k1")))
			wantOpens(t, dir, map[string]string{"k2": "v2", "k3": "v3"})
		})
	}
}

// Once the next data file is in the directory, the one before it takes no
// more records, also when the header of the new one could not be written
// and a later record would still fit into the old one. A store that is
// open for reading only takes the new file to mean that the old one is
// complete, and would not see such a record.
func TestNoRecordGoesToAFullFileAfterTheNextWasStarted(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 60) // 5 + 17 + 17, and 21 to spare
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	reader := mustOpenReadOnly(t, dir)
	defer reader.Close()

	full := errors.New("the disk is full, says the test")
	db.FailHeaders(func() *minikv.AppendFault { return &minikv.AppendFault{Err: full} })
	if err := db.Put([]byte("k3"), []byte("a value of 22 bytes...")); !errors.Is(err, full) { // 37 bytes
		t.Fatalf("Put returned the error %v, want the one of the write of the header", err)
	}
	wantState(t, reader, map[string]string{"k1": "v1", "k2": "v2"})

	db.FailHeaders(nil)
	mustPut(t, db, "k4", "v4") // 17 bytes
	want := map[string]string{"k1": "v1", "k2": "v2", "k4": "v4"}
	wantState(t, db, want)
	wantState(t, reader, want)
	mustClose(t, db)
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
		[]record{putRecord("k4", "v4")})
}

// A merge while the newest data file has no header leaves that file as it
// is, and the next write completes it.
func TestMergeWithTheHeaderOfTheNewestFileMissing(t *testing.T) {
	dir := t.TempDir()
	db := mustOpenWith(t, dir, 39)
	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k1", "v2") // the first one can go
	full := errors.New("the disk is full, says the test")
	db.FailHeaders(func() *minikv.AppendFault { return &minikv.AppendFault{Err: full} })
	if err := db.Put([]byte("k2"), []byte("v2")); !errors.Is(err, full) {
		t.Fatalf("Put returned the error %v, want the one of the write of the header", err)
	}
	mustMerge(t, db)
	wantState(t, db, map[string]string{"k1": "v2"})
	if got := mustReadFile(t, filepath.Join(dir, fileName(2))); len(got) != 0 {
		t.Fatalf("%s holds % x after the merge, want nothing", fileName(2), got)
	}

	db.FailHeaders(nil)
	mustPut(t, db, "k2", "v2")
	mustClose(t, db)
	wantFiles(t, dir, []record{putRecord("k1", "v2")}, []record{putRecord("k2", "v2")})
	wantOpens(t, dir, map[string]string{"k1": "v2", "k2": "v2"})
}
