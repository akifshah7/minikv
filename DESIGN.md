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

### Rollover

- **The limit** is `Options.MaxFileSize`, in bytes, 64 MiB by default. It is not stored with the data, so a store can be opened with a different limit each time.
- **When:** before a `Put` or `Delete` writes its record. If the record would take the newest file past the limit, that file is synced and closed, the next number is created with its header, and the record goes there. A file therefore never grows past the limit, and may reach it exactly.
- **A record larger than the limit** is still written, alone in a file of its own. A file that holds no record yet takes any record, so no file is left with only a header.
- **Older files are never written again.** The store holds no open handle on them, and `Open` opens them for reading only. Their permissions on disk are not changed.
- **On open** the data files are found by name and read in number order; the highest number is the newest, and new records go to it. The numbers need not be consecutive, since compaction will leave gaps. A name that `%06d.data` would not produce is not a data file, and anything that is not a data file is ignored.

### File header

Five bytes at the start of every data file:

| Offset | Size | Field |
|---|---|---|
| 0 | 4 | Magic number: the ASCII bytes `MKVD` (`4d 4b 56 44`) |
| 4 | 1 | Format version, currently `1` |

`Open` writes the header to a file that is new or empty, and refuses a file with another magic number or another version. A file shorter than five bytes is refused too, unless its bytes are the start of the header: that is a header whose write was cut short, and `Open` completes it.

### Record

Records follow the header with nothing between them. A record is a 13-byte header, then the key, then the value. Integers are little-endian.

| Offset | Size | Field |
|---|---|---|
| 0 | 4 | CRC-32C (Castagnoli) of every byte of the record after this field |
| 4 | 1 | Flags. Bit 0 marks a tombstone; the other bits are zero |
| 5 | 4 | Key length in bytes |
| 9 | 4 | Value length in bytes |
| 13 | | Key, then value |

- The checksum covers the flags and both lengths as well as the key and value, so a damaged length is caught too.
- A tombstone has the key that was deleted and a value length of zero.
- `Delete` appends a tombstone even when the key is not in the store. This was needed while `Open` did not read the file back. Now that it does, the tombstone for a missing key could be skipped; it is kept for the time being.
- CRC-32C rather than the IEEE polynomial: it detects more errors and Go's `hash/crc32` uses the CPU instruction for it.
- The 32-bit length fields cap a key and a value at 4 GiB − 1 each. Lower limits are still open.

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

As built, with no index yet: `Open` reads every data file from start to end, in number order, and replays every put and tombstone into the in-memory map of keys and values. The two rules above come out as follows. Only the newest file is ever repaired. In an older file, a record that is cut short, a last record that fails its checksum, and a missing or incomplete file header all make `Open` fail.

- **Torn write, cut off:** the last record runs past the end of the file (its header is incomplete, or its lengths ask for more bytes than are left), or it ends exactly at the end of the file and fails its checksum.
- **Corruption, `Open` fails:** a record fails its checksum and more bytes follow it. The file is not changed.
- **Also refused, wherever it is:** a record with a correct checksum but a flag this version does not know, or a tombstone that carries a value. Only another version or another program can have written it.
- Lengths are checked against the size of the file before any memory is allocated for the record.

Three cases the scan cannot get right with the current format:

- **A damaged length in the middle of the file that points past the end** looks exactly like a torn write at the tail. `Open` truncates there, and the records after it are lost without an error. A second checksum over the record header alone would tell the two apart, at the cost of a format change.
- **A tail of zeros longer than one record header**, which some filesystems leave after a power loss when the file was extended but the data never reached the disk, is reported as corruption rather than cut off, because bytes follow the bad record. `Open` fails; nothing is lost, but the file needs fixing by hand.
- **An older file cut exactly on a record boundary** looks complete. `Open` succeeds, and the records after the cut are missing without an error. A cut anywhere inside a record or inside the file header is caught. Nothing in the format says how many records or bytes a finished file should hold; a record count, length or checksum for each closed file would, and the hint file written at rollover is a natural place for it. In the newest file the same cut cannot be told from a store that simply stopped there, so this is only about older files.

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

An interactive shell from the first version, started by `minikv -dir <path>`. The directory is created if it does not exist. Without `-dir` the shell runs on an in-memory store and says so in its banner; that mode goes away if the in-memory `New()` does.

- **Commands:** `put <key> <value>`, `get <key>`, `delete <key>`, `keys`, `help`, `exit`. For `put`, the value is the rest of the line, so it can contain spaces. `keys` prints every key in the store, one per line.
- **Input and output** go through an `io.Reader` and `io.Writer`, so tests can feed a script and piped input works (`echo "put a 1" | minikv -dir data`). There is no separate one-shot mode.
- **Prompt** shown only when stdin is a terminal.
- **No line editing or history.** The standard library has no readline.
- **Exit:** Ctrl-D and Ctrl-C both close the store cleanly, which syncs it. As built, only Ctrl-D does: Ctrl-C ends the process without `Close`. Nothing is lost by that, because every `put` and `delete` is already with the OS when its `OK` is printed; only the final sync is skipped.
- **Exit status:** 0 after a normal end, 1 when the store cannot be opened or closed or the shell cannot read or write, 2 for bad arguments.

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

- **Limits and defaults:** maximum key and value sizes below the 4 GiB − 1 that the record format allows, and whether an empty key is allowed. The default maximum file size is 64 MiB.
- **Durable file creation:** the directory is not synced after a data file is created, so after a power loss a new file can be missing altogether. This belongs with the sync modes.
- **Recovery gaps:** whether to add a checksum over the record header, so a damaged length in the middle of a file is not taken for a torn tail; whether a tail of zeros should be cut off instead of failing `Open`; and how to notice an older file that was cut exactly on a record boundary. All three are described under Recovery.
- **Tombstones for missing keys:** whether `Delete` skips the tombstone when the key is not in the store, now that `Open` reads the file back.
- **Compaction:** what triggers it, how the merged file is numbered, and how a crash in the middle is recovered.
- **Range scans:** ordered index or sort on demand, the scan API, and what a scan sees when writes happen during it.
- **The library API in detail.** Settled: keys and values are `[]byte`, `Get` returns `ErrNotFound` for a missing key, deleting a missing key succeeds, and `Keys` lists every key in byte order. `Open(dir string, options *Options) (*DB, error)` creates the directory if it is missing; `nil` options and the zero value of each field mean the default. Still open: the other error values (the errors from `Open` and `Put` are plain messages so far), what a store does after `Close`, and whether the in-memory `New()` stays.
- **Shell input:** whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space.
