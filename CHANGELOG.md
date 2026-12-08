# Changelog

## 2026-12-08: end of the day, after 1.0.0

The day began with a look through the code before 1.0, which named the weakest part, and went on, one request at a time, to the sync modes, the data file that blocked the store when its header could not be written, and the release. The three entries below this one are the changes; this entry closes the day and adds no code.

### State at the end of the day

- **minikv is 1.0.0**: `minikv.Version`, `minikv -version`, the title of the README and the entry below.
- **Writes are synced.** `Options.Sync` is `SyncInterval` by default, a sync once a second in the background, or `SyncAlways`, or `SyncNever`. A sync that fails stops the store for writing until it is opened again. Before, nothing synced a `Put`, and nothing could be asked to.
- **A data file whose header could not be written** is completed by the next write. Before, every write that needed a new file failed with `file exists` until the store was opened again.
- **The shell has `help`**, and `minikv -h` lists the commands as well as the flags.
- **The README** has every flag, every command and every name that the library exports, and says what 1.0.0 does not do. Tests hold it to the code.
- **The format on disk is what it was.**
- **Nothing is committed and there is no tag**, by request: the whole day is in the working tree, on top of `5e93cfc`.

### Decided

In the order in which they came up.

- **The weakest part was what a power loss does**, and the sync option was the thing to do about it; the store being for one goroutine came second and stays.
- **No change to the format before 1.0.** That leaves out the checksum over the record header and the number for each batch.
- **A sync that fails stops the store.** Agreed after it was built.
- **The data file that could not get its header stays**, as the newest, and is not removed. Agreed after it was built: a store that is open for reading only may have seen it.
- **The section "What 1.0.0 does not do" stays in the README.**
- **The items of `FEATURES.md` that are not ticked wait until after 1.0.** They were listed, 117 of them then.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 255 tests, 23 more than at the end of the last round, in about 70 s. One more run without the race detector passes too, in about 41 s, with no test skipped. Nothing failed, so nothing needed fixing.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- `FuzzOpen` ran for 20 s, 33,000 files, and `FuzzOpenHint` for 15 s, 3,150 hint files, with `-fuzzminimizetime 1s`. Neither found anything. Every store they open now has a background sync.
- Over the day, 31 changes were made to the finished code one at a time to see that a test fails for each: 22 for the sync modes, 6 for the header of the next data file and 3 for the release. One passed every test at first, rollover without its lock, and got a test.
- No benchmark was run: every number in the entries below is from a program that timed itself, by hand.
- `TMPDIR` pointed into `scratch/`, and `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` into `bin/`, but for the first two commands of the day, as the entry on the sync modes says. `scratch/` and `bin/` were not there at the start of the day and are removed again.

### Found

Things that came up during the day and are not dealt with. All are in `FEATURES.md` now, as new items or in the notes of the items they belong to.

- **Several goroutines on one store end the program**, also when all of them only read: eight that only call `Get` on a store of 28 data files died with `concurrent map read and map write` in two runs of three. The type says that a store is for one goroutine; this is what happens otherwise.
- **A store that `Open` refuses cannot be checked.** `Verify` needs an open store, and a read-only `Open` fails where `Open` fails. Seen with 4 KiB of zeros at the end of the newest file and with a 4 KiB block of zeros in its middle, both of which a power loss can leave: `Open` names the offset, and cutting the file by hand is the only way on.
- **A store that is dropped without `Close`** keeps its background sync, its files and its lock for as long as the program runs. From reading the code.
- **The race detector does not see a missing lock** where two goroutines also meet at an atomic value.
- **The library cannot be asked whether a store is open for reading only**; the shell writes an empty batch to find out, now for `help` too.
- **Not tried:** a data file that cannot be created at rollover; a run of several seconds with background syncs between the writes; an `Open` of an empty directory that cannot write its first header.
- **The banner of the shell does not show the version.**

### Changed

- `FEATURES.md`: 16 more items are ticked than at the start of the day, 8 that were open and 8 that are new: the sync modes with their tests, the header of the next data file, `help`, `-version` and the README. 13 new items are open, 123 in all, with what was found above and what the entries below left for later. The notes of the items on a tail of zeros, on concurrent readers, on Ctrl-C, on the benchmark of `Put` and on running the tests inside the repository say what this day added, and its first paragraph names `help`.

## 2026-12-08: minikv 1.0.0

The first release. Asked for: the version set to 1.0.0 everywhere it shows, and the README and the help of the shell finished, so that every command and the whole library are in them. No change to what the store does or to the format on disk.

### The version

- **minikv had no version anywhere**: not in the library, the shell, the README or `go.mod`. The only versions in the code are those of the format on disk, the byte `1` in the header of a data file and of a hint file, and they stay as they are.
- **`minikv.Version`** (`version.go`) is the constant `"1.0.0"`, and the one place the number is written in the code.
- **`minikv -version`** prints `minikv 1.0.0` and opens no store, and **`minikv -h`** starts with that line (`cmd/minikv/main.go`).
- **`README.md`** has it in its title, and this entry is the release in the changelog. Tests hold the three to the constant.
- Not done: the banner of the shell does not show the version, and nothing is committed or tagged.

### The shell

- **`help`** (`cmd/minikv/shell.go`) writes a line or two for each of the nine commands, `put`, `get`, `delete`, `keys`, `batch`, `write`, `cancel`, `verify` and `help`, and how to leave. In a shell with `-read-only` it adds that `put`, `delete` and `batch` are refused. It works in a batch. Before, `help` was answered as an unknown command.
- **`minikv -h`** prints the version, the usage text and the list that `help` writes. The usage text has lines for `-version` and `-h`. After a wrong argument only the usage text follows the message, as before.
- **The lists of commands** in the banners and in the answer to an unknown command end in `help`.

### The README

Written again from the one that was there, which said "so far" and had the shell and the library mixed.

- **The shell:** a table of the five flags, the exit statuses, a table of the nine commands with what each answers, what `help` writes word for word, and the sessions that were there.
- **The library:** a program that opens a store, and a row for each of the 40 names that the package exports, with its signature: the functions and methods, the fields of `Options`, `Verification` and `Damage`, the sync modes, the errors and the constants.
- **What is in the directory**, with crashes, power loss, merging and damage in a paragraph each.
- **What 1.0.0 does not do**: one goroutine at a time, every key in memory, no merge by itself, no shell command for `Merge` or `Scan`, no repair, no sync on demand, the lock only where there is `flock`.

### Tests

- `cmd/minikv/help_test.go`, 3 tests: `-version`; `help` on its own, with a word behind it, in a batch and in a shell that only reads; and every command known to the shell, with a line in `help`, in a list of the banner, and with a row in the README, every flag with a line in the usage text and a row in the README, and the README showing what `help` writes word for word.
- `readme_test.go`, 2 tests: the exported names are read from the source files with `go/parser`, and the README must have a row for each and none for a name that is not there; the newest release in this file must be the version of the library.
- The tests of `-h`, of the banners and of the unknown command were changed to the new texts.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 255 tests, 5 more than in the entry below, in about 70 s. One more run without the race detector passes too, in about 42 s, with no test skipped.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- Three changes were each made and the tests run; each failed a test and was taken out again: `help` taken out of the shell, the row of `DB.Scan` taken out of the README, and the version set to 1.0.1.
- By hand, with the shell from `bin/`: `-version`, also with `-dir` on a directory that is not there, which it does not make; `-h`; `help` on its own, with a word behind it, in a batch and with `-read-only`; a wrong argument, which is followed by the usage text alone and ends with status 2. The program in the README was cut out of it, built and run twice: `colour is blue`.
- `TMPDIR` pointed into `scratch/`, and `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` into `bin/`. Both directories are removed again.

### Left for later

- **`exit`** is still not a command: Ctrl-D leaves the shell. The shell still has no command for `Merge` or `Scan`.
- **`DESIGN.md`** still describes the plan in places, as its item in `FEATURES.md` lists.
- Everything in "What 1.0.0 does not do" in the README.
- Nothing is committed, and there is no tag.

## 2026-12-08: a data file whose header could not be written no longer blocks the store

Asked for after the sync modes: the bug that the look through the code had found at rollover. When the write of the header of the next data file failed, as on a disk that is full, the file stayed in the directory, empty, and the store went on with the full file as its newest. Every later write that needed a new file then tried to create the same file and failed with `file exists`, also once there was room again, until the store was closed and opened.

### Fixed

- **The file that was started is the newest from then on, and the next write completes its header** (`db.go`, `datafile.go`). Rollover is now two steps: the next file is created and becomes the newest, then its header is written. If the header fails, the write that needed the file returns the error, as before. The next write finds a newest file without a header, writes the header, and then its record. It does not try to create the file again and does not start another.
- **A part of a header that was written is taken out again**, and if that fails too, the next try removes it before it writes the header.
- **The full file takes no more records** once the next one is in the directory, also when a later record is small enough to fit: before, such a record went to the full file, behind the back of a store that is open for reading only.
- **`Verify`** does not read a newest file whose header is still to be written, and does not report a part of a header there as damage (`verify.go`).
- **Tests** (`rollover_test.go`, 4 tests), through a function that the store calls before it writes such a header, which only tests set (`FailHeaders` in `export_test.go`).
  - The header fails after 0 to 5 of its bytes, with those bytes taken out again and with them left in the file: the write fails three times running, the directory holds the full file, its hint file and the started file, the store and a reader next to it hold what they held, `Verify` finds nothing wrong; then the next write goes to the started file and the reader has it.
  - The store closed with the header missing or two bytes of it there, and opened again.
  - A record that would still fit into the full file goes to the new one, and the reader sees it.
  - A merge with the header of the newest file missing.

### Decided

- **The file stays; it is not removed.** Removing it was the smaller change. But a store that is open for reading only looks for the next file with every read, and when it is there takes the file before it for complete and moves on. One that looked between the create and the remove would be left holding a file that is gone, and would miss whatever was then appended to the full file. Keeping the file, and never going back to the full one, is what that reader already relies on.
- **The header is tried again with the next write**, not in the background and not by a call of its own.
- **The hint file of the full file is written** also when the header of the next one fails. The full file is complete either way.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 250 tests, 4 more than in the entry below, in about 70 s. One more run without the race detector passes too, in about 42 s, with no test skipped. The four new tests ran 30 more times with the race detector.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- Six changes were each made to the finished code, one at a time, and the tests run; each failed a test and was taken out again: the next write not trying the header again; a second try writing behind what the first left; a failed header left in the file; no hint file when the header fails; `Verify` taking a part of a header for damage; and the other fix, removing the file and keeping the full one as the newest.
- By hand, with a throwaway program in `scratch/` that is gone and a limit of zero on the size of files in place of a full disk: with three records in a full data file, two puts fail with `file too large` on `000002.data`; with the limit lifted the next two puts succeed at once, where every one failed with `file exists` before; a store that was open for reading only all along has the five keys, `Verify` finds five good records in two files, and the store opens again with five keys.
- `TMPDIR` pointed into `scratch/`, and `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` into `bin/`. Both directories are removed again.

### Left for later

- **An `Open` of an empty directory that cannot write the header of the first data file** fails and leaves the empty file, which the next `Open` completes. From reading the code, not tried. An item in `FEATURES.md`, Stage 3.
- **A file that cannot even be created** at rollover, for want of room for its name, fails the write as before, and the next write tries again. Not tested: nothing here makes a create fail.
- Nothing is committed.

## 2026-12-08: sync modes, a sync once a second by default

A look through the code before 1.0 found that nothing synced a write: 20,000 puts and a batch made 20,003 write calls and no fsync, and a program could not ask for one short of `Close`, while `DESIGN.md` described a sync every second as the default. Asked for: the sync option as designed, a 1-second interval by default, with always and never. No change to the format on disk.

### Added

- **`Options.Sync`** (`sync.go`, `options.go`), a `SyncMode`: `SyncInterval`, which is the zero value and so the default, `SyncAlways` and `SyncNever`. Another value makes `Open` fail before it touches the directory.
- **`SyncInterval`: a sync of the newest data file once a second, in the background**, if a record was appended since the last sync began. `Open` starts a goroutine for it and `Close` ends it. A store that is not written to is not synced. A power loss costs at most about the last second of writes.
- **`SyncAlways`: a sync before `Put`, `Delete` and `Write` return**, one for each, so one for a whole batch.
- **`SyncNever`: no sync for a write.** As before this change.
- **In every mode** a data file is synced when it is full, before the next one is started, `Close` syncs, and `Merge` syncs before it drops anything. That was so before; they now go through one function (`syncNewestLocked`).
- **A sync that fails stops the store** (`sync.go`). `Put`, `Delete` and `Write` return its error from then on, a `Merge` that has anything to drop does, and `Close` returns it; `Get`, `Keys` and `Scan` still work; closing the store and opening it again is the way out. With `SyncAlways` the write whose sync failed returns the error and its record is taken out of the file again, so the store holds what it held. In the background the writes have already returned, and stay.
- **Tests** (`sync_test.go`, 14 tests). They see a sync through a function that the store calls before each one, which only tests set (`FailSyncs` in `export_test.go`), and make it fail through the same function.
  - The syncs counted in each mode: one after each write with `SyncAlways`, with the whole write in the file by then; none but at rollover and `Close` with `SyncNever`, the one at rollover before the next file is there; with `SyncInterval` one after a write, none without a write, none by the write itself, none after `Close`, for no options, zero options and `SyncInterval`.
  - A write during a background sync does not wait for it and gets a sync of its own. A write that needs the next data file does wait.
  - The background sync, every 0.2 ms, while the store puts, deletes, writes batches, starts data files and merges, with the race detector.
  - A sync that fails: with `SyncAlways` for `Put`, `Delete` and `Write`; in the background, also when only `Close` is left to report it; at rollover in each mode; in `Merge`. Each time the directory and the store are checked, that writes fail and reads work, and that the store opens again with what it should hold.
