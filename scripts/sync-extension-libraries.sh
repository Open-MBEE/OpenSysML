#!/usr/bin/env bash
# Point OpenSysML at a version of Open-MBEE/OpenSysML-Extensions-Library.
#
# The binaries bundle the libraries from that repository's Go module, which
# go.mod and tools/go.mod require at one version. Nothing is copied here.
#
#   scripts/sync-extension-libraries.sh --ref REF     require a commit, branch or tag
#   scripts/sync-extension-libraries.sh --source DIR  build against a local checkout
#   scripts/sync-extension-libraries.sh --check       verify the requirement; exit 1 on drift
set -euo pipefail

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
extensions_module="github.com/Open-MBEE/OpenSysML-Extensions-Library"
extensions_repo="${EXTENSIONS_REPO:-https://$extensions_module.git}"
reference="internal/workspace/reference/reference.go"

check=0
ref=""
source_dir=""
while [[ $# -gt 0 ]]; do
	case "$1" in
		--check)
			check=1
			shift
			;;
		--ref)
			ref="${2:?--ref needs a commit, branch or tag}"
			shift 2
			;;
		--source)
			source_dir="${2:?--source needs a directory}"
			shift 2
			;;
		*)
			echo "error: unknown argument: $1" >&2
			exit 2
			;;
	esac
done
if (( check + ${#ref} + ${#source_dir} == 0 )); then
	echo "usage: $0 --ref REF | --source DIR | --check" >&2
	exit 2
fi
if [[ -n "$ref" && -n "$source_dir" ]] || { [[ "$check" -eq 1 ]] && [[ -n "$ref$source_dir" ]]; }; then
	echo "error: --ref, --source and --check are exclusive" >&2
	exit 2
fi

# required_version FILE: the version FILE requires the module at.
required_version() {
	local file="$1"
	sed -nE "s|^[[:space:]]*(require[[:space:]]+)?${extensions_module}[[:space:]]+(v[^[:space:]]+).*|\2|p" "$repo_root/$file" | head -1
}

# recorded_commit: the commit the reference tools link extension declarations at.
recorded_commit() {
	sed -nE 's|^[[:space:]]*ExtensionCommit[[:space:]]*=[[:space:]]*"([0-9a-f]{40})".*|\1|p' "$repo_root/$reference"
}

if [[ "$check" -eq 1 ]]; then
	problems=()
	for dir in "internal/workspace/libs/stdlib/OpenSysML Libraries" internal/workspace/libs/extensions-project; do
		if [[ -e "$repo_root/$dir" ]]; then
			problems+=("$dir exists: the libraries come from the Go module and are not copied here")
		fi
	done
	version="$(required_version go.mod)"
	[[ -n "$version" ]] || problems+=("go.mod does not require $extensions_module")
	for file in go.mod tools/go.mod; do
		if [[ "$(required_version "$file")" != "$version" ]]; then
			problems+=("$file requires $extensions_module at $(required_version "$file"), go.mod at $version")
		fi
		if grep -qE "^[[:space:]]*(replace[[:space:]]+)?$extensions_module([[:space:]]+v[^[:space:]]+)?[[:space:]]+=>" "$repo_root/$file"; then
			problems+=("$file replaces $extensions_module")
		fi
	done
	commit="$(recorded_commit)"
	if [[ -z "$commit" ]]; then
		problems+=("$reference states no ExtensionCommit")
	elif [[ "$version" =~ [.-][0-9]{14}-([0-9a-f]{12})$ ]]; then
		if [[ "$commit" != "${BASH_REMATCH[1]}"* ]]; then
			problems+=("ExtensionCommit $commit is not the required commit ${BASH_REMATCH[1]}")
		fi
	elif [[ -n "$version" ]]; then
		# A tagged version names no commit, so the tag is resolved upstream.
		tagged="$(git ls-remote "$extensions_repo" "refs/tags/$version^{}" "refs/tags/$version" | sort -k2 -r | head -1 | cut -f1)"
		if [[ "$commit" != "$tagged" ]]; then
			problems+=("ExtensionCommit $commit is not the commit of $version (${tagged:-tag not found})")
		fi
	fi
	if [[ "${#problems[@]}" -gt 0 ]]; then
		printf 'error: %s\n' "${problems[@]}" >&2
		echo "       run scripts/sync-extension-libraries.sh --ref REF to require one version everywhere" >&2
		exit 1
	fi
	echo "Extension libraries required at $version ($commit)"
	exit 0
fi

if [[ -n "$source_dir" ]]; then
	if [[ ! -d "$source_dir/libraries" ]]; then
		echo "error: $source_dir has no libraries/ directory" >&2
		exit 1
	fi
	# The requirement is replaced by this tree, so it must be the Go module.
	if ! grep -qxE "module[[:space:]]+$extensions_module" "$source_dir/go.mod" 2>/dev/null; then
		echo "error: $source_dir/go.mod does not declare module $extensions_module" >&2
		exit 1
	fi
	abs="$(cd "$source_dir" && pwd)"
	go mod edit -C "$repo_root" -replace "$extensions_module=$abs"
	go mod edit -C "$repo_root/tools" -replace "$extensions_module=$abs"
	go mod tidy -C "$repo_root"
	go mod tidy -C "$repo_root/tools"
	echo "Building against the local tree $abs; --check refuses this state, so do not commit it"
	exit 0
fi

# The version and the commit behind it are resolved once, so both modules and
# the recorded commit name the same one even when the ref moves meanwhile.
resolved="$(cd "$repo_root" && GOFLAGS=-mod=mod go list -m -json "$extensions_module@$ref")"
version="$(sed -nE 's|^[[:space:]]*"Version": "([^"]+)".*|\1|p' <<<"$resolved" | head -1)"
commit="$(sed -nE 's|^[[:space:]]*"Hash": "([0-9a-f]{40})".*|\1|p' <<<"$resolved" | head -1)"
if [[ -z "$version" || -z "$commit" ]]; then
	echo "error: could not resolve $extensions_module@$ref to a version and a commit" >&2
	exit 1
fi
echo "Resolved $ref to $commit"
go mod edit -C "$repo_root" -dropreplace "$extensions_module"
go mod edit -C "$repo_root/tools" -dropreplace "$extensions_module"
go get -C "$repo_root" "$extensions_module@$version"
go get -C "$repo_root/tools" "$extensions_module@$version"
go mod tidy -C "$repo_root"
go mod tidy -C "$repo_root/tools"
sed -i.bak -E "s|^([[:space:]]*ExtensionCommit[[:space:]]*=[[:space:]]*)\"[0-9a-f]{40}\"|\1\"$commit\"|" "$repo_root/$reference"
rm -f "$repo_root/$reference.bak"
echo "Required extension libraries at $version"
cat <<'EOT'
The bundled libraries changed. Before opening the pull request:
  make extension-libraries-pin-check         # engine contract, baseline provenance, stdlib and query tests
A failing provenance guard means the pilot-differential baselines record the old library digest:
adjudicate with `go run -C tools ./cmd/pilot-diff` / `./cmd/pilot-apijson-diff` and re-record with -update
(see AGENTS.md, "Bumping the extension-library pin").
EOT
