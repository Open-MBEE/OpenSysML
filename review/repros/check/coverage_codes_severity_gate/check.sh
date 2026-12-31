#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
echo "1) tests/diagnostics records a diagnostic's severity but never compares it to the registry:"
grep -n "severity" tests/diagnostics/codes_test.go
echo
echo "2) No comparison against codes.Lookup(...).Severity / Entry.Severity in the sweep:"
if grep -nE "MemberSeverity|Lookup\(.*\).*Severity|entry\.Severity|\.Severity\.String" tests/diagnostics/codes_test.go; then
  exit 1
fi
echo "(no match)"
echo
echo "3) The catalogue drift test compares docs to the same registry, so both agree on a wrong severity:"
sed -n '20,40p' internal/check/codes/catalogue_test.go
echo
echo "4) Existing registry/catalogue tests pass despite the two wrong entries (run to confirm):"
go test ./internal/check/codes -run 'TestEntriesAreWellFormed|TestCatalogueIsCurrent' -count=1
