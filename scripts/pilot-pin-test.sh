#!/usr/bin/env bash
# Checks pilot_fetch_subtrees in scripts/pilot-pin.sh against a throwaway release
# repository, so the pin, the stamp and the empty-subtree refusal are the only
# things under test and no network is needed.
set -euo pipefail

pin_script=$(cd "$(dirname "$0")" && pwd)/pilot-pin.sh
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# A release repository with one tag: a populated subtree, an empty one, a pair the
# multi-target case fetches together, and two grammars the file case fetches one of.
release="$work/release"
git -C "$work" init -q release
git -C "$release" config user.email ci@example.com
git -C "$release" config user.name CI
mkdir -p "$release/sysml.library.xmi/Domain" "$release/empty.subtree" "$release/pair/a" "$release/pair/b" "$release/grammar"

# stub_xmi writes a minimal XMI document at each path given.
stub_xmi() {
	local paths=("$@")
	local path
	for path in "${paths[@]}"; do
		echo '<xmi/>' >"$path"
	done
}
stub_xmi "$release/sysml.library.xmi/Domain/Quantities.sysmlx" "$release/sysml.library.xmi/Kernel.kermlx" \
	"$release/pair/a/A.sysmlx" "$release/pair/b/B.sysmlx"
echo notes >"$release/empty.subtree/README.md"
echo 'grammar Example;' >"$release/grammar/Example.xtext"
echo 'grammar Other;' >"$release/grammar/Other.xtext"
git -C "$release" add .
git -C "$release" -c commit.gpgsign=false commit -qm release
git -C "$release" tag test-tag
commit=$(git -C "$release" rev-parse HEAD)

failures=0
status=0
output=
# What pilot_fetch_subtrees prints before it re-downloads a destination that differs from its pin.
changed_copy='Changed copy'

# The manifest pins the fetch reads: none to begin with, as under an overridden pin.
manifests="$work/pilot-manifests.sha256"
: >"$manifests"

# fetch <commit the pin expects> <entries...>: runs pilot_fetch_subtrees the way the
# download scripts do (errexit on, XMI globs), leaving its output and exit status
# in $output and $status.
fetch() {
	local expected_commit=$1
	shift
	local subtrees=("$@")
	status=0
	output=$(
		PILOT_TAG=test-tag PILOT_RELEASE_REPO="file://$release" PILOT_RELEASE_COMMIT="$expected_commit" \
			PILOT_MANIFESTS="$manifests" bash -euo pipefail -c '
				. "$1"; shift
				pilot_from_release
				PILOT_FETCH_GLOBS=("*.sysmlx" "*.kermlx")
				pilot_fetch_subtrees "$@"
			' bash "$pin_script" "${subtrees[@]}" 2>&1
	) || status=$?
}

# clone <dir> <paths...>: runs pilot_clone the way download-pilot-grammars.sh does,
# leaving its output and exit status in $output and $status.
clone() {
	local dir=$1
	shift
	status=0
	output=$(
		PILOT_TAG=test-tag PILOT_RELEASE_REPO="file://$release" PILOT_RELEASE_COMMIT="$commit" \
			bash -euo pipefail -c '
				. "$1"; shift
				pilot_from_release
				pilot_clone "$@"
			' bash "$pin_script" "$dir" "$@" 2>&1
	) || status=$?
}

count_xmi() {
	local dir=$1
	find "$dir" -type f \( -name '*.sysmlx' -o -name '*.kermlx' \) 2>/dev/null | wc -l | tr -d ' '
}

pass() {
	echo "ok   $1"
}

fail() {
	echo "FAIL $1" >&2
	printf '     %s\n' "$output" >&2
	failures=$((failures + 1))
}

target="$work/dest/pilot-library-xmi"
pin="test-tag $commit file://$release"

