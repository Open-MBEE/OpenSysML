#!/bin/sh
# Deterministic static evidence for findings whose runnable repro is infeasible:
# P9: Workspace.cachedRecords holds w.mu across ParallelFor record-cache disk reads.
# P10: benchmarks whose state/scope makes them non-steady-state / impractical.
set -eu
root=$(CDPATH= cd -- "$(dirname -- "$0")/../../.." && pwd)
cd "$root"
echo '--- P9: cachedRecords lock scope ---'
sed -n '140,164p' internal/workspace/model/batch.go
echo '--- P10: BenchmarkREPLSubmitSnippet accumulates unique packages ---'
sed -n '299,309p' tests/perf/perf_test.go
echo '--- P10: BenchmarkAPIJSONInterchangeCycleBindingChain sizes 1600/3200 ---'
sed -n '12,40p' tests/perf/interchange_bench_test.go
