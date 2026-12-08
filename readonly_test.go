package minikv_test

import (
	"bytes"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"minikv"
)

func mustOpenReadOnly(t *testing.T, dir string) *minikv.DB {
	t.Helper()
	db, err := minikv.Open(dir, &minikv.Options{ReadOnly: true})
	if err != nil {
		t.Fatalf("Open(%q) for reading only: %v", dir, err)
	}
	return db
}

// wantFreshReader opens the store in dir for reading only, checks that it
// holds exactly want, and closes it.
func wantFreshReader(t *testing.T, dir string, want map[string]string) {
	t.Helper()
	r := mustOpenReadOnly(t, dir)
	wantState(t, r, want)
	mustClose(t, r)
}

// countLoads makes the test count how often a store that is open for
// reading only reads all its files, until the test ends.
func countLoads(t *testing.T) (loads *int) {
	t.Helper()
	loads = new(int)
	old := minikv.SetReadOnlyLoadStep(func(read, of int) {
		if read == of {
			*loads++
		}
	})
	t.Cleanup(func() { minikv.SetReadOnlyLoadStep(old) })
	return loads
}

// A store can be opened for reading only while it is open for writing,
// more than once, and that changes nothing in its directory. Such a store
// reads what the writer wrote and refuses to write.
func TestReadOnlyOpenNextToAWriter(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 60)
	defer w.Close()
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	mustPut(t, w, "k3", "v3")
	mustDelete(t, w, "k1")
	mustWrite(t, w, putRecord("k4", "v4"), putRecord("k2", "v5"), tombstone("k3"))
	mustPut(t, w, "k6", "v6")
	want := map[string]string{"k2": "v5", "k4": "v4", "k6": "v6"}
	if files := len(dataFileNames(t, dir)); files < 3 {
		t.Fatalf("the store has %d data files, want 3 or more", files)
	}
	// Without one of the hint files, which a reader must not write.
	removeHints(t, dir, 1)
	before := readDir(t, dir)

	r := mustOpenReadOnly(t, dir)
	wantState(t, r, want)
	wantNotFound(t, r, "k1")
	wantScan(t, r, []byte("k3"), nil, pair{"k4", "v4"}, pair{"k6", "v6"})
	second := mustOpenReadOnly(t, dir)
	wantState(t, second, want)

	for name, err := range map[string]error{
		"Put":              r.Put([]byte("k9"), []byte("v9")),
		"Delete":           r.Delete([]byte("k2")),
		"Write":            r.Write(batchOf(putRecord("k8", "v8"), tombstone("k2"))),
		"Write of nothing": r.Write(new(minikv.Batch)),
		"Merge":            r.Merge(),
	} {
		if !errors.Is(err, minikv.ErrReadOnly) {
			t.Errorf("%s on a store that is open for reading only: %v, want ErrReadOnly", name, err)
		}
	}
	wantState(t, r, want)
	mustClose(t, r)
	mustClose(t, second)
	wantDirUnchanged(t, dir, before)

	if _, err := r.Get([]byte("k2")); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Get after Close: %v, want os.ErrClosed", err)
	}
	if err := r.Scan(nil, nil, func(key, value []byte) bool { return true }); !errors.Is(err, os.ErrClosed) {
		t.Errorf("Scan after Close: %v, want os.ErrClosed", err)
	}

	// The writer is not disturbed.
	mustPut(t, w, "k7", "v7")
	want["k7"] = "v7"
	wantState(t, w, want)
}

// A store that is open for reading only shows what the writer has written
// since it was opened: single records, batches, deletes, records in data
// files that did not exist yet, and what a later session of the writer
// adds.
func TestReadOnlySeesWhatTheWriterWrites(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 60)
	r := mustOpenReadOnly(t, dir) // of a store with nothing in it yet
	defer r.Close()
	wantState(t, r, map[string]string{})
	loads := countLoads(t)

	want := map[string]string{}
	mustPut(t, w, "k1", "v1")
	want["k1"] = "v1"
	wantState(t, r, want)
	mustPut(t, w, "k1", "v2")
	want["k1"] = "v2"
	wantState(t, r, want)
	mustPut(t, w, "k2", "v3") // starts 000002.data
	want["k2"] = "v3"
	wantState(t, r, want)
	mustDelete(t, w, "k1")
	delete(want, "k1")
	wantState(t, r, want)
	wantNotFound(t, r, "k1")
	mustWrite(t, w, putRecord("k3", "v4"), tombstone("k2"), putRecord("k4", "v5"), putRecord("k5", "v6"))
	delete(want, "k2")
	want["k3"], want["k4"], want["k5"] = "v4", "v5", "v6"
	wantState(t, r, want)

	// Several data files between two looks.
	files := len(dataFileNames(t, dir))
	for i := range 12 {
		key, value := fmt.Sprintf("n%d", i%7), fmt.Sprintf("%02d", i)
		mustPut(t, w, key, value)
		want[key] = value
	}
	mustDelete(t, w, "k4")
	delete(want, "k4")
	if grown := len(dataFileNames(t, dir)) - files; grown < 4 {
		t.Fatalf("the writer started %d data files, want 4 or more", grown)
	}
	wantState(t, r, want)
	wantScan(t, r, []byte("k"), []byte("l"), pair{"k3", "v4"}, pair{"k5", "v6"})

	// A new session of the writer.
	mustClose(t, w)
	wantState(t, r, want)
	w = mustOpenWith(t, dir, 60)
	defer w.Close()
	wantState(t, r, want)
	mustPut(t, w, "k1", "back")
	want["k1"] = "back"
	wantState(t, r, want)

	if *loads != 0 {
		t.Errorf("the reader read all its files again %d times, want it to follow the writer without that", *loads)
	}
}

