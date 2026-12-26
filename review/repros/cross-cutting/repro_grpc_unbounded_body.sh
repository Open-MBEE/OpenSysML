#!/usr/bin/env bash
# Reproduces: sysml-grpc's default Connect transport reads and unmarshals a
# request body of any size before authentication. Exits 1 when the server's RSS
# grows by more than 64 MiB while reading a 64 MiB unauthenticated body.
set -euo pipefail
cd "$(dirname "$0")/../../.."
tmp=$(mktemp -d)
pid=""
cleanup() {
  if [ -n "$pid" ]; then kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; fi
  rm -rf "$tmp"
}
trap cleanup EXIT

go build -o "$tmp/sysml-grpc" ./cmd/sysml-grpc
"$tmp/sysml-grpc" -host 127.0.0.1 -port 0 -health-port 0 -report-address -token sekrit \
  >"$tmp/out" 2>"$tmp/err" &
pid=$!
for _ in $(seq 1 200); do [ -s "$tmp/out" ] && break; sleep 0.05; done
addr=$(head -1 "$tmp/out")
python3 - "$pid" "$addr" <<'PY'
import sys, urllib.request
pid, addr = int(sys.argv[1]), sys.argv[2]
def rss_kb():
    with open(f"/proc/{pid}/status") as f:
        for l in f:
            if l.startswith("VmRSS:"):
                return int(l.split()[1])
    return 0
before = rss_kb()
url = "http://" + addr + "/sysml.SysMLService/ParseFile"
body = b" " * (64 * 1024 * 1024) + b"{}"
req = urllib.request.Request(url, data=body, headers={"Content-Type": "application/json"}, method="POST")
try:
    urllib.request.urlopen(req, timeout=60)
    print("unexpected status 2xx")
except Exception as e:
    print("refused as expected (no token):", e)
after = rss_kb()
delta = after - before
print(f"server RSS before: {before} kB; after 64 MiB unauthenticated body: {after} kB (delta {delta} kB)")
if delta > 64 * 1024:
    print("BUG: server read/decoded the unauthenticated 64 MiB body before auth (unbounded request body)")
    sys.exit(1)
PY
