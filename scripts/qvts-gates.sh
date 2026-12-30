#!/usr/bin/env bash
# Run a tier of the QVTS gates (light or heavy) against a sysml binary: docs/project/qvts-gates.md.
set -uo pipefail

tier=${1:?tier: light or heavy}
qvts=$(realpath "${2:?the QVTS checkout}")
sysml=$(realpath "${3:?the sysml binary}")
tail_lines=${QVTS_FAILURE_TAIL:-25}

light=(qvts relations mass-rollup observatory-pkc string-terms library-table reader-exports round-trip
  native vocabulary sysml-kind reflection reflection-edit reflection-compare reflection-edits
  reflection-lean "synthetic-compose --coverage")
heavy=(synthetic synthetic-run synthetic-edit reflection-sparql reflection-run synthetic-values
  "synthetic-compose --admissibility")
case "$tier" in
  light) gates=("${light[@]}") ;;
  heavy) gates=("${light[@]}" "${heavy[@]}") ;;
  *) echo "error: unknown tier '$tier' (light or heavy)" >&2; exit 2 ;;
esac

logs=$(mktemp -d)
run_gate() { # <log> <gate and its options…>
  local log=$1; shift
  (cd "$qvts/lean" && SYSML_NATIVE=$sysml SYSML_REFLECTION=$sysml lake exe qvts-gate "$@") > "$log" 2>&1
}

if ! (cd "$qvts/lean" && lake build qvts-gate) > "$logs/build.log" 2>&1; then
  echo "error: the QVTS gate runner does not build (the last $tail_lines lines)" >&2
  tail -n "$tail_lines" "$logs/build.log" >&2
  exit 2
fi

rows=() failed=() total=0
for gate in "${gates[@]}"; do
  # shellcheck disable=SC2206 # a gate is its name and its options, split on purpose
  words=($gate)
  log=$logs/${gate// /_}.log
  start=$(date +%s)
  if run_gate "$log" "${words[@]}"; then
    result=passes
  else
    result=fails
    failed+=("$gate")
    echo "::group::$gate: $result (the last $tail_lines lines)"
    tail -n "$tail_lines" "$log"
    echo "::endgroup::"
  fi
  seconds=$(( $(date +%s) - start )); total=$(( total + seconds ))
  printf '%-36s %-10s %4ss\n' "$gate" "$result" "$seconds"
  rows+=("| \`$gate\` | $result | $seconds |")
done

{
  echo "### QVTS gates, $tier tier (${#gates[@]})"
  echo
  echo '| gate | result | seconds |'
  echo '|---|---|---:|'
  printf '%s\n' "${rows[@]}"
  echo "| **all** | | **$total** |"
} | tee -a "${GITHUB_STEP_SUMMARY:-/dev/null}"

if [[ ${#failed[@]} -gt 0 ]]; then
  echo "error: ${failed[*]}: fails" >&2
  exit 1
fi
