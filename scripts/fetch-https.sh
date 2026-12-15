#!/usr/bin/env bash
# Fetch one pinned file over HTTPS only, riding out a rate limit (429) or an outage:
# usage: scripts/fetch-https.sh URL DEST [MAX_BYTES]. The caller verifies the digest of DEST.
# MAX_BYTES refuses a larger file.
set -euo pipefail

if [[ $# -lt 2 || $# -gt 3 ]]; then
	echo "usage: $0 URL DEST [MAX_BYTES]" >&2
	exit 2
fi
limit=()
if [[ $# -eq 3 ]]; then
	limit=(--max-filesize "$3")
fi

# Eight retries back off 1, 2, 4 ... 128 seconds, or as the server's Retry-After asks, and none
# starts after ten minutes. An attempt ends at five minutes, or once it stalls for 30 seconds.
exec curl -fsSL --proto '=https' --proto-redir '=https' --connect-timeout 30 \
  --max-time 300 --speed-limit 1024 --speed-time 30 \
  --retry 8 --retry-all-errors --retry-max-time 600 ${limit[@]+"${limit[@]}"} -o "$2" "$1"
