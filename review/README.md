# OpenSysML review findings

Read-only review artifacts across all five area groups, originally produced against tree
`0d9714d770` (language bindings excluded) in PRs #3119–#3123 and combined here. No production
code is modified.

## Reports

| Group | Area | Report | Reproducers |
|-------|------|--------|-------------|
| Core language (#3119) | `syntax` | [`reports/syntax.md`](reports/syntax.md) | `repros/syntax/` |
| Core language (#3119) | `semantic` | [`reports/semantic.md`](reports/semantic.md) | `repros/semantic/` |
| Core language (#3119) | `ir` | [`reports/ir.md`](reports/ir.md) | `repros/ir/` |
| Core language (#3119) | `check` | [`reports/check.md`](reports/check.md) | `repros/check/` |
| Core language (#3119) | `workspace` | [`reports/workspace.md`](reports/workspace.md) | `repros/workspace/` |
| Execution (#3120) | `runtime` | [`reports/runtime.md`](reports/runtime.md) | `repros/runtime/` |
| Execution (#3120) | `exec-support` | [`reports/exec-support.md`](reports/exec-support.md) | `repros/exec-support/` |
| Interchange & rendering (#3121) | `translate` | [`reports/translate.md`](reports/translate.md) | `repros/translate/` |
| Interchange & rendering (#3121) | `doc` | [`reports/doc.md`](reports/doc.md) | `repros/doc/` |
| Frontends & security (#3122) | `frontend-cli` | [`reports/frontend-cli.md`](reports/frontend-cli.md) | `repros/frontend-cli/` |
| Frontends & security (#3122) | `frontend-proto` | [`reports/frontend-proto.md`](reports/frontend-proto.md) | `repros/frontend-proto/` |
| Frontends & security (#3122) | `cross-cutting` | [`reports/cross-cutting.md`](reports/cross-cutting.md) | `repros/cross-cutting/` |
| Build, tests, docs & perf (#3123) | `build-ci` | [`reports/build-ci.md`](reports/build-ci.md) | `repros/build-ci/` |
| Build, tests, docs & perf (#3123) | `tests` | [`reports/tests.md`](reports/tests.md) | `repros/tests/` |
| Build, tests, docs & perf (#3123) | `docs` | [`reports/docs.md`](reports/docs.md) | `repros/docs/` |
| Build, tests, docs & perf (#3123) | `perf` | [`reports/perf.md`](reports/perf.md) | `repros/perf/` |

Every finding in each report includes a standalone explanation, exact location and impact, a
reproduction/evidence pointer (runnable probe or deterministic static evidence), expected
wrong/failing output, verification result, and fix direction.

## Running the reproducers

All Go reproducers under `review/repros/` are gated behind the `review_repro` build tag so they
do not run as part of `go test ./...` or the default CI shards. Pass `-tags review_repro` when
running any Go test or `main.go` probe documented in `repros/<area>/README.md`:

```bash
go test -tags review_repro -count=1 ./review/repros/<area>
go run -tags review_repro ./review/repros/<area>/<probe>
```

Reproducers intentionally fail or print `CONFIRMED`/`REPRODUCED`/`BUG:` while the defects
remain. Temporary files used during verification were removed; only these review artifacts were
added.
