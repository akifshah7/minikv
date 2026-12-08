package minikv_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"minikv"
)

// The store that BenchmarkOpen opens: about 24 MiB of records, written with
// a file limit of 4 MiB so that they spread over 7 data files, the last of
// them nearly empty. The size is capped so that the store with its hint
// files, which add up to a fifth, stays near 30 MB and a benchmark run
// leaves room on a small disk.
const (
	benchOpenBytes       = 24 << 20
	benchOpenMaxFileSize = 4 << 20
	benchOpenKeySize     = 16
)

// fillBenchStore writes a store of about benchOpenBytes into dir, one put
// per key with values of valueSize bytes, and closes it. It returns the
// number of records and of data files written and their total size.
func fillBenchStore(b *testing.B, dir string, valueSize int) (records, files int, size int64) {
	b.Helper()
	const recordHeaderSize = 13
	records = benchOpenBytes / (recordHeaderSize + benchOpenKeySize + valueSize)

	db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: benchOpenMaxFileSize})
	if err != nil {
		b.Fatal(err)
	}
	random := rand.NewChaCha8([32]byte{})
	value := make([]byte, valueSize)
	for i := range records {
		random.Read(value)
		if err := db.Put(benchKey(i), value); err != nil {
			b.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		b.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".data" {
			continue
		}
		info, err := os.Stat(filepath.Join(dir, entry.Name()))
		if err != nil {
			b.Fatal(err)
		}
		files++
		size += info.Size()
	}
	return records, files, size
}

func benchKey(i int) []byte {
	return fmt.Appendf(nil, "key-%0*d", benchOpenKeySize-len("key-"), i)
}

// BenchmarkGet measures Get of keys picked at random from the store that
// BenchmarkOpen opens, for the same three value sizes. The data files are
// in the operating system's cache.
func BenchmarkGet(b *testing.B) {
	for _, valueSize := range []int{128, 1024, 4096} {
		b.Run(fmt.Sprintf("value=%d", valueSize), func(b *testing.B) {
			dir := b.TempDir()
			records, _, _ := fillBenchStore(b, dir, valueSize)
			keys := make([][]byte, records)
			for i := range keys {
				keys[i] = benchKey(i)
			}
			db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: benchOpenMaxFileSize})
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			random := rand.New(rand.NewPCG(1, 2))

			b.SetBytes(int64(valueSize))
			b.ReportAllocs()
			for b.Loop() {
				value, err := db.Get(keys[random.IntN(records)])
				if err != nil || len(value) != valueSize {
					b.Fatalf("Get returned %d bytes and the error %v", len(value), err)
				}
			}
		})
	}
}

// BenchmarkScan measures Scan on the store that BenchmarkOpen opens, for
// the same three value sizes: over every key, and over 100 keys from a key
// picked at random. The data files are in the operating system's cache.
// The keys of that store were put in key order, so a scan reads the records
// in the order in which they are in the files.
func BenchmarkScan(b *testing.B) {
	for _, valueSize := range []int{128, 1024, 4096} {
		b.Run(fmt.Sprintf("value=%d", valueSize), func(b *testing.B) {
			dir := b.TempDir()
			records, _, _ := fillBenchStore(b, dir, valueSize)
			db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: benchOpenMaxFileSize})
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()

			for _, n := range []int{records, 100} {
				name := "all"
				if n != records {
					name = fmt.Sprintf("keys=%d", n)
				}
				b.Run(name, func(b *testing.B) {
					random := rand.New(rand.NewPCG(1, 2))
					visited := 0
					b.ReportAllocs()
					for b.Loop() {
						seen := 0
						err := db.Scan(benchKey(random.IntN(records-n+1)), nil, func(key, value []byte) bool {
							seen++
							return seen < n
						})
						if err != nil || seen != n {
							b.Fatalf("Scan visited %d keys and returned the error %v; want %d keys", seen, err, n)
						}
						visited += seen
					}
					b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(visited), "ns/key")
				})
			}
		})
	}
}

// evictBenchStore drops the data files in dir from the operating system's
// cache, and skips the benchmark if they cannot be dropped: on another
// system than Linux, or on a filesystem that lives in memory.
func evictBenchStore(b *testing.B, dir string) {
	b.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		b.Fatal(err)
	}
	pages, left := 0, 0
	for _, entry := range entries {
		p, l, err := evictFromCache(filepath.Join(dir, entry.Name()))
		if err != nil {
			b.Skipf("cannot drop %s from the page cache: %v", entry.Name(), err)
		}
		pages += p
		left += l
	}
	if left > pages/100 {
		b.Skipf("%d of the store's %d pages stayed in the page cache", left, pages)
	}
}

