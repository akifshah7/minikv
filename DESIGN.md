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

- **Numbered data files**, such as `000012.data`. Files replay in number order, and a data file that is full gets a hint file with the same number next to it, `000012.hint`.
- **A header on every data file** with a magic number and a version byte, so later format changes can be detected and handled.

### Rollover

- **The limit** is `Options.MaxFileSize`, in bytes, 64 MiB by default. It is not stored with the data, so a store can be opened with a different limit each time.
- **When:** before a `Put` or `Delete` writes its record. If the record would take the newest file past the limit, that file is synced and closed, the next number is created with its header, the hint file of the closed file is written, and the record goes to the new file. A file therefore never grows past the limit, and may reach it exactly.
- **A record larger than the limit** is still written, alone in a file of its own. A file that holds no record yet takes any record, so no file is left with only a header.
- **Older files are never written again.** The store opens them for reading only, in `Open` to scan them and later when `Get` reads a record from one. Their permissions on disk are not changed.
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

## Index and reads

As built. A store from `Open` holds no values in memory, only the index.

- **An index entry** is the number of the data file, the offset at which the record starts (at its header), and the length of the value. With the key, that gives the size of the record. It is 24 bytes for each key, on top of the key itself.
- **`Put`** appends the record and then points the key at it. **`Delete`** appends the tombstone and then removes the key from the index. **`Open`** does the same for every record it scans.
- **`Get` reads the whole record with one `ReadAt`**: header, key and value. It checks the checksum, and that the record is a put of the key with the expected lengths, before returning the value. A record that cannot be read or does not pass is an error that names the file and the offset; the key stays in the index, and other keys are not affected.
- **Why check on every read:** a record can go bad after `Open` has scanned it, and `Open` does not read an older file that has a hint file at all, so the read is the only place left that sees the bytes. The cost is reading the key along with the value and one CRC-32C.
- **No cache of values.** Repeated reads of a key are served by the operating system's cache.
- **File handles.** Records in the newest file are read through the handle that appends to it. An older file is opened for reading the first time `Get` needs it and stays open. At most 128 older files are open at a time; when one more is needed, one of the open ones is closed, picked at random. At the default file size that covers 8 GiB of data before anything is closed.
- **`Keys`** lists the keys of the index and sorts them on every call.
- **A store from `New`** has no files, so it keeps its keys and values in a map as before.

## Hint files

A hint file holds only what a scan of its data file would produce: every key with the place of its record, and no values. It needs no change to the data file format. `Open` builds the index from the hint file of a data file instead of scanning the data file, and scans where there is no hint file it can use.

As built:

- **When.** Bitcask only writes hints during merge. minikv writes one at rollover, for the data file that has just been closed, so that every file but the newest can have one. `Open` writes one for an older data file that it had to scan (see Opening with hint files). Closing the store writes none: the newest file goes on growing in the next session.
- **After the next data file exists.** The order at rollover is: sync and close the full file, create the next one, write the hint. A hint file therefore never belongs to the newest data file. If the process dies in between, the closed file has no hint, which is the harmless way round.
- **At rollover, by scanning the closed data file again**, checksums included, with the code that `Open` scans with. The hint is then what a scan gives by construction, also for records that an earlier session wrote, and it costs no memory while the file fills. The price is reading the file once more at rollover, normally from the operating system's cache. A data file that does not scan cleanly from its header to its last record gets no hint.
- **One entry for every record, in file order**, tombstones included, and overwritten records too. A closed file can hold the delete of a key that an older file holds, so leaving tombstones out would bring deleted keys back. Nothing is merged; compaction is what removes dead records.
- **Temporary name, sync, rename.** The hint is written to `000012.hint.tmp`, synced, and renamed to `000012.hint`, replacing a hint file that is there. A file with the real name is never half written. The whole file is covered by one checksum, so a hint that is damaged later can be told from a good one.
- **A hint that cannot be written is skipped.** The `Put` or `Delete` that caused the rollover succeeds, the temporary file is removed, and the store carries on without that hint. Nothing reports the failure yet.

### Hint file layout

Integers are little-endian. A 5-byte header, as in a data file:

