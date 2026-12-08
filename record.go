package minikv

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"math"
)

// A record on disk is a 13-byte header followed by the key and the value.
// Integers are little-endian.
//
//	offset  size  field
//	0       4     CRC-32C (Castagnoli) of every byte after this field
//	4       1     flags: bit 0 marks a tombstone, bit 1 a record of a batch,
//	              bit 2 the last record of its batch; the other bits are
//	              zero
//	5       4     key length in bytes
//	9       4     value length in bytes
//	13      -     key, then value
//
// A tombstone records the deletion of its key and has an empty value.
//
// The records that one Write of a Batch appends are a batch: they count
// together or not at all. Each of them has the batch flag, and the last one
// has the flag that ends the batch as well, so a batch whose end is missing
// can be told from a whole one. A record without the batch flag stands for
// itself.
const (
	recordHeaderSize = 13

	flagTombstone = 1 << 0
	flagBatch     = 1 << 1
	flagBatchEnd  = 1 << 2

	batchFlags = flagBatch | flagBatchEnd

	// The length fields are 32 bits wide.
	maxKeySize   = math.MaxUint32
	maxValueSize = math.MaxUint32
)

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// checkRecordSizes reports whether a key and a value of these lengths fit
// in a record.
func checkRecordSizes(keyLen, valueLen int) error {
	if uint64(keyLen) > maxKeySize {
		return fmt.Errorf("minikv: key of %d bytes is too long, the limit is %d", keyLen, uint64(maxKeySize))
	}
	if uint64(valueLen) > maxValueSize {
		return fmt.Errorf("minikv: value of %d bytes is too long, the limit is %d", valueLen, uint64(maxValueSize))
	}
	return nil
}

// recordHeader is the fixed-size start of a record.
type recordHeader struct {
	checksum uint32
	flags    byte
	keyLen   uint32
	valueLen uint32
}

// decodeRecordHeader reads a record header from the first recordHeaderSize
// bytes of b. It checks nothing: the fields are whatever the bytes say.
func decodeRecordHeader(b []byte) recordHeader {
	return recordHeader{
		checksum: binary.LittleEndian.Uint32(b[0:]),
		flags:    b[4],
		keyLen:   binary.LittleEndian.Uint32(b[5:]),
		valueLen: binary.LittleEndian.Uint32(b[9:]),
	}
}

// knownFlags reports whether flags are flags that this version writes: no
// other bit than the three above, and no end of a batch on a record that is
// not in one.
func knownFlags(flags byte) bool {
	return flags&^(flagTombstone|batchFlags) == 0 && flags&batchFlags != flagBatchEnd
}

// valueOfRecord returns the value in record, which must be the whole record
// of a put of key. It is an error if the bytes fail their checksum or are a
// good record of something else. The value is a part of record, not a copy.
func valueOfRecord(record, key []byte) ([]byte, error) {
	h := decodeRecordHeader(record)
	if sum := crc32.Checksum(record[4:], crcTable); sum != h.checksum {
		return nil, fmt.Errorf("its checksum is %08x, but its bytes give %08x", h.checksum, sum)
	}
	valueStart := recordHeaderSize + len(key)
	value := record[valueStart:]
	if h.flags&flagTombstone != 0 || !knownFlags(h.flags) || uint64(h.keyLen) != uint64(len(key)) || uint64(h.valueLen) != uint64(len(value)) ||
		!bytes.Equal(record[recordHeaderSize:valueStart], key) {
		return nil, errors.New("it is not the record that the store wrote there for this key")
	}
	return value, nil
}

// encodeRecord returns the bytes of the record that stores value under key.
func encodeRecord(key, value []byte) ([]byte, error) {
	return encode(0, key, value)
}

// encodeTombstone returns the bytes of the record that deletes key.
func encodeTombstone(key []byte) ([]byte, error) {
	return encode(flagTombstone, key, nil)
}

func encode(flags byte, key, value []byte) ([]byte, error) {
	if err := checkRecordSizes(len(key), len(value)); err != nil {
		return nil, err
	}
	record := appendUnsealed(make([]byte, 0, recordHeaderSize+len(key)+len(value)), flags, key, value)
	seal(record)
	return record, nil
}

// appendUnsealed appends a record with the given flags, key and value to b,
// with its checksum still to be filled in by seal. The key and the value
// must have passed checkRecordSizes.
func appendUnsealed(b []byte, flags byte, key, value []byte) []byte {
	b = append(b, 0, 0, 0, 0, flags)
	b = binary.LittleEndian.AppendUint32(b, uint32(len(key)))
	b = binary.LittleEndian.AppendUint32(b, uint32(len(value)))
	b = append(b, key...)
	return append(b, value...)
}

// seal fills in the checksum of record, which must be one whole record.
func seal(record []byte) {
	binary.LittleEndian.PutUint32(record[0:], crc32.Checksum(record[4:], crcTable))
}

// makePlain takes the batch flags off record, which must be one whole
// record, so that it stands for itself.
func makePlain(record []byte) {
	if record[4]&batchFlags != 0 {
		record[4] &^= batchFlags
		seal(record)
	}
}
