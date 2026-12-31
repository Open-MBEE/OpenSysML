# Finding 4 — Site hooks hard-code `main` while the site builds from `develop`

**Location:** `scripts/mkdocs_repo_links.py:58`, `scripts/mkdocs_landing.py:70`,
`overrides/home.html:1147`; contrast `mkdocs.yml:9` (`edit_uri: edit/develop/docs/`) and
`.github/workflows/pages.yml` (builds `develop`).

**What/why:** Rewritten repository links and landing-page links point at
`github.com/Open-MBEE/OpenSysML/blob/main/...`, while the published site documents `develop`
and CONTRIBUTING says `develop` is the default/integration branch and `main` is release-only.
Links from site pages to unpublished engineering records or sources that changed since the
last tag resolve to the older `main` tree, or 404 for files new since the release. Other docs
already link `blob/develop/`, so the site is inconsistent.

**Run:**

```bash
python3 review/repros/docs/verify.py 4
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [4]: finding is present (expected failing/wrong output above)
  observed: mkdocs.yml edit_uri targets branch 'develop', but rewritten link is: https://github.com/Open-MBEE/OpenSysML/blob/main/docs/project/pilot-differential.md
  observed: scripts/mkdocs_landing.py and overrides/home.html hard-code /blob/main/
  observed: site pages built from develop link unpublished records/sources to the release branch main
```

**Optional full-site evidence:** see `README.md` (`grep -o ...blob/main/... site/index.html`).

**Fix direction:** Derive the branch from one configuration (or use `develop`) in both hooks
and the landing template.
