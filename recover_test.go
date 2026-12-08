package minikv_test

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

// rawRecord builds the bytes of a record by hand, with any flags and with a
// value even where the store would not write one.
func rawRecord(flags byte, key, value string) []byte {
	raw := make([]byte, 13, 13+len(key)+len(value))
	raw[4] = flags
	binary.LittleEndian.PutUint32(raw[5:], uint32(len(key)))
	binary.LittleEndian.PutUint32(raw[9:], uint32(len(value)))
	raw = append(raw, key...)
	raw = append(raw, value...)
	binary.LittleEndian.PutUint32(raw, crc32c(raw[4:]))
	return raw
}

// writeDataFile puts a data file with the given content into a new store
// directory and returns the directory and the path of the file.
func writeDataFile(t *testing.T, content []byte) (dir, path string) {
	t.Helper()
	dir = t.TempDir()
	path = filepath.Join(dir, dataFileName)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir, path
}

// wantState checks that the store holds exactly the keys and values of want.
func wantState(t *testing.T, db *minikv.DB, want map[string]string) {
	t.Helper()
	keys := make([]string, 0, len(want))
	for key := range want {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	wantKeys(t, db, keys...)
	for _, key := range keys {
		wantValue(t, db, key, want[key])
	}
}

// replayRecords returns what a store must hold after the given records.
func replayRecords(records []record) map[string]string {
	state := make(map[string]string)
	for _, r := range records {
		if r.tombstone {
			delete(state, string(r.key))
		} else {
			state[string(r.key)] = string(r.value)
		}
	}
	return state
}

func TestReopenFindsWhatWasPut(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "greeting", "hello world")
	mustPut(t, db, "colour", "blue")
	mustClose(t, db)

	db = mustOpen(t, dir)
	defer mustClose(t, db)
	wantValue(t, db, "greeting", "hello world")
	wantValue(t, db, "colour", "blue")
	wantNotFound(t, db, "never-put")
	wantKeys(t, db, "colour", "greeting")
}

func TestReopenKeepsLatestValueAndDeletes(t *testing.T) {
	dir := t.TempDir()
	db := mustOpen(t, dir)
	mustPut(t, db, "overwritten", "old")
	mustPut(t, db, "deleted", "x")
	mustPut(t, db, "deleted-then-put", "old")
	mustPut(t, db, "overwritten", "a longer new value")
	mustDelete(t, db, "deleted")
	mustDelete(t, db, "deleted-then-put")
	mustPut(t, db, "deleted-then-put", "new")
	mustDelete(t, db, "never-put")
	mustClose(t, db)

	db = mustOpen(t, dir)
	defer mustClose(t, db)
	wantState(t, db, map[string]string{
		"overwritten":      "a longer new value",
		"deleted-then-put": "new",
	})
	wantNotFound(t, db, "deleted")
	wantNotFound(t, db, "never-put")
}

func TestReopenKeepsEmptyBinaryAndLargeEntries(t *testing.T) {
	want := map[string]string{
		"":              "the empty key",
		"empty-value":   "",
		"\x00\xff\n":    "\xfe\x00\x80",
		"large":         strings.Repeat("0123456789abcdef", 20_000), // 320 KB
		"after-large":   "x",
		"spaces in key": "  spaces around  ",
	}
	dir := t.TempDir()
	db := mustOpen(t, dir)
	for _, key := range []string{"", "empty-value", "\x00\xff\n", "large", "after-large", "spaces in key"} {
		mustPut(t, db, key, want[key])
	}
	mustClose(t, db)

	db = mustOpen(t, dir)
	defer mustClose(t, db)
	wantState(t, db, want)
}

// Each session must see the work of all the sessions before it, and add to
// the same file.
func TestReopenManyTimes(t *testing.T) {
	dir := t.TempDir()
	want := make(map[string]string)
	var records []record
	for session := 0; session < 10; session++ {
		db := mustOpen(t, dir)
		wantState(t, db, want)

		key, value := fmt.Sprintf("key-%d", session), fmt.Sprintf("value-%d", session)
		mustPut(t, db, key, value)
		mustPut(t, db, "shared", value)
		want[key], want["shared"] = value, value
		records = append(records, putRecord(key, value), putRecord("shared", value))
		if session%3 == 2 {
			old := fmt.Sprintf("key-%d", session-2)
			mustDelete(t, db, old)
			delete(want, old)
			records = append(records, tombstone(old))
		}
		wantState(t, db, want)
		mustClose(t, db)
	}
	wantRecords(t, filepath.Join(dir, dataFileName), records)
}

func TestOpenDoesNotChangeAnIntactFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	db := mustOpen(t, dir)
	mustPut(t, db, "a", "1")
	mustDelete(t, db, "a")
	mustPut(t, db, "b", "2")
	mustClose(t, db)
	before := mustReadFile(t, path)

	db = mustOpen(t, dir)
	if after := mustReadFile(t, path); !bytes.Equal(before, after) {
		t.Fatalf("Open changed the data file\nbefore % x\n after % x", before, after)
	}
	mustClose(t, db)
	if after := mustReadFile(t, path); !bytes.Equal(before, after) {
		t.Fatalf("Open and Close changed the data file\nbefore % x\n after % x", before, after)
	}
}

// tornLog is a small log for the damage tests: the records written, the
// bytes of the file, and where each record starts.
type tornLog struct {
	records []record
	data    []byte
	// starts[i] is the offset of record i; the last entry is the file size.
	starts []int
}

func writeTornLog(t *testing.T) tornLog {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, dataFileName)
	db := mustOpen(t, dir)

	log := tornLog{records: []record{
		putRecord("a", "1"),
		putRecord("b", "two"),
		putRecord("a", "three, an overwrite"),
		tombstone("b"),
		putRecord("", "empty key"),
		putRecord("empty-value", ""),
		tombstone("a"),
		putRecord("b", "back again"),
		tombstone("never-put"),
		putRecord("last", "record"),
	}}
	for _, r := range log.records {
		log.starts = append(log.starts, len(mustReadFile(t, path)))
		if r.tombstone {
			mustDelete(t, db, string(r.key))
		} else {
			mustPut(t, db, string(r.key), string(r.value))
		}
	}
	mustClose(t, db)
	log.data = mustReadFile(t, path)
	log.starts = append(log.starts, len(log.data))
	return log
}

// TestTornWrite cuts the file at every possible length, as a crash in the
// middle of a write would. The store must open with exactly the records
// that are complete before the cut, remove the rest from the file, and
// carry on from there.
func TestTornWrite(t *testing.T) {
	log := writeTornLog(t)

	for length := 0; length <= len(log.data); length++ {
		// complete is the number of records that end at or before the cut.
		complete := 0
		for complete < len(log.records) && log.starts[complete+1] <= length {
			complete++
		}
		wantFile := fileHeader
		if length >= len(fileHeader) {
			wantFile = log.data[:log.starts[complete]]
		}
		want := replayRecords(log.records[:complete])

		dir, path := writeDataFile(t, log.data[:length])
		db, err := minikv.Open(dir, nil)
		if err != nil {
			t.Fatalf("cut at %d bytes: Open: %v", length, err)
		}
		wantState(t, db, want)
		if got := mustReadFile(t, path); !bytes.Equal(got, wantFile) {
			t.Fatalf("cut at %d bytes: after Open the file is %d bytes, want the first %d bytes of the log", length, len(got), len(wantFile))
		}

		// New records go where the torn one was.
		mustPut(t, db, "after-cut", "x")
		mustClose(t, db)
		want["after-cut"] = "x"
		db = mustOpen(t, dir)
		wantState(t, db, want)
		mustClose(t, db)
		wantRecords(t, path, append(slices.Clone(log.records[:complete]), putRecord("after-cut", "x")))
		if t.Failed() {
			t.Fatalf("failed with the file cut at %d bytes", length)
		}
	}
}

// A torn header: the file was created, but a crash cut the header short.
func TestOpenCompletesTornHeader(t *testing.T) {
	for length := 0; length < len(fileHeader); length++ {
		dir, path := writeDataFile(t, fileHeader[:length])
		db := mustOpen(t, dir)
		wantKeys(t, db)
		mustPut(t, db, "k", "v")
		mustClose(t, db)
		wantRecords(t, path, []record{putRecord("k", "v")})
	}
}

