package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"minikv"
)

func TestVerifyReport(t *testing.T) {
	keys := func(names ...string) (keys [][]byte) {
		for _, name := range names {
			keys = append(keys, []byte(name))
		}
		return keys
	}
	tests := []struct {
		name string
		v    minikv.Verification
		want string
	}{
		{"no files", minikv.Verification{}, "OK, the store has no data file to verify\n"},
		{"a new store", minikv.Verification{Files: 1}, "OK, 0 records in 1 data file, all good\n"},
		{"one record", minikv.Verification{Files: 1, Records: 1}, "OK, 1 record in 1 data file, all good\n"},
		{"a whole store", minikv.Verification{Files: 3, Records: 1200}, "OK, 1200 records in 3 data files, all good\n"},
		{
			"a record that the store reads",
			minikv.Verification{Files: 2, Records: 1, Damage: []minikv.Damage{
				{File: "data/000001.data", Offset: 22, Size: 17, Problem: "its checksum is 01020304, but its bytes give 05060708", Keys: keys("k2")},
			}},
			"bad: data/000001.data, 17 bytes at offset 22: its checksum is 01020304, but its bytes give 05060708\n" +
				"     the value of k2 is in it and cannot be read\n" +
				"1 bad part, 1 value cannot be read; 1 record in 2 data files is good\n",
		},
		{
			"several parts",
			minikv.Verification{Files: 4, Records: 90, Damage: []minikv.Damage{
				{File: "data/000001.data", Offset: 5, Size: 1, Problem: "the file ends 1 byte into the header of a record"},
				{File: "data/000002.data", Offset: 0, Size: 300, Problem: "not a minikv data file", Keys: keys("a", "b", "c", "d", "e", "f", "g", "h", "i", "j")},
				{File: "data/000003.data", Problem: "the file is missing", Keys: keys("k", "l", "m", "n", "o", "p", "q", "r", "s", "t", "u", "v")},
			}},
			"bad: data/000001.data, 1 byte at offset 5: the file ends 1 byte into the header of a record\n" +
				"     no value that the store still reads is in it\n" +
				"bad: data/000002.data, 300 bytes at offset 0: not a minikv data file\n" +
				"     the values of 10 keys are in it and cannot be read: a, b, c, d, e, f, g, h, i, j\n" +
				"bad: data/000003.data: the file is missing\n" +
				"     the values of 12 keys are in it and cannot be read: k, l, m, n, o, p, q, r, s, t, and 2 more\n" +
				"3 bad parts, 22 values cannot be read; 90 records in 4 data files are good\n",
		},
	}
	for _, test := range tests {
		if got := verifyReport(test.v); got != test.want {
			t.Errorf("%s:\n got %q\nwant %q", test.name, got, test.want)
		}
	}
}

func TestVerifyWithoutFiles(t *testing.T) {
	got := session(t, "put a 1\nverify\nverify all\nbatch\nput b 2\nverify\ncancel\n", false)
	want := "OK\nOK, the store has no data file to verify\nusage: verify\n" + batchStarted + "kept, 1 in the batch\nOK, the store has no data file to verify\nbatch dropped, 1 not written\n"
	if got != want {
		t.Errorf(" got %q\nwant %q", got, want)
	}
	for _, text := range []string{memoryBanner, readOnlyBanner("data", 0)} {
		if !strings.Contains(text, ", verify, help. Ctrl-D to quit.") {
			t.Errorf("the banner %q does not name the command verify", text)
		}
	}
}

// The shell starts on a store with a damaged record in a data file that
// is full, since it reads the keys of that file from its hint file. get
// fails for the key of that record only, and verify finds the record:
// in the shell that writes and in one that only reads.
func TestVerifyFindsADamagedRecord(t *testing.T) {
	dir := t.TempDir()
	// 000001.data: a = 1 at offset 5, b = hello world at 20, c = 3 at 45,
	// a = 2 at 60. 000002.data: the delete of c, d = 4, e = 5.
	wantRun(t, "put a 1\nput b hello world\nput c 3\nput a 2\ndelete c\nput d 4\nput e 5\nverify\n",
		"OK\nOK\nOK\nOK\nOK\nOK\nOK\nOK, 7 records in 2 data files, all good\n", "-dir", dir, "-max-file-size", "80")
	wantRun(t, "verify\n", "OK, 7 records in 2 data files, all good\n", "-dir", dir, "-read-only")

	first := filepath.Join(dir, "000001.data")
	flip := func(offset int64) {
		t.Helper()
		data, err := os.ReadFile(first)
		if err != nil {
			t.Fatal(err)
		}
		data[offset] ^= 0xff
		if err := os.WriteFile(first, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// A byte in the value of b, and one in the value of c, which the
	// store no longer reads.
	flip(20 + 13 + 1 + 6)
	flip(45 + 13 + 1)

	for _, args := range [][]string{{"-dir", dir}, {"-dir", dir, "-read-only"}} {
		stdout, stderr, status := runMain(t, "get a\nget b\nget d\nverify\n", args...)
		if status != 0 || stderr != "" {
			t.Fatalf("minikv %q: exit status %d, stderr %q", args, status, stderr)
		}
		lines := strings.Split(stdout, "\n")
		want := []string{
			"2",
			"error: minikv: " + first + ": corrupt record at offset 20: its checksum is ",
			"4",
			"bad: " + first + ", 25 bytes at offset 20: its checksum is ",
			"     the value of b is in it and cannot be read",
			"bad: " + first + ", 15 bytes at offset 45: its checksum is ",
			"     no value that the store still reads is in it",
			"2 bad parts, 1 value cannot be read; 5 records in 2 data files are good",
			"",
		}
		same := len(lines) == len(want)
		for i := 0; same && i < len(want); i++ {
			same = lines[i] == want[i] || (strings.HasSuffix(want[i], "its checksum is ") && strings.HasPrefix(lines[i], want[i]))
		}
		if !same {
			t.Fatalf("minikv %q wrote\n%s\nwant these lines, the first words of those with a checksum\n%s", args, stdout, strings.Join(want, "\n"))
		}
	}
}
