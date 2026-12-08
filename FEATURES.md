# minikv features

Everything planned, in the order it gets built. As of 2026-12-08 a store from `Open` appends a record to a data file for every `Put` and a tombstone for every `Delete`, starts the next numbered file when that one reaches a settable size, and reads all the files back when it is opened again. In memory it holds an index of every key with the location of its record, and no values: `Get` reads the value from the data file. A data file that is full gets a hint file, which lists its keys and where their records are, and `Open` builds the index from the hint files instead of reading those data files. Where a hint file is missing or no good, `Open` reads the data file and writes the hint file again. `Scan` goes through the keys from a start key up to an end key in byte order, with their values. `Merge` rewrites the data files that are full so that they hold only the current value of each key; it runs when the program calls it, and does nothing when those files hold no other record. A program that dies in the middle of it, or a power loss, leaves a directory that opens as the same store; both are tested step by step, the power loss by leaving out changes that were not synced yet. `Open` removes the temporary files that such a merge leaves behind. A store can be open only once at a time: `Open` locks the directory, and a second program or shell that opens it is refused. A record whose length is damaged is no longer cut off as a torn write while a good record follows it. `Write` makes the puts and deletes of a batch as one: its records go to one data file in a single write, marked as a batch, and `Open` cuts off a batch at the end of the newest file that is not whole. A `Put`, `Delete` or `Write` whose write fails takes what it wrote out of the file again. A store can also be opened for reading only, without the lock, next to a program that writes it: such a store shows what the writer has written by the time of each read, a batch whole or not at all, and reads the files again after a merge. A directory that holds no store yet is an empty one to such a store, until a writer makes one there. `Verify` reads every record of every data file and reports the parts that are not good records, with the keys whose values are in them, which `Open` no longer finds in a data file that has a hint file. What was written is synced to disk once a second, in the background, or before every write returns, or never, as `Options.Sync` says. The shell uses a store in a directory when started with `-dir`, and one that is open for reading only with `-read-only`; besides `put`, `get`, `delete` and `keys` it has `batch`, with `write` and `cancel`, `verify` and `help`. The reasons behind each item are in [DESIGN.md](DESIGN.md).

Stages 1 to 3 are v1. Stages 4 to 9 come after it. That is the plan's word for the first cut, not a release: minikv 1.0.0, of 2026-12-08, is every item below that is ticked, in all nine stages, and the items that are not ticked are what it does not do.

## Stage 0: design

Settled and written down in DESIGN.md:

- [x] Shape: a library plus an interactive shell, no server
- [x] What to keep, change and leave out from Bitcask
- [x] Numbered data files and a file header from the first version
- [x] Sync modes, with a 1-second interval as the default
- [x] Recovery rule: truncate a torn tail, fail `Open` on corruption anywhere else
- [x] Repository layout: library at the root, shell in `cmd/minikv`
- [x] Shell behaviour
- [x] Testing plan, with the map model test as the main test
- [x] Compaction, hint files and range scans planned as stages after v1
- [x] Keys and values are `[]byte`
- [x] `Get` returns the error `ErrNotFound` for a missing key
- [x] Deleting a missing key is not an error
- [x] The store can list its keys, in byte order

Still to settle before the store goes on disk:

- [x] Record layout: field sizes, byte order, checksum algorithm and what it covers
- [x] File header layout: magic number and version byte
- [ ] Maximum key and value sizes (the record format caps both sizes at 4 GiB − 1; no lower limit is set)
- [x] Default maximum file size: 64 MiB
- [ ] Whether an empty key is allowed (the in-memory store accepts one)
- [x] How `Open` takes its options: `Open(dir, *Options)`, where `nil` and zero fields mean the defaults
- [ ] The rest of the library API: the other error values, and what a store does after `Close` (as built: `Put`, `Get` and `Delete` fail with an error that wraps `os.ErrClosed` and `Keys` still lists the keys; a record that `Get` finds damaged is a plain error message, not an error value; `Merge` and `Scan` on a closed store fail in the same way, and `Merge` does nothing in a store from `New`; `ErrLocked` is the error value of an `Open` that is refused; a second `Close` returns an error, since 2026-12-08 that of syncing a file that is closed; since 2026-12-08 `Write` and `Verify` fail on a closed store in the same way, `ErrReadOnly` is the error value of a write to a store that is open for reading only, and what `Verify` finds is in its result and not an error)
- [ ] Whether the in-memory `New()` stays once `Open` exists (it does for now, with its own map of values, so `Put`, `Get`, `Delete`, `Keys` and `Scan` each have two paths)
- [ ] `DESIGN.md` brought up to date where it still describes the plan and not what was built: compaction and hint files under "Not in v1", the crash in the middle of a merge under Open, which the Merge section settles (`lock.go` in the repository layout exists now, and so does the sync interval that the last line of Shell has the shell rely on)

## Stage 1: core store (v1)

A working store in a single data file.

Built first in memory, with no files:

- [x] `New()` returns an empty store that lives in memory only
- [x] `Put` stores a value under a key, replacing any value already there
- [x] `Get` returns the value, or `ErrNotFound` for a missing key
- [x] `Delete` removes a key; deleting a missing key is not an error
- [x] `Keys` lists every key in byte order
- [x] The store keeps its own copies, so callers can reuse the slices they pass in and get back

Still to build, on disk:

- [x] Data file named by number (`000001.data`) with a magic number and version header
- [x] `Open` rejects a wrong magic number or unknown version with a clear error
- [x] Record encoding and decoding with a checksum and a tombstone flag
- [x] `Put` appends a record and hands it to the OS before returning
- [x] A `Put` or `Delete` whose write fails part-way removes the partial record or stops the store, so later records never follow a damaged one (it truncates the file to the length it had; if that fails as well, the store takes no more writes until it is opened again, and starts no new data file; the same for `Write`, see Stage 7)
- [x] `Get` reads the value with one `ReadAt`, and checks the record against its checksum
- [x] `Delete` appends a tombstone, also for a key that is not in the store
- [ ] Design: whether `Delete` skips the tombstone for a key that is not in the store, now that `Open` reads the file back (kept for the time being)
- [x] In-memory index of key → (file, offset, size), behind a small internal type
- [x] `Keys` reads the keys from the index
- [x] `Open` scans the data file and rebuilds the index
- [x] Older files are opened for reading when `Get` first needs them, and at most 128 stay open
- [x] A torn record at the tail is truncated on open, and so is a torn file header
- [x] A bad checksum anywhere else makes `Open` fail, naming the file and offset (in a data file that `Open` scans; it does not read an older file that has a good hint file, see Stage 5)
- [x] `Open` refuses a record with an unknown flag, or a tombstone with a value
- [x] A record with a damaged length that seems to reach the end of the newest file is not cut off as a torn write while a good record follows it: `Open` fails and leaves the file alone (it tries every offset after the bad record as the start of a good one; past 4 GiB of checksummed bytes it only looks for one that ends the file)
- [ ] Design: a checksum over the record header, for what the search for a good record leaves: a damaged length in the last record, or with only damaged records behind it, or behind megabytes of mostly zeros in a file that does not end with a good record; and a torn write that holds a whole good record, which makes `Open` fail
- [ ] Design: whether a tail of zeros is cut off instead of failing `Open` (tried by hand on 2026-12-08 with 4 KiB of zeros behind 1.1 MB of records: `Open` fails with its error for a corrupt record at the offset where the zeros start, and so does a read-only `Open`)
- [x] Directory lock: a second `Open` on the same directory is refused with `ErrLocked`, in another program or the same one, before it reads or changes anything (`flock` on the file `LOCK`, which stays in the directory; the lock goes when the program ends, however it ends)
- [x] `Close` syncs and releases the lock, and so does an `Open` that fails
- [ ] The directory lock on a system without `flock`, such as Windows (nothing is locked there)
- [ ] The directory lock tried on a network filesystem (only a local filesystem on Linux was run)
- [ ] Design: what an open store does when its `LOCK` file is removed (nothing: the next `Open` makes a new file and gets its lock, so two programs have the store)
- [ ] Design: the limit of the search for a good record, 4 GiB of checksummed bytes. It was picked for a second or two and not tuned, and only measured with 30 MiB behind the bad record, where `Open` takes up to 3.4 s when those bytes are mostly zeros
- [ ] Safe for concurrent readers with one writer, in one program (a store can now be read next to a writer through a second store that is open for reading only, see Stage 8, but one store is still for one goroutine; `Get` now opens and closes handles of older files, which needs a lock of its own; `Keys` and `Scan` now bring the sorted keys of the index up to date, so they change the store as well, and `Scan` opens handles as `Get` does. Tried on 2026-12-08: eight goroutines that only call `Get` on one store of 28 data files end the program with `fatal error: concurrent map read and map write` in two runs of three, and in three of three when one of them puts. Since the sync modes a store has a goroutine of its own, for the sync in the background; it shares only the newest file with the caller, behind a mutex)
- [x] Design: a way to check every record of the store on request. `Open` no longer reads older data files that have a hint file, so a record damaged in place is only found when `Get` reads it, and one that was overwritten or deleted later not at all (`Verify`, see Stage 9)
- [ ] Design: whether values that are read often should be kept in memory. `Get` from the file takes 1.6 to 4.5 µs with the file in the operating system's cache, two to two and a half times what the copy from memory took
- [ ] File access behind a small internal interface, for fault injection in tests (`Merge` has a function that it calls between its steps and after its syncs, which only tests set, every append to a data file has one that can make it fail, so has the write of the header of a data file that is started at rollover, and every sync of the newest data file has one that counts it and can make it fail; the interface would replace the four, and let a test see the `fsync` calls themselves)

Tests:

- [x] In-memory tests for put, get, delete and key listing
- [x] In-memory model test against a `map`, with random put, get, delete and key listing
- [x] The model test also runs on a store from `Open`, and the data file is checked against the puts and deletes made
- [x] The model test also closes and reopens the store at random
- [x] Torn-write test: truncate at every byte length and reopen
- [x] Damaged-length tests: a bit flipped in every byte, and a few bytes written over every place, before the last record make `Open` fail and leave the file alone; a good record is found across the 64 KB that `Open` reads at a time and when it is larger than that; past the limit of the search the record that ends the file is found; and in 2,000 random rounds of overwrites and cuts `Open` never removes a record that is whole and good
- [x] Corruption test: a flipped byte in a record that is not the last makes `Open` fail and leaves the file alone
- [x] `Get` tests: a record changed in the file while the store is open is what `Get` returns; a flipped byte anywhere in a record, another key's record in its place, a truncated file and a removed file each make `Get` fail for that key only
- [x] Reads from more older files than may stay open find every value and keep to the limit
- [x] A second `Open` is refused while the store is open, by any path to the directory, and changes nothing in it; it succeeds after `Close`, and after an `Open` that failed
- [x] A second program is refused while another one has the store open, and gets in once that one was killed or has exited without `Close` (the test binary runs itself as the other program)
- [ ] Kill test: SIGKILL a writing child process, then check every acknowledged key (it should also kill during a rollover and during an `Open` that writes hint files, which no test does; nor during a merge, where the directory is copied between the steps instead, see Stage 4; the test of the lock kills a child that has put one key and finds the key)
- [x] Format tests: hand-written expected bytes for a record and the file header
- [x] Fuzzed decoder that never panics (`FuzzOpen` opens files with arbitrary content; run it with `-fuzzminimizetime 1s`, or it spends its time minimizing)
- [x] Injected write error leaves the store consistent: a `Put`, a `Delete` and a `Write` that fail after every number of bytes leave the file and the store as they were; one whose bytes cannot be removed stops the store, which still reads, and the next `Open` cuts them off (the error is injected by a function that only tests set, not by a full disk; an error from a sync, a rollover or a hint file is not injected)
- [ ] Concurrent readers and a writer under `-race` (on one store, which is not safe for it. A writer and a store that is open for reading only, in two goroutines, are run under `-race`: see the tests of Stages 8 and 9)

## Stage 2: shell (v1)

- [x] `minikv -dir <path>` opens the store and starts the shell, and what was put is there on the next start (without `-dir` the store is in memory and the banner says nothing is saved)
- [x] Commands `put <key> <value>`, `get <key>` and `delete <key>`
- [x] Command `keys` prints every key, one per line
- [x] Commands `batch`, `write` and `cancel` make several puts and deletes as one (Stage 7)
- [x] Command `verify` reads every record and lists the bad parts (Stage 9)
- [x] Option `-read-only` starts a shell that only reads, next to one that writes (Stage 8)
- [ ] Command `exit` leaves the shell (today it gives the unknown-command message, and Ctrl-D is the way out)
- [x] Command `help` lists the commands (each with a line or two on what it does; in a shell with `-read-only` it adds which of them are refused; `minikv -h` ends with the same list)
- [x] `minikv -version` prints the version, `minikv 1.0.0`, and `minikv -h` starts with it (the version is `minikv.Version` in the library, `version.go`; the banner does not show it)
- [x] For `put`, the value is the rest of the line
- [x] Prompt shown only when stdin is a terminal
- [x] Banner on a terminal that lists the commands
- [x] Piped input works: `echo "put a 1" | minikv`
- [x] A start without a banner does not count the keys (the count is only for the banner, and it sorts and copies every key)
- [ ] A count of the keys for the banner that does not sort and copy them: a start on a terminal still pays for it, about 70 ms with 200,000 keys (the library has no way to ask for the number of keys)
- [ ] Design: the start of the shell on a large store, for a script that starts a shell for each command. After the change above it is about 100 ms with 200,000 keys in one data file, all of it `Open` (see building the index faster in Stage 5); there is no way to run one command without it
- [ ] Design: the shell writes every reply with a write call of its own. 200,000 piped puts take about 0.75 s with the replies going into a pipe and about 0.5 s with them going to `/dev/null`, where the puts alone take 0.3 s in the library (measured on 2026-12-08)
- [x] `-max-file-size <bytes>` sets the size at which the next data file is started
- [ ] Ctrl-D and Ctrl-C close the store cleanly (Ctrl-D and the end of piped input do; Ctrl-C ends the process without `Close`, which loses no data but skips the final sync, so that since the sync modes a power loss right after it can cost the last second of what was put; a line entered in the same instant as Ctrl-C is thrown away by the terminal before the shell reads it, and gets no `OK`)
- [x] Clear messages for an unknown command, missing arguments and a missing key
- [x] A second shell on a directory that is open does not start: one line that says the store is already open, and since Stage 8 that `-read-only` reads it, and exit status 1
- [ ] Design: whether the banner shows the version (it does not; `minikv -version` and `minikv -h` do)
- [ ] Design: whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space (none of these can be typed today)
- [ ] Design: the exit status of a shell whose `verify` found damage, or whose input ended with a batch open, which is then not written. Both are 0 today, as after any command that was answered, so a script has to read the output to know