// Damage to any record but the last must make Open fail and say where,
// without touching the file.
func TestOpenFailsOnCorruptRecord(t *testing.T) {
	log := writeTornLog(t)

	for i := 0; i < len(log.records)-1; i++ {
		start, end := log.starts[i], log.starts[i+1]
		for at := start; at < end; at++ {
			// That includes the high bytes of the two length fields. A
			// bit set there makes the record claim to run past the end
			// of this small file, as a torn write at the tail does.
			damaged := slices.Clone(log.data)
			damaged[at] ^= 0x01
			dir, path := writeDataFile(t, damaged)

			db, err := minikv.Open(dir, nil)
			if err == nil {
				db.Close()
				t.Fatalf("record %d, byte %d flipped: Open succeeded", i, at)
			}
			for _, want := range []string{path, fmt.Sprintf("offset %d:", start)} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("record %d, byte %d flipped: error %q does not mention %q", i, at, err, want)
				}
			}
			if got := mustReadFile(t, path); !bytes.Equal(got, damaged) {
				t.Fatalf("record %d, byte %d flipped: Open changed the file it rejected", i, at)
			}
		}
	}
}

// wantOpenFails checks that Open fails on the store in dir with an error
// that names the data file at path and has every one of mentions in it, and
// that it leaves the file with the given content.
func wantOpenFails(t *testing.T, dir, path string, content []byte, mentions ...string) {
	t.Helper()
	db, err := minikv.Open(dir, nil)
	if err == nil {
		db.Close()
		t.Fatalf("Open succeeded, and left a file of %d bytes where it was given %d", len(mustReadFile(t, path)), len(content))
	}
	for _, want := range append([]string{path}, mentions...) {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not mention %q", err, want)
		}
	}
	if got := mustReadFile(t, path); !bytes.Equal(got, content) {
		t.Fatalf("Open changed the file it rejected: it is %d bytes, and was %d", len(got), len(content))
	}
}

// A few bytes written over any place before the last record must make Open
// fail and say where, without touching the file. Where they fall on a
// length, the record may seem to run to the end of the file or past it, as
// a write that a crash cut short does, and Open must not cut the file
// there: the records after it are good.
func TestOpenFailsOnBytesOverwrittenBeforeTheLastRecord(t *testing.T) {
	log := writeTornLog(t)
	last := len(log.records) - 1
	cuts := 0 // how often the record seemed to reach the end of the file

	for _, pattern := range []string{"\xff\xff\xff", "abc", "\x00\x00\x00", "\x00\x01\x00"} {
		for at := len(fileHeader); at+len(pattern) <= log.starts[last]; at++ {
			damaged := slices.Clone(log.data)
			copy(damaged[at:], pattern)
			if bytes.Equal(damaged, log.data) {
				continue
			}
			// The record that has the first byte that changed.
			record := 0
			for first := at; damaged[first] == log.data[first] || first >= log.starts[record+1]; {
				if damaged[first] == log.data[first] {
					first++
				} else {
					record++
				}
			}
			dir, path := writeDataFile(t, damaged)

			db, err := minikv.Open(dir, nil)
			if err == nil {
				db.Close()
				t.Fatalf("% x written at offset %d, in record %d: Open succeeded, and left a file of %d bytes where it was given %d",
					pattern, at, record, len(mustReadFile(t, path)), len(damaged))
			}
			for _, want := range []string{path, fmt.Sprintf("corrupt record at offset %d:", log.starts[record])} {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("% x written at offset %d, in record %d: error %q does not mention %q", pattern, at, record, err, want)
				}
			}
			if strings.Contains(err.Error(), "a good record follows") {
				cuts++
			}
			if got := mustReadFile(t, path); !bytes.Equal(got, damaged) {
				t.Fatalf("% x written at offset %d, in record %d: Open changed the file it rejected", pattern, at, record)
			}
		}
	}
	if cuts < 100 {
		t.Fatalf("only %d of the damaged records seemed to reach the end of the file: the test does not try what it is for", cuts)
	}
}

