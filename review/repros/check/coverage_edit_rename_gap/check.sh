#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../../../.."
echo "1) Existing already-invalid edit tests:"
grep -n "TestPreExistingErrorsDoNotRefuseAnEdit\|TestSyntaxErrorElsewhereDoesNotRefuseAnEdit\|TestEditRepairingTheOnlySyntaxErrorIsNotRefused" internal/check/edit/edit_test.go
echo
echo "2) The pre-existing-error test edits a value, not a name, and its diagnostic ('unresolved reference: Missing::Type') embeds no renamed symbol:"
sed -n '701,725p' internal/check/edit/edit_test.go
echo
echo "3) No edit test mentions a name-bearing pre-existing diagnostic such as specialization-cycle:"
if grep -rn "specialization-cycle" internal/check/edit/*_test.go; then
  exit 1
fi
echo "(no match)"
echo
echo "4) The missed defect is reproduced by review/repros/check/edit_rename_message_identity (fails as expected)."
