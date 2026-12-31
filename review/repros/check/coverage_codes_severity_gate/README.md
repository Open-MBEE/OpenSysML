# Coverage gap: the diagnostics sweep does not compare emitted severity with the registry

Run:

    ./review/repros/check/coverage_codes_severity_gate/check.sh

`tests/diagnostics/codes_test.go` (`TestEveryEmittedCodeIsRegistered`) records the
first emission's severity in the `emission` struct and logs it, but never checks
it against `codes.Lookup(...).Severity` / `Entry.Severity`; the drift gate
`internal/check/codes/catalogue_test.go` checks only that
`docs/reference/diagnostics.md` matches the registry (both can carry the same
wrong severity). The script prints the static evidence and runs the existing
codes tests to show they pass despite the two mismatches in
`../severity_mismatch`.