// A read-only Open changes nothing, also where another Open would: it
// leaves a record that was cut short, left-over temporary files and a
// missing hint file as they are, and makes no lock file.
func TestReadOnlyOpenChangesNothing(t *testing.T) {
	dir, records := threeFiles(t)
	want := replayRecords(records)
	removeHints(t, dir, 2)
	newest := filepath.Join(dir, fileName(3))
	torn := rawRecords(asBatch(putRecord("x1", "y1"), putRecord("x2", "y2"), tombstone("k1"))...)
	whole := mustReadFile(t, newest)
	for name, content := range map[string][]byte{
		fileName(3):          slices.Concat(whole, torn[:len(torn)-4]),
		fileName(7) + ".tmp": []byte("left by a merge"),
		hintName(1) + ".tmp": []byte("left by a rollover"),
		"something-else.txt": []byte("not of the store"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, lockName)); err != nil {
		t.Fatal(err)
	}
	entries := func() int {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		return len(entries)
	}
	before, count := readDir(t, dir), entries()

	r := mustOpenReadOnly(t, dir)
	wantState(t, r, want)
	mustClose(t, r)
	wantDirUnchanged(t, dir, before)
	if got := entries(); got != count {
		t.Fatalf("the directory holds %d files after a read-only Open, and held %d", got, count)
	}

	// The next Open for writing is the one that repairs.
	w := mustOpenWith(t, dir, 64)
	defer w.Close()
	wantState(t, w, want)
	if got := mustReadFile(t, newest); len(got) != len(whole) {
		t.Fatalf("%s is %d bytes after Open, want the %d of its whole records", newest, len(got), len(whole))
	}
}

// A read-only Open does not make the directory, and fails without it.
func TestReadOnlyOpenNeedsTheDirectory(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing")
	db, err := minikv.Open(missing, &minikv.Options{ReadOnly: true})
	if err == nil {
		db.Close()
		t.Fatal("a read-only Open of a directory that does not exist succeeded")
	}
	if !strings.HasPrefix(err.Error(), "minikv: ") || !strings.Contains(err.Error(), missing) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("error %q, want one that starts with \"minikv: \", names the directory and says that it does not exist", err)
	}
	if _, err := os.Stat(missing); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the read-only Open made the directory (Stat: %v)", err)
	}
}

// wantEmpty checks that the store holds nothing, with every way of
// reading that there is.
func wantEmpty(t *testing.T, db *minikv.DB) {
	t.Helper()
	wantState(t, db, map[string]string{})
	wantNotFound(t, db, "k1")
	if keys := db.Keys(); len(keys) != 0 {
		t.Fatalf("Keys returned %q, want none", keys)
	}
	if err := db.Scan(nil, nil, func(key, value []byte) bool {
		t.Fatalf("Scan visited %q", key)
		return false
	}); err != nil {
		t.Fatalf("Scan: %v", err)
	}
}