// BenchmarkOpen measures startup: the time Open takes on a store that
// already holds about 24 MiB in 7 data files, for three value sizes. Every
// key is put once, so every record is live. Only Open is timed, not the
// Close that follows it.
//
// With hints=yes the store has the hint files that it wrote. With hints=no
// they are removed before every Open, so that Open has to scan every data
// file, and writes the hint files again as it does.
//
// The files were written just before, so they are read from the operating
// system's cache and not from the disk. BenchmarkOpenCold is the same with
// the files read from the disk.
func BenchmarkOpen(b *testing.B) {
	benchmarkOpen(b, false)
}

// BenchmarkOpenCold is BenchmarkOpen with the data files and hint files
// dropped from the operating system's cache before every Open, as they are
// after a reboot.
func BenchmarkOpenCold(b *testing.B) {
	benchmarkOpen(b, true)
}

func benchmarkOpen(b *testing.B, cold bool) {
	for _, valueSize := range []int{128, 1024, 4096} {
		for _, hints := range []string{"yes", "no"} {
			b.Run(fmt.Sprintf("value=%d/hints=%s", valueSize, hints), func(b *testing.B) {
				dir := b.TempDir()
				records, files, size := fillBenchStore(b, dir, valueSize)
				options := &minikv.Options{MaxFileSize: benchOpenMaxFileSize}
				first, last := benchKey(0), benchKey(records-1)

				b.SetBytes(size)
				b.ReportAllocs()
				for b.Loop() {
					b.StopTimer()
					if hints == "no" {
						removeHintFiles(b, dir)
					}
					if cold {
						evictBenchStore(b, dir)
					}
					b.StartTimer()
					db, err := minikv.Open(dir, options)
					b.StopTimer()
					if err != nil {
						b.Fatal(err)
					}
					for _, key := range [][]byte{first, last} {
						if _, err := db.Get(key); err != nil {
							b.Fatalf("Get(%q): %v", key, err)
						}
					}
					if err := db.Close(); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
				}
				b.ReportMetric(float64(records), "records")
				b.ReportMetric(float64(files), "files")
			})
		}
	}
}

// removeHintFiles removes the hint files in dir, and fails the benchmark if
// there is not one for every data file but the newest.
func removeHintFiles(b *testing.B, dir string) {
	b.Helper()
	hints, err := filepath.Glob(filepath.Join(dir, "*.hint"))
	if err != nil {
		b.Fatal(err)
	}
	data, err := filepath.Glob(filepath.Join(dir, "*.data"))
	if err != nil {
		b.Fatal(err)
	}
	if len(hints) != len(data)-1 {
		b.Fatalf("the store has %d hint files for %d data files", len(hints), len(data))
	}
	for _, path := range hints {
		if err := os.Remove(path); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkMerge measures Merge on the store that BenchmarkOpen opens, for
// the same three value sizes. Before each merge, with the clock stopped, one
// key of the oldest records is put again, so that one record in the older
// files is out of date: without one, Merge has nothing to drop and does
// nothing. Every other record is current, so a merge copies the six older
// data files, about 24 MiB, all but whole. The files it reads are in the
// operating system's cache.
//
// While a merge runs, the directory holds the old files and the new ones,
// about 60 MB at the most.
func BenchmarkMerge(b *testing.B) {
	benchmarkMerge(b, true)
}

// BenchmarkMergeNothingToDrop measures Merge on the same store with every
// record current: what it costs Merge to find out that it has nothing to
// drop.
func BenchmarkMergeNothingToDrop(b *testing.B) {
	benchmarkMerge(b, false)
}

func benchmarkMerge(b *testing.B, drop bool) {
	for _, valueSize := range []int{128, 1024, 4096} {
		b.Run(fmt.Sprintf("value=%d", valueSize), func(b *testing.B) {
			dir := b.TempDir()
			records, files, _ := fillBenchStore(b, dir, valueSize)
			db, err := minikv.Open(dir, &minikv.Options{MaxFileSize: benchOpenMaxFileSize})
			if err != nil {
				b.Fatal(err)
			}
			defer db.Close()
			data, err := filepath.Glob(filepath.Join(dir, "*.data"))
			if err != nil {
				b.Fatal(err)
			}
			var merged int64 // the size of every data file but the newest
			for _, path := range data[:len(data)-1] {
				info, err := os.Stat(path)
				if err != nil {
					b.Fatal(err)
				}
				merged += info.Size()
			}
			value := make([]byte, valueSize)
			puts := 0

			if drop {
				b.SetBytes(merged)
			}
			b.ReportAllocs()
			for b.Loop() {
				if drop {
					b.StopTimer()
					// A key that was put again is in the newest file from
					// then on, and so are the last keys from the start:
					// putting one of those leaves nothing to drop.
					if puts == records/2 {
						b.Fatalf("%d keys were put again, which leaves too few with a record in the older files", puts)
					}
					if err := db.Put(benchKey(puts), value); err != nil {
						b.Fatal(err)
					}
					puts++
					b.StartTimer()
				}
				if err := db.Merge(); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(records), "records")
			b.ReportMetric(float64(files), "files")
		})
	}
}
