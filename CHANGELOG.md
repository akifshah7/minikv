# Changelog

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
