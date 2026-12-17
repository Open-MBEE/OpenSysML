# Build, CI, tests, documentation, and performance — report index

| Area | Report | Reproducers |
|------|--------|-------------|
| `build-ci` | [`build-ci.md`](build-ci.md) | `review/repros/build-ci/` |
| `tests` | [`tests.md`](tests.md) | `review/repros/tests/` |
| `docs` | [`docs.md`](docs.md) | `review/repros/docs/` |
| `perf` | [`perf.md`](perf.md) | `review/repros/perf/` |

Reviewed tree: `0d9714d770`. Language bindings excluded.

## Key findings in this group

- Release/CI: missing Brotli WASM release assets, `pull_request_target` credential exposure in `rebaseline.yml`, missing doc-counts/metamodel/proto wiring, mutable/unpinned provisioning.
- Tests/gates: `TestExamplesSweepCorpora` baseline failure without downloaded corpora, stale size allowlist, require-variable semantics, silent skipped gates and vacuous sweeps.
- Docs: stale client capability/release claims and examples, broken/404 links, wrong branch links and stale RPC counts.
- Performance: ~4.4 MB allocation per API-JSON binding, O(N²) wildcard-import index, transcript reanalysis, whole-document LSP copies and per-request reference rebuilds.
