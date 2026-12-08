package minikv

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
