#!/usr/bin/env bash
# Exercises the exit codes of scripts/check-upstream-drift.sh, which the
# Upstream drift workflow reads: 0 current, 1 moved, 2 a source unread. Runs
# against throwaway local repositories and unreachable page URLs, without the
# network.
set -euo pipefail

script="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/check-upstream-drift.sh"
work="$(mktemp -d)"
server_pid=""
cleanup() {
	if [[ -n "$server_pid" ]]; then
		kill "$server_pid" 2>/dev/null || true
		wait "$server_pid" 2>/dev/null || true
	fi
	rm -rf "$work"
}
trap cleanup EXIT

failed=0
ok() { echo "ok   $*"; }
fail() {
	echo "FAIL $*" >&2
	failed=1
}

# A release-shaped repository: the pinned tag at one commit, with the four
# specification documents and what the directory already holds, optionally a newer tag.
make_repo() {
	local dir=$1
	git init -q -b main "$dir"
	git -C "$dir" add -A
	git -C "$dir" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m pinned
	git -C "$dir" tag 2026-09
	git -C "$dir" config uploadpack.allowFilter true
	git -C "$dir" config uploadpack.allowAnySHA1InWant true
}
# The three pinned OMG files, as omg.org and the mirror serve them.
omg="$work/omg"
mirror="$work/mirror"
mkdir -p "$omg" "$mirror"
while read -r name asset; do
	printf 'pinned %s\n' "$name" >"$omg/$name"
	cp "$omg/$name" "$mirror/$asset"
done <<'FILES'
SysML.json ptc-25-04-32.json
PSSM_TestSuite.xmi ptc-18-11-06.xmi
SysMLv1Tov2.xmi ptc-25-04-10.xmi
FILES
digest() {
	local file="$1"
	sha256sum "$file" | cut -d' ' -f1
}

pilot="$work/pilot.git"
release="$work/release.git"
schema_path=org.omg.sysml/json-schema/SysML.json
mkdir -p "$pilot/$(dirname "$schema_path")"
cp "$omg/SysML.json" "$pilot/$schema_path"
make_repo "$pilot"
make_repo "$release"
pinned_pilot="$(git -C "$pilot" rev-parse 2026-09)"
pinned_release="$(git -C "$release" rev-parse 2026-09)"
# The pinned digests are those of the files as first published.
cp -r "$omg" "$work/pin"
page="$work/page.html"
printf '<a href="/spec/SysML/2.0/Beta4">2.0 Beta4</a><a href="/spec/KerML/1.0/Beta4">1.0 Beta4</a>\n' >"$page"

# Local loopback HTTPS server so check-upstream-drift.sh stays strictly HTTPS-only.
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj "/CN=127.0.0.1" \
	-addext "subjectAltName=IP:127.0.0.1" \
	-keyout "$work/key.pem" -out "$work/cert.pem" 2>/dev/null
python3 - "$work" "$work/cert.pem" "$work/key.pem" "$work/port" <<'PY' >/dev/null 2>&1 &
import functools, http.server, ssl, sys
root, cert, key, port_file = sys.argv[1:5]
class QuietHandler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, format, *args): pass
h = functools.partial(QuietHandler, directory=root)
srv = http.server.ThreadingHTTPServer(("127.0.0.1", 0), h)
ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
ctx.load_cert_chain(cert, key)
srv.socket = ctx.wrap_socket(srv.socket, server_side=True)
with open(port_file, "w") as f:
    f.write(str(srv.server_address[1]))
srv.serve_forever()
PY
server_pid=$!
for _ in $(seq 1 50); do
	[[ -s "$work/port" ]] && break
	sleep 0.05
done
if [[ ! -s "$work/port" ]]; then
	echo "FAIL local HTTPS fixture server did not start" >&2
	exit 1
fi
base="https://127.0.0.1:$(cat "$work/port")"

run() {
	local status=0
	CURL_CA_BUNDLE="$work/cert.pem" \
		PILOT_TAG=2026-09 PILOT_COMMIT="$pinned_pilot" PILOT_RELEASE_COMMIT="$pinned_release" \
		PILOT_REPO="file://$pilot" PILOT_RELEASE_REPO="file://$release" \
		OMG_SYSML_PAGE="${SYSML_PAGE:-$base/page.html}" OMG_KERML_PAGE="${KERML_PAGE:-$base/page.html}" \
		OMG_MIRROR_BASE="$base/mirror" \
		OMG_SYSML_JSON_SCHEMA_PILOT_URL="$base/pilot.git/$schema_path" \
		OMG_SYSML_JSON_SCHEMA_URL="$base/omg/SysML.json" OMG_SYSML_JSON_SCHEMA_SHA256="$(digest "$work/pin/SysML.json")" \
		PSSM_SUITE_URL="$base/omg/PSSM_TestSuite.xmi" PSSM_SUITE_SHA256="$(digest "$work/pin/PSSM_TestSuite.xmi")" \
		SYSML_V1TOV2_URL="$base/omg/SysMLv1Tov2.xmi" SYSML_V1TOV2_SHA256="$(digest "$work/pin/SysMLv1Tov2.xmi")" \
		"$script" >"$work/out.txt" 2>&1 || status=$?
	echo "$status"
}
expect() {
	local what=$1 want=$2 got=$3 pattern=$4
	if [[ "$got" == "$want" ]] && grep -qE -- "$pattern" "$work/out.txt"; then ok "$what"; else
		fail "$what: exit $got (want $want); output:"
		sed 's/^/     /' "$work/out.txt" >&2
	fi
}

