# OpenSysML review findings — Build, CI, tests, documentation, and performance

Read-only review artifacts for the **Build, CI, tests, documentation, and performance** area group, produced against tree
`0d9714d770` (language bindings excluded). No production or test code is modified.

## Reports

| Area | Report | Reproducers |
|------|--------|-------------|
| `build-ci` | [`reports/build-ci.md`](reports/build-ci.md) | `repros/build-ci/` |
| `tests` | [`reports/tests.md`](reports/tests.md) | `repros/tests/` |
| `docs` | [`reports/docs.md`](reports/docs.md) | `repros/docs/` |
| `perf` | [`reports/perf.md`](reports/perf.md) | `repros/perf/` |

Every finding in each report includes a standalone explanation, exact location and impact, a
reproduction/evidence pointer (runnable probe or deterministic static evidence), expected
wrong/failing output, verification result, and fix direction.

## Running the reproducers

Each `repros/<area>/README.md` gives exact commands. Reproducers intentionally fail or print
`CONFIRMED`/`REPRODUCED`/`BUG:` while the defects remain. Temporary files used during verification
were removed; only these review artifacts were added.
