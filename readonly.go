package minikv

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// ErrReadOnly is the error of Put, Delete, Write and Merge in a store that
// was opened with Options.ReadOnly.
var ErrReadOnly = errors.New("minikv: the store is open for reading only")

// A store that is open for reading only holds no lock and never writes to
// its directory, so it can be open while another program, the writer, has
// the store open and changes it. What it knows is what the files held when
// it last looked, and it looks again before every read:
//
//   - New records are at the end of the newest data file, or in files with
//     higher numbers, because the writer only ever appends. The reader
//     remembers how far it has read, and reads on from there. See catchUp.
//   - A merge gives older data files other content under the same names
//     and removes others. The records that the reader's index points at
//     may then be somewhere else. The reader notices in one of two ways,
//     and reads the whole store again, see reload: the data file that had
//     the lowest number is no longer the file it was, which a look finds,
//     or a record is not where the index says it is, for a merge that
//     comes between the look and the read.
//
// A record that is where the index says it is and is a put of the key
// with the length the index has is the right one, also in a file that a
// merge has written since: a merged file holds no other put of a key than
// its latest, and whatever was written after the merge is in files that
// the reader has read to their end.

// errStoreChanged is the error of reading a store whose files changed
// while they were read, so that what was read may not belong together.
var errStoreChanged = errors.New("the files of the store changed while they were read")

// readOnlyLoadStep is nil, except in tests. A store that is open for
// reading only calls it while it reads all its files, after each data file,
// with the number of files that it has read and of those it will read. The
// last call comes before it checks that they are still the files they
// were.
var readOnlyLoadStep func(read, of int)

// catchUpStep is nil, except in tests. A store that is open for reading
// only calls it in every look at what the writer has done: with
// stepFollowed each time it has read the newest file that it knows to its
// end and has not yet looked for the file after it, and with stepLooked
// when the look is over and has found no merge.
var catchUpStep func(step string)

const (
	stepFollowed = "read the newest file"
	stepLooked   = "looked"
)

// openReadOnly is Open with Options.ReadOnly.
func openReadOnly(dir string) (*DB, error) {
	db := &DB{dir: dir, readOnly: true, readers: make(map[int]*os.File)}
	if err := db.reload(); err != nil {
		return nil, err
	}
	return db, nil
}

// reload reads the whole store again and makes what it finds the index of
// db. If it fails, db is left as it was.
//
// The writer may be in the middle of a merge. Reading files of before and
// of after a step of it together could bring a deleted key back, so the
// files are read again until none of them changed in the meantime. A
// merge is done with its changes in well under a second; the tries span
// more than that.
func (db *DB) reload() error {
	wait := time.Millisecond
	for try := 1; ; try++ {
		ix, newest, seen, err := loadReadOnly(db.dir)
		if err == nil {
			db.closeReaders()
			if db.active != nil && db.active.f != nil {
				db.active.f.Close()
			}
			db.index, db.active, db.loaded = ix, newest, seen
			return nil
		}
		if !errors.Is(err, errStoreChanged) {
			return err
		}
		if try == 40 {
			return fmt.Errorf("minikv: %s: %w %d times in a row, by a merge in another program", db.dir, err, try)
		}
		time.Sleep(wait)
		wait = min(2*wait, 100*time.Millisecond)
	}
}