Tests:

- [x] Scripted shell sessions compared against expected output
- [x] Runs of the whole program with `-dir`: data kept between runs, the banner, bad arguments, a store that cannot be opened
- [x] Runs with `-max-file-size`: the store spreads over several files and later runs read them all
- [x] A run on a directory that is open is refused and leaves the store that has it undisturbed
- [x] The keys are counted once in a run that shows the banner and not at all in one that does not
- [ ] Automated test of the banner and prompt on a real terminal (checked by hand so far; the prompt `batch> ` and the banner with `batch` and `verify` in it were not looked at on a terminal, only in tests that set the flag that a terminal sets)

## Stage 3: multiple files and durability (v1)

- [x] Maximum file size option (`Options.MaxFileSize`, 64 MiB by default)
- [x] Rollover: when the active file is full, sync it and start the next numbered file
- [x] A file never passes the limit; a record larger than the limit gets a file of its own (one exception since `Merge`: a merged file goes over the limit rather than take a number above the old file its records come from, which happens only when the limit is smaller than the one the old files were written with)
- [x] Older files are never written again, and `Open` opens them for reading only
- [x] `Open` goes through all data files in number order, and ignores files that are neither data files nor their hint files (it removes left-over temporary files, see Stages 4 and 5)
- [x] Only the newest file is repaired on open; a torn or damaged older file makes `Open` fail (when `Open` scans it; with a hint file `Open` fails for a file that is shorter than the hint says, and a record that is damaged in place is found by `Get`)
- [ ] Sync the directory after a data file is created, so the new file survives a power loss (and after a hint file is renamed into place; `Merge` syncs the directory, nothing else does yet. The sync modes sync the newest data file only: with `SyncAlways`, that a data file which was just started is still in the directory after a power loss is left to the filesystem)
- [x] Design: notice an older file that was cut exactly on a record boundary. The hint file records the size of its data file, and `Open` fails when the data file is shorter (Stage 5). An older file without a hint file still looks complete: `Open` succeeds and the records after the cut are silently missing
- [x] Sync mode option: interval (default, 1 second), always, never (`Options.Sync` with `SyncInterval`, which is the zero value, `SyncAlways` and `SyncNever`, in `sync.go`. Rollover, `Close` and `Merge` sync in every mode, as before)
- [x] Design: how a failed background sync is reported to the caller (the store takes no more writes: the next `Put`, `Delete` or `Write` returns the error, and `Close` does. The writes that the sync was for have returned and stay in the store. See Durability in `DESIGN.md`)
- [x] Background sync in interval mode, stopped cleanly by `Close` (a goroutine that syncs the newest file once a second if a record was appended since the last sync began; an append takes no lock and does not wait for it)
- [x] `SyncAlways`: a write whose sync fails returns the error and its record is taken out of the file again, so the store holds what it held, now and when it is opened again
- [x] A sync of the newest data file that fails stops the store, whichever sync it is: `Put`, `Delete`, `Write` and a `Merge` that has anything to drop fail until it is opened again, and it still reads (this is new for the sync at rollover and the one in `Merge`, which returned the error and could be tried again)
- [x] When the write of the header of the next data file fails, as on a full disk, the next write completes the header and goes to that file (found on 2026-12-08 with a limit on the file size in place of a full disk: the empty file stayed, the store went on with the full file as its newest, and every later write that needed a new file failed with `file exists` until the store was opened again. The file still stays, as the newest; it is not removed, for the sake of a store that is open for reading only)
- [ ] An `Open` of an empty directory that cannot write the header of the first data file fails and leaves that file there, empty, which the next `Open` completes: an `Open` that fails changes something after all (from reading the code, not tried)
- [ ] A store that is dropped without `Close` keeps the goroutine of its background sync, and with it its files and its lock, for as long as the program runs (with `SyncInterval`, the default; from reading the code, not tried. Before the sync modes the files were closed once the store was collected)
- [ ] Explicit `Sync()` (not built: with `SyncNever` a program cannot ask for a sync short of `Close`)
- [ ] Design: whether the interval can be set (it is one second)
- [ ] Shell: a flag for the sync mode (the shell uses the default, a sync once a second)
- [ ] Design: a way back for a store that a failed sync stopped, short of closing and opening it; and whether `Close` should try to sync once more in such a store (it does not)
- [ ] With `SyncAlways`, a record whose sync failed and that cannot be taken out of the file again stays there, and the next `Open` has it although the write returned an error (not tested: nothing makes a truncate fail on its own)
- [x] README updated with usage for the library and the shell (for 1.0.0: a row for every flag and every command, what `help` writes word for word, a row for every name that the library exports, and what 1.0.0 does not do. Tests hold the README to the flags, the commands and the exported names: `TestEveryCommandIsInTheHelp` in `cmd/minikv`, `TestReadmeNamesTheWholeLibrary`)

Tests:

