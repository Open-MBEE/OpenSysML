#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
files=(
  internal/syntax/parser/test_chains_test.go
  internal/syntax/parser/test_connection_debug_test.go
  internal/syntax/parser/test_connection_simple_test.go
  internal/syntax/parser/test_succession_first_test.go
  internal/syntax/parser/test_task54_debug_test.go
  internal/syntax/parser/test_task54_test.go
)
missing=0
for f in "${files[@]}"; do
  if [ -f "$f" ]; then
    echo "present: $f"
  else
    echo "missing: $f"
    missing=$((missing + 1))
  fi
done
echo "debug-style logging occurrences in the two *_debug_test.go files:"
grep -n "t.Logf\|Context:" internal/syntax/parser/test_connection_debug_test.go internal/syntax/parser/test_task54_debug_test.go | head -10
echo "files named debug/simple/old-task harnesses: ${#files[@]} present, $missing missing"
if [ "$missing" -eq 0 ]; then
  echo "OBSERVATION REPRODUCED: leftover debug-style parser test files remain committed"
else
  echo "NOT REPRODUCED: some expected files are gone"
  exit 1
fi
