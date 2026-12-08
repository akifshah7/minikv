package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"minikv"
)

const (
	batchStarted  = "batch started: put and delete are kept until write, cancel drops them\n"
	noBatch       = "no batch started: batch starts one\n"
	batchSuffix   = "; in a batch the commands are: put <key> <value>, delete <key>, write, cancel, get <key>, keys, verify, help\n"
	alreadyBatch  = "a batch is already started: write writes it, cancel drops it\n"
	keptInWriteOf = "; nothing was written and the batch is kept: write tries again, cancel drops it\n"
)

func TestBatchSessions(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{
			name:  "the store has nothing of a batch before write, and all of it after",
			input: "put a 1\nput b 2\nbatch\nput a 10\ndelete b\nput c 30\nget a\nget b\nget c\nkeys\nwrite\nget a\nget b\nget c\nkeys\n",
			want: "OK\nOK\n" + batchStarted + "kept, 1 in the batch\nkept, 2 in the batch\nkept, 3 in the batch\n" +
				"1\n2\nkey not found: c\na\nb\n" +
				"OK, 3 written as one\n" +
				"10\nkey not found: b\n30\na\nc\n",
		},
		{
			name:  "cancel drops the batch",
			input: "put a 1\nbatch\nput a 10\ndelete a\nput b 2\ncancel\nget a\nkeys\nput c 3\nget c\n",
			want:  "OK\n" + batchStarted + "kept, 1 in the batch\nkept, 2 in the batch\nkept, 3 in the batch\nbatch dropped, 3 not written\n1\na\nOK\n3\n",
		},
		{
			name:  "the puts and deletes of a batch are made in their order",
			input: "put b 1\nbatch\nput a 1\nput a 2\ndelete a\nput a 3\ndelete b\nput b 4\ndelete b\nwrite\nget a\nget b\n",
			want: "OK\n" + batchStarted + "kept, 1 in the batch\nkept, 2 in the batch\nkept, 3 in the batch\nkept, 4 in the batch\n" +
				"kept, 5 in the batch\nkept, 6 in the batch\nkept, 7 in the batch\nOK, 7 written as one\n3\nkey not found: b\n",
		},
		{
			name:  "the value of a put in a batch is the rest of the line",
			input: "batch\nput greeting hello  world\nwrite\nget greeting\n",
			want:  batchStarted + "kept, 1 in the batch\nOK, 1 written as one\nhello  world\n",
		},
		{
			name:  "an empty batch",
			input: "batch\nwrite\nbatch\ncancel\nkeys\n",
			want:  batchStarted + "OK, the batch was empty\n" + batchStarted + "batch dropped, 0 not written\n",
		},
		{
			name:  "one batch after another",
			input: "batch\nput a 1\nwrite\nbatch\nput b 2\ncancel\nbatch\nput c 3\nwrite\nput d 4\nkeys\n",
			want: batchStarted + "kept, 1 in the batch\nOK, 1 written as one\n" +
				batchStarted + "kept, 1 in the batch\nbatch dropped, 1 not written\n" +
				batchStarted + "kept, 1 in the batch\nOK, 1 written as one\nOK\na\nc\nd\n",
		},
		{
			name:  "write and cancel without a batch, and a batch in a batch",
			input: "write\ncancel\nbatch\nput a 1\nbatch\nwrite\nwrite\ncancel\nget a\n",
			want:  noBatch + noBatch + batchStarted + "kept, 1 in the batch\n" + alreadyBatch + "OK, 1 written as one\n" + noBatch + noBatch + "1\n",
		},
		{
			name:  "lines that are not right add nothing to the batch",
			input: "batch now\nbatch\nput a\nput\ndelete\ndelete a b\nwrite it\ncancel it\nbatch more\nnonsense\nPut a 1\nput a 1\nwrite\nkeys\n",
			want: "usage: batch\n" + batchStarted +
				"usage: put <key> <value>\nusage: put <key> <value>\nusage: delete <key>\nusage: delete <key>\n" +
				"usage: write\nusage: cancel\nusage: batch\n" +
				`unknown command "nonsense"` + batchSuffix + `unknown command "Put"` + batchSuffix +
				"kept, 1 in the batch\nOK, 1 written as one\na\n",
		},
		{
			name:  "a batch that is open at the end of the input is not written",
			input: "put a 1\nbatch\nput a 2\nput b 2\n",
			want:  "OK\n" + batchStarted + "kept, 1 in the batch\nkept, 2 in the batch\nbatch dropped at the end of the input, 2 not written\n",
		},
		{
			name:  "the end of the input in the middle of the last line of a batch",
			input: "batch\nput a 2",
			want:  batchStarted + "kept, 1 in the batch\nbatch dropped at the end of the input, 1 not written\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := session(t, test.input, false); got != test.want {
				t.Errorf("input %q\n got %q\nwant %q", test.input, got, test.want)
			}
		})
	}
}

func TestBatchPrompt(t *testing.T) {
	got := session(t, "batch\nput a 1\n\nget a\nwrite\nget a\nbatch\n", true)
	want := memoryBanner + "> " + batchStarted + "batch> kept, 1 in the batch\nbatch> batch> key not found: a\nbatch> OK, 1 written as one\n> 1\n> " +
		batchStarted + "batch> \nbatch dropped at the end of the input, 0 not written\n"
	if got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}
	if !strings.Contains(memoryBanner, ", batch, verify, help. Ctrl-D to quit.") {
		t.Errorf("the banner %q does not name the command batch", memoryBanner)
	}
}

// fileRecord is a record of a data file as the tests of the shell read it.
type fileRecord struct {
	flags      byte
	key, value string
}

