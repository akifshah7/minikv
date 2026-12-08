package minikv

import (
	"bufio"
	"cmp"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
)

// Damage is a part of a data file that Verify could not read as good
// records.
type Damage struct {
	// File is the path of the data file.
	File string
	// Offset is where the part starts in the file, and Size is its length
	// in bytes. It is one record where Verify can tell where the record
	// ends, and else everything up to the next good record or the end of
	// the file. Both are zero for a file that is missing.
	Offset, Size int64
	// Problem says what is wrong.
	Problem string
	// Keys are the keys whose values are in the part, in byte order: a
	// Get of any of them fails. There are none if the part holds only
	// what the store no longer reads: values that were replaced or
	// deleted since, and the records of deletes.
	Keys [][]byte
}

// Verification is what Verify found.
type Verification struct {
	// Files is the number of data files of the store.
	Files int
	// Records is the number of good records in them, with those that the
	// store no longer reads.
	Records int64
	// Damage is every part of the files that is not a good record, in
	// the order of the files and of the offsets in each.
	Damage []Damage
}

// Verify reads every record in every data file of the store and checks it
// against its checksum, as Get does for the one record it reads. It
// returns what it read and every part of the files that is not a good
// record, with the keys whose values are lost with it. It changes nothing
// and repairs nothing.
//
// Open does not do this: it takes the keys of a data file that is full
// from its hint file, and so finds no damage in the data file itself.
//
// The error is for a store that is closed or a file that cannot be read
// at all. Damage is not an error. A store from New has no files, and
// nothing to verify.
//
// In a store that is open for reading only, Verify first reads what the
// other program has written. If that program merges while Verify reads,
// what looks like damage may be files that changed, so Verify then reads
// them again. A last record of the newest file that is not whole is a
// write in progress to such a store, and not damage.
func (db *DB) Verify() (Verification, error) {
	if db.active == nil {
		return Verification{}, nil
	}
	if db.closed {
		return Verification{}, fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
	}
	for try := 1; ; try++ {
		if db.readOnly {
			if err := db.catchUp(); err != nil {
				return Verification{}, err
			}
		}
		v, err := db.verify()
		if !db.readOnly || try == 20 || (err == nil && len(v.Damage) == 0) || db.loaded.unchanged() {
			return v, err
		}
		if reloadErr := db.reload(); reloadErr != nil {
			// A store with damage may be one that cannot be read from
			// the start again. What was found in the files then stands,
			// unless they would not hold still.
			if err != nil || errors.Is(reloadErr, errStoreChanged) {
				return Verification{}, reloadErr
			}
			return v, nil
		}
	}
}

// damage is a Damage before it is given out: of the data file with the
// number file, from the offset start up to end.
type damage struct {
	file       int
	start, end int64
	problem    string
	keys       []string
}

// verify is Verify for a store from Open, on the files as they are.
func (db *DB) verify() (Verification, error) {
	var v Verification
	if db.active.f == nil {
		// Open for reading only, and no data file yet.
		return v, nil
	}

	// The data files that are there, and those that the index has
	// records in, which should be there.
	numbers, _, err := listDataFiles(db.dir)
	if err != nil {
		return v, err
	}
	files := []int{db.active.number}
	for _, number := range numbers {
		if number < db.active.number {
			files = append(files, number)
		}
	}
	for number := range db.index.sizesBefore(db.active.number) {
		files = append(files, number)
	}
	slices.Sort(files)
	files = slices.Compact(files)
	v.Files = len(files)

	var found []damage
	current := 0
	for _, number := range files {
		bad, records, live, err := db.verifyFile(number)
		if err != nil {
			return v, err
		}
		found = append(found, bad...)
		v.Records += records
		current += live
	}

	// Every key of the index should have been seen as a good record at
	// its place. Those that were not are in a part that is damaged, or
	// the index has them where no record of theirs is.
	if len(found) > 0 || current != db.index.len() {
		if found, err = db.blame(found, current); err != nil {
			return v, err
		}
	}
	for _, d := range found {
		slices.Sort(d.keys)
		keys := make([][]byte, len(d.keys))
		for i, key := range d.keys {
			keys[i] = []byte(key)
		}
		out := Damage{File: filepath.Join(db.dir, dataFileName(d.file)), Offset: d.start, Problem: d.problem, Keys: keys}
		if d.end != math.MaxInt64 {
			out.Size = d.end - d.start
		}
		v.Damage = append(v.Damage, out)
	}
	return v, nil
}

