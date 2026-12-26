#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
out="$(find internal/syntax/nsmerge -name '*_test.go' -print)"
count="$(printf '%s\n' "$out" | sed '/^$/d' | wc -l | tr -d ' ')"
echo "internal/syntax/nsmerge implementation files:"
find internal/syntax/nsmerge -maxdepth 1 -name '*.go' -print | sort
echo "test files under internal/syntax/nsmerge: $count"
go test ./internal/syntax/nsmerge
if [ "$count" -eq 0 ]; then
  echo "OBSERVATION REPRODUCED: nsmerge has no tests (go test reports [no test files])"
else
  echo "NOT REPRODUCED: nsmerge now has test files"
  exit 1
fi
