#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

echo "==> gofmt"
unformatted="$(gofmt -l ./cmd ./internal)"
if [ -n "$unformatted" ]; then
    echo "these files need gofmt:"
    echo "$unformatted"
    exit 1
fi

echo "==> go vet"
go vet ./...

echo "==> go test"
go test ./... -race -count=1

echo "OK"
