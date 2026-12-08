# minikv design

The design of minikv 1.0.0: what was decided, most of it before any code, and where a section says "as built", what was built. minikv is a small embedded key-value store in Go in the style of Bitcask: an append-only log on disk and an index of every key in memory. Bitcask's paper is not on this machine, so the comparison with Bitcask is from memory.

The last section lists what is still open. [FEATURES.md](FEATURES.md) is the checklist of what gets built, in stages.

## Shape

- A Go library with a small interactive shell on top. No server.
- One process writes to a store directory at a time. Others can read it meanwhile, each with a store that is open for reading only.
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
- **Batches.** Several puts and deletes can be written as one, all of them or none. Bitcask, as far as memory goes, writes one key at a time. See Batches.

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
- **Once the next file is in the directory, it is the newest**, also when its header cannot be written, as on a disk that is full. The write that needed the file returns the error, and the file stays: empty, or with the first bytes of a header if those could not be taken out again. The next write, whatever its size, writes the header there and then its record; it starts no other file and does not go back to the full one. A store that is closed in between is opened like any store whose newest file has a header that was cut short (see File header). The file is not removed, because a store that is open for reading only may have seen it by then, and takes the next file to mean that the one before it is complete: removing it, or appending to the full file again, would leave that reader on a file that is gone and without the records that followed. The hint file of the full file is written all the same.
- **Older files are never written again.** The store opens them for reading only, in `Open` to scan them and later when `Get` reads a record from one. Their permissions on disk are not changed.
- **On open** the data files are found by name and read in number order; the highest number is the newest, and new records go to it. The numbers need not be consecutive, since compaction will leave gaps. A name that `%06d.data` would not produce is not a data file, and anything that is not a data file is ignored.

### File header

Five bytes at the start of every data file:

| Offset | Size | Field |
|---|---|---|
| 0 | 4 | Magic number: the ASCII bytes `MKVD` (`4d 4b 56 44`) |
| 4 | 1 | Format version, currently `1` |

`Open` writes the header to a file that is new or empty, and refuses a file with another magic number or another version. A file shorter than five bytes is refused too, unless its bytes are the start of the header: that is a header whose write was cut short, and `Open` completes it. A store that could not write the header of a file it started at rollover completes it itself, with its next write: see Rollover.

### Record

Records follow the header with nothing between them. A record is a 13-byte header, then the key, then the value. Integers are little-endian.

| Offset | Size | Field |
|---|---|---|
| 0 | 4 | CRC-32C (Castagnoli) of every byte of the record after this field |
| 4 | 1 | Flags. Bit 0 marks a tombstone, bit 1 a record of a batch, bit 2 the last record of its batch; the other bits are zero |
| 5 | 4 | Key length in bytes |
| 9 | 4 | Value length in bytes |
| 13 | | Key, then value |

- The checksum covers the flags and both lengths as well as the key and value, so a damaged length is caught too.
- A tombstone has the key that was deleted and a value length of zero.
- The records that one `Write` of a batch appends each have bit 1, and the last of them has bit 2 as well: flags `02` and `06`, or `03` and `07` for a tombstone. Bit 2 without bit 1 is not written and is refused like an unknown flag. See Batches.
- `Delete` appends a tombstone even when the key is not in the store. This was needed while `Open` did not read the file back. Now that it does, the tombstone for a missing key could be skipped; it is kept for the time being.
- CRC-32C rather than the IEEE polynomial: it detects more errors and Go's `hash/crc32` uses the CPU instruction for it.
- The 32-bit length fields cap a key and a value at 4 GiB − 1 each. Lower limits are still open.

### Lock file

As built. A store can be open for writing only once at a time, in one program. A store that is opened for reading only does not take the lock: see Reading next to a writer.

- **`Open` locks the file `LOCK` in the directory** and holds the lock until `Close`. It creates the file if it is not there. The lock is the operating system's exclusive `flock` on the open file, asked for without waiting.
- **A second `Open` of the directory fails at once** with an error that is `ErrLocked` and that names the directory and the lock file. That holds for another program, for another `Open` in the same program, and for any path that leads to the directory. The shell prints one line and ends with status 1.
- **The lock comes first.** `Open` takes it right after it has made sure the directory exists, before it reads or changes anything else in it, so an `Open` that is refused leaves the directory alone: it cuts off no record and removes no temporary file. An `Open` that fails for another reason gives the lock up again.
- **The lock goes with the program.** It belongs to the open file, not to the file in the directory, so a program that ends without `Close`, by Ctrl-C or a kill, holds it no longer, and a `LOCK` file from an earlier run locks nothing. There is nothing to clean up after a crash.
- **The file stays, and is empty.** `Close` does not remove it. If it did, a program that had already opened the file could lock it after it was gone from the directory, while a third program locks the new file of that name, and both would have the store.
- **Why it is needed.** Without it two programs wrote to the same store, and each went wrong in its own way. Each one keeps its own count of where the newest data file ends, so it noted its records at offsets where the other's records were, and `Get` failed with a checksum error for most keys while both ran. A program that was started while the other was in the middle of a write could see a part of that record at the end of the file, take it for a torn write and cut the file there, and with it every record the other had written since the scan began: puts that had returned without an error were gone. And once one program had started the next data file, the other could not: every `Put` that needed a new file failed because the file existed.

Not done:

- **A system without `flock`**, such as Windows: nothing is locked there, and a store can be opened twice.
- **A filesystem on which `flock` does not work between machines**, as on some network filesystems. Only a local filesystem on Linux was run.
- **Someone who removes `LOCK` while the store is open.** The next `Open` makes a new file and gets its lock.

## Index and reads

As built. A store from `Open` holds no values in memory, only the index.

- **An index entry** is the number of the data file, the offset at which the record starts (at its header), and the length of the value. With the key, that gives the size of the record. It is 24 bytes for each key, on top of the key itself.
- **`Put`** appends the record and then points the key at it. **`Delete`** appends the tombstone and then removes the key from the index. **`Write`** appends all the records of its batch and then does the same for each, in order. **`Open`** does the same for every record it scans, for the records of a batch once it has read the last of them.
- **`Scan`** reads each value as `Get` does (see Range scans).
- **`Get` reads the whole record with one `ReadAt`**: header, key and value. It checks the checksum, and that the record is a put of the key with the expected lengths, before returning the value. A record that cannot be read or does not pass is an error that names the file and the offset; the key stays in the index, and other keys are not affected.
- **Why check on every read:** a record can go bad after `Open` has scanned it, and `Open` does not read an older file that has a hint file at all, so the read is the only place left that sees the bytes. The cost is reading the key along with the value and one CRC-32C.
- **No cache of values.** Repeated reads of a key are served by the operating system's cache.
- **File handles.** Records in the newest file are read through the handle that appends to it. An older file is opened for reading the first time `Get` needs it and stays open. At most 128 older files are open at a time; when one more is needed, one of the open ones is closed, picked at random. At the default file size that covers 8 GiB of data before anything is closed.
- **`Keys`** lists the keys of the index, which keeps them in order once they have been asked for (see Range scans). It still copies every key for the caller.
- **A store from `New`** has no files, so it keeps its keys and values in a map as before.