// Whatever is written over the file and wherever it is cut, Open must never
// cut off a record that is still whole and as it was written: it either
// fails and leaves the file alone, or what it removes holds no such record.
func TestOpenNeverCutsOffAGoodRecord(t *testing.T) {
	log := writeTornLog(t)
	rng := rand.New(rand.NewPCG(1, 2))
	failed, cut := 0, 0

	for round := 0; round < 2000; round++ {
		damaged := slices.Clone(log.data)
		var what []string
		for spots := 1 + rng.IntN(3); spots > 0; spots-- {
			at := len(fileHeader) + rng.IntN(len(damaged)-len(fileHeader))
			n := min(1+rng.IntN(6), len(damaged)-at)
			for i := range n {
				// Mostly bytes that lengths are made of.
				damaged[at+i] = []byte{0x00, 0x01, 0xff, byte(rng.IntN(256))}[rng.IntN(4)]
			}
			what = append(what, fmt.Sprintf("% x at offset %d", damaged[at:at+n], at))
		}
		if rng.IntN(3) == 0 {
			damaged = damaged[:len(fileHeader)+rng.IntN(len(damaged)-len(fileHeader))]
			what = append(what, fmt.Sprintf("cut to %d bytes", len(damaged)))
		}
		dir, path := writeDataFile(t, damaged)

		db, err := minikv.Open(dir, nil)
		if err != nil {
			failed++
			if got := mustReadFile(t, path); !bytes.Equal(got, damaged) {
				t.Fatalf("round %d, %s: Open failed with %q but changed the file", round, what, err)
			}
			continue
		}
		mustClose(t, db)
		kept := len(mustReadFile(t, path))
		if kept < len(damaged) {
			cut++
		}
		for i := range log.records {
			start, end := log.starts[i], log.starts[i+1]
			if start >= kept && end <= len(damaged) && bytes.Equal(damaged[start:end], log.data[start:end]) {
				t.Fatalf("round %d, %s: Open cut the file to %d bytes, and with that removed record %d at offset %d, which was whole and good",
					round, what, kept, i, start)
			}
		}
	}
	if failed < 200 || cut < 200 {
		t.Fatalf("Open failed %d times and cut the file %d times: the test does not try what it is for", failed, cut)
	}
}

// numbers returns n bytes that are small numbers of four bytes each, which
// is as close as bytes that are no records get to looking like record
// headers: every fourth offset has flags of zero and two lengths that fit.
func numbers(n int) string {
	b := make([]byte, 0, n)
	for i := 0; len(b) < n; i++ {
		b = binary.LittleEndian.AppendUint32(b, uint32(i%700))
	}
	return string(b[:n])
}

// The good record that shows the damage may be far behind the damaged one,
// and larger than what Open reads at a time.
func TestOpenFindsAGoodRecordFarBehindADamagedOne(t *testing.T) {
	records := [][]byte{
		rawRecord(0x00, "small", "1"),
		rawRecord(0x00, "large", numbers(150_000)),
		rawRecord(0x00, "text", strings.Repeat("all work and no play. ", 7_000)),
		rawRecord(0x01, "small", ""),
	}
	starts := []int{len(fileHeader)}
	for _, r := range records {
		starts = append(starts, starts[len(starts)-1]+len(r))
	}
	content := slices.Concat(fileHeader, slices.Concat(records...))

	// The value length of each record but the last, made too large.
	for i := range records[:len(records)-1] {
		damaged := slices.Clone(content)
		damaged[starts[i]+12] |= 0x40
		dir, path := writeDataFile(t, damaged)
		wantOpenFails(t, dir, path, damaged,
			fmt.Sprintf("corrupt record at offset %d:", starts[i]), fmt.Sprintf("a good record follows it at offset %d", starts[i+1]))
	}

	// Cut in the two large records, the file ends in a torn write, with
	// nothing good behind it however much of the record is there.
	for i, want := range []map[string]string{{"small": "1"}, {"small": "1", "large": numbers(150_000)}} {
		for _, length := range []int{starts[i+1] + 12, starts[i+1] + 13 + 5 + 70_000, starts[i+2] - 1} {
			dir, path := writeDataFile(t, content[:length])
			db := mustOpen(t, dir)
			wantState(t, db, want)
			mustClose(t, db)
			if got := mustReadFile(t, path); !bytes.Equal(got, content[:starts[i+1]]) {
				t.Fatalf("cut at %d bytes: after Open the file is %d bytes, want the %d bytes before the torn record", length, len(got), starts[i+1])
			}
		}
	}
}