- **Each of these makes a test fail**, 22 changes made to the finished code one at a time and taken out again: no options meaning `SyncNever`; `SyncAlways` without its sync, or with it before the write; the record of a failed sync left in the file; a failed sync that does not stop the store; writes that do not look whether one failed; a write that does not say that there is something to sync, or a sync that does not say that it synced, or says so after the sync and not before; `Close` that leaves the goroutine running, does not sync, or does not return the failed sync; rollover without the lock, or without its sync; the background sync without the lock, going on after it failed, running with `SyncNever`, or syncing when nothing was written; `SyncInterval` syncing every write itself; `Merge` syncing past a failed sync; any number taken for a sync mode; an interval of two seconds. One of them passed every test at first, rollover without the lock: the race detector does not see it, because the two goroutines also meet at an atomic value, and the sync has to fall into a few nanoseconds to fail. It got `TestRolloverWaitsForABackgroundSync`.

### Decided

Not asked about; each is easy to change.

- **A failed sync stops the store, and is not tried again.** After a sync that failed, nothing says what is on disk of the writes since the one before, and the operating system may report the next sync as good without having written them. A store that went on could have a gap in the middle of a data file after a power loss, which `Open` refuses. This also changes the sync at rollover and the one in `Merge`: before, they returned the error and the call could be made again.
- **A failed background sync is reported by the next write and by `Close`.** There is nothing else to report it through: the writes that it was for have returned.
- **The interval is one second and cannot be set.** A variable holds it so that tests can shorten it.
- **No lock for a write.** The background sync and the caller share one mutex, held for a sync and while the next data file is started. An append takes it only when it starts the next file, so writes go on during a sync. A record that is appended while a sync runs counts as not synced.
- **No `Sync()`, no sync of the directory after a data file is created, no flag in the shell**: not asked for. The shell uses the default.
- **A store that is open for reading only** ignores `Options.Sync`, as it ignores `MaxFileSize`, once it has checked that it is a sync mode.

### Measured

By hand, with a throwaway program in `scratch/` that is gone, load 0.7 to 1.0. Keys and values of 16 bytes into one data file, three runs each, and six of `Put` with `SyncInterval` and with `SyncNever`:

| Mode | Written by | For each record |
|---|---|---|
| `SyncInterval` | `Put`, 200,000 | 1.9 to 2.1 µs |
| `SyncNever` | `Put`, 200,000 | 1.7 to 2.3 µs |
| `SyncAlways` | `Put`, 2,000 | 1.2 ms, about 820 a second |
| `SyncAlways` | `Write`, batches of 100 | 15 to 16 µs |
| `SyncInterval` | `Write`, batches of 100 | 0.65 to 0.78 µs |
| `SyncNever` | `Write`, batches of 100 | 0.69 to 0.84 µs |

`SyncInterval` and `SyncNever` do not differ: whichever ran first was the slower one. These runs take under half a second, so no background sync fell into them. A run of several seconds, with syncs between the writes, was not timed: at this rate it writes more than `scratch/` may hold.

The fsync calls, counted with `strace`, the program ending without `Close`:

| Mode | Writes | `write` calls | `fsync` calls |
|---|---|---|---|
| `SyncInterval` | 20,000 puts in five bursts over 4.0 s | 20,005 | 3 |
| `SyncAlways` | 2,000 puts | 2,002 | 2,000 |
| `SyncNever` | 20,000 puts | 20,002 | 0 |

### Changed

- `Close` returns the error of a sync before that of closing the file, where it returned that of the close first (`db.go`). A second `Close` still returns an error, now that of syncing a file that is closed.
- `rollover` is in two parts, so that the lock is not held while the hint file is written (`db.go`). `dataFile` lost `sync` and `close` and has `takeBack` (`datafile.go`).
- The existing tests now run with a background sync in every store they open, once a second. None needed a change.
- `DESIGN.md` (Durability, as built and with what is not done; Merge, Batches, Shell, Repository layout, Open), `FEATURES.md` (Stage 3: the sync mode, the report of a failed background sync and the background sync ticked, with the two tests on counting syncs, and new items; the item of Stage 7 ticked; Stage 0 and 1 where they named the sync modes as missing) and `README.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 246 tests, 14 more than at the end of the last round, in about 70 s. One more run without the race detector passes too, in about 42 s, with no test skipped.
- The tests of the sync modes were run 40 and then 20 more times with the race detector. All passed.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- By hand, with the shell from `bin/`: a `put`, then 1.3 s of nothing, then the shell killed. `strace` shows one fsync, from the background, and the next shell has the key.
- The fuzz tests were not run again beyond their saved inputs, and no benchmark was run.
- The first two commands of the session, a build and a test run made before the sync modes were asked for, wrote to `/tmp` and to `~/.cache/go-build`: `TMPDIR`, `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` were not set. `/tmp` was left clean, and the build cache, which that run had created, was removed. From then on `TMPDIR` pointed into `scratch/` and the other three into `bin/`. `scratch/` and `bin/` were not there at the start of the session and are removed again; `scratch/` never held more than 10 MB.

### Left for later

All are items in `FEATURES.md`, Stage 3.

- **`Sync()`.** With `SyncNever` a program still cannot ask for a sync short of `Close`.
- **The directory is not synced after a data file is created.** With `SyncAlways`, the records in a data file that was just started are synced, but that the file is still in the directory after a power loss is left to the filesystem.
- **A way back for a store that a failed sync stopped**, short of opening it again, and whether `Close` should try once more.
- **With `SyncAlways`, a record whose sync failed and that cannot be taken out of the file again** stays, and the next `Open` has it although the write returned an error. Not tested.
- **The fsync calls are not seen by a test**, only by hand. That needs the file interface.
- **The interval cannot be set, and the shell has no flag for the mode.**
- **Found in the look through the code and not changed:** when the write of the header of the next data file fails, as on a full disk, the empty file stays, and every later write that needs a new file fails with `file exists` until the store is opened again. Tried with a limit on the file size in place of a full disk.
- Nothing is committed.

## 2026-12-08: end of the round on batches, readers and checking

The round after the speed round. It began with batches and went on, one request at a time, to a store that is open for reading only next to a writer, a batch from the shell, and a check of every record. The five entries below this one are the changes; this entry closes the round and adds no code.

### State at the end of the round

- **Batches.** `Write` makes the puts and deletes of a `Batch` as one: all of them are in the store afterwards or none, also after a crash in the middle and after a write that fails. In the shell, `batch` starts one, `put` and `delete` are kept in it, and `write` makes them or `cancel` drops them.
- **Reading next to a writer.** `Options.ReadOnly`, and `-read-only` in the shell, open a store without the lock while another program has it open and writes. Such a store shows what the writer has written by the time of each read, a batch whole or not at all, and reads the files again after a merge. A directory that holds no store yet is an empty one to it; one that does not exist is an error.
- **Checking.** `Verify`, and `verify` in the shell, read every record of every data file and report the parts that are not good records, with the keys whose values are in them. `Open` does not find those in a data file that has a hint file.
- **A write that fails part-way** is taken out of the file again, or stops the store if that fails too. That was one of the three things missing from v1 at the end of the speed round. The other two are still missing: the sync modes, and one store for several goroutines.
- **The format on disk** has two more flags in the record header, for batches, and no new version: a store without batches has the files it had.
- Nothing from this round is committed.

### Decided

In the order in which they came up; the reasons are in the entries below and in `DESIGN.md`.

- **No new format version for batches**, which was asked about and agreed.
- **A reader shows the store as it is at each read**, not as it was when it was opened, and pays for it with a look before every read: a `Get` takes about 6 µs in a reader and about 1.5 µs in the writer.
- **A reader of a directory that does not exist fails.** Asked about and agreed: a path that was mistyped would otherwise read as an empty store for good.
- **A batch in the shell is several lines**, and one that is open when the input ends is not written.
- **`Verify` reports parts of files, not records**, since a damaged record does not always say where it ends, and it repairs nothing.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 232 tests, 70 more than at the end of the speed round, in about 65 s. One more run without the race detector passes too, in about 40 s, with no test skipped. Nothing failed, so nothing needed fixing.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- Over the round, 59 changes were made to the finished code one at a time to see that a test fails for each: 10 for batches, 16 for the reader, 4 for the reader of a directory without a store, 9 for the batch in the shell and 20 for `Verify`. Four of them passed every test at first, three in the reader and one in `Verify`, and each got a test.
- The fuzzers ran for 45 s and 20 s after the batches, and not again beyond their saved inputs, which `go test` runs. No benchmark was run in this round: every number in its entries is from a program that timed itself, by hand.
- By hand: two shells at once, one writing and one with `-read-only`, also with the reader started first on an empty directory; a batch in one shell watched from the other, and the writing shell killed with a batch open; `verify` on a store with a flipped byte.
- `scratch/` is empty again and `bin/` holds the shell that was built last. `scratch/` went over its 40 MB once, to about 43 MB for a few seconds, during the timing of `Verify`.

### Found

Things that came up during the round and are not dealt with. All are items in `FEATURES.md` now.

- **A data file that is removed while the store is closed is not noticed.** `Open` ignores the hint file that is left without it. The store opens without the keys of that file, and a key whose delete was in it is back with its old value. `Verify` finds nothing wrong. Tried by hand on a store of three files.
- **A damaged last record in the newest file is a write in progress to a reader.** It shows nothing that the writer writes behind it, without an error, and its `Verify` does not report it.
- **A reader that has to read the store again fails if the newest file has damage in its middle**, as a read-only `Open` of that store does.
- **A reader takes an older data file whose time changed for a merge.** Harmless, but it made a test pass or fail by how fast it ran, until the test kept the times.
- **The shell ends with status 0** after a `verify` that found damage and after an input that ended with a batch open.
- **Every read of a reader costs three system calls**, and there is no way to look less often.
- **`Keys` in a reader cannot report a look that failed.**
- **Two damaged records in a row that the store no longer reads** are one part to `Verify`.
- **A reader in another program is tested with a writer that is killed between two writes**, not in the middle of one, and no test kills a process that writes batches.
- **The tests that need `flock` or a second program are not built on Windows**, where a merge would probably fail while a reader has a file open. Only Linux was run.
- **Timing programs written by hand** do not work out what they will write, which is how `scratch/` went over its limit.
- **The prompts on a real terminal**, `batch> ` among them, were not looked at.

### Changed

- `FEATURES.md`: its first paragraph says what the store and the shell do now; Stage 2 lists `batch`, `verify` and `-read-only`; the items above are in Stages 2, 3, 5, 8 and 9; and the items on the library API, on a damaged current record, on a hint file that is whole and wrong, on the terminal test and on readers under `-race` say what this round changed for them.
- `DESIGN.md`, Verify: what a removed data file does to the store.

## 2026-12-08: `Verify` reads every record and says which ones are bad

A store with a flipped byte in a data file that is full opens without a word, since `Open` reads the hint file of such a file and not its records, and only the `Get` of that one key fails. `Verify`, and `verify` in the shell, read every record of every data file and report the parts that are not good records, with the keys whose values are in them.

### Added

- **`Verify`** (`verify.go`) returns a `Verification`: the number of data files, the number of good records, and a `Damage` for every part of a file that is not a good record, in file and offset order. A `Damage` has the path of the file, the offset and size of the part, what is wrong with it, and the keys whose values are in it, which are the keys that `Get` fails for. It checks what `Open` checks in a record that it scans: the checksum, the flags, no value in a delete.
- **Records that the store no longer reads are checked too**: values that were replaced, and the records of deletes. A part with only those has no keys.
- **A key whose record is good but not where the store has it** is reported with the place where the store looks. Every key of the index must have been seen as a good record at its place; those that were not and are in no damaged part are read one by one.
- **A data file whose header is damaged, or that is gone, with the store open** is one part with every key that the store reads from it.
- **In a store that is open for reading only**, `Verify` looks at what the writer has done first. If it finds damage and the files are not the ones it knows, it reads the store again and starts over, since a merge moves records. If the damage keeps the store from being read again, what was found stands.
- **Shell: `verify`** (`cmd/minikv/shell.go`) writes two lines for every bad part, where it is with what is wrong and which values are in it, with at most ten keys by name, and a line that sums up: `OK, 7 records in 2 data files, all good`, or `1 bad part, 1 value cannot be read; 6 records in 2 data files are good`. It is in the banners and in the answer to an unknown command, and works with `-read-only` and in a batch.

### Decided

- **Every record, not every key.** A damaged record that nothing reads loses nothing today, but `Open` fails on it once the hint file is gone, so it is worth knowing.
- **Parts, not records.** A record whose lengths may be damaged does not say where it ends. Its lengths are taken to be right when the index has a record of that key and size there, when the file ends where they say, or when a good record starts where they say. Otherwise the part runs to the next good record, found with the search that `Open` has for telling damage from a torn write, and no further than the next record that the index has. Two damaged records that follow each other and that the store no longer reads come out as one part.
- **Damage is not an error.** `Verify` returns an error for a store that is closed and for a file that cannot be read; what it finds is in the result. The shell ends with status 0 as after any command.
- **Nothing is repaired or changed**, and the hint files are not checked: `Open` checks those.
- **The newest file is read as far as the store has written it.** A write that failed and could not be removed is not read, for which a data file now notes where those bytes start (`stoppedAt` in `datafile.go`).
- **To a reader, a last record of the newest file that is not whole is still a write in progress**, so its `Verify` does not report it. The writer's does.

### Measured

By hand, with a throwaway program in `scratch/` that is gone, on a machine that was not idle (load 1.5): keys and values of 16 bytes, data files of 1 MiB, in the operating system's cache, five runs each in the writer and in a reader.

| Store | `Verify` | `Scan` of every value |
|---|---|---|
| 110,000 records, 100,000 keys, 5 files | 20 to 40 ms | 103 ms |
| 550,000 records, 500,000 keys, 24 files | 167 to 213 ms | 697 ms |

### Changed

- `index` has `len`, `each` and `offsetsIn` (`index.go`).
- `count` in `shell.go` gives a number with its word in the singular or plural, and `keyCount` uses it.
- The lists of commands in the banners and after an unknown command end in `verify` (`shell_test.go`, `batch_test.go`, `readonly_test.go`).
- `DESIGN.md` (new section Verify; Hint files, Shell, Repository layout), `FEATURES.md` (new Stage 9; the item in Stage 1 ticked) and `README.md`, with the output of both cases, updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 232 tests, 16 more than in the entry below, in about 65 s. One more run without the race detector passes too, in about 40 s, with no test skipped.
- The tests of `Verify` were run 20 more times, and those of the library 10 more times with the race detector. All passed. A first version of the test that flips every byte failed with the race detector and not without: the flips changed the time of the files, a reader took that for a merge, and whether it read the store again depended on how fast the test ran. The flips now leave the time as it was, as a disk that goes bad does, and a test of its own changes it.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- Twenty changes were each made to the finished code, one at a time, and the tests run; each failed at least one test and was taken out again. In `verify.go`: no check of the checksum, of the flags, of a delete with a value; a record's lengths not vouched for by the record behind it, by the index; a part not ended at the next record of the index, at the next good record; no keys for a part; no look for records that are not where the store has them; deletes counted as the record of their key; no second read in a reader after a merge; the error of that read returned in place of the damage; no look at the writer first; no check of the file header; a missing file an error; a size for a missing file; the bytes of a failed write read; a closed store not refused. In the shell: no line with the keys, and every key named. One of them, deletes counted as the record of their key, passed every test at first; `TestVerifyFindsADeleteWhereTheStoreHasAPut` was written for it.
- By hand, with the shell from `bin/` on a store in `scratch/` that is gone: seven records in two data files; one byte flipped in the value of `b` in the full file. The shell started, `get a` answered, `get b` failed, and `verify` named the 25 bytes at offset 20 and the key `b`, the same with `-read-only`. With a byte of a length flipped in the record of `c`, which was deleted later, it named that part too, without a key. With both bytes back it said that all is good. The output in `README.md` is from that run.
- The fuzz tests were not run again beyond their saved inputs, and no benchmark was run.
- `TMPDIR`, `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` pointed into the repository as before. `scratch/` is empty again. It went over its limit of 40 MB once, for a few seconds: the store of 500,000 keys for the timing was about 43 MB with its hint files, which was not worked out before the run. The build cache and the test directories under `bin/` are removed, and `bin/` holds the shell that was built last.

### Left for later

All are items in `FEATURES.md`, Stage 9.

- **A data file that is gone and held no value that the store reads is not missed.** Neither is one that was removed while the store was closed: `Open` ignores a hint file without its data file, the store opens without the keys of that file, and `Verify` finds nothing wrong. Seen while trying `verify` by hand; not changed.
- **The hint files are not checked**, and batches are not checked as batches.
- **No repair**, no way to stop early, and no way to verify one file.
- **Not tested:** a large store, files that are not in the cache, a damaged record with a damaged length whose value holds the bytes of a good record, and the 20 tries of a reader to their end.
- Nothing is committed.

## 2026-12-08: the shell has commands for a batch

The library has had `Batch` and `Write` since the first entry of this day, and the shell had no way to use them. It has now, so a batch can be tried by hand.

### Added

- **`batch`, `write` and `cancel`** (`cmd/minikv/shell.go`). After `batch`, every `put` and `delete` is kept in a batch and answered with `kept, 2 in the batch`, not `OK`. `write` hands them to the store with one `Write`, which makes all of them or none, and answers `OK, 2 written as one`. `cancel` drops them and says how many.
- **The prompt is `batch> `** from `batch` to `write` or `cancel`, and the banner and the answer to an unknown command name `batch`. In a batch that answer lists the commands of a batch.
- **A batch that is open when the input ends is not written**, and the shell says so: `batch dropped at the end of the input, 2 not written`.
- **`batch` is refused in a shell with `-read-only`**, with the line that `put` gets there.

### Decided

- **Several lines, not one.** The value of a `put` is the rest of its line, so more than one `put` on a line would need a sign between them that no value could then hold.
- **`get` and `keys` in a batch show the store**, which does not have the batch yet. The library has no reads from a batch, and the shell adds none.
- **The end of the input does not write the batch.** A script that was cut short must not be made in part. The exit status stays 0, as after any command that was answered with what went wrong.
- **A `write` that fails keeps the batch**, as `Write` leaves a `Batch` as it is, and says so: `write` tries again, `cancel` drops it.
- **`write` and `cancel` by those names**: `write` is what the library calls it. Without a batch they are answered with `no batch started: batch starts one`, and a `batch` in a batch with what ends the one that is open.
- **Whether a store takes writes is asked at `batch`**, by writing an empty batch, which changes nothing. So a read-only shell says no at once and not after the lines were typed.

### Changed

- The shell has a state now, the batch that is open, so `execute` is a method of a `shell` and no longer a function of the store (`shell.go`; three calls in `readonly_test.go`).
- The list of commands in the banner and after an unknown command ends in `batch` (`shell_test.go`).
- `DESIGN.md` (Shell, Batches, Repository layout, Open), `FEATURES.md` (Stage 7) and `README.md`, which has a session with a batch, updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 216 tests, 6 more than in the entry below, in about 65 s. One more run without the race detector passes too, in about 40 s, with no test skipped.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- The new tests are in `cmd/minikv/batch_test.go`: ten sessions, the prompt, a batch through the whole program, a `write` on a store that was closed, a read-only shell, and one that reads the data file: the records of a batch of three have the flags of one batch, a batch of one is a plain record, and nothing is in the file before `write`, after `cancel` or after an input that ends in a batch. A reader next to the shell sees the batch at once or not at all.
- Nine changes were each made to the shell, one at a time, and the tests run; each failed at least one test and was taken out again: a `put` in a batch made at once; a `delete` likewise; `write` that writes nothing; the batch dropped after a `write` that failed; `batch` not refused where the store takes no writes; `cancel` that keeps the batch; the batch written at the end of the input; a `batch` in a batch taken; the batch written twice.
- By hand, two shells from `bin/` on a store in `scratch/` that is gone, one that writes and one with `-read-only`. With a batch of two puts and a delete open in the first, the second showed the store as before and the data file had its 48 bytes; after `write` the file had 107 and the second showed all three changes. The first was then killed with `kill -9` with another batch open: a new shell found nothing of that batch.
- The session in `README.md` is what the built shell printed.
- The fuzz tests were not run again beyond their saved inputs, and no benchmark was run.
- `TMPDIR`, `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` pointed into the repository as before. `scratch/` is empty again, the build cache and the test directories under `bin/` are removed, and `bin/` holds the shell that was built last.

### Left for later

- **`get` and `keys` that see the batch that is open.** An item in `FEATURES.md`, Stage 7, with reads from a batch in the library.
- **A key or a value that is too long for a record** is only reported by `write`, which then fails every time, and `cancel` is the way out. The limit is 4 GiB, so no line was made that long.
- **The prompt on a real terminal** was not looked at: the tests set the flag that a terminal sets.
- Shell commands for a merge and a scan are still missing. Nothing is committed.

## 2026-12-08: a reader opens a directory that holds no store yet

A follow-up to the entry below, which listed this as a limit: a read-only `Open` of a directory without a data file failed. It now gives an empty store, which shows the store that a writer makes there later.

### Added

- **A directory without a data file is an empty store to a reader** (`loadReadOnly`, `noDataFile` in `readonly.go`). `Open` with `Options.ReadOnly` succeeds there, `Get` returns `ErrNotFound`, `Keys` and `Scan` find nothing, and the writes are refused as in any reader. The reader makes no file.
- **Each look then lists the directory** (`catchUp`). Once it holds a data file, the reader reads the store as a read-only `Open` would, and follows the writer from there like a reader that was opened later.
- **The shell with `-read-only`** starts on such a directory, with a banner that says 0 keys. The usage text and `README.md` say so.

### Decided

- **A directory that does not exist is still an error**, and the reader does not make it. A reader writes nothing, and a path that was mistyped would otherwise read as an empty store for good.
- **The directory is listed, not `000001.data` waited for.** A store that was merged can have any number as its lowest data file, and may be copied into the directory. A list costs more than one `Stat`, and is paid only while there is nothing to read.
- **A store whose data files are all removed behind a reader is an empty store to it again**, where the reader failed with an error before. It follows from the rule above: the reader shows what is in the files. A merge cannot look like that, since it never touches the writer's newest file.
- **Inside**, such a reader has a newest data file that is not open, because a store without a newest file is one from `New`.

### Changed

- `TestReadOnlyOpenNeedsAStore` is `TestReadOnlyOpenNeedsTheDirectory`, and `TestReadOnlyShellNeedsAStore` is `TestReadOnlyShellWithoutAStore` and `TestReadOnlyShellBadArguments`.
- `TestReadOnlyFollowsAWriteByteByByte` and `TestReadOnlyNextToAWriterInAnotherProgram` each have one more reader, opened before there is a data file.
- `DESIGN.md` (Reading next to a writer, Shell, Open), `FEATURES.md` (Stage 8) and `README.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 210 tests, 4 more than in the entry below, in about 65 s. One more run without the race detector passes too, in about 40 s, with no test skipped.
- The tests with a writer and a reader at work at the same time, the test with two programs and the new test of a reader before the store were run 20 more times, and 10 more times with the race detector. All passed.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- Four changes were each made to the finished code, one at a time, and the tests run; each failed at least one test and was taken out again: a directory without a data file an error as before; no look while there is no data file; a look for `000001.data` only; `Close` of a reader without a data file not told from one with.
- By hand, two shells from `bin/` on an empty directory in `scratch/` that is gone: one with `-read-only` started first, which answered `key not found: a` and left the directory empty; then one that writes, started next to it. The first showed the second one's two puts and then its delete, with both still running, and both ended with status 0. On a directory that does not exist the read-only shell ended with status 1 and did not make it.
- The fuzz tests were not run again beyond their saved inputs, and no benchmark was run.
- `TMPDIR`, `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` pointed into the repository as before. `scratch/` is empty again, the build cache and the test directories under `bin/` are removed, and `bin/` holds the shell that was built last.

