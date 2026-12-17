#!/usr/bin/env bash
# Reproduces: unbounded recursive-descent depth in internal/syntax/parser.
# A 400 KB input with 200,000 nested parentheses aborts the process with fatal OOM.
set -euo pipefail
cd "$(dirname "$0")/../../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/probe-parser" ./review/repros/cross-cutting/probe_parser
set +e
( ulimit -v 2000000; timeout 30 "$tmp/probe-parser" 200000 paren ) >"$tmp/out" 2>&1
status=$?
set -e
head -5 "$tmp/out"
echo "exit status: $status"
if [ "$status" -eq 0 ]; then
  echo "unexpected: parser survived"
  exit 2
fi
echo "BUG: parser exhausted the process with fatal OOM/stack failure instead of reporting a diagnostic"
exit 1
