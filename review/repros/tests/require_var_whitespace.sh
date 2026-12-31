#!/usr/bin/env bash
# Reproduces finding 3: with the training corpus absent (this checkout), whitespace-only
# and falsey-spelled require variables are treated as "set": the test fails instead of
# skipping. AGENTS.md §11.5 says to trim whitespace and accept truthy spellings; the .NET
# SolverGate treats 0/false/no as false. Expect nonzero exit.
set -u
cd "$(dirname "$0")/../../.."
for value in ' ' '0' 'false'; do
  printf '=== OPENSYSML_REQUIRE_TRAINING_CORPUS=%q ===\n' "$value"
  out=$(OPENSYSML_REQUIRE_TRAINING_CORPUS="$value" go test -count=1 ./tests/corpus -run '^TestTrainingExamplesSemanticErrors$' 2>&1)
  status=$?
  printf '%s\n' "$out" | tail -8
  echo "exit status: $status"
  if [ "$status" -eq 0 ]; then
    echo "DEFECT NOT OBSERVED: require value %q did not fail the gate" "$value"
    exit 1
  fi
done
echo "DEFECT CONFIRMED: whitespace/'0'/'false' all fail the gate as if required"
exit 1
