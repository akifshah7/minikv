# minikv features

Everything planned, in the order it gets built. As of 2026-12-07 a store from `Open` appends a record to a data file for every `Put` and a tombstone for every `Delete`, starts the next numbered file when that one reaches a settable size, and reads all the files back when it is opened again. It still holds every key and value in memory and answers reads from there; there is no index of file locations yet. The shell uses such a store when started with `-dir`. The reasons behind each item are in [DESIGN.md](DESIGN.md).

Stages 1 to 3 are v1. Stages 4 to 6 come after it.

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
- [ ] The rest of the library API: the other error values, and what a store does after `Close`
- [ ] Whether the in-memory `New()` stays once `Open` exists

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
- [ ] A `Put` or `Delete` whose write fails part-way removes the partial record or stops the store, so later records never follow a damaged one (today it only returns the error)
- [ ] `Get` reads the value with one `ReadAt`
- [x] `Delete` appends a tombstone, also for a key that is not in the store
- [ ] Design: whether `Delete` skips the tombstone for a key that is not in the store, now that `Open` reads the file back (kept for the time being)
- [ ] In-memory index of key → (file, offset, size), behind a small internal type
- [ ] `Keys` reads the keys from the index
- [x] `Open` scans the data file and rebuilds what the store holds (into the in-memory map of keys and values for now; into the index of locations once that exists)
- [x] A torn record at the tail is truncated on open, and so is a torn file header
- [x] A bad checksum anywhere else makes `Open` fail, naming the file and offset
- [x] `Open` refuses a record with an unknown flag, or a tombstone with a value
- [ ] Design: a checksum over the record header, so a damaged length in the middle of the file is not taken for a torn tail and cut off
- [ ] Design: whether a tail of zeros is cut off instead of failing `Open`
- [ ] Directory lock: a second `Open` on the same directory is refused
- [ ] `Close` syncs and releases the lock (it syncs and closes the data file; there is no lock yet)
- [ ] Safe for concurrent readers with one writer
- [ ] File access behind a small internal interface, for fault injection in tests

Tests:

- [x] In-memory tests for put, get, delete and key listing
- [x] In-memory model test against a `map`, with random put, get, delete and key listing
- [x] The model test also runs on a store from `Open`, and the data file is checked against the puts and deletes made
- [x] The model test also closes and reopens the store at random
- [x] Torn-write test: truncate at every byte length and reopen
- [x] Corruption test: a flipped byte in a record that is not the last makes `Open` fail and leaves the file alone
- [ ] Kill test: SIGKILL a writing child process, then check every acknowledged key
- [x] Format tests: hand-written expected bytes for a record and the file header
- [x] Fuzzed decoder that never panics (`FuzzOpen` opens files with arbitrary content; run it with `-fuzzminimizetime 1s`, or it spends its time minimizing)
- [ ] Injected write error leaves the store consistent
- [ ] Concurrent readers and a writer under `-race`

## Stage 2: shell (v1)

- [x] `minikv -dir <path>` opens the store and starts the shell, and what was put is there on the next start (without `-dir` the store is in memory and the banner says nothing is saved)
- [x] Commands `put <key> <value>`, `get <key>` and `delete <key>`
- [x] Command `keys` prints every key, one per line
- [ ] Command `exit` leaves the shell (today it gives the unknown-command message, and Ctrl-D is the way out)
- [ ] Command `help` lists the commands
- [x] For `put`, the value is the rest of the line
- [x] Prompt shown only when stdin is a terminal
- [x] Banner on a terminal that lists the commands
- [x] Piped input works: `echo "put a 1" | minikv`
- [x] `-max-file-size <bytes>` sets the size at which the next data file is started
- [ ] Ctrl-D and Ctrl-C close the store cleanly (Ctrl-D and the end of piped input do; Ctrl-C ends the process without `Close`, which loses no data but skips the final sync)
- [x] Clear messages for an unknown command, missing arguments and a missing key
- [ ] Design: whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space (none of these can be typed today)

Tests:

- [x] Scripted shell sessions compared against expected output
- [x] Runs of the whole program with `-dir`: data kept between runs, the banner, bad arguments, a store that cannot be opened
- [x] Runs with `-max-file-size`: the store spreads over several files and later runs read them all
- [ ] Automated test of the banner and prompt on a real terminal (checked by hand so far)

