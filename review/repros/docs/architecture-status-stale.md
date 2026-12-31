# Finding 9 — `architecture.md` duplicates a stale Development Status table

**Location:** `docs/internals/architecture.md:702-727` (compare `README.md:317-350`).

**What/why:** The architecture page's status table is an older duplicate of README's:
`Expression evaluator & instance model (Tiers 1-3) ✅ Complete` vs README's `✅ Supported
subset`; `LSP server implementation ✅ Complete` vs README's note that semantic token deltas
are not implemented; and it omits the gRPC service, MCP server, document generation, migration,
view rendering and all clients listed in README. Readers get contradictory status depending on
which page they open.

**Run:**

```bash
python3 review/repros/docs/verify.py 9
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [9]: finding is present (expected failing/wrong output above)
  observed: docs/internals/architecture.md:709 says evaluator/instance model is ✅ Complete; README.md:325 says ✅ Supported subset with restrictions
  observed: docs/internals/architecture.md:716 says LSP server ✅ Complete; README.md:340 notes semantic token deltas are not implemented
  observed: architecture.md Development Status table omits gRPC, MCP, document generation, migration, view rendering and clients present in README.md:317-350
```

**Fix direction:** Keep one status source (README or the compliance map) and link to it, or
update the table to mirror README.