// checkedRecord is what checkRecord found where a record should start.
type checkedRecord struct {
	h   recordHeader
	key []byte
	// size is the size of the record by the lengths in its header. It is
	// zero if those take it past the end of the file, or the file ends
	// before the header does.
	size int64
	// problem says what is wrong with the record, and is empty for a good
	// one. With sure set, the record is what was written and its size is
	// right: what is wrong is what it says.
	problem string
	sure    bool
}

// checkRecord reads the record that starts where r is, with remaining
// bytes left of the file. The key is in *body, and only good until the
// next call.
func checkRecord(r io.Reader, remaining int64, body *[]byte) (c checkedRecord, err error) {
	if remaining < recordHeaderSize {
		c.problem = fmt.Sprintf("the file ends %d bytes into the header of a record", remaining)
		if remaining == 1 {
			c.problem = "the file ends 1 byte into the header of a record"
		}
		return c, nil
	}
	var header [recordHeaderSize]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return c, err
	}
	c.h = decodeRecordHeader(header[:])
	// Checked against the file before anything is allocated, as in
	// scanRecords.
	bodySize := int64(c.h.keyLen) + int64(c.h.valueLen)
	if recordHeaderSize+bodySize > remaining {
		c.problem = fmt.Sprintf("the lengths in its header, %d for the key and %d for the value, take the record past the end of the file", c.h.keyLen, c.h.valueLen)
		return c, nil
	}
	c.size = recordHeaderSize + bodySize
	if int64(cap(*body)) < bodySize {
		*body = make([]byte, bodySize)
	}
	*body = (*body)[:bodySize]
	if _, err := io.ReadFull(r, *body); err != nil {
		return c, err
	}
	c.key = (*body)[:c.h.keyLen]

	sum := crc32.Update(crc32.Checksum(header[4:], crcTable), crcTable, *body)
	switch {
	case sum != c.h.checksum:
		c.problem = fmt.Sprintf("its checksum is %08x, but its bytes give %08x", c.h.checksum, sum)
	case !knownFlags(c.h.flags):
		c.problem, c.sure = fmt.Sprintf("it has flags %02x, which this version does not know", c.h.flags), true
	case c.h.flags&flagTombstone != 0 && c.h.valueLen != 0:
		c.problem, c.sure = fmt.Sprintf("it is the record of a delete with a value of %d bytes", c.h.valueLen), true
	}
	return c, nil
}

