# Finding 10 — `%budget` reference says five bounds; the REPL shows eight

**Location:** `docs/reference/repl-commands.md:63`.

**What/why:** The reference row says "Show the five bounds one run may spend". Running `%budget`
prints eight bounds: evaluation steps, action steps, state events, do action steps, collection
elements, nested calc depth, sweep runs, integer bits. The count drifted when budgets were
added.

**Run:**

```bash
python3 review/repros/docs/verify.py 10
```

**Expected failing output (current tree, exit 1; also runs `go run ./cmd/sysml` with `%budget`):**

```text
REPRODUCED [10]: finding is present (expected failing/wrong output above)
  observed: docs/reference/repl-commands.md:63 says 'Show the five bounds'; %budget prints 8 bounds:
  observed: evaluation steps     10000000   OPENSYSML_MAX_STEPS
  observed: action steps         1000000    OPENSYSML_MAX_ACTION_STEPS
  observed: state events         1000000    OPENSYSML_MAX_EVENTS
  observed: do action steps      5000000    OPENSYSML_MAX_DO_STEPS
  observed: collection elements  1000000    OPENSYSML_MAX_ELEMENTS
  observed: nested calc depth    10000      OPENSYSML_MAX_CALC_DEPTH
  observed: sweep runs           1000       OPENSYSML_MAX_SWEEP_RUNS
  observed: integer bits         1048576    OPENSYSML_MAX_INTEGER_BITS
```

**Fix direction:** Say "eight bounds" (or "the bounds") and keep it synced with
`runtime.Budgets`.
