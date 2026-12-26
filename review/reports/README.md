# Execution (runtime/traces and analysis/SMT/FMI/engines) — report index

| Area | Report | Reproducers |
|------|--------|-------------|
| `runtime` | [`runtime.md`](runtime.md) | `review/repros/runtime/` |
| `exec-support` | [`exec-support.md`](exec-support.md) | `review/repros/exec-support/` |

Reviewed tree: `0d9714d770`. Language bindings excluded.

## Key findings in this group

- External-engine `Covers`/`Run` ignore `OPENSYSML_TOOL_TIMEOUT` and plan deadlines; stdin writes can block indefinitely.
- Timeouts kill only direct child processes, leaving spawned descendants alive; FMI multi-dimensional output handling is wrong.
- Runtime trace clearing retains records/instances; state data collapses same-path states nondeterministically; released executors still accept work.
- Analysis/SMT optimization can report results that witness replay rejects; nil/zero API panics and registry/env-order races.