| Offset | Size | Field |
|---|---|---|
| 0 | 4 | Magic number: the ASCII bytes `MKVH` (`4d 4b 56 48`) |
| 4 | 1 | Format version, currently `1` |

Then one entry for each record of the data file:

| Offset | Size | Field |
|---|---|---|
| 0 | 1 | Flags. Bit 0 marks a tombstone; the other bits are zero |
| 1 | 4 | Key length in bytes |
| 5 | 4 | Value length in bytes, zero for a tombstone |
| 9 | 8 | Offset in the data file at which the record starts |
| 17 | | Key |

Then a 20-byte trailer:

| Offset | Size | Field |
|---|---|---|
| 0 | 8 | Number of entries |
| 8 | 8 | Size of the data file in bytes |
| 16 | 4 | CRC-32C (Castagnoli) of every byte of the hint file before this field |

- An entry is what an index entry needs: the offset is that of the record, where its header starts, and the value length gives its size together with the key. That is the location `Get` reads from.
- The offset is 8 bytes because a data file can pass 4 GiB: the limit is settable, and a single record can be larger than it.
- The trailer says how long the data file was and how many records it had when it was closed. That is what `Open` needs in order to notice an older file that was cut exactly on a record boundary (see Recovery), and to refuse a hint that does not belong to the data file beside it.
- One checksum for the whole file, not one for each entry: a hint is used whole or not at all.

### Opening with hint files

As built. For every data file but the newest, in number order, `Open` looks for the hint file with the same number.

- **A good hint file is used in place of the data file.** Its entries go into the index in order, as the records of a scan would: a put points its key at the record, a tombstone removes its key. The data file is opened only for its header and its size; its records are not read.
- **Good means all of it.** The hint file is read whole and checked before any entry is used: the header, the checksum over the whole file, no unknown flag, no tombstone with a value length, the number of entries in the trailer, and that the entries account for every byte of the data file after its header. The first record must start at offset 5, each next one where the one before it ends, and the last must end at the size in the trailer.
- **The data file must be as long as the hint file says.** If it is longer, the hint is of an earlier state of the file and is not used. If it is shorter, the file has lost its end: `Open` fails and names both files. This is the one case in which a hint file makes `Open` fail. It includes a cut exactly on a record boundary, which a scan cannot see.
- **Anything else falls back to scanning the data file**, which then decides as before: no hint file, a hint file that cannot be read, is cut short, is damaged, or is of another version, and a data file whose own header is wrong.
- **A data file that had to be scanned gets a new hint file**, so that it is not scanned again on the next start. The hint is written during that scan, from the records as they are read, under the temporary name, and synced. The new hint files get their real names, replacing the ones that were not used, only after every file has been read and the store is open. If `Open` fails, they are removed instead, so a failed `Open` still changes nothing in the directory. A hint that cannot be written or put in place is skipped, as at rollover, and its data file is scanned again next time.
- **The newest data file is always scanned**, and a hint file with its number is not looked at. The store never writes one, and the newest file is the one that can end in a torn write.
- **Otherwise `Open` writes nothing**, as before, apart from repairing the newest data file. A store whose hint files are all good is opened without a write.

What this changes about damage, compared with scanning everything:

- **`Open` no longer finds a damaged record in an older data file that has a good hint file.** It does not read those bytes. `Get` finds it when it reads the record, by the checksum, and fails for that key. A damaged record that the store no longer needs, because it was overwritten or deleted later, is not found at all until compaction reads it.
- **A hint file is trusted for what it says.** Its checksum guards against damage, not against a hint file that is whole and wrong, for instance one copied from another store. Such a file can hide keys or list keys that are not there. It cannot make `Get` return another key's value: `Get` checks that the record it reads is a put of the key it was asked for.

### Still to do

- The cheaper step that was planned first, verifying checksums only in the newest file and reading just the record headers of older files, has not been tried. It would still help for data files that have no hint.
- A hint for the file that compaction writes.
- `Open` removes a `.hint.tmp` file that a crash left behind. Today it only replaces the one of a data file that it writes a hint for.
- Writing the hint in the background if the pause at rollover matters; the closed file no longer changes.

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

