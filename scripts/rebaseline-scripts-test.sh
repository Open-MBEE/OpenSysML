#!/usr/bin/env bash
# Checks scripts/rebaseline-scripts.sh against throwaway repositories: after the merge the working
# tree runs develop's scripts and actions and none of the branch's, and the commit keeps the branch's.
set -euo pipefail

scripts_script=$(cd "$(dirname "$0")" && pwd)/rebaseline-scripts.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
status=0
output=

# repository <name>: a clone whose branch rewrites a script and an action of develop's, adds one of
# each and deletes a script, merged with origin/develop as rebaseline-merge.sh leaves it.
repository() {
	local repo="$work/$1"
	git init -q -b develop "$repo"
	git -C "$repo" config user.email ci@example.com
	git -C "$repo" config user.name CI
	git -C "$repo" config commit.gpgsign false
	mkdir -p "$repo/scripts" "$repo/.github/actions/record" "$repo/internal"
	printf '#!/usr/bin/env bash\necho develop >> ran\n' >"$repo/scripts/provision.sh"
	printf '#!/usr/bin/env bash\necho develop-pin >> ran\n' >"$repo/scripts/pin.sh"
	chmod +x "$repo/scripts/provision.sh" "$repo/scripts/pin.sh"
	echo "develop's action" >"$repo/.github/actions/record/action.yml"
	echo base >"$repo/internal/a.go"
	echo ran >"$repo/.gitignore"
	git -C "$repo" add .
	git -C "$repo" commit -qm base
	git -C "$repo" checkout -q -b feat/branch
	printf '#!/usr/bin/env bash\necho branch >> ran\n' >"$repo/scripts/provision.sh"
	printf '#!/usr/bin/env bash\necho branch-added >> ran\n' >"$repo/scripts/added.sh"
	chmod +x "$repo/scripts/added.sh"
	mkdir -p "$repo/.github/actions/added"
	echo "the branch's action" >"$repo/.github/actions/record/action.yml"
	echo "the branch's own action" >"$repo/.github/actions/added/action.yml"
	git -C "$repo" rm -q scripts/pin.sh
	echo ours >"$repo/internal/a.go"
	git -C "$repo" add .
	git -C "$repo" commit -qm ours
	git -C "$repo" checkout -q develop
	echo theirs >"$repo/internal/b.go"
	git -C "$repo" add .
	git -C "$repo" commit -qm theirs
	git -C "$repo" update-ref refs/remotes/origin/develop develop
	git -C "$repo" checkout -q feat/branch
	git -C "$repo" merge -q --no-ff -m merge origin/develop
}

# scripts_of <name> <mode>: runs the script in the clone, leaving its output and exit status in $output and $status.
scripts_of() {
	local repo="$work/$1"
	status=0
	output=$(cd "$repo" && "$scripts_script" "$2" "$(git rev-parse origin/develop)" 2>&1) || status=$?
}

# provision <name>: what the job's steps do next: run a script by its path in the working tree.
provision() {
	local repo="$work/$1"
	rm -f "$repo/ran"
	(cd "$repo" && ./scripts/provision.sh && { [[ ! -e scripts/added.sh ]] || ./scripts/added.sh; } &&
		{ [[ ! -e scripts/pin.sh ]] || ./scripts/pin.sh; })
}

check() {
	local name=$1
	shift
	if "$@"; then
		echo "ok: $name"
	else
		echo "FAIL: $name (exit $status)"
		printf '%s\n' "$output" | sed 's/^/  /'
		failures=$((failures + 1))
	fi
}

ran() {
	local name=$1 want=$2
	[[ "$(tr '\n' ' ' <"$work/$name/ran")" = "$want" ]]
}

# The control: a merged tree runs the branch's scripts until the script is run over it.
repository control
provision control
check "without the script the branch's scripts are the ones run" ran control "branch branch-added "

repository swapped
scripts_of swapped develop
provision swapped
develops_alone() {
	local repo="$work/swapped"
	[[ "$status" = 0 ]] && ran swapped "develop develop-pin " &&
		[[ "$(cat "$repo/.github/actions/record/action.yml")" = "develop's action" ]] &&
		[[ ! -e "$repo/.github/actions/added" ]] && [[ ! -e "$repo/scripts/added.sh" ]] &&
		[[ "$(cat "$repo/internal/a.go")" = ours ]] &&
		GIT_INDEX_FILE="$repo.index" git -C "$repo" read-tree origin/develop &&
		GIT_INDEX_FILE="$repo.index" git -C "$repo" diff --quiet -- scripts .github/actions &&
		git -C "$repo" diff --quiet --cached HEAD
}
check "develop's scripts and actions are the ones run, the branch's are gone, and nothing else moves" develops_alone

scripts_of swapped branch
the_branchs_again() {
	local repo="$work/swapped"
	[[ "$status" = 0 ]] && [[ -z "$(git -C "$repo" status --porcelain)" ]] &&
		[[ -x "$repo/scripts/added.sh" ]] && [[ ! -e "$repo/scripts/pin.sh" ]] &&
		[[ "$(cat "$repo/.github/actions/record/action.yml")" = "the branch's action" ]]
}
check "the tree to commit holds the branch's scripts and actions again" the_branchs_again

# refused <name> <file>: the script failed naming <file> and left the tree as the recorders did.
refused() {
	local name=$1 file=$2
	[[ "$status" != 0 ]] && [[ "$output" == *"the recorders changed files under"* ]] && [[ "$output" == *"$file"* ]] &&
		[[ "$(cat "$work/$name/.github/actions/record/action.yml")" = "develop's action" ]]
}

repository rewritten
scripts_of rewritten develop
echo recorded >>"$work/rewritten/scripts/provision.sh"
scripts_of rewritten branch
check "a script the recorders rewrote is refused" refused rewritten scripts/provision.sh

repository created
scripts_of created develop
echo recorded >"$work/created/scripts/new.sh"
scripts_of created branch
check "a script the recorders created is refused" refused created scripts/new.sh

repository recreated
scripts_of recreated develop
echo recorded >"$work/recreated/scripts/added.sh"
scripts_of recreated branch
check "a script of the branch's the recorders wrote again is refused" refused recreated scripts/added.sh

repository removed
scripts_of removed develop
rm "$work/removed/scripts/pin.sh"
scripts_of removed branch
check "a script the recorders removed is refused" refused removed scripts/pin.sh

# A branch that keeps no local action has nothing under .github/actions to put back.
repository emptied
git -C "$work/emptied" rm -rq .github/actions
git -C "$work/emptied" commit -qm "the branch removes every local action"
scripts_of emptied develop
scripts_of emptied branch
nothing_to_put_back() {
	[[ "$status" = 0 ]] && [[ -z "$(git -C "$work/emptied" status --porcelain)" ]] && [[ ! -e "$work/emptied/.github/actions" ]]
}
check "a directory the branch emptied is left absent" nothing_to_put_back

repository unnamed
status=0
output=$(cd "$work/unnamed" && "$scripts_script" develop 2>&1) || status=$?
check "a run that names no commit is refused" test "$status" != 0
status=0
output=$(cd "$work/unnamed" && "$scripts_script" both "$(git rev-parse origin/develop)" 2>&1) || status=$?
check "a mode that is neither is refused" test "$status" = 2

if [[ "$failures" -gt 0 ]]; then
	echo "$failures check(s) failed"
	exit 1
fi
echo "all checks passed"
