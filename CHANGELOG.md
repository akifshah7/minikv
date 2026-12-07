# Changelog

## 2026-12-07: in-memory store and shell

Later the same day as the design entry below. The store now works in memory only, with a shell on top of it. Nothing is written to disk yet, so none of the on-disk items of Stage 1 in `FEATURES.md` is done.

### Added

- **Library (`db.go`).** `New()` returns an empty in-memory store. `Put(key, value []byte) error` stores a value, `Get(key []byte) ([]byte, error)` reads it back, `Delete(key []byte) error` removes a key, and `Keys() [][]byte` lists every key. The store keeps its own copies of keys and values. `Put` and `Delete` always return nil for now; the error is there for when writes go to disk. A store is not safe for concurrent use yet.
- **Shell (`cmd/minikv`).** One command per line: `put <key> <value>`, `get <key>`, `delete <key>` and `keys`. On a terminal it prints a banner listing the commands and a `> ` prompt; with piped input it prints only the results. An unknown command, missing arguments and a missing key each get a message, and the shell carries on.
- **Tests.** `db_test.go` covers put, get, delete and key listing, including 20,000 random operations compared against a `map`. `cmd/minikv/shell_test.go` runs scripted shell sessions against expected output, and `cmd/minikv/main_test.go` checks that a file, a pipe and `/dev/null` are not taken for a terminal. All pass under `go test -race`.

### Decided

- Keys and values are `[]byte`.
- `Get` reports a missing key with the error `ErrNotFound`, so an empty value is not confused with no value.
- Deleting a key that is not in the store succeeds. The shell prints `OK` for it.
- The store can list its keys, in byte order, as `Keys` in the library and `keys` in the shell. This was not in the original plan. `Keys` sorts on every call for now, which leaves the Stage 6 choice of an ordered index open.
- In the shell, the value of a `put` is the rest of the line with the blanks at both ends removed, and `keys` prints nothing for an empty store.
- While the store is in memory the shell refuses any argument, including `-dir`, so that it is not taken for a store that saves its data.
- `go test` and `go build` use Go's default build cache in `~/.cache/go-build`, outside the repository. A cache inside `scratch/` took 63 MB, over the 40 MB limit in `AGENTS.md`.

### Changed

- `FEATURES.md`: what was built is ticked, the in-memory work is listed in Stage 1, the shell commands are separate items, and the items under "Left for later" below are added.
- `DESIGN.md`: the settled parts of the library API, the `keys` command and the new open questions are recorded.
- `README.md`: says what exists and shows how to use the shell.

### Left for later

- `exit` and `help` in the shell. Typing `exit` gives the unknown-command message; Ctrl-D is the way out.
- The shell has no way to type a key that contains spaces, or a value that is empty or starts or ends with a space.
- The library accepts an empty key. Whether it should is open, along with the size limits.
- Whether the in-memory `New()` stays once `Open` exists.
- The banner and prompt on a real terminal were checked by hand, not by an automated test.

## 2026-12-07

Design only. No store code or tests exist yet; `cmd/minikv` still just prints its name.

### Added

- `DESIGN.md`: the design decisions and the questions still open.
- `FEATURES.md`: a staged checklist of everything planned. Stages 1 to 3 are v1; compaction, hint files and range scans follow.
- `CHANGELOG.md`.

### Decided

- minikv is a Go library with an interactive shell (`put`, `get`, `delete`), and no server.
- From Bitcask it keeps append-only data files, an in-memory index, per-record checksums, tombstones, merge and a directory lock.
- It leaves out timestamps, TTL, a cross-process index, mmap and group commit.
- Data files are numbered and carry a magic number and version header from the first version.
- Hint files are deferred. They need no change to the data file format.
- Sync has three modes: interval (default, 1 second), always and never.
- On open, a torn record at the tail of the newest file is truncated; a bad checksum anywhere else makes `Open` fail.
- The library is package `minikv` at the repository root; the shell is in `cmd/minikv`.
- Tests use a Go `map` as the reference model, plus torn-write, kill, format and fuzz tests.
- Range scans are planned after v1, so the index sits behind an internal type that can be replaced by an ordered one.

### Measured

- fsync on every write gives about 700 writes per second on this machine, against about 1,200,000 with no fsync, for 128-byte records. This is why the default is a 1-second interval.
