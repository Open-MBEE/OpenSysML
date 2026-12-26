#!/usr/bin/env bash
# Reproduces finding 4: opt-in gates skip without the GATE NOT RUN banner under default
# go test output. Precondition: build/omg-json-schema/SysML.json absent and fmpy absent
# (true in this checkout).
set -u
cd "$(dirname "$0")/../../.."
printf '%s\n' '--- normative schema gate (SysML.json absent) ---'
schema=$(go test -count=1 ./tests/export -run '^TestAPIJSONNormativeSchema$' 2>&1)
printf '%s\n' "$schema"
printf '%s\n' '--- FMI gate (fmpy absent) ---'
fmi=$(go test -count=1 ./tests/fmi 2>&1)
printf '%s\n' "$fmi"
printf '%s\n' '--- verbose FMI skip reason ---'
go test -count=1 ./tests/fmi -v 2>&1 | grep -E 'SKIP|fmpy' || true
if printf '%s\n%s\n' "$schema" "$fmi" | grep -q 'GATE NOT RUN'; then
  echo "DEFECT NOT OBSERVED: a GATE NOT RUN banner was printed"
  exit 1
fi
printf '%s\n' "$schema" | grep -q '^ok' && printf '%s\n' "$fmi" | grep -q '^ok' || {
  echo "DEFECT NOT OBSERVED: gates did not report ok"
  exit 1
}
echo "DEFECT CONFIRMED: both gates report ok with no GATE NOT RUN banner (skip reason only with -v)"
