# minikv

A small embedded key-value store in Go that keeps its data in an append-only log, in the spirit of Bitcask. Nothing is built yet.

    go build -o bin/minikv ./cmd/minikv
    ./bin/minikv
