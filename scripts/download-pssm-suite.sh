#!/usr/bin/env bash
# Download the OMG PSSM state-machine test suite (ptc/18-11-06) into build/pssm/,
# for the advisory referee in tools/cmd/pssm-referee.
#
# The suite is not vendored: it is OMG's, published under the specification's
# terms, and this project downloads it exactly as it downloads the pilot corpora
# (see docs/project/pssm-referee.md, "The licence reading"). The referee skips
# when the directory is absent, so this script is optional for building and
# testing; CI sets OPENSYSML_REQUIRE_PSSM_SUITE=1 so an absent suite fails there.
#
# The URL and checksum live in scripts/pssm-pin.sh. A download whose checksum
# does not match exits non-zero and leaves no file behind. Only the suite and its
# pin stamp are ever written to the target; anything else there is left alone.
set -euo pipefail

# shellcheck source=scripts/pssm-pin.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/pssm-pin.sh"
# shellcheck source=scripts/omg-mirror.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/omg-mirror.sh"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
target="${PSSM_SUITE_ROOT:-$repo_root/build/pssm}"
suite="$target/$PSSM_SUITE_FILE"
stamp="$target/.pssm-pin"
pin="$(pssm_pin)"
force=0

case "${1:-}" in
	--force)
		force=1
		;;
	"") ;;
	*)
		echo "error: unknown option: $1 (only --force is supported)" >&2
		exit 1
		;;
esac

# A present suite is trusted only with the current stamp and the pinned digest:
# a restored cache can carry an intact stamp over a truncated file.
if [[ "$force" -eq 0 ]] && [[ -f "$suite" ]] && [[ -f "$stamp" ]]; then
	if [[ "$(cat "$stamp")" != "$pin" ]]; then
		echo "Stale pin at $target: fetched as $(cat "$stamp"), pin is now $pin; re-downloading."
	elif ! echo "$PSSM_SUITE_SHA256  $suite" | sha256sum -c --quiet - >/dev/null 2>&1; then
		echo "Corrupt suite at $suite: sha256 is $(sha256sum "$suite" | cut -d' ' -f1), pin is $PSSM_SUITE_SHA256; re-downloading."
	else
		echo "Already present at $suite ($PSSM_DOCUMENT, sha256 $PSSM_SUITE_SHA256)"
		echo "Remove that directory, or pass --force, to re-download."
		exit 0
	fi
fi

if ! command -v curl >/dev/null 2>&1; then
	echo "error: curl is required to download the PSSM test suite" >&2
	exit 1
fi

# Staged under the target so a failed fetch leaves no artifact and the renames stay on one filesystem.
mkdir -p "$target"
work="$(mktemp -d "$target/.pssm-fetch.XXXXXX")"
trap 'rm -rf "$work"' EXIT

echo "Fetching $PSSM_SUITE_FILE ($PSSM_DOCUMENT) ..."
if ! omg_fetch "$work/$PSSM_SUITE_FILE" "$PSSM_SUITE_SHA256" "$(omg_mirror_url "$PSSM_SUITE_MIRROR_FILE")" "$PSSM_SUITE_URL" 2>"$work/curl.log"; then
	sed 's/^/  /' "$work/curl.log" >&2
	echo "error: neither $(omg_mirror_url "$PSSM_SUITE_MIRROR_FILE") nor $PSSM_SUITE_URL" >&2
	echo "       served $PSSM_SUITE_FILE with the sha256 scripts/pssm-pin.sh pins, $PSSM_SUITE_SHA256" >&2
	echo "       a source that answered with another digest is named above: investigate what changed" >&2
	echo "       before re-pinning, or override PSSM_SUITE_SHA256 deliberately. If neither host is reachable" >&2
	echo "       from this network, fetch the suite elsewhere, verify that sha256, and place it at $suite" >&2
	echo "       with PSSM_SUITE_ROOT pointing at its directory." >&2
	exit 1
fi

# Only the suite and stamp are installed, by rename, stamp last: anything else in the
# target is the caller's, and an interrupted install is re-fetched by the check above.
printf '%s\n' "$pin" >"$work/.pssm-pin"
rm -f "$stamp"
mv -f "$work/$PSSM_SUITE_FILE" "$suite"
mv -f "$work/.pssm-pin" "$stamp"

echo "Downloaded $PSSM_SUITE_FILE ($(wc -c <"$suite" | tr -d ' ') bytes) to $target"
echo "Run the referee with:"
echo "  go run -C tools ./cmd/pssm-referee"