### Left for later

- **A reader that waits for a directory that is not there yet.** An item in `FEATURES.md`, Stage 8.
- **The cost of a look while there is no store** was not measured.
- The other limits of the entry below stand. Nothing is committed.

## 2026-12-08: a store can be opened for reading only, next to a writer

The second change of the round. Until now a second shell or program on a directory that was open was refused by the lock, whatever it wanted to do. `Open` with `Options.ReadOnly`, and the shell with `-read-only`, now give a store that only reads, takes no lock, and can be open while another program writes. It shows what the writer has written by the time of each read.

### Added

- **`Options.ReadOnly`** (`options.go`, `readonly.go`, `db.go`). `minikv.Open(dir, &minikv.Options{ReadOnly: true})` takes no lock and changes nothing in the directory: no `LOCK` file, no hint file, no repair of the newest data file, no tidying up. The directory must hold a data file. Any number of such stores can be open, next to one writer or none.
- **`ErrReadOnly`** is what `Put`, `Delete`, `Write` and `Merge` fail with in such a store.
- **Every `Get`, `Keys` and `Scan` begins with a look** at what the writer has done since the last one (`catchUp` in `readonly.go`). The reader keeps the newest data file open and reads what was appended to it, then tries to open the file with the next number; if that is there, it reads the rest of the one before, which is complete, and goes on.
- **Only whole records and whole batches are shown.** A last record that is incomplete, and a batch without its end, at the end of the newest file are a write in progress: not shown, not an error, tried again at the next look. So a batch is all there or not at all to a reader too.
- **After a merge by the writer the reader reads the whole store again** (`reload`, `loadReadOnly`). It sees a merge by one `Stat` of the data file that had the lowest number, made after it has opened the next file, and tells files apart by their size and time as well as by what the system says identifies them. A read of all the files that a merge changes in the meantime is made again, up to 40 times over about three seconds.
- **A record that is not where the index has it** because a merge came between the look and the read makes the reader read the store again and look once more, up to 20 times (`lookup` in `readonly.go`). If the files are the ones it read, it is damage and the error that `Get` returns in any store.
- **A file that ends in half a record when the next file is there** is an error of every read: the writer starts a file only when the one before is complete.
- **Shell: `-read-only`** (`cmd/minikv/main.go`, `shell.go`), with a banner of its own. `put` and `delete` answer `error: minikv: the store is open for reading only`. It needs `-dir` and does not go with `-max-file-size`. The line that a second shell without it gets now names `-read-only`.

### Decided

- **A reader shows the store as it is at each read, not as it was when it was opened.** One that kept to the state it was opened on would be of little use in a shell that stays open, and its reads would start to fail at the writer's first merge, which replaces the files under it.
- **No lock for readers, and no word from the writer.** The writer does not know of its readers and does nothing for them; the files say all there is. The price is the look before every read and the read of the whole store after every merge.
- **The lowest data file tells of a merge.** A merge that changes anything replaces or removes every data file but the writer's newest, lowest number first, so one `Stat` is enough, and a look that finds nothing new is three system calls. An earlier version made about five, and a `Get` took about 9.5 µs.
- **A reader has an index of its own**, the size of the writer's, also when both are in one program.
- **One store is still for one goroutine**, a reader included. Each goroutine can open a reader of its own.
- **Nothing changes on disk**, and a store that is not opened for reading only does what it did.

### Measured

By hand, with throwaway programs in `scratch/` that are gone: 100,000 keys of 16 bytes with values of 16 bytes in data files of 1 MiB, in the operating system's cache, CPU idle.

| | |
|---|---|
| `Get` in the writer | 1.4 to 1.9 µs |
| `Get` in a reader | 5.6 to 6.2 µs |
| `Get` in a reader while the writer puts | 5.8 to 6.3 µs |
| Read-only `Open` | 32 to 40 ms |

