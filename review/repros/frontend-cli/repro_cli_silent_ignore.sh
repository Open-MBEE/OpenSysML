#!/usr/bin/env bash
# Finding 8: standalone CLI modes silently ignore other operation flags and exit 0.
# Runs every case and exits 1 when any case reproduces the defect.
set -euo pipefail
cd "$(dirname "$0")/../../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/sysml" ./cmd/sysml

fail=0
check() {
	local expected="$1"
	shift
	set +e
	"$tmp/sysml" "$@" >"$tmp/out" 2>"$tmp/err"
	local status=$?
	set -e
	echo "sysml $* -> exit $status, stdout $(wc -c <"$tmp/out") bytes, stderr: $(cat "$tmp/err")"
	if [ "$status" -eq 0 ] && [ -s "$tmp/out" ] && [ -z "$(cat "$tmp/err")" ] && [[ "$*" == $expected ]]; then
		echo "BUG: the standalone mode succeeded and silently ignored the other flag(s)" >&2
		fail=1
	fi
}

check "-html-default-css -bundle ." -html-default-css -bundle .
check "-metamodel-table -compile X" -metamodel-table -compile X
check "-html-default-css -import-diagram /nonexistent.drawio" -html-default-css -import-diagram /nonexistent.drawio

# -bundle DIR -list views ignores -list and enters the bundle branch: it fails only
# because DIR is not a project, not because the flags are mutually exclusive.
mkdir -p "$tmp/notaproject"
set +e
"$tmp/sysml" -bundle "$tmp/notaproject" -list views >"$tmp/out" 2>"$tmp/err"
status=$?
set -e
echo "sysml -bundle $tmp/notaproject -list views -> exit $status, stderr: $(cat "$tmp/err")"
if grep -q "cannot bundle" "$tmp/err"; then
	echo "BUG: -bundle -list entered the bundle branch and ignored -list" >&2
	fail=1
fi

exit "$fail"