## Stage 3: multiple files and durability (v1)

- [x] Maximum file size option (`Options.MaxFileSize`, 64 MiB by default)
- [x] Rollover: when the active file is full, sync it and start the next numbered file
- [x] A file never passes the limit; a record larger than the limit gets a file of its own
- [x] Older files are never written again, and `Open` opens them for reading only
- [x] `Open` scans all data files in number order, and ignores files that are not data files
- [x] Only the newest file is repaired on open; a torn or damaged older file makes `Open` fail
- [ ] Sync the directory after a data file is created, so the new file survives a power loss
- [ ] Design: notice an older file that was cut exactly on a record boundary. Today it looks complete, `Open` succeeds and the records after the cut are silently missing. A record count, length or checksum for each closed file would catch it, for instance in the hint file (Stage 5)
- [ ] Sync mode option: interval (default, 1 second), always, never
- [ ] Design: how a failed background sync is reported to the caller
- [ ] Background sync in interval mode, stopped cleanly by `Close`
- [ ] Explicit `Sync()`
- [ ] README updated with usage for the library and the shell (the shell part is in)

Tests:

- [x] Rollover with a maximum file size of a few hundred bytes (and of 1 byte, which puts every record in its own file)
- [x] Model and torn-write tests run across several files
- [ ] An older file cut at every byte length: `Open` must fail for every cut inside a record or the file header (the test cuts at four points; every length was run once by hand on 2026-12-07 and behaved so)
- [ ] Torn-write test with a record larger than the 64 KB read buffer (the cut log has only small records)
- [ ] `FuzzOpen` on a directory of several files (it fuzzes a single file)
- [ ] The sync before rollover is checked by a test (needs the file interface for counting sync calls)
- [ ] Sync calls counted for each sync mode
- [ ] Benchmarks for put, get and startup time
- [ ] Benchmarks cap the data they write, since an unsynced write benchmark fills over 100 MB in a second

## Stage 4: compaction (after v1)

Reclaims the space used by overwritten and deleted records.

- [ ] Design: how the compacted file is numbered, and how a crash in the middle is recovered
- [ ] Design: manual only, or also triggered automatically
- [ ] `Compact()` rewrites all immutable files into live records only
- [ ] Tombstones and overwritten records are dropped
- [ ] Old files are removed only after the compacted file is synced
- [ ] Reads and writes keep working during compaction
- [ ] `Open` recovers from a compaction that was interrupted
- [ ] Shell command `compact`

Tests:

- [ ] Compaction added to the model test as a random operation
- [ ] A deleted key does not come back after compaction and reopen
- [ ] Kill during compaction, then reopen with no data lost
- [ ] Disk usage shrinks after overwrites and deletes are compacted

## Stage 5: hint files (after v1)

Faster startup. No change to the data file format.

- [ ] First try the cheaper step: verify checksums only in the newest file, read just record headers in older files
- [ ] Design: hint file layout, including a tombstone flag, and whether it records the length or record count of its data file (see the record-boundary item in Stage 3)
- [ ] Hint written when a file is closed at rollover
- [ ] Hint written for the file that compaction produces
- [ ] Hint written to a temporary name, checksummed, then renamed into place
- [ ] `Open` loads the index from hints where they exist
- [ ] A missing or corrupt hint falls back to scanning the data file

Tests:

- [ ] Opening with hints gives the same index as opening without them
- [ ] Truncated and corrupted hints fall back to scanning
- [ ] Startup benchmark with and without hints

## Stage 6: range scans (after v1)

Bitcask has no range scans, because its index is a hash table. Adding them changes the in-memory index only, not the files on disk.

- [ ] Design: keep the index ordered, or sort keys when a scan is requested (`Keys` sorts on every call today)
- [ ] Design: scan API (start and end keys, limit, iterator or callback)
- [ ] Design: what a scan sees when writes happen during it
- [ ] `Scan` returns keys in order between a start and an end key
- [ ] Prefix scan
- [ ] Shell command `scan`

Tests:

- [ ] Scans added to the model test, compared against the sorted keys of the map
- [ ] Scan running alongside writes under `-race`
- [ ] Benchmark of put and get before and after the index change
