# Finding 15 (Info, local-tree-only) — Stray untracked root prose files

**Location:** `ROADMAP.md`, `GO_REVIEW_FINDINGS.md`, `GO_REVIEW_FINDINGS.backup.md`,
`UPSTREAM_ASK_STATUS.md` in this working tree.

**What/why:** These are untracked, unignored root files present in this checkout. `ROADMAP.md`
is a "PLAIN" project roadmap referring to nonexistent `third_party/OpenSysML` and
`library/docs/...` paths; `UPSTREAM_ASK_STATUS.md` predates v0.13.0 and still says no v0.13.0
tag exists; `GO_REVIEW_FINDINGS.md` is a dated review snapshot. They are not linked from the
repository docs and can be confused with tracked `docs/project/roadmap.md`.

This is not an upstream fix: it is local working-tree hygiene. On a clean upstream clone the
files are absent and the check prints `N/A [15]`.

**Run:**

```bash
python3 review/repros/docs/verify.py 15
```

**Expected failing output in this checkout (exit 1 when run with the others):**

```text
REPRODUCED [15]: finding is present (expected failing/wrong output above)
  observed: GO_REVIEW_FINDINGS.backup.md is untracked and unignored
  observed: GO_REVIEW_FINDINGS.md is untracked and unignored
  observed: ROADMAP.md is untracked and unignored
  observed: UPSTREAM_ASK_STATUS.md is untracked and unignored
  observed: ROADMAP.md refers to third_party/OpenSysML and library/docs paths absent from this repository
```

**Fix direction:** Remove/move them out of the tree or gitignore them if local notes. Left
untouched by this read-only review.