// loadReadOnly builds the index of the store in dir without changing
// anything in dir, and returns it with the newest data file, open for
// reading and read as far as it has whole records.
//
// The data files but the newest are read as Open reads them, from their
// hint files where those are good. The end of the newest file is left
// alone if it is not a whole record: the writer may be writing it.
//
// A directory without a data file is an empty store, with noDataFile as
// its newest file: no writer has been there yet.
//
// It returns errStoreChanged if a data file was replaced or removed while
// it read, or one appeared among them: that is a merge. The files of a
// store are a whole store after every step of a merge, and since none of
// the files changed between the first look and the last, what was read is
// the store as it was at one of those moments.
func loadReadOnly(dir string) (ix *index, newest *dataFile, seen *seenFiles, err error) {
	numbers, _, err := listDataFiles(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	if len(numbers) == 0 {
		return newIndex(), noDataFile(), &seenFiles{dir: dir}, nil
	}
	seen = &seenFiles{
		dir:     dir,
		lowest:  filepath.Join(dir, dataFileName(numbers[0])),
		numbers: numbers,
		infos:   make([]os.FileInfo, len(numbers)),
	}
	for i, number := range numbers {
		seen.infos[i], err = os.Stat(filepath.Join(dir, dataFileName(number)))
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil, errStoreChanged
		} else if err != nil {
			return nil, nil, nil, fmt.Errorf("minikv: %w", err)
		}
	}

	ix = newIndex()
	last := len(numbers) - 1
	err = func() error {
		for i, number := range numbers[:last] {
			fromHint, err := loadHintFile(dir, number, ix)
			if err == nil && !fromHint {
				err = replayOldDataFile(dir, number, ix, nil)
			}
			if err != nil {
				return err
			}
			if readOnlyLoadStep != nil {
				readOnlyLoadStep(i+1, len(numbers))
			}
		}
		f, err := os.Open(filepath.Join(dir, dataFileName(numbers[last])))
		if err != nil {
			return fmt.Errorf("minikv: %w", err)
		}
		newest = followedFile(dir, numbers[last], f)
		_, err = newest.follow(ix, false)
		return err
	}()
	if readOnlyLoadStep != nil {
		readOnlyLoadStep(len(numbers), len(numbers))
	}

	// Whatever went wrong, it may be because the files changed.
	if !seen.unchanged() {
		err = errStoreChanged
	} else if newest != nil {
		if info, statErr := newest.f.Stat(); statErr != nil || !os.SameFile(info, seen.infos[last]) {
			err = errStoreChanged
		}
	}
	if err != nil {
		if newest != nil {
			newest.f.Close()
		}
		return nil, nil, nil, err
	}
	return ix, newest, seen, nil
}

// seenFiles is what the data files of a store were when a store that is
// open for reading only began to read them: their numbers, lowest first,
// and what Stat said of each.
type seenFiles struct {
	dir string
	// lowest is the path of the data file with the lowest number.
	lowest  string
	numbers []int
	infos   []os.FileInfo
	// lastWhole says that the last of infos is of the file with the
	// highest number as it was when it took no more records, and not as
	// it was when it was still the newest and growing.
	lastWhole bool
}

// same reports whether info is of the file that number i of s was.
func (s *seenFiles) same(i int, info os.FileInfo) bool {
	if !os.SameFile(info, s.infos[i]) {
		return false
	}
	// A file that is gone can give its place on the disk to a new one,
	// which the system then cannot tell from it. The size and the time of
	// a file that is no longer written do not change.
	if i < len(s.infos)-1 || s.lastWhole {
		return info.Size() == s.infos[i].Size() && info.ModTime().Equal(s.infos[i].ModTime())
	}
	return true
}

// closed tells s that the data file with the given number takes no more
// records, and that info is what Stat says of it now.
func (s *seenFiles) closed(number int, info os.FileInfo) {
	if last := len(s.numbers) - 1; number == s.numbers[last] {
		s.infos[last], s.lastWhole = info, true
	}
}

// lowestUnchanged reports whether the data file with the lowest number of
// s is still the file it was. A merge that changes anything replaces or
// removes that file before any file with a higher number, so this says
// cheaply whether there has been a merge.
func (s *seenFiles) lowestUnchanged() bool {
	info, err := os.Stat(s.lowest)
	return err == nil && s.same(0, info)
}

// unchanged reports whether the data files up to the highest of s are
// still the files they were: none was replaced, removed or added, which is
// what a merge does. Files with higher numbers do not count, and the one
// with the highest may have grown: the writer appends to it and starts new
// ones.
func (s *seenFiles) unchanged() bool {
	now, _, err := listDataFiles(s.dir)
	if err != nil || len(now) < len(s.numbers) {
		return false
	}
	for i, number := range s.numbers {
		if now[i] != number {
			return false
		}
		info, err := os.Stat(filepath.Join(s.dir, dataFileName(number)))
		if err != nil || !s.same(i, info) {
			return false
		}
	}
	return true
}

// follow applies the records of d from where the last call stopped to ix.
// d is a data file that another program appends to, open for reading, and
// d.size is how far it has been read, zero before the first call.
//
// With closed not set, the file may still grow. What it ends in then, if
// that is not a whole record or is a batch without its end, is left for
// the next call: the writer may be in the middle of it. With closed set,
// the file takes no more records and must end with a whole one.
//
// follow returns what Stat said of the file, and errStoreChanged if the
// file is shorter than what was read of it.
func (d *dataFile) follow(ix *index, closed bool) (info os.FileInfo, err error) {
	info, err = d.f.Stat()
	if err == nil {
		err = d.followTo(info.Size(), ix, closed)
	}
	if err != nil && err != errStoreChanged {
		err = fmt.Errorf("minikv: %s: %w", d.f.Name(), err)
	}
	return info, err
}

