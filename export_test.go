package minikv

import "time"

// AfterMergeStep makes Merge call f after every change that it makes to the
// directory of the store once it has written the merged files, with a few
// words that say what the change was, and after every sync, with
// StepSyncedNewest or StepSyncedDir. At a change, the directory is as a
// program that died at that moment would leave it. f must not use the
// store.
func (db *DB) AfterMergeStep(f func(what string)) {
	db.afterMergeStep = f
}

const (
	StepSyncedNewest = stepSyncedNewest
	StepSyncedDir    = stepSyncedDir
)

// AppendFault is what FailAppends makes go wrong in one write to a data
// file: the write fails with Err once the first Written bytes of what was
// to be written are in the file, and with Stuck the store cannot take those
// bytes out of the file again.
type AppendFault = appendFault

// FailAppends makes the store call f before every Put, Delete and Write
// writes to its data file, with the bytes it is about to write, and makes
// that write fail as f says if f does not return nil.
func (db *DB) FailAppends(f func(record []byte) *AppendFault) {
	db.failAppend = f
}

// FailHeaders makes the store call f before it writes the header of a data
// file that it starts when the one before is full, and makes that write
// fail as f says if f does not return nil.
func (db *DB) FailHeaders(f func() *AppendFault) {
	db.failHeader = f
}

// FailSyncs makes the store call f before every sync of its newest data
// file, in whichever goroutine makes the sync, and makes that sync fail
// with the error that f returns if it is not nil.
func (db *DB) FailSyncs(f func() error) {
	db.syncMu.Lock()
	defer db.syncMu.Unlock()
	db.failSync = f
}

// SetSyncInterval sets how often a store that is opened with SyncInterval
// from now on syncs in the background, and returns the interval that was
// set before.
func SetSyncInterval(interval time.Duration) (old time.Duration) {
	old, syncInterval = syncInterval, interval
	return old
}

// Unsynced reports whether db has appended records that no sync has begun
// for yet, once a sync that is under way is over. While it is false and
// nothing is written, the store has no reason to sync in the background.
func (db *DB) Unsynced() bool {
	db.syncMu.Lock()
	defer db.syncMu.Unlock()
	return db.unsynced.Load()
}

// BackgroundSyncRuns reports whether the goroutine that syncs db in the
// background is running.
func (db *DB) BackgroundSyncRuns() bool {
	if db.syncStopped == nil {
		return false
	}
	select {
	case <-db.syncStopped:
		return false
	default:
		return true
	}
}

// SetReadOnlyLoadStep makes every store that is open for reading only call
// f while it reads all its files, after each data file, with the number of
// files that it has read and of those it will read. The last call comes
// before the store checks that none of the files changed while it read.
// It returns the function that was set before.
func SetReadOnlyLoadStep(f func(read, of int)) (old func(read, of int)) {
	old, readOnlyLoadStep = readOnlyLoadStep, f
	return old
}

// SetCatchUpStep makes every store that is open for reading only call f in
// each look at what the writer has done since the last one: with
// StepFollowed each time it has read the newest file that it knows to its
// end and has not yet looked for the file after it, and with StepLooked
// when the look is over and has found no merge. It returns the function
// that was set before.
func SetCatchUpStep(f func(step string)) (old func(step string)) {
	old, catchUpStep = catchUpStep, f
	return old
}

const (
	StepFollowed = stepFollowed
	StepLooked   = stepLooked
)

// SetGoodRecordSearchLimit sets how many bytes Open may checksum when it
// looks for a good record after one that is not whole, and returns the
// limit that was set before.
func SetGoodRecordSearchLimit(limit int64) (old int64) {
	old, goodRecordSearchLimit = goodRecordSearchLimit, limit
	return old
}
