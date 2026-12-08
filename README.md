# minikv

A small embedded key-value store in Go that keeps its data in an append-only log, in the spirit of Bitcask. So far the library has `Put`, `Get`, `Delete`, `Write`, `Keys`, `Scan`, `Merge` and `Verify` (`db.go`, `batch.go`, `merge.go`, `verify.go`), and the shell has `put`, `get`, `delete`, `keys`, `batch` and `verify`. A store from `minikv.Open(dir, nil)` appends a record to `dir/000001.data` for every `Put` and `Delete`, starts `000002.data` and so on when a file is full, and reads the files back when the directory is opened again, so it holds what earlier sessions left. Only the keys are kept in memory, each with the place of its record in the files; `Get` reads the value from the file. The shell uses such a store when it is started with `-dir`. The file format is in [DESIGN.md](DESIGN.md).

    go build -o bin/minikv ./cmd/minikv
    ./bin/minikv -dir data

`-dir` names the directory that holds the store; it is created if it does not exist. What you put is saved as you go and is there the next time the shell is started on the same directory. Without `-dir` the store is in memory only and the data is gone when the shell ends.

Only one shell or program can have a directory open for writing at a time. A second one that is started on it says that the store is already open and stops, unless it only reads:

    ./bin/minikv -dir data -read-only

A shell with `-read-only` can be started while another shell or program has the store open, and as many of them as you like. `get` and `keys` show what the other one has written by then, also what it writes after the read-only shell was started, and `put` and `delete` are refused. It changes nothing in the directory, which must be there. If the directory holds no store yet, the shell starts on an empty one and shows what another shell puts there later. In the library it is `minikv.Options{ReadOnly: true}`. The empty file `LOCK` in the directory is what the lock is held on; it stays there and does no harm when nothing has the store open, also after Ctrl-C or a crash.

A data file may grow to 64 MiB before the next one is started. `-max-file-size` sets another limit in bytes, so a tiny one shows the files rolling over:

    ./bin/minikv -dir data -max-file-size 60
    ls -l data

Next to each data file that is full there is a hint file, `000001.hint` for `000001.data`. It lists the keys of the data file and where their records are, and the next start reads it instead of the data file, which is faster. A hint file that is missing or damaged is written again at the next start.

In the library the limit is `minikv.Options{MaxFileSize: 60}`, passed to `Open`.

Overwritten values and deleted keys stay in the data files until the program calls `Merge` on the store. It rewrites the data files that are full, which is all but the newest, into files that hold only the current value of each key, numbered from `000001.data`, and removes the old ones. When those files hold nothing but current values, `Merge` leaves them alone. The shell has no command for it yet. If the program dies or the power fails in the middle of a merge, the directory still opens as the same store.

A batch is a few puts and deletes that the store takes as one, all of them or none:

    var b minikv.Batch
    b.Put([]byte("alice"), []byte("90"))
    b.Put([]byte("bob"), []byte("110"))
    b.Delete([]byte("pending-transfer"))
    err := db.Write(&b)

If `Write` returns an error, or the program dies in the middle of it, the store holds what it held before, now and when it is next opened: `Open` removes a batch that only got into the file in part. The puts and deletes are made in the order in which they were added, so the last one of a key counts.

In the shell, `batch` starts one. Each `put` and `delete` after it is kept and not made, until `write` makes them all as one or `cancel` drops them. A batch that is still open when the shell ends is not written.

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

`Scan(start, end, visit)` calls `visit` with each key from `start` up to, but not including, `end`, in byte order, together with its value. An empty or nil bound means no bound on that side, and `visit` returns false to stop early. The shell has no command for it yet.

The shell reads one command per line. The value of a `put` is the rest of the line. Ctrl-D quits.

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

`verify` reads every record in the data files and checks it against its checksum. The shell starts without doing that: for a data file that is full it reads the hint file, so a record that went bad on the disk is otherwise only noticed by the `get` that reads it.

    > verify
    OK, 7 records in 2 data files, all good

With a damaged record, it says where the record is and which value is lost with it:

    > verify
    bad: data/000001.data, 25 bytes at offset 20: its checksum is 345673a0, but its bytes give 2b434305
         the value of b is in it and cannot be read
    1 bad part, 1 value cannot be read; 6 records in 2 data files are good

In the library it is `db.Verify()`. It repairs nothing.

Input can also be piped in, and then no prompt is printed:

    printf 'put a 1\nget a\n' | ./bin/minikv -dir data
