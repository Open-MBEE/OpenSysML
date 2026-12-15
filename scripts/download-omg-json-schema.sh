#!/usr/bin/env bash
# Fetch the normative SysML.json (KerML 10.4.1) into build/omg-json-schema/, verified against the pinned SHA-256.
set -euo pipefail

scripts_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=scripts/omg-json-schema-pin.sh
. "$scripts_dir/omg-json-schema-pin.sh"
# shellcheck source=scripts/omg-mirror.sh
. "$scripts_dir/omg-mirror.sh"

repo_root="$(cd "$scripts_dir/.." && pwd)"
target_dir="$repo_root/build/omg-json-schema"
target="$target_dir/$OMG_SYSML_JSON_SCHEMA_FILE"

if [[ -f "$target" ]] && [[ "$(omg_sha256 "$target")" == "$OMG_SYSML_JSON_SCHEMA_SHA256" ]]; then
	echo "Already present at $target (sha256 $OMG_SYSML_JSON_SCHEMA_SHA256)"
	exit 0
fi

mkdir -p "$target_dir"
work="$(mktemp "$target_dir/SysML.json.XXXXXX")"
trap 'rm -f "$work"' EXIT

if ! omg_fetch "$work" "$OMG_SYSML_JSON_SCHEMA_SHA256" \
	"$(omg_mirror_url "$OMG_SYSML_JSON_SCHEMA_MIRROR_FILE")" "$OMG_SYSML_JSON_SCHEMA_PILOT_URL" "$OMG_SYSML_JSON_SCHEMA_URL"; then
	echo "error: no source served $OMG_SYSML_JSON_SCHEMA_FILE with the sha256 scripts/omg-json-schema-pin.sh pins, $OMG_SYSML_JSON_SCHEMA_SHA256" >&2
	echo "       a source that answered with another digest is named above: investigate what changed before re-pinning" >&2
	exit 1
fi

mv "$work" "$target"
trap - EXIT
echo "Installed $target"
echo "Measure the api-json element form against it with:"
echo "  go test -count=1 ./tests/export -run TestAPIJSONNormativeSchema"
