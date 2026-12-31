# OpenSysML review — report index

| Group | Area | Report | Reproducers |
|-------|------|--------|-------------|
| Core language (#3119) | `syntax` | [`syntax.md`](syntax.md) | `review/repros/syntax/` |
| Core language (#3119) | `semantic` | [`semantic.md`](semantic.md) | `review/repros/semantic/` |
| Core language (#3119) | `ir` | [`ir.md`](ir.md) | `review/repros/ir/` |
| Core language (#3119) | `check` | [`check.md`](check.md) | `review/repros/check/` |
| Core language (#3119) | `workspace` | [`workspace.md`](workspace.md) | `review/repros/workspace/` |
| Execution (#3120) | `runtime` | [`runtime.md`](runtime.md) | `review/repros/runtime/` |
| Execution (#3120) | `exec-support` | [`exec-support.md`](exec-support.md) | `review/repros/exec-support/` |
| Interchange & rendering (#3121) | `translate` | [`translate.md`](translate.md) | `review/repros/translate/` |
| Interchange & rendering (#3121) | `doc` | [`doc.md`](doc.md) | `review/repros/doc/` |
| Frontends & security (#3122) | `frontend-cli` | [`frontend-cli.md`](frontend-cli.md) | `review/repros/frontend-cli/` |
| Frontends & security (#3122) | `frontend-proto` | [`frontend-proto.md`](frontend-proto.md) | `review/repros/frontend-proto/` |
| Frontends & security (#3122) | `cross-cutting` | [`cross-cutting.md`](cross-cutting.md) | `review/repros/cross-cutting/` |
| Build, tests, docs & perf (#3123) | `build-ci` | [`build-ci.md`](build-ci.md) | `review/repros/build-ci/` |
| Build, tests, docs & perf (#3123) | `tests` | [`tests.md`](tests.md) | `review/repros/tests/` |
| Build, tests, docs & perf (#3123) | `docs` | [`docs.md`](docs.md) | `review/repros/docs/` |
| Build, tests, docs & perf (#3123) | `perf` | [`perf.md`](perf.md) | `review/repros/perf/` |

Reviewed tree: `0d9714d770`. Language bindings excluded. Go reproducers are opt-in behind
`-tags review_repro`.

## Key findings by group

### Core language (#3119)

- Parser correctness and robustness: `include <ref>` missing-terminator acceptance, formatter/CR/idempotence issues, pack-decoder allocation amplification.
- Semantic divergence: `query.MetamodelTypeNameOf` disagrees with `Model.MetaclassOf`; KerML token highlighting and quantity/unit ordering defects.
- IR/lowering: shared slices in `view.Rendering.Clone()`, joins fed by pseudostate transitions, inherited state attribute reordering, nil-API panics.
- Validation: diagnostic severity mismatches, rename false refusals from message-based diagnostic identity, parse-diagnostic gating gap.
- Workspace/stdlib: symlinked bundle failures, cached source slice aliasing, missing highlight hydration, nondeterministic name ordering.

### Execution (#3120)

- External-engine `Covers`/`Run` ignore `OPENSYSML_TOOL_TIMEOUT` and plan deadlines; stdin writes can block indefinitely.
- Timeouts kill only direct child processes, leaving spawned descendants alive; FMI multi-dimensional output handling is wrong.
- Runtime trace clearing retains records/instances; state data collapses same-path states nondeterministically; released executors still accept work.
- Analysis/SMT optimization can report results that witness replay rejects; nil/zero API panics and registry/env-order races.

### Interchange and document rendering (#3121)

- Codegen injection from legal unrestricted SysML names in generated C/Go; Turtle language-tag/prefix/IRI injection.
- Migration/FMI text escaping and image-URL host escape, truncated API listings, unbounded archive streams, non-finite geometry.
- Markdown code-fence swallowing from leading `~~~`; exact Rational comparison through `float64`.
- Unbounded converter output and missing cancellation/process-group handling; dropped view notices; query value-translation gaps.

### Frontends, protocols, and cross-cutting security (#3122)

- Pre-auth unbounded gRPC request-body reads; parser stack/memory exhaustion on deep nesting; cross-tenant MCP object leakage.
- MCP replay/schedule host-file escape, relative-path/root mismatches, cancellation gaps, session/workspace resource exhaustion.
- Shared `SymbolContext` locking gap (suspected race), cancellation/deadline mapping issues, LSP error-code and queue-blocking issues.
- Process cleanup, bounded outputs, deterministic ordering, and shared-cache/principal-isolation gaps.

### Build, CI, tests, documentation, and performance (#3123)

- Release/CI: missing Brotli WASM release assets, `pull_request_target` credential exposure in `rebaseline.yml`, missing doc-counts/metamodel/proto wiring, mutable/unpinned provisioning.
- Tests/gates: `TestExamplesSweepCorpora` baseline failure without downloaded corpora, stale size allowlist, require-variable semantics, silent skipped gates and vacuous sweeps.
- Docs: stale client capability/release claims and examples, broken/404 links, wrong branch links and stale RPC counts.
- Performance: ~4.4 MB allocation per API-JSON binding, O(N²) wildcard-import index, transcript reanalysis, whole-document LSP copies and per-request reference rebuilds.
