package minikv_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"minikv"
)

// These tests see a sync through the function that the store calls before
// each one, which only tests set. They take the store at its word that the
// fsync follows: the call itself is not seen.

func mustOpenSyncing(t *testing.T, dir string, mode minikv.SyncMode, maxFileSize int64) *minikv.DB {
	t.Helper()
	db, err := minikv.Open(dir, &minikv.Options{Sync: mode, MaxFileSize: maxFileSize})
	if err != nil {
		t.Fatalf("Open(%q) with Sync %d and MaxFileSize %d: %v", dir, mode, maxFileSize, err)
	}
	return db
}

// countSyncs makes db count the syncs of its newest data file.
func countSyncs(db *minikv.DB) *atomic.Int64 {
	syncs := new(atomic.Int64)
	db.FailSyncs(func() error {
		syncs.Add(1)
		return nil
	})
	return syncs
}

// shortSyncInterval makes the stores that the test opens with SyncInterval
// sync every interval, where they would sync once a second.
func shortSyncInterval(t *testing.T, interval time.Duration) {
	old := minikv.SetSyncInterval(interval)
	t.Cleanup(func() { minikv.SetSyncInterval(old) })
}

// waitFor waits until done reports true, and fails the test if it does not
// within ten seconds.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !done(); time.Sleep(200 * time.Microsecond) {
		if time.Now().After(deadline) {
			t.Fatalf("after ten seconds, still not: %s", what)
		}
	}
}

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.Size()
}

func TestTheDefaultSyncIntervalIsOneSecond(t *testing.T) {
	old := minikv.SetSyncInterval(time.Second)
	if old != time.Second {
		minikv.SetSyncInterval(old)
		t.Fatalf("a store with SyncInterval syncs every %v, want every second", old)
	}
	if minikv.SyncInterval != 0 {
		t.Fatalf("SyncInterval is %d, want 0: the zero value of Options.Sync is the default", minikv.SyncInterval)
	}
}

// With SyncAlways, every Put, Delete and Write syncs once, after it has
// written and before it returns, and nothing else does until Close.
func TestSyncAlwaysSyncsEveryWrite(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	db := mustOpenSyncing(t, dir, minikv.SyncAlways, 0)
	if db.BackgroundSyncRuns() {
		t.Fatal("a store with SyncAlways syncs in the background")
	}
	var syncs int
	var sizeAtSync int64
	db.FailSyncs(func() error {
		syncs++
		sizeAtSync = fileSize(t, path)
		return nil
	})

	writes := []struct {
		name string
		do   func() error
		size int64
	}{
		{"Put", func() error { return db.Put([]byte("k1"), []byte("v1")) }, 17},
		{"Delete", func() error { return db.Delete([]byte("k1")) }, 15},
		{"Write of three", func() error {
			return db.Write(batchOf(putRecord("k2", "v2"), putRecord("k3", "v3"), tombstone("k2")))
		}, 17 + 17 + 15},
		{"Put again", func() error { return db.Put([]byte("k4"), []byte("v4")) }, 17},
	}
	want := fileSize(t, path)
	for i, write := range writes {
		if err := write.do(); err != nil {
			t.Fatalf("%s: %v", write.name, err)
		}
		if syncs != i+1 {
			t.Fatalf("after %s the store has synced %d times, want %d: once for each write", write.name, syncs, i+1)
		}
		if want += write.size; sizeAtSync != want {
			t.Fatalf("%s synced a data file of %d bytes, want %d: the sync comes after all of the write", write.name, sizeAtSync, want)
		}
	}

	// Nothing to sync in these.
	if err := db.Write(new(minikv.Batch)); err != nil {
		t.Fatal(err)
	}
	wantState(t, db, map[string]string{"k3": "v3", "k4": "v4"})
	time.Sleep(20 * time.Millisecond)
	if syncs != len(writes) {
		t.Fatalf("the store has synced %d times after %d writes", syncs, len(writes))
	}
	mustClose(t, db)
	if syncs != len(writes)+1 {
		t.Fatalf("Close made %d syncs, want 1", syncs-len(writes))
	}
}

