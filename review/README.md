# OpenSysML review findings — Execution (runtime/traces and analysis/SMT/FMI/engines)

Read-only review artifacts for the **Execution (runtime/traces and analysis/SMT/FMI/engines)** area group, produced against tree
`0d9714d770` (language bindings excluded). No production or test code is modified.

## Reports

| Area | Report | Reproducers |
|------|--------|-------------|
| `runtime` | [`reports/runtime.md`](reports/runtime.md) | `repros/runtime/` |
| `exec-support` | [`reports/exec-support.md`](reports/exec-support.md) | `repros/exec-support/` |

Every finding in each report includes a standalone explanation, exact location and impact, a
reproduction/evidence pointer (runnable probe or deterministic static evidence), expected
wrong/failing output, verification result, and fix direction.

## Running the reproducers

Each `repros/<area>/README.md` gives exact commands. Reproducers intentionally fail or print
`CONFIRMED`/`REPRODUCED`/`BUG:` while the defects remain. Temporary files used during verification
were removed; only these review artifacts were added.