// A directory that holds no data file is an empty store to a read-only
// Open, which leaves it as it is. When a writer makes a store there, the
// reader shows it, and follows that writer as one that was opened later.
func TestReadOnlyOpenBeforeThereIsAStore(t *testing.T) {
	dir := t.TempDir()
	// Not a file of a store, and not one that makes the directory one.
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("no store yet"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := readDir(t, dir)
	loads := countLoads(t)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	second := mustOpenReadOnly(t, dir)
	wantEmpty(t, r)
	wantEmpty(t, second)
	for name, err := range map[string]error{
		"Put":    r.Put([]byte("k1"), []byte("v1")),
		"Delete": r.Delete([]byte("k1")),
		"Write":  r.Write(batchOf(putRecord("k1", "v1"))),
		"Merge":  r.Merge(),
	} {
		if !errors.Is(err, minikv.ErrReadOnly) {
			t.Errorf("%s: %v, want ErrReadOnly", name, err)
		}
	}
	mustClose(t, second)
	wantDirUnchanged(t, dir, before)

	// The writer has made its first data file and written nothing.
	w := mustOpenWith(t, dir, 60)
	defer w.Close()
	wantEmpty(t, r)
	if *loads != 1 {
		t.Fatalf("the reader read the files %d times, want once, when the first data file was there", *loads)
	}

	mustPut(t, w, "k1", "v1")
	wantState(t, r, map[string]string{"k1": "v1"})
	mustWrite(t, w, putRecord("k2", "v2"), tombstone("k1"), putRecord("k3", "v3")) // 000002.data
	mustPut(t, w, "k4", "v4")
	want := map[string]string{"k2": "v2", "k3": "v3", "k4": "v4"}
	wantState(t, r, want)
	if files := len(dataFileNames(t, dir)); files < 2 || *loads != 1 {
		t.Fatalf("the store has %d data files, want 2 or more, and the reader read the files %d times, want once", files, *loads)
	}
	mustMerge(t, w)
	wantState(t, r, want)
	wantFreshReader(t, dir, want)
}

// The first data file that appears in the directory of a reader need not
// be 000001.data: a store that was merged can have any number as its
// lowest, and may be copied there.
func TestReadOnlyOpenBeforeAStoreWhoseFirstFileIsNotTheFirst(t *testing.T) {
	other := t.TempDir()
	w := mustOpen(t, other)
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	mustClose(t, w)

	dir := t.TempDir()
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantEmpty(t, r)
	if err := os.WriteFile(filepath.Join(dir, fileName(7)), mustReadFile(t, filepath.Join(other, fileName(1))), 0o644); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"k1": "v1", "k2": "v2"}
	wantState(t, r, want)

	// A writer goes on from that file, and the reader with it.
	w = mustOpenWith(t, dir, 60)
	defer w.Close()
	mustPut(t, w, "k3", "v3") // 000008.data
	mustDelete(t, w, "k1")
	delete(want, "k1")
	want["k3"] = "v3"
	wantState(t, r, want)
	wantNames(t, dir, fileName(7), hintName(7), fileName(8))
}

// A store whose data files are all taken away behind a reader is an empty
// one to it, and the reader shows the store that is made there next.
func TestReadOnlyWhenTheStoreIsTakenAway(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 60)
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	mustPut(t, w, "k3", "v3")
	mustPut(t, w, "k4", "v4") // 000002.data
	mustClose(t, w)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, map[string]string{"k1": "v1", "k2": "v2", "k3": "v3", "k4": "v4"})

	for _, name := range dirNames(t, dir) {
		if err := os.Remove(filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	wantEmpty(t, r)
	wantEmpty(t, r)

	w = mustOpen(t, dir)
	defer w.Close()
	mustPut(t, w, "k9", "v9")
	wantState(t, r, map[string]string{"k9": "v9"})
}

// TestReadOnlyFollowsAWriteByteByByte lets a data file grow one byte at a
// time, from nothing, as a reader may see it while the writer is in the
// middle of a write. After every byte, a store that has been open all
// along and one that is opened then must hold exactly the writes that are
// complete: no record before its last byte, and of a batch nothing before
// the last byte of its last record. So must one that was opened when the
// directory held no data file yet, which reads the files once for that.
func TestReadOnlyFollowsAWriteByteByByte(t *testing.T) {
	log := writeBatchLog(t)
	dir := t.TempDir()
	early := mustOpenReadOnly(t, dir)
	defer early.Close()
	wantState(t, early, map[string]string{})
	f, err := os.OpenFile(filepath.Join(dir, dataFileName), os.O_WRONLY|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, map[string]string{})
	loads := countLoads(t)
	wantState(t, early, map[string]string{})
	if *loads != 1 {
		t.Fatalf("the reader that was open before the data file read the files %d times when it was there, want once", *loads)
	}
	*loads = 0

	complete, shown := 0, 0
	for length := 1; length <= len(log.data); length++ {
		if _, err := f.Write(log.data[length-1 : length]); err != nil {
			t.Fatal(err)
		}
		for complete < len(log.writes) && log.starts[complete+1] <= length {
			complete++
		}
		want := replayRecords(slices.Concat(log.writes[:complete]...))
		wantState(t, r, want)
		wantState(t, early, want)
		if length%3 == 0 || complete != shown {
			wantFreshReader(t, dir, want)
			*loads--
		}
		shown = complete
		if t.Failed() {
			t.Fatalf("failed with %d bytes of the file written", length)
		}
	}
	if complete != len(log.writes) || *loads != 0 {
		t.Fatalf("%d of %d writes were complete at the end, and the reader read all its files again %d times", complete, len(log.writes), *loads)
	}
}

// The first records of a batch that the writer could not write whole and
// could not remove are in the file, and are not shown.
func TestReadOnlyDoesNotShowAWriteThatFailed(t *testing.T) {
	dir := t.TempDir()
	w := mustOpen(t, dir)
	mustPut(t, w, "k1", "v1")
	want := map[string]string{"k1": "v1"}
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, want)

	batch := []record{putRecord("k2", "v2"), tombstone("k1"), putRecord("k3", "v3")}
	w.FailAppends(func([]byte) *minikv.AppendFault {
		return &minikv.AppendFault{Err: errors.New("the disk is full, says the test"), Written: 32, Stuck: true}
	})
	if err := w.Write(batchOf(batch...)); err == nil {
		t.Fatal("the Write that was to fail succeeded")
	}
	if size := len(mustReadFile(t, filepath.Join(dir, dataFileName))); size != 22+32 {
		t.Fatalf("the data file is %d bytes, want the first two records of the batch in it", size)
	}
	wantState(t, r, want)
	wantFreshReader(t, dir, want)

	// The next session of the writer cuts them off and writes the batch.
	mustClose(t, w)
	w = mustOpen(t, dir)
	defer w.Close()
	wantState(t, r, want)
	mustWrite(t, w, batch...)
	want = map[string]string{"k2": "v2", "k3": "v3"}
	wantState(t, r, want)
	wantFreshReader(t, dir, want)
}

