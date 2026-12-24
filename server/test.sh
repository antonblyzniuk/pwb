#!/bin/sh
# Runs all tests: the black-box ones in four parts at the same time, each with a database of its own.
# They need a Postgres server where databases can be made: PWB_TEST_SERVER (default: localhost:55432).
# Arguments go to the test program, for example: ./test.sh -test.v
set -e
cd "$(dirname "$0")"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
go vet ./...
go test ./internal/... >"$work/unit" 2>&1 & units=$!
go test ${RACE:+-race} -c -o "$work/tests" ./tests
cd tests
names=$("$work/tests" -test.list . | grep '^Test' | sort)
parts=4
pids=
for part in $(seq 1 $parts); do
	run=$(echo "$names" | awk "NR % $parts == $part - 1" | paste -sd'|' -)
	"$work/tests" -test.run "^($run)\$" "$@" >"$work/$part" 2>&1 & pids="$pids $!"
done
failed=0
wait $units || failed=1
for pid in $pids; do wait "$pid" || failed=1; done
grep -v 'no test files' "$work/unit"
cat "$work"/[1-9]
exit $failed
