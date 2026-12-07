# minikv design

Decisions made so far, before any code. minikv is a small embedded key-value store in Go in the style of Bitcask: an append-only log on disk and an index of every key in memory. Bitcask's paper is not on this machine, so the comparison with Bitcask is from memory.

The last section lists what is still open. [FEATURES.md](FEATURES.md) is the checklist of what gets built, in stages.

## Shape

- A Go library with a small interactive shell on top. No server.
- One process uses a store directory at a time.
- Standard library only.

## Storage

Kept from Bitcask:

- **Append-only data files.** One active file takes all writes; older files are immutable. Writes are sequential, and crash recovery only has to deal with the tail of the newest file.
- **In-memory index** of key → (file, offset, size). A read is one `ReadAt`. All keys must fit in RAM. The index sits behind a small internal type, so it can be replaced by an ordered structure when range scans are added.
- **A checksum on every record.**
- **Tombstone records for deletes**, so a deleted key stays deleted after a restart.
- **Merge** (compaction) of immutable files, to reclaim the space used by overwritten and deleted records. Built after v1.
- **A lock on the directory**, so a second process cannot open the same store.

Changed from Bitcask:

- **A tombstone is a flag in the record header**, not a magic value, so no legal value can be mistaken for a delete.
- **Merge always takes all immutable files at once.** Dropping a tombstone is then always safe: no older file can still hold the value and bring the key back.

Left out:

- **Timestamps in records.** File number plus offset already orders every record.
- **TTL and expiry.**
- **An index shared between processes.** A single process with a `sync.RWMutex` is enough.
- **mmap.** `ReadAt` is safe for concurrent readers and fails in simpler ways.
- **Group commit.** It only helps with many concurrent writers.

Not in v1, planned for later stages:

- **Compaction.**
- **Hint files.**
- **Range scans.** Bitcask has none, because its index is a hash table. They need an ordered index, or sorting the keys for each scan. That changes the in-memory index only, not the files on disk.

## Files

In from the first version:

- **Numbered data files**, such as `000012.data`. Files replay in number order, and a sidecar file such as `000012.hint` can pair with a data file later.
- **A header on every data file** with a magic number and a version byte, so later format changes can be detected and handled.

## Hint files (deferred)

A hint file holds only what a scan of its data file would produce (key, offset, size), so adding hints later needs no change to the data file format. A missing or corrupt hint falls back to scanning.

When they are added:

- Write the hint to a temporary name, checksum it, and rename it into place, so a half-written hint is never trusted.
- Bitcask only writes hints during merge. For reliably fast startup, also write one when a file is closed at rollover. Those files can contain deletes, so the hint format needs a tombstone flag.
- A cheaper step to try first: verify checksums only in the newest file and read just the record headers of older files.

The startup benchmark decides when this is worth doing.

## Durability

- `Put` and `Delete` hand the record to the OS before returning, with no buffering inside minikv. A crash of the program therefore loses nothing; only power loss or a kernel crash can lose writes that were not yet synced.
- One sync option with three settings:
  - **Interval** (default, 1 second): a background fsync once a second. Power loss costs at most the last second of writes.
  - **Always**: fsync before the write returns.
  - **Never**: leave it to the OS.
- `Sync()` can be called explicitly in every mode.
- Closing the store and rolling over to a new file always sync.

The default is not fsync on every write because of its cost. Appending 128-byte records on this machine (2026-12-07):

| Policy | Writes per second |
|---|---|
| fsync every write | about 700 |
| fsync every 100 writes | about 53,000 |
| fsync every 1,000 writes | about 260,000 |
| never fsync | about 1,200,000 |

## Recovery

On open, the data files are scanned in number order to rebuild the index.

- **A bad or incomplete record at the tail of the newest file** is a torn write. The file is truncated there and the store opens.
- **A bad checksum anywhere else** is corruption. `Open` returns an error naming the file and offset, and does not drop data silently.

## Repository layout

The library is package `minikv` at the repository root. The shell lives in `cmd/minikv` and uses only the public API.

```
minikv/
  go.mod              module minikv
  db.go               Open, Close, Get, Put, Delete, Sync
  options.go          directory, sync mode, max file size
  record.go           record encoding and checksum
  datafile.go         numbered files, file header, append and read
  index.go            in-memory key → location map
  recover.go          startup scan, truncating a torn tail
  lock.go             directory lock
  *_test.go
  cmd/minikv/
    main.go           flags, opens the store, starts the shell
    shell.go          the put/get/delete loop
    shell_test.go
```

One package with unexported helpers is enough at this size. Split into `internal/` packages only if it grows.

## Shell

An interactive shell from the first version, started by `minikv -dir <path>`.

- **Commands:** `put <key> <value>`, `get <key>`, `delete <key>`, `keys`, `help`, `exit`. For `put`, the value is the rest of the line, so it can contain spaces. `keys` prints every key in the store, one per line.
- **Input and output** go through an `io.Reader` and `io.Writer`, so tests can feed a script and piped input works (`echo "put a 1" | minikv -dir data`). There is no separate one-shot mode.
- **Prompt** shown only when stdin is a terminal.
- **No line editing or history.** The standard library has no readline.
- **Exit:** Ctrl-D and Ctrl-C both close the store cleanly, which syncs it.

The shell holds the store open for a long time, so between operations it relies on the sync interval, and a second shell on the same directory is refused by the lock.

## Testing

There is no Bitcask to compare against and no test libraries. The reference for correct behaviour is a Go `map`. Everything uses `testing`, built-in fuzzing and the race detector. Test data goes in `t.TempDir()` and stays small.

1. **Model test against a map (the main test).** Long random sequences of put, get, delete and close-and-reopen run against both minikv and a `map[string][]byte`, compared after every step. A fixed seed makes failures reproducible; `go test -fuzz` can generate sequences too. Merge joins as one more random operation when it exists.
2. **Torn-write test.** Write a small log, truncate the newest file at every possible byte length, and reopen each time. The store must open and contain exactly the records completely written before the cut.
3. **Kill test.** A child process writes keys and reports each one after `Put` returns. It is killed with SIGKILL at a random moment; after reopening, every reported key must be present. The test binary re-runs itself as the child.
4. **Format tests.** Encoded records and file headers compared against bytes written by hand in the test; a fuzzed decoder that must never panic; a clear error for a wrong magic number or unknown version.
5. **Smaller tests.** Rollover with a maximum file size of a few hundred bytes; a second `Open` on the same directory refused; concurrent readers with a writer under `-race`; scripted shell sessions.
6. **Benchmarks** for put, get and startup time.

File access goes through a small internal interface so tests can count sync calls and inject write errors such as a full disk.

Not testable here:

- Real power loss. Truncation simulates a lost tail, but not a disk or filesystem that reorders or lies about writes.
- Compatibility with real Bitcask, which is not a goal.

## Open

- **Record and file header layout:** field sizes, byte order, checksum algorithm and what it covers, the magic number.
- **Limits and defaults:** maximum key and value sizes, whether an empty key is allowed, default maximum file size.
- **Compaction:** what triggers it, how the merged file is numbered, and how a crash in the middle is recovered.
- **Range scans:** ordered index or sort on demand, the scan API, and what a scan sees when writes happen during it.
- **The library API in detail.** Settled: keys and values are `[]byte`, `Get` returns `ErrNotFound` for a missing key, deleting a missing key succeeds, and `Keys` lists every key in byte order. Still open: the signature of `Open` and its options, the other error values, and whether the in-memory `New()` stays once `Open` exists.
- **Shell input:** whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space.