// Open reads what follows a bad record 64 KB at a time. A good record must
// be found wherever its header lies in that, also across the end of it.
func TestOpenFindsAGoodRecordAtAnyDistance(t *testing.T) {
	// A header that asks for more bytes than any file has, and after it
	// bytes that are no records: their flags are not flags.
	bad := rawRecord(0x00, "k", "v")[:13]
	binary.LittleEndian.PutUint32(bad[9:], 0xffffffff)
	good := rawRecord(0x00, "found", "it")

	for _, distance := range []int{0, 1, 12, 13, 64<<10 - 27, 64<<10 - 14, 64<<10 - 13, 64<<10 - 12, 64<<10 - 1, 64 << 10, 64<<10 + 1, 128<<10 - 25, 128<<10 - 24, 128 << 10} {
		filler := bytes.Repeat([]byte{0xaa}, distance)
		for _, tail := range []string{"", "\xaa", strings.Repeat("\xaa", 40)} {
			content := slices.Concat(fileHeader, bad, filler, good, []byte(tail))
			dir, path := writeDataFile(t, content)
			wantOpenFails(t, dir, path, content,
				fmt.Sprintf("corrupt record at offset %d:", len(fileHeader)),
				fmt.Sprintf("a good record follows it at offset %d", len(fileHeader)+len(bad)+distance))
		}

		// Without the good record there is nothing to find, and with its
		// last byte missing it is no record.
		for _, rest := range [][]byte{nil, good[:len(good)-1]} {
			dir, path := writeDataFile(t, slices.Concat(fileHeader, bad, filler, rest))
			db := mustOpen(t, dir)
			wantKeys(t, db)
			mustClose(t, db)
			if got := mustReadFile(t, path); !bytes.Equal(got, fileHeader) {
				t.Fatalf("distance %d: after Open the file is %d bytes, want only the file header", distance, len(got))
			}
		}
	}
}

// The search for a good record has a limit, which values that are mostly
// zeros reach: each run of 13 zeros could be the header of an empty record,
// and has to be checksummed to see that it is not. Past the limit, Open
// still finds the record that ends the file, and so the damage, and it
// still cuts off a torn write, which has no such record behind it.
func TestOpenAtTheLimitOfTheSearchForAGoodRecord(t *testing.T) {
	zeros := rawRecord(0x00, "zeros", strings.Repeat("\x00", 400))
	records := [][]byte{rawRecord(0x00, "a", "1"), zeros, rawRecord(0x00, "b", "2"), rawRecord(0x01, "a", "")}
	starts := []int{len(fileHeader)}
	for _, r := range records {
		starts = append(starts, starts[len(starts)-1]+len(r))
	}
	content := slices.Concat(fileHeader, slices.Concat(records...))
	damaged := slices.Clone(content)
	damaged[starts[1]+12] |= 0x40 // the value length of the record of zeros
	torn := content[:starts[1]+300]

	for _, test := range []struct {
		name      string
		limit     int64
		goodAfter int // the record that Open finds behind the damaged one
	}{
		{"limit not reached", 1 << 20, 2},
		{"limit reached", 100 * 13, 3},
	} {
		t.Run(test.name, func(t *testing.T) {
			old := minikv.SetGoodRecordSearchLimit(test.limit)
			defer minikv.SetGoodRecordSearchLimit(old)

			dir, path := writeDataFile(t, damaged)
			wantOpenFails(t, dir, path, damaged,
				fmt.Sprintf("corrupt record at offset %d:", starts[1]), fmt.Sprintf("a good record follows it at offset %d", starts[test.goodAfter]))

			dir, path = writeDataFile(t, torn)
			db := mustOpen(t, dir)
			wantState(t, db, map[string]string{"a": "1"})
			mustClose(t, db)
			if got := mustReadFile(t, path); !bytes.Equal(got, content[:starts[1]]) {
				t.Fatalf("after Open the file is %d bytes, want the %d bytes before the torn record", len(got), starts[1])
			}
		})
	}
}

// A last record that is complete but fails its checksum is a torn write
// too: the file had its full length before all the bytes were on disk.
func TestOpenDropsLastRecordWithBadChecksum(t *testing.T) {
	log := writeTornLog(t)
	last := len(log.records) - 1
	start, end := log.starts[last], log.starts[last+1]
	want := replayRecords(log.records[:last])

	for at := start; at < end; at++ {
		// The length fields are left alone: a changed length is covered
		// by TestTornWrite when it points past the end of the file, and
		// is reported as corruption when it stops short of it.
		if in := at - start; in >= 5 && in <= 12 {
			continue
		}
		damaged := slices.Clone(log.data)
		damaged[at] ^= 0x80
		dir, path := writeDataFile(t, damaged)

		db, err := minikv.Open(dir, nil)
		if err != nil {
			t.Fatalf("byte %d flipped: Open: %v", at, err)
		}
		wantState(t, db, want)
		mustClose(t, db)
		wantRecords(t, path, log.records[:last])
	}
}