// A merge by the writer moves records and removes files. A store that is
// open for reading only goes on reading the right values: one that has
// read from the old files and one that has not, with the newest file it
// knows still the newest, and with that file merged away as well.
func TestReadOnlyAcrossAMerge(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 60)
	defer w.Close()
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	mustPut(t, w, "k3", "v3")
	mustPut(t, w, "k1", "v4")
	mustDelete(t, w, "k2")
	mustPut(t, w, "k5", "v5")
	mustPut(t, w, "k6", "v6")
	mustPut(t, w, "k7", "v7")
	want := map[string]string{"k1": "v4", "k3": "v3", "k5": "v5", "k6": "v6", "k7": "v7"}

	hasRead := mustOpenReadOnly(t, dir)
	defer hasRead.Close()
	wantState(t, hasRead, want)
	hasNotRead := mustOpenReadOnly(t, dir)
	defer hasNotRead.Close()
	loads := countLoads(t)

	names := dirNames(t, dir)
	mustMerge(t, w)
	if slices.Equal(dirNames(t, dir), names) {
		t.Fatal("the merge changed no file")
	}
	for _, r := range []*minikv.DB{hasRead, hasNotRead} {
		wantState(t, r, want)
		wantNotFound(t, r, "k2")
	}
	if *loads != 2 {
		t.Errorf("the two readers read all their files again %d times after the merge, want once each", *loads)
	}

	// On to new files, past the newest one that the readers know, and
	// all of those merged before they look again.
	for i := range 9 {
		key, value := fmt.Sprintf("n%d", i%4), fmt.Sprintf("%02d", i)
		mustPut(t, w, key, value)
		want[key] = value
	}
	mustDelete(t, w, "k3")
	mustDelete(t, w, "n1")
	delete(want, "k3")
	delete(want, "n1")
	mustMerge(t, w)
	for _, r := range []*minikv.DB{hasRead, hasNotRead} {
		wantState(t, r, want)
		wantNotFound(t, r, "k3")
		wantNotFound(t, r, "n1")
	}
	wantFreshReader(t, dir, want)
}

// A merge at the worst moments for a store that is open for reading only.
//
// In the first case it comes when the reader has just seen that there was
// none, and before it reads the record. Nothing tells the reader of the
// merge then but the record that is no longer where its index has it.
//
// In the second the writer has gone on to other files, and the merge comes
// when the reader has read the newest file that it knows and is about to
// open the next. That is a merged file now, without the delete of k1 that
// the file of that number held, and the reader still has the old file with
// k1 open.
func TestReadOnlyWhenAMergeComesBetweenTheLookAndTheRead(t *testing.T) {
	for _, writerMovedOn := range []bool{false, true} {
		t.Run(fmt.Sprintf("writer moved on %v", writerMovedOn), func(t *testing.T) {
			dir := t.TempDir()
			w := mustOpenWith(t, dir, 60)
			defer w.Close()
			mustPut(t, w, "k1", "v1")
			mustPut(t, w, "k2", "v2")
			mustPut(t, w, "k3", "v3")
			mustPut(t, w, "k2", "v4") // 000002.data
			mustPut(t, w, "k5", "v5")
			want := map[string]string{"k1": "v1", "k2": "v4", "k3": "v3", "k5": "v5"}
			r := mustOpenReadOnly(t, dir)
			defer r.Close()

			if writerMovedOn {
				wantState(t, r, want) // and r has both files open
				mustPut(t, w, "k6", "v6")
				mustDelete(t, w, "k1") // 000003.data
				for i := range 7 {
					key, value := fmt.Sprintf("n%d", i), fmt.Sprintf("%02d", i)
					mustPut(t, w, key, value)
					want[key] = value
				}
				want["k6"] = "v6"
				delete(want, "k1")
			}

			loads := countLoads(t)
			merged := false
			at := minikv.StepLooked
			if writerMovedOn {
				at = minikv.StepFollowed
			}
			old := minikv.SetCatchUpStep(func(step string) {
				if step == at && !merged {
					merged = true
					first := mustReadFile(t, filepath.Join(dir, fileName(1)))
					mustMerge(t, w)
					if bytes.Equal(mustReadFile(t, filepath.Join(dir, fileName(1))), first) {
						t.Fatal("the merge did not change the first data file")
					}
				}
			})
			defer minikv.SetCatchUpStep(old)

			if writerMovedOn {
				wantNotFound(t, r, "k1")
			} else {
				wantValue(t, r, "k3", "v3")
			}
			if !merged || *loads != 1 {
				t.Fatalf("merged: %v, and the reader read all its files again %d times, want once", merged, *loads)
			}
			wantState(t, r, want)
		})
	}
}

