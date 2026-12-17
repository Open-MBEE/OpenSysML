# Finding 11 — `environment.md` says three `OPENSYSML_SMT*` variables; four are listed

**Location:** `docs/reference/environment.md:21-24`, `docs/reference/environment.md:59`.

**What/why:** The prose says "The three `OPENSYSML_SMT*` variables belong to the experimental
solving extension (`%check`/`%explain`) and the `smt` model checker", while the table directly
above lists four SMT variables and also names `%solve`, `%configure` and `%optimize` in its
rows. A stale count/command list in the environment reference.

**Run:**

```bash
python3 review/repros/docs/verify.py 11
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [11]: finding is present (expected failing/wrong output above)
  observed: docs/reference/environment.md:59 says 'The three OPENSYSML_SMT* variables'; the table lists 4:
  observed: `OPENSYSML_SMT`
  observed: `OPENSYSML_SMT_TIMEOUT`
  observed: `OPENSYSML_SMT_CORE_BUDGET`
  observed: `OPENSYSML_SMT_MAX_CONFIGURATIONS`
```

**Fix direction:** Say four and mention the full command set or defer to the table.
