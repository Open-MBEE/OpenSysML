# Frontends, protocols, and cross-cutting security — report index

| Area | Report | Reproducers |
|------|--------|-------------|
| `frontend-cli` | [`frontend-cli.md`](frontend-cli.md) | `review/repros/frontend-cli/` |
| `frontend-proto` | [`frontend-proto.md`](frontend-proto.md) | `review/repros/frontend-proto/` |
| `cross-cutting` | [`cross-cutting.md`](cross-cutting.md) | `review/repros/cross-cutting/` |

Reviewed tree: `0d9714d770`. Language bindings excluded.

## Key findings in this group

- Pre-auth unbounded gRPC request-body reads; parser stack/memory exhaustion on deep nesting; cross-tenant MCP object leakage.
- MCP replay/schedule host-file escape, relative-path/root mismatches, cancellation gaps, session/workspace resource exhaustion.
- Shared `SymbolContext` locking gap (suspected race), cancellation/deadline mapping issues, LSP error-code and queue-blocking issues.
- Process cleanup, bounded outputs, deterministic ordering, and shared-cache/principal-isolation gaps.
