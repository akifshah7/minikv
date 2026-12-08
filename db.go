// Package minikv is a small embedded key-value store.
//
// A store from Open keeps its data in numbered data files in a directory:
// it appends a record to the newest file for every Put and Delete, starts
// the next file when that one is full, and reads all the files back when it
// is opened again. In memory it holds every key with the place of its
// record in the files, but no values: Get reads the value from the file.
// Write makes the puts and deletes of a Batch as one, all of them or none.
// A data file that is full gets a hint file next to it, which lists its
// keys and where their records are, and Open reads that instead of the
// data file. Merge rewrites the files that are full so that they hold only
// the current value of each key. A store from New keeps everything in
// memory only.
package minikv

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
)

// maxOpenReaders is how many of the older data files a store keeps open for
// reading at a time.
const maxOpenReaders = 128

// ErrNotFound is returned by Get when nothing is stored under the key.
var ErrNotFound = errors.New("minikv: key not found")

// DB is a key-value store. Create one with Open or New.
//
// A DB is not yet safe for use from more than one goroutine at a time.
type DB struct {
	// values holds the keys and values of a store from New. It is nil in
	// a store from Open.
	values map[string][]byte

	// The rest is for a store from Open. In a store from New, active is
	// nil.

	dir         string
	maxFileSize int64
	// index says for every key where its record is in the data files.
	index *index
	// active is the newest data file, the one that takes a record for
	// every Put and Delete. The older files are never written again.
	active *dataFile
	// readers are older data files, by number, that are open for reading
	// because Get read a record from them. There are at most
	// maxOpenReaders of them.
	readers map[int]*os.File
	// lock keeps other programs, and another Open in this one, out of dir
	// from Open to Close.
	lock   *dirLock
	closed bool
	// syncMode says when the records in the newest data file are synced
	// to disk. With SyncInterval a second goroutine does it, which runs
	// from Open to Close: see sync.go.
	syncMode SyncMode
	// syncMu is held for every sync of the newest data file, and while
	// active is changed and the file that it was is closed, so that the
	// goroutine that syncs in the background never has a file that is
	// closed under it. It also guards failSync.
	syncMu sync.Mutex
	// unsynced says that records were appended since the last sync began,
	// in a store with SyncInterval.
	unsynced atomic.Bool
	// syncErr is nil until a sync of the newest data file fails. It is
	// then the error of every later write.
	syncErr atomic.Pointer[error]
	// stopSync is closed to end the goroutine that syncs in the
	// background, which closes syncStopped when it is gone. Both are nil
	// when there is no such goroutine.
	stopSync    chan struct{}
	syncStopped chan struct{}
	// failSync is nil, except in tests. It is called before every sync of
	// the newest data file, and makes the sync fail with the error it
	// returns, if that is not nil.
	failSync func() error
	// readOnly says that the store was opened for reading only: it holds
	// no lock, writes nothing, and follows what another program writes.
	// active is then open for reading, and its size is how far it has
	// been read. With no data file in dir yet, active is a file that is
	// not open. See readonly.go.
	readOnly bool
	// loaded is what the data files were when a store that is open for
	// reading only last read them all.
	loaded *seenFiles
	// afterMergeStep is nil, except in tests. See mergeStep.
	afterMergeStep func(what string)
	// failAppend is nil, except in tests. It is called before every
	// append to a data file with what is about to be written, and makes
	// the append fail in the way it returns, if that is not nil.
	failAppend func(record []byte) *appendFault
	// failHeader is nil, except in tests. It is called before the header
	// of a data file that a rollover started is written, and makes that
	// write fail in the way it returns, if that is not nil.
	failHeader func() *appendFault
}

// New returns an empty store that lives in memory only.
func New() *DB {
	return &DB{values: make(map[string][]byte)}
}

