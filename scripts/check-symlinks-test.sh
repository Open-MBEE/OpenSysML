#!/usr/bin/env bash
# Exercises scripts/check-symlinks.sh against throwaway repositories: a link
# that resolves passes; a dangling, an absolute or an escaping one fails and is named.
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/check-symlinks.sh"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

failed=0
ok() { echo "ok   $*"; }
fail() {
	echo "FAIL $*" >&2
	failed=1
}

# A repository holding LICENSE and one tracked link, sub/LICENSE -> <target>.
make_repo() {
	local dir=$1 target=$2
	git init -q -b main "$dir"
	mkdir "$dir/sub"
	echo license >"$dir/LICENSE"
	ln -s "$target" "$dir/sub/LICENSE"
	git -C "$dir" add -A
}

# expect <name> <target> <exit code> <text the output must hold>
expect() {
	local name=$1 target=$2 want=$3 text=$4 out code=0
	make_repo "$work/$name" "$target"
	out=$("$script" "$work/$name" 2>&1) || code=$?
	if [[ "$code" -eq "$want" && "$out" == *"$text"* ]]; then
		ok "$name"
	else
		fail "$name: exit $code, want $want with '$text'; got: $out"
	fi
}

echo outside >"$work/outside"
expect resolves ../LICENSE 0 "1 tracked symlinks resolve"
expect dangling ../../LICENSE 1 "dangling symlink: sub/LICENSE -> ../../LICENSE"
expect absolute /etc/hostname 1 "absolute symlink: sub/LICENSE -> /etc/hostname"
expect escaping ../../outside 1 "symlink leaves the tree: sub/LICENSE -> ../../outside"

exit "$failed"
