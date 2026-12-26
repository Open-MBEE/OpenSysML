# OpenSysML review findings — Frontends, protocols, and cross-cutting security

Read-only review artifacts for the **Frontends, protocols, and cross-cutting security** area group, produced against tree
`0d9714d770` (language bindings excluded). No production or test code is modified.

## Reports

| Area | Report | Reproducers |
|------|--------|-------------|
| `frontend-cli` | [`reports/frontend-cli.md`](reports/frontend-cli.md) | `repros/frontend-cli/` |
| `frontend-proto` | [`reports/frontend-proto.md`](reports/frontend-proto.md) | `repros/frontend-proto/` |
| `cross-cutting` | [`reports/cross-cutting.md`](reports/cross-cutting.md) | `repros/cross-cutting/` |

Every finding in each report includes a standalone explanation, exact location and impact, a
reproduction/evidence pointer (runnable probe or deterministic static evidence), expected
wrong/failing output, verification result, and fix direction.

## Running the reproducers

Each `repros/<area>/README.md` gives exact commands. Reproducers intentionally fail or print
`CONFIRMED`/`REPRODUCED`/`BUG:` while the defects remain. Temporary files used during verification
were removed; only these review artifacts were added.
