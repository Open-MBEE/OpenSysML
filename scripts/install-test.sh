#!/usr/bin/env bash
# Checks install.sh (and install.ps1 when pwsh is on PATH) against a throwaway
# release served from localhost, so the platform choice, the checksum gate, the
# latest-tag redirect and the failure messages are the only things under test and
# no network is needed. Run: scripts/install-test.sh
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
server_pid=""
trap '[[ -z "$server_pid" ]] || kill "$server_pid" 2>/dev/null; chmod -R u+w "$work"; rm -rf "$work"' EXIT

# --- the host platform, named the way the release pipeline names it ----------

case "$(uname -s)" in
Linux) host_os=linux ;;
Darwin) host_os=darwin ;;
*) echo "install-test: unsupported host $(uname -s)" >&2 && exit 1 ;;
esac
case "$(uname -m)" in
x86_64 | amd64) host_arch=amd64 ;;
aarch64 | arm64) host_arch=arm64 ;;
*) echo "install-test: unsupported host $(uname -m)" >&2 && exit 1 ;;
esac
host="$host_os-$host_arch"
# A foreign Unix platform the host can stage but must not run.
other=$([[ "$host" = linux-arm64 ]] && echo darwin-arm64 || echo linux-arm64)

good=v9.9.9-test       # a complete release
signed=v9.9.8-test     # one that also carries the signed Windows build
tampered=v9.9.7-test   # one whose manifest lies about the bundle
unlisted=v9.9.6-test   # one whose manifest omits sysml-grpc and sysml-jupyter-kernel
mismatch=v9.9.5-test   # one whose binaries report another version
nokernel=v9.9.4-test   # one published before the kernel was, so it has no kernel asset
nogrpc=v9.9.3-test     # one published before sysml-grpc was, so it has neither grpc, kernel nor sysml-mcp
repeated=v9.9.2-test   # one whose manifest lists the bundle twice, verbatim, as appends can
conflicting=v9.9.1-test # one whose manifest lists the bundle twice with different digests
broken=v9.9.0-test     # one whose binaries report the version and then fail
noisy=v9.8.9-test      # one whose binaries write 8 MiB after the version
noisybroken=v9.8.8-test # one whose binaries write 8 MiB after the version and then fail
overlong=v9.8.7-test   # one whose binaries write 8 KiB past 16 MiB and succeed
endless=v9.8.6-test    # one whose binaries write 20 MiB and succeed though the pipe closes

sha256() {
	if command -v sha256sum >/dev/null 2>&1; then sha256sum "$@"; else shasum -a 256 "$@"; fi
}

# fake_tool <path> <tool> <version>: a stand-in binary that only knows --version,
# answering it over the several lines the real ones do.
fake_tool() {
	local path=$1 tool=$2 version=$3
	printf '#!/bin/sh\necho "%s"\necho "  Commit:     0000000"\necho "  Build time: 2000-01-01_00:00:00"\necho "  Go version: go1.0"\nexit %s\n' "$tool $version" "${FAKE_TOOL_STATUS:-0}" >"$path"
	if [[ -n "${FAKE_TOOL_NOISE:-}" ]]; then
		printf '#!/bin/sh\ntrap "" PIPE\necho "%s"\nhead -c %s /dev/zero | tr "\\0" x\nexit %s\n' "$tool $version" "$FAKE_TOOL_NOISE" "${FAKE_TOOL_STATUS:-0}" >"$path"
	fi
	chmod +x "$path"
}

# bundle <release dir> <platform> <version>: the archive, grpc and kernel
# binaries and manpages the release pipeline would publish for one platform.
bundle() {
	local dir=$1 platform=$2 version=$3 stage
	stage="$work/stage-$platform"
	rm -rf "$stage" && mkdir -p "$stage/share/man/man1"
	case "$platform" in
	windows-*)
		echo "sysml $version for windows" >"$stage/sysml.exe"
		echo "sysml-lsp $version for windows" >"$stage/sysml-lsp.exe"
		(cd "$stage" && python3 -m zipfile -c "$dir/opensysml-$platform.zip" sysml.exe sysml-lsp.exe)
		mkdir -p "$stage/mcp"
		echo "sysml-mcp $version for windows" >"$stage/mcp/sysml-mcp.exe"
		echo "Apache License" >"$stage/mcp/LICENSE"
		(cd "$stage/mcp" && python3 -m zipfile -c "$dir/sysml-mcp-$platform.zip" sysml-mcp.exe LICENSE)
		echo "sysml-grpc $version for windows" >"$dir/sysml-grpc-$platform.exe"
		echo "sysml-jupyter-kernel $version for windows" >"$dir/sysml-jupyter-kernel-$platform.exe"
		;;
	*)
		fake_tool "$stage/sysml" sysml "v$version"
		fake_tool "$stage/sysml-lsp" sysml-lsp "v$version"
		echo ".TH SYSML 1" >"$stage/share/man/man1/sysml.1"
		echo ".TH SYSML-LSP 1" >"$stage/share/man/man1/sysml-lsp.1"
		tar -czf "$dir/opensysml-$platform.tar.gz" -C "$stage" sysml sysml-lsp share
		mkdir -p "$stage/mcp/share/man/man1"
		fake_tool "$stage/mcp/sysml-mcp" sysml-mcp "v$version"
		echo "Apache License" >"$stage/mcp/LICENSE"
		echo ".TH SYSML-MCP 1" >"$stage/mcp/share/man/man1/sysml-mcp.1"
		tar -czf "$dir/sysml-mcp-$platform.tar.gz" -C "$stage/mcp" sysml-mcp LICENSE share
		fake_tool "$dir/sysml-grpc-$platform" "sysml-grpc version" "v$version"
		fake_tool "$dir/sysml-jupyter-kernel-$platform" "sysml-jupyter-kernel version" "v$version"
		;;
	esac
}

