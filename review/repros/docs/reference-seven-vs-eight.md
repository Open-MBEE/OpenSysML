# Finding 12 — Reference index says seven ways to reach the engine; there are eight

**Location:** `docs/reference/README.md:21` vs `docs/reference/clients.md:3-4` (also
`docs/guide/09-clients.md:3-4`, `README.md:598`).

**What/why:** The reference index calls `clients.md` "the seven ways to reach the engine from a
program"; `clients.md` and the guide consistently count eight surfaces (the in-process Go API
plus seven `sysml-grpc` clients). Readers following the reference index are given the wrong
number.

**Run:**

```bash
python3 review/repros/docs/verify.py 12
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [12]: finding is present (expected failing/wrong output above)
  observed: docs/reference/README.md:21: 'the seven ways to reach the engine from a program'
  observed: docs/reference/clients.md:3: 'OpenSysML can be reached from a program in eight ways'
```

**Fix direction:** "the eight ways (the Go API and seven clients)".
