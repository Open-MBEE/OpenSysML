# OpenSysML review findings — Interchange and document rendering (RDF/XMI/migration/codegen and Markdown/HTML/PDF)

Read-only review artifacts for the **Interchange and document rendering (RDF/XMI/migration/codegen and Markdown/HTML/PDF)** area group, produced against tree
`0d9714d770` (language bindings excluded). No production or test code is modified.

## Reports

| Area | Report | Reproducers |
|------|--------|-------------|
| `translate` | [`reports/translate.md`](reports/translate.md) | `repros/translate/` |
| `doc` | [`reports/doc.md`](reports/doc.md) | `repros/doc/` |

Every finding in each report includes a standalone explanation, exact location and impact, a
reproduction/evidence pointer (runnable probe or deterministic static evidence), expected
wrong/failing output, verification result, and fix direction.

## Running the reproducers

Each `repros/<area>/README.md` gives exact commands. Reproducers intentionally fail or print
`CONFIRMED`/`REPRODUCED`/`BUG:` while the defects remain. Temporary files used during verification
were removed; only these review artifacts were added.