# release <tag> <reported version>: a release directory with the host, the other
# Unix platform and Windows, and a manifest over everything in it.
release() {
	local tag=$1 version=$2 dir
	dir="$work/site/releases/download/$tag"
	mkdir -p "$dir"
	bundle "$dir" "$host" "$version"
	bundle "$dir" "$other" "$version"
	bundle "$dir" windows-amd64 "$version"
	(cd "$dir" && sha256 -- * >SHA256SUMS.txt)
}

release "$good" "${good#v}"
release nightly "${good#v}-5-gabcdef0"
release "$mismatch" "${good#v}"

# The stand-ins exit as FAKE_TOOL_STATUS says, so the bundles built here fail after answering.
FAKE_TOOL_STATUS=3 release "$broken" "${broken#v}"
FAKE_TOOL_NOISE=8388608 release "$noisy" "${noisy#v}"
FAKE_TOOL_NOISE=8388608 FAKE_TOOL_STATUS=3 release "$noisybroken" "${noisybroken#v}"
FAKE_TOOL_NOISE=16785408 release "$overlong" "${overlong#v}"
FAKE_TOOL_NOISE=20971520 release "$endless" "${endless#v}"

release "$signed" "${signed#v}"
signed_dir="$work/site/releases/download/$signed"
mkdir -p "$work/stage-signed"
echo "sysml ${signed#v} for windows, signed" >"$work/stage-signed/sysml.exe"
echo "sysml-lsp ${signed#v} for windows, signed" >"$work/stage-signed/sysml-lsp.exe"
(cd "$work/stage-signed" && python3 -m zipfile -c "$signed_dir/opensysml-windows-amd64-signed.zip" sysml.exe sysml-lsp.exe)
(cd "$signed_dir" && sha256 opensysml-windows-amd64-signed.zip >SHA256SUMS-windows-signed.txt)

release "$tampered" "${tampered#v}"
sed -i.bak "s/^[0-9a-f]\{64\}\(  opensysml-$host\.tar\.gz\)$/$(printf '0%.0s' $(seq 64))\1/" \
	"$work/site/releases/download/$tampered/SHA256SUMS.txt"
rm "$work/site/releases/download/$tampered/SHA256SUMS.txt.bak"

release "$unlisted" "${unlisted#v}"
sed -i.bak "/ sysml-grpc-/d; / sysml-jupyter-kernel-/d" "$work/site/releases/download/$unlisted/SHA256SUMS.txt"
rm "$work/site/releases/download/$unlisted/SHA256SUMS.txt.bak"

release "$nokernel" "${nokernel#v}"
rm "$work/site/releases/download/$nokernel"/sysml-jupyter-kernel-*
sed -i.bak "/ sysml-jupyter-kernel-/d" "$work/site/releases/download/$nokernel/SHA256SUMS.txt"
rm "$work/site/releases/download/$nokernel/SHA256SUMS.txt.bak"

release "$nogrpc" "${nogrpc#v}"
rm "$work/site/releases/download/$nogrpc"/sysml-grpc-* "$work/site/releases/download/$nogrpc"/sysml-jupyter-kernel-* "$work/site/releases/download/$nogrpc"/sysml-mcp-*
sed -i.bak "/ sysml-grpc-/d; / sysml-jupyter-kernel-/d; / sysml-mcp-/d" "$work/site/releases/download/$nogrpc/SHA256SUMS.txt"
rm "$work/site/releases/download/$nogrpc/SHA256SUMS.txt.bak"

release "$repeated" "${repeated#v}"
manifest="$work/site/releases/download/$repeated/SHA256SUMS.txt"
line=$(grep "  opensysml-$host\.tar\.gz\$" "$manifest")
printf '%s\n' "$line" >>"$manifest"

release "$conflicting" "${conflicting#v}"
printf '%s  opensysml-%s.tar.gz\n' "$(printf '1%.0s' $(seq 64))" "$host" >>"$work/site/releases/download/$conflicting/SHA256SUMS.txt"

# A mirror that serves latest/download/ but has no /latest redirect to a tag.
mkdir -p "$work/site/mirror/latest"
cp -R "$work/site/releases/download/$good" "$work/site/mirror/latest/download"

