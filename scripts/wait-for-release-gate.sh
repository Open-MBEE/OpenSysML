#!/usr/bin/env bash
#
# Wait until the gated GitHub release for a tag is published.
#
# Usage: scripts/wait-for-release-gate.sh <tag> <commit-sha>
# Needs `gh` authenticated (GH_TOKEN) and GH_REPO set to owner/name.
#
# CircleCI publishes SHA256SUMS.txt.bundle only after the test suite and
# build-release passed on the tag, so its presence is the release gate:
# nothing is signed or added to a release CircleCI rejected. A nightly's release
# is created with it. Its assets upload in no fixed order, so the gate also holds until the release is no longer a
# draft, every file SHA256SUMS.txt lists is uploaded, and the signature is over
# the SHA256SUMS.txt the release holds now: a rebuilt tag replaces its assets one
# by one, so the new manifest can stand beside the previous build's signature.
# The tag must also still resolve to the commit this workflow built.
set -euo pipefail

TAG="${1:?usage: $0 <tag> <commit-sha>}"
COMMIT="${2:?usage: $0 <tag> <commit-sha>}"
: "${GH_REPO:?GH_REPO must be set to owner/name}"
TIMEOUT="${RELEASE_GATE_TIMEOUT:-5400}"
INTERVAL="${RELEASE_GATE_INTERVAL:-60}"

WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

# Prints the SHA-256 the Sigstore bundle $1 signs, in hex, or nothing when it names none.
signed_digest() {
  tr -d '\n' <"$1" |
    sed -nE 's/.*"messageDigest"[[:space:]]*:[[:space:]]*\{[^}]*"algorithm"[[:space:]]*:[[:space:]]*"SHA2_256"[^}]*\}.*/&/p' |
    sed -nE 's/.*"messageDigest"[[:space:]]*:[[:space:]]*\{[^}]*"digest"[[:space:]]*:[[:space:]]*"([A-Za-z0-9+\/=]+)".*/\1/p' |
    base64 -d 2>/dev/null | od -An -v -tx1 | tr -d ' \n'
}

# Prints why the release is not complete yet, or nothing when it is.
pending() {
  local view uploaded manifest missing signed actual
  if ! view=$(gh release view "$TAG" --json assets,isDraft \
    --jq '"draft=\(.isDraft)", (.assets[] | select(.state == "uploaded") | .name)' 2>/dev/null); then
    echo "there is no release yet"
    return
  fi
  uploaded=$(grep -v '^draft=' <<<"$view" || true)
  if ! grep -qx 'SHA256SUMS.txt.bundle' <<<"$uploaded"; then
    echo "it has no SHA256SUMS.txt.bundle yet"
    return
  fi
  if grep -qx 'draft=true' <<<"$view"; then
    echo "it is still a draft"
    return
  fi
  if ! grep -qx 'SHA256SUMS.txt' <<<"$uploaded"; then
    echo "it has no SHA256SUMS.txt yet"
    return
  fi
  rm -f "$WORK"/SHA256SUMS.txt "$WORK"/SHA256SUMS.txt.bundle
  if ! gh release download "$TAG" --pattern SHA256SUMS.txt --output "$WORK/SHA256SUMS.txt" 2>/dev/null ||
    ! manifest=$(cat "$WORK/SHA256SUMS.txt") || [[ -z "$manifest" ]]; then
    echo "its SHA256SUMS.txt cannot be read yet"
    return
  fi
  if ! gh release download "$TAG" --pattern SHA256SUMS.txt.bundle --output "$WORK/SHA256SUMS.txt.bundle" 2>/dev/null; then
    echo "its SHA256SUMS.txt.bundle cannot be read yet"
    return
  fi
  signed=$(signed_digest "$WORK/SHA256SUMS.txt.bundle")
  actual=$(sha256sum "$WORK/SHA256SUMS.txt" | cut -d' ' -f1)
  if [[ "$signed" != "$actual" ]]; then
    echo "its SHA256SUMS.txt.bundle signs ${signed:-no SHA-256 digest}, not the SHA256SUMS.txt it holds ($actual)"
    return
  fi
  # A manifest line is "<digest>  <name>", or "<digest> *<name>" for a binary-mode digest.
  missing=$(sed -E 's/^[0-9a-fA-F]+ [ *]//' <<<"$manifest" | grep -vxF -f <(printf '%s\n' "$uploaded") || true)
  if [[ -n "$missing" ]]; then
    echo "$(wc -l <<<"$missing" | tr -d ' ') file(s) its SHA256SUMS.txt lists are not uploaded yet, the first $(head -n 1 <<<"$missing")"
  fi
}

deadline=$((SECONDS + TIMEOUT))
while reason=$(pending) && [[ -n "$reason" ]]; do
  if [[ "$SECONDS" -ge "$deadline" ]]; then
    echo "Error: release $TAG is not complete: $reason; giving up." >&2
    exit 1
  fi
  echo "Waiting for release $TAG to be published with its signed manifest: $reason..."
  sleep "$INTERVAL"
done
resolved=$(gh api "repos/$GH_REPO/commits/$TAG" --jq .sha)
if [[ "$resolved" != "$COMMIT" ]]; then
  echo "Error: tag $TAG resolves to $resolved, this workflow built $COMMIT." >&2
  exit 1
fi
echo "Release $TAG is published with its signed manifest and every file it lists, and matches $COMMIT."
