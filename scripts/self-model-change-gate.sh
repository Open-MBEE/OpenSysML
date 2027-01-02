#!/usr/bin/env bash
# Fails when a change moves a fact `self-model-facts -facts` lists (a package, a pass, an RPC, an MCP
# tool, a flag or a variable) between the merge base and the head and edits nothing under examples/self-model.

# Usage: scripts/self-model-change-gate.sh <base> [head]   (head defaults to HEAD)
# SELF_MODEL_FACTS_COMMAND replaces the command that prints a tree's facts; the script's own test sets it.
set -euo pipefail

if [[ $# -lt 1 || $# -gt 2 ]]; then
	echo "usage: $0 <base> [head]" >&2
	exit 2
fi
head=${2:-HEAD}
model=examples/self-model
tool=tools/cmd/self-model-facts

cd "$(git rev-parse --show-toplevel)"
# A merge group names its base branch as refs/heads/<branch>, which the checkout holds as origin/<branch>.
from=${1/#refs\/heads\//origin/}
if ! base=$(git merge-base "$from" "$head"); then
	echo "no merge base of $from and $head" >&2
	exit 2
fi
head=$(git rev-parse --verify "$head^{commit}")

work=$(mktemp -d)
cleanup() {
	git worktree remove --force "$work/base" 2>/dev/null || true
	git worktree remove --force "$work/head" 2>/dev/null || true
	rm -rf "$work"
}
trap cleanup EXIT

# Prints the facts of revision $1, checked out at $work/$2.
facts() {
	git worktree add --quiet --detach "$work/$2" "$1"
	if [[ -n "${SELF_MODEL_FACTS_COMMAND:-}" ]]; then
		(cd "$work/$2" && bash -c "$SELF_MODEL_FACTS_COMMAND")
	else
		go run -C "$work/$2/tools" ./cmd/self-model-facts -facts
	fi
}

if [[ -z "${SELF_MODEL_FACTS_COMMAND:-}" ]] && ! git cat-file -e "$base:$tool/facts.go" 2>/dev/null; then
	echo "✓ the merge base ${base:0:10} predates $tool -facts: nothing to compare the head's facts with"
	exit 0
fi

facts "$base" base >"$work/base.facts"
facts "$head" head >"$work/head.facts"

moved=$(diff "$work/base.facts" "$work/head.facts" | sed -n 's/^< /  removed: /p; s/^> /  added:   /p' || true)
if [[ -z "$moved" ]]; then
	echo "✓ no fact the self-model enumerates moved between ${base:0:10} and ${head:0:10}"
	exit 0
fi
if ! git diff --quiet "$base" "$head" -- "$model"; then
	echo "✓ facts the self-model enumerates moved and $model changes with them:"
	echo "$moved"
	exit 0
fi

echo "✗ facts the self-model enumerates moved between ${base:0:10} and ${head:0:10}, and nothing under $model changed:" >&2
echo "$moved" >&2
echo "A change to a package, a pass, an RPC or a public surface updates the model in the same pull request:" >&2
echo "edit the file under $model that names it (layers.sysml and units.sysml the packages, pipeline.sysml" >&2
echo "the passes, surfaces.sysml the RPCs, tools, flags and variables); see $model/README.md." >&2
exit 1
