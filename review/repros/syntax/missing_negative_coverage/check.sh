#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
cases=(
  "include U W"
  "include U }"
  "public private"
  "ref derived part x"
  "constant derived attribute x"
  "flow \$::"
  "transition <t>"
  "( /*"
  "// c\\n\\n"
  "QualifiedNameSegments(\\\"a b\\\")"
  "transition t : Signalling"
)
missing=0
for pat in "${cases[@]}"; do
  echo "--- no test fixture or test assertion for: $pat"
  if grep -R -n -F --include='*_test.go' -- "$pat" internal/syntax/parser internal/syntax/format internal/syntax/source tests/parser 2>/dev/null \
    || grep -R -n -F -- "$pat" tests/parser/testdata 2>/dev/null; then
    missing=$((missing + 1))
  else
    echo "    (0 matches)"
  fi
done
if [ "$missing" -eq 0 ]; then
  echo "OBSERVATION REPRODUCED: the confirmed defects have no direct regression fixture in the syntax tests"
else
  echo "NOT REPRODUCED: $missing patterns now appear in tests"
  exit 1
fi