# 1. Everything where the pin says: exit 0.
expect "pin current exits 0" 0 "$(run)" '^Upstream is where the pin says\.$'

# 2. A newer release tag upstream: exit 1 and the movement named.
git -C "$pilot" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m newer
git -C "$pilot" tag 2026-09.1
expect "newer release exits 1" 1 "$(run)" '^MOVED: pilot implementation: release 2026-09.1 is published, the pin is 2026-09$'
git -C "$pilot" tag -d 2026-09.1 >/dev/null

# 3. The pinned tag moved to another commit: exit 1.
git -C "$release" -c user.name=t -c user.email=t@example.invalid commit -q --allow-empty -m retag
git -C "$release" tag -f 2026-09 >/dev/null
expect "moved tag exits 1" 1 "$(run)" '^MOVED: release repository: tag 2026-09 resolves to [0-9a-f]{40}, the pin says '"$pinned_release"'$'
git -C "$release" tag -f 2026-09 "$pinned_release" >/dev/null

# 4. An OMG page listing an unrecorded version: exit 1.
printf '<a href="/spec/SysML/2.1">2.1</a>\n' >"$work/newer.html"
expect "unrecorded OMG version exits 1" 1 "$(SYSML_PAGE="$base/newer.html" run)" '^MOVED: OMG SysML page lists versions this script has not recorded: 2.1'

# 5. A source that cannot be read, with no movement found: exit 2, not 1.
expect "unreadable page exits 2" 2 "$(SYSML_PAGE="$base/absent.html" run)" '^UNREAD: OMG SysML page .* could not be read$'
expect "unreadable page is not reported as movement" 2 "$(SYSML_PAGE="$base/absent.html" run)" '^Upstream could not be fully read; nothing is known about movement\.$'
if grep -q '^MOVED:' "$work/out.txt"; then fail "unreadable page reported MOVED"; else ok "unreadable page reports no MOVED line"; fi

# 6. Movement and an unread source together: movement wins, exit 1.
git -C "$pilot" tag 2026-09.1
expect "movement beside an unread source exits 1" 1 "$(SYSML_PAGE="$base/absent.html" run)" '^UNREAD: OMG SysML page'
if grep -q '^MOVED: pilot implementation: release 2026-09.1' "$work/out.txt"; then ok "the movement is still reported"; else fail "movement missing beside an unread source"; fi

git -C "$pilot" tag -d 2026-09.1 >/dev/null

# 7. OMG republished a pinned file: exit 1, the mirror still the pinned one.
echo republished >"$omg/PSSM_TestSuite.xmi"
expect "republished OMG file exits 1" 1 "$(run)" '^MOVED: PSSM_TestSuite\.xmi at '"$base"'/omg/PSSM_TestSuite\.xmi has sha256 [0-9a-f]{64}, the pin is '"$(digest "$work/pin/PSSM_TestSuite.xmi")"'$'
if grep -qF "PSSM_TestSuite.xmi at $base/mirror/ptc-18-11-06.xmi is the pinned file" "$work/out.txt"; then ok "the mirror is reported as the pinned file"; else fail "mirror not reported beside a republished OMG file"; fi
cp "$work/pin/PSSM_TestSuite.xmi" "$omg/PSSM_TestSuite.xmi"

# 8. The mirror's copy is not the pinned file: exit 1.
echo tampered >"$mirror/ptc-25-04-10.xmi"
expect "differing mirror exits 1" 1 "$(run)" '^MOVED: SysMLv1Tov2\.xmi at '"$base"'/mirror/ptc-25-04-10\.xmi has sha256 '
cp "$work/pin/SysMLv1Tov2.xmi" "$mirror/ptc-25-04-10.xmi"

# 9. omg.org refuses a pinned file, the mirror serves it: exit 2, not movement.
rm "$omg/SysML.json"
expect "unreadable OMG file exits 2" 2 "$(run)" '^UNREAD: SysML\.json could not be read from '"$base"'/omg/SysML\.json$'
cp "$work/pin/SysML.json" "$omg/SysML.json"

# 10. A newer pilot release ships a different SysML.json: exit 1.
echo revised >"$pilot/$schema_path"
git -C "$pilot" -c user.name=t -c user.email=t@example.invalid commit -q -am revised
git -C "$pilot" tag 2026-10
expect "revised pilot schema exits 1" 1 "$(run)" '^MOVED: pilot release 2026-10 ships a SysML\.json with sha256 '
git -C "$pilot" tag -d 2026-10 >/dev/null
git -C "$pilot" reset -q --hard 2026-09

# 11. Non-HTTPS URLs are refused by --proto '=https'.
expect "non-HTTPS URL is refused" 2 "$(SYSML_PAGE="file://$page" run)" '^UNREAD: OMG SysML page file://.* could not be read$'

if [[ "$failed" -ne 0 ]]; then
	echo "some check-upstream-drift cases failed" >&2
	exit 1
fi
echo "all check-upstream-drift cases passed"
