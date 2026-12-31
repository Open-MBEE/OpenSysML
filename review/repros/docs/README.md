# Docs / prose review reproducers

Every finding in `review/reports/docs.md` has a runnable check in `verify.py` and a
standalone note here with exact run instructions and expected failing output.

## Run all checks

```bash
cd <repository root>
python3 review/repros/docs/verify.py
```

Expected on the current tree: each finding prints `REPRODUCED [N]`, the summary reads
`Summary: 15 reproduced, 0 clean: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15]`, and
the script exits `1` (each check asserts the desired/fixed state). Requires Python 3 and Go
(for `%budget` via `go run ./cmd/sysml`). The script is read-only.

Run one finding:

```bash
python3 review/repros/docs/verify.py 3
```

Finding 15 reads the local `git status`; on a clean upstream clone those untracked files do
not exist and that check prints `N/A [15]`.

Optional full-site evidence for findings 3 and 4 (needs the pinned docs toolchain):

```bash
python3 -m venv /tmp/docs-venv
/tmp/docs-venv/bin/pip install -q -r docs-requirements.txt
/tmp/docs-venv/bin/python -m mkdocs build --strict --site-dir /tmp/docs-site
grep -n 'smt-model-checking' /tmp/docs-site/reference/cli/index.html   # broken relative href
grep -o 'https://github.com/Open-MBEE/OpenSysML/blob/main/[^"]*' /tmp/docs-site/index.html | sort -u
```

## Notes

- [readme-clients-stale.md](readme-clients-stale.md) — finding 1: README client capability, status and Maven Central claims are stale.
- [readme-python-example-slots.md](readme-python-example-slots.md) — finding 2: README Python example uses removed `Instance.slots`.
- [mkdocs-multiline-link.md](mkdocs-multiline-link.md) — finding 3: wrapped link to an excluded page is not rewritten.
- [mkdocs-main-branch-links.md](mkdocs-main-branch-links.md) — finding 4: site hooks hard-code `main` while building from `develop`.
- [spec-compliance-md-link-github.md](spec-compliance-md-link-github.md) — finding 5: links to generated `spec-compliance.md` 404 on GitHub.
- [internals-printer-claim.md](internals-printer-claim.md) — finding 6: internals docs claim no SysML printer exists.
- [stale-version-pins.md](stale-version-pins.md) — finding 7: stale Rust/Go install version pins.
- [service-transports-rpc-capabilities.md](service-transports-rpc-capabilities.md) — finding 8: stale RPC count and missing capabilities in service-transports.
- [architecture-status-stale.md](architecture-status-stale.md) — finding 9: stale duplicated Development Status table.
- [repl-budget-count.md](repl-budget-count.md) — finding 10: `%budget` says five bounds; binary prints eight.
- [env-smt-count.md](env-smt-count.md) — finding 11: `OPENSYSML_SMT*` says three; four listed.
- [reference-seven-vs-eight.md](reference-seven-vs-eight.md) — finding 12: reference index says seven ways vs eight.
- [roadmap-stale.md](roadmap-stale.md) — finding 13: roadmap is still the v0.11.0 snapshot.
- [minor-readme-placeholder.md](minor-readme-placeholder.md) — finding 14: README contact placeholder.
- [untracked-root-docs.md](untracked-root-docs.md) — finding 15 (Info, local-tree only): stray untracked root prose files.
