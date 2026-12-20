#!/usr/bin/env bash
# Fails when a tracked symbolic link does not resolve to a tracked path inside the
# tree: one that dangles, has an absolute target, or reaches an untracked path such as
# .git, directly or through another link. GitHub cannot unpack the repository as an
# action (`uses: Open-MBEE/OpenSysML@<ref>`) over a link that dangles in its archive,
# so each link is resolved against the index, which is what an archive holds, rather
# than against the files of this checkout.
#
# Usage: scripts/check-symlinks.sh [directory]   (default: this repository)
# Checks the tracked links under the directory against the repository that holds it.
set -euo pipefail

dir=${1:-"$(dirname "${BASH_SOURCE[0]}")/.."}
cd "$dir"
if ! top=$(git rev-parse --show-toplevel 2>/dev/null); then
	echo "not a git repository: $(pwd -P)" >&2
	exit 2
fi

# A path as one line of a message: quoted when it holds a control character.
show() {
	local path=$1
	if [[ "$path" == *[[:cntrl:]]* ]]; then
		printf '%q' "$path"
	else
		printf '%s' "$path"
	fi
}

# Sets kind to what the index holds at the repository path $1 (none, file, dir or
# link) and object to its object name.
lookup() {
	local path=$1 entry='' meta mode
	IFS= read -r -d '' entry < <(git -C "$top" ls-files -s -z -- ":(literal)$path") || true
	kind=none
	object=
	[[ -n "$entry" ]] || return 0
	meta=${entry%%$'\t'*}
	mode=${meta%% *}
	if [[ "${entry#*$'\t'}" != "$path" || "$mode" == 160000 ]]; then
		kind=dir
	elif [[ "$mode" == 120000 ]]; then
		kind="link"
	else
		kind="file"
	fi
	object=${meta#* }
	object=${object%% *}
}

# Sets parts to the components of the link target $1. A trailing slash becomes a
# final `.`, since it too requires what precedes it to be a directory.
split() {
	local target=$1
	parts=()
	IFS=/ read -r -d '' -a parts < <(printf '%s\0' "$target") || true
	if [[ "$target" == */ ]]; then
		parts+=(.)
	fi
}

# Sets problem to why the tracked link $1 with target $2 does not resolve to a tracked
# path, or to nothing when it does. Follows the target one component at a time through
# the index, so a link in the middle of the chain must be tracked as well.
resolve() {
	# The link itself is the first of the 40 a path lookup follows on Linux.
	local link=$1 target=$2 hops=1 component candidate
	local -a at=() pending=()
	problem=
	if [[ "$link" == */* ]]; then
		IFS=/ read -r -d '' -a at < <(printf '%s\0' "${link%/*}") || true
	fi
	split "$target"
	pending=("${parts[@]}")
	while [[ ${#pending[@]} -gt 0 ]]; do
		component=${pending[0]}
		pending=("${pending[@]:1}")
		case "$component" in
		'' | .) continue ;;
		..)
			if [[ ${#at[@]} -eq 0 ]]; then
				if [[ -e "$top/$link" ]]; then
					problem="symlink leaves the tree"
				else
					problem="dangling symlink"
				fi
				return 0
			fi
			unset 'at[-1]'
			continue
			;;
		*) ;;
		esac
		candidate=$(
			IFS=/
			echo "${at[*]:+${at[*]}/}$component"
		)
		lookup "$candidate"
		case "$kind" in
		none)
			if [[ -e "$top/$candidate" || -L "$top/$candidate" ]]; then
				# Present in this checkout but in no archive of the tree: .git, a
				# build output, an untracked link.
				problem="symlink to an untracked path"
			else
				problem="dangling symlink"
			fi
			return 0
			;;
		link)
			hops=$((hops + 1))
			target=$(git -C "$top" cat-file blob "$object")
			if [[ "$hops" -gt 40 ]]; then
				problem="symlink loops or chains more than 40 links"
				return 0
			elif [[ "$target" == /* ]]; then
				problem="symlink to an absolute symlink"
				return 0
			fi
			split "$target"
			pending=("${parts[@]}" "${pending[@]}")
			;;
		file)
			if [[ ${#pending[@]} -gt 0 ]]; then
				problem="dangling symlink"
				return 0
			fi
			;;
		dir) at+=("$component") ;;
		*)
			echo "unexpected index entry kind '$kind' at $(show "$candidate")" >&2
			exit 2
			;;
		esac
	done
}

fail=0
count=0
while IFS= read -r -d '' entry; do
	# `<mode> <object> <stage>\t<path>`; 120000 is a symbolic link.
	[[ "$entry" == 120000\ * ]] || continue
	path=${entry#*$'\t'}
	object=${entry#* }
	object=${object%% *}
	count=$((count + 1))
	target=$(git -C "$top" cat-file blob "$object")
	if [[ "$target" == /* ]]; then
		problem="absolute symlink"
	else
		resolve "$path" "$target"
	fi
	if [[ -n "$problem" ]]; then
		echo "$problem: $(show "$path") -> $(show "$target")" >&2
		fail=1
	fi
done < <(git ls-files -s -z --full-name)
wait $!

if [[ "$fail" -ne 0 ]]; then
	echo "every tracked symlink must resolve to a tracked path inside the repository" >&2
	exit 1
fi
echo "$count tracked symlinks resolve to tracked paths"