The difference is the look. Its three system calls took 0.9, 1.3 and 1.7 µs each when timed alone. Reading the store again after a merge does the work of a read-only `Open` and was not timed on its own. No benchmark was added or run.

### Changed

- `replay` and `scanRecords` take the offset to start from, and read with a buffer no larger than what there is to read (`recover.go`).
- `Open` sends a store with `ReadOnly` its own way after it has checked the options, before it makes the directory or takes the lock; `Close` of a reader closes its files and nothing else (`db.go`).
- `runBatchesAgainstMap` can compare readers with the model after every write (`batch_test.go`).
- `DESIGN.md` (new section Reading next to a writer; Shape, Lock file, Repository layout, Shell, Open), `FEATURES.md` (new Stage 8; its first paragraph; the item on concurrent readers in Stage 1) and `README.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 206 tests, 25 more than after the batches, in about 65 s. One more run without the race detector passes too, in about 40 s, with no test skipped.
- The tests with a writer and a reader at work at the same time, in two goroutines or in two programs, and the model test with a reader were run 20 more times, and 10 more times with the race detector together with the test at every step of a merge. All passed.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds. The first run for Windows failed: a test in a file for every system used a helper of the tests that need `flock`. That check has a test of its own there now (`TestReadOnlyOpenLeavesTheLockAlone`).
- Sixteen changes were each made to the finished code, one at a time, and the tests run; each failed at least one test and was taken out again: no look at the lowest file; the rest of a file not read before the next; the file that was the newest not noted as complete; a file that is no longer the newest allowed to end in half a record; never going on to the next file; files compared by identity only; a file that got shorter not noticed; no check of the files after reading them all; no second look-up after a record was not found where it should be; the file header not waited for; `Get`, `Scan` and `Keys` without a look, one at a time; `Put`, `Merge` and `Write` allowed in a reader, one at a time. Three of them passed every test at first, and got tests: `TestReadOnlyWhenTheWriterStartsAFileBetweenTheLooks` now has a file below the one that is filled, `TestReadOnlyTellsAMergedFileFromTheOneThatWasThere` a second case, and `TestReadOnlyWhenAFileThatIsNoLongerTheNewestEndsInHalfARecord` is new.
- By hand, two shells from `bin/` on a store in `scratch/` that is gone: one that writes, kept open, and one with `-read-only` started while it ran. The second showed the first one's puts from before it was started and its puts, a delete and an overwrite from after, with both still running; its `put` was refused; a third shell without `-read-only` was refused with the line that names `-read-only`; both ended with status 0.
- The fuzz tests were not run again beyond their saved inputs, and no benchmark was run.
- `TMPDIR` pointed into `scratch/`, and `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` into `bin/`, from the first command on. `scratch/` is empty again and never held more than a few megabytes, the build cache and the test directories under `bin/` are removed, and `bin/` holds the shell that was built last.

### Left for later

All are items in `FEATURES.md`, Stage 8.

- **A damaged length at the end of the newest file** looks like a write in progress to a reader. It shows nothing that the writer writes behind it, and reports nothing, for as long as that file is the newest. `Open` for writing searches for a good record behind such a record.
- **A look for every read.** There is no way to look less often, and none to ask for a look.
- **`Keys` cannot report a look that failed**, and lists the keys of the last one that worked.
- **A scan shows the values of one moment only while no merge moves a record during it.**
- **A reader on a directory with no data file fails**; it does not wait for a writer.
- **Other systems.** Only ext4 on Linux was run. On Windows a merge would probably fail while a reader has a file open. The tests that need `flock` or a second program are not built there.
- **Not tested:** the 40 tries and the 20 tries to their end; a writer that is killed in the middle of a write with a reader open (the test kills it between two writes); two shells at once, other than by hand.
- **Not tested, and relied on:** that a merge touches the data file with the lowest number before any other. `Merge` numbers its files from 000001 and puts them in place lowest first, and the tests at every step of a merge would fail a reader that this let down, but no test changes that order to see.
- Nothing is committed.

## 2026-12-08: batches, `Write` makes several puts and deletes as one

The first change of the round after the speed round, which is about batches, checksums and several readers. A program can now hand the store a few puts and deletes together, and the store holds all of them afterwards or none: after a `Write` that returned an error, and after a crash in the middle of one, nothing of the batch is there.

### Added

- **`Batch` and `Write`** (`batch.go`). `var b minikv.Batch`, `b.Put(key, value)`, `b.Delete(key)`, then `db.Write(&b)`; `Len` and `Reset`. The puts and deletes are made in the order in which they were added. A batch keeps its own copies, belongs to no store, and is left as it is by `Write`.
- **On disk a batch is its records one after the other**, each an ordinary record with its own checksum, written with one write call into one data file. Two new flags in the record header mark them: bit 1 on every record of a batch, bit 2 on the last (`record.go`). A batch of one is the record of a `Put` or a `Delete`; an empty batch writes nothing.
- **`Open` cuts off a batch that is not whole** (`recover.go`, `datafile.go`). It holds the records of a batch back until it has read the last one. A batch at the end of the newest file whose last record is missing, incomplete or fails its checksum is cut off from its first record on. A batch without its end anywhere else, before a record that is not its own or at the end of an older file, makes `Open` fail and changes nothing.
- **A write that fails part-way is taken out of the file again**, for `Put` and `Delete` as well as `Write` (`datafile.go`, `db.go`): the file is truncated to the length it had. If that fails too, the store takes no more writes until it is opened again, starts no new data file, and still reads; the next `Open` cuts the left-over bytes off. This was the open item of Stage 1. Without it a failed `Write` could leave the first records of its batch in the file, and the next write would follow them.
- **Tests** (`batch_test.go`, 18 tests and an example).
  - A log of single records and batches cut at every byte length: the store opens with exactly the writes that are complete, and the file ends where the cut batch started (`TestTornBatch`). Damage in the last record of the last batch cuts the whole batch off, and damage in an earlier record of it makes `Open` fail.
  - The bytes of a batch against records written by hand; batches across files, with the hint files and without; a merge that keeps a part of a batch; a batch of 450 KB.
  - Writes that are made to fail after every number of their bytes, through a function that only tests set (`FailAppends` in `export_test.go`): the file and the store are as they were. And writes whose bytes cannot be removed: the store stops, and the next `Open` cuts them off.
  - A model test of batches against a map: in memory, across 112 data files with 109 reopens, and with merges.
- **Each of these makes a test fail:** putting the records of a batch into the index as they are read; cutting the file at the bad record and not at the start of its batch; copying the batch flags in a merge; keeping them in a hint file; not removing a failed write; not stopping the store when it cannot be removed; taking a batch without its end before a plain record, or at the end of an older file; taking the end of a batch on a record that is not in one; and not counting a record of a batch as a good record in the search behind a bad one.

### Decided

- **Flags on the records, no record of its own for a batch.** A marker record in front of a batch or behind it would be a record that no key points at, and the hint files, the scan and the sizes that `Merge` adds up would each have to know it. The flags cost no bytes, and `Get` reads a record of a batch like any other.
- **Two flags, not one that says "more follows".** With one, a batch without its end that is followed by an ordinary record reads as a whole batch. With two, `Open` sees it and fails.
- **No new format version.** A store without batches has the files it had, byte for byte. An earlier build that opens a store with a batch fails at the first record of the batch with its error for unknown flags. Whether that is enough is an item in `FEATURES.md`.
- **A batch stays in one data file**, and so can only be cut short at the end of the newest file. One that is larger than `MaxFileSize` has a file of its own, as a large record has.
- **Hint files do not change.** An entry does not say whether its record is one of a batch: a data file with a hint file takes no more records, and every batch in it is whole.
- **`Merge` writes plain records.** It may keep some records of a batch and not others, so a copy loses its batch flags and gets a new checksum.
- **`Put` and `Delete` on a closed store** now fail with the message that `Get` and `Merge` have, `the store is closed`, which wraps `os.ErrClosed` as the error did before.
- **No shell command, and no sync.** The shell waits, as for `Merge` and `Scan`. A batch is handed to the operating system as a record is, and there are no sync modes yet.

### Measured

By hand, with a throwaway program in `scratch/` that is gone: 200,000 keys of 16 bytes with values of 16 bytes into one data file, five runs of each, 97% or more of the CPU idle.

| Written by | For each record |
|---|---|
| `Put` | 1.1 to 1.7 µs |
| `Write`, batches of 2 | 0.85 to 1.1 µs |
| `Write`, batches of 10 | 0.57 to 0.83 µs |
| `Write`, batches of 100 | 0.40 to 0.61 µs |
| `Write`, batches of 1,000 | 0.34 to 0.61 µs |

What a batch saves is a write call for each record. Not profiled.

### Changed

- `scanRecords` returns where the records it reported end as well as where the good records end, and the scan for a hint file and for an older data file share the check of the two (`recover.go`, `datafile.go`, `hint.go`).
- The parser that the tests read data files with knows the batch flags, and fails on a file with a batch that has no end (`readRecords` in `datafile_test.go`). `wantRecords` compares them too.
- Tests that used flag `02` as a flag that the store does not know use `08`, and the end of a batch without the batch flag, `04`, is refused next to it (`recover_test.go`, `get_test.go`, `hintfile_test.go`). `FuzzOpen` has whole and cut batches among its saved inputs.
- `DESIGN.md` (new section Batches; Record, Index and reads, Hint files, Merge, Durability, Recovery, Repository layout, Testing, Open), `FEATURES.md` (new Stage 7; the two items on a failed write ticked in Stage 1; its first paragraph) and `README.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 181 tests, 19 more than at the end of the speed round, in about 60 s. One more run without the race detector passes too, in about 35 s where it took about 28 s before, with no test skipped.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- `FuzzOpen` ran for 45 s, 100,000 files, and `FuzzOpenHint` for 20 s, 4,000 hint files, with `-fuzzminimizetime 1s`. Neither found anything.
- The ten changes listed under Added were each made to the code, one at a time, and the tests run: every one failed at least one test, and each was taken out again.
- No benchmark was run. The numbers under Measured are from a program that timed itself.
- `TMPDIR` pointed into `scratch/`, and `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` into `bin/`, from the first command on. `scratch/` is empty again and never held more than 10 MB, the build cache and the test directories under `bin/` are removed, and `bin/` holds the shell that was built last.

### Left for later

All are items in `FEATURES.md`, Stage 7.

- **A power loss that keeps a later part of a write and not an earlier one.** `Open` takes a write that was cut short to be a start of what was written. If a later record of a batch is whole on disk and an earlier one is not, `Open` fails with its corruption error where it should cut the batch off. Nothing is lost, and cutting the file by hand at the offset in the error repairs it. Not seen, and nothing here can make it happen.
- **No process is killed while it writes batches.** The tests cut the file instead.
- **A sync for a batch**, with the sync modes.
- **A limit on the size of a batch**, reads from a batch before it is written, and shell commands.
- **`Write` alongside readers.** The store is still not safe for concurrent use.
- Nothing is committed.

## 2026-12-08: end of the speed round

A round about speed after the bug round, because the store felt slow with many keys. Puts, gets, the start of the shell and a merge were measured on stores of 100,000 to 200,000 small keys, and two things were changed, in the two entries below this one. This entry closes the round; it adds no code.

### State at the end of the round

- **`Put` and `Get` were not the problem.** Both take about 1.5 µs with 200,000 keys, and neither slows down as the store fills.
- **The start of the shell was.** A script that started a shell for each `get` paid about 180 ms each time on 200,000 keys. It is about 100 ms now: the shell no longer counts the keys for a banner that it does not show. What is left is `Open` filling the index.
- **A merge takes about 2 µs for each record it keeps**, 190 ms for 100,000 keys of which most were overwritten three times. A merge with nothing to drop took as long; it takes 3 ms now, because `Merge` sees from the index and the file sizes that there is nothing to drop and returns.
- Still missing from v1, as before: the sync modes, safety for concurrent use, and stopping after a write that fails part-way.
- Nothing from this round is committed.

### Decided

- **The index fill in `Open` waits.** It is the largest part of what is left of a start, and an open design item.
- **A merge is skipped only when there is nothing at all to drop**, and such a merge neither re-packs the files nor checks their records. See the entry below.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 162 tests, three more than at the end of the bug round, in about 52 s. One more run without the race detector passes too, in about 31 s, with no test skipped. Nothing failed, so nothing needed fixing.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- The fuzzers were not run beyond their saved inputs, which `go test` runs.
- Of the benchmarks only the two of `Merge` were run, with a third of their records. The others do not touch what changed.
- `scratch/` is empty again and never held more than 40 MB: 37.4 MB at the most, during the merge of 200,000 keys. `bin/` holds the shell that was built last.

### Found

Things that came up during the round and are not dealt with. All are items in `FEATURES.md` now.

- **A store that fits in one data file is never merged.** `Merge` leaves the newest file alone, and with the default limit of 64 MiB a small store is nothing but that file.
- **`Open` on 200,000 keys in one data file takes about 100 ms**, about 70 ms of it filling the map of the index, and the garbage collector runs six times.
- **A start on a terminal still counts the keys** by sorting and copying them, about 70 ms with 200,000 keys.
- **The shell writes every reply with its own write call.** 200,000 piped puts take about 0.75 s through the shell, and the puts alone 0.3 s in the library. How much of the difference those writes are was not measured.
- **One `Put` of a new key in a thousand takes over 120 µs**, probably while the map of the index grows. Not confirmed.
- **Gets from files that are not in the cache** take 0.3 to 0.4 ms each at first. Only measured on 9 MB, which is back in the cache after 10,000 gets.
- **A merge spends about 43% of its time on one read call for each record and about 30% on sorting the list of them.**
- **There is no benchmark of `Put` and none of the start of the shell**, and the merge benchmarks need 60 MB at their full size.
- **The Go tools write to the home folder** unless `GOCACHE` and `XDG_CONFIG_HOME` point into the repository as well as `TMPDIR` and `GOTMPDIR`.

