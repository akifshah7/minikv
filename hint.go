package minikv

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
)

// A hint file lists the records of one data file without their values, so
// that Open can build the index from it instead of from the data file.
// It has the number of its data file, 000012.hint for 000012.data, and is
// written once, when that data file has taken its last record. Integers are
// little-endian.
//
// It starts with a 5-byte header: the four magic bytes, then one byte with
// the version of the format.
//
// Then comes one entry for every record of the data file, in file order,
// tombstones included:
//
//	offset  size  field
//	0       1     flags: bit 0 marks a tombstone, the other bits are zero
//	1       4     key length in bytes
//	5       4     value length in bytes, zero for a tombstone
//	9       8     offset in the data file at which the record starts
//	17      -     key
//
// It ends with a 20-byte trailer:
//
//	offset  size  field
//	0       8     number of entries
//	8       8     size of the data file in bytes
//	16      4     CRC-32C (Castagnoli) of every byte of the hint file before
//	              this field
const (
	hintMagic   = "MKVH"
	hintVersion = 1

	hintEntryHeaderSize = 17
	hintTrailerSize     = 20

	hintFileSuffix = ".hint"
	// A hint file is written under this longer name and renamed when it
	// is complete, so that a file with the real name is never half
	// written.
	hintTempSuffix = ".hint.tmp"
)

// hintFileName returns the name of the hint file of the data file with the
// given number, such as 000001.hint.
func hintFileName(number int) string {
	return fmt.Sprintf("%06d%s", number, hintFileSuffix)
}

// writeHintFile writes the hint file of the data file with the given number
// in dir, replacing one that is there. The data file must be intact from
// its header to its last record and must not be written to any more.
//
// The hint file appears under its name only when all of it is on disk. If
// anything fails, no hint file is written, and one that was there is left
// as it was.
func writeHintFile(dir string, number int) error {
	dataPath := filepath.Join(dir, dataFileName(number))
	data, err := os.Open(dataPath)
	if err != nil {
		return fmt.Errorf("minikv: %w", err)
	}
	defer data.Close()

	hints, err := newHintWriter(dir, number)
	if err != nil {
		return err
	}
	err = func() error {
		if err := checkHeader(data); err != nil {
			return err
		}
		end, whole, size, err := scanRecords(data, int64(fileHeaderSize), hints.add)
		if err == nil {
			err = notIntact(end, whole, size, "the data file")
		}
		if err != nil {
			return err
		}
		hints.finish(size)
		return hints.commit()
	}()
	if err != nil {
		hints.discard()
		return fmt.Errorf("minikv: writing the hint file of %s: %w", dataPath, err)
	}
	return nil
}

// hintWriter writes the hint file of one data file, an entry at a time as
// the data file is scanned. It writes under the temporary name; commit
// gives the file its real name, and discard removes it.
type hintWriter struct {
	path, temp string
	f          *os.File // nil once the file is closed
	w          *bufio.Writer
	sum        uint32 // the checksum of what was written so far
	entries    uint64
	entry      []byte // buffer for the entry being written
	// whole says that the file under the temporary name is a complete
	// hint file and on disk.
	whole bool
}

// newHintWriter starts the hint file of the data file with the given
// number in dir.
func newHintWriter(dir string, number int) (*hintWriter, error) {
	temp := filepath.Join(dir, fmt.Sprintf("%06d%s", number, hintTempSuffix))
	f, err := os.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return nil, fmt.Errorf("minikv: %w", err)
	}
	hw := &hintWriter{
		path: filepath.Join(dir, hintFileName(number)),
		temp: temp,
		f:    f,
		w:    bufio.NewWriterSize(f, 64<<10),
	}
	hw.write(append([]byte(hintMagic), hintVersion))
	return hw, nil
}

// write adds b to the file and to its checksum. A failed write is reported
// by the Flush in finish.
func (hw *hintWriter) write(b []byte) {
	hw.w.Write(b)
	hw.sum = crc32.Update(hw.sum, crcTable, b)
}

// add writes the entry of the record at offset in the data file, which has
// the header h and the key key. Records must be added in file order.
//
// The entry does not say whether the record is one of a batch. A hint file
// is for a data file that takes no more records, and every batch in such a
// file is complete.
func (hw *hintWriter) add(offset int64, h recordHeader, key []byte) {
	hw.entry = append(hw.entry[:0], h.flags&flagTombstone)
	hw.entry = binary.LittleEndian.AppendUint32(hw.entry, h.keyLen)
	hw.entry = binary.LittleEndian.AppendUint32(hw.entry, h.valueLen)
	hw.entry = binary.LittleEndian.AppendUint64(hw.entry, uint64(offset))
	hw.entry = append(hw.entry, key...)
	hw.write(hw.entry)
	hw.entries++
}

// finish completes the file after the last record of a data file of
// dataSize bytes, syncs it and closes it. It is still under its temporary
// name then. If that fails, the file is removed, and commit reports it.
func (hw *hintWriter) finish(dataSize int64) {
	trailer := binary.LittleEndian.AppendUint64(nil, hw.entries)
	trailer = binary.LittleEndian.AppendUint64(trailer, uint64(dataSize))
	hw.write(trailer)
	hw.w.Write(binary.LittleEndian.AppendUint32(nil, hw.sum))
	err := hw.w.Flush()
	if err == nil {
		err = hw.f.Sync()
	}
	if closeErr := hw.f.Close(); err == nil {
		err = closeErr
	}
	hw.f = nil
	if err != nil {
		hw.discard()
		return
	}
	hw.whole = true
}

