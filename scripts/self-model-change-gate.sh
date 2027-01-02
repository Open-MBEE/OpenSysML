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
for rev in "$from" "$head"; do
	if ! git rev-parse --verify --quiet "$rev^{commit}" >/dev/null; then
		echo "✗ $rev is no commit of this checkout: fetch it, then run the gate again" >&2
		exit 2
	fi
done
if ! base=$(git merge-base "$from" "$head"); then
	echo "✗ this checkout holds no merge base of $from and $head: it is shallow or the two share no history." >&2
	echo "Fetch the whole history (git fetch --unshallow, or fetch-depth: 0 in a workflow), then run the gate again." >&2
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

# Writes the facts of revision $1, checked out at $work/$2, to $work/$2.facts.
facts() {
	git worktree add --quiet --detach "$work/$2" "$1"
	if ! (cd "$work/$2" && bash -c "${SELF_MODEL_FACTS_COMMAND:-go run -C tools ./cmd/self-model-facts -facts}") >"$work/$2.facts"; then
		echo "✗ the facts of ${1:0:10} could not be listed: the facts command failed in a checkout of that commit" >&2
		exit 2
	fi
}

# A base branch that has not yet received the command (main before the release that carries it) has no facts.
if ! git cat-file -e "$base:$tool/facts.go" 2>/dev/null; then
	echo "✓ skipped: the merge base ${base:0:10} predates $tool, so there are no base facts to compare with"
	exit 0
fi
if ! git cat-file -e "$head:$tool/facts.go" 2>/dev/null; then
	echo "✗ ${head:0:10} removes $tool, which lists the facts this gate compares" >&2
	exit 1
fi

facts "$base" base
facts "$head" head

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
