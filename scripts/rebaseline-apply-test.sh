#!/usr/bin/env bash
# Checks scripts/rebaseline-apply.sh against throwaway repositories: a patch confined to the generated paths is committed
# over the merge, and one that reaches past them, or adds anything but a regular file, is refused with the merge left as it was.
set -euo pipefail

apply_script=$(cd "$(dirname "$0")" && pwd)/rebaseline-apply.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
status=0
output=
expectation=tests/corpus/testdata/spec_examples_expected.txt
training=tests/corpus/testdata/training_examples_expected.txt

# repository <name>: a clone holding a merge to apply over, and a copy of it ("$work/<name>.recorded") the
# recorders are played in.
repository() {
	local repo="$work/$1"
	git init -q -b feat/branch "$repo"
	git -C "$repo" config user.email ci@example.com
	git -C "$repo" config user.name CI
	git -C "$repo" config commit.gpgsign false
	mkdir -p "$repo/tests/corpus/testdata" "$repo/tests/export/testdata/convert" "$repo/scripts" "$repo/.github/workflows"
	echo merged >"$repo/$expectation"
	echo clean >"$repo/$training"
	echo merged >"$repo/tests/export/testdata/convert/a.golden.ttl"
	echo source >"$repo/tests/export/testdata/convert/a.sysml"
	echo "count: 1" >"$repo/README.md"
	echo "echo develop" >"$repo/scripts/provision.sh"
	echo "on: push" >"$repo/.github/workflows/ci.yml"
	git -C "$repo" add .
	git -C "$repo" commit -qm merge
	git clone -q "$repo" "$repo.recorded"
	git -C "$repo.recorded" config user.email ci@example.com
	git -C "$repo.recorded" config user.name CI
	git -C "$repo.recorded" config commit.gpgsign false
	printf '## Movement\n\none record moved\n' >"$repo.summary"
}

# recorded <name>: commits what the caller changed in the recorders' copy and writes the patch the record job hands on.
recorded() {
	local repo="$work/$1"
	git -C "$repo.recorded" add -A
	git -C "$repo.recorded" commit -qm recorded --allow-empty
	git -C "$repo.recorded" checkout -q --detach HEAD^
	git -C "$repo.recorded" diff --binary --full-index --no-renames HEAD 'HEAD@{1}' >"$repo.patch"
}