// Records whose checksum is right but which this version cannot have
// written are refused wherever they are, the last record included.
func TestOpenRejectsRecordsItDoesNotUnderstand(t *testing.T) {
	good := rawRecord(0x00, "k", "v")
	tests := []struct {
		name string
		bad  []byte
		want string // must appear in the error
	}{
		{"unknown flag", rawRecord(0x08, "k2", "v2"), "flags 08"},
		{"end of a batch on a record that is not in one", rawRecord(0x04, "k2", "v2"), "flags 04"},
		{"end of a batch on a tombstone that is not in one", rawRecord(0x05, "k2", ""), "flags 05"},
		{"unknown flag on a tombstone", rawRecord(0x81, "k", ""), "flags 81"},
		{"tombstone with a value", rawRecord(0x01, "k", "value"), "tombstone with a value"},
	}
	for _, test := range tests {
		for _, position := range []string{"last", "in the middle"} {
			t.Run(test.name+" "+position, func(t *testing.T) {
				content := slices.Concat(fileHeader, good, test.bad)
				if position == "in the middle" {
					content = append(content, good...)
				}
				dir, path := writeDataFile(t, content)

				db, err := minikv.Open(dir, nil)
				if err == nil {
					db.Close()
					t.Fatal("Open succeeded")
				}
				for _, want := range []string{path, test.want, fmt.Sprintf("offset %d ", len(fileHeader)+len(good))} {
					if !strings.Contains(err.Error(), want) {
						t.Errorf("error %q does not mention %q", err, want)
					}
				}
				if got := mustReadFile(t, path); !bytes.Equal(got, content) {
					t.Error("Open changed the file it rejected")
				}
			})
		}
	}
}

// FuzzOpen opens data files with arbitrary content. Open must never panic.
// When it fails it must leave the file alone. When it succeeds, the file
// must be left as a clean log, and the store must hold exactly what that
// log says, now and after another reopen.
func FuzzOpen(f *testing.F) {
	valid := slices.Concat(fileHeader,
		rawRecord(0x00, "a", "1"), rawRecord(0x00, "b", "2"), rawRecord(0x01, "a", ""), rawRecord(0x00, "", ""))
	f.Add([]byte{})
	f.Add(fileHeader)
	f.Add(valid)
	f.Add(valid[:len(valid)-3])
	f.Add(append(slices.Clone(valid), 0xff, 0xff, 0xff, 0xff, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff))
	f.Add(slices.Concat(fileHeader, rawRecord(0x08, "k", "v")))
	f.Add(slices.Concat(fileHeader, rawRecord(0x02, "k", "v")))
	f.Add(slices.Concat(fileHeader, rawRecord(0x00, "a", "1"), rawRecord(0x02, "a", "2"), rawRecord(0x03, "b", ""), rawRecord(0x06, "c", "3")))
	f.Add(slices.Concat(fileHeader, rawRecord(0x02, "a", "2"), rawRecord(0x06, "c", "3"), rawRecord(0x02, "a", "4"), rawRecord(0x00, "b", "5")))
	f.Add(slices.Concat(fileHeader, rawRecord(0x02, "a", "2"), rawRecord(0x02, "c", "3"), rawRecord(0x06, "a", "4")[:10]))
	f.Add(slices.Concat(fileHeader, rawRecord(0x01, "k", "v"), rawRecord(0x00, "k", "v")))
	f.Add(slices.Concat(fileHeader, make([]byte, 40)))
	f.Add(slices.Concat(fileHeader, rawRecord(0x00, "a", "1")[:12], []byte{0xff}, []byte("a1"), rawRecord(0x00, "b", "2")))
	f.Add([]byte("not a data file at all"))

	f.Fuzz(func(t *testing.T, content []byte) {
		dir, path := writeDataFile(t, content)
		db, err := minikv.Open(dir, nil)
		if err != nil {
			if got := mustReadFile(t, path); !bytes.Equal(got, content) {
				t.Fatalf("Open failed with %q but changed the file", err)
			}
			return
		}

		want := replayRecords(readRecords(t, path))
		wantState(t, db, want)
		kept := mustReadFile(t, path)
		if !bytes.HasPrefix(content, kept) && !bytes.Equal(kept, fileHeader) {
			t.Fatalf("Open left a file that is not the start of the one it was given")
		}
		mustClose(t, db)

		db = mustOpen(t, dir)
		wantState(t, db, want)
		mustClose(t, db)
		if got := mustReadFile(t, path); !bytes.Equal(got, kept) {
			t.Fatalf("reopening changed the file again")
		}
	})
}