## Hint files

A hint file holds only what a scan of its data file would produce: every key with the place of its record, and no values. It needs no change to the data file format. `Open` builds the index from the hint file of a data file instead of scanning the data file, and scans where there is no hint file it can use.

As built:

- **When.** Bitcask only writes hints during merge. minikv writes one at rollover, for the data file that has just been closed, so that every file but the newest can have one. `Open` writes one for an older data file that it had to scan (see Opening with hint files), and `Merge` writes one with every data file that it writes (see Merge). Closing the store writes none: the newest file goes on growing in the next session.
- **After the next data file exists.** The order at rollover is: sync and close the full file, create the next one, write the hint. A hint file therefore never belongs to the newest data file. If the process dies in between, the closed file has no hint, which is the harmless way round.
- **At rollover, by scanning the closed data file again**, checksums included, with the code that `Open` scans with. The hint is then what a scan gives by construction, also for records that an earlier session wrote, and it costs no memory while the file fills. The price is reading the file once more at rollover, normally from the operating system's cache. A data file that does not scan cleanly from its header to its last record gets no hint.
- **One entry for every record, in file order**, tombstones included, and overwritten records too. A closed file can hold the delete of a key that an older file holds, so leaving tombstones out would bring deleted keys back. Nothing is merged; compaction is what removes dead records.
- **An entry does not say whether its record is one of a batch.** The batch flags are for telling a batch that is whole from one that a crash cut short, and a data file that has a hint file takes no more records: every batch in it is whole. So the hint file layout is what it was.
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
- **Left-over temporary files are removed.** A hint file is written as `000012.hint.tmp` and a merged data file as `000012.data.tmp`, and each gets its real name when it is complete. A file with such a name that is in the directory when it is opened was left by a program that stopped before that: in a rollover, in an `Open` that wrote hint files, or in a merge. Nothing ever reads it. `Open` removes every one of them, whatever its number, as its last step, when the store is open and its own new hint files are in place; an `Open` that fails removes nothing. Only regular files with exactly such a name go: `%06d.data.tmp` or `%06d.hint.tmp`. One that cannot be removed stays, and nothing reports it.
- **Otherwise `Open` writes nothing**, as before, apart from repairing the newest data file. A store whose hint files are all good, and that has no left-over temporary files, is opened without a write.

What this changes about damage, compared with scanning everything:

- **`Open` no longer finds a damaged record in an older data file that has a good hint file.** It does not read those bytes. `Get` finds it when it reads the record, by the checksum, and fails for that key. A damaged record that the store no longer needs, because it was overwritten or deleted later, is not found at all: `Merge` does not read it either, and drops it. `Verify` reads every record and finds both, see Verify.
- **A hint file is trusted for what it says.** Its checksum guards against damage, not against a hint file that is whole and wrong, for instance one copied from another store. Such a file can hide keys or list keys that are not there. It cannot make `Get` return another key's value: `Get` checks that the record it reads is a put of the key it was asked for.

### Still to do

- The cheaper step that was planned first, verifying checksums only in the newest file and reading just the record headers of older files, has not been tried. It would still help for data files that have no hint.
- Writing the hint in the background if the pause at rollover matters; the closed file no longer changes.

## Merge

As built. `Merge()` rewrites every data file but the newest, so that together they hold nothing but the record of the current value of each key. What the store holds is the same before and after. It runs when it is called; nothing starts it by itself.

- **What is kept is what the index points at.** A record in an older file is current exactly when the index has its location. Everything else in those files goes: records that a later put replaced, whether that put is in an older file or in the newest one, records of keys that were deleted, and every tombstone. Dropping the tombstones is safe because all the older files are merged at once, so no file that stays can hold a record that one of them deleted. A tombstone in the newest file stays where it is.
- **A merge with nothing to drop does nothing.** When every record in the older files is the current one of its key, `Merge` returns before it syncs, reads or writes anything, and the files keep their names and numbers. It finds that out without reading a file: a data file is its header and its records, so it holds only current records exactly when the sizes of those, which the index has, add up to the size of the file. That is one pass over the index and one `Stat` for each older file, 2.5 to 4 ms for 100,000 keys where copying them all took 140 to 190 ms. One record that is out of date, or one tombstone, in any older file and every older file is rewritten as before. A file whose size cannot be read, or that the index has records in and that is gone, counts as having something to drop, so that `Merge` goes on and reports it as it did.
  - Such a merge does not re-pack the files either: with another `MaxFileSize` than the files were written with they stay as they are until there is something to drop.
  - And it checks nothing: a current record that is damaged is found by a merge that copies it, not by one that is skipped.
- **Only the records that are kept are read**, each with one `ReadAt`, and checked as `Get` checks them. The older files are not scanned. A damaged record that is no longer current is therefore not noticed and goes with the rest. A damaged record that is current makes `Merge` fail with the file and the offset, before anything has changed, and it will fail again until that key is put again or deleted.
- **In the order in which they were written**, by file number and offset, into new data files that are filled up to `MaxFileSize` as `Put` fills them.
- **The merged files are numbered from `000001`.** They have to sort before the newest file, because the file number is the only thing that orders records, and the numbers below the newest file are normally all taken by the old files. So the merged files reuse those numbers. The newest file keeps its number, which usually leaves a gap between the last merged file and it; the next file after a rollover is still the highest number plus one.
- **A merged file never gets a number above that of an old file that one of its records comes from.** The next merged file is started only when the current one is full and the record to be written comes from an old file with a higher number than the current merged file has. Otherwise the current file takes the record and goes over the limit. With the limit that the old files were written with this changes nothing, since the records that are kept never need more files than they were in. It matters when the limit is smaller now: the numbers below the newest file cannot run out. And it is what makes the next point hold.
- **The files are replaced one at a time, and every step leaves a whole store.** First all merged files are written under temporary names, `000001.data.tmp` with `000001.hint.tmp`, synced and closed. Until then nothing has changed, and a failure removes them. Then, lowest number first, for each merged file: the hint file of the old data file with that number is removed, the merged file is renamed over that data file, its hint file is renamed into place, and the index is pointed at the records in it. Last, the old files with higher numbers than the merged files are removed: first all their hint files, then the data files, lowest first. When merged file n takes the place of old file n, every current record from the old files up to n is in a merged file that is already in place, and the old files that are left replay after the merged ones as they did before. So the files in the directory give the same store after every step, and the index agrees with them.
- **A deleted key cannot come back half-way.** The tombstones are dropped, so there are moments at which the tombstone of a key is no longer in any file. By then the value is gone too: a tombstone is always in a later record than the value it deletes, so in the same file or in one with a higher number, and old files are replaced and removed lowest number first, while the merged files never hold the key at all. A tombstone in the newest file stays. A test stops a merge at every step with the value and the tombstone in every such position and looks for the key.
- **A program that dies during the replacement** therefore leaves a directory that opens as the same store, with no recovery step: `Open` reads the mix of merged and old files like any other files, and writes the hint files that are missing. This is tested by copying the directory after every step of a merge and opening the copy; `Merge` calls a function between its steps for that, which only tests set. If it dies earlier, while it writes the merged files, only temporary files are left, some whole and one cut short. The next `Open` removes them, and the directory is as it was before the merge; the temporary files of merged files that a later death left not yet in place go the same way (see Opening with hint files).
- **A power loss during the replacement** leaves such a directory too. A rename or a remove is only sure to be on disk once the directory has been synced, and of the ones made since the last sync any may be missing afterwards, a later one no less than an earlier one. So `Merge` syncs the directory after every step that a later step relies on:
  - before the first step, because nothing else in minikv syncs the directory, and the newest data file may have been created only just;
  - after the old hint file of a number is removed, before the merged data file is renamed to that number;
  - after that rename, before its hint file is renamed into place and before the next merged file is dealt with;
  - after the hint files of the old files that are left over have been removed, all in one go, before the first of those data files is removed;
  - after each of those data files is removed, before the next.

  The hint file of a merged file is not synced for its own sake: if a power loss takes it away again, `Open` writes it. That is 2 syncs of the directory, plus up to 2 for each merged file and 1 for each old file that is left over.
