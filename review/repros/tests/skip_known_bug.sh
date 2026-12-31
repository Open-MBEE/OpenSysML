#!/usr/bin/env bash
# Reproduces finding 8: the known-bug test is unconditionally skipped.
set -u
cd "$(dirname "$0")/../../.."
out=$(go test -count=1 ./tests/resolve -run '^TestSubsettingTargetIsTheInheritedFeature$' -v 2>&1)
rc=$?
printf '%s\n' "$out"
if ! printf '%s\n' "$out" | grep -q -- '--- SKIP: TestSubsettingTargetIsTheInheritedFeature'; then
  echo "DEFECT NOT OBSERVED: test did not skip"
  exit 1
fi
printf '%s\n' "$out" | grep -q 'known bug: a same-named subsetting target binds to the subsetting feature itself' || {
  echo "DEFECT NOT OBSERVED: expected known-bug skip reason missing"
  exit 1
}
echo "DEFECT CONFIRMED (test command exit=$rc): known-bug test is skipped and its assertions never run"