// commit gives a file that finish completed its real name, replacing a
// hint file that is there.
func (hw *hintWriter) commit() error {
	if !hw.whole {
		return errors.New("the hint file could not be written")
	}
	return os.Rename(hw.temp, hw.path)
}

// discard removes the file under its temporary name, whatever state it is
// in.
func (hw *hintWriter) discard() {
	if hw.f != nil {
		hw.f.Close()
		hw.f = nil
	}
	hw.whole = false
	os.Remove(hw.temp)
}

// checkHints checks that hint is the whole content of a good hint file and
// returns the size that it records for its data file.
//
// A good hint file has the header, the checksum that its bytes give, and
// entries that this version understands and that account for every byte of
// the data file after its header: each record starts where the one before
// it ends, and the last ends at the size the trailer records.
func checkHints(hint []byte) (dataSize int64, err error) {
	if len(hint) < fileHeaderSize+hintTrailerSize {
		return 0, errors.New("the hint file is too short")
	}
	if !bytes.Equal(hint[:len(hintMagic)], []byte(hintMagic)) || hint[len(hintMagic)] != hintVersion {
		return 0, errors.New("not a hint file of this version")
	}
	trailer := hint[len(hint)-hintTrailerSize:]
	if sum := crc32.Checksum(hint[:len(hint)-4], crcTable); sum != binary.LittleEndian.Uint32(trailer[16:]) {
		return 0, errors.New("the hint file fails its checksum")
	}
	count := binary.LittleEndian.Uint64(trailer[0:])
	size := binary.LittleEndian.Uint64(trailer[8:])

	rest := hint[len(hintMagic)+1 : len(hint)-hintTrailerSize]
	next := uint64(fileHeaderSize) // where the next record starts
	var n uint64
	for len(rest) > 0 {
		if len(rest) < hintEntryHeaderSize {
			return 0, errors.New("the hint file ends inside an entry")
		}
		flags := rest[0]
		keyLen := binary.LittleEndian.Uint32(rest[1:])
		valueLen := binary.LittleEndian.Uint32(rest[5:])
		offset := binary.LittleEndian.Uint64(rest[9:])
		switch {
		case flags&^flagTombstone != 0:
			return 0, fmt.Errorf("hint entry %d has flags %02x, which this version does not know", n, flags)
		case flags&flagTombstone != 0 && valueLen != 0:
			return 0, fmt.Errorf("hint entry %d is a tombstone with a value", n)
		case offset != next:
			return 0, fmt.Errorf("hint entry %d is for a record at offset %d, but the record before it ends at %d", n, offset, next)
		case uint64(keyLen) > uint64(len(rest)-hintEntryHeaderSize):
			return 0, errors.New("the hint file ends inside a key")
		}
		rest = rest[hintEntryHeaderSize+int(keyLen):]
		next += recordHeaderSize + uint64(keyLen) + uint64(valueLen)
		n++
	}
	if n != count {
		return 0, fmt.Errorf("the hint file has %d entries and says it has %d", n, count)
	}
	if next != size {
		return 0, fmt.Errorf("the records of the hint file end at offset %d, and it says the data file is %d bytes", next, size)
	}
	return int64(size), nil
}

// applyHints applies the entries of hint, which must have passed
// checkHints, to ix as the records of the data file with the given number:
// a put makes its record the location of its key, a tombstone removes its
// key.
func applyHints(hint []byte, number int, ix *index) {
	rest := hint[len(hintMagic)+1 : len(hint)-hintTrailerSize]
	for len(rest) > 0 {
		flags := rest[0]
		keyLen := binary.LittleEndian.Uint32(rest[1:])
		valueLen := binary.LittleEndian.Uint32(rest[5:])
		offset := binary.LittleEndian.Uint64(rest[9:])
		key := rest[hintEntryHeaderSize : hintEntryHeaderSize+int(keyLen)]
		if flags&flagTombstone != 0 {
			ix.remove(key)
		} else {
			ix.put(key, location{file: number, offset: int64(offset), valueLen: valueLen})
		}
		rest = rest[hintEntryHeaderSize+int(keyLen):]
	}
}

// loadHintFile builds the part of ix that comes from the data file with the
// given number in dir, which is not the newest one, from its hint file
// instead of from the data file, and reports whether it did. It did not if
// there is no hint file, if the hint file is not a good one, or if it is
// not the hint of the data file as it is now; the data file then has to be
// scanned, and ix is untouched.
//
// The data file itself is only looked at for its header and its size. A
// data file that is shorter than its hint file says has lost its end, and
// that is an error.
func loadHintFile(dir string, number int, ix *index) (bool, error) {
	hint, err := os.ReadFile(filepath.Join(dir, hintFileName(number)))
	if err != nil {
		return false, nil
	}
	dataSize, err := checkHints(hint)
	if err != nil {
		return false, nil
	}

	// Whatever is wrong with the data file other than its size, the scan
	// finds it too and reports it.
	dataPath := filepath.Join(dir, dataFileName(number))
	data, err := os.Open(dataPath)
	if err != nil {
		return false, nil
	}
	defer data.Close()
	info, err := data.Stat()
	if err != nil {
		return false, nil
	}
	switch size := info.Size(); {
	case size < dataSize:
		return false, fmt.Errorf("minikv: %s: the file is %d bytes, but its hint file %s says it was %d bytes when it was closed: its end is missing",
			dataPath, size, hintFileName(number), dataSize)
	case size > dataSize:
		// The hint is of an earlier state of the file.
		return false, nil
	}
	if checkHeader(data) != nil {
		return false, nil
	}

	applyHints(hint, number, ix)
	return true, nil
}