func (d *dataFile) followTo(size int64, ix *index, closed bool) error {
	if d.size == 0 {
		// The writer creates a file and then writes its header.
		if size < int64(fileHeaderSize) && !closed {
			return nil
		}
		if err := checkHeader(d.f); err != nil {
			return err
		}
		d.size = int64(fileHeaderSize)
	}
	switch {
	case size < d.size:
		return errStoreChanged
	case size == d.size:
		return nil
	}
	end, whole, size, err := replay(d.f, d.number, d.size, ix, nil)
	if err != nil {
		return err
	}
	d.size = end
	if closed {
		return notIntact(end, whole, size, "a data file that is not the newest")
	}
	return nil
}

// catchUp brings the index of a store that is open for reading only up to
// date with what the writer has done since db last looked.
//
// It reads what was appended to the newest file it knows, and goes on to
// the file with the next number if there is one, and so on: the writer
// starts a new file with the number after its newest, and only once that
// one is complete.
//
// A merge could have taken the files in between away, or put others in
// their place. So each time, after it has opened the next file or found
// none, db looks at the data file that had the lowest number when it read
// them all. A merge replaces and removes files lowest number first, and
// every file but the writer's newest: if that file is still the file it
// was, no file that db knows has been touched, and neither has the one it
// just opened. If it is not, db reads the whole store again. That takes
// three system calls for a look that finds nothing new.
//
// For as long as the directory holds no data file, a look lists the
// directory instead.
func (db *DB) catchUp() error {
	if db.active.f == nil {
		// There was no data file at the last look. The first one can
		// have any number, so db reads whatever is there now.
		return db.reload()
	}
	for {
		info, err := db.active.follow(db.index, false)
		if err == errStoreChanged {
			return db.reload()
		} else if err != nil {
			return err
		}
		if catchUpStep != nil {
			catchUpStep(stepFollowed)
		}
		next, nextErr := os.Open(db.active.nextPath)
		if nextErr != nil && !errors.Is(nextErr, fs.ErrNotExist) {
			return fmt.Errorf("minikv: %w", nextErr)
		}
		if !db.loaded.lowestUnchanged() {
			if next != nil {
				next.Close()
			}
			return db.reload()
		}
		if next == nil {
			if catchUpStep != nil {
				catchUpStep(stepLooked)
			}
			return nil
		}
		// The file that was the newest takes no more records, and what
		// was appended to it since the look above is there to stay.
		if info, err = db.active.follow(db.index, true); err != nil {
			next.Close()
			if err == errStoreChanged {
				return db.reload()
			}
			return err
		}
		db.loaded.closed(db.active.number, info)
		db.active.f.Close()
		db.active = followedFile(db.dir, db.active.number+1, next)
	}
}

// followedFile returns the data file with the given number in dir, open
// for reading as f, as the newest file of a store that is open for reading
// only, with nothing read of it yet.
func followedFile(dir string, number int, f *os.File) *dataFile {
	return &dataFile{f: f, number: number, nextPath: filepath.Join(dir, dataFileName(number+1))}
}

// noDataFile returns what a store that is open for reading only has as its
// newest data file while its directory holds none: a file that is not
// open. It is there because a store without a newest file is one from New.
func noDataFile() *dataFile {
	return &dataFile{}
}

// lookup returns the value of key, and false if the store does not hold
// key, in a store from Open.
//
// In a store that is open for reading only, a record that cannot be read
// or is not the record of key may be one that a merge by the writer has
// moved. If the files are not the ones that db read, lookup reads the
// whole store again and looks once more, and again if the merge has gone
// on in the meantime. If they are, the record is damaged.
func (db *DB) lookup(key []byte) (value []byte, ok bool, err error) {
	for try := 1; ; try++ {
		l, ok := db.index.get(key)
		if !ok {
			return nil, false, nil
		}
		value, err = db.readValue(key, l)
		if err == nil {
			return value, true, nil
		}
		if !db.readOnly || try == 20 || db.loaded.unchanged() {
			return nil, false, err
		}
		if err := db.reload(); err != nil {
			return nil, false, err
		}
	}
}
