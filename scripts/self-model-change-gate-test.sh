#!/usr/bin/env bash
# Exercises scripts/self-model-change-gate.sh on a throwaway repository whose facts are the lines of a
# file: unmoved facts pass, a moved fact fails unless the model changes, and the base is the merge base.
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/self-model-change-gate.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
export SELF_MODEL_FACTS_COMMAND='cat facts'

failed=0
out_of_last=""
ok() { echo "ok   $*"; }
fail() {
	echo "FAIL $*" >&2
	failed=1
}

repo="$work/repo"
git init -q -b develop "$repo"
git -C "$repo" config user.email test@example.com
git -C "$repo" config user.name test
echo readme >"$repo/README.md"
git -C "$repo" add -A
git -C "$repo" commit -q -m "before the facts command"
git -C "$repo" branch main
mkdir -p "$repo/examples/self-model" "$repo/tools/cmd/self-model-facts"
echo 'package main' >"$repo/tools/cmd/self-model-facts/facts.go"
printf 'package internal/a\nrpc Load\n' >"$repo/facts"
echo 'package M;' >"$repo/examples/self-model/layers.sysml"
echo code >"$repo/code.go"
git -C "$repo" add -A
git -C "$repo" commit -q -m base

first=$(git -C "$repo" rev-parse HEAD)
# branch <name>: a branch from the first commit, left checked out.
branch() {
	git -C "$repo" checkout -q -b "$1" "$first"
}
commit() {
	git -C "$repo" add -A
	git -C "$repo" commit -q -m "$1"
}

# check <name> <base> <head> <exit code> <text the output must hold>
check() {
	local name=$1 base=$2 head=$3 want=$4 text=$5 out code=0
	out=$(cd "$repo" && "$script" "$base" "$head" 2>&1) || code=$?
	out_of_last=$out
	if [[ "$code" -eq "$want" && "$out" == *"$text"* ]]; then
		ok "$name"
	else
		fail "$name: exit $code, want $want with '$text'; got: $out"
	fi
}

branch code-only
echo more >>"$repo/code.go"
commit "code only"
check "a change that moves no fact passes" develop code-only 0 "no fact the self-model enumerates moved"

branch fact-only
echo 'rpc Render' >>"$repo/facts"
commit "an RPC without the model"
check "an added fact without the model fails" develop fact-only 1 "added:   rpc Render"

branch fact-removed
printf 'rpc Load\n' >"$repo/facts"
commit "a package removed without the model"
check "a removed fact without the model fails" develop fact-removed 1 "removed: package internal/a"

branch fact-and-model
echo 'rpc Render' >>"$repo/facts"
echo 'package M { part render; }' >"$repo/examples/self-model/layers.sysml"
commit "an RPC with the model"
check "a moved fact with the model passes" develop fact-and-model 0 "changes with them"

branch model-only
echo 'package N;' >"$repo/examples/self-model/layers.sysml"
commit "the model alone"
check "a model change alone passes" develop model-only 0 "no fact the self-model enumerates moved"

# The base branch gains a fact after the branch was cut: the branch did not move it.
git -C "$repo" checkout -q develop
echo 'rpc Export' >>"$repo/facts"
commit "develop moves on"
check "what the base gained since the merge base is not the change's" develop code-only 0 "no fact the self-model enumerates moved"
check "the moved fact is still the change's" develop fact-only 1 "added:   rpc Render"

# A merge group's base is a branch the checkout holds only as a remote-tracking ref.
git -C "$repo" update-ref refs/remotes/origin/queue develop
check "a merge group's refs/heads base is read as origin's" refs/heads/queue fact-only 1 "added:   rpc Render"

# A branch that merged the base branch in: the merge base is the merged commit, so its facts are not the change's.
branch merged-in
git -C "$repo" merge -q --no-edit develop
echo merged >>"$repo/code.go"
commit "code after merging develop in"
check "a merge of the base branch brings none of its facts" develop merged-in 0 "no fact the self-model enumerates moved"
echo 'rpc Render' >>"$repo/facts"
commit "an RPC after merging develop in"
check "a fact moved after such a merge is the change's alone" develop merged-in 1 "added:   rpc Render"
if [[ "$out_of_last" == *"rpc Export"* ]]; then
	fail "a merge of the base branch counted its fact: $out_of_last"
fi

# A pull request is checked out as the merge commit of its head into the base, forks included.
git -C "$repo" checkout -q -b from-a-fork develop
echo 'rpc Fork' >>"$repo/facts"
commit "an RPC from a fork"
git -C "$repo" checkout -q develop
echo later >>"$repo/code.go"
commit "develop moves on again"
git -C "$repo" checkout -q --detach develop
git -C "$repo" merge -q --no-edit from-a-fork
check "a pull request's merge commit is read against the base it merges into" develop HEAD 1 "added:   rpc Fork"

# A base branch that has not received the facts command yet, as main before the release carrying it.
check "a base without the facts command is skipped, and says so" main fact-only 0 "skipped: the merge base"

git -C "$repo" checkout -q -b tool-file-renamed code-only
git -C "$repo" mv tools/cmd/self-model-facts/facts.go tools/cmd/self-model-facts/list.go
commit "a file of the facts command renamed"
check "renaming a file of the facts command moves no fact" develop tool-file-renamed 0 "no fact the self-model enumerates moved"

git -C "$repo" checkout -q -b tool-removed fact-only
git -C "$repo" rm -q -r tools
commit "the facts command removed"
check "removing the facts command fails" develop tool-removed 1 "removes tools/cmd/self-model-facts"

check "a base that is no commit fails and names it" origin/absent fact-only 2 "origin/absent is no commit of this checkout"
out=$(cd "$repo" && SELF_MODEL_FACTS_COMMAND='exit 3' "$script" develop code-only 2>&1) && code=0 || code=$?
if [[ "$code" -eq 2 && "$out" == *"could not be listed"* ]]; then
	ok "a facts command that fails is reported"
else
	fail "a failing facts command: exit $code; got: $out"
fi

# A shallow checkout holds the two tips and not their merge base.
git clone -q --depth 1 --no-single-branch "file://$repo" "$work/shallow"
out=$(cd "$work/shallow" && "$script" origin/develop origin/fact-only 2>&1) && code=0 || code=$?
if [[ "$code" -eq 2 && "$out" == *"holds no merge base"*"fetch-depth: 0"* ]]; then
	ok "a shallow checkout without the merge base fails and says how to fetch it"
else
	fail "a shallow checkout: exit $code; got: $out"
fi

code=0
out=$(cd "$repo" && "$script" 2>&1) || code=$?
if [[ "$code" -eq 2 && "$out" == *usage* ]]; then
	ok "no argument is a usage error"
else
	fail "no argument: exit $code; got: $out"
fi
if [[ -n "$(git -C "$repo" worktree list | sed 1d)" ]]; then
	fail "a worktree is left behind: $(git -C "$repo" worktree list)"
else
	ok "no worktree is left behind"
fi

exit "$failed"