// The writer fills the newest file that the reader knows and starts the
// next one just when the reader has read that file to its end and has not
// yet looked for the next. The reader must not go on to the next file
// without what was added to the first in the meantime, and it need not
// read the store again for it. The file is not the lowest one of the
// store, which is the one a reader looks at for a merge.
func TestReadOnlyWhenTheWriterStartsAFileBetweenTheLooks(t *testing.T) {
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 60)
	defer w.Close()
	mustPut(t, w, "a1", "v1")
	mustPut(t, w, "a2", "v2")
	mustPut(t, w, "a3", "v3")
	mustPut(t, w, "k1", "v1") // 000002.data
	want := map[string]string{"a1": "v1", "a2": "v2", "a3": "v3", "k1": "v1"}
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, want)

	loads := countLoads(t)
	wrote := false
	old := minikv.SetCatchUpStep(func(step string) {
		if step == minikv.StepFollowed && !wrote {
			wrote = true
			mustPut(t, w, "k2", "v2")
			mustDelete(t, w, "k1")
			mustPut(t, w, "k3", "v3") // 000003.data
			delete(want, "k1")
			want["k2"], want["k3"] = "v2", "v3"
		}
	})
	defer minikv.SetCatchUpStep(old)
	wantNotFound(t, r, "k1")
	if !wrote {
		t.Fatal("the writer did not get to write")
	}
	wantState(t, r, want)
	if *loads != 0 {
		t.Errorf("the reader read all its files again %d times, want it to follow the writer without that", *loads)
	}
	wantFiles(t, dir,
		[]record{putRecord("a1", "v1"), putRecord("a2", "v2"), putRecord("a3", "v3")},
		[]record{putRecord("k1", "v1"), putRecord("k2", "v2"), tombstone("k1")},
		[]record{putRecord("k3", "v3")})
}

// The writer starts a new data file only when the one before is complete.
// A file that ends in half a record and is no longer the newest is damaged,
// as it is for Open, and a reader that has waited for the rest of that
// record says so when the next file appears, and does not pass over it.
func TestReadOnlyWhenAFileThatIsNoLongerTheNewestEndsInHalfARecord(t *testing.T) {
	dir := t.TempDir()
	w := mustOpen(t, dir)
	mustPut(t, w, "k1", "v1")
	mustClose(t, w)
	other := t.TempDir()
	w = mustOpen(t, other)
	mustPut(t, w, "k2", "v2")
	mustClose(t, w)
	next, err := os.ReadFile(filepath.Join(other, fileName(1)))
	if err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, fileName(1))
	f, err := os.OpenFile(first, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(next[5 : 5+9]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, map[string]string{"k1": "v1"})
	if err := os.WriteFile(filepath.Join(dir, fileName(2)), next, 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		for _, key := range []string{"k1", "k2"} {
			_, err := r.Get([]byte(key))
			if err == nil || errors.Is(err, minikv.ErrNotFound) ||
				!strings.Contains(err.Error(), first) || !strings.Contains(err.Error(), "incomplete or corrupt record at offset 22") {
				t.Fatalf("Get(%q): %v, want an error that names %s and the record at offset 22", key, err, first)
			}
		}
	}
	if db, err := minikv.Open(dir, &minikv.Options{ReadOnly: true}); err == nil {
		db.Close()
		t.Fatal("a second reader opened the store")
	}
}

// A newest data file that is cut by hand behind the back of a store that
// has read it, which is how a damaged end is repaired, makes that store
// read the files again: it shows what is left.
func TestReadOnlyAfterTheNewestFileIsCut(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	w := mustOpen(t, dir)
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	mustPut(t, w, "k1", "v3")
	mustClose(t, w)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	wantState(t, r, map[string]string{"k1": "v3", "k2": "v2"})

	if err := os.Truncate(path, 5+17); err != nil {
		t.Fatal(err)
	}
	wantState(t, r, map[string]string{"k1": "v1"})
	wantNotFound(t, r, "k2")
}

