package minikv

import (
	"bytes"
	"fmt"
	"os"
)

// A Batch is a list of puts and deletes that DB.Write makes as one: the
// store holds all of them afterwards, or none. The zero value is an empty
// batch, ready to use.
//
// A Batch is not tied to a store, and a store does not see its puts and
// deletes before Write. It is not safe for use from more than one goroutine
// at a time.
type Batch struct {
	// records are the records of the batch one after the other, as Write
	// appends them to the data file, except for their batch flags and
	// their checksums, which finish fills in.
	records []byte
	// starts says where each record starts in records.
	starts []int
	// err is the first error of a Put or Delete.
	err error
}

// Put adds a put of value under key to the batch. The batch keeps its own
// copy of both, so the caller may reuse the slices afterwards.
//
// A key or a value that is too long for a record is reported by Write,
// which then writes nothing.
func (b *Batch) Put(key, value []byte) {
	b.add(0, key, value)
}

// Delete adds a delete of key to the batch. The batch keeps its own copy of
// the key.
func (b *Batch) Delete(key []byte) {
	b.add(flagTombstone, key, nil)
}

func (b *Batch) add(flags byte, key, value []byte) {
	if err := checkRecordSizes(len(key), len(value)); err != nil {
		if b.err == nil {
			b.err = err
		}
		return
	}
	b.starts = append(b.starts, len(b.records))
	b.records = appendUnsealed(b.records, flags, key, value)
}

// Len returns the number of puts and deletes in the batch.
func (b *Batch) Len() int {
	return len(b.starts)
}

// Reset empties the batch, so that it can be filled again. It keeps the
// memory it has.
func (b *Batch) Reset() {
	b.records, b.starts, b.err = b.records[:0], b.starts[:0], nil
}

// record returns record i of the batch: its header, its key and its value.
func (b *Batch) record(i int) (h recordHeader, key, value []byte) {
	record := b.records[b.starts[i]:]
	h = decodeRecordHeader(record)
	key = record[recordHeaderSize:][:h.keyLen]
	value = record[recordHeaderSize+len(key):][:h.valueLen]
	return h, key, value
}

// finish makes the records of the batch ready for the data file: every one
// gets the batch flag, the last one the flag that ends the batch, and each
// its checksum. A batch of one record needs neither flag: that record is
// what a Put or a Delete writes. finish may be called more than once, and
// again after more was added to the batch.
func (b *Batch) finish() {
	for i, start := range b.starts {
		end := len(b.records)
		if i+1 < len(b.starts) {
			end = b.starts[i+1]
		}
		record := b.records[start:end]
		flags := record[4] & flagTombstone
		if len(b.starts) > 1 {
			flags |= flagBatch
			if i == len(b.starts)-1 {
				flags |= flagBatchEnd
			}
		}
		record[4] = flags
		seal(record)
	}
}

// Write makes the puts and deletes of b, in the order in which they were
// added to it, so that a later one of a key replaces an earlier one. It
// makes all of them or none: if Write returns an error, the store holds
// what it held before, and so does a store that is opened after the program
// died or the power failed in the middle of Write. A batch with nothing in
// it writes nothing.
//
// In a store from Open, Write appends the records of the batch to the
// newest data file with a single write and returns once the operating
// system has them, as Put does with its one record, and they are synced to
// disk as that one is, see Options.Sync: with SyncAlways once for the whole
// batch, before Write returns. The records are marked
// as a batch, and the last one as its end. Open takes a batch at the end of
// the newest file whose last record is missing, incomplete or fails its
// checksum for a write that was cut short, and removes all of it from the
// file. A batch is never spread over two data files: if it does not fit
// into the newest one, the next file is started first, and a batch that is
// larger than Options.MaxFileSize gets a file of its own.
//
// Write leaves b as it is, so it can be written again, here or to another
// store.
func (db *DB) Write(b *Batch) error {
	if b.err != nil {
		return b.err
	}
	if db.active == nil {
		for i := range b.starts {
			h, key, value := b.record(i)
			if h.flags&flagTombstone != 0 {
				delete(db.values, string(key))
			} else {
				db.values[string(key)] = bytes.Clone(value)
			}
		}
		return nil
	}
	if db.closed {
		return fmt.Errorf("minikv: the store is closed: %w", os.ErrClosed)
	}
	if db.readOnly {
		return ErrReadOnly
	}
	if len(b.starts) == 0 {
		return nil
	}
	b.finish()
	file, offset, err := db.appendRecord(b.records)
	if err != nil {
		return err
	}
	for i, start := range b.starts {
		h, key, _ := b.record(i)
		if h.flags&flagTombstone != 0 {
			db.index.remove(key)
		} else {
			db.index.put(key, location{file: file, offset: offset + int64(start), valueLen: h.valueLen})
		}
	}
	return nil
}