### Changed

- `FEATURES.md`: the two changes ticked in Stages 2 and 4, with their tests; the items for the points under Found, in Stages 2, 3, 4 and 5; its first paragraph.

## 2026-12-08: speed round, a merge with nothing to drop does nothing

The second change of the round about speed. `Merge` was timed for the first time on a store with records to drop, and a second merge straight after the first took as long as the first, to copy every record and drop none. Now it returns at once.

### Measured

Before the change, with throwaway programs in `scratch/` that are gone. Keys of 16 bytes and values of 16 bytes, a file limit of 1 MiB, the files in the operating system's cache, 88% or more of the CPU idle at the start of every run. With the default limit of 64 MiB a store of this size is one data file and `Merge` does nothing.

| Store | Records kept, of those in the older files | One merge |
|---|---|---|
| 100,000 keys, 80% of them overwritten 3 times | 86,000 of 326,000 | 167 to 248 ms |
| 50,000 keys, 80% overwritten 8 times | 30,000 of 350,000 | 64 to 94 ms |
| 100,000 keys, nothing overwritten | 93,000 of 93,000 | 141 to 209 ms |
| 200,000 keys, 40% overwritten once | 200,000 of 280,000 | 347 to 456 ms |

- **About 2 µs for each record that is kept**, whatever is dropped.
- The first store went from 26.1 MB in 15 data files to 7.3 MB in 5, and `Open` from 104 to 187 ms to 35 to 43 ms. While the merge ran the directory held 32.8 MB at the most.
- **A second merge, with nothing to drop, took 142 to 193 ms** on the first store.
- Where a merge of the first store spends its CPU time, from a profile over 20 merges: about 43% reading the kept records, each with its own read call; about 30% listing them and sorting them by file and offset; about 9% writing the merged files and their hint files; about 9% pointing the index at the new records. The syncs are roughly 20 to 50 ms of the 190.
- 200,000 keys with most of them overwritten a few times were not measured: that store is about 53 MB before the merge, more than `scratch/` may hold.

After the change, on the first store, five runs: the first merge takes 163 to 205 ms as before, **the second 2.5 to 4.2 ms**, and one after the store is opened again 2.9 to 6.2 ms.

### Added

- **`Merge` does nothing when no older file holds a record to drop** (`merge.go`, `index.go`). It returns before the sync of the newest file, with nothing read or written.
- **How it knows, without reading a file.** A data file is its header and its records. The index has the size of every current record, so an older file holds only current records exactly when those sizes and the header add up to the size of the file. `Merge` goes over the index once and asks for the size of each older file.
- **When in doubt it merges.** A file whose size cannot be read counts as having something to drop, and so does a file that the index has records in and that is no longer in the directory. `Merge` then goes on and fails on that file as it did. The second case was missing at first; `TestMergeFailsWhenAnOlderFileIsGone` caught it.
- **Tests** (`merge_test.go`). `TestMergeWithNothingToDrop`: the directory is unchanged and `Merge` reports no step and no sync, in a store that was only put into, opened again with the same and with other limits, straight after a merge, and with new keys since; then one overwrite, and the next merge drops it. `TestMergeWithOneRecordToDrop`: six ways for one record to be out of date, each in the session that made it and after opening again, must all be merged.
- Each of these makes a test fail: never skipping, always skipping, and leaving out the check for a file that is gone.
- **`BenchmarkMergeNothingToDrop`** (`bench_test.go`), for what the check costs.

### Decided

- **Skipped only when there is nothing at all to drop.** One record that is out of date, or one tombstone, in any older file and every older file is rewritten as before. Skipping a merge that would gain little is still open.
- **A merge with nothing to drop does not re-pack.** Opened with another `MaxFileSize`, `Merge` used to refill the older files to the new limit even when it dropped nothing. Now they stay until there is something to drop, and so does a gap in the file numbers.
- **And it checks nothing.** A merge that copies a current record reads it and fails if it is damaged. A merge that is skipped reads no record, so it does not notice. `Get` still does.
- **The sizes are added up at each `Merge`**, not kept up to date by `Put` and `Delete`. It is one pass over the index, and nothing else in the store has to know about it.

### Changed

- **`BenchmarkMerge` puts one key again before each merge**, with the clock stopped. Its store had nothing to drop, so it would have measured the skip from now on.
- `TestMergeFailsOnADamagedRecordThatItKeeps` and `TestMergeReplacesLeftoverTemporaryFiles` ran on a store with nothing to drop and now run on one with a record that is out of date (`openStoreWithARecordToDrop`).
- `DESIGN.md` (Merge, Open), `FEATURES.md` (Stage 4) and `README.md` updated to match.
- The entry below said where the directories of `t.TempDir()` were; corrected.

### Checked

- `go test -count=1 -race ./...`: both packages pass, in about 50 s.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- `BenchmarkMerge` and `BenchmarkMergeNothingToDrop` ran with a third of their records, 8 MiB in place of 24, by a change to `benchOpenBytes` that was taken out again, so that the directory stayed under 40 MB. With 53,000 keys and 128-byte values a merge takes 103 to 112 ms and a skipped one 1.1 ms; with 2,000 keys and 4,096-byte values 42 to 43 ms and 0.08 ms. So `BenchmarkMerge` still merges. At their full size they were not run.
- Every key had its latest value after the merges that were timed, before and after the change.
- `scratch/` is empty again, the build cache and the test directories under `bin/` are removed, and `bin/` holds the shell that was built last.

### Left for later

- **The benchmarks at their full size.** They hold about 60 MB while a merge runs.
- **Skipping a merge that would drop little**, and whether a skipped merge should still re-pack. Items in `FEATURES.md`, Stage 4.
- **The two things a merge spends most of its time on**, a read call for each record and the sort. The first is an item in `FEATURES.md`, Stage 4, which now has a profile behind it.
- Nothing is committed.

## 2026-12-08: speed round, a start without a banner does not count the keys

The first change of a round about speed. A script that started a shell for each `get` on a store of 200,000 keys felt slow. Puts and gets were measured first and are not it; the start of the shell is. This entry takes the larger and simpler part of that away.

### Measured

All on a store of 200,000 keys of 16 bytes with values of 16 bytes, 9 MB in one data file, read from the operating system's cache. The machine is shared, so only runs that started with 85% or more of the CPU idle were kept. The programs that took the numbers were throwaway ones in `scratch/` and are gone.

- **`Put`:** 570,000 to 730,000 new keys a second, 1.4 to 1.8 µs each, and the same for overwrites. The last 10,000 puts are as fast as the first.
- **`Get`** of random keys: 620,000 to 710,000 a second, 1.4 to 1.6 µs each, the same with the keys spread over nine data files. With the files dropped from the cache the first 100 gets take 30 to 40 ms and the first 10,000 about 0.4 s.
- **A start of the shell on that store: about 180 ms**, median of 25 fresh processes, and a single `get` in a new shell the same.
  - `Open`, about 100 ms: about 70 ms putting the keys into the map of the index, more than half of that the map growing; about 18 ms reading the file; about 6 ms of checksums.
  - `len(db.Keys())` for the banner, about 70 ms: about 55 ms sorting the keys and about 10 ms copying them. It ran in every start, and the banner was thrown away when the input was not a terminal.
  - Starting and ending the process, the lock and `Close`: under 3 ms.
  - The garbage collector runs six times in a start and takes about a fifth of the CPU time.
- The split inside `Open` and `Keys` is from a CPU profile over 40 starts; the rest is timed directly. The numbers move a lot from run to run: `Open` 60 to 150 ms, the count 60 to 110 ms.
- **After the change** a `get` in a new shell with piped input takes 98 ms where it took 184 ms: medians of 30 runs each, the two programs taking turns, ranges 73 to 128 ms and 141 to 218 ms.

### Changed

- **The shell counts the keys only when it shows the banner** (`cmd/minikv/main.go`). With piped input there is no banner, so `Keys` is not called at the start. What the shell prints is the same in both cases.
- The count goes through a variable, `countKeys`, so that a test can see whether it was asked for.
- `DESIGN.md` (Shell) and `FEATURES.md` (Stage 2) updated to match.

### Added

- `TestKeysAreCountedOnlyForTheBanner` (`cmd/minikv/main_test.go`): no count in three runs without a banner, with and without `-dir`, and one count in a run with a banner, which shows the right number. It fails when the count is taken before the banner is decided on.

### Checked

- `go test -count=1 -race ./...`: both packages pass, in about 50 s.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- The banner was not looked at on a real terminal; `TestBannerSaysWhereTheStoreIs` and the new test run the program as if it were on one.
- `TMPDIR` pointed into `scratch/`, and `GOTMPDIR`, `GOCACHE` and `XDG_CONFIG_HOME` into `bin/`, so that neither the tests nor the Go tools wrote to `/tmp` or the home folder. The directories of `t.TempDir()` were under `bin/` too: with `GOTMPDIR` set, this Go puts them there and not where `TMPDIR` points. The build cache does not fit in `scratch/`: it is 39 MB for the shell alone. All of it is removed again; `scratch/` is empty and `bin/` holds the shell that was built last.

### Left for later

- **A start on a terminal still counts the keys through `Keys`**, about 70 ms with 200,000 keys. A count that does not sort and copy them needs something new in the library. An item in `FEATURES.md`, Stage 2.
- **The 100 ms of `Open`**, most of it filling the map of the index. That is the item about building the index faster in `FEATURES.md`, Stage 5, which this measurement agrees with. Filling a map of 200,000 keys by itself took about 88 ms when the map grew as it went and about 37 ms when it was made with room for them; that was not tried inside minikv.
- **There is still no benchmark of `Put` in `bench_test.go`**, and none of the start of the shell.
- Nothing is committed.

## 2026-12-08: end of the bug round

A round of bugs after the scans, with no new features. Five reports were looked at, each reproduced before anything was changed. Two were bugs and are fixed, in the two entries below this one. This entry closes the round; it adds no code.

### State at the end of the round

- **A store can be open only once at a time.** `Open` holds the operating system's lock on the file `LOCK` in the directory until `Close`. A second `Open` fails with `ErrLocked`, and a second shell says that the store is already open and ends with status 1. Before, two shells on one directory gave checksum errors from `get`, and one that started while the other wrote could cut records off that had been acknowledged.
- **A damaged length in the middle of the newest data file makes `Open` fail** with a corruption error that names both offsets, and the file is left alone. Before, `Open` took the record for a torn write and cut the file there without a word, with every record after it.
- Not changed, because they were not bugs: a key that was back after a delete and Ctrl-C had been put again from a second shell; and a directory that does not shrink is what a store without a merge does, since nothing calls `Merge` and the shell has no command for it.
- Still missing from v1, as before: the sync modes, safety for concurrent use, and stopping after a write that fails part-way. The directory lock is no longer on that list.
- Nothing from this round is committed.

### Decided

- **The merge command of the shell waits for a round of features.**
- **No change to the file format in a round of bugs.** The checksum over the record header stays an open item, for what the search for a good record does not catch.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 159 tests, in about 50 s. One more run without the race detector passes too, in about 31 s, with no test skipped. Nothing failed, so nothing needed fixing.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean, and `cmd/minikv` builds.
- The fuzzers were not run beyond their saved inputs, which `go test` runs.
- No benchmark was run. `Open` does more only when the newest file does not end with a whole record.
- `scratch/` is empty again. `bin/` holds the shell that was built last.

### Found

Things that came up during the round and are not dealt with. All are items in `FEATURES.md` now.

- **The lock needs `flock`.** Where there is none, as on Windows, nothing is locked. It was only run on a local filesystem on Linux, not on a network filesystem.
- **Removing `LOCK` while a store is open** lets a second program in.
- **What the search for a good record leaves:** a damaged length in the last record, one with only damaged records behind it, and one with megabytes of mostly zeros behind it in a file that does not end with a good record. And a torn write that holds a whole good record makes `Open` fail where it should cut.
- **The limit of that search**, 4 GiB of checksummed bytes, was picked and not tuned. `Open` takes up to 3.4 s when 30 MiB of mostly zeros follow the bad record.
- **A second `Close` returns an error**, that of closing a file that is closed. It does not touch the lock of a store that was opened since.
- **A line that is entered in the same instant as Ctrl-C is thrown away by the terminal** before the shell reads it, and no `OK` is printed. With 1 ms between the two it did not happen.
- **The first test runs of the round used `/tmp`** for their directories and removed them: `TMPDIR` and `GOTMPDIR` were not set. The later runs had both in `scratch/`.
- **`DESIGN.md` still has the shell rely on a sync interval**, in the last line of Shell. There is none yet.

### Changed

- `FEATURES.md`: the directory lock and the damaged length ticked in Stage 1, the second shell in Stage 2, with their tests; the items for the points under Found, in Stages 0, 1, 3 and 4; its first paragraph.

## 2026-12-08: bug round, a damaged length is not a torn write

Later the same day as the entry below, and the same round of bugs. `Open` no longer cuts a data file at a record whose length is damaged while good records follow it.

### Found

- **Bytes written over a length in the middle of the data file made the next start cut the file there, with no error.** Reported after a few bytes were overwritten with `dd` in a store of one data file. Reproduced with 20 keys in a file of 647 bytes and three `ff` bytes over the lengths of record 8: the shell started with exit status 0 and no message, listed 7 keys, and the file was 222 bytes, the offset of record 8. The 13 records after it were gone from the file.
- Three bytes written at every offset before the last record, in three patterns: with `ff ff ff` 178 of 606 places were cut without an error, with `abc` 173 of 606, with zeros none of 568. Every cut came from an overwrite that touched a key length or a value length. The others were reported as corruption, as they should be.
- The cause was known and written down under Recovery in `DESIGN.md`: a damaged length that takes the record past the end of the file looks like a write that a crash cut short, and the checksum cannot help, since the record's end is not in the file.

