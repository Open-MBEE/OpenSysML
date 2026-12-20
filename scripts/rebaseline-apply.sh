#!/usr/bin/env bash
# rebaseline-apply.sh <patch> <summary> <tree>: commits what ci:rebaseline's recorders changed over the merge checked out (of <tree>, as they had it), from <patch> (git diff --binary) as data.
# It runs beside the token that pushes, so it refuses a patch reaching outside $GENERATED_PATHS and $DOC_COUNT_PATHS or adding anything but a regular file.
set -euo pipefail

patch=${1:?usage: rebaseline-apply.sh <patch> <summary> <tree>}
summary=${2:?usage: rebaseline-apply.sh <patch> <summary> <tree>}
tree=${3:?usage: rebaseline-apply.sh <patch> <summary> <tree>}
: "${GENERATED_PATHS:?GENERATED_PATHS lists the generated paths}" "${DOC_COUNT_PATHS?DOC_COUNT_PATHS lists the pages carrying a generated block}"
outside=$(dirname "$0")/rebaseline-outside.sh
training=tests/corpus/testdata/training_examples_expected.txt

if [[ -n "$(git status --porcelain)" ]]; then
	echo "the merge is not committed; nothing is applied over it" >&2
	exit 1
fi
# A merge driver develop changed since may settle the same merge otherwise: what is pushed is what the recorders ran over.
if [[ "$(git rev-parse 'HEAD^{tree}')" != "$tree" ]]; then
	echo "the merge made here is not the tree the recorders ran over ($tree); apply the label again" >&2
	exit 1
fi
if [[ ! -f "$patch" || -L "$patch" ]]; then
	echo "the recorders left no patch" >&2
	exit 1
fi
if [[ ! -s "$patch" ]]; then
	echo "nothing re-recorded; the merge alone is pushed"
	exit 0
fi
# The index alone: a file of the patch is never written to the working tree, and a refusal leaves the merge as it was.
trap 'git reset -q' EXIT
if ! git apply --cached --whitespace=nowarn -- "$patch"; then
	echo "the recorded changes do not apply to the merge of this head with the develop recorded over" >&2
	exit 1
fi
changed=$(git -c core.quotePath=false diff --cached --name-only --no-renames)
if grep -qxF "$training" <<< "$changed"; then
	echo "the recorders changed $training, which is never re-recorded" >&2
	exit 1
fi
other=$("$outside" "$GENERATED_PATHS"$'\n'"$DOC_COUNT_PATHS" <<< "$changed")
if [[ -n "$other" ]]; then
	printf 'the recorders changed files outside the generated paths:\n%s\n' "$other" >&2
	exit 1
fi
# A recorded file is a regular, non-executable one: no symbolic link, submodule or program.
modes=$(git diff --cached --raw --no-renames --abbrev=40 | awk '$2 != "100644" && $2 != "000000" { print $2 }')
if [[ -n "$modes" ]]; then
	printf 'the recorders left something other than a regular file (mode %s)\n' "$modes" >&2
	exit 1
fi
{
	echo "chore(baselines): re-record after merging develop"
	echo
	# The summary is the recorders' own, so it is bounded before it is a commit message.
	if [[ -f "$summary" && ! -L "$summary" ]]; then head -c 60000 -- "$summary"; fi
} | git commit -q -F -
# The working tree follows the commit; a file the patch removed is still there, untracked.
git reset -q --hard HEAD
git clean -qfd
