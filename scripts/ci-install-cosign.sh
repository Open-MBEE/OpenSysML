#!/usr/bin/env bash
# Installs the pinned cosign release binary on a CI runner. `go install cosign@version`
# would hold the tool that signs the release manifest to a version, not to a digest.
#
# Usage: scripts/ci-install-cosign.sh [destination]   (default /usr/local/bin/cosign)
set -euo pipefail

# The cosign release the workflows pin as cosign-release, and the SHA-256 of that
# release's cosign-linux-amd64.
COSIGN_VERSION=v3.1.4
COSIGN_SHA256=424e2c97d0b45fd7a6b608a87f090f35633f4c23ece5f092d48bba11aaf4bbfa

[[ $# -le 1 ]] || { echo "usage: $0 [destination]" >&2; exit 2; }
destination=${1:-/usr/local/bin/cosign}

download=$(mktemp -t cosign.XXXXXX)
trap 'rm -f "$download"' EXIT
# Bounded, so a stalled or oversized response fails here instead of holding the job; the binary is about 140 MB.
curl -fsSL --proto '=https' --proto-redir '=https' --retry 3 \
  --connect-timeout 20 --max-time 300 --max-filesize 419430400 -o "$download" \
  "https://github.com/sigstore/cosign/releases/download/$COSIGN_VERSION/cosign-linux-amd64"
echo "$COSIGN_SHA256  $download" | sha256sum --check --strict

# A destination the user cannot write (/usr/local/bin on a hosted runner) is installed with sudo.
install=(install -m 0755)
[[ -w $(dirname "$destination") ]] || install=(sudo "${install[@]}")
"${install[@]}" "$download" "$destination"
"$destination" version