# A release tree whose latest release, v8.3.0, is published but has no assets yet.
# The releases list is in GitHub's shape and out of order; the newest earlier
# release with a manifest is v8.1.0: v8.2.0 has no assets either, v8.2.0-rc.1 and
# nightly are pre-releases, v8.2.1 is flagged a pre-release, and v8.0.10 is older.
pending_dir="$work/site/pending/releases"
mkdir -p "$pending_dir/download"
release v8.1.0 8.1.0
mv "$work/site/releases/download/v8.1.0" "$pending_dir/download/v8.1.0"
for tag in v8.0.10 v8.2.0-rc.1 v8.2.1 nightly; do
	mkdir -p "$pending_dir/download/$tag"
	cp "$pending_dir/download/v8.1.0/SHA256SUMS.txt" "$pending_dir/download/$tag/SHA256SUMS.txt"
done
# releases_list <file> <tags...>: a releases API answer listing the tags in order;
# a tag written <tag>+pre is flagged a pre-release.
releases_list() {
	local file=$1 tag pre sep=""
	shift
	{
		printf '[\n'
		for tag in "$@"; do
			pre=false
			[[ "$tag" != *+pre ]] || { pre=true && tag=${tag%+pre}; }
			printf '%s  {\n    "url": "https://api.example/releases/1",\n    "tag_name": "%s",\n    "name": "%s",\n    "draft": false,\n    "prerelease": %s,\n    "assets": [],\n    "body": "notes, with \\"tag_name\\": \\"v8.2.5\\" quoted in them"\n  }' "$sep" "$tag" "$tag" "$pre"
			sep=$',\n'
		done
		printf '\n]\n'
	} >"$file"
}
releases_list "$pending_dir/list.json" nightly+pre v8.3.0 v8.0.10 v8.2.0-rc.1+pre v8.2.1+pre v8.2.0 v8.1.0 v8.10.0
releases_list "$pending_dir/list-none.json" v8.3.0 v8.2.0
printf '{"message":"Not Found","status":"404"}\n' >"$pending_dir/list-object.json"
# The same tree with a v8.2.2 whose manifest the server fails on, and one whose
# latest release has assets but whose manifest the server fails on.
releases_list "$pending_dir/list-failing.json" v8.3.0 v8.2.2 v8.1.0
printf '[1,"a",null]\n' >"$pending_dir/list-scalars.json"
# A v8.2.3 and a latest release whose manifests the server cuts off half way after a 200.
releases_list "$pending_dir/list-cut.json" v8.3.0 v8.2.3 v8.1.0
mkdir -p "$work/site/cut/releases/download"
cp -R "$pending_dir/download/v8.1.0" "$work/site/cut/releases/download/v8.3.0"
mkdir -p "$work/site/failing/releases/download"
cp -R "$pending_dir/download/v8.1.0" "$work/site/failing/releases/download/v8.3.0"

# --- the server: GitHub's /releases/latest redirect over a static tree --------

cat >"$work/server.py" <<'PY'
import functools, http.server, sys
site, tag = sys.argv[1], sys.argv[2]
latest = {"/releases": tag, "/pending/releases": "v8.3.0", "/failing/releases": "v8.3.0", "/cut/releases": "v8.3.0"}
cut = ("/cut/releases/download/v8.3.0/SHA256SUMS.txt", "/pending/releases/download/v8.2.3/SHA256SUMS.txt")
failing = ("/failing/releases/download/v8.3.0/SHA256SUMS.txt", "/pending/releases/download/v8.2.2/SHA256SUMS.txt")