### Added

- **`Open` looks for a good record behind a bad last one before it cuts** (`recover.go`, `datafile.go`). When the newest file does not end with a whole record, `Open` tries every offset after the start of the bad record as the start of a record that is whole, has a good checksum and has flags this version knows. If it finds one, it fails with `corrupt record at offset 222: it is incomplete or fails its checksum, and it is not a write that a crash cut short, because a good record follows it at offset 253` and leaves the file alone. If it finds none, the bad record is a torn write and is cut off as before.
- **A limit on that search, and a second search behind it.** After 4 GiB of checksummed bytes the search stops and `Open` only looks for a good record that ends where the file ends, which is quick in any data and is what the last record is when the damage is in one place.
- **Tests** (`recover_test.go`). A bit flipped in any byte before the last record now has to fail in the high bytes of the lengths too, which `TestOpenFailsOnCorruptRecord` used to skip. Three bytes written over every place before the last record, in four patterns. A good record 150 KB behind the damaged one and one that is 150 KB itself, and the same two records cut short at three lengths. A good record at 14 distances around the ends of the 64 KB that `Open` reads at a time, with and without bytes behind it. The limit of the search, set low: the damage is still found, by the record that ends the file, and a torn write is still cut off. And 2,000 random rounds of one to three overwrites and a cut now and then, in which `Open` must never remove a record that is whole and as it was written.
- Each of these makes a test fail: taking the search out, taking out the second search, letting the second search accept a record that does not end the file, and moving on by a whole window instead of leaving the last 12 bytes for the next one.

### Decided

- **No format change.** A checksum over the record header would be exact, and stays an open item.
- **At the limit `Open` does not fail, it goes on to cut.** The first version failed at the limit and said it could not tell. But the limit is reached by values that are mostly zeros, such as a few hundred KB of small four-byte numbers, and a crash in the middle of writing one would then have left a store that does not open until the file is cut by hand. With the second search that is not needed: what is still cut by mistake takes megabytes of such bytes behind the damaged length and a file that does not end with a good record either.
- **A torn write that holds a whole good record among its bytes makes `Open` fail.** That takes a value with the bytes of a minikv record in it. Failing is the safe side: the file is left alone, and the error names the offset to cut it at.
- **The limit is 4 GiB**, picked for a second or two and not tuned.

### Changed

- `scanRecords` and `Open` say in their comments what a bad last record can be.
- `DESIGN.md` (Recovery, Open) and `FEATURES.md` (Stage 1) updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 159 tests, in about 50 s. Without the race detector they pass in about 30 s.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean.
- The overwrites from Found again, through the shell: all 1,780 starts fail with one line on stderr and leave the file as it was. None is cut.
- How long `Open` takes with 30 MiB behind the bad record, as a torn write and as damage with two good records at the end: random bytes and text under 0.1 s, zeros 0.8 to 0.9 s, small four-byte numbers 2.5 to 3.4 s, four-byte numbers around 500,000 2.0 s. Every torn write was cut off and every damaged file refused.
- The fuzzers were not run beyond their saved inputs, which `go test` runs; `FuzzOpen` got one more, a damaged length with a good record behind it.

### Left for later

- What the search does not catch, and the torn write it takes for damage: both under Recovery in `DESIGN.md`, and an item in `FEATURES.md`.
- A torn-write test that cuts a record larger than 64 KB at every byte length.

## 2026-12-08: bug round, the directory lock

A round of bugs, no new features. Three reports were looked at, and one of them led to a change: a store can now be open only once at a time.

### Found

- **Two shells on one directory damaged the store.** Reported as checksum errors from `get` after puts from two shells. Reproduced: with both shells open, `get` failed for nearly every key in both, with `corrupt record at offset ...: its checksum is ..., but its bytes give ...`. Each shell keeps its own count of where the data file ends and notes its records at offsets where the other's records are. The file itself stayed a good log: with both shells closed, the next start read every key, in 19 runs with the default file size and with limits of 1,000, 300 and 100 bytes.
- **Puts that had printed `OK` could be lost for good.** One shell put 3,000-byte values as fast as it could while another was started over and over on the same directory. After everything was closed, 291 of about 18,000 keys that had got an `OK` were not found, in runs of consecutive keys. A shell that starts while the other is in the middle of a write can see a part of that record at the end of the file, take it for a torn write, and cut the file there, with everything the other shell wrote since the scan began. `strace` showed the `ftruncate`. It did not happen with 50-byte values, and not at the speed of someone typing.
- **With a small file size one of two shells got stuck**: once the other had started the next data file, every put that needed a new file failed with `file exists`.
- **Not a bug: a deleted key that was back after Ctrl-C.** Not reproduced in 1,000 random runs of put and delete sessions ended by Ctrl-C, a kill or the end of input, nor on a terminal. It was a put from a second shell on the same directory.
- **Not a bug: the directory does not shrink.** 3,000 puts of one key with `-max-file-size 1000` and a delete leave 114 data files and 113 hint files, about 920 KB, and they stay. Nothing calls `Merge`, and the shell has no command for it; both were known. `Merge` called by a program on a copy of that directory left one file of 802 bytes. Left for a round of features.

### Added

- **A lock on the directory** (`lock.go`, `lock_flock.go`, `lock_other.go`, `db.go`). `Open` takes the operating system's exclusive `flock` on the file `LOCK` in the directory, which it creates, and `Close` gives it up. While it is held, another `Open` of the directory fails at once with an error that is the new `ErrLocked`, in another program or the same one, before it reads or changes anything in the directory.
- **The shell refuses to start** on a directory that is open (`cmd/minikv/main.go`): `minikv: the store in data is already open in another shell or program. Leave that one first: a store can be open only once at a time.`, and exit status 1.
- **Tests** (`lock_test.go`, `cmd/minikv/lock_test.go`). A second `Open` is refused by the directory's path, by the path with `/.` and through a symbolic link, leaves the directory as it was, a left-over temporary file included, and does not disturb the store that is open; it succeeds after `Close`. An `Open` that fails on a damaged data file does not keep the lock. A second program is refused, and gets in once the first was killed or has exited without `Close`; for this the test binary runs itself as the other program. A run of the shell on a directory that is open is refused.
- Taking a shared lock instead of an exclusive one makes three of these tests fail: the two that open a second time, and the one of the shell.

### Decided

- **A lock file, not a lock on the directory itself**: `flock` on a directory cannot be taken on every filesystem.
- **The lock file is never removed.** Removing it at `Close` would let two programs each hold a lock, one on the file that was removed and one on its successor.
- **The lock is the operating system's, not a file with a process number in it**, so nothing is left to clean up after Ctrl-C or a crash.
- **`Open` does not wait for the lock.** It fails at once.
- **Where there is no `flock`**, as on Windows, nothing is locked and `Open` works as before.

### Changed

- `Open` is split: it takes the lock and calls `openLocked`, which is what `Open` was.
- Every store directory now holds the file `LOCK`. The helpers that list a directory in the tests leave it out (`dirNames` in `rollover_test.go`, `dataFiles` in `cmd/minikv/main_test.go`), and `TestOpenCreatesDataFileWithHeader` expects it, empty.
- `DESIGN.md` (Lock file, Shell, Repository layout), `FEATURES.md` (Stages 0, 1 and 2) and `README.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 154 tests, in about 42 s. Without the race detector they pass in about 27 s.
- `go vet ./...`, also for macOS and Windows, and `gofmt -l` are clean.
- By hand, on a pseudo-terminal: a second shell on a directory that is open prints the line above and ends with status 1; the first carries on; after Ctrl-C in the first, the next shell starts and has every key.
- The run that lost puts, again: 12,000 puts with an `OK`, all there afterwards; 113 starts of a second shell during them, all refused.
- The first test runs of this session did not set `TMPDIR` and `GOTMPDIR` and so used `/tmp` for their directories, which they removed. The later ones had both in `scratch/`.

### Left for later

- The lock on a system without `flock`, and on a network filesystem. Both are items in `FEATURES.md`.
- A `merge` command in the shell, or a merge that starts by itself.

## 2026-12-08: end of the day, after scans

The store got range scans, in the two steps recorded below this entry: the index keeps its keys in order, and `Scan` goes through the keys between two bounds with their values. This entry closes the session; it adds no code.

### State at the end of the day

- The index keeps a sorted slice of its keys beside the map, made the first time the keys are asked for in order. Keys that come or go after that wait in a pending list, which the next listing or scan merges in. `Open`, `Get` and `Put` cost what they did.
- `Keys` reads from that slice instead of sorting on every call: 15 to 18 ms for 160,000 keys where it took 67 to 71 ms.
- `Scan(start, end, visit)` calls `visit` for every key from `start` up to but not including `end`, in byte order, with its value. It works in a store from `Open` and in one from `New`, forward only and without a limit. Each key costs one read, 1.0 to 4.3 µs with the files in the operating system's cache.
- Not built from Stage 6: a limit, a scan backwards, a scan by prefix, and the shell command.
- Still missing from v1, as before: the directory lock, the sync modes, safety for concurrent use, and stopping after a write that fails part-way.
- Nothing from this session is committed.

### Decided

- **The callback and the bounds of `Scan` are settled**: confirmed after the entry below, which still calls them not settled. Start included, end left out, an empty or nil bound is no bound, and `visit` returns false to stop.
- **What a scan sees of writes stays as built and is not settled**: the keys the store held when the scan started, each with the value stored when the scan comes to it. That is tested for writes from inside `visit`; there are no others until the store is safe for concurrent use.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 149 tests, in about 42 s. One more run without the race detector passes too, in about 27 s. Nothing failed, so nothing needed fixing.
- `go vet ./...` (also for macOS) and `gofmt -l .` are clean, and `cmd/minikv` builds.
- The fuzzers were not run beyond their saved inputs, which `go test` runs. `Open` changed only in what the index does with a key.
- `BenchmarkScan`, `BenchmarkGet` and the index benchmarks ran earlier today; the others were not run.
- `scratch/` and `bin/` are gone again.

### Found

Things that came up during the session and are not dealt with. All are items in `FEATURES.md` now.

- **The sorted slice does not always share a key's bytes with the map.** A key that is put again after the slice was made is kept twice, because Go's map takes the string of the newest put as its key.
- **`Keys` and `Scan` change the store**: they bring the sorted keys up to date, and `Scan` opens file handles as `Get` does. Both need care when the store is made safe for concurrent use.
- **What is left of `Keys` is copying every key** for the caller, one allocation each.
- **The merge of new keys is a pass over the whole slice**, 2 to 3 ms for one new key into 160,000. Nothing larger was measured. A skip list is the way out if it matters.
- **The limit of the pending list**, 1,024 keys more than the slice holds, was picked and not measured.
- **A scan reads once for each key.** It was only measured from the cache and on a store whose keys were put in key order, which is its best case.
- **A store from `New`** sorts on every `Keys` and every `Scan`.
- **`go test` writes outside the repository unless `TMPDIR` and `GOTMPDIR` point into `scratch/`.** The first test runs of this session went without them and used `/tmp` for their directories, which they removed. `/tmp` also holds two test directories and a build directory from 2026-12-07, 23:22 to 23:23 UTC, which a run before this session's first left behind; they were not touched.
- **`DESIGN.md` still describes the plan in four places**: its first line, compaction and hint files under "Not in v1", the crash in the middle of a merge under Open, and `lock.go` in the repository layout.
- **A test that passed for the wrong reason.** Without the check for a closed store inside the loop of `Scan`, a scan went on reading from the older files after `visit` had closed the store. The test closed the store where the next key was in the newest file, whose read fails by itself. It now closes at both places.

### Changed

- `FEATURES.md`: the scan API ticked in Stage 6; the items for the points under Found, in Stages 0, 1, 3 and 6.
- `DESIGN.md` (Range scans, Open): the callback and the bounds are settled.

## 2026-12-08: `Scan`

Later the same day as the entry below. The store can now give back the keys between two bounds in order, with their values. Forward only, and without a limit.

### Added

- **`Scan(start, end []byte, visit func(key, value []byte) bool) error`** (`db.go`). It calls `visit` for every key from `start` up to but not including `end`, in byte order, with the value stored under it, and stops early when `visit` returns false. It works in a store from `Open` and in one from `New`.
- **The index gives the keys between two bounds** (`index.go`): two binary searches in its sorted slice.
- **Tests** (`scan_test.go`, `db_test.go`). The model test now scans between two random bounds in a tenth of its steps and scans the whole store after every reopen and merge, on a store in memory, on disk, across files and with merges. 24 pairs of bounds over eight keys, among them the empty key, `a` beside `a\x00`, and `\xff`, on both kinds of store, as written, reopened, merged, and merged and reopened. An empty store. Stopping at each key. The slices that `visit` gets can be changed, grown and kept. A `visit` that deletes the key it is at and keys to come, puts keys before, between and after, replaces a value, deletes a key and puts it back, lists the keys, scans, and merges. A flipped byte at every position of each of three records ends the scan with an error that names the file and the offset, after the keys before it; scans that stop short of the record or start after it are not affected. A data file that is gone. A closed store, and a store that `visit` closes, with the next key in an older file and in the newest. 300 one-record files, more than may stay open.
- Each of these makes a test fail: taking the end key in, leaving the start key out, ignoring either bound, leaving out either check for a closed store, not skipping a key that was deleted, ignoring what `visit` returns, going on after a record that cannot be read, taking the keys as they are at each step instead of as they were at the start, and in a store from `New` also not sorting and not copying the value.
- **`BenchmarkScan`** (`bench_test.go`): every key of the benchmark store, and 100 keys from a key picked at random.

### Decided

Made while building, since only the bounds, the direction and the missing limit were given. `DESIGN.md` has them under Range scans as not settled.

- **A callback, not an iterator.** The error that `Scan` returns is then the store's own, and nothing has to be closed.
- **The start key is included and the end key is not.** An empty or nil bound is no bound on that side. A start that is not below the end visits nothing.
- **A scan goes through the keys that the store held when it started, and gives each the value that is stored when it comes to the key.** A key that `visit` puts is not visited; one that it deletes ahead of the scan is left out. This covers writes from inside `visit` only: the store is not safe for concurrent use.
- **A record that cannot be read or is damaged ends the scan** with the error `Get` would give. It is not skipped.
- **`visit` gets copies**, as `Get` and `Keys` return copies.
- **A closed store** fails with an error that wraps `os.ErrClosed`, as `Get` does, also for bounds with nothing between them.

### Measured

`BenchmarkScan` on the benchmark store: 24 MiB of records whose keys were put in key order, read from the operating system's cache. Three runs of one second each, with 73% to 82% of the CPU idle. `BenchmarkGet` of random keys ran alongside for comparison.

| Values | Scan of every key | Each key | Each key, scan of 100 | `Get` of a random key |
|---|---|---|---|---|
| 128 bytes | 163 to 174 ms | 1.0 to 1.1 µs | 1.0 to 1.1 µs | 1.5 to 1.7 µs |
| 1,024 bytes | 47 to 54 ms | 1.9 to 2.3 µs | 1.9 to 2.2 µs | 3.8 to 4.5 µs |
| 4,096 bytes | 21 to 26 ms | 3.5 to 4.3 µs | 4.0 to 4.2 µs | 4.1 to 5.8 µs |

- A scan costs the same for each key whether it visits 100 or all of them, so finding the start does not show.
- Each key costs between half of a `Get` and all of it. The scan reads the records in the order in which they are in the files, which this store makes the best case. Not profiled.
- Two allocations for each key: the copy of the key and the record.

To repeat it, as in the entry below, with `-test.bench 'Scan|Get'`.

### Changed

- `db_test.go`: the model test takes the bounds of its scans from a random source of their own, so the puts and deletes it makes are the ones it made before.
- `FEATURES.md` (the summary and Stage 6), `DESIGN.md` (Range scans, Index and reads, Open) and `README.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 149 tests, in about 41 s. `go vet ./...` (also for macOS) and `gofmt -l .` are clean, and `cmd/minikv` builds.
- The fuzzers were not run beyond their saved inputs.
- `scratch/` and `bin/` are empty again.
- Nothing from today is committed.

