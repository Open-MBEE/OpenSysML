#!/usr/bin/env bash
# Deterministic static evidence for the informational observations in
# review/reports/workspace.md (findings 7-9). Run from anywhere:
#   bash review/repros/workspace/static_evidence.sh
set -eu
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)"
cd "$repo_root"

echo '== Finding 7: dataimport and selfcheck have no package-local tests =='
find internal/workspace/dataimport internal/workspace/selfcheck -name '*_test.go' -print
go test ./internal/workspace/dataimport ./internal/workspace/selfcheck 2>&1

echo
echo '== Finding 8: Workspace.removeLocked keeps w.changes and w.stamps entries =='
sed -n '524,532p' internal/workspace/model/workspace.go
grep -n 'w\.changes\|w\.stamps' internal/workspace/model/workspace.go

echo
echo '== Finding 9: libs.Loader.RequireResolved is never set by production code =='
grep -rn 'RequireResolved' internal/workspace/libs --include='*.go'