class Handler(http.server.SimpleHTTPRequestHandler):
    def redirect(self):
        if self.path in failing:
            self.send_response(500)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return True
        if self.path in cut:
            with open(site + "/cut/releases/download/v8.3.0/SHA256SUMS.txt", "rb") as manifest:
                body = manifest.read()
            self.send_response(200)
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body[: len(body) // 2])
            self.close_connection = True
            return True
        for releases, tag in latest.items():
            if self.path == releases + "/latest":
                self.send_response(302)
                self.send_header("Location", releases + "/tag/" + tag)
                self.end_headers()
                return True
            if self.path == releases + "/tag/" + tag:
                self.send_response(200)
                self.send_header("Content-Length", "0")
                self.end_headers()
                return True
        return False

    def do_HEAD(self):
        self.redirect() or super().do_HEAD()

    def do_GET(self):
        self.redirect() or super().do_GET()

    def log_message(self, *args):
        pass

server = http.server.ThreadingHTTPServer(("127.0.0.1", 0), functools.partial(Handler, directory=site))
print(server.server_address[1], flush=True)
server.serve_forever()
PY
python3 "$work/server.py" "$work/site" "$good" >"$work/port" &
server_pid=$!
for _ in $(seq 50); do
	[[ -s "$work/port" ]] && break
	sleep 0.1
done
[[ -s "$work/port" ]] || { echo "install-test: the release server did not start" >&2; exit 1; }
base="http://127.0.0.1:$(cat "$work/port")/releases"
mirror="http://127.0.0.1:$(cat "$work/port")/mirror"
pending="http://127.0.0.1:$(cat "$work/port")/pending/releases"
failing="http://127.0.0.1:$(cat "$work/port")/failing/releases"
cut="http://127.0.0.1:$(cat "$work/port")/cut/releases"

# --- the cases ---------------------------------------------------------------

failures=0
n=0
out=""

# run <args...>: install.sh with a fresh prefix, capturing its output; @P@ in
# the arguments stands for that prefix, which the case then finds in $prefix.
run() {
	local arg args=()
	n=$((n + 1))
	prefix="$work/install-$n"
	for arg in "$@"; do args+=("${arg//@P@/$prefix}"); done
	set +e
	out=$(sh "$root/install.sh" --base-url "$base" "${args[@]}" 2>&1)
	status=$?
	set -e
}

# ok <name> <args...>: the install must succeed.
ok() {
	local name=$1
	shift
	run "$@"
	if [[ "$status" -ne 0 ]]; then
		echo "FAIL $name: exit $status" >&2 && printf '%s\n' "$out" >&2
		failures=$((failures + 1))
		return 1
	fi
	echo "ok   $name"
}

# fails <name> <message> <args...>: the install must fail, saying <message>.
fails() {
	local name=$1 message=$2
	shift 2
	run "$@"
	if [[ "$status" -eq 0 ]] || [[ "$out" != *"$message"* ]]; then
		echo "FAIL $name: exit $status, expected a failure mentioning '$message'" >&2 && printf '%s\n' "$out" >&2
		failures=$((failures + 1))
		return 1
	fi
	echo "ok   $name"
}

# said <text>: the last run's output must mention it.
said() {
	local text=$1
	[[ "$out" == *"$text"* ]] || { echo "FAIL: expected output to mention '$text'" >&2; printf '%s\n' "$out" >&2; failures=$((failures + 1)); }
}

# unsaid <text>: the last run's output must not mention it.
unsaid() {
	[[ "$out" != *"$1"* ]] || { echo "FAIL: expected output not to mention '$1'" >&2; printf '%s\n' "$out" >&2; failures=$((failures + 1)); }
}

# installed <paths...>: files the last run must have left executable under $prefix.
installed() {
	local path
	for path in "$@"; do
		[[ -x "$prefix/$path" ]] || { echo "FAIL: $prefix/$path missing or not executable" >&2; failures=$((failures + 1)); }
	done
}

# absent <paths...>: files the last run must not have left under $prefix.
absent() {
	local path
	for path in "$@"; do
		[[ ! -e "$prefix/$path" ]] || { echo "FAIL: $prefix/$path should not exist" >&2; failures=$((failures + 1)); }
	done
}

if ok "release by tag" --version "$good" --prefix @P@; then
	installed bin/sysml bin/sysml-lsp
	absent bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
	[[ -f "$prefix/share/man/man1/sysml.1" ]] && [[ -f "$prefix/share/man/man1/sysml-lsp.1" ]] ||
		{ echo "FAIL: man pages not installed" >&2; failures=$((failures + 1)); }
	said "Installing OpenSysML ($good) for $host"
	said "opensysml-$host.tar.gz verified"
	said "sysml $good"
	said "sysml-lsp $good"
	said "Installed: $prefix/bin/sysml $prefix/bin/sysml-lsp"
	said "$prefix/bin is not on PATH"
fi

if ok "tag without the v" --version "${good#v}" --prefix @P@; then
	said "Installing OpenSysML ($good)"
fi

if ok "all tools" --version "$good" --tools all --prefix @P@; then
	installed bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
	said "tools:    sysml sysml-lsp sysml-grpc sysml-jupyter-kernel sysml-mcp"
	unsaid "--tools all:"
	said "sysml-mcp-$host.tar.gz verified"
	said "sysml-mcp $good"
	[[ -f "$prefix/share/man/man1/sysml-mcp.1" ]] || { echo "FAIL: sysml-mcp.1 not installed" >&2; failures=$((failures + 1)); }
	said "sysml-grpc-$host verified"
	said "sysml-grpc version $good"
	said "sysml-jupyter-kernel-$host verified"
	said "sysml-jupyter-kernel version $good"
	said "Installed: $prefix/bin/sysml $prefix/bin/sysml-lsp $prefix/bin/sysml-grpc $prefix/bin/sysml-jupyter-kernel $prefix/bin/sysml-mcp"
fi

# `all` means what the chosen release published, read from its manifest.
if ok "all tools of a release without the kernel" --version "$nokernel" --tools all --prefix @P@; then
	installed bin/sysml bin/sysml-lsp bin/sysml-grpc
	absent bin/sysml-jupyter-kernel
	said "--tools all: $nokernel publishes no sysml-jupyter-kernel for $host"
	said "tools:    sysml sysml-lsp sysml-grpc sysml-mcp"
	unsaid "sysml-jupyter-kernel-$host"
	said "sysml-grpc version $nokernel"
	said "Installed: $prefix/bin/sysml $prefix/bin/sysml-lsp $prefix/bin/sysml-grpc $prefix/bin/sysml-mcp"
fi

if ok "all tools of a release without sysml-grpc" --version "$nogrpc" --tools all --prefix @P@; then
	installed bin/sysml bin/sysml-lsp
	absent bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
	said "--tools all: $nogrpc publishes no sysml-grpc or sysml-jupyter-kernel or sysml-mcp for $host"
	said "tools:    sysml sysml-lsp"
	said "Installed: $prefix/bin/sysml $prefix/bin/sysml-lsp"
fi

if ok "all tools of a release whose manifest omits assets" --version "$unlisted" --tools all --prefix @P@; then
	installed bin/sysml bin/sysml-lsp bin/sysml-mcp
	absent bin/sysml-grpc bin/sysml-jupyter-kernel
	said "tools:    sysml sysml-lsp sysml-mcp"
	said "--tools all: $unlisted publishes no sysml-grpc or sysml-jupyter-kernel for $host"
fi

if ok "all tools of latest" --tools all --prefix @P@; then
	said "Installing OpenSysML ($good)"
	installed bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
fi

if ok "all tools of the nightly" --version nightly --tools all --prefix @P@; then
	said "Installing OpenSysML (the nightly snapshot)"
	installed bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
fi

if ok "the kernel alone" --version "$good" --tools sysml-jupyter-kernel --bin-dir @P@/k; then
	[[ -x "$prefix/k/sysml-jupyter-kernel" ]] || { echo "FAIL: $prefix/k/sysml-jupyter-kernel missing" >&2; failures=$((failures + 1)); }
	absent k/sysml k/sysml-lsp k/sysml-grpc k/sysml-mcp
	unsaid "opensysml-$host.tar.gz"
	said "download/$good/sysml-jupyter-kernel-$host"
fi

# A tool published on its own does not pull the bundle in.
if ok "sysml-grpc alone" --version "$good" --tools sysml-grpc --bin-dir @P@/g; then
	[[ -x "$prefix/g/sysml-grpc" ]] || { echo "FAIL: $prefix/g/sysml-grpc missing" >&2; failures=$((failures + 1)); }
	absent g/sysml g/sysml-lsp g/sysml-jupyter-kernel
	unsaid "opensysml-$host.tar.gz"
	said "  from:     $base/download/$good/sysml-grpc-$host"
	said "sysml-grpc-$host verified"
	said "Installed: $prefix/g/sysml-grpc"
fi

# sysml-mcp comes from its own archive, with its manual page.
if ok "the MCP server alone" --version "$good" --tools sysml-mcp --prefix @P@; then
	installed bin/sysml-mcp
	absent bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel
	[[ -f "$prefix/share/man/man1/sysml-mcp.1" ]] || { echo "FAIL: sysml-mcp.1 not installed" >&2; failures=$((failures + 1)); }
	[[ ! -f "$prefix/share/man/man1/sysml.1" ]] || { echo "FAIL: sysml.1 installed without sysml" >&2; failures=$((failures + 1)); }
	unsaid "opensysml-$host.tar.gz"
	said "download/$good/sysml-mcp-$host.tar.gz"
	said "sysml-mcp-$host.tar.gz verified"
	said "sysml-mcp $good"
	said "Installed: $prefix/bin/sysml-mcp"
fi

if ok "one tool into a bin dir" --version "$good" --tools sysml --bin-dir @P@/b; then
	[[ -x "$prefix/b/sysml" ]] || { echo "FAIL: $prefix/b/sysml missing" >&2; failures=$((failures + 1)); }
	absent b/sysml-lsp share
	said "Installed: $prefix/b/sysml"
fi

if ok "latest through the redirect" --prefix @P@; then
	said "Installing OpenSysML ($good)"
	said "download/$good/opensysml-$host.tar.gz"
	installed bin/sysml bin/sysml-lsp
fi

if ok "latest from a mirror without the redirect" --base-url "$mirror" --prefix @P@; then
	said "Installing OpenSysML (the latest release)"
	said "$mirror/latest/download/opensysml-$host.tar.gz"
	installed bin/sysml bin/sysml-lsp
fi

# A release is latest before its assets are uploaded: the newest earlier stable
# release that has a manifest is installed instead, and verified against it.
if OPENSYSML_RELEASES_API="$pending/list.json" ok "latest without assets yet" --base-url "$pending" --prefix @P@; then
	said "warning: v8.3.0 is the latest release, but its assets are not uploaded yet; installing v8.1.0, the newest release that has them."
	said "Installing OpenSysML (v8.1.0)"
	said "$pending/download/v8.1.0/opensysml-$host.tar.gz"
	said "opensysml-$host.tar.gz verified"
	said "sysml v8.1.0"
	installed bin/sysml bin/sysml-lsp
fi
if OPENSYSML_RELEASES_API="$pending/list.json" ok "dry run of latest without assets yet" --base-url "$pending" --dry-run --prefix @P@; then
	said "Installing OpenSysML (v8.1.0)"
	said "from:     $pending/download/v8.1.0/opensysml-$host.tar.gz"
	absent bin
fi
OPENSYSML_RELEASES_API="$pending/list-none.json" fails "latest without assets and no earlier release with them" \
	"v8.3.0 is the latest release, but its assets are not uploaded yet ($pending/download/v8.3.0/SHA256SUMS.txt is missing) and no earlier release has a SHA256SUMS.txt" \
	--base-url "$pending" --prefix @P@
OPENSYSML_RELEASES_API="$pending/missing.json" fails "latest without assets and an unreachable releases list" \
	"the earlier releases could not be listed from $pending/missing.json; pass --version <tag>" --base-url "$pending" --prefix @P@
OPENSYSML_RELEASES_API="$pending/list-object.json" fails "latest without assets and a releases answer that is not a list" \
	"the earlier releases could not be listed from $pending/list-object.json; pass --version <tag>" --base-url "$pending" --prefix @P@
OPENSYSML_RELEASES_API="$pending/list-scalars.json" fails "latest without assets and a releases list of things that are not releases" \
	"and no earlier release has a SHA256SUMS.txt" --base-url "$pending" --prefix @P@
# A manifest that broke off is never read, whichever release it belongs to.
if OPENSYSML_RELEASES_API="$pending/list.json" fails "latest whose manifest is cut off" \
	"could not download $cut/download/v8.3.0/SHA256SUMS.txt" --base-url "$cut" --prefix @P@; then
	unsaid "not uploaded yet"
	absent bin
fi
if OPENSYSML_RELEASES_API="$pending/list-cut.json" fails "latest without assets and an earlier manifest that is cut off" \
	"$pending/download/v8.2.3/SHA256SUMS.txt could not be downloaded" --base-url "$pending" --prefix @P@; then
	unsaid "installing v8.1.0"
	absent bin
fi
# Only a manifest that is not there is a release without assets: a server error is a failure.
if OPENSYSML_RELEASES_API="$pending/list.json" fails "latest whose manifest the server fails on" \
	"could not download $failing/download/v8.3.0/SHA256SUMS.txt" --base-url "$failing" --prefix @P@; then
	unsaid "not uploaded yet"
	absent bin
fi
if OPENSYSML_RELEASES_API="$pending/list-failing.json" fails "latest without assets and an earlier manifest the server fails on" \
	"$pending/download/v8.2.2/SHA256SUMS.txt could not be downloaded" --base-url "$pending" --prefix @P@; then
	unsaid "installing v8.1.0"
	absent bin
fi
fails "latest without assets on a mirror that lists no releases" \
	"the earlier releases could not be listed; pass --version <tag>" --base-url "$pending" --prefix @P@
# Asking for the release by name is not a request for whatever is installable.
OPENSYSML_RELEASES_API="$pending/list.json" fails "a named release without assets" \
	"could not download $pending/download/v8.3.0/SHA256SUMS.txt" --base-url "$pending" --version v8.3.0 --prefix @P@

if ok "nightly" --version nightly --prefix @P@; then
	said "Installing OpenSysML (the nightly snapshot)"
	said "sysml ${good}-5-gabcdef0"
	installed bin/sysml bin/sysml-lsp
fi

if ok "staged for windows" --version "$good" --os windows --prefix @P@; then
	[[ -f "$prefix/bin/sysml.exe" ]] && [[ -f "$prefix/bin/sysml-lsp.exe" ]] ||
		{ echo "FAIL: windows binaries not staged" >&2; failures=$((failures + 1)); }
	absent bin/sysml share
	said "opensysml-windows-amd64.zip verified"
	said "staged for windows-amd64, not run on this $host machine"
fi

if ok "staged for another unix platform" --version "$good" --os "${other%-*}" --arch "${other#*-}" --tools all --prefix @P@; then
	installed bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
	said "staged for $other, not run on this $host machine"
fi

# --help must be complete when the script arrives on stdin, as the one-liner has it.
for how in file stdin; do
	n=$((n + 1))
	set +e
	case $how in
	file) out=$(sh "$root/install.sh" --help 2>&1) ;;
	stdin) out=$(cat "$root/install.sh" | sh -s -- --help 2>&1) ;;
	*) ;;
	esac
	status=$?
	set -e
	if [[ "$status" -ne 0 ]] || [[ "$out" != *"--verify-signature   also verify"* ]] || [[ "$out" != *"[OPENSYSML_TOOLS]"* ]]; then
		echo "FAIL --help from $how: exit $status" >&2 && printf '%s\n' "$out" >&2
		failures=$((failures + 1))
	else
		echo "ok   --help from $how"
	fi
