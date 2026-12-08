package minikv

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// A merged data file is written under this longer name and renamed when it
// is complete and on disk. Open does not take a file with this name for a
// data file, and removes one that an earlier run left behind.
const mergeTempSuffix = ".data.tmp"

// Merge rewrites the data files that are full, which is every data file but
// the newest, so that they hold nothing but the record of the current value
// of each key. The records that a later Put replaced or a Delete removed
// are dropped, and so are the tombstones, which gives their space back.
// What the store holds does not change. The newest data file is left as it
// is. Merge does nothing in a store that has only that one file, and in a
// store from New.
//
// Merge also does nothing when there is nothing to drop: when every record
// in the files that are full is the current value of its key. It reads no
// file to find that out. The files then stay as they are, with the numbers
// they have, also when another Options.MaxFileSize would fill them
// differently.
//
// The records that are kept are copied, in the order in which they were
// written, into new data files that are numbered from 000001 and filled up
// to Options.MaxFileSize, each with its hint file. Those then take the
// place of the old files. A merged file keeps taking records past the size
// limit rather than get a number above that of the file its records come
// from; that only happens when the limit is smaller than it was when the
// old files were written.
//
// Merge reads every record that it keeps and checks it as Get does. If one
// cannot be read or fails its checksum, or the new files cannot be written,
// Merge returns the error and the store and its files are as they were. If
// it fails later, while the new files take the place of the old ones, the
// store still holds what it held, in a mix of new and old files. So does
// the directory of a program that dies then: it opens as the same store.
//
// The same holds after a power loss. Merge syncs the newest data file
// before it drops anything, since a record there is what makes an older
// one out of date, and it syncs the directory before and between the steps
// in which the new files take the place of the old ones, so that no step
// can be on disk without the ones it relies on.
//
// For as long as it runs, Merge keeps a list of the keys in the files it
// rewrites in memory, about 40 bytes for each key.
func (db *DB) Merge() error {
	if db.active == nil {
		return nil
	}
	if db.closed {
		return fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
	}
	if db.readOnly {
		return ErrReadOnly
	}
	numbers, _, err := listDataFiles(db.dir)
	if err != nil {
		return err
	}
	var older []int
	for _, number := range numbers {
		if number < db.active.number {
			older = append(older, number)
		}
	}
	if len(older) == 0 || db.nothingToDrop(older) {
		return nil
	}

	// A record in an older file can be out of date only because the
	// newest file holds a later record of its key. That later record
	// has to be on disk before the older one goes, or a power loss
	// could take both.
	if err := db.active.sync(); err != nil {
		return err
	}
	db.mergeStep(stepSyncedNewest)

	// Every record in the older files that the index does not point at
	// has been replaced or deleted since, in whichever file: the index
	// says which records are worth keeping.
	live := db.index.before(db.active.number)
	merged, err := db.writeMergedFiles(live)
	if err != nil {
		for _, m := range merged {
			m.discard()
		}
		return err
	}

	// From here on the files change. A merged file never has a higher
	// number than the old file that any of its records comes from, so
	// when merged file n takes the place of old file n, every record
	// worth keeping from the old files up to n is in a merged file that
	// is already in place. Put in place lowest number first, the files
	// in the directory therefore hold the whole store after every step,
	// and so does the index, which follows one file at a time.
	//
	// That holds for a program that stops between two steps. After a
	// power loss, a rename or a remove is only sure to be on disk once
	// the directory has been synced, and of those made since the last
	// sync any may be missing, a later one no less than an earlier one.
	// So the directory is synced after every step that a later step
	// relies on, and before the first one, since nothing else in the
	// store syncs it.
	db.closeReaders()
	if err := db.syncDir(); err != nil {
		for _, m := range merged {
			m.discard()
		}
		return err
	}
	for i, m := range merged {
		if err := db.install(m, live[m.first:m.end]); err != nil {
			for _, rest := range merged[i:] {
				rest.discard()
			}
			return err
		}
	}

	// What is left are the old files with higher numbers than the
	// merged files. Their hint files go first, in one go: a data file
	// can be without its hint file, but not the other way round. The
	// data files then go one by one, lowest number first, and each must
	// be gone for good before the next, because a later one can hold
	// the tombstone or the newer value of a key in an earlier one.
	var left []int
	for _, number := range older {
		if number > len(merged) {
			left = append(left, number)
		}
	}
	for _, number := range left {
		removed, err := removeHintFile(db.dir, number)
		if err != nil {
			return err
		}
		if removed {
			db.mergeStep("removed the old " + hintFileName(number))
		}
	}
	// This sync is also the one for the hint file of the last merged
	// file.
	if err := db.syncDir(); err != nil {
		return err
	}
	for _, number := range left {
		if err := os.Remove(filepath.Join(db.dir, dataFileName(number))); err != nil {
			return fmt.Errorf("minikv: %w", err)
		}
		db.mergeStep("removed the old " + dataFileName(number))
		if err := db.syncDir(); err != nil {
			return err
		}
	}
	return nil
}