- [x] Rollover with a maximum file size of a few hundred bytes (and of 1 byte, which puts every record in its own file)
- [x] Model and torn-write tests run across several files
- [ ] An older file cut at every byte length: `Open` must fail for every cut inside a record or the file header (with its hint file the test cuts at every length, and `Open` fails for each, record boundaries included; without a hint file the test cuts at four points, and every length was run once by hand on 2026-12-07 and behaved so)
- [ ] Torn-write test with a record larger than the 64 KB read buffer, cut at every byte length (the cut log has only small records; two records of 150 KB are cut at three lengths each)
- [ ] `FuzzOpen` on a directory of several files (it fuzzes a single file; `FuzzOpenHint` fuzzes a hint file in a store of three)
- [x] The sync before rollover is checked by a test (`TestSyncNeverLeavesItToRolloverAndClose`: one sync, of the full file, before the next file is there. Through the function that the store calls before each sync, which only tests set; the `fsync` call itself is not seen)
- [x] Sync calls counted for each sync mode (through the same function: one for each `Put`, `Delete` and `Write` with `SyncAlways`, after the write; none but at rollover and `Close` with `SyncNever`; with `SyncInterval` one after a write and none without, none by the write itself, and none after `Close`)
- [x] The header of the next data file fails to be written, after each number of its bytes, with those bytes taken out again and left in the file: the write fails, the next one goes to that file, and a reader next to the store follows; also with a reopen and a merge in between, and with a later record that would still fit into the full file (`rollover_test.go`, through a function that only tests set; by hand with a limit on the file size)
- [x] A sync that fails: with `SyncAlways`, in the background, at rollover in each mode, and in `Merge`
- [x] A write during a background sync does not wait for it and gets a sync of its own (`TestWriteDuringABackgroundSync`)
- [x] The background sync while the store writes, starts data files and merges, under `-race` (`TestBackgroundSyncWhileTheStoreWritesAndMerges`)
- [ ] A data file that cannot even be created at rollover: the write fails and the next one tries again, as before (not tested: nothing makes a create fail)
- [ ] What the two goroutines of a store share, checked by more than the race detector: it does not see a lock that is missing where the two also meet at an atomic value. Rollover without its lock passed every test with `-race` on 2026-12-08, until `TestRolloverWaitsForABackgroundSync` held a sync and looked whether the rollover waits
- [ ] The `fsync` calls of the sync modes seen by a test (counted by hand with `strace` on 2026-12-08, see `CHANGELOG.md`; needs the file interface)
- [ ] Benchmark of `Put` in each sync mode (timed by hand on 2026-12-08, in runs of under half a second. A run of several seconds, in which background syncs fall between the writes, was not timed: at 500,000 puts a second it writes more than `scratch/` may hold)
- [ ] Benchmarks for put, get and startup time (startup is in: `BenchmarkOpen` reads the files from the operating system's cache, `BenchmarkOpenCold` from the disk; `BenchmarkGet` reads random keys with the files in the cache; put is not. `Put` was timed by hand on 2026-12-08, 570,000 to 730,000 a second with 200,000 keys, and so was the start of the shell, which no benchmark covers either: `BenchmarkOpen` opens a store with hint files, and the shell's store had all its keys in the newest data file)
- [ ] Timing programs that are written by hand work out what they will write before they run: on 2026-12-08 one with 500,000 keys of 16 bytes put about 43 MB into `scratch/` for a few seconds, 25 MB of records and 18 MB of hint files, over the limit of 40 MB
- [ ] Benchmarks cap the data they write, since an unsynced write benchmark fills over 100 MB in a second (the startup benchmarks hold about 24 MiB of records at a time, about 30 MB with the hint files; `BenchmarkMerge` holds the old and the new files at once, about 60 MB at the most, which is more than `scratch/` may hold: on 2026-12-08 the merge benchmarks were run with a third of the records for that reason)
- [ ] `Get` measured with the data files out of the operating system's cache (no benchmark. By hand on 2026-12-08, on 200,000 keys in 9 MB: the first 100 gets take 30 to 40 ms and the first 10,000 about 0.4 s, and by then the files are back in the cache. Not on a store that is larger than memory, where every get would stay that slow)
- [ ] Startup and rollover measured with data files of the default 64 MiB (the benchmark store has 4 MiB files, because `scratch/` may hold 40 MB; the same goes for `Merge`)
- [ ] A way to run the tests that keeps their files inside the repository by itself. `go test` puts the directories of `t.TempDir()` and its own build files under `/tmp` unless `TMPDIR` and `GOTMPDIR` point into `scratch/`, as the benchmark instructions in `CHANGELOG.md` set them; a test run that is killed leaves them there. It was forgotten again in the first test runs of the bug round of 2026-12-08. The Go tools also write their build cache and their own settings into the home folder unless `GOCACHE` and `XDG_CONFIG_HOME` point into the repository, which the speed round of 2026-12-08 did by hand, under `bin/`, since the cache is 39 MB for the shell alone; and with `GOTMPDIR` set, `t.TempDir()` follows it and not `TMPDIR`. Forgotten once more on 2026-12-08, in the first two commands of the session that ended with 1.0.0, a build and a test run: `/tmp` was left clean, and the build cache in the home folder, which that run had made, was removed
- [ ] A repeatable way to take benchmark numbers on this machine, which is shared: runs made while it is busy take two to four times as long. So far by hand, keeping only runs that start with 80% to 90% of the CPU idle

## Stage 4: compaction (after v1)

Reclaims the space used by overwritten and deleted records.

- [x] Design: how the merged files are numbered: from `000001`, reusing the numbers of the old files, and never above the number of an old file that one of their records comes from
- [x] Design: a program that dies in the middle needs no recovery: the files are replaced in an order that leaves a whole store after every step, and `Open` reads whatever mix of merged and old files is there
- [x] A power loss in the middle leaves a whole store too: the directory is synced before the first step and after every step that a later one relies on, and the newest data file is synced before anything is dropped
- [ ] A sync of the directory that fails in the middle of a merge is tested (it returns the error; needs the file interface)
- [ ] Design: manual only, or also triggered automatically (manual only so far; reported in the bug round of 2026-12-08: a store that the shell fills never shrinks, 3,000 puts of one key with `-max-file-size 1000` and a delete leave 227 files and about 920 KB for no key)
- [ ] Design: a store that fits in one data file is never merged, because the newest file is left alone. With the default limit of 64 MiB, a store of 15 MB in which 240,000 of 340,000 records were out of date stayed 15 MB after `Merge` (seen on 2026-12-08)
- [x] `Merge()` rewrites all immutable files into live records only (planned as `Compact()`)
- [x] Tombstones and overwritten records are dropped
- [x] Old files are removed only after the merged files are synced (the order is in the code; no test counts the syncs, which needs the file interface)
- [x] The read handles of removed files are closed, and their hint files removed with them
- [x] A `Merge` that fails changes nothing if it fails while reading or writing, and loses nothing if it fails while the files are replaced
- [ ] Reads and writes keep working during compaction (the store is not safe for concurrent use, and `Merge` runs from start to end)
- [x] `Open` cleans up after a compaction that was interrupted: it removes the `.data.tmp` and `.hint.tmp` files that are left, once the store is open
- [x] A merge that would drop nothing is skipped: when every record in the older files is current, which `Merge` sees from the index and the sizes of the files without reading them, it does nothing
- [ ] Design: skip a merge that would drop little. One record that is out of date still makes `Merge` copy every current record of the older files
- [ ] Design: whether a merge with nothing to drop should still re-pack files that were written with another `MaxFileSize`, and close the gap in the file numbers (it leaves both as they are)
- [ ] Design: what to do about a current record that is damaged. `Merge` fails on it every time, until the key is put again or deleted (`Verify` now says which keys those are, see Stage 9; nothing repairs them)
- [ ] Design: the memory a merge takes. It holds a list of every key in the older files with its location, 40 bytes for each key, until it is done
- [ ] Design: read the records that are kept faster than one `ReadAt` each. With 128-byte values a merge of 24 MiB takes about 0.3 s, three times what it takes with 4,096-byte values. Profiled on 2026-12-08 with 16-byte values: about 43% of a merge is those reads, and about 30% is listing the kept records and sorting them by file and offset
- [ ] Design: fewer syncs of the directory in a merge, if they matter: 2, plus up to 2 for each merged file and 1 for each old file that is left over. Each one is there because a later step relies on an earlier one
- [ ] The directory is synced after `Open` removes left-over temporary files (not synced: after a power loss they can be back, and the next `Open` removes them again)
- [ ] `Merge` on a system where a directory cannot be opened and synced, such as Windows: it would fail at its first sync. Only Linux was run, and macOS vetted
- [ ] Shell command `compact` (or `merge`, as the library has it; put off to a round of features in the bug round of 2026-12-08)

