#!/usr/bin/env bash
# With only examples/pilot-corpora downloaded (training and spec-examples absent),
# TestExamplesSweepCorpora fails at examples_sweep_test.go:364 instead of skipping.
# Takes ~2 minutes.
set -u
cd "$(dirname "$0")/../../.."
go test -count=1 ./tests/corpus -run '^TestExamplesSweepCorpora$' -v
