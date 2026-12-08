package minikv

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Every data file starts with a 5-byte header: the four magic bytes, then
// one byte with the version of the format.
const (
	fileMagic      = "MKVD"
	fileVersion    = 1
	fileHeaderSize = len(fileMagic) + 1

	dataFileSuffix = ".data"
)

// dataFileName returns the name of the data file with the given number,
// such as 000001.data.
func dataFileName(number int) string {
	return fmt.Sprintf("%06d%s", number, dataFileSuffix)
}

// parseDataFileName returns the number of the data file called name. It
// reports false for any name that dataFileName would not produce.
func parseDataFileName(name string) (number int, ok bool) {
	digits, ok := strings.CutSuffix(name, dataFileSuffix)
	if !ok {
		return 0, false
	}
	number, err := strconv.Atoi(digits)
	if err != nil || number < 1 || dataFileName(number) != name {
		return 0, false
	}
	return number, true
}

// isTempFileName reports whether name is one that the store writes a data
// file or a hint file under until it is complete, such as 000001.data.tmp
// or 000001.hint.tmp.
func isTempFileName(name string) bool {
	for _, suffix := range []string{mergeTempSuffix, hintTempSuffix} {
		if digits, ok := strings.CutSuffix(name, suffix); ok {
			_, ok := parseDataFileName(digits + dataFileSuffix)
			return ok
		}
	}
	return false
}

// listDataFiles returns the numbers of the data files in dir, lowest first,
// and the names of the files in it that have a temporary name: what a run
// that did not get to finish a hint file or a merge left behind. Anything
// else in the directory is ignored.
func listDataFiles(dir string) (numbers []int, leftovers []string, err error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("minikv: %w", err)
	}
	for _, entry := range entries {
		if number, ok := parseDataFileName(entry.Name()); ok {
			numbers = append(numbers, number)
		} else if entry.Type().IsRegular() && isTempFileName(entry.Name()) {
			leftovers = append(leftovers, entry.Name())
		}
	}
	slices.Sort(numbers)
	return numbers, leftovers, nil
}

// removeLeftovers removes the files with the given names from dir. They
// are files under temporary names that an earlier run left behind, which
// nothing reads. One that cannot be removed stays: the store works the same
// with it there.
func removeLeftovers(dir string, leftovers []string) {
	for _, name := range leftovers {
		os.Remove(filepath.Join(dir, name))
	}
}

// dataFile is the newest data file of a store, open for appending and for
// reading the records in it.
type dataFile struct {
	f      *os.File
	number int
	// size is the length of the file in bytes.
	size int64
	// stopped is nil until a write to the file fails and what it wrote
	// cannot be taken out of the file again. It is then the error of
	// every later write: a record behind those bytes would be a record
	// behind damage.
	stopped error
	// stoppedAt is where those bytes start, in a file that is stopped.
	stoppedAt int64
	// nextPath is the path of the data file with the next number, in a
	// store that is open for reading only.
	nextPath string
}

// appendFault is what a test makes go wrong in one append to a data file:
// the write fails with Err once the first Written bytes of the record are
// in the file, and with Stuck those bytes cannot be removed again.
type appendFault struct {
	Err     error
	Written int
	Stuck   bool
}

// createDataFile creates the data file with the given number in dir, which
// must not have one yet, and writes its header.
func createDataFile(dir string, number int) (*dataFile, error) {
	d, err := startDataFile(dir, number)
	if err != nil {
		return nil, err
	}
	if err := d.writeHeader(nil); err != nil {
		d.f.Close()
		return nil, err
	}
	return d, nil
}

// startDataFile creates the data file with the given number in dir, which
// must not have one yet. The file is empty: its header is still to be
// written, by writeHeader.
func startDataFile(dir string, number int) (*dataFile, error) {
	path := filepath.Join(dir, dataFileName(number))
	// O_APPEND makes every write land at the end of the file.
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	return &dataFile{f: f, number: number}, nil
}

// hasHeader reports whether the header of the file is written. It is not
// in a file that was just started, and in one whose header could not be
// written: size is then short of a header, and is what such a write left
// in the file, which is nothing if it could be removed.
func (d *dataFile) hasHeader() bool {
	return d.size >= int64(fileHeaderSize)
}

// writeHeader writes the header of a file that has none yet. If the write
// fails, it takes what it wrote out of the file again; the file is still
// without its header then, and writeHeader can be called again.
//
// fault is nil, except in tests.
func (d *dataFile) writeHeader(fault *appendFault) error {
	if d.size > 0 {
		// An earlier try left the first bytes of a header.
		if err := d.f.Truncate(0); err != nil {
			return fmt.Errorf("minikv: %w", err)
		}
		d.size = 0
	}
	header := fileHeader()
	var n int
	var err error
	if fault == nil {
		n, err = d.f.Write(header)
	} else if n, err = d.f.Write(header[:fault.Written]); err == nil {
		err = fault.Err
	}
	if err == nil {
		d.size = int64(n)
		return nil
	}
	if (fault == nil || !fault.Stuck) && d.f.Truncate(0) == nil {
		n = 0
	}
	// A whole header that could not be removed is a header.
	d.size = int64(n)
	return fmt.Errorf("minikv: %w", err)
}