name="a populated subtree is installed and stamped"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $(count_xmi "$target") -eq 2 ]] && [[ $(cat "$target/.pilot-pin") == "$pin" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a destination at the current pin is left alone"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"Already present"* ]] && [[ $(count_xmi "$target") -eq 2 ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination that lost a file is re-fetched whole"
lost=$(find "$target" -type f -name '*.sysmlx' | LC_ALL=C sort | head -n 1)
rm "$lost"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"$changed_copy"* ]] && [[ -f "$lost" ]] && [[ $(count_xmi "$target") -eq 2 ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination with an edited file is re-fetched"
original=$(cat "$lost")
echo "edited" >>"$lost"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"$changed_copy"* ]] && [[ $(cat "$lost") == "$original" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination with an added file is re-fetched"
echo "<xmi/>" >"$target/Added.sysmlx"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"$changed_copy"* ]] && [[ ! -e "$target/Added.sysmlx" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination with an added link is re-fetched"
echo "<xmi/>" >"$work/Outside.sysmlx"
ln -s "$work/Outside.sysmlx" "$target/Linked.sysmlx"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"$changed_copy"* ]] && [[ ! -e "$target/Linked.sysmlx" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination with an added linked directory is re-fetched"
mkdir "$work/outside-xmi"
echo "<xmi/>" >"$work/outside-xmi/Outside.sysmlx"
ln -s "$work/outside-xmi" "$target/linked"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"$changed_copy"* ]] && [[ ! -e "$target/linked" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination with no manifest is re-fetched"
rm "$target/.pilot-manifest"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"has no manifest"* ]] && [[ -s "$target/.pilot-manifest" ]]; then
	pass "$name"
else
	fail "$name"
fi

# With the subtree's manifest digest pinned, the copy's own manifest is not what is trusted.
pinned_digest=$(sha256sum "$target/.pilot-manifest" | cut -d' ' -f1)
echo "$pinned_digest $commit sysml.library.xmi" >"$manifests"

name="a destination matching the pinned manifest is left alone"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"manifest verified"* ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a partial copy whose own manifest was rewritten to match is re-fetched"
rm "$lost"
(cd "$target" && find . -type f ! -name '.pilot-*' -print0 | LC_ALL=C sort -z | xargs -0 sha256sum >.pilot-manifest)
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"$changed_copy"*"pins $pinned_digest"* ]] && [[ -f "$lost" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a fetch that is not the pinned manifest is refused and installs nothing"
echo "0000000000000000000000000000000000000000000000000000000000000000 $commit sysml.library.xmi" >"$manifests"
before=$(cat "$target/.pilot-manifest")
echo "edited" >>"$lost"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -ne 0 ]] && [[ $output == *"is not the pinned content"* ]] && [[ $(cat "$target/.pilot-manifest") == "$before" ]]; then
	pass "$name"
else
	fail "$name"
fi
: >"$manifests"
fetch "$commit" "sysml.library.xmi:$target"

name="a fetch without the manifest pins is refused, an intact destination included"
rm "$manifests"
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -ne 0 ]] && [[ $output == *"is missing, so no fetched subtree can be checked"* ]] && [[ $(count_xmi "$target") -eq 2 ]]; then
	pass "$name"
else
	fail "$name"
fi
: >"$manifests"

name="a fetch whose file cannot be hashed is refused and installs nothing"
mkdir "$work/failing-hash"
for tool in sha256sum shasum; do
	real=$(command -v "$tool" || true)
	[[ -n "$real" ]] || continue
	# The stand-in hashes every file but Kernel.kermlx and fails, as the tool does over an unreadable file.
	cat >"$work/failing-hash/$tool" <<STUB
#!/usr/bin/env bash
status=0
args=()
for arg in "\$@"; do
	if [[ "\$arg" == *Kernel.kermlx ]]; then status=1; else args+=("\$arg"); fi
done
"$real" "\${args[@]}" || status=1
exit \$status
STUB
	chmod +x "$work/failing-hash/$tool"
