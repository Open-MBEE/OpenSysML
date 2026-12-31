#!/bin/sh
# Static evidence for the smt TestRefereeCorpus timeout observation.
# The failure is timing-dependent (depends on solver load), so this script
# prints the deterministic configuration that causes it: a 5-minute per-query
# solver timeout inside parallel subtests under Go's default 10-minute test
# timeout. The observed failure is quoted in the report.
set -eu
root=$(cd "$(dirname "$0")/../../.." && pwd)
cd "$root"
echo "--- TestRefereeCorpus configuration ---"
grep -n "refereeTimeout\|solver.Timeout = refereeTimeout\|t.Parallel\|analysis.Budget{Depth" internal/exec/smt/referee_test.go
echo "--- observed failure (from review run) ---"
cat <<'EOF'
FAIL	github.com/Open-MBEE/OpenSysML/internal/exec/smt	600.104s
  TestRefereeCorpus ... -> smt.(*run).decideSensitive -> solve.(*Solver).Solve
  -> solve.(*session).verdict -> solve.(*session).read -> solve.readSexpr
  -> bufio.Reader.ReadByte (waiting on solver stdout)
EOF