- **The newest data file is synced before anything is dropped.** A record in an older file is out of date because the newest file holds a later record of its key, and that record may not be synced yet: it can be a second old with the default sync mode, and of any age with `SyncNever`. Without this sync, a power loss after a merge could take the later record after the merge had removed the earlier one, and the key would have neither value.
- **How this is tested.** No test cuts the power. A test follows `Merge` through the function it calls between its steps, keeps the directory as it was at the last sync and the changes made since, and opens every directory that is that one with some of those changes; with more than four changes since the last sync, which only the hint files of the left-over files reach, it opens a sample. It also requires both syncs above to come before the first change. Taking out any one of the syncs makes it fail. The test takes `Merge` at its word that it synced: it does not see the `fsync` calls themselves, which needs the file interface.
- **A failure during the replacement** returns the error and leaves a mix of merged and old files that is a correct store, in memory and on disk. The merged files that were not put in place are removed. The next `Merge` starts from what is there.
- **A hint file is never next to a data file that it does not belong to.** The old one goes before the data file is replaced and the new one comes after. The hint file is written as the merged file is written, without reading it again. One that cannot be written or put in place is skipped, as at rollover, and `Open` writes it.
- **A record of a batch is copied without its batch flags**, with a new checksum. Of a batch, a merge may keep some records and not others, and those it keeps may go to two merged files, so the copies stand for themselves. A merged file that held a part of a batch would be refused by the next `Open` that scans it.
- **Every older file that is open for reading is closed** before the files are replaced.
- **Memory.** While it runs, `Merge` holds a list of the keys in the older files with their locations, 40 bytes for each key. The keys themselves are those of the index, not copies.

Not done:

- **Reads and writes during a merge.** The store is not safe for concurrent use, and `Merge` runs from start to end before it returns.
- **A merge that would drop little still copies everything.** `Merge` is skipped only when there is nothing at all to drop; it does not look at how much it would gain.
- **Nothing starts a merge**, and the shell has no command for it.

## Range scans

As built: the index keeps its keys in order, `Keys` uses that, and `Scan` goes through the keys between two bounds with their values. Forward only and without a limit so far.

### Scan

`Scan(start, end []byte, visit func(key, value []byte) bool) error`. The callback and the bounds are settled. What a scan sees of writes is as built, and open for writes from another goroutine.

