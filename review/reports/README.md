# Core language (syntax, semantics, IR/lowering, validation, workspace/stdlib) — report index

| Area | Report | Reproducers |
|------|--------|-------------|
| `syntax` | [`syntax.md`](syntax.md) | `review/repros/syntax/` |
| `semantic` | [`semantic.md`](semantic.md) | `review/repros/semantic/` |
| `ir` | [`ir.md`](ir.md) | `review/repros/ir/` |
| `check` | [`check.md`](check.md) | `review/repros/check/` |
| `workspace` | [`workspace.md`](workspace.md) | `review/repros/workspace/` |

Reviewed tree: `0d9714d770`. Language bindings excluded.

## Key findings in this group

- Parser correctness and robustness: `include <ref>` missing-terminator acceptance, formatter/CR/idempotence issues, pack-decoder allocation amplification.
- Semantic divergence: `query.MetamodelTypeNameOf` disagrees with `Model.MetaclassOf`; KerML token highlighting and quantity/unit ordering defects.
- IR/lowering: shared slices in `view.Rendering.Clone()`, joins fed by pseudostate transitions, inherited state attribute reordering, nil-API panics.
- Validation: diagnostic severity mismatches, rename false refusals from message-based diagnostic identity, parse-diagnostic gating gap.
- Workspace/stdlib: symlinked bundle failures, cached source slice aliasing, missing highlight hydration, nondeterministic name ordering.
