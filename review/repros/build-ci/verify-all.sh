#!/usr/bin/env bash
# Run every BC reproducer in this directory from the repository root.
# Each script exits 0 when the reported defect is still reproduced and nonzero
# when the tree has been fixed (or the check could not run).
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$root"
failed=0
ran=0
for script in review/repros/build-ci/bc[0-9][0-9]_*.py; do
  ran=$((ran + 1))
  echo "=== $script ==="
  if ! python3 "$script"; then
    echo "VERIFY FAILED: $script did not reproduce its finding" >&2
    failed=1
  fi
done
if [[ "$ran" -ne 18 ]]; then
  echo "VERIFY FAILED: expected 18 repro scripts, ran $ran" >&2
  exit 1
fi
if [[ "$failed" -ne 0 ]]; then
  exit 1
fi
echo "All $ran findings reproduced."
