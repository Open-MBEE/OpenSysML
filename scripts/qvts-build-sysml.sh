#!/usr/bin/env bash
# Build the sysml of a source tree for the QVTS gates, with the Go release that tree's go.mod names,
# so a toolchain bump is not built away: docs/project/qvts-gates.md.
set -euo pipefail

tree=${1:?the source tree}
out=$(realpath -m "${2:?the binary to write}")
cd "$tree"
release=$(go mod edit -json | jq -r '.Toolchain // .Go | ltrimstr("go")')
GOTOOLCHAIN="go$release" CGO_ENABLED=0 go build -trimpath -buildvcs=false -o "$out" ./cmd/sysml