// openNewestDataFile opens the data file with the given number in dir,
// which must be the newest one, applies its records to ix and leaves it
// ready for appending.
//
// Only the newest file can have been cut short by a crash, so only here is
// that repaired: a header that is incomplete is completed, and a last
// record that is incomplete or fails its checksum is cut off. If it is a
// record of a batch, or the file ends in a batch without its end, the whole
// batch is cut off: a batch counts together or not at all.
//
// A record with a damaged length can look like that too, with all the
// records after it as a part of it. So nothing is cut off while a good
// record follows: that is damage, and an error that leaves the file alone.
func openNewestDataFile(dir string, number int, ix *index) (*dataFile, error) {
	path := filepath.Join(dir, dataFileName(number))
	f, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND, 0)
	if err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	size, err := func() (int64, error) {
		if err := completeHeader(f); err != nil {
			return 0, err
		}
		end, whole, size, err := replay(f, number, int64(fileHeaderSize), ix, nil)
		if err != nil || end == size {
			return size, err
		}
		if whole < size {
			if at, found, err := findGoodRecord(f, whole, size); err != nil {
				return 0, err
			} else if found {
				return 0, fmt.Errorf("corrupt record at offset %d: it is incomplete or fails its checksum, and it is not a write that a crash cut short, because a good record follows it at offset %d", whole, at)
			}
		}
		return end, f.Truncate(end)
	}()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("minikv: %s: %w", path, err)
	}
	return &dataFile{f: f, number: number, size: size}, nil
}

// replayOldDataFile applies the records of the data file with the given
// number in dir, which is not the newest one, to ix. The file is opened for
// reading only and must be intact from its header to its last record.
//
// If hints is not nil, the hint file of the data file is written through
// it on the way, and finished if the data file is intact.
func replayOldDataFile(dir string, number int, ix *index, hints *hintWriter) error {
	path := filepath.Join(dir, dataFileName(number))
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("minikv: %w", err)
	}
	defer f.Close()

	err = checkHeader(f)
	if err == nil {
		var end, whole, size int64
		end, whole, size, err = replay(f, number, int64(fileHeaderSize), ix, hints)
		if err == nil {
			err = notIntact(end, whole, size, "a data file that is not the newest")
		}
		if err == nil && hints != nil {
			hints.finish(size)
		}
	}
	if err != nil {
		return fmt.Errorf("minikv: %s: %w", path, err)
	}
	return nil
}

// notIntact returns the error for a data file that scanRecords returned
// end, whole and size for and that must not end in a record that is not
// whole or in a batch without its end, and nil for a file that does not.
// which says what file that is.
func notIntact(end, whole, size int64, which string) error {
	switch {
	case whole != size:
		return fmt.Errorf("incomplete or corrupt record at offset %d, at the end of %s", whole, which)
	case end != size:
		return fmt.Errorf("the batch that starts at offset %d is not complete, at the end of %s", end, which)
	}
	return nil
}

func fileHeader() []byte {
	return append([]byte(fileMagic), fileVersion)
}

// errShortHeader is returned by checkHeader for a file that holds only the
// first bytes of a file header, or nothing.
var errShortHeader = errors.New("the file ends before the end of its file header")

// checkHeader checks that f starts with a file header this version
// understands.
func checkHeader(f *os.File) error {
	want := fileHeader()
	header := make([]byte, fileHeaderSize)
	n, err := f.ReadAt(header, 0)
	if err != nil && err != io.EOF {
		return err
	}
	if n < fileHeaderSize {
		if bytes.HasPrefix(want, header[:n]) {
			return errShortHeader
		}
		return fmt.Errorf("not a minikv data file: it is %d bytes long, shorter than the %d-byte file header, and starts with % x", n, fileHeaderSize, header[:n])
	}
	if string(header[:len(fileMagic)]) != fileMagic {
		return fmt.Errorf("not a minikv data file: it starts with % x, not with the magic number % x", header[:len(fileMagic)], fileMagic)
	}
	if version := header[len(fileMagic)]; version != fileVersion {
		return fmt.Errorf("data file format version %d is not supported, only version %d is", version, fileVersion)
	}
	return nil
}

// completeHeader is checkHeader for the newest file: a header whose write
// was cut short, which includes an empty file, is replaced by a whole one.
func completeHeader(f *os.File) error {
	err := checkHeader(f)
	if err != errShortHeader {
		return err
	}
	if err := f.Truncate(0); err != nil {
		return err
	}
	_, err = f.Write(fileHeader())
	return err
}

// append writes record, which may be the records of a batch one after the
// other, at the end of the file with a single write and no buffering, so
// the operating system has all of it when append returns. It returns the
// offset in the file at which the record starts.
//
// If the write fails, append takes what it wrote out of the file again, so
// that the file is as it was. If that fails too, the file is stopped, and
// must not be appended to again: DB.appendRecord sees to that.
//
// fault is nil, except in tests.
func (d *dataFile) append(record []byte, fault *appendFault) (offset int64, err error) {
	offset = d.size
	var n int
	if fault == nil {
		n, err = d.f.Write(record)
	} else if n, err = d.f.Write(record[:fault.Written]); err == nil {
		err = fault.Err
	}
	if err == nil {
		d.size += int64(n)
		return offset, nil
	}

	undoErr := errors.New("a test keeps them there")
	if fault == nil || !fault.Stuck {
		undoErr = d.f.Truncate(offset)
	}
	if undoErr != nil {
		d.stoppedAt = offset
		d.size += int64(n)
		d.stopped = fmt.Errorf("minikv: %s takes no more writes: an earlier write to it failed and the bytes it left in the file could not be removed. Open cuts them off, so close the store and open it again", d.f.Name())
		return 0, fmt.Errorf("minikv: %w; the %d bytes it left in the file could not be removed (%v), so the store takes no more writes until it is opened again", err, n, undoErr)
	}
	return 0, fmt.Errorf("minikv: %w", err)
}

// takeBack removes what the last append wrote at offset from the file
// again, after a sync of it that failed. If it cannot be removed, it stays
// where it is, and the next Open finds it.
func (d *dataFile) takeBack(offset int64) {
	if d.f.Truncate(offset) == nil {
		d.size = offset
	}
}
