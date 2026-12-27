#!/bin/sh
# Every check a change must pass. Fails at the first problem.
set -e
cd "$(dirname "$0")"
unformatted=$(gofmt -l .)
if [ -n "$unformatted" ]; then
	echo "not formatted (run gofmt -w):" "$unformatted" >&2
	exit 1
fi
go vet ./...
go test -race ./...