// nothingToDrop reports whether every record in the data files with the
// given numbers, which are all but the newest, is the record of the current
// value of its key, so that a merge would drop nothing.
//
// It reads no file. A data file is its header and its records, so it holds
// nothing but current records exactly when their sizes, which the index
// knows, add up to the size of the file.
//
// A file whose size cannot be had counts as one with something to drop,
// and so does a file that the index has records in and that is not among
// the given ones, because it is gone. Merge then goes on as it would have,
// and reports what is wrong when it comes to read the file.
func (db *DB) nothingToDrop(older []int) bool {
	current := db.index.sizesBefore(db.active.number)
	for _, number := range older {
		info, err := os.Stat(filepath.Join(db.dir, dataFileName(number)))
		if err != nil || info.Size() != int64(fileHeaderSize)+current[number] {
			return false
		}
		delete(current, number)
	}
	return len(current) == 0
}

// install gives the merged file m its real name, where it replaces the old
// data file with its number if there is one, points the index at its
// records, which are those of entries, and then gives its hint file its
// real name.
//
// The hint file of the old data file is removed first, so that a hint file
// is never next to a data file that it does not belong to, and each of the
// two steps is synced before the next for the same reason. The merged data
// file is in place for good before install returns, as the next step of
// the merge needs it to be. Its hint file is not: a store works the same
// without one, so one that cannot be put in place, or that a power loss
// takes away again, is no error. Open then scans the data file and writes
// it.
func (db *DB) install(m *mergedFile, entries []indexEntry) error {
	removed, err := removeHintFile(db.dir, m.number)
	if err != nil {
		return err
	}
	if removed {
		db.mergeStep("removed the old " + hintFileName(m.number))
		if err := db.syncDir(); err != nil {
			return err
		}
	}
	if err := os.Rename(m.temp, filepath.Join(db.dir, dataFileName(m.number))); err != nil {
		return fmt.Errorf("minikv: %w", err)
	}
	// The index follows at once, whatever happens next: the old file
	// with this number is gone.
	db.index.set(entries)
	db.mergeStep("put the merged " + dataFileName(m.number) + " in place")
	if err := db.syncDir(); err != nil {
		return err
	}
	if m.hints != nil {
		if m.hints.commit() != nil {
			m.hints.discard()
		} else {
			db.mergeStep("put the merged " + hintFileName(m.number) + " in place")
		}
	}
	return nil
}

// The two things that Merge tells mergeStep about that are not changes to
// the directory.
const (
	stepSyncedNewest = "synced the newest data file"
	stepSyncedDir    = "synced the directory"
)

// syncDir flushes the directory of the store to disk, so that every file
// that was created, renamed or removed in it so far is still so after a
// power loss.
func (db *DB) syncDir() error {
	d, err := os.Open(db.dir)
	if err != nil {
		return fmt.Errorf("minikv: %w", err)
	}
	err = d.Sync()
	if closeErr := d.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("minikv: syncing the directory %s: %w", db.dir, err)
	}
	db.mergeStep(stepSyncedDir)
	return nil
}

// mergeStep is called by Merge after every change that it makes to the
// directory of the store once the merged files are written, with a few
// words that say what the change was, and after every sync, with
// stepSyncedNewest or stepSyncedDir. It does nothing, unless a test has set
// afterMergeStep to look at the directory between two steps.
func (db *DB) mergeStep(what string) {
	if db.afterMergeStep != nil {
		db.afterMergeStep(what)
	}
}