- **A callback, not an iterator.** `visit` is called for each key in byte order with its value, and returns false to stop early. The error that `Scan` returns is the store's own: a closed store, or a record that cannot be read. An iterator would need a place for that error and a way to be closed.
- **`start` is included, `end` is not.** A scan from `b` to `c` visits every key that begins with `b`. An empty or nil bound is no bound on that side. Nothing is lost by that: the empty key is the lowest key, so starting at it is starting at the first key, and ending before it would visit nothing. A `start` that is not below `end` visits nothing and is not an error.
- **The keys are the ones the store held when the scan started; each value is the one stored when the scan comes to its key.** `visit` may use the store. A key that it puts is not visited, a key that it deletes is left out if the scan has not come to it yet, and a key that it puts again is visited with the new value. This is what the slice gives for nothing: the scan walks the slice it started with, which later changes replace and never touch, and looks each key up in the map. It covers writes that `visit` makes itself. The store is not safe for concurrent use, so there are no others yet.
- **Each value is read as `Get` reads it**: one `ReadAt` for the record, checked against its checksum. A record that cannot be read or is damaged ends the scan with the error that `Get` would return, which names the file and the offset, after `visit` was called for the keys before it. It is not skipped.
- **`visit` gets copies** of the key and the value, as `Get` and `Keys` return copies.
- **A store from `New`** collects the keys between the bounds from its map and sorts them, on every scan.
- **Measured** on the benchmark store (24 MiB, files in the operating system's cache, keys put in key order): about 1.0 to 1.1 µs for each key with 128-byte values, 1.9 to 2.3 µs with 1,024-byte values and 3.5 to 4.3 µs with 4,096-byte values, the same for a scan of 100 keys as for a scan of them all, so finding the start does not show. A `Get` of a random key took 1.5 to 1.7, 3.8 to 4.5 and 4.1 to 5.8 µs in the same run: a scan costs between half of that and all of it for each key, with the records read in the order of the files. Not profiled.

Not done: a limit, a scan backwards, a scan by prefix, and a shell command.

### The order of the keys

- **The map stays, with a sorted slice of the keys beside it.** `Get`, `Put` and `Open` use the map as before. The slice is built the first time the keys are asked for in order, by sorting them, so a store that never lists its keys pays nothing, and neither does `Open`.
- **Changes to the set of keys wait in a pending list.** Once the slice exists, a put of a new key or a delete adds the key to a small unsorted list; an overwrite changes nothing. The next listing sorts that list and merges it into the slice in one pass. A scan finds its bounds with two binary searches and walks the slice between them.
- **The pending list says which keys to look at, not what happened to them.** Whether a key belongs in the slice is what the map says at the merge, so a key that was deleted and put again, or put and deleted, needs no special case.
- **The merge makes a new slice** and leaves the old one as it was, so that a scan goes on walking the keys it started with.
- **The pending list is bounded.** A key that is put and deleted over and over is noted every time. When the list is 1,024 keys longer than the slice, both are dropped and the next listing sorts from the map again, which by then costs little more than the merge would.
- **Memory.** 16 bytes for each key: the slice holds the same strings as the map. A key that is put again after the slice was made is the exception, because Go's map then keeps the bytes of the new put and the slice those of the old one, so such a key costs its length once more.
- **Not inserted into the slice at each put.** That would shift half the slice on average for every new key, listed or not, and loading keys in random order would be quadratic.
- **Not sorted again for each listing, and not thrown away when a key is added.** A loop of a put and a listing would sort every key each time.
- **The way out is a skip list.** A listing that follows new keys in a large store pays one pass over the whole slice. If that turns out to matter, a skip list takes the place of the slice behind the index type, at the cost of a node for each key and a slower `Open`. The files on disk do not change either way.
- **Measured** on the index alone, with 160,000 keys of 16 bytes, on a busy machine: listing the keys takes 15 to 18 ms where it took 67 to 71 ms, and a new key followed by a listing 17 to 21 ms where it took 62 to 69 ms. What is left is copying every key for the caller of `Keys`. Filling the index and overwriting a key cost what they did.
- **A store from `New`** has no index and still sorts its keys on every call of `Keys`.

## Batches

As built. A batch is a list of puts and deletes that the store takes as one: after `Write` it holds all of them, and after a `Write` that failed, or that the program died in the middle of, none of them.

- **The API.** `var b minikv.Batch`, then `b.Put(key, value)` and `b.Delete(key)` any number of times, then `db.Write(&b)`. `b.Len()` is the number of puts and deletes in it and `b.Reset()` empties it. A batch belongs to no store until it is written, and the store sees nothing of it before `Write`, so there is nothing in memory to take back when a batch is dropped. `Write` leaves the batch as it is: it can be written again, added to, or written to another store.
- **In the order in which they were added.** A later put or delete of a key replaces an earlier one in the same batch. Every one of them is written, also those that a later one replaces.
- **The batch keeps copies** of the keys and values, as the store does, in one buffer that already has the layout of the records.
- **One write.** The records of a batch are ordinary records, each with its own checksum, one after the other, and `Write` hands them to the operating system with a single write call. The index is changed only after that call has succeeded, so a `Write` that fails changes nothing in memory.
- **Two flags mark a batch.** Every record of a batch has bit 1 of its flags set, and the last one has bit 2 as well. That is what lets `Open` tell a whole batch from one whose end is missing. The flags are under the checksum of their record.
  - **Why two flags and not one** that says "more follows": with one, a batch without its end that is followed by an ordinary record reads as a whole batch that ends with that record. With two it reads as what it is, and `Open` fails.
  - **Why no record of its own for the end of a batch**, or one in front with a count: it would be a record that no key points at, which the hint files, the sizes that `Merge` adds up, and the scan would each have to learn about. The flags cost no bytes.
- **A batch of one** is written as the record that a `Put` or a `Delete` writes, without either flag. One record is all there or not at all by its checksum.
- **An empty batch** writes nothing, and `Write` returns no error for it.
- **A batch is never spread over two data files.** It is appended as a record is: if it does not fit in the newest file, the next file is started first, and a batch that is larger than `MaxFileSize` has a file of its own, which is then over the limit. So a batch that was cut short is always at the end of the newest file, the one file that `Open` repairs.
- **`Open` cuts off a batch that is not whole.** A batch at the end of the newest file whose last record is missing, incomplete or fails its checksum is a write that a crash cut short, and `Open` cuts the file where that batch starts. None of its records reach the index: `Open` holds the records of a batch back until it has read the last one. Anywhere else a batch without its end makes `Open` fail. The rules are under Recovery.
- **`Get` reads a record of a batch like any other.** The index points at the record, and the check that `Get` makes allows the batch flags.
- **Hint files and `Merge`** say and keep nothing about batches: see Hint files and Merge.
- **No new format version.** A store in which no batch was written has the files it had before, byte for byte. An earlier build of minikv that opens a store with a batch in it fails at the first record of the batch, with its error for flags that it does not know.
- **A store from `New`** makes the puts and deletes one after the other in its map. Nothing can fail there.
- **Measured** by hand, with 200,000 keys of 16 bytes and values of 16 bytes into one data file: 1.1 to 1.7 µs for each record through `Put`, 0.6 to 0.8 µs in batches of 10, 0.4 to 0.6 µs in batches of 100 and 0.3 to 0.6 µs in batches of 1,000. What a batch saves is a write call for each record.
- **A closed store** fails `Write` with an error that wraps `os.ErrClosed`, also for an empty batch.
- **Synced as a record is**, by the sync mode (see Durability). With `SyncAlways`, `Write` syncs once, when all the records of the batch are written, and a batch whose sync fails is taken out of the file whole. With the default, a batch that `Write` returned for can be gone after a power loss within the next second, whole.

### A write that fails

For all or none to hold, a `Write` that returns an error must not leave a part of its batch in the file. The same goes for `Put` and `Delete`, which share the code.

- **What was written is taken out again.** When the write call fails, the file is truncated to the length it had before the call, and the error is returned. The file and the store are then as they were, and the next write goes where the failed one started.
- **If that fails too, the store takes no more writes.** `Put`, `Delete` and `Write` return an error that says so until the store is closed and opened again. Otherwise the next record would follow the left-over bytes: behind a part of a record it would be a record behind damage, behind the first records of a batch a single record would make `Open` fail, and another batch would be read as the rest of the one that failed. The store still reads. It does not start the next data file either, so the left-over bytes stay at the end of the newest file, where the next `Open` cuts them off like any write that was cut short.
- **Tested by making writes fail**, since nothing here fills a disk: the store calls a function before every append, which only tests set, and that function can make the append fail after any number of bytes and can keep the bytes from being removed. The file interface that is planned for fault injection would take its place.

Not done:

- **A power loss that keeps a later part of a write and not an earlier one.** `Open` relies on a write that was cut short being a start of what was written. If a filesystem keeps a later record of a batch whole and an earlier one not, `Open` finds a good record behind a bad one and fails with its corruption error instead of cutting the batch off. Nothing is lost by that, and cutting the file by hand at the offset in the error repairs it. A number for each batch in its records would tell the two apart, at the cost of a format change.
- **A limit on the size of a batch.** A batch is in memory once, in its own buffer, and goes to the file in one write call.
- **Reads from a batch.** A batch cannot be asked what it holds, and `Get` does not see it before `Write`.
- **A process killed while it writes batches.** The cuts are made by the tests, at every length; no test kills a writer.

## Reading next to a writer

As built. `Open` with `Options.ReadOnly` gives a store that only reads, and that can be open while another program has the store open for writing. The shell has it as `-read-only`. Below, the reader is such a store and the writer is the store that has the lock.

- **No lock, and nothing written.** A reader does not take the lock and never changes anything in the directory: it writes no hint file, does not repair the newest data file, removes no left-over temporary file and makes no `LOCK` file. The directory must be there. Any number of readers can be open at once, next to one writer or none, in other programs or in the one that writes.
- **Writes are refused.** `Put`, `Delete`, `Write` and `Merge` fail with `ErrReadOnly`.
- **A reader shows what is in the files at the time of each read**, not what was in them when it was opened. `Get`, `Keys` and `Scan` each begin with a look at what the writer has done since the last one. A reader that kept to the state it was opened on would be of little use in a shell that stays open, and its reads would start to fail at the writer's first merge.
- **Following the writer.** The writer only appends, to the newest data file, and starts the file with the next number when that one is full. So the reader keeps the newest file that it knows open and remembers how far it has read it. A look reads what was appended since, and then tries to open the file with the next number. If that file is there, the one before it is complete: the reader reads the rest of it, goes on to the next, and looks again from there.
- **A directory without a data file is an empty store.** A read-only `Open` succeeds there, `Get` finds nothing, and the reader makes no file. Each look then lists the directory, and when it holds a data file the reader reads the store as an `Open` would and follows the writer from there. It lists the directory and does not wait for `000001.data`, because the first data file of a store that was merged can have any number, and such a store may be copied there. A directory that does not exist is still an error: the reader does not make it, and a path that was mistyped would otherwise read as an empty store for good. A store whose data files are all removed behind a reader is an empty store to it again.
- **Only whole records and whole batches.** The end of the newest file may be a write that the writer is in the middle of. A reader leaves a last record that is incomplete, and a batch without its end, where they are: they are not shown, they are not an error, and the next look tries again. So a reader shows a record once the operating system has all of it, and a batch whole or not at all. This relies on the operating system showing a write in progress as a start of its bytes: the size of the file never covers bytes that are not there yet.
- **After a merge the reader reads the whole store again**, as `Open` does, from the hint files where they are good. A merge gives older data files other content under the same names and removes others, so the places that the reader's index has are no longer right.
  - **How it notices.** In every look, the reader makes one `Stat` of the data file that had the lowest number when it last read them all. A merge that changes anything replaces or removes every data file but the writer's newest, lowest number first, so that file tells of any merge.
  - **After it has opened the next file, not before.** If the lowest file is still what it was at that moment, no file with a higher number had been touched when the next file was opened, so that file is the one that the writer started and not a merged file with its number. A merged file read as if it followed the reader's newest file would lack the deletes that the old file of that number held.
  - **A file is told from another by what the system says identifies it, and by its size and the time of its last change.** The first alone is not enough: a file that a merge removes gives its place on the disk to a later one, and after two merges the first data file can be on the place of the file that the reader saw before both. The size and the time of a data file that is no longer written do not change.
- **A merge between the look and the read** is the case that is left. `Get` then finds a record that is not where the index says it is, or no file. If the data files are no longer the ones that the reader read, it reads the store again and looks the key up once more, up to 20 times. If they are the same files, the record is damaged, and `Get` returns the error that it returns in any store.
- **A record that is where the index says it is, is the right one**, also in a file that a merge has written since. `Get` checks that the record is a put of the key with the length that the index has. A merged file holds no other put of a key than its latest, and whatever was written after the merge is in files that the reader has read to their end.
- **Reading everything while a merge runs.** The files of a store are a whole store after every step of a merge, but a reader that read one file as it was before a step and another as it was after could bring a deleted key back: the first with the key, the second without its delete. So the reader notes what the data files are before it reads them, and checks them again when it has read them all. If one was replaced, removed or added, it reads again, after a pause, up to 40 times over about three seconds. After that `Open`, or the `Get` that needed it, fails with an error that says that the files kept changing.
- **What a scan sees.** `Scan` looks once, at its start, and visits the keys of that moment. Without a merge the values are of that moment too, so a scan shows a batch whole. A value whose record a merge moved during the scan is read after the store has been read again, and can be newer than the others.
- **Damage.** A read-only `Open` fails where `Open` fails, and leaves what `Open` would repair. A damaged record that the reader comes to while it follows the writer is an error of that `Get` or `Scan` and of every one after it. So is a data file that still ends in half a record, or in a batch without its end, when the file with the next number is there: the writer starts a file only when the one before is complete. `Keys` has no error to return: it lists the keys of the last look that worked.
- **Files that a merge removed** stay on the disk while a reader has them open, which is until its next look.
- **Memory.** A reader has an index of its own, the size of the writer's.
- **Measured** with 100,000 keys of 16 bytes and values of 16 bytes in data files of 1 MiB, in the operating system's cache: a `Get` takes 5.6 to 6.2 µs in a reader and 1.4 to 1.9 µs in the writer, also while the writer puts. The difference is the look, three system calls when there is nothing new: one for the size of the newest file, one that finds no next file, one for the lowest file. They take 0.9 to 1.7 µs each on this machine. A read-only `Open` of that store takes 32 to 40 ms. Reading the store again after a merge does the same work, and was not timed on its own.

Tested mostly with a writer and a reader in one program, since a reader needs no lock: a reader is compared with the writer after every write of the model test, with merges and reopens of the writer in between; at every step of a merge; with a merge and a rollover made to happen at the worst moments of a look, through functions that only tests set; and while a second goroutine writes and merges. One test has the writer in another program, which holds the lock, starts new data files and merges: the reader is compared after each of its rounds, and then reads while it writes without waiting, where every scan must be the store of one moment and no get may fail or go back.

Not done:

- **A damaged length at the end of the newest file.** To a reader, a last record whose length takes it past the end of the file is a write in progress. If it is damage, the reader does not get past it for as long as that file is the newest: it shows nothing that the writer writes behind it, and reports nothing. `Open` for writing searches for a good record behind such a record; a reader does not.
- **A look for every read.** There is no way to look less often, and none to ask for a look.
- **Several goroutines on one store.** A store is still not safe for use from more than one goroutine, a reader included. Each goroutine can open a reader of its own, at the cost of an index each.
- **Other systems and filesystems.** A reader relies on files that can be told apart, on files that can be replaced while they are open, and on a file size that covers only bytes that are there. Only ext4 on Linux was run. On Windows a file that is open cannot be replaced or removed as a rule, so the writer's merge would probably fail while a reader has one open.
- **A writer that is killed in the middle of a write** with a reader open. The test with two programs kills the writer between two writes; what a reader makes of a write that was cut short is tested on files that the tests cut.
- **Two shells** were run by hand, one that writes and one with `-read-only`, both open at once. The shell tests start the read-only shell next to a store that the test itself has open.

## Durability

- `Put`, `Delete` and `Write` hand their records to the OS before returning, with no buffering inside minikv. A crash of the program therefore loses nothing; only power loss or a kernel crash can lose writes that were not yet synced.
- A write that the operating system refuses, as on a full disk, leaves nothing in the file: see Batches, A write that fails.
- One sync option with three settings, `Options.Sync`. As built:
  - **`SyncInterval`** (the default and the zero value, 1 second): a background fsync of the newest data file once a second. Power loss costs at most about the last second of writes.
  - **`SyncAlways`**: fsync before `Put`, `Delete` and `Write` return. `Write` syncs once for its whole batch, so a batch is the way to pay for one sync with many records.
  - **`SyncNever`**: leave it to the OS.
- Closing the store and rolling over to a new file sync in every mode, and so does `Merge` before it drops anything. A file that is no longer the newest was synced when it was closed and is never synced again.
- **The background sync is a goroutine** that `Open` starts and `Close` ends, and the only one of a store besides the caller's. Once a second it syncs the newest file if a record was appended since the last sync began; a store that is not written to is not synced. A write does not wait for a sync that is under way: an append takes no lock. What the two goroutines share is behind one mutex, which is held for a sync and while the next data file is started, so the sync never has a file that was closed under it. A record that is appended while a sync runs counts as not synced, and is in the next one.
- **The interval is fixed** at one second. A write waits for its sync at most that long, plus the time the sync takes.
- **A sync that fails stops the store.** `Put`, `Delete` and `Write` return its error from then on, a `Merge` that has anything to drop too, and `Close`, until the store is closed and opened again. It still reads. After a sync that failed, nothing says how much of what was written since the sync before it is on disk, and the operating system may report the next sync as good without having written those bytes, so a store that went on could end up with a gap in the middle of a data file. This holds for every sync of the newest file: in the background, after a write with `SyncAlways`, at rollover and in `Merge`.
  - **In the background**, the writes that the sync was for have already returned without an error. They stay in the store and in the file. The next `Put`, `Delete` or `Write` returns the error, and so does `Close`, also when no write came in between.
  - **With `SyncAlways`**, the write that the sync was for returns the error and counts as failed: its record is taken out of the file again, as after a write that fails (see Batches), and the store holds what it held.
- **A store that is open for reading only** syncs nothing, whatever `Options.Sync` says, and a store from `New` has nothing to sync.

Not done:

- **`Sync()`**, to ask for a sync in any mode. With `SyncNever` a program has no way to ask for one short of `Close`.
- **A sync of the directory after a data file is created** (see Open). With `SyncAlways`, the records in a data file that was just started are synced, but that the new file is still in the directory after a power loss is left to the filesystem.
- **Another interval than one second**, and a flag for the sync mode in the shell, which uses the default.
- **A record whose sync failed and that cannot be taken out of the file again**, with `SyncAlways`, stays there. The write has returned an error, and the next `Open` finds the record. Not tested: nothing here makes a truncate fail on its own.
- **`Close` does not try once more** in a store that a failed sync stopped. It returns that error and closes the files.
- **The fsync calls are not seen by a test.** The tests count the syncs through a function that the store calls before each one, which only tests set, and make them fail through it. The calls themselves were counted by hand with `strace`.

The default is not fsync on every write because of its cost. Appending 128-byte records on this machine (2026-12-07):

| Policy | Writes per second |
|---|---|
| fsync every write | about 700 |
| fsync every 100 writes | about 53,000 |
| fsync every 1,000 writes | about 260,000 |
| never fsync | about 1,200,000 |

## Recovery

On open, the index is rebuilt from the data files in number order. These rules are for a data file that `Open` scans: the newest one, and every older one without a hint file it can use. What `Open` does with a hint file, and what it then no longer sees, is under Hint files.

- **A bad or incomplete record at the tail of the newest file** is a torn write. The file is truncated there and the store opens. A record that only seems to be at the tail, because one of its lengths is damaged, is not one: see below.
- **A batch at the tail of the newest file that is not whole** is a torn write too, and all of it goes: the file is truncated where the batch starts.
- **A bad checksum anywhere else** is corruption. `Open` returns an error naming the file and offset, and does not drop data silently.

As built: `Open` reads every data file that it scans from start to end, in number order, checks every checksum, and replays every put and tombstone into the index. It reads the values to check them but does not keep them. The two rules above come out as follows. Only the newest file is ever repaired. In an older file, a record that is cut short, a last record that fails its checksum, and a missing or incomplete file header all make `Open` fail.

- **Torn write, cut off:** the last record runs past the end of the file (its header is incomplete, or its lengths ask for more bytes than are left), or it ends exactly at the end of the file and fails its checksum. And no good record follows it, which is the next point.
- **Torn batch, cut off whole:** the good records before such a last record are records of a batch that has not ended, or the file ends with good records of a batch and none of them ends it. `Open` cuts the file at the first record of that batch, which may be several records before the one that is bad. That includes a file that ends exactly between two records of a batch: for single records such a cut cannot be told from a store that stopped there, for a batch it can.
- **A batch without its end and with a record behind it that is not one of its own** is refused: `Open` fails with the offsets of the batch and of that record, in any file. A write that was cut short is the last thing in its file, and a store that could not remove a failed write stops writing, so only damage or another program leaves this.
- **A batch without its end at the end of an older file** makes `Open` fail, as a record that is cut short does there.
- **A record that seems to reach the end of the file is not cut off while a good record follows it.** A damaged length can make a record in the middle of the file ask for more bytes than are left, or for exactly as many, and then it looks like a torn write with every record after it as a part of it. So before it cuts anything off, `Open` looks in the bytes after the start of the bad record for a record that is whole, has a good checksum and has flags this version knows. A torn write is the last thing in its file, so nothing of that kind follows it. If there is one, `Open` fails with `corrupt record at offset ...: ... a good record follows it at offset ...` and leaves the file alone.
  - **Every offset is tried as the start of a record**, since the damaged length is what would have said where the next record starts. An offset whose flags are not flags or whose lengths do not fit in the file is skipped without a checksum, and in text and in random bytes that is nearly every offset: 30 MiB of either take under 0.1 s.
  - **The search has a limit: 4 GiB of bytes checksummed**, a second or two. Values that are mostly zeros reach it, such as megabytes of small four-byte numbers. About every other offset in them looks like a header with lengths that fit, some with megabytes to checksum, and without a limit `Open` could be at it for hours.
  - **At the limit, `Open` looks for a good record that ends where the file ends** instead. That is what the last record is in a file with damage further up and nothing else wrong, and hardly any offset has lengths that add up to it, so this is quick whatever the bytes are. Damage in one place is therefore found in any data. With 30 MiB of zeros or of four-byte numbers behind the bad record, `Open` took 0.8 to 3.4 s, for a torn write and for damage alike.
  - **Only the newest file is searched.** In an older file a bad last record makes `Open` fail as it is.
- **Corruption, `Open` fails:** a record fails its checksum and more bytes follow it. The file is not changed.
- **Also refused, wherever it is:** a record with a correct checksum but a flag this version does not know, or a tombstone that carries a value. Only another version or another program can have written it.
- Lengths are checked against the size of the file before any memory is allocated for the record.

Cases the scan cannot get right with the current format:

- **A damaged length that points past the end, with no good record behind it that `Open` finds,** still looks like a torn write and is cut off, with whatever follows it. That is left in three cases. The damaged record is the last one: only that record is lost, as with a torn write. Every record after it is damaged too. Or the search reached its limit and the file does not end with a good record, because it has a torn write or more damage at its end as well; that takes megabytes of mostly zeros behind the damaged length. A second checksum over the record header alone would settle all three, at the cost of a format change.
- **A torn write with a whole good record among its bytes** makes `Open` fail where it should cut the write off. That takes a value that holds the bytes of a minikv record, such as a value that is a copy of a data file. The error names the offset of the torn record, and cutting the file to that length by hand repairs it.
- **A tail of zeros longer than one record header**, which some filesystems leave after a power loss when the file was extended but the data never reached the disk, is reported as corruption rather than cut off, because bytes follow the bad record. `Open` fails; nothing is lost, but the file needs fixing by hand.
- **An older file cut exactly on a record boundary** looks complete. `Open` succeeds, and the records after the cut are missing without an error. A cut anywhere inside a record or inside the file header is caught. Nothing in the format says how many records or bytes a finished file should hold; a record count, length or checksum for each closed file would. The hint file written at rollover records the size of its data file, and `Open` fails when the data file is shorter than that, wherever the cut is. The gap is left only for an older file that has no hint file. In the newest file the same cut cannot be told from a store that simply stopped there, so this is only about older files.

## Verify

As built. `Verify` reads every record in every data file of the store and checks it as `Open` checks the records that it scans: the checksum, the flags, no value in a delete. It returns the number of files and of good records, and every part of the files that is not a good record, with the file, the offset, the size, what is wrong, and the keys whose values are in it. The shell has it as `verify`. It is there because `Open` takes the keys of a full data file from its hint file and no longer reads the records, see Hint files.

- **Every record, not every key.** A record that the store no longer reads, a value that was replaced or the record of a delete, is checked too. Damage there loses nothing today, but an `Open` without the hint file would fail on it. Such a part is reported without keys.
- **Which keys are lost** comes from the index: a key whose record starts inside a damaged part. Those are the keys that `Get` fails for, and the test that flips every byte checks one against the other.
- **Where a damaged record ends** is not always known, since its lengths may be what is damaged. They are taken to be right if the index has a record of that key and size there, if the file ends where they say, or if a good record starts where they say. Otherwise the part runs to the next good record, found by the search that `Open` uses to tell damage from a torn write, and no further than the next record that the index has. So two damaged records that follow each other and that the store no longer reads are reported as one part.
- **A record that is good but not where the store has it** is found as well: every key of the index must have been seen as a good record at its place. Keys that were not, and that are in no damaged part, are read one by one and reported with the place where the store looks for them. A hint file that is whole and wrong leads to that, and so does an older file that is cut short while the store is open.
- **A file whose header is damaged or that is gone** while the store is open is one part, with every key that the store reads from it.
- **The newest file is read as far as the store has written it.** What a write that failed left behind it, when it could not be removed, is not read, and neither is a newest file whose header is still to be written: it has no record.
- **Nothing is changed or repaired.** Damage is not an error of `Verify`; the error is for a store that is closed or a file that cannot be read.
- **In a reader** (see Reading next to a writer), `Verify` first looks at what the writer has done. If it finds damage and the files are no longer the ones that the reader read, a merge may have moved them under it, so it reads the store again and starts over, up to 20 times. If the store cannot be read again because of the damage, what was found stands. A last record of the newest file that is not whole is a write in progress to a reader and not reported; the writer's own `Verify` reports it.
- **Measured** on this machine, which was not idle: 110,000 records of 16-byte keys and values in five data files of 1 MiB, in the operating system's cache, take 20 to 40 ms, and 550,000 records in 24 files take 167 to 213 ms. A `Scan` of all the values of those stores took 100 and 700 ms.

Not done:

- **The hint files are not checked.** `Open` checks each one against its own checksum and reads the data file where that fails.
- **A data file that is gone and that the store read no key from** is not missed: nothing says that it was there. A data file that was removed while the store was closed is not missed either: `Open` ignores its hint file, the store opens without the keys of that file, and a key whose delete was in it is back.
- **Batches are not checked as batches**: a batch without its end, which `Open` fails on in a file without a hint, is good records to `Verify`.
- **No repair**, and no way to verify a part of the store or to stop early.
- **A damaged record whose value holds the bytes of a good record**, with a length that is damaged too, should end at that inner record, which is then counted as one. Not tested; with its lengths intact it is one part, which is.

## Repository layout

The library is package `minikv` at the repository root. The shell lives in `cmd/minikv` and uses only the public API.

```
minikv/
  go.mod              module minikv
  db.go               Open, Close, Get, Put, Delete, Keys, Scan
  sync.go             the sync modes, and the sync in the background
  batch.go            Batch, and Write, which makes its puts and deletes as one
  readonly.go         a store that is open for reading only, next to a writer
  options.go          directory, sync mode, max file size
  record.go           record encoding and checksum
  datafile.go         numbered files, file header, append and read
  index.go            in-memory key → location map
  recover.go          startup scan, truncating a torn tail
  hint.go             hint file layout, writing one for a closed data file
  merge.go            Merge: rewriting the older data files
  verify.go           Verify: reading every record and reporting the bad ones
  lock.go             directory lock: the LOCK file, ErrLocked
  version.go          Version, the version of minikv
  lock_flock.go       the lock itself, where the system has flock
  lock_other.go       no lock, everywhere else
  *_test.go
  cmd/minikv/
    main.go           flags, opens the store, starts the shell
    shell.go          the loop that reads commands, the batch that is open, and the text of help
    shell_test.go
```

One package with unexported helpers is enough at this size. Split into `internal/` packages only if it grows.

## Shell

An interactive shell from the first version, started by `minikv -dir <path>`. The directory is created if it does not exist. Without `-dir` the shell runs on an in-memory store and says so in its banner; that mode goes away if the in-memory `New()` does.

- **Commands:** `put <key> <value>`, `get <key>`, `delete <key>`, `keys`, `help`, `exit`. For `put`, the value is the rest of the line, so it can contain spaces. `keys` prints every key in the store, one per line. As built, there is no `exit`: Ctrl-D leaves the shell.
- **`help`** writes a line or two for every command, in the order `put`, `get`, `delete`, `keys`, `batch`, `write`, `cancel`, `verify`, `help`, and how to leave. In a shell with `-read-only` it adds that `put`, `delete` and `batch` are refused; it finds that out as `batch` does. The banner and the answer to an unknown command name the commands on one line, and end in `help`.
- **`-version` and `-h`.** `minikv -version` prints `minikv 1.0.0` and opens no store. `minikv -h` prints the version, the usage text with the flags, and the list that `help` writes, on the error output as the flag package does. After a wrong argument only the usage text follows the message. The version is the constant `Version` of the library; the banner does not show it. It is not the version of the format on disk, which stays 1.
- **`verify`** reads every record of the store and writes two lines for every part that is bad: where it is and what is wrong, and which values are in it, at most ten keys by name. A last line sums up, and starts with `OK` when nothing is wrong. It works in a shell with `-read-only` and in a batch. See Verify.
- **`batch`, `write` and `cancel`.** As built, and not in the first plan. After `batch`, the shell keeps each `put` and `delete` in a batch of the library and answers `kept` with their number, where it answers `OK` for one that is in the store. `write` hands the batch to `Write`, which makes all of them or none, and `cancel` drops it.
  - **Lines, not one line.** A `put` takes the rest of its line as the value, so several of them do not fit on one line without a sign that no value could then contain.
  - **The store does not have a batch before `write`**, so `get` and `keys` in between show the store without it: the library has no reads from a batch.
  - **A batch that is open when the input ends is not written**, and the shell says how many puts and deletes that were. A script that was cut short must not be made in part, which is what a batch is for. The exit status stays 0, as after any command that did not do what it was asked.
  - **A `write` that fails keeps the batch**, as `Write` leaves a `Batch` as it is: `write` tries again, `cancel` drops it.
  - **`batch` is refused where a write would be**, in a shell with `-read-only`: the shell writes an empty batch, which changes nothing, to find out.
  - **The prompt is `batch> `** until `write` or `cancel`.
  - `write` and `cancel` without a batch, and `batch` in a batch, are answered with what to do instead. The shell has no command for a merge or a scan yet.
- **Input and output** go through an `io.Reader` and `io.Writer`, so tests can feed a script and piped input works (`echo "put a 1" | minikv -dir data`). There is no separate one-shot mode.
- **Prompt** shown only when stdin is a terminal.
- **Banner** shown only when stdin is a terminal too. For a store in a directory it says how many keys the store holds, and the shell counts them only when it shows the banner: the count comes from `Keys`, which sorts and copies every key. On a store of 200,000 keys that was about 70 ms of a start of about 180 ms, which a script that starts a shell for each command paid every time.
- **No line editing or history.** The standard library has no readline.
- **Exit:** Ctrl-D and Ctrl-C both close the store cleanly, which syncs it. As built, only Ctrl-D does: Ctrl-C ends the process without `Close`. Nothing is lost by that, because every `put` and `delete` is already with the OS when its `OK` is printed; only the final sync is skipped.
- **Exit status:** 0 after a normal end, 1 when the store cannot be opened or closed or the shell cannot read or write, 2 for bad arguments.
- **One shell for each directory.** A shell that is started on a directory that another shell or program has open does not start: it says in one line that the store is already open and where, and that `-read-only` starts a shell that reads it, and ends with status 1. See Lock file.
- **`-read-only`** starts a shell that only reads, on a directory that must be there, also while another shell or program has that store open, and also before there is a store in it. `get` and `keys` show what the other one has written by then; `put` and `delete` answer that the store is open for reading only. It needs `-dir` and does not go with `-max-file-size`. See Reading next to a writer.

The shell holds the store open for a long time, so between operations it relies on the sync interval, which is the default sync mode of the library (see Durability; the shell has no flag for another), and a second shell on the same directory is refused by the lock unless it is started with `-read-only`.

## Testing

There is no Bitcask to compare against and no test libraries. The reference for correct behaviour is a Go `map`. Everything uses `testing`, built-in fuzzing and the race detector. Test data goes in `t.TempDir()` and stays small.

1. **Model test against a map (the main test).** Long random sequences of put, get, delete and close-and-reopen run against both minikv and a `map[string][]byte`, compared after every step. A fixed seed makes failures reproducible; `go test -fuzz` can generate sequences too. Merge is in it as well: a second run of the model test merges, reopens, or does both at the moments at which the first only reopens.
2. **Torn-write test.** Write a small log, truncate the newest file at every possible byte length, and reopen each time. The store must open and contain exactly the records completely written before the cut. A second log has batches in it, and of a batch that is cut anywhere nothing may be left.
3. **Kill test.** A child process writes keys and reports each one after `Put` returns. It is killed with SIGKILL at a random moment; after reopening, every reported key must be present. The test binary re-runs itself as the child.
4. **Format tests.** Encoded records and file headers compared against bytes written by hand in the test; a fuzzed decoder that must never panic; a clear error for a wrong magic number or unknown version.
5. **Smaller tests.** Rollover with a maximum file size of a few hundred bytes; a second `Open` on the same directory refused; concurrent readers with a writer under `-race`; scripted shell sessions.
6. **Benchmarks** for put, get and startup time.

File access goes through a small internal interface so tests can count sync calls and inject write errors such as a full disk.

Not testable here:

- Real power loss. Truncation simulates a lost tail, and the merge test simulates renames and removes that were not synced, but neither a disk or filesystem that lies about what it has written.
- Compatibility with real Bitcask, which is not a goal.

## Open

- **Limits and defaults:** maximum key and value sizes below the 4 GiB − 1 that the record format allows, and whether an empty key is allowed. The default maximum file size is 64 MiB.
- **Durable file creation:** the directory is not synced after a data file is created, so after a power loss a new file can be missing altogether. The same goes for the rename of a hint file. The sync modes are built and did not bring this: they sync the newest data file, not the directory. `Merge` is the one place that syncs the directory so far.
- **Durability:** an explicit `Sync()`, whether the interval can be set, a flag for the sync mode in the shell, and whether a store that a failed sync stopped should have a way back short of opening it again. See Durability.
- **Hint files:** how a hint file that could not be written is reported, since the write that caused it succeeds; whether the hint is written in the background; and the items under Hint files, Still to do.
- **Recovery gaps:** whether to add a checksum over the record header, for the damaged lengths that the search for a good record does not catch and for the torn write that it takes for damage; whether a tail of zeros should be cut off instead of failing `Open`; and how to notice an older file without a hint file that was cut exactly on a record boundary. All are described under Recovery.
- **Tombstones for missing keys:** whether `Delete` skips the tombstone when the key is not in the store, now that `Open` reads the file back.
- **Compaction:** what triggers `Merge`, how a crash in the middle is recovered, whether a merge that would gain little is skipped (one that would gain nothing is, see Merge), and how reads and writes go on while it runs. How the merged files are numbered is settled, see Merge.
- **Range scans:** a limit, a scan backwards and a scan by prefix, and what a scan sees of writes from another goroutine once the store allows them. How the keys are kept in order and the scan API, a callback with the end key left out, are settled, see Range scans.
- **The library API in detail.** Settled: keys and values are `[]byte`, `Get` returns `ErrNotFound` for a missing key, deleting a missing key succeeds, and `Keys` lists every key in byte order. `Open(dir string, options *Options) (*DB, error)` creates the directory if it is missing; `nil` options and the zero value of each field mean the default. Still open: the other error values (the errors from `Open` and `Put`, and from `Get` for a record that is damaged or cannot be read, are plain messages so far), what a store does after `Close` (as built, `Put`, `Get` and `Delete` fail with an error that wraps `os.ErrClosed`, and `Keys` still lists the keys), and whether the in-memory `New()` stays.
- **Reading next to a writer:** whether a reader should look less often than at every read, and how; and the search for a good record behind a last record that is not whole, which a reader does not make. See Reading next to a writer.
- **Reads and concurrency:** `Get` opens and closes the handles of older files as it goes, so it changes the store's state. When the store becomes safe for concurrent readers, that set of handles needs its own lock, and a handle must not be closed while another reader uses it. `Keys` changes the store's state too, since it brings the sorted keys of the index up to date, and needs the same care.
- **Batches:** a number for each batch in its records, for a power loss that keeps a later part of a write and not an earlier one; and a limit on the size of a batch. What a batch is on disk and what `Open` does with one that is not whole are settled, see Batches.
- **Shell input:** whether the shell needs a way to type a key that contains spaces, or a value that is empty or starts or ends with a space.
