#!/usr/bin/env bash
# Download the OpenMBEE TMT SysML v1 model into build/tmt/, for the migration
# gate in tests/corpus (docs/project/tmt-migration.md).
#
# The model is not vendored: it is OpenMBEE's, in its own repository, and this
# project downloads it at a pinned commit. The gate skips when the file is
# absent, so this script is optional for building and testing; CI sets
# OPENSYSML_REQUIRE_TMT_MODEL=1 so an absent model fails there.
#
# The commit and checksum live in scripts/tmt-pin.sh. A download whose checksum
# does not match exits non-zero and leaves no file behind. Only the model and its
# pin stamp are ever written to the target; anything else there is left alone.
set -euo pipefail

# shellcheck source=scripts/tmt-pin.sh
. "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/tmt-pin.sh"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
target="${TMT_MODEL_ROOT:-$repo_root/build/tmt}"
model="$target/$TMT_MODEL_FILE"
stamp="$target/.tmt-pin"
pin="$(tmt_pin)"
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

# A present model is trusted only with the current stamp and the pinned digest:
# a restored cache can carry an intact stamp over a truncated file.
if [[ "$force" -eq 0 ]] && [[ -f "$model" ]] && [[ -f "$stamp" ]]; then
	if [[ "$(cat "$stamp")" != "$pin" ]]; then
		echo "Stale pin at $target: fetched as $(cat "$stamp"), pin is now $pin; re-downloading."
	elif ! echo "$TMT_MODEL_SHA256  $model" | sha256sum -c --quiet - >/dev/null 2>&1; then
		echo "Corrupt model at $model: sha256 is $(sha256sum "$model" | cut -d' ' -f1), pin is $TMT_MODEL_SHA256; re-downloading."
	else
		echo "Already present at $model (commit $TMT_MODEL_COMMIT, sha256 $TMT_MODEL_SHA256)"
		echo "Remove that directory, or pass --force, to re-download."
		exit 0
	fi
fi

if ! command -v curl >/dev/null 2>&1; then
	echo "error: curl is required to download the TMT model" >&2
	exit 1
fi

# Staged under the target so a failed fetch leaves no artifact and the renames stay on one filesystem.
mkdir -p "$target"
work="$(mktemp -d "$target/.tmt-fetch.XXXXXX")"
trap 'rm -rf "$work"' EXIT

echo "Fetching $TMT_MODEL_FILE (commit $TMT_MODEL_COMMIT) ..."
if ! curl --fail --silent --show-error --location --retry 3 --output "$work/$TMT_MODEL_FILE" "$TMT_MODEL_URL"; then
	echo "error: could not download $TMT_MODEL_URL" >&2
	echo "       If the host is not reachable from this network, fetch the model elsewhere, verify" >&2
	echo "       sha256 $TMT_MODEL_SHA256, and place it at $model" >&2
	echo "       with TMT_MODEL_ROOT pointing at its directory." >&2
	exit 1
fi
if ! echo "$TMT_MODEL_SHA256  $work/$TMT_MODEL_FILE" | sha256sum -c --quiet - >/dev/null 2>&1; then
	echo "error: $TMT_MODEL_URL answered with sha256 $(sha256sum "$work/$TMT_MODEL_FILE" | cut -d' ' -f1)," >&2
	echo "       scripts/tmt-pin.sh pins $TMT_MODEL_SHA256: investigate what changed before" >&2
	echo "       re-pinning, or override TMT_MODEL_SHA256 deliberately." >&2
	exit 1
fi

# Only the model and stamp are installed, by rename, stamp last: anything else in the
# target is the caller's, and an interrupted install is re-fetched by the check above.
printf '%s\n' "$pin" >"$work/.tmt-pin"
rm -f "$stamp"
mv -f "$work/$TMT_MODEL_FILE" "$model"
mv -f "$work/.tmt-pin" "$stamp"

echo "Downloaded $TMT_MODEL_FILE ($(wc -c <"$model" | tr -d ' ') bytes) to $target"
echo "Run the gate with:"
echo "  go test -count=1 ./tests/corpus -run TestTMTModelMigration"