// writeMergedFiles copies the records of live, which are in older data
// files and in file order, into new data files under temporary names, and
// makes each entry of live say where the copy of its record will be once
// those files are in place. It checks every record it copies.
//
// It returns the files it wrote, in number order, complete and on disk.
// With an error it returns the ones it started, for the caller to remove.
func (db *DB) writeMergedFiles(live []indexEntry) (merged []*mergedFile, err error) {
	var in *os.File
	defer func() {
		if in != nil {
			in.Close()
		}
	}()
	inNumber := 0
	var out *mergedFile
	var record []byte

	for i := range live {
		entry := &live[i]
		if entry.at.file != inNumber {
			if in != nil {
				in.Close()
			}
			inNumber = entry.at.file
			in, err = os.Open(filepath.Join(db.dir, dataFileName(inNumber)))
			if err != nil {
				return merged, fmt.Errorf("minikv: %w", err)
			}
		}
		key := []byte(entry.key)
		record, _, err = readRecord(in, key, entry.at, record)
		if err != nil {
			return merged, err
		}
		// A batch is whole once it is in an older file, and the other
		// records of this one may not be kept, or may end up in another
		// file. The copy stands for itself.
		makePlain(record)

		// As in appendRecord, except that the next file must not get a
		// number above that of the file this record comes from.
		full := out != nil && out.size+int64(len(record)) > db.maxFileSize && entry.at.file > out.number
		if out == nil || full {
			if out != nil {
				if err := out.finish(i); err != nil {
					return merged, err
				}
			}
			out, err = newMergedFile(db.dir, len(merged)+1, i)
			if err != nil {
				return merged, err
			}
			merged = append(merged, out)
		}
		entry.at = out.add(record, key, entry.at.valueLen)
	}
	if out != nil {
		if err := out.finish(len(live)); err != nil {
			return merged, err
		}
	}
	return merged, nil
}

// mergedFile is a data file that Merge writes, with its hint file. Both are
// written under temporary names; DB.install gives them their real names,
// and discard removes them.
type mergedFile struct {
	number int
	temp   string
	f      *os.File // nil once the file is closed
	w      *bufio.Writer
	// size is the length of the file in bytes, with what is still in w.
	size int64
	// hints writes the hint file. It is nil if that could not be started,
	// and the data file then goes without one.
	hints *hintWriter
	// The file holds the records of the entries first to end-1 of the
	// list that Merge works from.
	first, end int
}

// newMergedFile starts the data file that will have the given number in
// dir. Its first record will be that of entry first.
func newMergedFile(dir string, number, first int) (*mergedFile, error) {
	temp := filepath.Join(dir, fmt.Sprintf("%06d%s", number, mergeTempSuffix))
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	m := &mergedFile{number: number, temp: temp, f: f, w: bufio.NewWriterSize(f, 64<<10), first: first}
	m.w.Write(fileHeader())
	m.size = int64(fileHeaderSize)
	m.hints, _ = newHintWriter(dir, number)
	return m, nil
}

// add writes record, which is a put of key with a value of valueLen bytes,
// at the end of the file, and returns the location it will have when the
// file is in place. A failed write is reported by finish.
func (m *mergedFile) add(record, key []byte, valueLen uint32) location {
	at := location{file: m.number, offset: m.size, valueLen: valueLen}
	m.w.Write(record)
	m.size += int64(len(record))
	if m.hints != nil {
		m.hints.add(at.offset, decodeRecordHeader(record), key)
	}
	return at
}

// finish completes the file, whose last record is that of entry end-1,
// syncs it and closes it, and does the same for its hint file. Both are
// still under their temporary names then.
func (m *mergedFile) finish(end int) error {
	m.end = end
	err := m.w.Flush()
	if err == nil {
		err = m.f.Sync()
	}
	if closeErr := m.f.Close(); err == nil {
		err = closeErr
	}
	m.f = nil
	if err != nil {
		return fmt.Errorf("minikv: %w", err)
	}
	if m.hints != nil {
		m.hints.finish(m.size)
	}
	return nil
}

// discard removes the file and its hint file under their temporary names,
// whatever state they are in.
func (m *mergedFile) discard() {
	if m.f != nil {
		m.f.Close()
		m.f = nil
	}
	os.Remove(m.temp)
	if m.hints != nil {
		m.hints.discard()
	}
}

// removeHintFile removes the hint file of the data file with the given
// number in dir, and reports whether there was one.
func removeHintFile(dir string, number int) (removed bool, err error) {
	switch err := os.Remove(filepath.Join(dir, hintFileName(number))); {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	default:
		return false, fmt.Errorf("minikv: %w", err)
	}
}
