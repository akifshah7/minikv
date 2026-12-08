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
// for the caller to decide what to do about it. It is also what a record
// in the middle of the file looks like when one of its lengths is damaged
// and takes it to the end of the file or past it; findGoodRecord tells the
// two apart. A record that fails its checksum with more bytes after it is
// corruption, and an error.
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

// goodRecordSearchLimit is how many bytes a search for a good record may
// checksum before it gives up, which takes it a second or two. Bytes that
// are not records seldom look like the header of one, so a search of text
// or of random bytes checksums next to nothing. The limit is there for
// binary values that are mostly zeros, such as megabytes of small four-byte
// numbers: about every other offset in them looks like a header with
// lengths that fit, some with megabytes to checksum, and without a limit
// Open could be at it for hours.
var goodRecordSearchLimit int64 = 4 << 30

// findGoodRecord looks in the first size bytes of the data file f for a
// record that starts after the offset bad, is whole, and has a good
// checksum and flags that this version knows. It returns the offset of the
// one it finds.
//
// It is what tells damage from a write that a crash cut short, for the
// record at bad that scanRecords stopped at. A torn write is the last thing
// in its file, so no record follows it; a record with a damaged length has
// the records that were written after it behind it.
//
// It looks for the first such record. If that search reaches
// goodRecordSearchLimit, it looks for one that ends where the file ends
// instead, which is what the last record of a file does when there is
// damage further up and nothing else is wrong. Hardly any offset has
// lengths that add up to that, so this search is quick whatever the bytes
// are. What is not found then is a good record after the damage in a file
// that does not end with one, because it has a torn write or more damage
// behind it.
func findGoodRecord(f *os.File, bad, size int64) (at int64, found bool, err error) {
	at, found, givenUp, err := searchGoodRecord(f, bad, size, false)
	if givenUp {
		at, found, _, err = searchGoodRecord(f, bad, size, true)
	}
	return at, found, err
}

// searchGoodRecord is the search of findGoodRecord: for the first good
// record after bad, or with endsFile set, for the first one that ends at
// size. It also reports whether it gave up at goodRecordSearchLimit.
//
// It tries every offset as the start of a record: nothing says where the
// record after a damaged one starts, since the length of the damaged one
// may be what is wrong.
func searchGoodRecord(f *os.File, bad, size int64, endsFile bool) (at int64, found, givenUp bool, err error) {
	const windowSize = 64 << 10
	window := make([]byte, windowSize)
	var body []byte
	var checksummed int64

	// Each round looks at the offsets whose record header is in the
	// window, and the next window starts with the last bytes of this one,
	// which are too few for a header.
	for start := bad + 1; size-start >= recordHeaderSize; {
		n := min(int64(len(window)), size-start)
		if _, err := f.ReadAt(window[:n], start); err != nil {
			return 0, false, false, err
		}
		for i := int64(0); i+recordHeaderSize <= n; i++ {
			header := window[i : i+recordHeaderSize]
			h := decodeRecordHeader(header)
			if h.flags&^flagTombstone != 0 || (h.flags&flagTombstone != 0 && h.valueLen != 0) {
				continue
			}
			bodySize := int64(h.keyLen) + int64(h.valueLen)
			offset := start + i
			if rest := size - offset - recordHeaderSize; bodySize > rest || (endsFile && bodySize != rest) {
				continue
			}
			if checksummed += recordHeaderSize + bodySize; checksummed > goodRecordSearchLimit {
				return 0, false, true, nil
			}

			candidate := window[i+recordHeaderSize : n]
			if int64(len(candidate)) >= bodySize {
				candidate = candidate[:bodySize]
			} else {
				if int64(cap(body)) < bodySize {
					body = make([]byte, bodySize)
				}
				candidate = body[:bodySize]
				if _, err := f.ReadAt(candidate, offset+recordHeaderSize); err != nil {
					return 0, false, false, err
				}
			}
			if crc32.Update(crc32.Checksum(header[4:], crcTable), crcTable, candidate) == h.checksum {
				return offset, true, false, nil
			}
		}
		start += n - (recordHeaderSize - 1)
	}
	return 0, false, false, nil
}