// A file that a merge removes gives its place on the disk to a file that
// is made later, and on many systems its number there as well, by which
// one file is told from another. After two merges the first data file can
// so look like the file that a reader saw before both. The reader must
// still see that it is another, by its size and the time it was written:
// also if that file was the newest and still growing when the reader
// first read it, and the reader has followed the writer past it since.
func TestReadOnlyTellsAMergedFileFromTheOneThatWasThere(t *testing.T) {
	for _, test := range []struct {
		name      string
		wasNewest bool
	}{
		{"the first of two files", false},
		{"the file that was the newest", true},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			w := mustOpenWith(t, dir, 160)
			want := map[string]string{"ka": "va"}
			for i := 1; i <= 9; i++ {
				key, value := fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i)
				mustPut(t, w, key, value)
				want[key] = value
			}
			var r *minikv.DB
			if test.wasNewest {
				r = mustOpenReadOnly(t, dir)
				defer r.Close()
			}
			mustPut(t, w, "ka", "va") // 000002.data
			if files := len(dataFileNames(t, dir)); files != 2 {
				t.Fatalf("the store has %d data files, want 2", files)
			}
			if test.wasNewest {
				// The reader goes on to the second file. It reads no value
				// from the first, which would keep that file open, and a
				// file that is open keeps its place on the disk.
				wantNotFound(t, r, "kb")
			}
			mustClose(t, w)
			// The newest file takes all that follows, so that it stays the
			// newest and nothing but the first file tells the reader of a
			// merge.
			w = mustOpenWith(t, dir, 4000)
			defer w.Close()
			first := filepath.Join(dir, fileName(1))
			seen, err := os.Stat(first)
			if err != nil {
				t.Fatal(err)
			}
			if !test.wasNewest {
				r = mustOpenReadOnly(t, dir)
				defer r.Close()
			}
			loads := countLoads(t)

			same := false
			for round := 0; round < 8 && !same; round++ {
				// One more record of the first file is out of date, and
				// the others change places. Its last record stays.
				key, value := fmt.Sprintf("k%d", 1+round), fmt.Sprintf("%02d", round)
				mustPut(t, w, key, value)
				want[key] = value
				mustMerge(t, w)
				now, err := os.Stat(first)
				if err != nil {
					t.Fatal(err)
				}
				same = round > 0 && os.SameFile(seen, now)
			}
			if !same {
				t.Skip("this filesystem did not give a merged file the place of the file that the reader saw")
			}
			wantState(t, r, want)
			if *loads != 1 {
				t.Fatalf("the reader read all its files again %d times, want once", *loads)
			}
		})
	}
}

// TestReadOnlyAtEveryStepOfAMerge stops merges of random stores after
// every change they make to the directory. At each one, a store that is
// open for reading only must hold what the writer holds, no key more and
// none less: one that has been open since before the merge, and one that
// is opened at that moment.
func TestReadOnlyAtEveryStepOfAMerge(t *testing.T) {
	steps, reloads := 0, 0
	for seed := range uint64(6) {
		rng := rand.New(rand.NewPCG(seed, 7))
		dir := t.TempDir()
		w := mustOpenWith(t, dir, 60)
		want := make(map[string]string)
		fill := func(writes int) {
			for range writes {
				key := fmt.Sprintf("k%d", rng.IntN(12))
				if rng.IntN(3) == 0 {
					mustDelete(t, w, key)
					delete(want, key)
				} else {
					value := fmt.Sprintf("%02d", rng.IntN(100))
					mustPut(t, w, key, value)
					want[key] = value
				}
			}
		}
		fill(60)
		r := mustOpenReadOnly(t, dir)
		wantState(t, r, want)
		fill(20) // the newest file that r knows is merged too

		loads := countLoads(t)
		w.AfterMergeStep(func(what string) {
			if what == minikv.StepSyncedNewest || what == minikv.StepSyncedDir {
				return
			}
			steps++
			wantState(t, r, want)
			wantFreshReader(t, dir, want)
			*loads--
			if t.Failed() {
				t.Fatalf("seed %d: failed after the merge %s", seed, what)
			}
		})
		mustMerge(t, w)
		wantState(t, r, want)
		reloads += *loads
		mustClose(t, r)
		mustClose(t, w)
	}
	if steps < 60 || reloads < 6 {
		t.Fatalf("the merges made %d steps, and the readers read all their files again %d times", steps, reloads)
	}
}

