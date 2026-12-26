# Finding 14 — Visible contact placeholder in README

**Location:** `README.md:724-725`.

**What/why:** The public README ends with `## Contact` and the literal placeholder
`[Contact information to be added]`, which looks unfinished to visitors and package users.

**Run:**

```bash
python3 review/repros/docs/verify.py 14
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [14]: finding is present (expected failing/wrong output above)
  observed: README.md:725: ## Contact followed by [Contact information to be added]
```

**Fix direction:** Replace with real contact guidance (e.g. the community/discussion links) or
remove the section.