done

if ok "dry run" --version "$good" --tools all --dry-run --prefix @P@; then
	said "Dry run: nothing installed."
	said "tools:    sysml sysml-lsp sysml-grpc sysml-jupyter-kernel sysml-mcp"
	said "download/$good/sysml-grpc-$host"
	said "download/$good/sysml-mcp-$host.tar.gz"
	said "download/$good/sysml-jupyter-kernel-$host"
	[[ ! -e "$prefix" ]] || { echo "FAIL: dry run created $prefix" >&2; failures=$((failures + 1)); }
fi

if ok "dry run of all tools of a release without the kernel" --version "$nokernel" --tools all --dry-run --prefix @P@; then
	said "Dry run: nothing installed."
	said "--tools all: $nokernel publishes no sysml-jupyter-kernel for $host"
	said "tools:    sysml sysml-lsp sysml-grpc sysml-mcp"
	said "download/$nokernel/sysml-grpc-$host"
	unsaid "sysml-jupyter-kernel-$host"
	[[ ! -e "$prefix" ]] || { echo "FAIL: dry run created $prefix" >&2; failures=$((failures + 1)); }
fi

if fails "tampered bundle" "opensysml-$host.tar.gz does not match SHA256SUMS.txt" --version "$tampered" --prefix @P@; then
	[[ ! -e "$prefix" ]] || { echo "FAIL: a tampered release left files under $prefix" >&2; failures=$((failures + 1)); }