# apply <name>: runs the script in the clone, leaving its output and exit status in $output and $status.
apply() {
	local repo="$work/$1"
	status=0
	output=$(cd "$repo" && GENERATED_PATHS=$'tests/corpus/testdata/spec_examples_expected.txt\ntests/export/testdata/convert\n' \
		DOC_COUNT_PATHS=$'README.md\n' "$apply_script" "$repo.patch" "$repo.summary" "$(git -C "$repo.recorded" rev-parse 'HEAD^{tree}')" 2>&1) || status=$?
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

# committed <name>: one commit over the merge holds exactly the recorded tree, with the summary as its message.
committed() {
	local repo="$work/$1"
	[[ "$status" = 0 ]] && [[ -z "$(git -C "$repo" status --porcelain)" ]] &&
		[[ "$(git -C "$repo" rev-list --count HEAD)" = 2 ]] &&
		[[ "$(git -C "$repo" rev-parse 'HEAD^{tree}')" = "$(git -C "$repo.recorded" rev-parse 'HEAD@{1}^{tree}')" ]] &&
		[[ "$(git -C "$repo" log -1 --format=%s)" = "chore(baselines): re-record after merging develop" ]] &&
		git -C "$repo" log -1 --format=%b | grep -qx "one record moved"
}

# refused <name> <message>: the script failed with <message> and left the merge as it was, tree and index.
refused() {
	local repo="$work/$1" message=$2
	[[ "$status" != 0 ]] && [[ "$output" == *"$message"* ]] &&
		[[ "$(git -C "$repo" rev-list --count HEAD)" = 1 ]] &&
		[[ -z "$(git -C "$repo" status --porcelain --untracked-files=all)" ]] &&
		[[ "$(cat "$repo/scripts/provision.sh")" = "echo develop" ]] && [[ ! -e "$repo/scripts/added.sh" ]]
}

repository generated
echo recorded >"$work/generated.recorded/$expectation"
echo recorded >"$work/generated.recorded/tests/export/testdata/convert/a.golden.ttl"
echo added >"$work/generated.recorded/tests/export/testdata/convert/b.golden.ttl"
printf 'a\0b' >"$work/generated.recorded/tests/export/testdata/convert/c.sha256"
echo "count: 2" >"$work/generated.recorded/README.md"
recorded generated
apply generated
check "changes confined to the generated paths and the count pages are committed" committed generated

repository deleted
git -C "$work/deleted.recorded" rm -q tests/export/testdata/convert/a.golden.ttl
recorded deleted
apply deleted
check "a golden the recorders removed is removed" committed deleted

repository nothing
recorded nothing
apply nothing
unchanged() {
	[[ "$status" = 0 ]] && [[ "$output" == *"nothing re-recorded"* ]] && [[ "$(git -C "$work/nothing" rev-list --count HEAD)" = 1 ]]
}
check "an empty patch leaves the merge alone" unchanged

repository script
echo "echo branch" >"$work/script.recorded/scripts/provision.sh"
echo recorded >"$work/script.recorded/$expectation"
recorded script
apply script
check "a change to a script is refused" refused script "scripts/provision.sh"

repository workflow
echo "on: pull_request_target" >"$work/workflow.recorded/.github/workflows/ci.yml"
recorded workflow
apply workflow
check "a change to a workflow is refused" refused workflow ".github/workflows/ci.yml"

repository added
echo "echo added" >"$work/added.recorded/scripts/added.sh"
recorded added
apply added
check "a file added outside the generated paths is refused" refused added "scripts/added.sh"

repository fixture
echo changed >"$work/fixture.recorded/tests/export/testdata/convert/a.sysml"
recorded fixture
apply fixture
check "a change to a source fixture under a generated directory is refused" refused fixture "tests/export/testdata/convert/a.sysml"

repository training
echo recorded >"$work/training.recorded/$training"
recorded training
apply training
check "a change to the training expectation is refused" refused training "never re-recorded"

repository link
ln -sf ../../../../scripts/provision.sh "$work/link.recorded/tests/export/testdata/convert/a.golden.ttl"
recorded link
apply link
check "a symbolic link in a generated path is refused" refused link "other than a regular file"

repository program
chmod +x "$work/program.recorded/$expectation"
recorded program
apply program
check "an executable in a generated path is refused" refused program "other than a regular file"

repository stale
echo recorded >"$work/stale.recorded/$expectation"
recorded stale
echo moved >"$work/stale/$expectation"
git -C "$work/stale" commit -qa --amend -m merge
apply stale
check "a merge that is not the tree recorded over is refused" refused stale "not the tree the recorders ran over"

repository settled
recorded settled
echo settled-otherwise >"$work/settled/$expectation"
git -C "$work/settled" commit -qa --amend -m merge
apply settled
check "an empty patch over a merge settled otherwise is refused" refused settled "not the tree the recorders ran over"

repository dirty
echo recorded >"$work/dirty.recorded/$expectation"
recorded dirty
echo left >"$work/dirty/README.md"
apply dirty
uncommitted() { [[ "$status" != 0 ]] && [[ "$output" == *"the merge is not committed"* ]]; }
check "a merge left uncommitted is refused" uncommitted

repository absent
rm -f "$work/absent.patch"
apply absent
check "a missing patch is refused" refused absent "left no patch"

if [[ "$failures" -gt 0 ]]; then
	echo "$failures check(s) failed"
	exit 1
fi
echo "all checks passed"
