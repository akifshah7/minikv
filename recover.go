package minikv

import (
	"bufio"
	"fmt"
	"hash/crc32"
	"io"
	"os"
)

// replay reads the records of the data file f, which has the given number,
// in file order and applies each one to ix: a put makes its record the
// location of its key, a tombstone removes its key. If hints is not nil,
// every record is added to it as well. replay returns what scanRecords
// returns.
func replay(f *os.File, number int, ix *index, hints *hintWriter) (end, size int64, err error) {
	return scanRecords(f, func(offset int64, h recordHeader, key []byte) {
		if h.flags&flagTombstone != 0 {
			ix.remove(key)
		} else {
			ix.put(key, location{file: number, offset: offset, valueLen: h.valueLen})
		}
		if hints != nil {
			hints.add(offset, h, key)
		}
	})
}

// scanRecords reads the records of the data file f in file order and calls
// visit for each one with the offset at which the record starts, its header
// and its key. The key is only good until visit returns. scanRecords
// returns the size of the file and the offset at which its good records
// end.
//
// The two differ when the last record of the file is not whole: its bytes
// stop before the record is complete, or they are all there but fail the
// checksum. That is what a crash in the middle of a write leaves, and it is
// for the caller to decide what to do about it. A record that fails its
// checksum with more bytes after it is corruption, and an error.
func scanRecords(f *os.File, visit func(offset int64, h recordHeader, key []byte)) (end, size int64, err error) {
	info, err := f.Stat()
	if err != nil {
		return 0, 0, err
	}
	size = info.Size()
	offset := int64(fileHeaderSize)
	reader := bufio.NewReaderSize(io.NewSectionReader(f, offset, size-offset), 64<<10)

	var header [recordHeaderSize]byte
	var body []byte
	for offset < size {
		remaining := size - offset
		if remaining < recordHeaderSize {
			break
		}
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			return 0, 0, err
		}
		h := decodeRecordHeader(header[:])

		// The lengths are checked against the file before anything is
		// allocated, so a damaged length cannot ask for gigabytes.
		bodySize := int64(h.keyLen) + int64(h.valueLen)
		recordSize := recordHeaderSize + bodySize
		if recordSize > remaining {
			break
		}
		if int64(cap(body)) < bodySize {
			body = make([]byte, bodySize)
		}
		body = body[:bodySize]
		if _, err := io.ReadFull(reader, body); err != nil {
			return 0, 0, err
		}

		sum := crc32.Update(crc32.Checksum(header[4:], crcTable), crcTable, body)
		if sum != h.checksum {
			if recordSize == remaining {
				break
			}
			return 0, 0, fmt.Errorf("corrupt record at offset %d: its checksum is %08x, but its bytes give %08x", offset, h.checksum, sum)
		}
		if h.flags&^flagTombstone != 0 {
			return 0, 0, fmt.Errorf("record at offset %d has flags %02x, which this version does not know", offset, h.flags)
		}
		if h.flags&flagTombstone != 0 && h.valueLen != 0 {
			return 0, 0, fmt.Errorf("record at offset %d is a tombstone with a value of %d bytes", offset, h.valueLen)
		}
		visit(offset, h, body[:h.keyLen])
		offset += recordSize
	}
	return offset, size, nil
}
