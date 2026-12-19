#!/usr/bin/env bash

# The release of this repository that mirrors the pinned OMG files, read before omg.org,
# which refuses some networks. A re-pin publishes a new tag; assets are never replaced.
OMG_MIRROR_BASE="${OMG_MIRROR_BASE:-https://github.com/Open-MBEE/OpenSysML/releases/download/omg-pinned-files-v1}"

# No source is read past this size; the largest pinned file is under 19 MiB.
OMG_PINNED_FILE_MAX_BYTES=67108864

# omg_mirror_url <asset name>: the mirror's URL of one pinned file.
omg_mirror_url() {
	printf '%s/%s' "$OMG_MIRROR_BASE" "$1"
	return 0
}

# omg_sha256 <file>: the file's SHA-256, with whichever tool the platform has.
omg_sha256() {
	local file="$1"
	if command -v sha256sum >/dev/null 2>&1; then
		sha256sum "$file" | cut -d' ' -f1
	else
		shasum -a 256 "$file" | cut -d' ' -f1
	fi
	return 0
}

# omg_fetch <dest> <sha256> <url>...: fetches the file from the first URL that serves the
# pinned digest, naming on stderr each URL that does not. Fails when none serves it.
omg_fetch() {
	local dest=$1 pinned=$2 fetch source actual
	shift 2
	fetch="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/fetch-https.sh"
	for source in "$@"; do
		echo "Fetching $source ..."
		if ! "$fetch" "$source" "$dest" "$OMG_PINNED_FILE_MAX_BYTES"; then
			echo "could not fetch $source" >&2
			continue
		fi
		actual="$(omg_sha256 "$dest")"
		if [[ "$actual" == "$pinned" ]]; then
			return 0
		fi
		echo "$source has sha256 $actual, the pin is $pinned" >&2
	done
	rm -f "$dest"
	return 1
}
