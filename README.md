# minikv 1.0.0

A small embedded key-value store in Go that keeps its data in an append-only log, in the spirit of Bitcask, with an interactive shell on top. It is a library, package `minikv`, and a command, `minikv`; there is no server. It uses the Go standard library and nothing else.

A store from `minikv.Open(dir, nil)` appends a record to `dir/000001.data` for every put and delete, starts `000002.data` and so on when a file is full, and reads the files back when the directory is opened again, so it holds what earlier sessions left. Only the keys are kept in memory, each with the place of its record in the files; a get reads the value from the file. The file format is in [DESIGN.md](DESIGN.md), what was built and what was left out is in [FEATURES.md](FEATURES.md), and [CHANGELOG.md](CHANGELOG.md) has the history.

- [The shell](#the-shell): flags, commands, a session
- [The library](#the-library): every function, type, option and error
- [What is in the directory](#what-is-in-the-directory): the files, crashes and power loss, merging
- [What 1.0.0 does not do](#what-100-does-not-do)

## Build

It needs Go 1.27 or later.

    go build -o bin/minikv ./cmd/minikv
    ./bin/minikv -dir data
    go test ./...

`minikv -version` prints `minikv 1.0.0`. In a program it is the constant `minikv.Version`.

## The shell

    ./bin/minikv -dir data

`-dir` names the directory that holds the store; it is created if it does not exist. What you put is saved as you go and is there the next time the shell is started on the same directory. Without `-dir` the store is in memory only and the data is gone when the shell ends.

| Flag | What it does |
|---|---|
| `-dir <path>` | Keep the store in this directory, which is created if it does not exist. Without it the store is in memory only. |
| `-max-file-size <bytes>` | Start the next data file when a record would take the newest one past this size. The default is 67108864, which is 64 MiB. It needs `-dir`, must be at least 1, and does not go with `-read-only`. |
| `-read-only` | Only read the store in the directory, which must be there, also while another shell or program has it open. It needs `-dir`. |
| `-version` | Print `minikv 1.0.0` and leave. |
| `-h` | Print the version, the flags and the commands, and leave. |

The shell ends with status 0 after a normal end, 1 when the store cannot be opened or closed or the shell cannot read its input or write its output, and 2 for arguments that it does not take.

### Commands

The shell reads one command per line.

| Command | What it does | It answers |
|---|---|---|
| `put <key> <value>` | Store the value under the key, in place of the one that is there. The key is one word; the value is the rest of the line, so it can contain blanks. | `OK` |
| `get <key>` | Show the value of the key. | the value, or `key not found: <key>` |
| `delete <key>` | Remove the key and its value. A key that is not there is not an error. | `OK` |
| `keys` | List every key, in byte order. | one key on a line, and nothing for an empty store |
| `batch` | Start a batch. Every `put` and `delete` after it is kept and not made, until `write` or `cancel`. | `batch started: ...` |
| `write` | Make the puts and deletes of the batch as one, all of them or none, and end the batch. If it fails, the batch is kept. | `OK, 2 written as one` |
| `cancel` | Drop the batch. | `batch dropped, 2 not written` |
| `verify` | Read every record in the data files and check it against its checksum. | `OK, ...`, or two lines for every bad part and a line that sums up |
| `help` | Show the list of commands. | the list below |

Ctrl-D, or the end of the input, leaves the shell. A command that fails is answered with `error:` and what went wrong, a command with the wrong number of words with its usage, and anything else with `unknown command` and the list of commands; the shell carries on after each.

`help` writes this:

```
  put <key> <value>  store the value under the key, in place of the one that
                     is there. The key is one word and the value is the rest
                     of the line, without the blanks around it.
  get <key>          show the value of the key
  delete <key>       remove the key and its value
  keys               list every key, in byte order, one on a line
  batch              start a batch: every put and delete after it is kept and
                     not made, and get and keys show the store without them
  write              make the puts and deletes of the batch as one, all of
                     them or none, and end the batch
  cancel             drop the batch
  verify             read every record in the data files, check it against its
                     checksum, and say which values are lost with a bad one
  help               show this list
Ctrl-D, or the end of the input, leaves the shell. A batch that is still open
then is not written.
```

### A session

    > put greeting hello world
    OK
    > get greeting
    hello world
    > put colour blue
    OK
    > keys
    colour
    greeting
    > delete greeting
    OK
    > get greeting
    key not found: greeting

Start it again on the same directory and `colour` is still there:

    > get colour
    blue

Input can also be piped in, and then no prompt and no banner is printed:

    printf 'put a 1\nget a\n' | ./bin/minikv -dir data

### A batch

A batch is a few puts and deletes that the store takes as one, all of them or none. `batch` starts one. Each `put` and `delete` after it is kept and not made, until `write` makes them all as one or `cancel` drops them; `get` and `keys` in between show the store without them. A batch that is still open when the shell ends is not written.

    > put alice 100
    OK
    > batch
    batch started: put and delete are kept until write, cancel drops them
    batch> put alice 90
    kept, 1 in the batch
    batch> put bob 110
    kept, 2 in the batch
    batch> get alice
    100
    batch> write
    OK, 2 written as one
    > get alice
    90

### Two shells on one directory

Only one shell or program can have a directory open for writing at a time. A second one that is started on it says that the store is already open and stops with status 1, unless it only reads:

    ./bin/minikv -dir data -read-only

A shell with `-read-only` can be started while another shell or program has the store open, and as many of them as you like. `get` and `keys` show what the other one has written by then, also what it writes after the read-only shell was started, and `put`, `delete` and `batch` are refused. It changes nothing in the directory, which must be there. If the directory holds no store yet, the shell starts on an empty one and shows what another shell puts there later.

### Checking the store

`verify` reads every record in the data files and checks it against its checksum. The shell starts without doing that: for a data file that is full it reads the hint file, so a record that went bad on the disk is otherwise only noticed by the `get` that reads it.

    > verify
    OK, 7 records in 2 data files, all good

With a damaged record, it says where the record is and which value is lost with it:

    > verify
    bad: data/000001.data, 25 bytes at offset 20: its checksum is 345673a0, but its bytes give 2b434305
         the value of b is in it and cannot be read
    1 bad part, 1 value cannot be read; 6 records in 2 data files are good

It repairs nothing.

## The library

The package is `minikv`, at the root of this module, which is also called `minikv`.

    package main

    import (
    	"errors"
    	"fmt"
    	"log"

    	"minikv"
    )

    func main() {
    	db, err := minikv.Open("data", nil)
    	if err != nil {
    		log.Fatal(err)
    	}
    	defer db.Close()

    	if err := db.Put([]byte("colour"), []byte("blue")); err != nil {
    		log.Fatal(err)
    	}
    	value, err := db.Get([]byte("colour"))
    	if errors.Is(err, minikv.ErrNotFound) {
    		fmt.Println("no colour")
    	} else if err != nil {
    		log.Fatal(err)
    	} else {
    		fmt.Printf("colour is %s\n", value)
    	}
    }

Keys and values are `[]byte`. The store keeps its own copies of what it is given, and what it returns are copies that the caller may change. `go doc minikv` has the full text for each name below.

### Opening and closing

| Name | What it does |
|---|---|
| `Open(dir string, options *Options) (*DB, error)` | Returns the store in the directory, which is created if it does not exist. `nil` options ask for the default of every setting. It takes the lock on the directory, reads the files, removes a write at the end of the newest file that a crash cut short, and fails if a file it reads is damaged anywhere else. |
| `New() *DB` | Returns an empty store that lives in memory only. It has no files: `Close` and `Merge` do nothing there, and `Verify` finds nothing. |
| `DB` | A store, from `Open` or `New`. One goroutine may use it at a time. |
| `DB.Close() error` | Syncs the newest data file, closes the files and gives up the lock. The store must not be used afterwards: `Put`, `Get`, `Delete`, `Write`, `Scan`, `Merge` and `Verify` then fail with an error that wraps `os.ErrClosed`. |
| `Version` | The version of minikv, the string `1.0.0`. |

### Options

The settings of `Open`. The zero value of each field asks for its default.

| Name | What it does |
|---|---|
| `Options` | The settings, passed to `Open` as a pointer: `&minikv.Options{MaxFileSize: 1 << 20}`. |
| `Options.MaxFileSize int64` | The size in bytes that a data file may reach before the next one is started. Zero means `DefaultMaxFileSize`. A record that is larger than the limit gets a file of its own. The limit is not stored: a store can be opened with another one each time. |
| `DefaultMaxFileSize` | 64 MiB. |
| `Options.Sync SyncMode` | When the records that were written are synced to disk, so that a power loss cannot take them. See below. |
| `SyncMode` | The type of `Options.Sync`. |
| `SyncInterval` | Sync once a second, in the background. The default: a power loss costs at most about the last second of writes. |
| `SyncAlways` | Sync before `Put`, `Delete` and `Write` return, once for each call. A sync takes a millisecond or more; a batch pays for one with many records. |
| `SyncNever` | Leave it to the operating system. |
| `Options.ReadOnly bool` | Open the store for reading only, next to a program that has it open for writing, or to none. `Open` then takes no lock and changes nothing in the directory, which must exist. Every `Get`, `Keys` and `Scan` shows what the other program has written by then, a batch whole or not at all. |

In every sync mode a data file is synced when it is full, and `Close` syncs. A program that crashes loses nothing in any mode, since every write is with the operating system when it returns; the modes are about a power loss or a crash of the system. If a sync fails, the store takes no more writes until it is closed and opened again: `Put`, `Delete`, `Write` and `Close` return the error, and reads still work.

### Reading and writing

| Name | What it does |
|---|---|
| `DB.Put(key, value []byte) error` | Stores the value under the key, in place of the one that is there. If it returns an error, the store holds what it held. |
| `DB.Get(key []byte) ([]byte, error)` | Returns the value of the key, or `ErrNotFound`. It reads the record from its data file and checks it against its checksum; a record that is damaged is an error that names the file and the offset. |
| `DB.Delete(key []byte) error` | Removes the key and its value. A key that is not in the store is not an error. |
| `DB.Keys() [][]byte` | Returns every key, in byte order. |
| `DB.Scan(start, end []byte, visit func(key, value []byte) bool) error` | Calls `visit` with each key from `start` up to, but not including, `end`, in byte order, together with its value. An empty or nil bound means no bound on that side, and `visit` returns false to stop early. `visit` may use the store. |

### Batches

A batch is a few puts and deletes that the store takes as one, all of them or none:

    var b minikv.Batch
    b.Put([]byte("alice"), []byte("90"))
    b.Put([]byte("bob"), []byte("110"))
    b.Delete([]byte("pending-transfer"))
    err := db.Write(&b)

If `Write` returns an error, or the program dies in the middle of it, the store holds what it held before, now and when it is next opened: `Open` removes a batch that only got into the file in part. The puts and deletes are made in the order in which they were added, so the last one of a key counts.

| Name | What it does |
|---|---|
| `Batch` | A list of puts and deletes. The zero value is an empty batch. It belongs to no store until it is written, and the store sees nothing of it before. |
| `Batch.Put(key, value []byte)` | Adds a put to the batch. |
| `Batch.Delete(key []byte)` | Adds a delete to the batch. |
| `Batch.Len() int` | The number of puts and deletes in the batch. |
| `Batch.Reset()` | Empties the batch, so that it can be filled again. |
| `DB.Write(b *Batch) error` | Makes the puts and deletes of the batch as one. It leaves the batch as it is, so it can be written again. An empty batch writes nothing. |

### Merging and checking

| Name | What it does |
|---|---|
| `DB.Merge() error` | Rewrites the data files that are full, which is all but the newest, into files that hold only the current value of each key, and removes the old ones. What the store holds does not change. Nothing calls it but the program. |
| `DB.Verify() (Verification, error)` | Reads every record in every data file and checks it against its checksum. Damage is in the result and is not an error. It repairs nothing. |
| `Verification` | What `Verify` found. |
| `Verification.Files int` | The number of data files. |
| `Verification.Records int64` | The number of good records in them, with those that the store no longer reads. |
| `Verification.Damage []Damage` | Every part of the files that is not a good record, in the order of the files and of the offsets. |
| `Damage` | One such part. |
| `Damage.File string` | The path of the data file. |
| `Damage.Offset int64` | Where the part starts in the file. |
| `Damage.Size int64` | Its length in bytes. |
| `Damage.Problem string` | What is wrong with it. |
| `Damage.Keys [][]byte` | The keys whose values are in it: a `Get` of any of them fails. |

### Errors

Test for these with `errors.Is`. Other errors are messages that start with `minikv:` and say what went wrong and where.

| Name | What it does |
|---|---|
| `ErrNotFound` | `Get` returns it when nothing is stored under the key. |
| `ErrLocked` | `Open` returns it for a directory whose store is already open for writing, in this program or another. |
| `ErrReadOnly` | `Put`, `Delete`, `Write` and `Merge` return it in a store that was opened with `Options.ReadOnly`. |

## What is in the directory

- **Data files**, `000001.data`, `000002.data` and so on. The newest takes every new record; the others are full and are not written again. A data file may grow to 64 MiB before the next one is started, or to the limit that was set; with a tiny one, `./bin/minikv -dir data -max-file-size 60`, `ls -l data` shows the files rolling over.
- **Hint files**, `000001.hint` next to `000001.data`, one for each data file that is full. A hint file lists the keys of its data file and where their records are, and the next start reads it instead of the data file, which is faster. A hint file that is missing or damaged is written again at the next start.
- **The lock file**, which is empty and is called `LOCK`. An open store holds the lock on it. It stays there and does no harm when nothing has the store open, also after Ctrl-C or a crash.
- **Files that end in `.tmp`** for a moment, while a hint file or a merged data file is written. One that a crash left behind is removed at the next start.

**Crashes.** A put, a delete or a batch is with the operating system when the call returns, so a program that dies loses none of them. One that dies in the middle of a write leaves a part of a record or of a batch at the end of the newest file, and the next `Open` removes it: a batch is there whole or not at all.

**Power loss.** By default the store syncs once a second, so a power loss costs at most about the last second of writes; see `Options.Sync` for the other two modes. The shell uses the default.

**Merging.** Overwritten values and deleted keys stay in the data files until the program calls `Merge` on the store. When the full files hold nothing but current values, `Merge` leaves them alone. If the program dies or the power fails in the middle of a merge, the directory still opens as the same store.

**Damage.** Every record has a checksum, which `Get` checks on every read. `Open` checks the records of the files it reads, but for a data file that is full it reads the hint file, so `Verify` is what finds a record that went bad there before a `Get` does.

## What 1.0.0 does not do

- **A store is for one goroutine at a time.** Calls from several goroutines at once, also when all of them only read, can crash the program. Guard the store with a mutex, or open one more store with `Options.ReadOnly` for each goroutine that reads.
- **Every key is in memory.** The values are not.
- **Nothing merges by itself**, and `Merge` leaves the newest data file alone, so a store that fits in one data file never shrinks.
- **The shell has no command for `Merge` or `Scan`**, no flag for the sync mode, and no `exit`: Ctrl-D leaves it. A key cannot contain a blank, and a value cannot be empty or start or end with a blank.
- **Nothing repairs a damaged store.** `Open` fails when a data file that it reads is damaged anywhere but at its very end, and names the file and the offset; `Verify` says which values are lost.
- **No call syncs on demand.** With `SyncNever` a program cannot ask for a sync short of `Close`. The directory itself is not synced when a data file is started.
- **The lock needs `flock`**, which Linux, macOS and the BSDs have. On Windows nothing is locked, and a store can be opened twice. Only Linux was run.
- **A key and a value can each be up to 4 GiB − 1 bytes**; no lower limit is set.