### Left for later

- **A limit, a scan backwards and a scan by prefix.** A scan from `b` to `c` already visits the keys that begin with `b`.
- **A shell command.**
- **One read for each key.** A scan of many small values could read a stretch of a file at once.
- **Not measured**: a scan with the files read from the disk, and a scan of keys that were put in another order than key order, where the reads jump between the files.
- **A scan alongside writes from another goroutine**, which waits for the store to be safe for concurrent use.

## 2026-12-08: the index keeps its keys in order

The first step of Stage 6. The index now keeps its keys in byte order once they have been asked for, and `Keys` uses that instead of sorting every key on every call. There is no scan yet. The entry of 2026-12-07 below this one says the merge work is not committed; it has been committed since.

### Added

- **A sorted slice of the keys in the index, with a pending list** (`index.go`). The slice is made the first time the keys are asked for in order, by sorting the keys of the map. After that, a put of a new key or a delete adds the key to an unsorted list, and the next listing sorts that list and merges it into the slice in one pass. An overwrite, a delete of a key that is not there and the new locations from `Merge` add nothing to the list.
- **`Keys` reads the keys from that slice** in a store from `Open`. It still returns copies.
- **Tests** (`index_test.go`). Random puts, removes and location updates against a map, with the keys listed after nearly every change, after a few, after hundreds and only at the end, with keys that are prefixes of each other and the empty key. A look inside the index: nothing is sorted or waiting before the first listing; a second listing, an overwrite and a remove of a missing key keep the very same slice; new and removed keys wait until the next listing; the merge leaves the slice of the listing before as it was. A key that was put once is one string in the map and in the slice. One key put and removed 100,000 times, and 50,000 new keys, never leave more waiting than the limit. Changing what `keys` returned changes nothing. The model tests on a store from `Open`, which list the keys in a tenth of their steps between puts, deletes, reopens and merges, pass as they are.
- Each of these makes a test fail: sorting again on every listing, not noting a put or a remove, leaving the old entry of a key in the slice, putting a removed key back, not dropping repeats from the pending list, not emptying it, merging into the old slice, and taking out the limit.
- **Benchmarks** of the index alone (`index_test.go`): `BenchmarkIndexFill`, `BenchmarkIndexOverwrite`, `BenchmarkIndexKeys` and `BenchmarkIndexPutThenKeys`.

### Decided

- **The map stays and the slice is beside it**, rather than an ordered structure in place of the map. `Get`, `Put` and `Open` are as they were. Written down in `DESIGN.md` under Range scans, with the reasons against inserting into the slice at each put and against sorting again when a key is added.
- **A skip list is the way out** if the merge after new keys turns out to cost too much in a large store.
- **The pending list holds keys, not what happened to them.** At the merge the map says whether each of them is in the store.
- **The merge makes a new slice** and does not touch the old one, so a scan can later keep walking the keys it started with.
- **The pending list is bounded**: when it is 1,024 keys longer than the slice, both are dropped and the next listing sorts from the map again. Without that, a store that puts and deletes the same key and never lists its keys again would grow the list without end.

### Measured

The index alone, 160,000 keys of 16 bytes, three runs of one second each before and after the change. The machine was busy, with about half of the CPU idle, which is below the 80% that the other entries waited for, so these are rough.

| | Before | Now |
|---|---|---|
| Filling an empty index, as `Open` does | 64 to 65 ms | 64 to 69 ms |
| Putting a key that the index holds | 531 to 573 ns | 496 to 542 ns |
| Listing the keys, nothing changed | 67 to 71 ms | 15 to 18 ms |
| One new key, then listing the keys | 62 to 69 ms | 17 to 21 ms |

- What is left of a listing is copying every key for the caller: 160,001 allocations, as before.
- The merge of one new key into 160,000 is the difference between the last two rows, 2 to 3 ms, which includes allocating the new slice of 2.5 MB.

To repeat it:

    mkdir -p scratch/tmp bin
    export TMPDIR=$PWD/scratch/tmp GOTMPDIR=$PWD/scratch/tmp
    go test -c -o bin/minikv.test .
    ./bin/minikv.test -test.run '^$' -test.bench Index -test.benchtime 1s -test.count 3

### Found

- **The slice does not always share the bytes of a key with the map.** When a key is put again, Go's map keeps the string of the new put as its key, and the slice still holds the string of the old one. Such a key costs its length once more, on top of the 16 bytes for each key.
- **`Keys` now changes the store**, as `Get` does with its file handles: it brings the slice up to date. That needs care when the store is made safe for concurrent use.

### Changed

- `index.go`: `set`, which `Merge` uses, goes through the same code as `put`.
- `FEATURES.md` (Stages 1 and 6) and `DESIGN.md` (a new section, Range scans; Index and reads; Open) updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 138 tests, in about 39 s. `go vet ./...` (also for macOS) and `gofmt -l .` are clean, and `cmd/minikv` builds.
- The fuzzers were not run beyond their saved inputs.
- `scratch/` and `bin/` are empty again.

### Left for later

- **A scan**: the API, and what a scan sees when writes happen during it.
- **A store from `New`** still sorts its keys on every call of `Keys`.
- **Whether `Keys` should copy every key**, which is now all of its time.
- **No benchmark of `Put` on a store**, and nothing was measured on a quiet machine.

## 2026-12-07: end of the day, after merge

A third session on the same day as the entries below. The store got compaction, in the five steps recorded below this entry: `Merge` itself, a test that stops it at every step, syncs that make it safe against a power loss, `Open` removing the temporary files of a merge that died, and a test that a deleted key stays deleted when a merge stops half-way. This entry closes the session; it adds no code.

### State at the end of the day