// The flags of a record: a delete, a record of a batch, the last record of
// a batch.
const (
	deleted  = 0x01
	inBatch  = 0x02
	endBatch = 0x06
)

// fileRecords returns the records of the first data file in dir, without
// checking their checksums.
func fileRecords(t *testing.T, dir string) (records []fileRecord) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "000001.data"))
	if err != nil {
		t.Fatal(err)
	}
	const fileHeader, recordHeader = 5, 13
	for at := fileHeader; at < len(data); {
		if len(data)-at < recordHeader {
			t.Fatalf("the data file ends %d bytes into a record header", len(data)-at)
		}
		keyLen := int(binary.LittleEndian.Uint32(data[at+5:]))
		valueLen := int(binary.LittleEndian.Uint32(data[at+9:]))
		end := at + recordHeader + keyLen + valueLen
		if end > len(data) {
			t.Fatalf("the record at offset %d ends at %d, and the data file at %d", at, end, len(data))
		}
		records = append(records, fileRecord{data[at+4], string(data[at+recordHeader:][:keyLen]), string(data[end-valueLen : end])})
		at = end
	}
	return records
}

// What the shell writes for a batch is one batch in the data file: its
// records are marked as one, which is what makes the store take all of
// them or none. Nothing is written before the command write, and nothing
// for a batch that is cancelled or still open when the input ends. A
// reader next to the shell sees the batch at once or not at all.
func TestBatchOfTheShellIsOneBatchInTheDataFile(t *testing.T) {
	dir := t.TempDir()
	db, err := minikv.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reader, err := minikv.Open(dir, &minikv.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	sees := func() (keys []string) {
		for _, key := range reader.Keys() {
			value, err := reader.Get(key)
			if err != nil {
				t.Fatalf("the reader's Get(%q): %v", key, err)
			}
			keys = append(keys, string(key)+"="+string(value))
		}
		return keys
	}

	sh := &shell{db: db}
	var out strings.Builder
	do := func(lines ...string) {
		t.Helper()
		for _, line := range lines {
			if err := sh.execute(line+"\n", &out); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := []fileRecord{{0, "a", "1"}, {0, "b", "2"}}
	check := func(when string, reads ...string) {
		t.Helper()
		if got := fileRecords(t, dir); !slices.Equal(got, want) {
			t.Fatalf("%s, the data file holds %q, want %q", when, got, want)
		}
		if got := sees(); !slices.Equal(got, reads) {
			t.Fatalf("%s, a reader sees %q, want %q", when, got, reads)
		}
	}

	do("put a 1", "put b 2", "batch", "put a 10", "delete b", "put c 30")
	check("before write", "a=1", "b=2")
	do("cancel")
	check("after cancel", "a=1", "b=2")

	do("batch", "put a 10", "delete b", "put c 30")
	check("before write", "a=1", "b=2")
	do("write")
	want = append(want, fileRecord{inBatch, "a", "10"}, fileRecord{inBatch | deleted, "b", ""}, fileRecord{endBatch, "c", "30"})
	check("after write", "a=10", "c=30")

	// A batch of one is the record of a put, and a put after a batch is
	// not part of it.
	do("batch", "put d 4", "write", "put e 5")
	want = append(want, fileRecord{0, "d", "4"}, fileRecord{0, "e", "5"})
	check("after a batch of one", "a=10", "c=30", "d=4", "e=5")

	// A shell whose input ends in a batch.
	if err := runShell(db, strings.NewReader("batch\ndelete a\nput f 6\n"), &out, ""); err != nil {
		t.Fatal(err)
	}
	check("after the end of the input", "a=10", "c=30", "d=4", "e=5")
}

// A write that the store refuses leaves the batch as it is: it can be
// written again, or cancelled.
func TestBatchIsKeptWhenWriteFails(t *testing.T) {
	db, err := minikv.Open(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	sh := &shell{db: db}
	var out strings.Builder
	do := func(lines ...string) {
		t.Helper()
		for _, line := range lines {
			if err := sh.execute(line+"\n", &out); err != nil {
				t.Fatal(err)
			}
		}
	}
	do("batch", "put a 1", "put b 2")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	closed := "error: minikv: the store is closed: file already closed"
	do("write", "put c 3", "write", "cancel", "batch")
	want := batchStarted + "kept, 1 in the batch\nkept, 2 in the batch\n" +
		closed + keptInWriteOf + "kept, 3 in the batch\n" + closed + keptInWriteOf +
		"batch dropped, 3 not written\n" + closed + "\n"
	if got := out.String(); got != want {
		t.Errorf("\n got %q\nwant %q", got, want)
	}
}

// A shell that only reads starts no batch.
func TestBatchInAReadOnlyShell(t *testing.T) {
	dir := t.TempDir()
	wantRun(t, "put a 1\n", "OK\n", "-dir", dir)
	refused := "error: minikv: the store is open for reading only\n"
	wantRun(t, "batch\nput a 2\ndelete a\nwrite\ncancel\nget a\n", refused+refused+refused+noBatch+noBatch+"1\n", "-dir", dir, "-read-only")
}

// A batch through the whole program: it is there on the next start, and
// one that was not written is not.
func TestBatchIsThereOnTheNextStart(t *testing.T) {
	dir := t.TempDir()
	wantRun(t, "put a 1\nbatch\nput b 2\ndelete a\nwrite\nbatch\nput c 3\n",
		"OK\n"+batchStarted+"kept, 1 in the batch\nkept, 2 in the batch\nOK, 2 written as one\n"+
			batchStarted+"kept, 1 in the batch\nbatch dropped at the end of the input, 1 not written\n", "-dir", dir)
	wantRun(t, "keys\nget b\n", "b\n2\n", "-dir", dir)
}