// verifyFile reads the data file with the given number from its first
// record to its last. It returns the parts that are not good records, the
// number of good records, and how many of those are the record that the
// index has for their key.
//
// The newest file is read as far as the store has written or read it,
// without what a write that failed left at its end.
func (db *DB) verifyFile(number int) (bad []damage, records int64, live int, err error) {
	f, limit := db.active.f, db.active.size
	if number != db.active.number {
		path := filepath.Join(db.dir, dataFileName(number))
		if f, err = os.Open(path); errors.Is(err, fs.ErrNotExist) {
			return []damage{{file: number, end: math.MaxInt64, problem: "the file is missing"}}, 0, 0, nil
		} else if err != nil {
			return nil, 0, 0, fmt.Errorf("minikv: %w", err)
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return nil, 0, 0, fmt.Errorf("minikv: %w", err)
		}
		limit = info.Size()
	} else if limit < int64(fileHeaderSize) {
		// The header of the newest file is not written yet: in a store
		// that is open for reading only, the writer has not got to it,
		// and in one that writes, the write of it failed and is tried
		// again with the next record. There is no record to check.
		return nil, 0, 0, nil
	} else if db.active.stopped != nil {
		// What a write that failed left behind is not a part of the
		// store, and the next Open cuts it off.
		limit = db.active.stoppedAt
	}
	fail := func(err error) ([]damage, int64, int, error) {
		return nil, 0, 0, fmt.Errorf("minikv: %s: %w", f.Name(), err)
	}
	if err := checkHeader(f); err != nil {
		return []damage{{file: number, end: limit, problem: err.Error()}}, 0, 0, nil
	}

	from := func(offset int64) *bufio.Reader {
		return bufio.NewReaderSize(io.NewSectionReader(f, offset, limit-offset), 64<<10)
	}
	offset := int64(fileHeaderSize)
	reader := from(offset)
	var body []byte
	// known is where the index has records in this file, lowest offset
	// first. It is only made when a part of the file is damaged.
	var known []int64
	// good counts the good record c at offset and returns where it ends.
	good := func(offset int64, c checkedRecord) int64 {
		records++
		if c.h.flags&flagTombstone == 0 {
			if l, ok := db.index.get(c.key); ok && l.file == number && l.offset == offset && l.valueLen == c.h.valueLen {
				live++
			}
		}
		return offset + c.size
	}
	for offset < limit {
		c, err := checkRecord(reader, limit-offset, &body)
		if err != nil {
			return fail(err)
		}
		if c.problem == "" {
			offset = good(offset, c)
			continue
		}

		// Where the next record starts is only sure if this one is what
		// was written. If not, the lengths in its header may be what is
		// wrong: they are right if the index has a record of that key
		// and that size here, if the file ends where they say the record
		// does, or if a good record starts there. Failing that, the part
		// goes on to the next good record, which is searched for at every
		// offset, or to the next record that the index has.
		d := damage{file: number, start: offset, end: limit, problem: c.problem}
		if c.size > 0 && !c.sure {
			l, ok := db.index.get(c.key)
			c.sure = ok && l.file == number && l.offset == offset && l.valueLen == c.h.valueLen
		}
		if c.size > 0 && (c.sure || offset+c.size == limit) {
			d.end = offset + c.size
		} else {
			if c.size > 0 {
				next, err := checkRecord(reader, limit-offset-c.size, &body)
				if err != nil {
					return fail(err)
				}
				if next.problem == "" {
					d.end = offset + c.size
					bad = append(bad, d)
					offset = good(d.end, next)
					continue
				}
			}
			// No further than the next record that the index has in
			// this file, which may be damaged as well.
			if known == nil {
				known = db.index.offsetsIn(number)
			}
			if i, _ := slices.BinarySearch(known, offset+1); i < len(known) && known[i] < limit {
				d.end = known[i]
			}
			at, ok, err := findGoodRecord(f, offset, d.end)
			if err != nil {
				return fail(err)
			}
			if ok {
				d.end = at
			}
			reader = from(d.end)
		}
		bad = append(bad, d)
		offset = d.end
	}
	return bad, records, live, nil
}

// blame says for every part in found which keys of the index have their
// record in it, and adds a part for every other key whose record is not
// at the place that the index has for it. current is how many keys have
// been seen as a good record at their place.
func (db *DB) blame(found []damage, current int) ([]damage, error) {
	// Sorted by file and offset already, since that is the order in which
	// the files were read.
	in := func(l location) *damage {
		i, _ := slices.BinarySearchFunc(found, l, func(d damage, l location) int {
			if c := cmp.Compare(d.file, l.file); c != 0 {
				return c
			}
			if d.end <= l.offset {
				return -1
			}
			return 0
		})
		if i < len(found) && found[i].file == l.file && found[i].start <= l.offset {
			return &found[i]
		}
		return nil
	}
	db.index.each(func(key string, l location) {
		if d := in(l); d != nil {
			d.keys = append(d.keys, key)
			current++
		}
	})
	if current == db.index.len() {
		return found, nil
	}

	// Some keys are neither in a damaged part nor where the index has
	// them. Which ones, only reading the record of every key can say.
	var misplaced []damage
	var buf []byte
	var failed error
	db.index.each(func(key string, l location) {
		if failed != nil || in(l) != nil {
			return
		}
		f, err := db.reader(l.file)
		if err != nil {
			failed = err
			return
		}
		size := l.recordSize([]byte(key))
		if int64(cap(buf)) < size {
			buf = make([]byte, size)
		}
		buf = buf[:size]
		problem := ""
		if _, err := f.ReadAt(buf, l.offset); err == io.EOF {
			problem = "the file ends before the record does"
		} else if err != nil {
			failed = fmt.Errorf("minikv: %s: cannot read the record at offset %d: %w", f.Name(), l.offset, err)
			return
		} else if _, err := valueOfRecord(buf, []byte(key)); err != nil {
			problem = err.Error()
		}
		if problem != "" {
			misplaced = append(misplaced, damage{file: l.file, start: l.offset, end: l.offset + size,
				problem: "the store has the record of a key here, but " + problem, keys: []string{key}})
		}
	})
	if failed != nil {
		return nil, failed
	}
	found = append(found, misplaced...)
	slices.SortFunc(found, func(a, b damage) int {
		if c := cmp.Compare(a.file, b.file); c != 0 {
			return c
		}
		return cmp.Compare(a.start, b.start)
	})
	return found, nil
}
