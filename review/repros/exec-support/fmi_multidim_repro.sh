#!/bin/sh
# Reproduces the FMI multi-dimensional output bug: outputValue checks only
# Dimensions[0], accepting a flat array whose length matches the first
# dimension and rejecting the true 2x2 element count. It creates a temporary
# test inside internal/exec/fmi and removes it on exit.
set -eu
root=$(cd "$(dirname "$0")/../../.." && pwd)
tmp="$root/internal/exec/fmi/zz_repro_multidim_test.go"
trap 'rm -f "$tmp"' EXIT
cat > "$tmp" <<'EOF'
package fmi

import "testing"

func TestReproMultiDimOutput(t *testing.T) {
	d := &Description{}
	v := Variable{Name: "matrix", Kind: KindReal, Dimensions: []Dimension{{Start: 2, HasStart: true}, {Start: 2, HasStart: true}}}
	if _, err := outputValue(d, v, []byte(`[1.0, 2.0]`)); err != nil {
		t.Fatalf("flat length-2 was rejected: %v", err)
	}
	if _, err := outputValue(d, v, []byte(`[1.0, 2.0, 3.0, 4.0]`)); err == nil {
		t.Fatal("flat length-4 (the 2x2 count) was accepted")
	}
	t.Log("BUG: 2x2 matrix accepts a flat length-2 array and rejects length 4")
}
EOF
cd "$root"
go test -count=1 -v ./internal/exec/fmi -run TestReproMultiDimOutput