fi
# One digest listed twice is one digest; two digests for one asset is no manifest to trust.
if ok "manifest repeating the bundle's line" --version "$repeated" --tools all --prefix @P@; then
	installed bin/sysml bin/sysml-lsp bin/sysml-grpc bin/sysml-jupyter-kernel bin/sysml-mcp
	said "opensysml-$host.tar.gz verified"
fi
if fails "manifest listing the bundle with two digests" "lists opensysml-$host.tar.gz with more than one digest" --version "$conflicting" --prefix @P@; then
	unsaid "does not match"
	[[ ! -e "$prefix" ]] || { echo "FAIL: a conflicting manifest left files under $prefix" >&2; failures=$((failures + 1)); }
fi
fails "asset the manifest omits" "does not list sysml-grpc-$host" --version "$unlisted" --tools sysml-grpc --prefix @P@
if fails "kernel the manifest omits" "does not list sysml-jupyter-kernel-$host" --version "$unlisted" --tools sysml-jupyter-kernel --prefix @P@; then
	said "sysml-jupyter-kernel from v0.10.0"
fi
if fails "unpublished kernel" "could not download $base/download/$nokernel/sysml-jupyter-kernel-$host" --version "$nokernel" --tools sysml-jupyter-kernel --prefix @P@; then
	[[ ! -e "$prefix" ]] || { echo "FAIL: a release without the kernel left files under $prefix" >&2; failures=$((failures + 1)); }
