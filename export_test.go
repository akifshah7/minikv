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

// SetGoodRecordSearchLimit sets how many bytes Open may checksum when it
// looks for a good record after one that is not whole, and returns the
// limit that was set before.
func SetGoodRecordSearchLimit(limit int64) (old int64) {
	old, goodRecordSearchLimit = goodRecordSearchLimit, limit
	return old
}
