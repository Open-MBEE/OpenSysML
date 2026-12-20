#!/usr/bin/env bash
# Exercises scripts/check-symlinks.sh against throwaway repositories: a link
# to a tracked file or directory passes; a dangling, an absolute, an escaping or an
# untracked-target one fails and is named, whatever its name and wherever in a chain
# of links the fault lies.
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
	mkdir "$dir/docs"
	echo guide >"$dir/docs/guide.md"
	ln -s "$target" "$dir/sub/LICENSE"
	git -C "$dir" add -A
	echo built >"$dir/untracked"
}

# check <name> <directory> <exit code> <text the output must hold>
check() {
	local name=$1 dir=$2 want=$3 text=$4 out code=0
	out=$("$script" "$dir" 2>&1) || code=$?
	if [[ "$code" -eq "$want" && "$out" == *"$text"* ]]; then
		ok "$name"
	else
		fail "$name: exit $code, want $want with '$text'; got: $out"
	fi
}

# expect <name> <target> <exit code> <text the output must hold>
expect() {
	local name=$1 target=$2 want=$3 text=$4
	make_repo "$work/$name" "$target"
	check "$name" "$work/$name" "$want" "$text"
}

echo outside >"$work/outside"
expect resolves ../LICENSE 0 "1 tracked symlinks resolve"
expect directory ../docs 0 "1 tracked symlinks resolve"
expect directory-slash ../docs/ 0 "1 tracked symlinks resolve"
expect dangling ../../LICENSE 1 "dangling symlink: sub/LICENSE -> ../../LICENSE"
expect absolute /etc/hostname 1 "absolute symlink: sub/LICENSE -> /etc/hostname"
# A trailing slash requires a directory, so the link does not resolve to the file.
expect file-slash ../LICENSE/ 1 "dangling symlink: sub/LICENSE -> ../LICENSE/"
expect escaping ../../outside 1 "symlink leaves the tree: sub/LICENSE -> ../../outside"
expect untracked ../untracked 1 "symlink to an untracked path: sub/LICENSE -> ../untracked"
expect gitdir ../.git/HEAD 1 "symlink to an untracked path: sub/LICENSE -> ../.git/HEAD"

# A chain of links resolves only when every link in it is tracked: an untracked one
# is absent from an archive, where the tracked link then dangles.
make_repo "$work/chain" L2
ln -s ../LICENSE "$work/chain/sub/L2"
check untracked-chain "$work/chain" 1 "symlink to an untracked path: sub/LICENSE -> L2"
git -C "$work/chain" add -A
check tracked-chain "$work/chain" 0 "2 tracked symlinks resolve"

make_repo "$work/loop" L2
ln -s LICENSE "$work/loop/sub/L2"
git -C "$work/loop" add -A
check loop "$work/loop" 1 "symlink loops or chains more than 40 links: sub/LICENSE -> L2"

make_repo "$work/indirect" L2
ln -s /etc/hostname "$work/indirect/sub/L2"
git -C "$work/indirect" add -A
check absolute-chain "$work/indirect" 1 "symlink to an absolute symlink: sub/LICENSE -> L2"

# A path lookup follows at most 40 links: sub/LICENSE is the 40th above the file
# and resolves, sub/over is the 41st and does not.
make_repo "$work/deep" c38
ln -s ../LICENSE "$work/deep/sub/c0"
for i in $(seq 1 38); do
	ln -s "c$((i - 1))" "$work/deep/sub/c$i"
done
git -C "$work/deep" add -A
check chain-of-40 "$work/deep" 0 "40 tracked symlinks resolve"
ln -s LICENSE "$work/deep/sub/over"
git -C "$work/deep" add -A
check chain-of-41 "$work/deep" 1 "symlink loops or chains more than 40 links: sub/over -> LICENSE"

mkdir -p "$work/plain/sub"
ln -s ../nowhere "$work/plain/sub/LICENSE"
check not-a-repository "$work/plain" 2 "not a git repository"

make_repo "$work/newline" ../LICENSE
ln -s nowhere "$work/newline/sub/x"$'\n'"y"
git -C "$work/newline" add -A
check newline-name "$work/newline" 1 "dangling symlink: \$'sub/x\\ny' -> nowhere"

# Given a subdirectory, the links under it still resolve against the whole repository.
make_repo "$work/subdir" ../LICENSE
check subdirectory "$work/subdir/sub" 0 "1 tracked symlinks resolve"

exit "$failed"
