#!/usr/bin/env bash
# rebaseline-fetch.sh <artifact> <directory> <file>...: fetches what ci:rebaseline's recorders handed on as <artifact>
# of this run and writes the named files of it under <directory>. The artifact is the branch's to fill, so its size as
# stored and each file as extracted are held to REBASELINE_FETCH_LIMIT bytes (256 MiB), and nothing else of it is extracted.
# A file the artifact does not hold is left absent. Reads the artifact with gh, so GH_TOKEN, GITHUB_REPOSITORY and GITHUB_RUN_ID.
set -euo pipefail

artifact=${1:?usage: rebaseline-fetch.sh <artifact> <directory> <file>...}
directory=${2:?usage: rebaseline-fetch.sh <artifact> <directory> <file>...}
shift 2
limit=${REBASELINE_FETCH_LIMIT:-268435456}

listed=$(gh api "repos/$GITHUB_REPOSITORY/actions/runs/$GITHUB_RUN_ID/artifacts?name=$artifact" \
	--jq '.artifacts[] | "\(.id) \(.size_in_bytes)"' | head -n 1)
read -r id size <<<"$listed"
if ! [[ "$id" =~ ^[0-9]+$ && "$size" =~ ^[0-9]+$ ]]; then
	echo "this run holds no $artifact artifact" >&2
	exit 1
fi
if ((size > limit)); then
	echo "the $artifact artifact is $size bytes, over the $limit allowed" >&2
	exit 1
fi

archive=$(mktemp)
trap 'rm -f "$archive"' EXIT
gh api "repos/$GITHUB_REPOSITORY/actions/artifacts/$id/zip" >"$archive"
members=$(unzip -Z1 "$archive")
mkdir -p "$directory"
for file in "$@"; do
	grep -qxF -- "$file" <<<"$members" || continue
	# head stops reading at the limit, whatever size the archive declares for the file.
	unzip -p "$archive" "$file" 2>/dev/null | head -c "$((limit + 1))" >"$directory/$file" && extracted=0 || extracted=${PIPESTATUS[0]}
	if (($(stat -c %s "$directory/$file") > limit)); then
		rm -f "$directory/$file"
		echo "$file of the $artifact artifact is over the $limit bytes allowed" >&2
		exit 1
	fi
	# Under the limit head read all there was, so a failure is unzip's own: a damaged file is not taken as a shorter one.
	if [[ "$extracted" != 0 ]]; then
		rm -f "$directory/$file"
		echo "$file of the $artifact artifact could not be extracted" >&2
		exit 1
	fi
done