fi
if fails "unpublished sysml-grpc" "could not download $base/download/$nogrpc/sysml-grpc-$host" --version "$nogrpc" --tools sysml-grpc,sysml --prefix @P@; then
	[[ ! -e "$prefix" ]] || { echo "FAIL: a release without sysml-grpc left files under $prefix" >&2; failures=$((failures + 1)); }
fi
if fails "binary reporting another version" "reports 'sysml $good', not $mismatch" --version "$mismatch" --prefix @P@; then
	installed bin/sysml
fi
fails "binary failing its version check" "bin/sysml does not run: sysml $broken" --version "$broken" --prefix @P@
if ok "binary writing on after its version" --version "$noisy" --prefix @P@; then
	installed bin/sysml bin/sysml-lsp
	said "sysml $noisy"
fi
fails "binary writing on after its version and failing" "bin/sysml does not run: sysml $noisybroken" --version "$noisybroken" --prefix @P@
fails "binary writing just past the limit" "bin/sysml writes more than 16 MiB for --version: sysml $overlong" --version "$overlong" --prefix @P@
fails "binary writing past the limit and ignoring the closed pipe" "bin/sysml writes more than 16 MiB for --version: sysml $endless" --version "$endless" --prefix @P@
fails "unpublished release" "could not download $base/download/v0.0.0/SHA256SUMS.txt" --version v0.0.0 --prefix @P@
fails "unpublished windows arm64" "no windows/arm64 build is published" --os windows --arch arm64 --prefix @P@
fails "bad version" "--version must be a release tag" --version main --prefix @P@
if fails "bad tool" "unknown tool 'sysml-repl'" --tools sysml-repl --prefix @P@; then
	said "the released tools are sysml, sysml-lsp, sysml-grpc, sysml-jupyter-kernel and sysml-mcp"
fi
fails "no tool" "--tools names nothing to install" --tools , --prefix @P@
fails "all beside a tool" "'all' names every tool the release published and stands alone in --tools" --tools all,sysml --prefix @P@
fails "all with a stray space" "unknown tool 'a'" --tools 'a ll' --prefix @P@
fails "bad os" "--os must be linux, darwin or windows" --os freebsd --prefix @P@
fails "bad option" "unknown option '--prefix-dir'" --prefix-dir @P@
fails "option without a value" "--prefix needs a value" --prefix

if [[ "$(id -u)" -ne 0 ]]; then
	mkdir -p "$work/readonly" && chmod 555 "$work/readonly"
	fails "unwritable destination" "cannot create $work/readonly/bin" --version "$good" --prefix "$work/readonly"
fi

# shim <tools...>: a PATH holding only the named commands, so the installer's
# fallbacks run without the tool it prefers.
shim() {
	local dir="$work/shim-$n" tool path
	rm -rf "$dir" && mkdir -p "$dir"
	for tool in "$@"; do
		path=$(command -v "$tool" 2>/dev/null) || return 1
		ln -s "$path" "$dir/$tool"
	done
	printf '%s\n' "$dir"
}
essentials=(sh uname mktemp mkdir rm cp mv chmod cat head tail tr sed awk cut tar gzip id dirname basename)

if command -v wget >/dev/null 2>&1 && shim_path=$(shim "${essentials[@]}" wget sha256sum); then
	n=$((n + 1)) && prefix="$work/install-$n"
	set +e
	out=$(PATH="$shim_path" sh "$root/install.sh" --base-url "$base" --prefix "$prefix" 2>&1)
	status=$?
	set -e
	if [[ "$status" -eq 0 ]]; then
		echo "ok   wget without curl" && said "Installing OpenSysML ($good)" && installed bin/sysml bin/sysml-lsp
	else
		echo "FAIL wget without curl: exit $status" >&2 && printf '%s\n' "$out" >&2 && failures=$((failures + 1))
	fi
