# minikv features

Everything planned, in the order it gets built. Nothing is built yet. The reasons behind each item are in [DESIGN.md](DESIGN.md).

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

Still to settle before coding:

- [ ] Record layout: field sizes, byte order, checksum algorithm and what it covers
- [ ] File header layout: magic number and version byte
- [ ] Maximum key and value sizes, and the default maximum file size
- [ ] Library API in detail: signatures, error values such as key-not-found, `[]byte` or `string` keys

## Stage 1: core store (v1)

A working store in a single data file.

- [ ] Data file named by number (`000001.data`) with a magic number and version header
- [ ] `Open` rejects a wrong magic number or unknown version with a clear error
- [ ] Record encoding and decoding with a checksum and a tombstone flag
- [ ] `Put` appends a record and hands it to the OS before returning
- [ ] `Get` reads the value with one `ReadAt`
- [ ] `Delete` appends a tombstone
- [ ] In-memory index of key → (file, offset, size), behind a small internal type
- [ ] `Open` rebuilds the index by scanning the data file
- [ ] A torn record at the tail is truncated on open
- [ ] A bad checksum anywhere else makes `Open` fail, naming the file and offset
- [ ] Directory lock: a second `Open` on the same directory is refused
- [ ] `Close` syncs and releases the lock
- [ ] Safe for concurrent readers with one writer
- [ ] File access behind a small internal interface, for fault injection in tests

Tests:

- [ ] Model test against a `map`, with random put, get, delete and reopen
- [ ] Torn-write test: truncate at every byte length and reopen
- [ ] Kill test: SIGKILL a writing child process, then check every acknowledged key
- [ ] Format tests: hand-written expected bytes for a record and the file header
- [ ] Fuzzed decoder that never panics
- [ ] Injected write error leaves the store consistent
- [ ] Concurrent readers and a writer under `-race`

## Stage 2: shell (v1)

- [ ] `minikv -dir <path>` opens the store and starts the shell
- [ ] Commands: `put <key> <value>`, `get <key>`, `delete <key>`, `help`, `exit`
- [ ] For `put`, the value is the rest of the line
- [ ] Prompt shown only when stdin is a terminal
- [ ] Piped input works: `echo "put a 1" | minikv -dir data`
- [ ] Ctrl-D and Ctrl-C close the store cleanly
- [ ] Clear messages for an unknown command, missing arguments and a missing key

Tests:

- [ ] Scripted shell sessions compared against expected output

## Stage 3: multiple files and durability (v1)

- [ ] Maximum file size option
- [ ] Rollover: when the active file is full, sync it and start the next numbered file
- [ ] `Open` scans all data files in number order
- [ ] Sync mode option: interval (default, 1 second), always, never
- [ ] Design: how a failed background sync is reported to the caller
- [ ] Background sync in interval mode, stopped cleanly by `Close`
- [ ] Explicit `Sync()`
- [ ] README updated with usage for the library and the shell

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

- [ ] Design: keep the index ordered, or sort keys when a scan is requested
- [ ] Design: scan API (start and end keys, limit, iterator or callback)
- [ ] Design: what a scan sees when writes happen during it
- [ ] `Scan` returns keys in order between a start and an end key
- [ ] Prefix scan
- [ ] Shell command `scan`

Tests:

- [ ] Scans added to the model test, compared against the sorted keys of the map
- [ ] Scan running alongside writes under `-race`
- [ ] Benchmark of put and get before and after the index change