Tests:

- [x] Compaction added to the model test as a random operation (`TestAgainstMapWithMerges`: over 100 merges, mixed with reopens, the files checked after each)
- [x] A deleted key does not come back after compaction and reopen
- [x] A deleted key does not come back when a merge stops half-way: the value and its tombstone in files that are replaced, removed, one of each, the same file, the newest file, deleted twice, and with the value twice after an earlier merge that died (`TestMergeThatStopsDoesNotBringBackDeletedKeys`, 93 directories)
- [ ] Kill during compaction, then reopen with no data lost (no process is killed; the test of every step below copies the directory instead)
- [x] Disk usage shrinks after overwrites and deletes are compacted
- [x] Merged files against records written by hand; the limit larger and smaller than when the files were written; empty, binary and 200 KB records
- [x] A damaged or missing record that is kept makes `Merge` fail and leaves the directory alone; a damaged record that is dropped does not
- [x] A merge with nothing to drop changes nothing in the directory and makes no step and no sync: in a store that was only put into, after a merge, with new keys added since, opened again, and with another limit (`TestMergeWithNothingToDrop`)
- [x] One record to drop is enough for a merge: a key put again or deleted, with the later record in the newest file or in an older one, a tombstone of a key that was never there, and an older file with nothing current in it, each also after opening again (`TestMergeWithOneRecordToDrop`)
- [x] A `Merge` stopped while it replaces the files (a directory in the place of a hint file it has to remove) leaves a store that reads, writes, reopens and merges
- [x] The directory copied after every step of a merge and opened, as a program that died there would leave it, and with the changes since the last sync of the directory left out in every combination, as a power loss could leave it (`TestMergeLeavesAWholeStoreAtEveryStep`: 264 directories from eight merges; each must hold every key, merge again, take a write and reopen; where more than four changes are not synced yet, a sample of the combinations)
- [ ] The `fsync` calls of a merge seen by a test (the test above goes by what `Merge` reports between its steps; needs the file interface)
- [ ] A power loss with more than four changes not yet synced tried in every combination (a sample is tried: all, the last alone, all but the first, and two random picks; only the removal of the left-over hint files gets there)
- [ ] The time the merge tests take: the package's tests went from about 8 s to about 25 s, 34 s with the race detector, of which the two tests that stop a merge at every step take about 12 s, most of it in syncs
- [x] A merge that dies while it still writes the merged files: the temporary file it was writing cut at every length, with the ones before it whole; `Open` must leave the directory as it was before the merge (`TestOpenAfterAMergeThatDiedWhileWriting`, 80 directories)
- [x] `Open` removes left-over temporary files of any number and leaves directories and near-miss names alone; an `Open` that fails removes nothing (`TestOpenRemovesLeftoverTemporaryFiles`)
- [x] Benchmark of `Merge` (`BenchmarkMerge`, with the older files in the operating system's cache and one record to drop in each merge, since a merge with nothing to drop is skipped; `BenchmarkMergeNothingToDrop` for the skipped one; not with many dead records, and not from the disk; since the change both were only run with a third of the records, to stay under 40 MB)

## Stage 5: hint files (after v1)

Faster startup. No change to the data file format.

- [ ] First try the cheaper step: verify checksums only in the newest file, read just record headers in older files (not tried: the hint files came first, and it would now only help a data file that has no hint file)
- [x] Design: hint file layout: an entry for every record with a tombstone flag, and a trailer with the size and the record count of the data file and a checksum of the whole hint (see the record-boundary item in Stage 3)
- [x] Hint written when a file is closed at rollover, by scanning the closed file, after the next data file is created
- [x] Hint written for the file that compaction produces, as the file is written
- [x] Hint written to a temporary name, checksummed, synced, then renamed into place
- [x] A hint that cannot be written does not fail the `Put` or `Delete` that closed the file, and leaves no partial file
- [ ] Design: how a hint that could not be written is reported (the same question for a left-over temporary file that `Open` cannot remove, and for a merged file whose hint file could not be put in place)
- [ ] Design: write the hint in the background, if the pause at rollover matters (10 to 38 ms for a 24 MiB data file, so perhaps 30 to 100 ms for one of 64 MiB), or collect its entries while the data file fills instead of reading the file again
- [x] `Open` loads the index from hints where they exist, for every data file but the newest
- [x] `Open` checks the size of the data file against the size in its hint: a shorter data file makes `Open` fail, a longer one is scanned
- [x] A missing or corrupt hint falls back to scanning the data file
- [x] `Open` writes a hint for an older data file that it had to scan, during the scan, and puts it in place once the store is open
- [x] An `Open` that fails leaves no new hint file and no part of one
- [x] `Open` removes a `.hint.tmp` file left by a crash, and a `.data.tmp` file left by a merge
- [ ] Design: build the index faster. With hint files and small values nearly all of `Open` is filling the map, and almost half of `Open` is the map growing; the entry counts in the hint files could size it at the start, but they include overwritten and deleted records. Measured again on 2026-12-08 on 200,000 keys in one data file with no hint file: about 70 ms of the 100 ms of `Open` is filling the map, more than half of that the map growing, and the garbage collector runs six times in a start. Filling a map of that size by itself took about 88 ms when it grew and about 37 ms when it was made with room for the keys; not tried in minikv. The same growing is probably why one `Put` of a new key in a thousand takes over 120 µs where the median is about 1 µs; not confirmed
- [ ] Design: whether a hint file should say more about its data file than its size. A hint file that is whole but belongs to another data file of the same size is trusted: it can hide keys or list keys that are not there, though `Get` then fails rather than return another key's value (`Verify` reports the keys that such a hint file lists at places where their records are not, see Stage 9; keys that it hides are not found)
- [ ] Design: a data file that is removed while the store is closed is not noticed. `Open` goes by the data files that are there and ignores a hint file without its data file, which stays in the directory. The store opens without the keys of that file, and a key whose delete was in it is back with the value it had before. `Verify` then finds nothing wrong, in the writer or in a reader. Found by hand on 2026-12-08 with a store of three files: with `000002.data` moved away, two keys were gone and a deleted one was back. A hint file without its data file is never left by a merge or a crash, so it could be what `Open` or `Verify` goes by
- [ ] Design: read a large hint file in pieces. It is read whole into memory, which for a 64 MiB data file of small records is tens of megabytes for a moment
- [ ] Design: whether `Open` needs to sync the hint files it writes, since a hint that did not reach the disk is caught by its checksum and written again

Tests:

- [x] Hint file layout against bytes written by hand
- [x] Every rollover test also checks the hint files: one for every data file but the newest, with an entry for every record at the right offset, read with the tests' own parser
- [x] Hints for records from earlier sessions, for empty, binary and 180 KB keys, and for a record larger than the file limit
- [x] A hint file that is in the way is replaced; one that cannot be written is skipped and the store carries on
- [x] No hint is written for a data file that is torn, damaged or not a data file, and the hint that was there is left alone
- [x] Opening with hints gives the same index as opening without them: with all, some and none of the hint files, and in the model test, which reopens a store of more than 100 files about 200 times
- [x] Truncated and corrupted hints fall back to scanning: a hint cut at every length, with a damaged byte at every position, and 24 hints with a right checksum and something else wrong
- [x] An older data file cut at every length makes `Open` fail when it has its hint file
- [x] A hint file for the newest data file is not used
- [x] After an `Open` that had to scan, every older data file has its right hint file and nothing else has changed; the next `Open` uses it
- [x] No hint files after a failed `Open`; a hint that cannot be written does not fail `Open`; a leftover temporary file is replaced
- [x] `FuzzOpenHint`: arbitrary bytes as a hint file never make `Open` panic, change a file other than to replace that hint file by the right one, or make `Get` return a value that was not put under the key
- [x] Startup benchmark with and without hints (`BenchmarkOpen` and `BenchmarkOpenCold` run both; the numbers are in `CHANGELOG.md` under 2026-12-07)

## Stage 6: range scans (after v1)

Bitcask has no range scans, because its index is a hash table. Adding them changes the in-memory index only, not the files on disk.

- [x] Design: keep the index ordered, or sort keys when a scan is requested: the map stays, with a sorted slice of the keys beside it and a pending list of the keys that came or went, merged in when the keys are next asked for; a skip list is the way out if that merge turns out to cost too much
- [x] The index keeps its keys in order that way, from the first time they are asked for, and `Keys` uses it instead of sorting on every call
- [ ] `Keys` in a store from `New` still sorts on every call, and `Scan` sorts the keys between its bounds on every call (it has no index)
- [ ] Design: whether `Keys` should copy every key. With the sort gone the copies are all of its time: 15 to 18 ms for 160,000 keys, one allocation for each
- [x] Design: scan API (start and end keys, limit, iterator or callback): a callback, `Scan(start, end, visit)`, with the start key included and the end key left out; an empty or nil bound is no bound; `visit` returns false to stop. The limit is an item of its own below
- [ ] Design: what a scan sees when writes happen during it (as built, for writes that `visit` makes itself: the keys that the store held when the scan started, each with the value that is stored when the scan comes to it; writes from another goroutine have to wait until the store is safe for concurrent use)
- [x] `Scan` returns keys in order between a start and an end key, with their values, in a store from `Open` and in one from `New`
- [x] A record that cannot be read or is damaged ends the scan with an error that names the file and the offset
- [ ] A limit on the number of keys that a scan visits (`visit` can stop the scan itself)
- [ ] A scan backwards, from the end key to the start key
- [ ] Design: whether the merge of new keys into the sorted slice costs too much in a large store, and the skip list that would take its place. One new key into 160,000 takes 2 to 3 ms, a pass over the whole slice with a new slice of 2.5 MB; nothing larger was measured
- [ ] Design: the limit of the pending list, 1,024 keys more than the slice holds, after which both are dropped and the keys are sorted from the map again. Picked, not measured
- [ ] Design: the memory of the sorted keys. A key that is put again after the slice was made is kept twice, once by the map and once by the slice, because Go's map takes the string of the newest put as its key
- [ ] Design: read the values of a scan with fewer reads. Each key costs one `ReadAt`, as a `Get` does: 1.0 to 4.3 µs with the files in the operating system's cache
- [ ] Prefix scan
- [ ] Shell command `scan`

Tests:

- [x] Scans added to the model test, compared against the sorted keys of the map (a tenth of the steps scan between two random bounds, and the whole store is scanned after every reopen and merge)
- [x] The bounds, on both kinds of store, as written, reopened and merged; stopping early; copies; a store that `visit` changes or closes; a damaged record and a missing file; more older files than may stay open (`scan_test.go`)
- [x] Benchmark of `Scan`, with the files in the cache and the keys in the order of the files (`BenchmarkScan`: every key, and 100 keys from a random start, with the files in the operating system's cache and the keys in the order of the files; not from the disk, and not with keys that were put in another order)
- [ ] Scan running alongside writes under `-race` (not possible yet: the store is not safe for concurrent use; writes from inside `visit` are tested)
- [ ] `Scan` measured with the data files out of the operating system's cache, and on a store whose keys were not put in key order, where the reads jump between the files
- [ ] Benchmark of put and get before and after the index change (taken on the index alone: filling it, overwriting a key, listing the keys, and a new key followed by a listing, see `CHANGELOG.md` under 2026-12-08; `Get` does not touch the new code; there is still no benchmark of `Put` on a store)

## Stage 7: batches (after v1)

Several puts and deletes written as one: all of them are in the store afterwards, or none. No new format version; two more flags in the record header.

- [x] Design: what a batch is on disk: its records one after the other, each an ordinary record with its own checksum, bit 1 of the flags on every one and bit 2 on the last; no record of its own for the start or the end
- [x] `Batch` with `Put`, `Delete`, `Len` and `Reset`; it keeps its own copies and belongs to no store
- [x] `Write` makes the puts and deletes of a batch in the order in which they were added, with a single write call, and changes the index only when that has succeeded
- [x] An empty batch writes nothing; a batch of one is the record of a `Put` or a `Delete`
- [x] A batch is never spread over two data files: it starts the next file if it does not fit, and has a file of its own if it is larger than the limit
- [x] `Open` cuts off a batch at the end of the newest file whose last record is missing, incomplete or fails its checksum, from its first record on, and puts none of its records in the index
- [x] `Open` fails on a batch without its end that has a record behind it that is not its own, and on one at the end of an older file
- [x] The end of a batch on a record that is not in one is refused like an unknown flag, by `Open` and by `Get`
- [x] Hint files say nothing about batches, and `Merge` copies a record of a batch without its batch flags
- [x] A `Write` that fails part-way takes what it wrote out of the file again, or stops the store (as `Put` and `Delete` do now, see Stage 1)
- [x] `Write` in a store from `New`, and on a closed store (an error that wraps `os.ErrClosed`)
- [x] `Write` syncs the batch, or not, by the sync mode (once for the whole batch with `SyncAlways`, and a batch whose sync fails is taken out of the file whole; within a second by default, see Stage 3)
- [ ] Design: a power loss that keeps a later part of a write and not an earlier one. `Open` then finds a good record behind a bad one and fails, where it should cut the batch off; cutting the file by hand at the offset in the error repairs it. A number for each batch in its records would tell the two apart, which is a format change
- [ ] Design: a limit on the size of a batch. It is in memory whole and goes to the file in one write call
- [ ] Design: whether a batch can be read before it is written, and whether a `Get` should see it
- [ ] Design: whether an older build should be kept from a store with batches by a new format version (it fails at the first record of a batch, with its error for unknown flags; a store without batches is unchanged)
- [x] Shell commands for a batch: `batch` starts one, `put` and `delete` are kept in it, `write` makes them as one and `cancel` drops them; one that is open at the end of the input is not written; the prompt is `batch> `
- [ ] Shell: `get` and `keys` in a batch show the store without it (the library has no reads from a batch)
- [ ] `Write` alongside readers (the store is not safe for concurrent use)

Tests:

- [x] Batches on both kinds of store: puts and deletes together, the last of a key counts, an empty batch, copies, a batch written twice, added to and reset (`batch_test.go`)
- [x] The bytes of a batch in the data file against records written by hand (`TestBatchRecordLayout`)
- [x] Torn-batch test: a log of single records and batches cut at every byte length; the store holds exactly the writes that are complete, the file ends where the cut batch started, and the next batch goes there (`TestTornBatch`)
- [x] Damage in the last record of the last batch cuts the batch off; damage in an earlier record of it makes `Open` fail and leaves the file alone (`TestDamageInTheLastBatch`)
- [x] A batch without its end before a record or at the end of an older file makes `Open` fail and changes nothing (`TestOpenFailsOnABatchWithoutItsEndThatIsNotAtTheEnd`)
- [x] Batches across files: one that does not fit, one larger than the limit, the hint files, and a start from the hint files and from the data files alone (`TestBatchStaysInOneFile`)
- [x] A merge that keeps a part of a batch writes plain records, and the merged files open without their hint files (`TestMergeMakesTheRecordsOfABatchPlain`)
- [x] Model test of batches against a map, in memory, across more than 100 files with over 100 reopens, a tenth of them without the hint files, and with merges; the files must hold the records of every write in order, marked as the batches they were written in (`TestBatchesAgainstMap`, `...AcrossFiles`, `...WithMerges`)
- [x] `FuzzOpen` has batches among its saved inputs, and the parser that it checks the file with knows them
- [x] Shell sessions with batches: nothing in the store before `write` and all of it after, `cancel`, the order, empty batches, wrong lines, the end of the input, the prompt (`cmd/minikv/batch_test.go`)
- [x] A batch of the shell is one batch in the data file, by its bytes, and a reader next to the shell sees it at once or not at all; a `write` that fails keeps the batch; `batch` is refused in a read-only shell; a batch is there on the next start
- [ ] Kill test: SIGKILL a child that writes batches, then check that every batch is there whole or not at all (no process is killed; the torn-batch test cuts the file instead)
- [ ] A batch larger than the 64 KB that `Open` reads at a time, cut at every length (the batches of the cut log are small; a batch with three records of 150 KB is cut at four lengths, `TestLargeBatch`)
- [ ] Benchmark of `Write` (timed by hand on 2026-12-08, see `CHANGELOG.md`; there is none of `Put` either)

## Stage 8: reading next to a writer (after v1)

A store that is opened for reading only, without the lock, while another program has it open for writing.

- [x] `Options.ReadOnly`: `Open` takes no lock and changes nothing in the directory, which must be there; any number of such stores next to one writer or none
- [x] `Put`, `Delete`, `Write` and `Merge` fail with `ErrReadOnly`
- [x] Every `Get`, `Keys` and `Scan` first reads what the writer has appended since the last one, and goes on to the data files that the writer has started
- [x] A record or a batch at the end of the newest file that is not whole is not shown and not an error: a batch is shown whole or not at all
- [x] After a merge by the writer the reader reads the store again: it sees the merge by the data file with the lowest number, which it looks at after it has opened the next file, and tells files apart by their size and time as well as by what the system says identifies them
- [x] A record that is not where the index has it, because a merge came between the look and the read, makes the reader read the store again and look once more; if the files are the ones it read, it is damage and an error
- [x] A read of all the files that a merge changes in the meantime is made again, up to 40 times
- [x] Shell: `-read-only`, with a banner of its own; `put` and `delete` are refused
- [ ] Design: a look for every read costs three system calls, 4 µs of a `Get` of about 6 µs. No way to look less often, and none to ask for a look
- [ ] Design: a last record with a damaged length in the newest file stops a reader there without an error, for as long as that file is the newest (`Open` for writing searches for a good record behind it; a reader takes it for a write in progress)
- [ ] Design: `Keys` cannot report a look that failed, and lists the keys of the last one that worked
- [ ] Design: a scan in a reader shows the values of one moment only while no merge moves a record during it
- [ ] Design: the memory of a reader, an index of its own, and the time of reading the store again after every merge (32 to 40 ms for 100,000 keys)
- [x] A directory without a data file is an empty store to a reader, which shows the store that a writer makes there later, whatever the number of its first data file; a directory that does not exist is an error
- [ ] A reader that waits for a directory that is not there yet (it fails, and does not make it; kept that way on 2026-12-08: a path that was mistyped would otherwise read as an empty store for good)
- [ ] Design: a reader takes an older data file whose size or time of last change is not what it was for a merge, and reads the store again. A program that writes into such a file in place does that to it: harmless, and it made a test depend on how fast it ran until the test kept the times as they were
- [ ] Design: a reader that has to read the store again while the newest data file has damage in its middle fails, as a read-only `Open` of that store does. Its `Get` then returns that error; its `Verify` returns the damage it found
- [ ] The order in which a merge changes the files is relied on and not tested by itself: a reader sees a merge by the data file with the lowest number, which a merge replaces or removes before any other. The tests at every step of a merge would fail a reader that this let down, but none changes the order to see
- [ ] A reader on a system other than Linux, and on a network filesystem (not run; on Windows a merge would probably fail while a reader has a file open)
- [ ] One store for several goroutines (each needs a reader of its own)
- [ ] Design: the library has no way to ask a store whether it is open for reading only. The shell writes an empty batch to find out, for `batch` and since 2026-12-08 for `help`

Tests:

- [x] A reader next to a writer that holds the lock: it reads, refuses to write, and changes nothing in the directory, also where `Open` would repair or tidy up (`readonly_test.go`)
- [x] A reader sees puts, deletes, batches, new data files and a new session of the writer, without reading the store again
- [x] A reader that is opened before there is a store: it is empty and leaves the directory as it is, then shows what a writer puts there and follows it, in the same program, with the writer in another program, and with the first data file growing one byte at a time; a store whose first file is not `000001.data`; a store that is taken away behind a reader (`TestReadOnlyOpenBeforeThereIsAStore` and the tests after it)
- [x] A data file that grows one byte at a time: after every byte a reader that was open and one that is opened then hold exactly the writes that are complete (`TestReadOnlyFollowsAWriteByteByByte`)
- [x] The first records of a batch that the writer could not write whole are not shown
- [x] Readers across merges, at every step of merges of random stores, and in the model test of batches with merges and reopens, where a reader is compared after every write
- [x] A merge while a reader reads all the files, after each of them; a merge between the look and the read; a merge when the reader is about to open the next file; a file that the writer starts when the reader has read the one before it (through functions that only tests set)
- [x] A merged file on the place on the disk of the file that the reader saw is told from it, also when that file was the newest and still growing when the reader first read it (skipped on a filesystem that does not reuse the place; ext4 does)
- [x] A file that ends in half a record when the next file appears is an error of every read, not passed over (`TestReadOnlyWhenAFileThatIsNoLongerTheNewestEndsInHalfARecord`)
- [x] Readers take no lock and are not kept out by it; a second writer still is (`TestReadOnlyOpenLeavesTheLockAlone`, on systems with `flock`)
- [x] A damaged record, and a newest file that was cut by hand, in a reader
- [x] A writer in one goroutine and a reader in another: scans never show a part of a batch or an older state than the last write that had returned; gets never fail or go back in time while the writer puts, deletes and merges (run 32 times on the finished code, 11 of them with the race detector)
- [x] Shell runs with `-read-only`: next to an open store, later writes, the banner, no directory, a directory without a store and the store that is made there later, bad arguments
- [x] A reader next to a writer in another program that holds the lock, starts new data files and merges: the same after each round of the writer; every scan the store of one moment while it writes without merges; gets that never fail or go back while it writes and merges; and after the writer is killed between two writes (`TestReadOnlyNextToAWriterInAnotherProgram` in `readonly_process_test.go`, on systems with `flock`)
- [ ] Two shells at once, one writing and one with `-read-only`, by a test (by hand on 2026-12-08)
- [ ] The 40 tries of a reader that cannot read the files unchanged, and the 20 of a `Get` (not run to their end)
- [ ] A reader while a writer is killed in the middle of a write
- [ ] Benchmark of `Get` in a reader (timed by hand on 2026-12-08)

## Stage 9: checking the store (after v1)

A way to read every record of the store and find the ones that are bad, which `Open` no longer does for a data file with a hint file.

- [x] `Verify` reads every record of every data file and returns the number of files and of good records, and each part that is not a good record: file, offset, size, what is wrong, and the keys whose values are in it
- [x] Records that the store no longer reads are checked too, and reported without keys
- [x] A damaged record ends where its lengths say if the index, the end of the file or a good record behind it vouch for them; otherwise the part runs to the next good record or the next record that the index has
- [x] A key whose record is good but not where the store has it is reported, with the place where the store looks
- [x] A data file with a damaged header or one that is gone while the store is open is one part with all its keys
- [x] What a failed write left at the end of the newest file is not read
- [x] In a reader: after a look at the writer; read again when a merge moved the files; the damage stands when the store cannot be read again
- [x] Shell: `verify`, two lines for each bad part and a line that sums up; also with `-read-only` and in a batch
- [ ] The hint files are not checked
- [ ] A data file that is gone and held no value that the store reads is not missed, nor one that was removed while the store was closed (`Open` ignores a hint file without its data file)
- [ ] Batches are not checked as batches: one without its end is good records to `Verify`
- [ ] Design: two damaged records that follow each other and that the store no longer reads are reported as one part, with what is wrong with the first, because nothing says where the first ends
- [ ] Design: in a reader, a last record of the newest file that is damaged is a write in progress and not reported; the `Verify` of the writer reports it (see the damaged length in Stage 8)
- [ ] Design: `Verify` has no way to say how far it is, and reads the whole store before it returns: 0.2 s for 550,000 small records in the cache, not timed with the files on the disk
- [ ] A store that `Open` refuses cannot be checked: `Verify` needs a store that is open, and a read-only `Open` fails where `Open` fails. So after damage that `Open` reads, in the newest file or in a file without a hint file, nothing says what the store still holds, and cutting the file by hand at the offset in the error is the only way on (seen on 2026-12-08 with a 4 KiB block of zeros in the middle of the newest file, which a power loss can leave when a block does not reach the disk and later ones do, and with one at its end)
- [ ] Repair: taking a bad part out, or reading what is left of it
- [ ] A way to stop early, or to verify one file

Tests:

- [x] A whole store: in memory, new, in three files with a batch, opened from the hint files and without them, in a reader, closed; nothing in the directory changes (`verify_test.go`)
- [x] Every byte of every record flipped, one at a time, with the store open: exactly that record is reported, with its key if the store reads it, and `Get` fails for exactly those keys, in the writer and in a reader (`TestVerifyFindsEveryFlippedByte`, 232 bytes)
- [x] Damage in several places, in records that follow each other, in a length, at the end of a file that was cut, in a file header, in a file that is gone
- [x] Records with a good checksum that are no records: unknown flags, a delete with a value
- [x] A value that holds the bytes of a good record, in a damaged record
- [x] Records that are not where the store has them: a file whose records changed places behind a good hint file, and a delete where the store has a put
- [x] A failed write that stays in the file is not reported, by the writer or a reader
- [x] In a reader: a merge between the look and the read; damage in a file whose time changed; damage that keeps the store from being read again; verifying over and over while a writer in another goroutine writes and merges, with no damage found
- [x] Shell: the report for no files, one record, several parts and more than ten keys; `verify` on a store with a damaged record that the shell opens without noticing, with and without `-read-only`
- [ ] Benchmark of `Verify` (timed by hand on 2026-12-08)
- [ ] `Verify` on a large store, and on one whose files are not in the operating system's cache
