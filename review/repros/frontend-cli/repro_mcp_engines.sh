#!/usr/bin/env bash
# Finding 7: cmd/sysml-mcp sessionFactory ignores OPENSYSML_TOOLS/OPENSYSML_ENGINES.
# Overlays a probe test into cmd/sysml-mcp without modifying the tracked tree.
set -euo pipefail
cd "$(dirname "$0")/../../.."
root=$(pwd)
probe="$root/review/repros/frontend-cli/overlay/cmd_mcp_probe_test.go.txt"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
python3 - "$probe" "$root/cmd/sysml-mcp/zz_repro_probe_test.go" >"$tmp/overlay.json" <<'PY'
import json, sys
print(json.dumps({"Replace": {sys.argv[2]: sys.argv[1]}}))
PY
go test -overlay "$tmp/overlay.json" ./cmd/sysml-mcp -run TestReproSessionFactoryIgnoresEngineEnv -v -count=1
