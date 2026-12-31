#!/bin/sh
# Deterministic static evidence for the unsynchronized DeferredSubflow.unfold
# mutation (a runnable race reproduction needs the Go race detector, which is
# broken in this environment: `go run -race <trivial main.go>` fails to link
# with "relocation target __tsan_free not defined").
set -eu
echo "--- internal/ir/lower/action_subflow.go:52-78 ---"
sed -n '52,78p' internal/ir/lower/action_subflow.go
echo "--- synchronizers in unfold(): ---"
n=$(sed -n '52,78p' internal/ir/lower/action_subflow.go | grep -Ec 'Mutex|Once|atomic|Lock' || true)
echo "count=$n"
echo "--- read/write of shared graph state outside any lock: ---"
grep -n 'd.done\|d.graph\|root.unfolded' internal/ir/lower/action_subflow.go
