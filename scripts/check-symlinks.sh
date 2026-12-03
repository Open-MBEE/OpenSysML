#!/usr/bin/env bash
# Fails when a tracked symbolic link does not resolve to a tracked path inside the
# tree: one that dangles, has an absolute target, or names an untracked path such as
# .git. GitHub cannot unpack the repository as an action
# (`uses: Open-MBEE/OpenSysML@<ref>`) over a link that dangles in its archive.
#
# Usage: scripts/check-symlinks.sh [directory]   (default: this repository)
set -euo pipefail

root=${1:-"$(dirname "${BASH_SOURCE[0]}")/.."}
cd "$root"
root=$(pwd -P)

fail=0
count=0
while IFS= read -r -d '' entry; do
	# `<mode> <object> <stage>\t<path>`; 120000 is a symbolic link.
	[[ "$entry" == 120000\ * ]] || continue
	path=${entry#*$'\t'}
	count=$((count + 1))
	target=$(git cat-file blob "$(cut -d' ' -f2 <<<"$entry")")
	if [[ "$target" == /* ]]; then
		echo "absolute symlink: $path -> $target" >&2
		fail=1
	elif [[ ! -e "$path" ]]; then
		echo "dangling symlink: $path -> $target" >&2
		fail=1
	else
		resolved=$(realpath -- "$path")
		if [[ "$resolved" != "$root" && "$resolved" != "$root"/* ]]; then
			echo "symlink leaves the tree: $path -> $target" >&2
			fail=1
		elif [[ "$resolved" != "$root" && -z "$(git ls-files -- ":(literal)${resolved#"$root"/}" | head -n 1)" ]]; then
			# Present in this checkout but in no archive of the tree: .git, a build output.
			echo "symlink to an untracked path: $path -> $target" >&2
			fail=1
		fi
	fi
done < <(git ls-files -s -z)

if [[ "$fail" -ne 0 ]]; then
	echo "every tracked symlink must resolve to a tracked path inside the repository" >&2
	exit 1
fi
echo "$count tracked symlinks resolve to tracked paths"
