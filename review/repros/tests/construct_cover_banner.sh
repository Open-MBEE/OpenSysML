#!/usr/bin/env bash
# Reproduces finding 9 item 1: TestConstructCover prints the round-trip ratchet banner and
# tells the reader to run TestExamplesSweep. Precondition: training or spec-examples absent
# (true in this checkout), so the test skips immediately.
set -u
cd "$(dirname "$0")/../../.."
out=$(go test -count=1 ./tests/corpus -run '^TestConstructCover$' -v 2>&1)
rc=$?
printf '%s\n' "$out"
printf '%s\n' "$out" | grep -q 'GATE NOT RUN: the round-trip ratchets of TestConstructCover SKIPPED' || {
  echo "DEFECT NOT OBSERVED: expected round-trip banner for TestConstructCover missing"
  exit 1
}
printf '%s\n' "$out" | grep -q 'go test -count=1 ./tests/corpus -run TestExamplesSweep' || {
  echo "DEFECT NOT OBSERVED: expected unrelated TestExamplesSweep command missing"
  exit 1
}
echo "DEFECT CONFIRMED (test command exit=$rc): parse-only construct-cover gate emits round-trip banner and points at TestExamplesSweep"
