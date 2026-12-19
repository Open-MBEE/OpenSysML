#!/usr/bin/env bash
# rebaseline-scripts.sh develop|branch <develop-commit>: makes scripts/ and .github/actions in the working tree
# <develop-commit>'s, so ci:rebaseline provisions what it records against with none of the labelled branch's, or the branch's again.
set -euo pipefail

mode=${1:?usage: rebaseline-scripts.sh develop|branch <develop-commit>}
develop=${2:?usage: rebaseline-scripts.sh develop|branch <develop-commit>}
paths=(scripts .github/actions)

case "$mode" in
develop)
	rm -rf -- "${paths[@]}"
	git restore --source="$develop" --worktree -- "${paths[@]}"
	;;
branch)
	# A script the recorders rewrote is not put back over; an index of develop's tree tells, whatever the branch tracks.
	index=$(mktemp)
	trap 'rm -f "$index"' EXIT
	GIT_INDEX_FILE=$index git read-tree "$develop"
	changed=$(GIT_INDEX_FILE=$index git diff --name-only -- "${paths[@]}"
		GIT_INDEX_FILE=$index git ls-files --others --exclude-standard -- "${paths[@]}")
	if [[ -n "$changed" ]]; then
		printf 'the recorders changed files under %s:\n%s\n' "${paths[*]}" "$changed" >&2
		exit 1
	fi
	rm -rf -- "${paths[@]}"
	for path in "${paths[@]}"; do
		# A directory the branch keeps nothing in is left absent.
		[[ -z "$(git ls-files -- "$path")" ]] || git restore --worktree -- "$path"
	done
	;;
*)
	echo "usage: rebaseline-scripts.sh develop|branch <develop-commit>" >&2
	exit 2
	;;
esac
