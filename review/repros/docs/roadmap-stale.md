# Finding 13 — `docs/project/roadmap.md` is still the v0.11.0 snapshot

**Location:** `docs/project/roadmap.md:3-33` (baseline `v0.11.0`, develop head `76c98694c`,
2026-10-24; "changes/unreleased ... holds the fragments of the forty pull requests merged
after v0.11.0 alone").

**What/why:** The current release is `v0.13.0` (2026-11-24) and `changes/unreleased/` has 178
fragments; the roadmap mentions no v0.12 or v0.13 update and is not marked as a historical
snapshot, while `docs/project/README.md` presents it as "the known gaps, in the order they
should be picked up". Items listed as open may have landed since.

**Run:**

```bash
python3 review/repros/docs/verify.py 13
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [13]: finding is present (expected failing/wrong output above)
  observed: docs/project/roadmap.md states Baseline v0.11.0 (develop head 76c98694c, 2026-10-24) and mentions no v0.12/v0.13 update
  observed: current version is 0.13.0 (CHANGELOG.md latest 0.13.0), changes/unreleased has 178 fragments
```

**Fix direction:** Mark it clearly as a dated v0.11.0 record and point to a current gap source,
or refresh it against the current release.