- `Merge()` rewrites every data file but the newest into files that hold one record for each key whose current value is in them. Overwritten records, records of deleted keys and tombstones go. The merged files are numbered from `000001`, each has its hint file, and the newest file keeps its number.
- It is called by hand. Nothing starts it, the shell has no command for it, and it runs from start to end before it returns: the store is still not safe for concurrent use.
- A merge that fails while it reads or writes changes nothing. One that stops later, because of an error, because the program dies or because the power fails, leaves a mix of merged and old files that opens as the same store, with no recovery step. `Merge` syncs the newest data file before it drops anything, and the directory before and between the steps that rely on each other.
- `Open` removes the `.data.tmp` and `.hint.tmp` files that an earlier run left, once the store is open.
- A merge of the benchmark store (about 24 MiB in six older files, nothing to drop, files in the operating system's cache) takes about 0.3 s with 128-byte values and about 0.1 s with 4,096-byte values.
- Still missing from v1, as before: the directory lock, the sync modes, safety for concurrent use, and stopping after a write that fails part-way. Range scans are not started.
- Nothing from this session is committed.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 133 tests. Two more runs without the race detector pass too. Nothing failed, so nothing needed fixing.
- `go vet ./...` (also for macOS) and `gofmt -l .` are clean, and `cmd/minikv` builds.
- `FuzzOpen` ran 53,500 inputs in 20 seconds and `FuzzOpenHint` 4,100 in 20 seconds, without a failure. `Open` changed today, in that it removes left-over temporary files.
- Every benchmark ran once, `BenchmarkMerge` included.
- `scratch/` and `bin/` are gone again.

### Found

Things that came up during the session and are not dealt with. All are items in `FEATURES.md` now.

- **No test sees an `fsync`.** The tests of a power loss go by what `Merge` reports between its steps, and no test makes a sync fail in the middle. Both need the file interface that has been planned since the first day. `Merge` has a function of its own for tests in the meantime.
- **No power is cut and no process is killed.** The directory is copied between the steps instead. Where more than four changes are not synced yet, a sample of what a power loss could leave is tried.
- **The directory lock matters more.** `Open` now removes temporary files, so a second process that opens the directory during a merge of the first takes that merge's files away and makes it fail.
- **The rest of the store still does not sync the directory**, after a rollover or after a hint file is renamed, and there are no sync modes: a `Put` is only with the operating system. `Merge` works around both for itself.
- **A current record that is damaged stops every merge**, until its key is put again or deleted.
- **Every merge copies everything that is current in the older files**, also when it drops nothing, and holds 40 bytes for each of their keys while it runs.
- **A merged file can be over the size limit**, when the limit is smaller than the one the old files were written with.
- **`Merge` was only measured from the cache, with nothing to drop and 4 MiB files**, and its one read for each record was not profiled.
- **Syncing a directory by opening it does not work on Windows**, where `Merge` would fail. Only Linux was run.
- **A temporary file that `Open` cannot remove is silent**, like a hint file that cannot be written.
- **The tests take three times as long**: about 25 s, 34 s with the race detector, up from about 8 s. Most of the difference is the two tests that stop a merge at every step, which open over 350 directories and sync in each.

### Changed

- `FEATURES.md`: the items for the points under Found, in Stages 0, 1, 3, 4 and 5; what is done in Stage 4 was ticked off in the entries below as it was built.

## 2026-12-07: a deleted key when a merge stops half-way

Later the same day as the entry below. `Merge` drops the tombstones, so the question was whether a key that was deleted can come back if a merge stops when the tombstone is gone and an old file with the value is still there. It cannot: no directory that a merge can leave is in that state. Nothing in `Merge` changed; this entry adds the test that looks at exactly that.

### Added

- **`TestMergeThatStopsDoesNotBringBackDeletedKeys`** (`merge_test.go`). Seven stores in which the key `d1` was put and deleted, each checked record by record before the merge so that the value and the tombstone are where the test means them to be: both in files that merged files replace; the value in a file that is replaced and the tombstone in one that is removed; both in files that are removed; both in one file; the tombstone in the newest file, where it stays; put and deleted twice, with the first value in a file of an earlier merge; and the value in two files, a merged one and the old one it was copied from, as a merge that died leaves it, deleted after that. Each store is merged once and stopped at every step, as a program that dies and as a power loss, 93 directories in all.
- In every one of them the test reads the data files with its own parser and requires that the last record of `d1`, if there is one, is a tombstone, then opens the directory and requires that `d1` is not found, that every other key has its value, and that the store merges, takes a write and reopens.
- It also counts, for each store, the directories that still hold a put and a tombstone and the ones that hold neither, and requires both kinds, so that the merge is known to have been stopped before and after the tombstone went. None holds a put without a tombstone after it.
- Putting the merged files in place highest number first, removing the left-over old files highest first, and leaving out the sync after each of those removals each make it fail with the key back.

### Decided

- Nothing new. Why it holds is now written down in `DESIGN.md` under Merge: a tombstone is in the same file as the value it deletes or in one with a higher number, old files go lowest number first, and merged files never hold a deleted key.

### Changed

- `merge_test.go`: the function that stops a merge at every step takes the check to run on each directory, so that this test can read the records before it opens the store.
- `FEATURES.md` and `DESIGN.md` updated to match.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 133 tests. `go vet ./...` and `gofmt -l .` are clean.

## 2026-12-07: `Open` removes left-over temporary files

Later the same day as the entry below. A merge that dies while it is still writing the merged files has changed nothing in the store, but it leaves its temporary files behind, and `Open` only ignored them. Now it removes them.

### Added

- **`Open` removes the temporary files that an earlier run left** (`db.go`, `datafile.go`): regular files called `000012.data.tmp` or `000012.hint.tmp`, with any number. A merge that died leaves both kinds; a rollover or an `Open` that died while it wrote a hint file leaves the second.
- **Tests** (`merge_test.go`). `TestOpenRemovesLeftoverTemporaryFiles`: seven left-over files, empty, short and as long as a data file, with the numbers of older files, of the newest file and of no file. All go, on the first `Open` that succeeds; the data files and hint files are untouched; a directory with such a name and six names that are not quite right stay; an `Open` that fails removes nothing; a directory that holds nothing but such a file opens as an empty store. `TestOpenAfterAMergeThatDiedWhileWriting`: the temporary files of a merge in a store of four data files, with the data file that was being written cut at every length, its hint file cut in proportion, and the files before it whole. Each of the 80 directories opens with the right value for every key and is afterwards byte for byte what it was before the merge; every tenth is merged again. `TestMergeLeavesAWholeStoreAtEveryStep` now also requires that `Open` leaves no temporary file in any of its 264 directories, and that the merge after it leaves a clean directory also where the limit had changed.
- Each of these makes a test fail: not removing the files, removing them at the start of `Open`, removing them before `Open` has put its own new hint files in place, removing directories, and taking any name that ends in `.tmp` or any number of digits for a temporary name.

### Decided

- **At the end of `Open`, and only if it succeeds.** A failed `Open` still changes nothing in the directory. The names are taken from the listing that `Open` starts with, so a store without such files is opened without one more look at the directory.
- **After `Open` has put its own new hint files in place.** They are written under the same temporary names, and one of them may reuse the name of a left-over file.
- **Whatever the number.** No run that is still going can own such a file, since one process uses a store at a time. There is no lock yet that enforces that: a second process that opened the directory in the middle of a merge of the first would remove the temporary files of that merge, which makes that merge fail with an error when it comes to rename them; the data files are not touched.
- **Only regular files with exactly these names.** `000012.data.tmp.bak`, `12.data.tmp` and a directory called `000012.hint.tmp` are left alone, like anything else that is not the store's.
- **A file that cannot be removed stays** and does not fail `Open`. Nothing reports it.

### Changed

- `rollover_test.go`: the test that `Open` ignores other files had `000003.data.tmp` among them. It now has six names that are close to a temporary name instead.
- `merge_test.go`: the test that `Merge` replaces left-over temporary files no longer reopens the store in between, which would remove them first.
- `FEATURES.md` (Stages 3, 4 and 5) and `DESIGN.md` (Opening with hint files, Merge) updated to match.
- In the entries below, "`Open` does not remove the temporary files of a merge that died", "A `.hint.tmp` file left by a crash is only replaced when its data file gets a new hint" and "`Open` still writes nothing" for a store with good hint files no longer hold where such files are left over.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 132 tests. `go vet ./...` and `gofmt -l .` are clean.

### Left for later

- **The directory is not synced after the files are removed.** After a power loss they can be back, and the next `Open` removes them again.
- **A temporary file that cannot be removed is silent**, like a hint file that cannot be written.

## 2026-12-07: a merge that loses power at any step

Later the same day as the entry below. A power loss is not a program that dies: a rename or a remove is only sure to be on disk once the directory has been synced, and `Merge` did not sync it. Of the steps of the entry below, a later one could then be on disk without an earlier one, which loses records. `Merge` now syncs where the order matters. Looking at what a power loss can undo also turned up a second way to lose a value, outside the replacement.

### Fixed

- **Renames and removes that reach the disk out of order** (`merge.go`). `Merge` syncs the directory before its first change, after it removes the old hint file of a number, after it renames a merged data file into place, after it has removed the hint files of the old files that are left over, and after it removes each of those data files. At every moment, the changes that are not synced yet are ones that may be on disk in any combination.
- **A value lost because the newest data file was not synced.** `Merge` drops a record in an older file when the newest file holds a later record of the key. That later record was only with the operating system: there are no sync modes yet. After a merge, a power loss could take it, and the key had neither its new value nor its old one, where without the merge it would have kept the old one. `Merge` now syncs the newest data file before it does anything else.

### Changed

- **The hint files of the old files that are left over are removed all at once**, before the first of those data files, and no longer one before each data file. That takes one sync of the directory for all of them.
- A merge now makes 2 syncs of the directory, plus up to 2 for each merged file and 1 for each old file that is left over, and 1 of the newest data file.
- `merge_test.go`: `TestMergeLeavesAWholeStoreAtEveryStep` now also covers a power loss. `Merge` tells the test about its syncs as well as its changes. The test keeps the directory as it was at the last sync and the changes since, and after every change it opens every directory that is the synced one with some of those changes. Where more than four changes are not synced, which only the removal of the left-over hint files reaches, it opens the directory with all of them, with the last alone, with all but the first, and with two random picks. It fails at once if a change comes before the newest data file and the directory were synced. 264 directories from eight merges, 136 of them ones that only a power loss can leave; the store of random puts and deletes is now merged three times, and the one-record files are 14.
- Each of these makes the test fail: taking out the sync of the newest data file, or moving it behind the replacement, and taking out any one of the five syncs of the directory.
- `FEATURES.md`, `DESIGN.md` (Merge) and `README.md` updated to match.

### Measured

`BenchmarkMerge` as in the entry before the one below, three runs of five merges each, this time with 87% of the CPU idle. The earlier numbers were taken on a busier machine, so the difference is only roughly the cost of the syncs: 14 of the directory and 1 of the newest file for this store.

| Values | One merge, before | Now |
|---|---|---|
| 128 bytes | 280 to 310 ms | 326 to 346 ms |
| 1,024 bytes | 110 to 130 ms | 130 to 157 ms |
| 4,096 bytes | 90 to 100 ms | 119 to 129 ms |

### Checked

- `go test -count=1 -race ./...`: both packages pass, 130 tests. `go vet ./...` and `gofmt -l .` are clean.
- In the entry below, "A power loss in the middle of a merge" under Left for later no longer holds.

### Left for later

- **No test sees an `fsync`.** The test goes by what `Merge` reports between its steps, which it reports right after the sync returned without an error. Counting the calls themselves needs the file interface, and so does a sync that fails in the middle.
- **No power is cut**, and the test assumes what POSIX promises: a file that was synced has its content, a directory that was synced has its names, and a rename is whole or not there. A disk or a filesystem that does less is not covered.
- **The rest of the store still does not sync the directory**: after a rollover, a power loss can take the new data file, and the same for a hint file. `Merge` syncs the directory before it starts, so that does not reach into a merge.
- **With more than four changes not synced, the test opens a sample** of the directories that a power loss could leave.

## 2026-12-07: a merge that dies at any step

Later the same day as the entry below. The question was whether a store opens with the right value for every key if the program dies while `Merge` puts the merged files in the place of the old ones. It does, at every step that the new test stops at. `Merge` itself did not have to change.

### Added

- **A function that `Merge` calls after every change to the files** (`merge.go`, `db.go`), once the merged files are written: after removing an old hint file, putting a merged data file in place, putting its hint file in place, and removing an old data file. Only tests set it, through `export_test.go`.
- **`TestMergeLeavesAWholeStoreAtEveryStep`** (`merge_test.go`). At every such step it copies the directory, which is what a program that died there would leave, and opens the copy. The copy must hold exactly the keys and values of the store, `Open` must leave its data files alone and give every older one its hint file, and the store must then merge, take a put and a delete, and reopen. Where the limit has not changed, that merge must leave nothing of the one that died. Nine merges, 187 steps: files of two records with overwrites and deletes; a second merge over merged files and a gap in the numbers; older files with nothing current; 20 older files of one record each merged into one; one old file far over a smaller limit; and four merges of a store of random puts and deletes.
- Each of these makes it fail: putting the merged files in place highest number first, removing the left-over old files highest first or before the merged files are in place, dropping the rule about numbers, replacing a data file before its old hint file is removed, and putting the new hint file in place before its data file.

### Decided

- **No recovery step.** A merge that died leaves a mix of merged and old files, and `Open` reads it like any other directory. Nothing marks a merge as under way.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 130 tests. `go vet ./...` and `gofmt -l .` are clean.
- In the entry below, "A crash in the middle of a merge. Not designed for and not tested" and "No test ... opens the directory as it is between two steps" no longer hold.

### Left for later

- **A power loss in the middle of a merge.** The directory is not synced, so the renames and removes need not reach the disk in the order they were made in. The test copies the directory as the running system sees it.
- **No process is killed.** The test stops between the steps, not inside one; each step is a single rename or remove.
- **A merge that dies while it writes the merged files** leaves only temporary files. That `Open` ignores them is tested with a whole one and with one of other bytes, not with one cut at every length.
- **`Open` does not remove the temporary files** of a merge that died. The next `Merge` replaces the ones with the numbers it uses.

## 2026-12-07: `Merge` rewrites the older data files

A third session on the same day as the entries below, and the first step of Stage 4. The store can now give back the space of overwritten and deleted records. A crash in the middle of a merge was left out on purpose and is not handled.

### Added

- **`Merge()`** (`merge.go`). It rewrites every data file but the newest into data files that hold one record for each key whose current value is in those files, and nothing else: no replaced records, no records of deleted keys, no tombstones. The store holds the same before and after, and the newest file is not touched. In a store with one data file and in a store from `New` it does nothing; on a closed store it fails with an error that wraps `os.ErrClosed`.
- **A hint file for every merged file**, written as the merged file is written.
- **`BenchmarkMerge`** (`bench_test.go`): a merge of the store that `BenchmarkOpen` opens, with nothing to drop.
- **Tests** (`merge_test.go`, `readers_test.go`). The merged files against records written by hand, through two merges with writes and a reopen in between, and the next `Open` reads them from their hint files without writing anything. A key deleted in an older file and one deleted in the newest file stay deleted after the merge, after a reopen, and after the next merge has dropped the tombstone. Older files that hold nothing current all go. A store with one file, a store in memory and a closed store. The data files shrink to less than an eighth after 800 puts of 40 keys and 20 deletes. Empty, binary and 200 KB records. A limit larger and a limit smaller than the one the files were written with. A current record with a damaged byte at each of its 17 positions, and a data file that is gone, make `Merge` fail, name the file, and leave the directory as it was; a damaged record that is not current does not stop it. Left-over temporary files are replaced. A hint file that cannot be written is skipped, and the old one does not stay. A merge that is stopped after the first file is in place leaves a store that reads, writes, reopens and merges. The older files that were open for reading are closed. `TestAgainstMapWithMerges` runs the model test with 127 merges mixed with reopens and checks the files after each. Taking out any of these makes a test fail: closing the read handles, the rule about numbers, removing the old hint file, removing the old data files, updating the index, checking the records that are copied, removing the temporary files after a failure, and replacing the files lowest number first. Taking out the sync of the merged files does not.

### Decided

- **Called `Merge`, not `Compact`** as `FEATURES.md` had it, and run by hand only.
- **The index says what is kept.** A record in an older file is current exactly when the index points at it. `Merge` reads those records only, each with one `ReadAt` and the checks of `Get`, and does not scan the files.
- **All older files at once**, as planned, so every tombstone in them can go.
- **The merged files are numbered from `000001`** and reuse the numbers of the old files. They have to sort before the newest file, and the numbers below it are normally all taken. The newest file keeps its number.
- **A merged file never gets a number above that of an old file that one of its records comes from.** It takes records past the size limit instead. That only happens when the limit is smaller than it was when the old files were written, and it means the numbers below the newest file cannot run out.
- **Written under temporary names first, then put in place one file at a time, lowest number first.** With the rule above, the files in the directory hold the whole store after every step, and the index follows file by file.
- **A failed `Merge` loses nothing.** While it reads and writes, nothing has changed, and the temporary files are removed. While it replaces the files, what is left is a correct store of merged and old files.
- **A damaged record that is current makes `Merge` fail**, every time, until the key is put again or deleted. A damaged record that is not current is dropped without being read.
- **The old hint file is removed before its data file is replaced**, and the new one is put in place after, so a hint file is never beside a data file it does not describe. A hint file that cannot be written does not fail the merge.
- **Every merge copies everything that is current in the older files**, also when there is nothing to drop.

### Measured

`BenchmarkMerge`: the six older files of the benchmark store, about 24 MiB in which every record is current, read from the operating system's cache. Same machine, which was busy: 35% to 60% of the CPU idle, below the 80% that the other entries waited for, so these are rough. Four runs of five merges each.

| Values | Records copied | One merge |
|---|---|---|
| 128 bytes | 160,290 | 280 to 310 ms |
| 1,024 bytes | 23,898 | 110 to 130 ms |
| 4,096 bytes | 6,096 | 90 to 100 ms |

- That includes writing and syncing six data files and six hint files.
- With small values the time goes with the number of records, which fits one `ReadAt` for each. That was not profiled.
- Not measured: a merge that drops records, files read from the disk, and files of the default 64 MiB.

### Changed

- `db.go`: reading and checking a record is a function of its own, which `Get` and `Merge` share; closing the read handles likewise, for `Close` and `Merge`.
- `index.go`: the index can list the keys whose records are below a file number, in file order, and take new locations for a list of keys.
- `FEATURES.md` (Stages 4 and 5), `DESIGN.md` (a new section, Merge) and `README.md` updated to match.
- In the entries below, "Compaction and range scans are not started" and "Hint files for what compaction writes" no longer hold, and a damaged record that was overwritten or deleted is not found by compaction either: it is dropped unread.

### Checked

- `go test -count=1 -race ./...`: both packages pass, 129 tests. `go vet ./...` and `gofmt -l .` are clean, and `cmd/minikv` builds.
- The fuzzers were not run beyond their saved inputs, which `go test` runs.
- Nothing from this session is committed.

### Left for later

- **A crash in the middle of a merge.** Not designed for and not tested. No test kills a merge or opens the directory as it is between two steps, the directory is not synced, and `Open` leaves a `.data.tmp` file where it is.
- **Reads and writes during a merge.** `Merge` runs from start to end before it returns.
- **What starts a merge**, and whether one that would gain nothing is skipped.
- **A shell command.**
- **No test checks that the merged files are synced before the old ones go.** That needs the file interface.
- **Memory.** `Merge` holds a list of the keys in the older files, 40 bytes each, for as long as it runs.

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