else
	echo "skip wget without curl: wget or sha256sum not on PATH"
fi

# The fallback reads the server's status from wget too: 404 is a release without
# assets, a server error is a failure.
if command -v wget >/dev/null 2>&1 && shim_path=$(shim "${essentials[@]}" sort wget sha256sum); then
	n=$((n + 1)) && prefix="$work/install-$n"
	set +e
	out=$(PATH="$shim_path" OPENSYSML_RELEASES_API="$pending/list.json" sh "$root/install.sh" --base-url "$pending" --prefix "$prefix" 2>&1)
	status=$?
	set -e
	if [[ "$status" -eq 0 ]]; then
		echo "ok   wget without curl, latest without assets yet" && said "Installing OpenSysML (v8.1.0)" && installed bin/sysml
	else
		echo "FAIL wget without curl, latest without assets yet: exit $status" >&2 && printf '%s\n' "$out" >&2 && failures=$((failures + 1))
	fi
	n=$((n + 1)) && prefix="$work/install-$n"
	set +e
	out=$(PATH="$shim_path" OPENSYSML_RELEASES_API="$pending/list.json" sh "$root/install.sh" --base-url "$failing" --prefix "$prefix" 2>&1)
	status=$?
	set -e
	if [[ "$status" -ne 0 ]] && [[ "$out" == *"could not download $failing/download/v8.3.0/SHA256SUMS.txt"* ]]; then
		echo "ok   wget without curl, latest whose manifest the server fails on" && unsaid "not uploaded yet" && absent bin
	else
		echo "FAIL wget without curl, latest whose manifest the server fails on: exit $status" >&2 && printf '%s\n' "$out" >&2 && failures=$((failures + 1))
	fi
else
	echo "skip wget without curl, latest without assets yet: wget or sha256sum not on PATH"
fi

if shim_path=$(shim "${essentials[@]}" curl sha256sum); then
	n=$((n + 1)) && prefix="$work/install-$n"
	set +e
	out=$(PATH="$shim_path" sh "$root/install.sh" --base-url "$base" --verify-signature --prefix "$prefix" 2>&1)
	status=$?
	set -e
	if [[ "$status" -ne 0 ]] && [[ "$out" == *"--verify-signature needs cosign on PATH"* ]]; then
		echo "ok   signature verification without cosign"
	else
		echo "FAIL signature verification without cosign: exit $status" >&2 && printf '%s\n' "$out" >&2 && failures=$((failures + 1))
	fi
else
	echo "skip signature verification without cosign: curl or sha256sum not on PATH"
fi

# Only the bundle needs tar; a tool published on its own installs without it.
no_tar=()
for tool in "${essentials[@]}"; do
	[[ "$tool" == tar || "$tool" == gzip ]] || no_tar+=("$tool")
done
if shim_path=$(shim "${no_tar[@]}" curl sha256sum); then
	n=$((n + 1)) && prefix="$work/install-$n"
	set +e
	out=$(PATH="$shim_path" sh "$root/install.sh" --base-url "$base" --tools sysml-grpc --prefix "$prefix" 2>&1)
	status=$?
	set -e
	if [[ "$status" -eq 0 ]] && [[ -x "$prefix/bin/sysml-grpc" ]] && [[ "$out" != *"opensysml-$host.tar.gz"* ]]; then
		echo "ok   sysml-grpc alone without tar"
	else
		echo "FAIL sysml-grpc alone without tar: exit $status" >&2 && printf '%s\n' "$out" >&2 && failures=$((failures + 1))
	fi
	n=$((n + 1)) && prefix="$work/install-$n"
	set +e
	out=$(PATH="$shim_path" sh "$root/install.sh" --base-url "$base" --prefix "$prefix" 2>&1)
	status=$?
	set -e
	if [[ "$status" -ne 0 ]] && [[ "$out" == *"tar is needed to extract opensysml-$host.tar.gz"* ]]; then
		echo "ok   the bundle without tar"
	else
		echo "FAIL the bundle without tar: exit $status" >&2 && printf '%s\n' "$out" >&2 && failures=$((failures + 1))
	fi
else
	echo "skip without tar: curl or sha256sum not on PATH"
fi

if command -v pwsh >/dev/null 2>&1; then
	pwsh -NoProfile -File "$root/scripts/install-test.ps1" -Script "$root/install.ps1" -BaseUrl "$base" -MirrorUrl "$mirror" -PendingUrl "$pending" -FailingUrl "$failing" -CutUrl "$cut" \
		-HostPlatform "$host" -Good "$good" -Signed "$signed" -Tampered "$tampered" -Unlisted "$unlisted" -NoKernel "$nokernel" -NoGrpc "$nogrpc" \
		-Repeated "$repeated" -Conflicting "$conflicting" ||
		failures=$((failures + 1))
else
	echo "skip install.ps1: pwsh not on PATH"
fi

if [[ "$failures" -ne 0 ]]; then
	echo "install-test: $failures failure(s)" >&2
	exit 1
fi
echo "install-test: all cases passed"
