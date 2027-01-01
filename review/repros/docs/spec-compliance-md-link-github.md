# Finding 5 — Links to the generated `spec-compliance.md` page 404 on GitHub

**Location:** `.gitignore:82`; examples `README.md:287`, `README.md:322`, `README.md:360`,
`README.md:364`, `README.md:370`, `docs/guide/06-behavior.md:1116`,
`docs/guide/modeling-product-lines.md:595`, `docs/reference/diagnostics.md:19`,
`docs/project/README.md` (Spec compliance link).

**What/why:** `docs/project/spec-compliance.md` is gitignored and generated only when the site
is built (or committed on release branches). `mkdocs.yml` says every docs page stays readable
on GitHub, yet reader-facing pages link directly to the absent `.md` file; on GitHub
(`develop`/PR branches) these links 404. `scripts/check-doc-links.py` whitelists `PAGE`, so the
docs link gate does not flag them.

**Run:**

```bash
python3 review/repros/docs/verify.py 5
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [5]: finding is present (expected failing/wrong output above)
  observed: docs/project/spec-compliance.md is not tracked and does not exist on this branch
  observed: .gitignore:82:/docs/project/spec-compliance.md
  observed: 16 links in README/guide/reference/project README point at that missing file (e.g. README.md:287)
```

**Fix direction:** Link `docs/project/spec-compliance/` (whose `README.md` exists on GitHub and
whose URL serves the generated page on the site), or add a committed pointer stub; align
`scripts/check-doc-links.py`.
