# minikv

A small embedded key-value store in Go that keeps its data in an append-only log, in the spirit of Bitcask. So far the store is in memory only: the library has `Put`, `Get`, `Delete` and `Keys` (`db.go`), the shell has `put`, `get`, `delete` and `keys`, and nothing is written to disk.

    go build -o bin/minikv ./cmd/minikv
    ./bin/minikv

The shell reads one command per line. The value of a `put` is the rest of the line. Ctrl-D quits, and the data is gone when it does.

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

Input can also be piped in, and then no prompt is printed:

    printf 'put a 1\nget a\n' | ./bin/minikv
