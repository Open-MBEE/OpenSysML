# Finding 3 — Wrapped Markdown link to an excluded page is not rewritten (site 404)

**Location:** `scripts/mkdocs_repo_links.py:71-91` (line-by-line `LINK.sub`);
affected link `docs/reference/cli.md:2399-2400`.

**What/why:** `on_page_markdown` processes `markdown.splitlines(keepends=True)` and applies the
single-line `LINK` regex to each line. A link whose label wraps (`[SMT model\nchecking]` targeting `../internals/design/smt-model-checking.md`)
is not matched, so the link to a page excluded by `mkdocs.yml` (`internals/design/**`) is not
rewritten to GitHub. The built site emits `href="../../internals/design/smt-model-checking/"`,
which does not exist in `site/` (404). `mkdocs build --strict` exits 0 because MkDocs only logs
this excluded-target case at INFO. The adjacent one-line `bounded-model-checking.md` link is
rewritten correctly.

**Run:**

```bash
python3 review/repros/docs/verify.py 3
```

**Expected failing output (current tree, exit 1):**

```text
REPRODUCED [3]: finding is present (expected failing/wrong output above)
  observed: docs/reference/cli.md:2399-2400 wraps [SMT model\nchecking](../internals/design/smt-model-checking.md)
  observed: on_page_markdown leaves '(../internals/design/smt-model-checking.md)' unrewritten (built site emits href '../../internals/design/smt-model-checking/', a 404)
  observed: the single-line bounded-model-checking link in the same file IS rewritten to GitHub
```

**Optional full-site evidence:** see `README.md` (builds `site` under `/tmp/docs-site`; grep
`reference/cli/index.html` for `smt-model-checking`).

**Fix direction:** Run substitution over whole non-fenced chunks (or allow newlines in `LINK`
while respecting fences) and add a hook test with a wrapped link.