// A merge that changes the files while a read-only Open reads them makes
// it read them again, so that it does not put files of before and after
// together: here the first data file as it was, with k1 in it, and the
// second as the merge left it, without the delete of k1. New records and
// new data files do not make it read again.
func TestReadOnlyOpenWhileTheFilesChange(t *testing.T) {
	for _, mergeAfter := range []int{1, 2, 3} {
		t.Run(fmt.Sprintf("merge after %d files", mergeAfter), func(t *testing.T) {
			dir := t.TempDir()
			w := mustOpenWith(t, dir, 60)
			defer w.Close()
			mustPut(t, w, "k1", "v1")
			mustPut(t, w, "k2", "v2")
			mustPut(t, w, "k3", "v3")
			mustDelete(t, w, "k1") // 000002.data
			mustPut(t, w, "k4", "v4")
			mustPut(t, w, "k5", "v5")
			mustPut(t, w, "k6", "v6") // 000003.data
			want := map[string]string{"k2": "v2", "k3": "v3", "k4": "v4", "k5": "v5", "k6": "v6"}
			wantFiles(t, dir,
				[]record{putRecord("k1", "v1"), putRecord("k2", "v2"), putRecord("k3", "v3")},
				[]record{tombstone("k1"), putRecord("k4", "v4"), putRecord("k5", "v5")},
				[]record{putRecord("k6", "v6")})

			loads, merged := 0, false
			old := minikv.SetReadOnlyLoadStep(func(read, of int) {
				if read == mergeAfter && !merged {
					merged = true
					mustMerge(t, w)
				}
				if read == of {
					loads++
				}
			})
			r := mustOpenReadOnly(t, dir)
			minikv.SetReadOnlyLoadStep(old)
			defer r.Close()
			if !merged || loads != 2 {
				t.Fatalf("the Open read the files %d times (merged: %v), want twice: a merge changed them the first time", loads, merged)
			}
			wantState(t, r, want)
			wantNotFound(t, r, "k1")
		})
	}

	dir := t.TempDir()
	w := mustOpenWith(t, dir, 60)
	defer w.Close()
	mustPut(t, w, "k1", "v1")
	mustPut(t, w, "k2", "v2")
	want := map[string]string{"k1": "v1", "k2": "v2"}
	loads := 0
	old := minikv.SetReadOnlyLoadStep(func(read, of int) {
		if read == of {
			if loads++; loads == 1 {
				for i := range 9 {
					key, value := fmt.Sprintf("n%d", i), fmt.Sprintf("%02d", i)
					mustPut(t, w, key, value)
					want[key] = value
				}
			}
		}
	})
	r := mustOpenReadOnly(t, dir)
	minikv.SetReadOnlyLoadStep(old)
	defer r.Close()
	if loads != 1 {
		t.Fatalf("the Open read the files %d times, want once: the writer only added to them", loads)
	}
	if files := len(dataFileNames(t, dir)); files < 4 {
		t.Fatalf("the writer has only %d data files", files)
	}
	wantState(t, r, want)
}

// A record that is damaged is an error of Get in a store that is open for
// reading only as in any other, for that key alone, and the store does not
// read all its files again for it: they are the files they were.
func TestReadOnlyGetOfADamagedRecord(t *testing.T) {
	w, dir := openTwoFileStore(t)
	defer w.Close()
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	loads := countLoads(t)

	// Damage that does not show in the time of the file's last change.
	older := filepath.Join(dir, fileName(1))
	info, err := os.Stat(older)
	if err != nil {
		t.Fatal(err)
	}
	writeAt(t, older, 22+13+3, []byte("X"))
	if err := os.Chtimes(older, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		wantGetError(t, r, "k2", fileName(1), "offset 22", "checksum")
		wantValue(t, r, "k1", "v1")
		wantValue(t, r, "k3", "v3")
	}
	if *loads != 0 {
		t.Fatalf("the reader read all its files again %d times", *loads)
	}

	// Damage that Open reads is an error of the read-only Open too, and
	// it leaves the file alone as well.
	newest := filepath.Join(dir, fileName(2))
	mustPut(t, w, "k4", "v4")
	writeAt(t, newest, 5+13+3, []byte("X"))
	before := readDir(t, dir)
	db, err := minikv.Open(dir, &minikv.Options{ReadOnly: true})
	if err == nil {
		db.Close()
		t.Fatal("a read-only Open of a store with a damaged record in its newest file succeeded")
	}
	for _, mention := range []string{newest, "corrupt record at offset 5"} {
		if !strings.Contains(err.Error(), mention) {
			t.Fatalf("error %q does not mention %q", err, mention)
		}
	}
	wantDirUnchanged(t, dir, before)
	// The store that was open already had read that record, and reads on
	// behind it: for that one it is a damaged record like the other.
	wantValue(t, r, "k4", "v4")
	wantGetError(t, r, "k3", fileName(2), "offset 5", "checksum")
}

// versionKey and version are the keys and values of the tests that read
// while a writer writes: every value is the number of the write that put
// it.
func versionKey(i int) []byte { return []byte(fmt.Sprintf("key-%02d", i)) }
func version(v int) []byte    { return []byte(fmt.Sprintf("%08d", v)) }

// A writer puts the same new value under every key with one batch, over
// and over, in one goroutine, while a store that is open for reading only
// scans in another. Every scan must find all the keys with one and the
// same value, never a part of a batch, never an older one than the scan
// before, and never an older one than the last write that had returned
// when the scan began.
func TestReadOnlyScansWhileAWriterWritesBatches(t *testing.T) {
	const keys, writes = 8, 3000
	dir := t.TempDir()
	w := mustOpenWith(t, dir, 4000)
	defer w.Close()
	writeAll := func(v int) error {
		var b minikv.Batch
		for i := range keys {
			b.Put(versionKey(i), version(v))
		}
		return w.Write(&b)
	}
	if err := writeAll(0); err != nil {
		t.Fatal(err)
	}
	r := mustOpenReadOnly(t, dir)
	defer r.Close()

	// written is the number of the last write that has returned.
	var written atomic.Int64
	done := make(chan error, 1)
	go func() {
		for v := 1; v <= writes; v++ {
			if err := writeAll(v); err != nil {
				done <- err
				return
			}
			written.Store(int64(v))
		}
		done <- nil
	}()

	scan := func() int {
		var values []string
		if err := r.Scan(nil, nil, func(key, value []byte) bool {
			values = append(values, string(value))
			return true
		}); err != nil {
			t.Fatalf("Scan: %v", err)
		}
		if len(values) != keys || len(slices.Compact(slices.Clone(values))) != 1 {
			t.Fatalf("a scan found the values %q, want %d that are the same", values, keys)
		}
		v, err := strconv.Atoi(values[0])
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	last, scans, distinct := 0, 0, 0
	for running := true; running; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("the writer: %v", err)
			}
			running = false
		default:
		}
		returned := int(written.Load())
		v := scan()
		if v < last {
			t.Fatalf("a scan found the values of write %d after one that found those of write %d", v, last)
		}
		if v < returned {
			t.Fatalf("a scan found the values of write %d when write %d had returned before it began", v, returned)
		}
		if v > last {
			distinct++
		}
		last, scans = v, scans+1
	}
	if last != writes {
		t.Fatalf("the last scan found the values of write %d, want %d", last, writes)
	}
	if files := len(dataFileNames(t, dir)); files < 50 {
		t.Fatalf("the writer filled only %d data files", files)
	}
	t.Logf("%d scans, which found %d different writes", scans, distinct)
}

