#!/usr/bin/env bash
#
# Wait until the gated GitHub release for a tag is published.
#
# Usage: scripts/wait-for-release-gate.sh <tag> <commit-sha>
# Needs `gh` authenticated (GH_TOKEN) and GH_REPO set to owner/name.
#
# CircleCI publishes SHA256SUMS.txt.bundle last, and only after the test suite
# and build-release passed on the tag, so its presence is the release gate:
# nothing is signed or added to a release CircleCI rejected. A nightly's release
# is created with it. The gate also holds until the release is no longer a
# draft and every file SHA256SUMS.txt lists is uploaded. The tag must
# also still resolve to the commit this workflow built.
set -euo pipefail

TAG="${1:?usage: $0 <tag> <commit-sha>}"
COMMIT="${2:?usage: $0 <tag> <commit-sha>}"
: "${GH_REPO:?GH_REPO must be set to owner/name}"
TIMEOUT="${RELEASE_GATE_TIMEOUT:-5400}"
INTERVAL="${RELEASE_GATE_INTERVAL:-60}"

# Prints why the release is not complete yet, or nothing when it is.
pending() {
  local view uploaded manifest missing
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
  if ! manifest=$(gh release download "$TAG" --pattern SHA256SUMS.txt --output - 2>/dev/null) || [[ -z "$manifest" ]]; then
    echo "its SHA256SUMS.txt cannot be read yet"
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
