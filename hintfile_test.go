package minikv

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A hint file is only written for a data file that is whole. For anything
// else writeHintFile fails, leaves the hint file that was there as it was,
// and leaves no part of a new one behind.
func TestWriteHintFileRefusesDamagedDataFile(t *testing.T) {
	record := func(flags byte, key, value string) []byte {
		record, err := encode(flags, []byte(key), []byte(value))
		if err != nil {
			t.Fatal(err)
		}
		return record
	}
	put := func(key, value string) []byte { return record(0, key, value) }
	whole := slices.Concat(fileHeader(), put("k1", "v1"), put("k2", "v2"), put("k3", "v3"))
	flipped := func(i int) []byte {
		damaged := slices.Clone(whole)
		damaged[i] ^= 0x01
		return damaged
	}

	for _, test := range []struct {
		name    string
		content []byte // of the data file; nil for no data file
	}{
		{"no data file", nil},
		{"empty", []byte{}},
		{"not a data file", []byte("something else altogether")},
		{"another version", flipped(4)},
		{"cut inside the last record", whole[:len(whole)-1]},
		{"cut inside a record header", whole[:5+17+6]},
		{"damaged first record", flipped(5 + 14)},
		{"damaged last record", flipped(len(whole) - 1)},
		{"unknown flag", slices.Concat(whole, record(0x08, "k4", "v4"))},
		{"batch without its end", slices.Concat(whole, record(flagBatch, "k4", "v4"), record(flagBatch|flagTombstone, "k5", ""))},
		{"batch without its end before a record", slices.Concat(whole, record(flagBatch, "k4", "v4"), put("k5", "v5"))},
		{"tombstone with a value", slices.Concat(whole, record(flagTombstone, "k4", "v4"))},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			if test.content != nil {
				if err := os.WriteFile(filepath.Join(dir, dataFileName(7)), test.content, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			old := []byte("the hint file that was there")
			if err := os.WriteFile(filepath.Join(dir, hintFileName(7)), old, 0o644); err != nil {
				t.Fatal(err)
			}

			if err := writeHintFile(dir, 7); err == nil {
				t.Fatal("writeHintFile succeeded")
			}
			if got, err := os.ReadFile(filepath.Join(dir, hintFileName(7))); err != nil || !bytes.Equal(got, old) {
				t.Fatalf("the hint file that was there is now %q (error %v)", got, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if test.content != nil {
				want = 2
			}
			if len(entries) != want {
				t.Fatalf("the directory holds %d files, want %d: something was left behind", len(entries), want)
			}
		})
	}

	// The same data file, whole, does get its hint file.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, dataFileName(7)), whole, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeHintFile(dir, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, hintFileName(7))); err != nil {
		t.Fatal(err)
	}
}