// A writer puts, deletes and merges in one goroutine while a store that is
// open for reading only reads in another. No Get may fail, none may find a
// value that is older than one the reader found before under that key, and
// in the end the reader must hold what the writer holds.
func TestReadOnlyGetsWhileAWriterWritesAndMerges(t *testing.T) {
	const keys, writes = 40, 3000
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
	loads := countLoads(t)

	done := make(chan error, 1)
	go func() {
		rng := rand.New(rand.NewPCG(3, 4))
		for v := 1; v <= writes; v++ {
			var err error
			switch n := rng.IntN(100); {
			case n == 0:
				err = w.Merge()
			case n < 20:
				// A key that is gone for a moment.
				key := versionKey(rng.IntN(keys))
				if err = w.Delete(key); err == nil {
					err = w.Put(key, version(v))
				}
			case n < 50:
				var b minikv.Batch
				for range 1 + rng.IntN(5) {
					b.Put(versionKey(rng.IntN(keys)), version(v))
				}
				err = w.Write(&b)
			default:
				err = w.Put(versionKey(rng.IntN(keys)), version(v))
			}
			if err != nil {
				done <- fmt.Errorf("write %d: %w", v, err)
				return
			}
		}
		done <- w.Merge()
	}()

	seen := make([]int, keys)
	gets, missing := 0, 0
	rng := rand.New(rand.NewPCG(5, 6))
	for running := true; running; {
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("the writer: %v", err)
			}
			running = false
		default:
		}
		for range 50 {
			i := rng.IntN(keys)
			value, err := r.Get(versionKey(i))
			gets++
			if errors.Is(err, minikv.ErrNotFound) {
				missing++ // between the delete and the put
				continue
			}
			if err != nil {
				t.Fatalf("Get(%s) after %d gets: %v", versionKey(i), gets, err)
			}
			v, err := strconv.Atoi(string(value))
			if err != nil || v < seen[i] {
				t.Fatalf("Get(%s) = %q after it was %08d (error %v)", versionKey(i), value, seen[i], err)
			}
			seen[i] = v
		}
	}
	for i := range keys {
		want, err := w.Get(versionKey(i))
		if err != nil {
			t.Fatal(err)
		}
		wantValue(t, r, string(versionKey(i)), string(want))
	}
	if *loads < 5 {
		t.Fatalf("the reader read all its files again only %d times: the merges did not get in its way", *loads)
	}
	t.Logf("%d gets, %d of them of a key that was deleted at that moment, and the reader read all its files again %d times", gets, missing, *loads)
}

// TestBatchesAgainstMapWithAReader runs the model test of batches with
// merges and reopens of the writer, and compares a store that is open for
// reading only with the map after every write as well. After every merge
// or reopen one more such store is opened and compared.
func TestBatchesAgainstMapWithAReader(t *testing.T) {
	const limit = 600
	dir := t.TempDir()
	w := mustOpenWith(t, dir, limit)
	r := mustOpenReadOnly(t, dir)
	defer r.Close()
	calls := 0
	step := func(db *minikv.DB) *minikv.DB {
		t.Helper()
		calls++
		if calls%3 != 0 {
			mustMerge(t, db)
		}
		if calls%3 != 1 {
			mustClose(t, db)
			db = mustOpenWith(t, dir, limit)
		}
		fresh := mustOpenReadOnly(t, dir)
		defer fresh.Close()
		for _, key := range db.Keys() {
			want, err := db.Get(key)
			if err != nil {
				t.Fatal(err)
			}
			wantValue(t, fresh, string(key), string(want))
		}
		if got, want := len(fresh.Keys()), len(db.Keys()); got != want {
			t.Fatalf("a store opened for reading only after step %d has %d keys, want %d", calls, got, want)
		}
		return db
	}

	w, _ = runBatchesAgainstMap(t, w, 2000, step, r)
	mustClose(t, w)
	if calls < 30 {
		t.Fatalf("only %d merges and reopens", calls)
	}
}
