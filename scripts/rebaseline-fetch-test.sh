#!/usr/bin/env bash
# Checks scripts/rebaseline-fetch.sh against a stand-in for gh serving throwaway archives: the named files are
# extracted, and an artifact or a file over the limit is refused without being written out.
set -euo pipefail

fetch_script=$(cd "$(dirname "$0")" && pwd)/rebaseline-fetch.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
failures=0
status=0
output=

# The stand-in answers the two calls the script makes from $ARCHIVE; $LISTED_SIZE overrides the size it lists.
mkdir "$work/bin"
cat >"$work/bin/gh" <<'GH'
#!/usr/bin/env bash
case "$2" in
	repos/owner/repo/actions/runs/7/artifacts\?name=rebaseline-record)
		[[ -f "$ARCHIVE" ]] && echo "42 ${LISTED_SIZE:-$(stat -c %s "$ARCHIVE")}"
		exit 0 ;;
	repos/owner/repo/actions/artifacts/42/zip) cat "$ARCHIVE" ;;
	*) echo "unexpected gh call: $*" >&2; exit 1 ;;
esac
GH
chmod +x "$work/bin/gh"

# archive <name>: zips what the caller left in "$work/<name>.in".
archive() {
	(cd "$work/$1.in" && zip -qr "$work/$1.zip" .)
}

# fetch <name> [<variable>=<value>...]: runs the script over the archive, into "$work/<name>.out".
fetch() {
	local name=$1
	shift
	status=0
	output=$(env PATH="$work/bin:$PATH" GH_TOKEN=x GITHUB_REPOSITORY=owner/repo GITHUB_RUN_ID=7 ARCHIVE="$work/$name.zip" \
		REBASELINE_FETCH_LIMIT=4096 "$@" "$fetch_script" rebaseline-record "$work/$name.out" rebaseline.patch theirs tree rebaseline-summary.md 2>&1) || status=$?
}

check() {
	local check=$1
	shift
	if "$@"; then
		echo "ok   $check"
	else
		echo "FAIL $check (status $status): $output"
		failures=$((failures + 1))
	fi
}

fetched() {
	[[ "$status" = 0 ]] || return 1
	local file
	for file in "$@"; do
		cmp -s "$work/$name.in/$file" "$work/$name.out/$file" || return 1
	done
}

refused() {
	[[ "$status" != 0 && "$output" = *"$2"* && -z "$(ls -A "$work/$1.out" 2>/dev/null)" ]]
}

name=whole
mkdir "$work/$name.in"
printf 'diff --git a/x b/x\n' >"$work/$name.in/rebaseline.patch"
echo 0123456789012345678901234567890123456789 >"$work/$name.in/theirs"
echo 9876543210987654321098765432109876543210 >"$work/$name.in/tree"
echo "## Movement" >"$work/$name.in/rebaseline-summary.md"
archive $name
fetch $name
check "the named files are extracted" fetched rebaseline.patch theirs tree rebaseline-summary.md

name=empty
mkdir "$work/$name.in"
: >"$work/$name.in/rebaseline.patch"
echo 0123456789012345678901234567890123456789 >"$work/$name.in/theirs"
archive $name
fetch $name
check "an empty patch is extracted empty" fetched rebaseline.patch theirs
check "a file the artifact does not hold is left absent" test ! -e "$work/$name.out/tree"

name=other
mkdir -p "$work/$name.in/sub"
echo 0123456789012345678901234567890123456789 >"$work/$name.in/theirs"
echo stray >"$work/$name.in/stray"
echo nested >"$work/$name.in/sub/theirs"
ln -s /etc/passwd "$work/$name.in/tree"
(cd "$work/$name.in" && zip -qry "$work/$name.zip" .)
fetch $name
check "nothing but the named files is extracted" test "$status" = 0 -a "$(cd "$work/$name.out" && echo *)" = "theirs tree"
check "a symbolic link is extracted as a regular file" test -f "$work/$name.out/tree" -a ! -L "$work/$name.out/tree"

name=bomb
mkdir "$work/$name.in"
head -c 1000000 /dev/zero >"$work/$name.in/rebaseline.patch"
archive $name
fetch $name
check "a file that inflates past the limit is refused" refused $name "rebaseline.patch of the rebaseline-record artifact is over"

name=damaged
mkdir "$work/$name.in"
echo "the recorded patch" >"$work/$name.in/rebaseline.patch"
(cd "$work/$name.in" && zip -q0r "$work/$name.zip" .)
sed -i 's/the recorded patch/THE RECORDED PATCH/' "$work/$name.zip"
fetch $name
check "a file that does not extract whole is refused" refused $name "rebaseline.patch of the rebaseline-record artifact could not be extracted"

name=stored
mkdir "$work/$name.in"
echo small >"$work/$name.in/theirs"
archive $name
fetch $name LISTED_SIZE=4097
check "an artifact stored over the limit is refused" refused $name "is 4097 bytes, over the 4096 allowed"

fetch missing
check "a run without the artifact is refused" refused missing "holds no rebaseline-record artifact"

if [[ "$failures" != 0 ]]; then
	echo "$failures check(s) failed"
	exit 1
fi
echo "all checks passed"
