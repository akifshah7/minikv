# Changelog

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
