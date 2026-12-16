#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
echo "1) Documented contract being tested:"
sed -n '24,35p' internal/check/workspace/duplicate_library.go
echo
echo "2) Grouped multi-file test has no Remove/finding-resolved assertion:"
sed -n '112,145p' internal/check/workspace/duplicate_library_test.go
echo
echo "3) Occurrences of ws.Remove in workspace tests (all single-file cases):"
grep -n "ws.Remove" internal/check/workspace/*_test.go