done
unhashed="$work/dest/unhashed"
PATH="$work/failing-hash:$PATH" fetch "$commit" "sysml.library.xmi:$unhashed"
if [[ $status -ne 0 ]] && [[ $output == *"could not be hashed"* ]] && [[ ! -e "$unhashed" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a destination whose file cannot be hashed is not accepted as present"
fetch "$commit" "sysml.library.xmi:$unhashed"
PATH="$work/failing-hash:$PATH" fetch "$commit" "sysml.library.xmi:$unhashed"
if [[ $output == *"could not all be hashed"* ]] && [[ $output != *"Already present"* ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a stamped destination that holds no file is re-fetched"
find "$target" -type f -not -name .pilot-pin -delete
fetch "$commit" "sysml.library.xmi:$target"
if [[ $status -eq 0 ]] && [[ $output == *"Empty copy"* ]] && [[ $(count_xmi "$target") -eq 2 ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a subtree that holds no file fails and installs nothing"
empty_target="$work/dest/empty"
fetch "$commit" "empty.subtree:$empty_target"
if [[ $status -ne 0 ]] && [[ $output == *"holds no *.sysmlx *.kermlx file"* ]] && [[ ! -e "$empty_target" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="an empty subtree leaves a stale destination as it was"
stale_pin="stale-tag $commit file://$release"
echo "$stale_pin" >"$target/.pilot-pin"
fetch "$commit" "empty.subtree:$target"
if [[ $status -ne 0 ]] && [[ $(count_xmi "$target") -eq 2 ]] && [[ $(cat "$target/.pilot-pin") == "$stale_pin" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="one empty subtree stops every subtree of the fetch from being installed"
pair_a="$work/dest/pair-a"
fetch "$commit" "pair/a:$pair_a" "empty.subtree:$empty_target"
if [[ $status -ne 0 ]] && [[ ! -e "$pair_a" ]] && [[ ! -e "$empty_target" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="several subtrees are installed from one clone"
pair_b="$work/dest/pair-b"
fetch "$commit" "pair/a:$pair_a" "pair/b:$pair_b"
if [[ $status -eq 0 ]] && [[ $(count_xmi "$pair_a") -eq 1 ]] && [[ $(count_xmi "$pair_b") -eq 1 ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a file path checks out that file alone, beside a directory"
clone_dir="$work/clone"
clone "$clone_dir" grammar/Example.xtext pair/a
if [[ $status -eq 0 ]] && [[ -f "$clone_dir/grammar/Example.xtext" ]] && [[ ! -e "$clone_dir/grammar/Other.xtext" ]] &&
	[[ -f "$clone_dir/pair/a/A.sysmlx" ]] && [[ ! -e "$clone_dir/sysml.library.xmi" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a release subtree that carries a link is refused and installs nothing"
linked_release="$work/linked-release"
git -C "$work" init -q linked-release
git -C "$linked_release" config user.email ci@example.com
git -C "$linked_release" config user.name CI
mkdir "$linked_release/sysml.library.xmi"
stub_xmi "$linked_release/sysml.library.xmi/Kernel.kermlx"
ln -s /etc/hostname "$linked_release/sysml.library.xmi/Linked.sysmlx"
git -C "$linked_release" add .
git -C "$linked_release" -c commit.gpgsign=false commit -qm release
git -C "$linked_release" tag test-tag
linked_commit=$(git -C "$linked_release" rev-parse HEAD)
release="$linked_release" fetch "$linked_commit" "sysml.library.xmi:$work/dest/linked-release"
if [[ $status -ne 0 ]] && [[ $output == *"is not a regular file"* ]] && [[ ! -e "$work/dest/linked-release" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a tag that no longer resolves to the pinned commit is refused"
fetch "0000000000000000000000000000000000000000" "sysml.library.xmi:$work/dest/moved"
if [[ $status -ne 0 ]] && [[ $output == *"resolves to $commit"* ]] && [[ ! -e "$work/dest/moved" ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a subtree the release does not carry is refused"
fetch "$commit" "no.such.subtree:$work/dest/missing"
if [[ $status -ne 0 ]] && [[ $output == *"is missing from"* ]] && [[ ! -e "$work/dest/missing" ]]; then
	pass "$name"
else
	fail "$name"
fi

# verify_kernel <jar digest pinned> <library digest pinned>: runs pilot_verify_kernel over
# $kernel the way the validator scripts do, leaving its output and exit status in $output and $status.
verify_kernel() {
	status=0
	output=$(
		PILOT_KERNEL_JAR_SHA256="$1" PILOT_KERNEL_LIBRARY_SHA256="$2" \
			bash -euo pipefail -c '. "$1"; pilot_verify_kernel "$2/kernel.jar" "$2/sysml.library"' \
			bash "$pin_script" "$kernel" 2>&1
	) || status=$?
}

kernel="$work/kernel"
mkdir -p "$kernel/sysml.library/Domain Libraries"
echo jar >"$kernel/kernel.jar"
echo 'package Base;' >"$kernel/sysml.library/Base.kerml"
echo 'package ISQ;' >"$kernel/sysml.library/Domain Libraries/ISQ.sysml"
digests=$(bash -euo pipefail -c '. "$1"; pilot_kernel_digests "$2/kernel.jar" "$2/sysml.library"' bash "$pin_script" "$kernel")
jar_digest=$(sed -n 's/^PILOT_KERNEL_JAR_SHA256=//p' <<<"$digests")
library_digest=$(sed -n 's/^PILOT_KERNEL_LIBRARY_SHA256=//p' <<<"$digests")

name="a kernel jar and library at the pinned digests are accepted"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -eq 0 ]] && [[ ${#jar_digest} -eq 64 ]] && [[ ${#library_digest} -eq 64 ]]; then
	pass "$name"
else
	fail "$name"
fi

name="a kernel jar whose content changed is refused"
echo more >>"$kernel/kernel.jar"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -ne 0 ]] && [[ $output == *"kernel.jar has SHA-256"* ]]; then
	pass "$name"
else
	fail "$name"
fi
echo jar >"$kernel/kernel.jar"

# What pilot_verify_kernel reports of a library tree that is not the pinned one.
library_mismatch="sysml.library has tree SHA-256"

name="a library file whose content changed is refused"
echo 'package Changed;' >"$kernel/sysml.library/Domain Libraries/ISQ.sysml"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -ne 0 ]] && [[ $output == *"$library_mismatch"* ]]; then
	pass "$name"
else
	fail "$name"
fi
echo 'package ISQ;' >"$kernel/sysml.library/Domain Libraries/ISQ.sysml"

name="a file added to the library is refused"
echo 'package Extra;' >"$kernel/sysml.library/Extra.sysml"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -ne 0 ]] && [[ $output == *"$library_mismatch"* ]]; then
	pass "$name"
else
	fail "$name"
fi
rm "$kernel/sysml.library/Extra.sysml"

name="a link added to the library is refused"
echo 'package Outside;' >"$work/Outside.sysml"
ln -s "$work/Outside.sysml" "$kernel/sysml.library/Outside.sysml"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -ne 0 ]] && [[ $output == *"$library_mismatch"* ]]; then
	pass "$name"
else
	fail "$name"
fi
rm "$kernel/sysml.library/Outside.sysml"

name="a linked directory added to the library is refused"
mkdir "$work/outside"
echo 'package Outside;' >"$work/outside/Outside.sysml"
ln -s "$work/outside" "$kernel/sysml.library/Linked"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -ne 0 ]] && [[ $output == *"$library_mismatch"* ]]; then
	pass "$name"
else
	fail "$name"
fi
rm "$kernel/sysml.library/Linked"

name="a library file that moved is refused"
mv "$kernel/sysml.library/Base.kerml" "$kernel/sysml.library/Domain Libraries/Base.kerml"
verify_kernel "$jar_digest" "$library_digest"
if [[ $status -ne 0 ]] && [[ $output == *"$library_mismatch"* ]]; then
	pass "$name"
else
	fail "$name"
fi
mv "$kernel/sysml.library/Domain Libraries/Base.kerml" "$kernel/sysml.library/Base.kerml"

name="the restored kernel is accepted again, and a missing jar is refused"
verify_kernel "$jar_digest" "$library_digest"
restored=$status
rm "$kernel/kernel.jar"
verify_kernel "$jar_digest" "$library_digest"
if [[ $restored -eq 0 ]] && [[ $status -ne 0 ]] && [[ $output == *"is missing"* ]]; then
	pass "$name"
else
	fail "$name"
fi

if [[ $failures -gt 0 ]]; then
	echo "$failures pilot-pin case(s) failed" >&2
	exit 1
fi
echo "all pilot-pin cases passed"