// With SyncNever, a write does not sync and nothing syncs in the background.
// A data file is still synced when it is full, before the next one is
// started, and Close still syncs.
func TestSyncNeverLeavesItToRolloverAndClose(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	dir := t.TempDir()
	db := mustOpenSyncing(t, dir, minikv.SyncNever, 39) // two records of 17 bytes
	if db.BackgroundSyncRuns() {
		t.Fatal("a store with SyncNever syncs in the background")
	}
	var syncs int
	var namesAtSync []string
	db.FailSyncs(func() error {
		syncs++
		namesAtSync = dataFileNames(t, dir)
		return nil
	})

	mustPut(t, db, "k1", "v1")
	mustWrite(t, db, putRecord("k2", "v2"))
	mustDelete(t, db, "k9") // the first record of 000002.data
	if syncs != 1 || !slices.Equal(namesAtSync, []string{fileName(1)}) {
		t.Fatalf("%d syncs, the last with the data files %q; want one, of %s when it was full and before %s was there",
			syncs, namesAtSync, fileName(1), fileName(2))
	}
	mustPut(t, db, "k3", "v3")
	time.Sleep(20 * time.Millisecond)
	if syncs != 1 {
		t.Fatalf("%d syncs, want 1: writes that start no file do not sync", syncs)
	}
	mustClose(t, db)
	if syncs != 2 {
		t.Fatalf("Close made %d syncs, want 1", syncs-1)
	}
}

// A store that was not asked for a sync mode syncs in the background: after
// a write, once, within the interval or soon after it, and not when
// nothing was written. Close ends that.
func TestSyncIntervalSyncsInTheBackground(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	for _, test := range []struct {
		name    string
		options *minikv.Options
	}{
		{"no options", nil},
		{"zero options", &minikv.Options{}},
		{"SyncInterval", &minikv.Options{Sync: minikv.SyncInterval}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			db, err := minikv.Open(dir, test.options)
			if err != nil {
				t.Fatal(err)
			}
			if !db.BackgroundSyncRuns() {
				t.Fatal("the store does not sync in the background")
			}
			syncs := countSyncs(db)
			time.Sleep(20 * time.Millisecond)
			if n := syncs.Load(); n != 0 {
				t.Fatalf("%d syncs before anything was written", n)
			}

			writes := []func() error{
				func() error { return db.Put([]byte("k1"), []byte("v1")) },
				func() error { return db.Write(batchOf(putRecord("k2", "v2"), putRecord("k3", "v3"))) },
				func() error { return db.Delete([]byte("k1")) },
			}
			var before int64
			for i, write := range writes {
				if err := write(); err != nil {
					t.Fatal(err)
				}
				waitFor(t, fmt.Sprintf("a sync after write %d", i+1), func() bool { return !db.Unsynced() })
				// One, or two if the first began while the write was
				// still under way.
				n := syncs.Load()
				if n-before < 1 || n-before > 2 {
					t.Fatalf("write %d was followed by %d syncs, want one", i+1, n-before)
				}
				time.Sleep(20 * time.Millisecond)
				if later := syncs.Load(); later != n {
					t.Fatalf("%d more syncs with nothing new to sync, after write %d", later-n, i+1)
				}
				before = n
			}
			wantState(t, db, map[string]string{"k2": "v2", "k3": "v3"})

			mustClose(t, db)
			if db.BackgroundSyncRuns() {
				t.Fatal("the store still syncs in the background after Close")
			}
			if n := syncs.Load(); n != before+1 {
				t.Fatalf("Close made %d syncs, want 1", n-before)
			}
			time.Sleep(20 * time.Millisecond)
			if n := syncs.Load(); n != before+1 {
				t.Fatalf("%d syncs after Close", n-before-1)
			}
			wantOpens(t, dir, map[string]string{"k2": "v2", "k3": "v3"})
		})
	}
}

// With SyncInterval a write does not sync by itself: with an interval that
// does not come round during the test, nothing is synced before Close.
func TestSyncIntervalWriteDoesNotSync(t *testing.T) {
	shortSyncInterval(t, time.Hour)
	db := mustOpen(t, t.TempDir())
	syncs := countSyncs(db)
	mustPut(t, db, "k1", "v1")
	mustDelete(t, db, "k1")
	mustWrite(t, db, putRecord("k2", "v2"), putRecord("k3", "v3"))
	if n := syncs.Load(); n != 0 {
		t.Fatalf("%d syncs after three writes, want none before the interval is over", n)
	}
	if !db.Unsynced() {
		t.Fatal("the store does not know that it has records to sync")
	}
	mustClose(t, db)
	if n := syncs.Load(); n != 1 {
		t.Fatalf("%d syncs after Close, want 1", n)
	}
}

