#!/usr/bin/env bash
# rebaseline-outside.sh <allowed-paths>: reads file names, one per line, and prints those ci:rebaseline may not settle or re-record:
# outside <allowed-paths> (one per line; a directory claims what is under it), or a source fixture under a golden directory.
set -euo pipefail

allowed=$(printf '%s\n' "${1:?usage: rebaseline-outside.sh <allowed-paths>}" | sed '/^$/d')
while IFS= read -r file; do
	[[ -n "$file" ]] || continue
	ok=0
	while IFS= read -r path; do
		case "$file" in "$path"|"$path"/*) ok=1 ;; *) ;; esac  # another allowed path may still claim the file
	done <<< "$allowed"
	case "$file" in */testdata/*.golden|*/testdata/*.golden.*|*/testdata/*.sha256) ;; */testdata/*.sysml|*/testdata/*.kerml|*/testdata/*.ttl) ok=0 ;; *) ;; esac  # any other file keeps the allowed-paths verdict
	[[ "$ok" = 1 ]] || printf '%s\n' "$file"
done
