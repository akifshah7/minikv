# What is on this machine

Nothing can be downloaded, so this is the full list. These are options, not decisions.

- Go 1.27 with its standard library, and nothing else: no third-party modules, and `go get` cannot reach the network
- The `testing` package and `go test` (benchmarks and the race detector included), `go vet`, `gofmt`
- gcc 13 and Make, if cgo or a Makefile is wanted
- No Bitcask, no Erlang and no other key-value store to compare against; Bitcask's design paper is not on the machine either

The store itself (the log file, the index, recovery, compaction) is written by hand.
