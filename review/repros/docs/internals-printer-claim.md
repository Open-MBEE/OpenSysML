# Finding 6 — Internals docs claim no faithful SysML printer exists

**Location:** `docs/internals/testing.md:75`, `docs/internals/architecture.md:763`.

**What/why:** Both pages still state "Round-Trip Serialization — Status: Explicitly deferred
(no faithful SysML printer exists)" and propose future work if a printer is added. The tree
has `internal/syntax/format`, `%save` writes notation, `sysml -convert sysml` writes/reformats
notation, and round-trip gates exist (`tests/corpus/roundtrip_test.go`, `tests/export`). Both
pages are published on the site (just not in the nav).

**Run:**

```bash
python3 review/repros/docs/verify.py 6
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [6]: finding is present (expected failing/wrong output above)
  observed: docs/internals/testing.md:75: **Status:** Explicitly deferred (no faithful SysML printer exists)
  observed: docs/internals/architecture.md:763: - **Status:** Explicitly deferred (no faithful SysML printer exists)
  observed: internal/syntax/format exists and docs/guide/07-saving-and-rdf.md documents -convert sysml / %save notation writing
```

**Fix direction:** Replace the obsolete section with the actual formatter/writer and round-trip
gates, or remove the stale duplicate.