// Open returns the store kept in the directory dir, which is created if it
// does not exist. options may be nil, which asks for the default of every
// setting.
//
// The store is a sequence of numbered data files, 000001.data, 000002.data
// and so on. Open goes through them in number order to find where the
// record of every key is, so the store holds what the puts and deletes of
// earlier sessions left in it, and new records go to the end of the newest
// file. When that file is full, the next one is started; see
// Options.MaxFileSize.
//
// A data file that is full has a hint file next to it, 000001.hint for
// 000001.data, which lists its records without their values. Open reads
// the hint file instead of the data file. It reads the data file itself if
// it is the newest, if it has no hint file, or if its hint file is damaged
// or does not match it, and in the last two cases it writes the hint file
// again once the store is open.
//
// A hint file and the data files of a merge are written under temporary
// names, 000001.hint.tmp and 000001.data.tmp, and renamed when they are
// complete. Files with such names that are in dir when it is opened were
// left by a program that stopped before it got that far. Nothing reads
// them, and Open removes them once the store is open. Other files in dir
// are ignored.
//
// A record at the very end of the newest file that is incomplete or fails
// its checksum is taken for a write that a crash cut short, and Open
// removes it from the file. It is not taken for one if Open finds a good
// record behind it: then the record only seems to reach the end of the
// file, because one of its lengths is damaged, and that is damage like any
// other. Damage anywhere else in a data file that Open
// reads makes Open fail with an error that names the file and the offset,
// and so does a data file that is shorter than its hint file says it was.
// Open leaves the files as they are then. A record that is damaged in a
// data file that Open did not read makes Get fail for its key.
//
// A store can be open only once at a time. Open takes a lock on the file
// LOCK in dir, which it creates and which stays there, and holds it until
// Close. While it is held, another Open of dir fails at once with an error
// that is ErrLocked, in this program or any other, before it reads or
// changes anything else in dir. A program that ends without Close holds the
// lock no longer. This needs flock: on a system without it, such as
// Windows, nothing is locked.
//
// With Options.ReadOnly, Open takes no lock and changes nothing in dir,
// which must exist, so it succeeds while another program has the store
// open, and several programs can have it open that way at once. A dir
// that holds no store yet is an empty one, until a program writes one.
// Such a store only reads: Put, Delete, Write and Merge fail with
// ErrReadOnly. It shows what the other program has written by the time of
// each Get, Keys or Scan, also what it wrote after this Open, and of a
// batch it shows all or nothing. See Options.ReadOnly.
//
// What Put, Delete and Write wrote is synced to disk once a second, in the
// background, unless Options.Sync asks for a sync before each of them
// returns or for none. The background sync runs until Close.
//
// Call Close when done with the store.
func Open(dir string, options *Options) (*DB, error) {
	maxFileSize, err := options.maxFileSize()
	if err != nil {
		return nil, err
	}
	syncMode, err := options.syncMode()
	if err != nil {
		return nil, err
	}
	if options != nil && options.ReadOnly {
		return openReadOnly(dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	lock, err := lockDir(dir)
	if err != nil {
		return nil, err
	}
	db, err := openLocked(dir, maxFileSize)
	if err != nil {
		lock.release()
		return nil, err
	}
	db.lock = lock
	db.syncMode = syncMode
	db.startBackgroundSync()
	return db, nil
}

// openLocked is Open for a directory that exists and that the caller holds
// the lock on.
func openLocked(dir string, maxFileSize int64) (*DB, error) {
	numbers, leftovers, err := listDataFiles(dir)
	if err != nil {
		return nil, err
	}

	db := &DB{dir: dir, maxFileSize: maxFileSize, index: newIndex(), readers: make(map[int]*os.File)}
	if len(numbers) == 0 {
		db.active, err = createDataFile(dir, 1)
		if err != nil {
			return nil, err
		}
		removeLeftovers(dir, leftovers)
		return db, nil
	}
	fresh, err := db.loadOlderDataFiles(numbers[:len(numbers)-1])
	if err == nil {
		db.active, err = openNewestDataFile(dir, numbers[len(numbers)-1], db.index)
	}
	if err != nil {
		for _, hints := range fresh {
			hints.discard()
		}
		return nil, err
	}
	for _, hints := range fresh {
		// A store works the same without a hint file, so one that
		// cannot be put in place does not fail Open. Its data file is
		// scanned again next time.
		if hints.commit() != nil {
			hints.discard()
		}
	}
	// Last, and only now that the store is open: an Open that fails
	// changes nothing. The hint files written above had temporary names
	// too, some of them names that were in the directory before, and by
	// now each has its real name or is gone.
	removeLeftovers(dir, leftovers)
	return db, nil
}

// loadOlderDataFiles fills the index from the data files with the given
// numbers, which are all but the newest, in order: from the hint file of
// each one, or if that cannot be used, by scanning the data file.
//
// For every data file that it scans it also writes a new hint file, so
// that the file is not scanned again next time. It returns those hint
// files, which are still under their temporary names: the caller puts them
// in place if the store opens, and removes them if it does not, so that an
// Open that fails changes nothing. It returns them with an error too.
func (db *DB) loadOlderDataFiles(numbers []int) (fresh []*hintWriter, err error) {
	for _, number := range numbers {
		fromHint, err := loadHintFile(db.dir, number, db.index)
		if err != nil {
			return fresh, err
		}
		if fromHint {
			continue
		}
		// If the hint file cannot even be started, the data file is
		// scanned without writing one.
		hints, _ := newHintWriter(db.dir, number)
		if hints != nil {
			fresh = append(fresh, hints)
		}
		if err := replayOldDataFile(db.dir, number, db.index, hints); err != nil {
			return fresh, err
		}
	}
	return fresh, nil
}

// Close syncs the newest data file to disk in every sync mode, closes every
// data file and gives up the lock on the directory, so that the store can
// be opened again. It also ends the background sync of a store with
// SyncInterval. If a sync has failed since Open, Close returns its error:
// what was written before it may not be on disk. The store must not be
// used afterwards: Put, Get and Delete then fail. Closing a store from New
// does nothing.
func (db *DB) Close() error {
	if db.active == nil {
		return nil
	}
	db.closed = true
	db.closeReaders()
	if db.readOnly {
		// Nothing was written, and there is no lock. Without a data
		// file in the directory, no file is open either.
		if db.active.f == nil {
			return nil
		}
		if err := db.active.f.Close(); err != nil {
			return fmt.Errorf("minikv: %w", err)
		}
		return nil
	}
	db.stopBackgroundSync()
	db.syncMu.Lock()
	// If a sync failed before, this is its error, also when it failed in
	// the background and no write has returned it yet.
	err := db.syncNewestLocked()
	if closeErr := db.active.f.Close(); err == nil && closeErr != nil {
		err = fmt.Errorf("minikv: %w", closeErr)
	}
	db.syncMu.Unlock()
	// Last, so that the next Open finds the data file synced and closed.
	db.lock.release()
	return err
}

// closeReaders closes the older data files that are open for reading.
func (db *DB) closeReaders() {
	for number, f := range db.readers {
		// Nothing was written through f, so its Close has nothing to
		// report that matters.
		f.Close()
		delete(db.readers, number)
	}
}

// appendRecord writes record to the end of the newest data file and returns
// the number of that file and the offset of the record in it. If the record
// would take the file past the size limit, it starts the next file first
// and writes the record there.
//
// record may also be the records of a batch, one after the other. They are
// written as one and so stay together in one file.
//
// If the write fails, the file is left as it was before. If it cannot be,
// the store takes no more writes; see dataFile.append.
//
// With SyncAlways the record is synced to disk before appendRecord returns.
// If that fails, the record is taken out of the file again, and the store
// takes no more writes; see syncNewestLocked.
func (db *DB) appendRecord(record []byte) (file int, offset int64, err error) {
	if db.closed {
		return 0, 0, fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
	}
	if db.readOnly {
		return 0, 0, ErrReadOnly
	}
	if err := db.syncFailure(); err != nil {
		return 0, 0, err
	}
	// Before the next file is started: the file that was stopped has to
	// stay the newest, because only the newest file is repaired by Open.
	if db.active.stopped != nil {
		return 0, 0, db.active.stopped
	}
	// A file with no record in it takes any record, so that a record
	// larger than the limit has somewhere to go.
	empty := db.active.size <= int64(fileHeaderSize)
	if !empty && db.active.size+int64(len(record)) > db.maxFileSize {
		if err := db.rollover(); err != nil {
			return 0, 0, err
		}
	}
	if !db.active.hasHeader() {
		// An earlier write started this file and could not write its
		// header. The file is the newest all the same, so the header is
		// tried again here, and no other file is started.
		if err := db.writeNewestHeader(); err != nil {
			return 0, 0, err
		}
	}
	var fault *appendFault
	if db.failAppend != nil {
		fault = db.failAppend(record)
	}
	offset, err = db.active.append(record, fault)
	if err != nil {
		return 0, 0, err
	}
	switch db.syncMode {
	case SyncAlways:
		if err := db.syncNewest(); err != nil {
			// The caller is told that the write failed, so the record
			// must not be there for the next Open to find.
			db.active.takeBack(offset)
			return 0, 0, err
		}
	case SyncInterval:
		db.unsynced.Store(true)
	}
	return db.active.number, offset, nil
}

// reader returns the data file with the given number, open for reading.
func (db *DB) reader(number int) (*os.File, error) {
	if number == db.active.number {
		return db.active.f, nil
	}
	if f, ok := db.readers[number]; ok {
		return f, nil
	}
	f, err := os.Open(filepath.Join(db.dir, dataFileName(number)))
	if err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	if len(db.readers) >= maxOpenReaders {
		// Any one of them makes room: which files the next reads will
		// want is not known.
		for other, otherFile := range db.readers {
			otherFile.Close()
			delete(db.readers, other)
			break
		}
	}
	db.readers[number] = f
	return f, nil
}

// readValue reads the record of key at l from its data file with a single
// read, checks it, and returns its value.
func (db *DB) readValue(key []byte, l location) ([]byte, error) {
	f, err := db.reader(l.file)
	if err != nil {
		return nil, err
	}
	_, value, err := readRecord(f, key, l, nil)
	return value, err
}

// readRecord reads the record of key at l from the data file f with a
// single read and checks it. It returns the record and the value, which is
// a part of the record. The record is read into buf if that is large
// enough.
func readRecord(f *os.File, key []byte, l location, buf []byte) (record, value []byte, err error) {
	size := l.recordSize(key)
	if int64(cap(buf)) < size {
		buf = make([]byte, size)
	}
	record = buf[:size]
	if _, err := f.ReadAt(record, l.offset); err != nil {
		return nil, nil, fmt.Errorf("minikv: %s: cannot read the record at offset %d: %w", f.Name(), l.offset, err)
	}
	value, err = valueOfRecord(record, key)
	if err != nil {
		return nil, nil, fmt.Errorf("minikv: %s: corrupt record at offset %d: %w", f.Name(), l.offset, err)
	}
	return record, value, nil
}

// rollover syncs and closes the newest data file, starts the next one, and
// writes the hint file of the one it closed. It syncs in every sync mode: a
// file that is not the newest is never synced again.
//
// Once the next file is in the directory, it is the newest, also when its
// header cannot be written: rollover then returns the error, and the next
// write tries the header again. The file is not removed, and the one that
// was closed takes no more records, because a store that is open for
// reading only may have seen the new file by then, and takes that to mean
// that the one before it is complete.
func (db *DB) rollover() error {
	old, err := db.startNextDataFile()
	if err != nil {
		return err
	}
	headerErr := db.writeNewestHeader()
	// The hint file comes after the next data file exists, so that the
	// newest data file, which still grows, never has one. A store works
	// the same without a hint file, so failing to write it does not fail
	// the Put or Delete that caused the rollover.
	_ = writeHintFile(db.dir, old)
	return headerErr
}

// writeNewestHeader writes the header of the newest data file, which has
// none yet.
func (db *DB) writeNewestHeader() error {
	var fault *appendFault
	if db.failHeader != nil {
		fault = db.failHeader()
	}
	return db.active.writeHeader(fault)
}

// startNextDataFile syncs and closes the newest data file and makes a new
// one with the next number the newest. That one is empty: its header is
// still to be written. It returns the number of the file that it closed.
func (db *DB) startNextDataFile() (old int, err error) {
	// The background sync must not come upon a file that is closed.
	db.syncMu.Lock()
	defer db.syncMu.Unlock()
	if err := db.syncNewestLocked(); err != nil {
		return 0, err
	}
	next, err := startDataFile(db.dir, db.active.number+1)
	if err != nil {
		return 0, err
	}
	closed := db.active
	db.active = next
	if err := closed.f.Close(); err != nil {
		return 0, fmt.Errorf("minikv: %w", err)
	}
	return closed.number, nil
}

// Put stores value under key, replacing any value already there. The store
// keeps its own copy of both, so the caller may reuse the slices afterwards.
//
// In a store from Open, Put first appends a record to the newest data file
// and returns once the operating system has it. If that fails, Put returns the
// error and the store keeps the value it had: what was written of the record
// is taken out of the file again. Should that fail as well, the store takes
// no more writes until it is closed and opened again, and Put, Delete and
// Write return an error that says so. Open cuts such a record off.
//
// When the record is on disk, where a power loss cannot take it, is up to
// Options.Sync: within about a second by default, and before Put returns
// with SyncAlways. A sync that fails stops the store in the same way, and
// with SyncAlways the Put that it was for fails and its record is taken out
// of the file again.
func (db *DB) Put(key, value []byte) error {
	if db.active == nil {
		db.values[string(key)] = bytes.Clone(value)
		return nil
	}
	record, err := encodeRecord(key, value)
	if err != nil {
		return err
	}
	file, offset, err := db.appendRecord(record)
	if err != nil {
		return err
	}
	db.index.put(key, location{file: file, offset: offset, valueLen: uint32(len(value))})
	return nil
}

// Get returns the value stored under key, or ErrNotFound if there is none.
// The returned slice is a copy that the caller may modify.
//
// In a store from Open, Get reads the record of the key from its data file
// and checks it against its checksum. A record that cannot be read or is no
// longer what was written is an error that names the file and the offset.
func (db *DB) Get(key []byte) ([]byte, error) {
	if db.active == nil {
		value, ok := db.values[string(key)]
		if !ok {
			return nil, ErrNotFound
		}
		return bytes.Clone(value), nil
	}
	if db.closed {
		return nil, fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
	}
	if db.readOnly {
		if err := db.catchUp(); err != nil {
			return nil, err
		}
	}
	value, ok, err := db.lookup(key)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNotFound
	}
	return value, nil
}

// Delete removes key and its value. Deleting a key that is not in the store
// is not an error.
//
// In a store from Open, Delete first appends a tombstone record to the
// newest data file and returns once the operating system has it. If that fails, Delete
// returns the error and the key stays as it was, as with Put. The record is
// synced to disk as that of a Put is, see Options.Sync.
func (db *DB) Delete(key []byte) error {
	if db.active == nil {
		delete(db.values, string(key))
		return nil
	}
	// Also for a key that is not in the store.
	record, err := encodeTombstone(key)
	if err != nil {
		return err
	}
	if _, _, err := db.appendRecord(record); err != nil {
		return err
	}
	db.index.remove(key)
	return nil
}

// Scan calls visit for every key from start up to but not including end, in
// byte order, with the value stored under it. An empty or nil start stands
// for the first key of the store, and an empty or nil end for no end. Scan
// stops early when visit returns false. The slices that visit gets are
// copies that it may keep and modify.
//
// visit may use the store. Scan goes through the keys that the store held
// when Scan was called: a key that visit puts is not visited, a key that it
// deletes is left out if Scan has not come to it yet, and a value is the
// one that is stored when Scan comes to its key.
//
// In a store from Open, Scan reads each value from its data file as Get
// does. A record that cannot be read or is no longer what was written ends
// the scan with an error that names the file and the offset, after visit
// was called for the keys before it.
func (db *DB) Scan(start, end []byte, visit func(key, value []byte) bool) error {
	if db.active == nil {
		var keys []string
		for key := range db.values {
			if key >= string(start) && (len(end) == 0 || key < string(end)) {
				keys = append(keys, key)
			}
		}
		slices.Sort(keys)
		for _, key := range keys {
			value, ok := db.values[key]
			if !ok {
				continue
			}
			if !visit([]byte(key), bytes.Clone(value)) {
				break
			}
		}
		return nil
	}
	if db.closed {
		return fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
	}
	if db.readOnly {
		if err := db.catchUp(); err != nil {
			return err
		}
	}
	for _, k := range db.index.between(start, end) {
		// visit may have closed the store.
		if db.closed {
			return fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
		}
		key := []byte(k)
		value, ok, err := db.lookup(key)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if !visit(key, value) {
			break
		}
	}
	return nil
}

// Keys returns every key in the store, sorted in byte order. The result is
// empty when the store is. The returned slices are copies that the caller
// may modify.
func (db *DB) Keys() [][]byte {
	if db.active != nil {
		if db.readOnly && !db.closed {
			// Keys has no error to return. If the look at what the
			// writer has done fails, these are the keys of the look
			// before, and the next Get or Scan reports what is wrong.
			_ = db.catchUp()
		}
		return db.index.keys()
	}
	keys := make([][]byte, 0, len(db.values))
	for key := range db.values {
		keys = append(keys, []byte(key))
	}
	slices.SortFunc(keys, bytes.Compare)
	return keys
}
