# OpenSysML review findings — Core language (syntax, semantics, IR/lowering, validation, workspace/stdlib)

Read-only review artifacts for the **Core language (syntax, semantics, IR/lowering, validation, workspace/stdlib)** area group, produced against tree
`0d9714d770` (language bindings excluded). No production or test code is modified.

## Reports

| Area | Report | Reproducers |
|------|--------|-------------|
| `syntax` | [`reports/syntax.md`](reports/syntax.md) | `repros/syntax/` |
| `semantic` | [`reports/semantic.md`](reports/semantic.md) | `repros/semantic/` |
| `ir` | [`reports/ir.md`](reports/ir.md) | `repros/ir/` |
| `check` | [`reports/check.md`](reports/check.md) | `repros/check/` |
| `workspace` | [`reports/workspace.md`](reports/workspace.md) | `repros/workspace/` |

Every finding in each report includes a standalone explanation, exact location and impact, a
reproduction/evidence pointer (runnable probe or deterministic static evidence), expected
wrong/failing output, verification result, and fix direction.

## Running the reproducers

Each `repros/<area>/README.md` gives exact commands. Reproducers intentionally fail or print
`CONFIRMED`/`REPRODUCED`/`BUG:` while the defects remain. Temporary files used during verification
were removed; only these review artifacts were added.
