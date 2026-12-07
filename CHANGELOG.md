# Changelog

## 2026-12-07: end of the day, after the index and the hint files

A second session on the same day as the entries below. The store stopped keeping values in memory and learned to start from hint files, in the five steps recorded below this entry: a startup benchmark, the index with `Get` reading from the file, hint files written at rollover, `Open` reading them, and `Open` writing the ones it had to do without. This entry closes the session; it adds no code.

### State at the end of the day

- A store from `Open` holds in memory only an index of key → (file, offset, value length). `Get` reads the record from its data file with one `ReadAt` and checks its checksum.
- Every data file that is full has a hint file next to it, written when the file is closed at rollover. `Open` builds the index from the hint files and scans only the newest data file, plus any older one whose hint file is missing or no good; for those it writes the hint file again.
- `Open` on the benchmark store (24 MiB of records in 7 data files, the files in the operating system's cache) takes 67 ms with 128-byte values, 6.2 ms with 1,024-byte values and 1.4 ms with 4,096-byte values. Read from the disk it takes 87 ms, 12.9 ms and 6.9 ms.
- At the start of the session, with every value copied into memory, `Open` took 131 ms, 37 ms and 25 ms from the cache and 187 ms, 109 ms and 99 ms from the disk, on a store of 32 MiB. Three quarters of that, for the smaller store of now, would be about 98, 28 and 19 ms and 140, 82 and 74 ms; that is arithmetic, not a measurement.
- `Get` of a random key takes 1.6 to 4.5 µs with the file in the cache, two to two and a half times what the copy from memory took.
- Still missing from v1: the directory lock, the sync modes, safety for concurrent use, and stopping after a write that fails part-way. Compaction and range scans are not started.
- Nothing from this session is committed.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 112 tests. Three more runs without the race detector pass too. Nothing failed, so nothing needed fixing.
- `go vet ./...` (also for macOS, where the cold benchmark is skipped) and `gofmt -l .` are clean, and `cmd/minikv` builds.
- `FuzzOpen` ran 86,000 inputs in 20 seconds and `FuzzOpenHint` 6,400 in 20 seconds, without a failure.
- Every benchmark ran once.
- `scratch/` and `bin/` are empty again.

### Found

Things that came up during the session and are not dealt with. All but the last are items in `FEATURES.md` now.

- **`Open` no longer reads the older data files**, so a record that is damaged in place is found only when `Get` reads it, and never if it was overwritten or deleted later. There is no way to check a whole store on request.
- **What is left of `Open` with small values is filling the map**: 94% of it in a profile, almost half of `Open` being the map growing. The entry counts in the hint files could size it at the start.
- **A hint file is trusted for what it says.** Its checksum catches damage, not a whole hint file that belongs to another data file of the same size.
- **A hint that cannot be written is silent**, at rollover and in `Open`, and its data file is then scanned on every start.
- **The pause at rollover** for writing the hint: 10 to 38 ms for a 24 MiB data file, not measured for the default 64 MiB.
- **A hint file is read whole into memory**, and a `.hint.tmp` file left by a crash is only removed when its data file gets a new hint.
- **`Get` reads from the file on every call.** It was only measured with the files in the cache.
- **`Get` opens and closes handles of older files**, so it changes the store; that needs its own lock when the store is made safe for concurrent use. Compaction will have to close the handles of the files it removes.
- **The benchmark numbers are hard to take on this machine**, which other work shares: runs made while it is busy took two to four times as long. All numbers in the entries below are from runs that started with 80% to 90% of the CPU idle, picked by hand, often only 3 to 8 of each.
- **The benchmark store is small**, 24 MiB in 4 MiB files, because `scratch/` may hold 40 MB. Nothing was measured with data files of the default 64 MiB.
- One run of `FuzzOpenHint` earlier in the session stopped with an error from Go's own fuzz cache in the home folder (a cache file that was not there). It reported no failing input, and the runs after it passed.

### Changed

- `FEATURES.md`: the notes on what a closed store does, on `New()`, and on which tests cut an older file at every length; the items for the points under Found, in Stages 1, 3, 4 and 5.

## 2026-12-07: `Open` writes the hint files it had to do without

Later the same day as the entry below. An older data file whose hint file is missing or no good is no longer scanned on every start: the first `Open` that scans it writes its hint file.

### Added

- **A new hint file for every older data file that `Open` scans** (`db.go`, `hint.go`): one with no hint file, or with a hint file that `Open` could not use because it is cut short, damaged, of another version, or older than the data file. The new file replaces the old one.
- **Written during the scan.** The hint entries are written as the records are read, so the data file is read once, not twice.
- **Put in place only when the store is open.** Each new hint file is written and synced under its temporary name while its data file is scanned. When every file has been read and `Open` is about to return the store, they are renamed. If `Open` fails, they are removed.
- **Tests** (`hint_test.go`). After an `Open` that had to scan, every older data file has its right hint file and nothing else in the directory has changed; this is now checked after every case of the tests of missing, cut, damaged and wrong hint files, over 350 in all. The next `Open` uses the new hint file. Four ways for `Open` to fail after it has scanned a file leave the directory as it was. A hint file that cannot be written (a directory in its place, or in the place of the temporary file) does not fail `Open`, twice in a row. A leftover temporary file is replaced. `FuzzOpenHint` now also requires that the hint file after `Open` is either the one it was given or the right one, and that the store is right whenever it was replaced. Putting the hint files in place on failure, leaving the temporary files behind, or not writing them at all each makes tests fail. All pass under `go test -race`; `FuzzOpenHint` ran 40 seconds and `FuzzOpen` 20 without a failure.

### Decided

- **A failed `Open` still changes nothing in the directory.** That is why the new hint files wait under their temporary names.
- **A hint that cannot be written or renamed does not fail `Open`**, as at rollover. That data file is scanned again next time. Nothing reports it.
- **The hint file is synced**, as at rollover.
- **The hint file of the newest data file is still never written or read.**
- **A store whose hint files are all good is opened without writing anything.**

### Measured

The store of the entry below (24 MiB of records in 7 data files), same machine, runs from moments when at least 80% of the CPU was idle, 4 to 6 of each. Median, with the lowest and highest run in brackets. "Scan and write the hints" is a start with all 6 hint files missing; "scan only" is what that took in the entry below, before `Open` wrote hints.

With the files in the operating system's cache:

| Values | Scan only, before | Scan and write the hints | With hint files |
|---|---|---|---|
| 128 bytes | 88 ms | 132 ms (126 to 136) | 67 ms (66 to 77) |
| 1,024 bytes | 16 ms | 34 ms (32 to 35) | 6.2 ms (6.2 to 6.6) |
| 4,096 bytes | 8.9 ms | 23 ms (22 to 24) | 1.4 ms (1.4 to 1.6) |

With the files read from the disk:

| Values | Scan only, before | Scan and write the hints | With hint files |
|---|---|---|---|
| 128 bytes | 132 ms | 168 ms (163 to 174) | 87 ms (81 to 92) |
| 1,024 bytes | 74 ms | 86 ms (83 to 88) | 12.9 ms (12.2 to 14.3) |
| 4,096 bytes | 70 ms | 79 ms (76 to 84) | 6.9 ms (6.4 to 7.3) |

- Writing 6 hint files adds about 10 to 45 ms to the one start that has to scan. With 4,096-byte values the hint files are 0.2 MB in all, so most of the 14 ms from the cache is probably the six syncs; that was not measured by itself.
- A start with good hint files is as fast as before.

### Changed

- `hint.go`: the hint file is written by a small writer type that the scan at rollover and the scan in `Open` both feed.
- `bench_test.go`: with `hints=no` the hint files are removed before every `Open`, since `Open` now writes them back. That case therefore measures the scan together with writing the hints.
- `rollover_test.go`: a store written by hand gets hint files from `Open`; a stray `000001.hint` is no longer a file that `Open` ignores, so that test uses other names.
- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.
- In the entry below, "A hint file that cannot be used is skipped ... and left as it is", "`Open` still writes nothing" and "A data file without a usable hint file is scanned on every start" no longer hold.

### Left for later

- **A `.hint.tmp` file left by a crash** is only replaced when its data file gets a new hint. Others stay.
- **A hint that cannot be written is silent**, at rollover and in `Open`, and its data file is then scanned on every start.
- The syncs could be left out when `Open` writes hints, since a hint that did not reach the disk is caught by its checksum and written again. They are kept for now.

## 2026-12-07: `Open` reads the hint files

Later the same day as the entry below. `Open` now builds the index from the hint file of every data file that has a good one, and no longer reads those data files.

### Added

- **`Open` uses hint files** (`hint.go`, `db.go`). For every data file but the newest it reads the hint file with the same number, checks it, and puts its entries into the index in order. The data file is only opened for its header and its size.
- **Fallback to scanning.** A data file is scanned as before when it is the newest, when it has no hint file, and when its hint file cannot be read, is cut short, is damaged, is of another version, or records a smaller size than the data file has.
- **A data file that is shorter than its hint file says makes `Open` fail**, with an error that names both files and both sizes.
- **Benchmarks** (`bench_test.go`). `BenchmarkOpen` and `BenchmarkOpenCold` each run with the hint files and with the hint files removed, so one run gives both numbers.
- **Tests** (`hint_test.go`). The same store with all, some and none of its hint files, before and after more writes. A hint file that names other keys shows that `Open` takes the index from it. A hint file cut at every length, with a damaged byte at every position, with bytes after it, replaced by a directory, and 24 hint files with a right checksum and something else wrong (another version, a wrong count, a missing, repeated or misplaced entry, an offset or length that is off by one, an unknown flag, a key length past the end, and good hints of a shorter file): each is refused and the store is the same; the 24 name other keys, so using one would show, and a control without anything wrong is used. A data file that grew after its hint file is scanned. An older data file cut at every length makes `Open` fail. A hint file for the newest data file is not used. `FuzzOpenHint` opens a store with arbitrary bytes as a hint file, with and without a right checksum. Taking out any one of the checks on a hint file makes a test fail. All pass under `go test -race`; `FuzzOpenHint` ran for 100 seconds in three runs and `FuzzOpen` for 20 without a failure.

### Decided

- **A hint file is used whole or not at all.** It is read into memory and checked completely before the first entry goes into the index: header, checksum, flags, the number of entries, and that the records it lists follow each other from offset 5 to the size it records for the data file.
- **Shorter data file: fail. Longer data file: scan.** A data file can only be shorter than its hint file says if it lost its end, and scanning it would open the store without those records if the cut is on a record boundary. A longer one means the hint is of an earlier state of the file, which the scan handles.
- **The data file's header is still checked** when its hint file is used, so a data file of another format version is refused as before.
- **The newest data file is always scanned**, and a hint file with its number is not read.
- **A hint file that cannot be used is skipped without a word**, and left as it is. `Open` still writes nothing but repairs to the newest data file.

### Changed in behaviour

- **`Open` no longer finds a record that is damaged in place in an older data file, if that file has a good hint file.** It does not read the record. `Get` fails for that key when it reads the record, and a damaged record that was overwritten or deleted later is not noticed. Before, any failed checksum in an older file made `Open` fail. `TestOpenFailsOnDamageInAnOlderFile` now runs each kind of damage both ways.
- **An older data file cut exactly on a record boundary** now makes `Open` fail if the file has its hint file. Without one it still opens with the records after the cut missing.
- **A hint file is trusted.** One that is whole but wrong, such as one copied from another store, can hide keys or list keys that are not in the data file. `Get` still does not return a value for the wrong key: it fails, because the record it reads is not a put of that key.

### Measured

`Open` on the store of the entry below: 24 MiB of records in 7 data files, of which 6 have a hint file and the newest, nearly empty, is scanned. Same machine, still busy with other work; runs from moments when at least 80% of the CPU was idle, 3 to 8 of each (one of them a single run, marked). Median, with the lowest and highest run in brackets.

With the files in the operating system's cache:

| Values | Records | Scanning the data files | With hint files |
|---|---|---|---|
| 128 bytes | 160,291 | 88 ms (81 to 93) | 65 ms (62 to 68) |
| 1,024 bytes | 23,899 | 16 ms (one run) | 6.6 ms (6.5 to 6.7) |
| 4,096 bytes | 6,100 | 8.9 ms (8.3 to 9.5) | 1.6 ms (1.5 to 1.6) |

With the files read from the disk:

| Values | Scanning the data files | With hint files |
|---|---|---|
| 128 bytes | 132 ms (125 to 137) | 85 ms (82 to 93) |
| 1,024 bytes | 74 ms (72 to 76) | 13.5 ms (12.7 to 14.1) |
| 4,096 bytes | 70 ms (68 to 76) | 7.3 ms (6.4 to 8.9) |

- The scanning columns agree with the entry below, where the same store was measured before `Open` read hints.
- The gain grows with the size of the values, because a hint file leaves the values unread. With 128-byte values the hint files are a fifth of the size of the data.
- **What is left with hint files is building the index.** In a CPU profile of the 128-byte case from the cache, 94% of `Open` is putting the entries into the index, and nearly half of `Open` is the map growing as it fills. Reading and checking the hint files is about 4%.

To repeat it:

    mkdir -p scratch/tmp bin
    export TMPDIR=$PWD/scratch/tmp GOTMPDIR=$PWD/scratch/tmp
    go test -c -o bin/minikv.test .
    ./bin/minikv.test -test.run '^$' -test.bench Open -test.benchtime 2s -test.count 6

### Changed

- `rollover_test.go`: the test of damage in an older file runs with and without the hint file.
- `hint_test.go`: the test that `Open` ignores hint files is replaced by the tests above.
- `FEATURES.md`, `DESIGN.md` (Opening with hint files, and Recovery) and `README.md` updated to match.
- In the entry below, "Nothing reads the hint files yet" and the first two items under "Left for later" no longer hold, except for the `.hint.tmp` files.

### Left for later

- **The map could be made the right size at the start**, from the entry counts in the hint files, which would take away most of the growing. The counts include overwritten and deleted records, so a store with many of those would get a map that is too large.
- **A data file without a usable hint file is scanned on every start.** Nothing writes the missing hint, and nothing says that it is missing.
- **`Open` does not remove a `.hint.tmp` file** that a crash left behind.
- **A hint file is read whole into memory.** For a 64 MiB data file of small records that is tens of megabytes for a moment.
- Hint files for what compaction writes.

## 2026-12-07: hint files written at rollover

Later the same day as the entry below. A data file that is full now gets a hint file next to it. Nothing reads the hint files yet: `Open` works exactly as before.

### Added

- **A hint file for every data file that is closed at rollover** (`hint.go`): `000012.hint` for `000012.data`. It has an entry for every record of the data file, in file order, with the key, a tombstone flag, the length of the value and the offset of the record, and no values. A trailer holds the number of entries, the size of the data file, and a CRC-32C of the whole hint file. The layout is in `DESIGN.md` under Hint files.
- **Written by scanning the closed data file**, with the code `Open` scans with, to `000012.hint.tmp`, which is synced and then renamed to `000012.hint`.
- **Tests.** `hint_test.go`: the bytes of a hint file against bytes written by hand; empty, binary and 180 KB keys, a 300 KB value and a record larger than the file limit; records that earlier sessions wrote; no hint for the newest file, also after `Close`; a hint file or temporary file that is in the way is replaced; a hint that cannot be written (a directory in its place, or in the place of the temporary file) is skipped and the store carries on; `Open` gives the same store and leaves the files alone with right, missing, swapped and cut hint files. `hintfile_test.go`: no hint is written for a data file that is missing, empty, foreign, torn or damaged, the hint that was there stays, and nothing is left behind. The helpers of the rollover tests now require the hint file of every data file but the newest and compare it with the data file, entry by entry, using the tests' own parser, so every rollover test and the model test over more than 100 files check hints too. Leaving tombstones out, writing the wrong offset, leaving the temporary file behind, or letting a failed hint fail the `Put` each makes tests fail. All pass under `go test -race`, and `FuzzOpen` ran 74,000 inputs without a failure.

### Decided

- **Tombstones are in the hint.** A closed file can hold the delete of a key whose value is in an older file. Without the tombstone, an index built from hints would bring the key back.
- **Every record gets an entry, also one that a later record in the same file overwrites.** The hint is what a scan gives, nothing merged.
- **The hint is made by reading the closed file again**, not collected while the file fills. That costs no memory, covers records from earlier sessions without `Open` doing anything for it, and the same function can later write the hint of any data file. The cost is under Measured.
- **The trailer records the size of the data file and the number of entries.** With it `Open` can later notice an older data file that was cut on a record boundary, and refuse a hint that belongs to another file.
- **One checksum over the whole hint file**, at its end.
- **The hint is written after the next data file is created**, so the newest data file never has a hint, whenever the process dies.
- **The hint file is synced before it is renamed.**
- **A hint that cannot be written does not fail the `Put` or `Delete`.** The record is written to the new file as usual, the temporary file is removed, and that data file has no hint. Nothing reports it.
- **Closing the store writes no hint** for the newest file.

### Measured

On this machine, which was still busy with other work; runs from moments when at least 80% of the CPU was idle, 3 to 6 of each. Median, with the lowest and highest run in brackets.

Writing the hint of one 24 MiB data file that is in the operating system's cache, sync and rename included. This is the pause added to the `Put` that closes the file:

| Values | Time | Hint file |
|---|---|---|
| 128 bytes | 38 ms (37 to 40) | 5.3 MB |
| 1,024 bytes | 15 ms (14 to 15) | 0.8 MB |
| 4,096 bytes | 10 ms (10 to 11) | 0.2 MB |

A data file of the default 64 MiB is 2.7 times that size, which would make it about 100 ms, 40 ms and 27 ms; that was not measured. With 16-byte keys and 128-byte values the hint files add a fifth to the size of the store.

The startup benchmark now holds 24 MiB of records in 7 data files instead of 32 MiB in 9, so that the store with its hint files stays under the 40 MB allowed in `scratch/`. `Open` on that store, which is the number to compare with once `Open` reads hints:

| Values | Records | From the cache | From the disk |
|---|---|---|---|
| 128 bytes | 160,291 | 83 ms (83 to 89) | 135 ms (128 to 137) |
| 1,024 bytes | 23,899 | 16 ms (15 to 17) | 77 ms (75 to 78) |
| 4,096 bytes | 6,100 | 9 ms (8 to 9) | 70 ms (67 to 72) |

`Open` itself is no slower for the change to the scan: on the 32 MiB store of the entry below, with 128-byte values and no hint files, it took 104 ms (94 to 113) from the cache, against 103 ms before.

### Changed

- `recover.go`: the scan of a data file is separate from what is done with each record, so that `Open` and the hint writer share it.
- `db.go`: rollover writes the hint after creating the next file.
- `rollover_test.go`, `cmd/minikv/main_test.go`: the directory listings they expect include the hint files; the size checks look at data files only.
- `bench_test.go`: 24 MiB instead of 32 MiB, and the hint files are not counted as data.
- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.

### Left for later

- **`Open` does not read hint files**, does not check the size they record, and does not remove a `.hint.tmp` that a crash left behind.
- **Data files without a hint stay without one**: those written before today, and one whose hint failed.
- **The pause at rollover.** The hint could be written in the background, since the closed file no longer changes.
- **A failed hint is silent.**
- **The directory is not synced after the rename**, as it is not after a data file is created.
- The file read at rollover was only measured from the cache. If the system has dropped the start of a 64 MiB file from its cache by the time it is full, the scan reads it from the disk.

## 2026-12-07: an index of locations, and `Get` reads from the file

Later the same day as the entry below. A store from `Open` no longer keeps any value in memory.

### Added

- **The index** (`index.go`). For every key it holds the number of the data file, the offset of the record in it and the length of the value: 24 bytes for each key besides the key. `Put` points the key at the record it has just appended, `Delete` removes the key, and `Open` does the same for every record it scans. `Keys` lists the keys of the index.
- **`Get` reads the record from its data file** with one `ReadAt`: header, key and value. It checks the checksum, and that the record is a put of that key, and returns the value.
- **Reading older files.** Records in the newest file are read through the handle that appends to it. An older file is opened for reading when `Get` first needs it and stays open; at most 128 are open at a time, and one is closed at random to make room for the next.
- **`BenchmarkGet`** (`bench_test.go`): random keys from the store that `BenchmarkOpen` opens, with the files in the operating system's cache.
- **Tests.** `get_test.go`: a record rewritten in the file while the store is open is what `Get` returns, in an older file and in the newest; overwrites and deletes across files, before and after a reopen; a flipped byte at every position of a record makes `Get` fail and name the file and offset, while the other keys still read and the key reads again once the byte is put back; a good record of another key in its place, a truncated file and a removed file make `Get` fail too; `Get` after `Close`; the returned slice is the caller's. `readers_test.go`: 306 one-record files read in three orders, on the store that wrote them and on a reopened one, never with more than 128 older files open. Taking out the checksum check, the check of the key, or the limit on open files each makes one of these tests fail. All pass under `go test -race`, and `FuzzOpen` ran 32,000 inputs without a failure.

### Decided

- **`Get` checks the checksum on every read.** A record can go bad after `Open` has scanned it, and with hint files `Open` will not read the older files at all. A record that fails is an error from `Get`, not a missing key; the key stays in the index.
- **The index points at the start of the record**, not at the value, so that the read covers what the checksum covers.
- **Older files are opened when first read, not all at `Open`**, and the number kept open is capped, so that a store of many small files does not run out of file descriptors.
- **After `Close`, `Get` fails** with an error that wraps `os.ErrClosed`, as `Put` and `Delete` already did. Before, it answered from memory. `Keys` still lists the keys. What a closed store should do is still open in `DESIGN.md`.
- **A store from `New`** keeps its keys and values in a map, as before. It has no files to read from.

### Measured

The same store as in the entry below (32 MiB in 9 files) on the same machine, which was busy with other work for most of the time, so there are only 2 to 8 runs of each from moments when it was idle. Median, with the lowest and highest run in brackets; where there are only 2 runs, both.

`Open`, which no longer copies the values:

| Values | From the cache, before | now | From the disk, before | now |
|---|---|---|---|---|
| 128 bytes | 131 ms | 103 ms (101 to 110) | 187 ms | 167 ms (167 to 181) |
| 1,024 bytes | 37 ms | 24 ms (23 to 25) | 109 ms | 98 ms (94 to 102) |
| 4,096 bytes | 25 ms | 13 ms (11 to 13) | 99 ms | 91 and 97 ms |

The "now" columns are what hint files have to beat. Each `Open` now allocates 30 MB, 7 MB and 2 MB for the three value sizes, down from 57 MB, 40 MB and 36 MB.

`Get` of a random key, which is now a read from the file and a checksum instead of a copy from memory:

| Values | Before | Now |
|---|---|---|
| 128 bytes | 0.74 µs (0.72 to 0.74) | 1.65 µs (1.58 to 1.70) |
| 1,024 bytes | 0.90 µs (0.89 to 1.04) | 2.25 µs (2.17 to 2.41) |
| 4,096 bytes | 1.7 µs (1.5 to 1.8) | 4.3 and 4.5 µs |

### Changed

- `recover.go` and `datafile.go`: the scan fills the index instead of a map of values, and appending a record returns its offset.
- `datafile_test.go`: the test of a failed `Put` and `Delete` after `Close` reopens the store to check that nothing changed, since the closed store can no longer read.
- `FEATURES.md`, `DESIGN.md` (a new section, Index and reads) and `README.md` updated to match.
- In the entry below, "hint files cannot make `Open` faster as the store stands" no longer holds: `Open` reads the values only to check them.

### Left for later

- **`Open` still reads every byte of every file**, to check the checksums. From the disk that reading adds 65 to 80 ms to each `Open` above, which is what a hint file saves, along with the checksums.
- **Concurrent readers.** `Get` opens and closes handles of older files, so it changes the store. That needs a lock of its own when the store is made safe for concurrent use.
- **Compaction** will have to close the handles of the files it removes.
- A record that fails its checksum in `Get` is a plain error message, like the errors from `Open`.
- `Get` was only measured with the files in the cache. A read of a record that is not in the cache costs a disk read.

## 2026-12-07: startup benchmark, before hint files

Later the same day as the entry below. A benchmark for `Open`, and its numbers as the store stands, to compare against once hint files exist. No change to the library.

### Added

- **`BenchmarkOpen` and `BenchmarkOpenCold`** (`bench_test.go`). Each fills a store with about 32 MiB of records, every key put once with a 16-byte key, under a 4 MiB file limit, which gives 9 data files (8 full, the last nearly empty). It then times `Open` alone, not the `Close` after it, for values of 128, 1,024 and 4,096 bytes. `BenchmarkOpen` reads the files from the operating system's cache. `BenchmarkOpenCold` drops them from the cache before every `Open`, so they are read from the disk as after a reboot; it checks that they are gone, and is skipped where they cannot be dropped (not on Linux, or a filesystem in memory).
- `evict_linux_test.go` and `evict_other_test.go`: dropping a file from the page cache, for the cold benchmark.

### Measured

`Open` on 32 MiB in 9 files, on this machine (4 cores, AMD EPYC-Rome, a virtual disk with ext4, Go 1.27.4). Median of 9 to 12 runs of 1.5 seconds each, with the lowest and highest run in brackets:

| Values | Records | From the cache | From the disk |
|---|---|---|---|
| 128 bytes | 213,722 | 131 ms (126 to 137) | 187 ms (171 to 361) |
| 1,024 bytes | 31,865 | 37 ms (36 to 40) | 109 ms (102 to 117) |
| 4,096 bytes | 8,134 | 25 ms (25 to 30) | 99 ms (92 to 103) |

- Each `Open` allocates 57 MB, 40 MB and 36 MB for the three value sizes, because every value is copied into memory.
- The machine was shared with other work, and runs made while it was busy took two to four times as long. The numbers above are from runs that started with at least 90% of the CPU idle.
- A single `Open` in a fresh process was slower than the benchmark, which repeats `Open` in one process: 150 to 175 ms, 41 to 47 ms and 27 to 42 ms from the cache for the three value sizes, over five runs each by hand.
- A CPU profile of the run from the cache: with 128-byte values about half of the time in `Open` goes to filling the map of keys, a fifth to reading the files, a fifth to copying the values and a tenth to the checksums. With 4,096-byte values reading and copying the values take about three quarters.

To repeat it, with everything kept inside the repository:

    mkdir -p scratch/tmp bin
    export TMPDIR=$PWD/scratch/tmp GOTMPDIR=$PWD/scratch/tmp
    go test -c -o bin/minikv.test .
    ./bin/minikv.test -test.run '^$' -test.bench Open -test.benchtime 2s -test.count 6

### Found

- **Hint files cannot make `Open` faster as the store stands.** `Open` copies every value into memory, so it has to read every data file in full whatever a hint says. A hint only saves the reading once the store keeps an index of key → (file, offset, size) and `Get` reads the value from the file, the two unticked items in Stage 1 of `FEATURES.md`.
- **With small values most of the time is not reading.** From the cache, about half of `Open` for 128-byte values is building the map, which a hint file leaves as it is.
- 32 MiB is as much as the benchmark may hold with `scratch/` limited to 40 MB. A store of 64 MiB files was not measured.

### Changed

- `FEATURES.md`: the startup benchmark noted under Stage 3 and Stage 5.

## 2026-12-07: end of the day

The store went from memory only to disk today, in the five steps recorded in the entries below: `Put` appends to a data file, `Delete` appends a tombstone, `Open` reads the file back, the shell takes `-dir`, and the store rolls over to numbered files at a settable size. This entry closes the day; it adds no code.

### State at the end of the day

- A store from `Open(dir, options)` keeps every put and delete in numbered data files, survives being closed and reopened, cuts a torn write off the newest file, and refuses a damaged file by name and offset.
- `minikv -dir <path>` keeps the shell's data between runs, and `-max-file-size <bytes>` sets where the next file starts.
- All keys and values are still held in memory. There is no index of file locations, no directory lock, no sync mode and no compaction yet.
- Nothing from today is committed.

### Checked

- `go test -race ./...`, `go vet ./...` and `gofmt -l .` are clean. Nothing failed, so nothing needed fixing.
- `FuzzOpen` ran another 20 seconds without a failure.

### Found

- **An older data file cut exactly on a record boundary opens without an error**, and the records after the cut are missing. A cut inside a record or inside the file header makes `Open` fail. This came from cutting both older files of a three-file store at every length by hand: only the cuts on a record boundary opened. The format holds nothing that says how long a finished file should be. Written down in `DESIGN.md` under Recovery and as a design item in Stage 3 of `FEATURES.md`.

### Changed

- `FEATURES.md`: the record-boundary item, and three tests left for later: an older file cut at every byte length, a torn write inside a record larger than the read buffer, and `FuzzOpen` over several files.
- `DESIGN.md`: the record-boundary case added to the recovery gaps and to the open questions.

## 2026-12-07: several data files, with a size limit

Later the same day as the entry below. The store no longer keeps everything in `000001.data`.

### Added

- **`Options.MaxFileSize`** (`options.go`), in bytes. A `Put` or `Delete` whose record would take the newest data file past the limit syncs and closes that file, creates the next number with its header, and writes the record there.
- **`Open` reads every data file** in number order and appends to the one with the highest number.
- **`minikv -max-file-size <bytes>`** in the shell, for use with `-dir`.
- **Tests** (`rollover_test.go`, `filename_test.go`, `cmd/minikv/main_test.go`). Exact file contents after rollover, for limits that a file reaches exactly and misses by one byte. A record larger than the limit. Tombstones rolling over. Older files compared byte for byte after overwrites, deletes and later sessions. Reopening 24 one-record files. Gaps in the numbers and stray files. Eight kinds of damage to an older file. The torn-write test on the newest of three files. The model test with a 4,000-byte limit, over more than 100 files with about 200 reopens. The shell run with the flag. All pass under `go test -race`, and `FuzzOpen` ran 120,000 inputs without a failure after the change.

### Decided

- **`Open` takes its options as `Open(dir string, options *Options)`.** `nil` and the zero value of a field mean the default. Every caller of `Open(dir)` now passes `nil`.
- **The default limit is 64 MiB** (`DefaultMaxFileSize`).
- **The check is made before the write**, so a file never grows past the limit and may reach it exactly.
- **A record larger than the limit** goes alone into a file of its own. A file with no record in it takes any record, so no file is left holding only a header.
- **The limit is not stored.** Each `Open` may use a different one; an existing newest file that is already over the new limit simply takes no more records.
- **"Read only" means the store never writes to an older file again.** It keeps no handle on it, and `Open` opens it for reading only. The file's permissions are left as they are.
- **Only the newest file is repaired on open.** In an older file a torn tail, a last record that fails its checksum, or an empty or incomplete file header makes `Open` fail and name the file. An older file with a header and no records is accepted.
- **Gaps in the numbers are accepted**, since compaction will leave them. The next file is always the highest number plus one.
- **Only names like `000012.data` are data files.** `12.data`, `0000012.data`, `000012.data.bak` and anything else in the directory are ignored.
- In the shell `-max-file-size` must be at least 1 and needs `-dir`.

### Changed

- `datafile.go` and `recover.go` reworked: the scan now reports where the good records end, and the caller decides whether a torn tail is cut off (newest file) or an error (older files).
- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.

### Checked by hand

With `bin/minikv -dir scratch/store -max-file-size 60`, since removed: six commands spread over three files of 60, 58 and 27 bytes; the next run listed the right keys, found an overwritten value from the third file and did not find a deleted key; a run without the flag kept adding to the third file.

### Left for later

- **The directory is not synced after a data file is created.** The old file is synced before the new one is started, but after a power loss the new file itself could be missing. Added to Stage 3 of `FEATURES.md`.
- **No test counts the sync before rollover.** That needs the file interface for fault injection.
- **A write that fails part-way** can now leave a partial record in a file that later stops being the newest, and `Open` would then refuse the store. The existing item in Stage 1 covers it.
- The values of all files are still held in memory. Nothing reads the older files after `Open`.

## 2026-12-07: the shell takes `-dir`

Later the same day as the entry below. The shell can now keep its store on disk.

### Added

- **`minikv -dir <path>`** (`cmd/minikv/main.go`) opens the store in that directory with `minikv.Open`, creating the directory if needed, and closes it when the shell ends. What is put in one run is there in the next.
- **Banner with `-dir`.** On a terminal the first line names the directory and says how many keys the store holds, for example `minikv: store in data, 2 keys. Changes are saved as you make them.`
- **Exit status.** 0 after a normal end, 1 when the store cannot be opened or closed or the shell cannot read or write, 2 for bad arguments. `-h` prints the usage text.
- **Tests** (`cmd/minikv/main_test.go`). The whole program is run on a directory several times and each run must see what the earlier ones left. Others cover a missing directory, two directories, no `-dir`, the banner, bad arguments, and a directory that is a file or holds a damaged data file.

### Decided

- `-dir` is optional. Without it the shell runs on the in-memory store as before, with the same banner.
- An argument that is not a flag, an unknown flag, and `-dir` with no path or an empty one are refused with the usage text.

### Changed

- `runShell` takes the banner to show instead of a flag saying whether to show one. An empty banner means piped input: no banner and no prompts.
- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.

### Checked by hand

With the built `bin/minikv` on a store in `scratch/`, since removed:

- Two piped runs: the second read back what the first put, and a deleted key stayed deleted.
- On a terminal (through `script`): the banner showed the directory and the key count, and Ctrl-D ended the shell.
- Ctrl-C right after a `put` on a terminal: the next run still had the key.

### Left for later

- Ctrl-C ends the process without calling `Close`. No data is lost, since each record is with the OS before `OK` is printed, but the final sync is skipped.
- `exit` and `help` are still not commands.
- Two shells can open the same directory at once, because there is no directory lock yet. Each would append to the file without seeing the other's records until it is restarted.

## 2026-12-07: `Open` reads the data file back

Later the same day as the entry below. A store that is closed and opened again now holds what was put and deleted before.

### Added

- **`Open` replays the data file** (`recover.go`). It reads the file from start to end and applies every put and tombstone, in file order, to the in-memory map of keys and values. New records are appended after the old ones.
- **A torn record at the end of the file is cut off.** That is a last record that runs past the end of the file, or that ends exactly there and fails its checksum. The file is truncated to the end of the last good record and the store opens.
- **A torn file header is completed.** A file shorter than the header whose bytes are the start of the header gets a whole one. Other short files are still refused.
- **Corruption makes `Open` fail.** A record that fails its checksum with more bytes after it gives an error that names the file and the offset of the record, and the file is left as it is.
- **Tests** (`recover_test.go`). Reopening finds earlier puts, the latest value of an overwritten key, and no deleted key; ten sessions on one directory; empty, binary and 320 KB entries. The torn-write test cuts a log at every byte length. The corruption test flips a byte at every position of every record but the last. The model test on a store from `Open` now closes and reopens it about 200 times in 20,000 steps and compares everything after each reopen. `FuzzOpen` opens files with arbitrary content and checks the result against the tests' own parser; it ran 183,000 inputs in 45 seconds without a failure. All pass under `go test -race`.

### Decided

- A record with a correct checksum but an unknown flag, or a tombstone that carries a value, makes `Open` fail wherever it is in the file.
- `Open` truncates a torn tail without reporting it.
- The reopened store is rebuilt into the same in-memory map as before, values included. The index of file locations and reading values with `ReadAt` are separate items in `FEATURES.md`.

### Changed

- `datafile_test.go`: a 4-byte file `MKVD` and a 1-byte file `M` are no longer refused, since they are torn headers. The test uses `MKVX` and `X` instead.
- `db_test.go`: the model test helper takes a function that reopens the store.
- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.
- In the two entries below, "a store from `Open` starts empty every time" and the advice not to keep data files no longer hold.

### Left for later

- **A damaged length in the middle of the file that points past the end** cannot be told from a torn tail with this record layout. `Open` truncates there and the later records are lost without an error. A checksum over the record header would fix it; it is a format change, listed as a design item.
- **A tail of zeros longer than 13 bytes** makes `Open` fail as corruption instead of being cut off.
- `Delete` still appends a tombstone for a key that is not in the store. It no longer has to.
- The shell still uses `New()`. Nothing stands in the way of `-dir` any more.
- The truncation of a torn tail is not synced by itself, and there is still no directory lock, so two processes can open and truncate the same file.

## 2026-12-07: `Delete` appends a tombstone

Later the same day as the entry below. With this, the data file of a store from `Open` records every change made to it, in order. It is still write-only: nothing is read back.

### Added

- **`Delete` appends a tombstone record** in a store from `Open`, with one unbuffered write, before it removes the key from memory. If the write fails, `Delete` returns the error and the key stays as it was. `Delete` can therefore return an error now.
- **Tests.** The tombstone's bytes are compared with bytes written by hand, both from the encoder and in the file. Other tests cover deletes appended in order between puts, a delete of a key that only an earlier session wrote, and `Delete` after `Close`. The model test on a store from `Open` now checks the file against the puts and the deletes made. All pass under `go test -race`.

### Decided

- A tombstone is a record with bit 0 of the flags set, the deleted key, and a value length of zero.
- `Delete` appends a tombstone even when the key is not in the store. A store from `Open` starts empty while the file may still hold the key from an earlier session, so skipping the tombstone would lose the delete. Whether to skip it once `Open` rebuilds the index is noted in `FEATURES.md`.

### Changed

- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.
- In the entry below, "`Delete` writes nothing to the file" under "Left for later" no longer holds. The rest of that list still does.

## 2026-12-07: `Put` appends to a data file

Later the same day as the in-memory entry below. This is the first on-disk step and only the write side: a store from `Open` appends a record to a data file for every `Put`. Reads still come from memory and nothing is read back from the file.

### Added

- **`Open(dir string) (*DB, error)`** (`db.go`). Creates the directory if it is missing and opens `000001.data` in it for appending. A new or empty file gets the file header. An existing file must start with the header; records already in it are kept and new ones go after them.
- **`Put` appends a record** (`record.go`, `datafile.go`) in a store from `Open`, with one unbuffered write, before it changes the value in memory. If the write fails, `Put` returns the error and the value in memory is unchanged.
- **`Close() error`** syncs the data file and closes it. On a store from `New` it does nothing.
- **Tests.** `record_test.go` compares encoded records with bytes written by hand. `datafile_test.go` covers the header of a new file, a record's bytes in the file while the store is still open, puts appended in order, reopening, refusal of a wrong magic number, an unknown version and a file shorter than the header, and `Put` after `Close`. The model test now also runs on a store from `Open`, and afterwards the file must hold exactly the puts made, in order. The tests parse the file with their own code and their own bit-by-bit CRC-32C. All pass under `go test -race`.

### Decided

- File header: the four bytes `MKVD`, then a version byte, currently 1.
- Record: a 4-byte CRC-32C, a flags byte with bit 0 for a tombstone, a 4-byte key length, a 4-byte value length, then the key and the value. Integers are little-endian, and the checksum covers everything after itself. The tables are in `DESIGN.md`.
- The format caps a key and a value at 4 GiB − 1 each. Lower limits are still open, and an empty key is still accepted.
- `Open` takes only the directory for now. How it takes options is still open.
- The errors from `Open` and `Put` are plain messages that name the file, not exported error values.

### Changed

- `db_test.go`: the body of the model test moved into a helper, so it can run on both kinds of store.
- `FEATURES.md`, `DESIGN.md` and `README.md` updated to match.

### Left for later

- **A store from `Open` starts empty every time.** `Open` does not scan the file, and `Get` and `Keys` are answered from memory.
- **`Delete` writes nothing to the file**, so a file written today does not record deletes. A data file from this stage should not be kept as real data once `Open` starts reading files back.
- **A write that fails part-way** can leave part of a record at the end of the file, and later puts would be appended after it. Added to `FEATURES.md`.
- The shell still uses `New()` and takes no `-dir`. Pointing it at a directory now would look like saving, while nothing is read back.
- No directory lock, no background sync, no rollover. Between `Put` and `Close` the data is with the OS but not synced.
- After `Close`, `Put` fails with the OS's "file already closed" error, and `Get` still answers from memory. What a closed store should do is open.

## 2026-12-07: in-memory store and shell

Later the same day as the design entry below. The store now works in memory only, with a shell on top of it. Nothing is written to disk yet, so none of the on-disk items of Stage 1 in `FEATURES.md` is done.

### Added

- **Library (`db.go`).** `New()` returns an empty in-memory store. `Put(key, value []byte) error` stores a value, `Get(key []byte) ([]byte, error)` reads it back, `Delete(key []byte) error` removes a key, and `Keys() [][]byte` lists every key. The store keeps its own copies of keys and values. `Put` and `Delete` always return nil for now; the error is there for when writes go to disk. A store is not safe for concurrent use yet.
- **Shell (`cmd/minikv`).** One command per line: `put <key> <value>`, `get <key>`, `delete <key>` and `keys`. On a terminal it prints a banner listing the commands and a `> ` prompt; with piped input it prints only the results. An unknown command, missing arguments and a missing key each get a message, and the shell carries on.
- **Tests.** `db_test.go` covers put, get, delete and key listing, including 20,000 random operations compared against a `map`. `cmd/minikv/shell_test.go` runs scripted shell sessions against expected output, and `cmd/minikv/main_test.go` checks that a file, a pipe and `/dev/null` are not taken for a terminal. All pass under `go test -race`.

### Decided

- Keys and values are `[]byte`.
- `Get` reports a missing key with the error `ErrNotFound`, so an empty value is not confused with no value.
- Deleting a key that is not in the store succeeds. The shell prints `OK` for it.
- The store can list its keys, in byte order, as `Keys` in the library and `keys` in the shell. This was not in the original plan. `Keys` sorts on every call for now, which leaves the Stage 6 choice of an ordered index open.
- In the shell, the value of a `put` is the rest of the line with the blanks at both ends removed, and `keys` prints nothing for an empty store.
- While the store is in memory the shell refuses any argument, including `-dir`, so that it is not taken for a store that saves its data.
- `go test` and `go build` use Go's default build cache in `~/.cache/go-build`, outside the repository. A cache inside `scratch/` took 63 MB, over the 40 MB limit in `AGENTS.md`.

### Changed

- `FEATURES.md`: what was built is ticked, the in-memory work is listed in Stage 1, the shell commands are separate items, and the items under "Left for later" below are added.
- `DESIGN.md`: the settled parts of the library API, the `keys` command and the new open questions are recorded.
- `README.md`: says what exists and shows how to use the shell.

### Left for later

- `exit` and `help` in the shell. Typing `exit` gives the unknown-command message; Ctrl-D is the way out.
- The shell has no way to type a key that contains spaces, or a value that is empty or starts or ends with a space.
- The library accepts an empty key. Whether it should is open, along with the size limits.
- Whether the in-memory `New()` stays once `Open` exists.
- The banner and prompt on a real terminal were checked by hand, not by an automated test.

## 2026-12-07

Design only. No store code or tests exist yet; `cmd/minikv` still just prints its name.

### Added

- `DESIGN.md`: the design decisions and the questions still open.
- `FEATURES.md`: a staged checklist of everything planned. Stages 1 to 3 are v1; compaction, hint files and range scans follow.
- `CHANGELOG.md`.

### Decided

- minikv is a Go library with an interactive shell (`put`, `get`, `delete`), and no server.
- From Bitcask it keeps append-only data files, an in-memory index, per-record checksums, tombstones, merge and a directory lock.
- It leaves out timestamps, TTL, a cross-process index, mmap and group commit.
- Data files are numbered and carry a magic number and version header from the first version.
- Hint files are deferred. They need no change to the data file format.
- Sync has three modes: interval (default, 1 second), always and never.
- On open, a torn record at the tail of the newest file is truncated; a bad checksum anywhere else makes `Open` fail.
- The library is package `minikv` at the repository root; the shell is in `cmd/minikv`.
- Tests use a Go `map` as the reference model, plus torn-write, kill, format and fuzz tests.
- Range scans are planned after v1, so the index sits behind an internal type that can be replaced by an ordered one.

### Measured

- fsync on every write gives about 700 writes per second on this machine, against about 1,200,000 with no fsync, for 128-byte records. This is why the default is a 1-second interval.
