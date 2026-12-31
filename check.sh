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
if command -v node >/dev/null 2>&1; then
	node --test app/*.test.mjs
elif [ -n "$CI" ]; then
	echo "node not found: the app mod's tests can't run" >&2
	exit 1
else
	echo "node not found: skipped the app mod's tests" >&2
fi
if command -v python3 >/dev/null 2>&1; then
	python3 hooks/claude-steps.test.py
elif [ -n "$CI" ]; then
	echo "python3 not found: the Claude Code hook's tests can't run" >&2
	exit 1
else
	echo "python3 not found: skipped the Claude Code hook's tests" >&2
fi
