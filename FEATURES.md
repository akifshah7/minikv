# minikv features

Everything planned, in the order it gets built. As of 2026-12-07 the store works in memory only, with a shell on top of it; nothing is written to disk yet. The reasons behind each item are in [DESIGN.md](DESIGN.md).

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

- [ ] Record layout: field sizes, byte order, checksum algorithm and what it covers
- [ ] File header layout: magic number and version byte
- [ ] Maximum key and value sizes, and the default maximum file size
- [ ] Whether an empty key is allowed (the in-memory store accepts one)
- [ ] The rest of the library API: the `Open` signature and its options, and the other error values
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

- [ ] Data file named by number (`000001.data`) with a magic number and version header
- [ ] `Open` rejects a wrong magic number or unknown version with a clear error
- [ ] Record encoding and decoding with a checksum and a tombstone flag
- [ ] `Put` appends a record and hands it to the OS before returning
- [ ] `Get` reads the value with one `ReadAt`
- [ ] `Delete` appends a tombstone
- [ ] In-memory index of key → (file, offset, size), behind a small internal type
- [ ] `Keys` reads the keys from the index
- [ ] `Open` rebuilds the index by scanning the data file
- [ ] A torn record at the tail is truncated on open
- [ ] A bad checksum anywhere else makes `Open` fail, naming the file and offset
- [ ] Directory lock: a second `Open` on the same directory is refused
- [ ] `Close` syncs and releases the lock
- [ ] Safe for concurrent readers with one writer
- [ ] File access behind a small internal interface, for fault injection in tests

Tests:

- [x] In-memory tests for put, get, delete and key listing
- [x] In-memory model test against a `map`, with random put, get, delete and key listing
- [ ] The model test also closes and reopens the store at random
- [ ] Torn-write test: truncate at every byte length and reopen
- [ ] Kill test: SIGKILL a writing child process, then check every acknowledged key
- [ ] Format tests: hand-written expected bytes for a record and the file header
- [ ] Fuzzed decoder that never panics
- [ ] Injected write error leaves the store consistent
- [ ] Concurrent readers and a writer under `-race`

## Stage 2: shell (v1)

- [ ] `minikv -dir <path>` opens the store and starts the shell (while the store is in memory, any argument is refused and the banner says nothing is saved)
- [x] Commands `put <key> <value>`, `get <key>` and `delete <key>`
- [x] Command `keys` prints every key, one per line
- [ ] Command `exit` leaves the shell (today it gives the unknown-command message, and Ctrl-D is the way out)
- [ ] Command `help` lists the commands
- [x] For `put`, the value is the rest of the line
- [x] Prompt shown only when stdin is a terminal
- [x] Banner on a terminal that lists the commands
- [x] Piped input works: `echo "put a 1" | minikv`
- [ ] Ctrl-D and Ctrl-C close the store cleanly (both stop the shell today, but there is no `Close` to call yet)
- [x] Clear messages for an unknown command, missing arguments and a missing key
- [ ] Design: whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space (none of these can be typed today)

Tests:

- [x] Scripted shell sessions compared against expected output
- [ ] Automated test of the banner and prompt on a real terminal (checked by hand so far)

## Stage 3: multiple files and durability (v1)

- [ ] Maximum file size option
- [ ] Rollover: when the active file is full, sync it and start the next numbered file
- [ ] `Open` scans all data files in number order
- [ ] Sync mode option: interval (default, 1 second), always, never
- [ ] Design: how a failed background sync is reported to the caller
- [ ] Background sync in interval mode, stopped cleanly by `Close`
- [ ] Explicit `Sync()`
- [ ] README updated with usage for the library and the shell (the shell part is in)

Tests:

- [ ] Rollover with a maximum file size of a few hundred bytes
- [ ] Model and torn-write tests run across several files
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
- [ ] Design: hint file layout, including a tombstone flag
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