On open, the index is rebuilt from the data files in number order. These rules are for a data file that `Open` scans: the newest one, and every older one without a hint file it can use. What `Open` does with a hint file, and what it then no longer sees, is under Hint files.

- **A bad or incomplete record at the tail of the newest file** is a torn write. The file is truncated there and the store opens.
- **A bad checksum anywhere else** is corruption. `Open` returns an error naming the file and offset, and does not drop data silently.

As built: `Open` reads every data file that it scans from start to end, in number order, checks every checksum, and replays every put and tombstone into the index. It reads the values to check them but does not keep them. The two rules above come out as follows. Only the newest file is ever repaired. In an older file, a record that is cut short, a last record that fails its checksum, and a missing or incomplete file header all make `Open` fail.

- **Torn write, cut off:** the last record runs past the end of the file (its header is incomplete, or its lengths ask for more bytes than are left), or it ends exactly at the end of the file and fails its checksum.
- **Corruption, `Open` fails:** a record fails its checksum and more bytes follow it. The file is not changed.
- **Also refused, wherever it is:** a record with a correct checksum but a flag this version does not know, or a tombstone that carries a value. Only another version or another program can have written it.
- Lengths are checked against the size of the file before any memory is allocated for the record.

Three cases the scan cannot get right with the current format:

- **A damaged length in the middle of the file that points past the end** looks exactly like a torn write at the tail. `Open` truncates there, and the records after it are lost without an error. A second checksum over the record header alone would tell the two apart, at the cost of a format change.
- **A tail of zeros longer than one record header**, which some filesystems leave after a power loss when the file was extended but the data never reached the disk, is reported as corruption rather than cut off, because bytes follow the bad record. `Open` fails; nothing is lost, but the file needs fixing by hand.
- **An older file cut exactly on a record boundary** looks complete. `Open` succeeds, and the records after the cut are missing without an error. A cut anywhere inside a record or inside the file header is caught. Nothing in the format says how many records or bytes a finished file should hold; a record count, length or checksum for each closed file would. The hint file written at rollover records the size of its data file, and `Open` fails when the data file is shorter than that, wherever the cut is. The gap is left only for an older file that has no hint file. In the newest file the same cut cannot be told from a store that simply stopped there, so this is only about older files.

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
  hint.go             hint file layout, writing one for a closed data file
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
- **Durable file creation:** the directory is not synced after a data file is created, so after a power loss a new file can be missing altogether. The same goes for the rename of a hint file. This belongs with the sync modes.
- **Hint files:** how a hint file that could not be written is reported, since the write that caused it succeeds; whether the hint is written in the background; and the items under Hint files, Still to do.
- **Recovery gaps:** whether to add a checksum over the record header, so a damaged length in the middle of a file is not taken for a torn tail; whether a tail of zeros should be cut off instead of failing `Open`; and how to notice an older file without a hint file that was cut exactly on a record boundary. All three are described under Recovery.
- **Tombstones for missing keys:** whether `Delete` skips the tombstone when the key is not in the store, now that `Open` reads the file back.
- **Compaction:** what triggers it, how the merged file is numbered, and how a crash in the middle is recovered.
- **Range scans:** ordered index or sort on demand, the scan API, and what a scan sees when writes happen during it.
- **The library API in detail.** Settled: keys and values are `[]byte`, `Get` returns `ErrNotFound` for a missing key, deleting a missing key succeeds, and `Keys` lists every key in byte order. `Open(dir string, options *Options) (*DB, error)` creates the directory if it is missing; `nil` options and the zero value of each field mean the default. Still open: the other error values (the errors from `Open` and `Put`, and from `Get` for a record that is damaged or cannot be read, are plain messages so far), what a store does after `Close` (as built, `Put`, `Get` and `Delete` fail with an error that wraps `os.ErrClosed`, and `Keys` still lists the keys), and whether the in-memory `New()` stays.
- **Reads and concurrency:** `Get` opens and closes the handles of older files as it goes, so it changes the store's state. When the store becomes safe for concurrent readers, that set of handles needs its own lock, and a handle must not be closed while another reader uses it.
- **Shell input:** whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space.
