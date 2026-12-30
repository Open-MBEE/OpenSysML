#!/usr/bin/env bash

# The pin of the cross-MDK suite hideo67/sysmlv2-tests: three commits after its release v1.7.3. Move it
# with its baseline; see docs/project/hideo-suite.md.
HIDEO_SUITE_REPO="${HIDEO_SUITE_REPO:-https://github.com/hideo67/sysmlv2-tests.git}"
HIDEO_SUITE_COMMIT="${HIDEO_SUITE_COMMIT:-f0ee00025c54e4699ea42dd1606f9ddac3335872}"

# hideo_suite_pin is the stamp a fetched checkout records.
hideo_suite_pin() {
	printf '%s %s' "$HIDEO_SUITE_COMMIT" "$HIDEO_SUITE_REPO"
	return 0
}
