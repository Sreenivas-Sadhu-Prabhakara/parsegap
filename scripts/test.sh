#!/usr/bin/env bash
#
# test.sh — the everyday loop: the Go tests, then the Flutter tests.
#
# There is nothing to start first. The database is SQLite, so every Go test
# makes its own file in its own temporary directory and throws it away again.
# Nothing is left running and nothing is left behind.
#
# Usage:
#   scripts/test.sh              both suites
#   scripts/test.sh --go         the Go tests only
#   scripts/test.sh --flutter    the Flutter tests only
#
# Any further arguments are passed through to `go test`.

set -euo pipefail

ROOT=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
cd "$ROOT"

RUN_GO=1
RUN_FLUTTER=1
case "${1:-}" in
  --go)      RUN_FLUTTER=0; shift ;;
  --flutter) RUN_GO=0; shift ;;
esac

if [ "$RUN_GO" = 1 ]; then
  echo "==> go test ./..."
  go test ./... -count=1 "$@"
fi

if [ "$RUN_FLUTTER" = 1 ]; then
  echo "==> flutter test"
  ( cd app && flutter test )
fi

echo "==> done"