// A write does not wait for a background sync that is under way, and what
// is written while one runs gets a sync of its own: the one under way may
// have been too early for it.
func TestWriteDuringABackgroundSync(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	db := mustOpen(t, t.TempDir())
	defer db.Close()
	var syncs atomic.Int64
	inSync, goOn := make(chan struct{}), make(chan struct{})
	db.FailSyncs(func() error {
		if syncs.Add(1) == 1 {
			inSync <- struct{}{}
			<-goOn
		}
		return nil
	})

	mustPut(t, db, "k1", "v1")
	<-inSync
	written := make(chan error)
	go func() { written <- db.Put([]byte("k2"), []byte("v2")) }()
	select {
	case err := <-written:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Put waits for the background sync to end")
	}
	close(goOn)
	waitFor(t, "a second sync, for the put that was made during the first", func() bool { return syncs.Load() >= 2 })
	waitFor(t, "the end of the syncs", func() bool { return !db.Unsynced() })
	wantState(t, db, map[string]string{"k1": "v1", "k2": "v2"})
}

// A write that needs the next data file waits for a background sync that
// is under way, since it closes the file that is being synced: a sync of a
// file that is closed fails, and a sync that fails stops the store.
func TestRolloverWaitsForABackgroundSync(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	dir := t.TempDir()
	db := mustOpenSyncing(t, dir, minikv.SyncInterval, 39) // two records of 17 bytes
	var syncs atomic.Int64
	inSync, goOn := make(chan struct{}), make(chan struct{})
	db.FailSyncs(func() error {
		if syncs.Add(1) == 1 {
			inSync <- struct{}{}
			<-goOn
		}
		return nil
	})

	mustPut(t, db, "k1", "v1")
	mustPut(t, db, "k2", "v2")
	<-inSync
	written := make(chan error)
	go func() { written <- db.Put([]byte("k3"), []byte("v3")) }()
	select {
	case err := <-written:
		t.Fatalf("Put started the next data file while the full one was being synced in the background (it returned %v)", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(goOn)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the end of the syncs", func() bool { return !db.Unsynced() })
	mustPut(t, db, "k4", "v4")
	mustClose(t, db)
	wantFiles(t, dir,
		[]record{putRecord("k1", "v1"), putRecord("k2", "v2")},
		[]record{putRecord("k3", "v3"), putRecord("k4", "v4")})
}

// The background sync is of the file that is the newest at that moment,
// while the store fills data files, starts new ones and merges them: no
// sync fails, which one of a file that was closed would, and the store
// holds what was written. Run with the race detector, this is also the
// test that the two goroutines share nothing that they should not.
func TestBackgroundSyncWhileTheStoreWritesAndMerges(t *testing.T) {
	shortSyncInterval(t, 200*time.Microsecond)
	dir := t.TempDir()
	db := mustOpenSyncing(t, dir, minikv.SyncInterval, 2048)
	syncs := countSyncs(db)

	want := make(map[string]string)
	// removed is how many data files the merges took away, and merges
	// how many of them there were.
	removed, merges := 0, 0
	for i, start := 0, time.Now(); time.Since(start) < 150*time.Millisecond && i < 20000; i++ {
		key, value := fmt.Sprintf("key-%03d", i%300), fmt.Sprintf("value-%d", i)
		switch {
		case i%7 == 3:
			if err := db.Delete([]byte(key)); err != nil {
				t.Fatalf("Delete %d: %v", i, err)
			}
			delete(want, key)
		case i%11 == 5:
			other := fmt.Sprintf("key-%03d", (i+1)%300)
			if err := db.Write(batchOf(putRecord(key, value), putRecord(other, value))); err != nil {
				t.Fatalf("Write %d: %v", i, err)
			}
			want[key], want[other] = value, value
		default:
			if err := db.Put([]byte(key), []byte(value)); err != nil {
				t.Fatalf("Put %d: %v", i, err)
			}
			want[key] = value
		}
		if i%1500 == 1499 {
			removed += len(dataFileNames(t, dir))
			if err := db.Merge(); err != nil {
				t.Fatalf("Merge after %d writes: %v", i+1, err)
			}
			removed -= len(dataFileNames(t, dir))
			merges++
		}
	}
	wantState(t, db, want)

	// Every file that was started after the first cost one sync, and
	// every merge at most one. What is left was made in the background.
	started := removed + len(dataFileNames(t, dir)) - 1
	if n := syncs.Load(); n <= int64(started+merges) {
		t.Fatalf("%d syncs, with %d data files started and %d merges: none was made in the background", n, started, merges)
	}
	t.Logf("%d syncs, %d of them for data files that were full and at most %d for merges", syncs.Load(), started, merges)
	mustClose(t, db)
	wantOpens(t, dir, want)
}

// The three writes, and what the store holds after each when it held k1
// and k2 before.
var syncedWrites = []struct {
	name string
	do   func(db *minikv.DB) error
	want map[string]string
}{
	{"Put", func(db *minikv.DB) error { return db.Put([]byte("k1"), []byte("new")) },
		map[string]string{"k1": "new", "k2": "v2"}},
	{"Delete", func(db *minikv.DB) error { return db.Delete([]byte("k2")) },
		map[string]string{"k1": "v1"}},
	{"Write", func(db *minikv.DB) error { return db.Write(batchOf(putRecord("k3", "v3"), tombstone("k1"))) },
		map[string]string{"k2": "v2", "k3": "v3"}},
}

// wantStoppedBySync checks that db takes no more writes because a sync
// failed with cause, that it still reads and holds want, and that Close
// returns the error too.
func wantStoppedBySync(t *testing.T, db *minikv.DB, cause error, want map[string]string) {
	t.Helper()
	db.FailSyncs(nil)
	wantWritesToFail(t, db, "takes no more writes")
	if err := db.Put([]byte("k9"), []byte("v9")); !errors.Is(err, cause) {
		t.Fatalf("Put after the sync that failed returned the error %v, want the one of the sync", err)
	}
	wantState(t, db, want)
	if err := db.Close(); !errors.Is(err, cause) {
		t.Fatalf("Close after the sync that failed returned the error %v, want the one of the sync", err)
	}
}

// With SyncAlways, a write whose sync fails has failed: it returns the
// error, its record is taken out of the file again, and the store holds
// what it held. After a sync that failed nothing says what is on disk, so
// the store takes no more writes until it is opened again.
func TestSyncAlwaysWriteWhoseSyncFails(t *testing.T) {
	broken := errors.New("the disk is broken, says the test")
	for _, write := range syncedWrites {
		t.Run(write.name, func(t *testing.T) {
			dir := t.TempDir()
			db := mustOpenSyncing(t, dir, minikv.SyncAlways, 0)
			mustPut(t, db, "k1", "v1")
			mustPut(t, db, "k2", "v2")
			want := map[string]string{"k1": "v1", "k2": "v2"}
			before := readDir(t, dir)

			db.FailSyncs(func() error { return broken })
			if err := write.do(db); !errors.Is(err, broken) {
				t.Fatalf("%s returned the error %v, want the one of the sync", write.name, err)
			}
			wantDirUnchanged(t, dir, before)
			wantStoppedBySync(t, db, broken, want)
			wantDirUnchanged(t, dir, before)

			db = mustOpenSyncing(t, dir, minikv.SyncAlways, 0)
			defer db.Close()
			wantState(t, db, want)
			if err := write.do(db); err != nil {
				t.Fatalf("%s in the store that was opened again: %v", write.name, err)
			}
			wantState(t, db, write.want)
		})
	}
}

// A sync in the background that fails cannot fail the writes it was for:
// they have returned. The store keeps them, takes no more writes, and
// returns the error from the next write and from Close.
func TestBackgroundSyncThatFails(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	broken := errors.New("the disk is broken, says the test")
	for _, write := range syncedWrites {
		t.Run(write.name, func(t *testing.T) {
			dir := t.TempDir()
			db := mustOpen(t, dir)
			mustPut(t, db, "k1", "v1")
			mustPut(t, db, "k2", "v2")
			waitFor(t, "a sync of the first two puts", func() bool { return !db.Unsynced() })

			db.FailSyncs(func() error { return broken })
			if err := write.do(db); err != nil {
				t.Fatalf("%s: %v", write.name, err)
			}
			waitFor(t, "the end of the background sync, which has failed", func() bool { return !db.BackgroundSyncRuns() })
			wantStoppedBySync(t, db, broken, write.want)

			// The write is in the file, where the sync left it.
			wantOpens(t, dir, write.want)
		})
	}

	t.Run("Close alone reports it", func(t *testing.T) {
		db := mustOpen(t, t.TempDir())
		db.FailSyncs(func() error { return broken })
		mustPut(t, db, "k1", "v1")
		waitFor(t, "the end of the background sync, which has failed", func() bool { return !db.BackgroundSyncRuns() })
		wantValue(t, db, "k1", "v1")
		if err := db.Close(); !errors.Is(err, broken) {
			t.Fatalf("Close returned the error %v, want the one of the sync", err)
		}
	})
}

// A sync that fails when a data file is full stops the store as well, in
// every mode, before the next file is started. So does the one that Merge
// makes before it drops anything, and Merge then changes nothing.
func TestSyncThatFailsAtRolloverAndInMerge(t *testing.T) {
	broken := errors.New("the disk is broken, says the test")
	for _, mode := range []minikv.SyncMode{minikv.SyncInterval, minikv.SyncAlways, minikv.SyncNever} {
		t.Run(fmt.Sprintf("rollover, Sync %d", mode), func(t *testing.T) {
			dir := t.TempDir()
			db := mustOpenSyncing(t, dir, mode, 39) // two records of 17 bytes
			mustPut(t, db, "k1", "v1")
			mustPut(t, db, "k2", "v2")
			want := map[string]string{"k1": "v1", "k2": "v2"}
			before := readDir(t, dir)

			db.FailSyncs(func() error { return broken })
			if err := db.Put([]byte("k3"), []byte("v3")); !errors.Is(err, broken) {
				t.Fatalf("Put that needs the next data file returned the error %v, want the one of the sync", err)
			}
			wantDirUnchanged(t, dir, before)
			wantStoppedBySync(t, db, broken, want)
			wantDirUnchanged(t, dir, before)
			wantOpens(t, dir, want)
		})
	}

	t.Run("Merge", func(t *testing.T) {
		dir := t.TempDir()
		db := mustOpenSyncing(t, dir, minikv.SyncNever, 39)
		mustPut(t, db, "k1", "v1")
		mustPut(t, db, "k2", "v2")
		mustPut(t, db, "k1", "new") // in 000002.data: the first k1 can go
		want := map[string]string{"k1": "new", "k2": "v2"}
		before := readDir(t, dir)

		db.FailSyncs(func() error { return broken })
		if err := db.Merge(); !errors.Is(err, broken) {
			t.Fatalf("Merge returned the error %v, want the one of the sync", err)
		}
		wantDirUnchanged(t, dir, before)
		db.FailSyncs(nil)
		if err := db.Merge(); !errors.Is(err, broken) {
			t.Fatalf("the next Merge returned the error %v, want the one of the sync", err)
		}
		wantStoppedBySync(t, db, broken, want)
		wantDirUnchanged(t, dir, before)
		wantOpens(t, dir, want)
	})
}

func TestOpenRefusesASyncModeThatIsNone(t *testing.T) {
	for _, mode := range []minikv.SyncMode{-1, 3, 100} {
		for _, readOnly := range []bool{false, true} {
			dir := filepath.Join(t.TempDir(), "store")
			db, err := minikv.Open(dir, &minikv.Options{Sync: mode, ReadOnly: readOnly})
			if err == nil {
				db.Close()
				t.Fatalf("Open with Sync %d and ReadOnly %v succeeded", mode, readOnly)
			}
			if !strings.Contains(err.Error(), "Sync") || !strings.Contains(err.Error(), fmt.Sprint(int(mode))) {
				t.Fatalf("Open with Sync %d: the error %q does not say what is wrong", mode, err)
			}
			if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("Open with Sync %d made the directory (Stat: %v)", mode, err)
			}
		}
	}
}

// A store that only reads has nothing to sync, whatever mode it is opened
// with.
func TestReadOnlyStoreDoesNotSync(t *testing.T) {
	shortSyncInterval(t, time.Millisecond)
	dir := t.TempDir()
	writer := mustOpen(t, dir)
	defer writer.Close()
	mustPut(t, writer, "k1", "v1")

	for _, mode := range []minikv.SyncMode{minikv.SyncInterval, minikv.SyncAlways, minikv.SyncNever} {
		db, err := minikv.Open(dir, &minikv.Options{ReadOnly: true, Sync: mode})
		if err != nil {
			t.Fatal(err)
		}
		syncs := countSyncs(db)
		if db.BackgroundSyncRuns() {
			t.Fatalf("a store that is open for reading only syncs in the background, with Sync %d", mode)
		}
		wantValue(t, db, "k1", "v1")
		mustClose(t, db)
		if n := syncs.Load(); n != 0 {
			t.Fatalf("a store that is open for reading only made %d syncs, with Sync %d", n, mode)
		}
	}
}

// Close is not meant to be called twice, but a second call must not bring
// the program down with the background sync that the first one ended.
func TestCloseTwiceWithBackgroundSync(t *testing.T) {
	db := mustOpen(t, t.TempDir())
	mustPut(t, db, "k1", "v1")
	mustClose(t, db)
	_ = db.Close()
}
