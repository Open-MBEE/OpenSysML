# Documentation and project prose review

Reviewer scope: README/CONTRIBUTING/DEVELOPING/REVIEW/AGENTS/SECURITY/CHANGELOG,
`docs/**`, `mkdocs.yml`, `changes/unreleased`, generated docs/figures, and documentation
consistency with the code, CLI, CI and site build. Language-binding-specific docs checked only
for contradictions with general docs. All work was read-only; reproducers and this report are
the only files added (`review/repros/docs/`, `review/reports/docs.md`).

**Runnable verification:** every confirmed finding has a deterministic check in
`review/repros/docs/verify.py`, with a standalone note per finding and exact run instructions.
Run all checks from the repository root:

```bash
python3 review/repros/docs/verify.py
```

On the current tree all 15 checks emit `REPRODUCED [N]`, the summary is
`Summary: 15 reproduced, 0 clean: [1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15]`, and the
script exits `1` (each check asserts the desired/fixed state). Run one finding with
`python3 review/repros/docs/verify.py N`. Finding 15 is local-tree-only and prints `N/A [15]`
on a clean clone. Index: `review/repros/docs/README.md`.

## Findings

### 1. README client status, capabilities and Maven Central claims are stale — HIGH, confirmed

**Location:** `README.md:342`, `README.md:345-347`, `README.md:463-464`, `README.md:613-614`,
`README.md:668-671`

**What/where/impact:** The public README understates or contradicts the current clients:

- Status table (`README.md:342`) says the public Go API has "the edit API, conversion,
  verification, behaviour execution and Query out of scope". `client/opensysml` implements all
  of those (`client/opensysml/authoring.go:177` `Convert`, `:911` `ApplyEdits`;
  `client/opensysml/verify.go:309`; `client/opensysml/execute.go:169`;
  `client/opensysml/query.go:149`) and its README says "Every RPC the service answers is a
  method here".
- Status table (`README.md:345-347`) describes Rust as a "Blocking v1 client for parse,
  diagnostics, symbols, evaluation and instantiation" and Java as leaving "edit API,
  multi-document parsing, conversion, sweeps and the document RPCs ... out of scope". Both
  contradict `docs/reference/clients.md:56-103` and the clients' own READMEs, which describe
  the whole service surface (`convert`, `migrate`, verification, execution, sweeps, edits,
  queries, documents).
- Clients section (`README.md:613-614`): "The Go, Python and .NET clients cover every RPC ...
  Node, Java and Rust cover a v1 subset — ... parsing, diagnostics, symbol lookup, evaluation
  and instantiation"; that directly contradicts `docs/reference/clients.md:56-60`, which says
  "The Go, Java, Julia and MATLAB clients each reach every RPC ... and so do the Python,
  Node's Connect transport, Rust and .NET clients", and `client/java/README.md:370-373`
  ("Every RPC the service serves is a public method").
- Releases (`README.md:463-464`) says of the Java client "no release is on Central yet";
  `client/java/README.md:14` and `docs/reference/java-api.md:18` say the artifact is on Maven
  Central from 0.10.1 at the core version (current `0.13.0`).
- Node section (`README.md:668-671`) says "Version 1 covers loading, evaluation, symbol lookup
  and instantiation ... functionality version 1 omits" while `docs/clients/node.md` and
  `client/node/README.md` describe the full surface (symbols/members, element properties,
  instance paths, verification, analysis, execution, editing, conversion, migration,
  queries/documents).

**Why it matters:** README is the entry page for choosing a client and packaging; it tells
users whole feature sets are missing when they are implemented and says a published artifact
is unpublished.

**Suggested fix:** Regenerate/update the README status and Clients sections from
`docs/reference/clients.md` and the client READMEs; remove the "no release on Central" clause.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 1` (details and expected
output: `review/repros/docs/readme-clients-stale.md`). **Verification result:** reproduced;
`REPRODUCED [1]` with six observed contradictions, exit 1.

---

### 2. README Python quick example calls the removed `Instance.slots` — MEDIUM, confirmed

**Location:** `README.md:632-642`

**What/where/impact:** The quick example ends with `print(instance.slots["mass"])`. `Instance`
has no `slots` member (`client/python/opensysml/instance.py`); `__getattr__` resolves feature
names and raises `AttributeError` otherwise. The documented API is `instance.mass` /
`instance["mass"]` (`docs/clients/python/instances.md`). A reader copying the primary Python
snippet gets an exception instead of a mass value.

**Evidence:** `PYTHONPATH=client/python python3 -c "from opensysml.instance import Instance; print(hasattr(Instance,'slots'))"` prints `False`.

**Suggested fix:** Use the current API (`model = opensysml.load(...)` then
`built = model.instantiate("Demo::Vehicle")`, `print(built.mass)`).

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 2` (expected output:
`review/repros/docs/readme-python-example-slots.md`). **Verification result:** reproduced;
`REPRODUCED [2]` with `README.md:642` and absent `slots`, exit 1.

---

### 3. Built site has a 404 link because multiline Markdown links bypass the link hook — MEDIUM, confirmed

**Location:** `scripts/mkdocs_repo_links.py:71-91`; affected link `docs/reference/cli.md:2399-2400`

**What/where/impact:** `mkdocs_repo_links.on_page_markdown` iterates
`markdown.splitlines(keepends=True)` and applies `LINK.sub(...)` line by line. A Markdown link
whose label wraps onto the next line is not matched, so a link to a page excluded from the
site (`../internals/design/smt-model-checking.md`, under excluded `internals/design/**`) is
left as a relative site link. A strict MkDocs build (`--strict`) succeeds (it only logs an
INFO line for the excluded target), but the generated `reference/cli/index.html` contains
`href="../../internals/design/smt-model-checking/"` and the directory does not exist in
`site/`. The adjacent single-line link to `bounded-model-checking.md` is correctly rewritten
to GitHub.

**Evidence:** a strict build leaves the relative `../../internals/design/smt-model-checking/`
href in `site/reference/cli/index.html`; the direct hook probe reproduces the unrewritten
`(../internals/design/smt-model-checking.md)` link.

**Suggested fix:** Apply link rewriting to non-fenced chunks (or let `LINK` span newlines while
keeping fence tracking), and add a hook test with a wrapped link to an excluded/out-of-docs file.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 3` (expected output and
optional full-site commands: `review/repros/docs/mkdocs-multiline-link.md`). **Verification
result:** reproduced; `REPRODUCED [3]` leaving the wrapped link unrewritten, exit 1.

---

### 4. Site hooks hard-code `main` while the site is built from `develop` — MEDIUM, confirmed

**Location:** `scripts/mkdocs_repo_links.py:58`, `scripts/mkdocs_landing.py:70`,
`overrides/home.html:1147`; contrast `mkdocs.yml:9` (`edit_uri: edit/develop/docs/`)

**What/where/impact:** Rewritten repository links and the landing template point at
`https://github.com/Open-MBEE/OpenSysML/blob/main/...`, while the published site is built from
`develop` (`.github/workflows/pages.yml` branch `develop`, edit link targets `develop`, and
`CONTRIBUTING.md` says `develop` is default/integration and `main` is release-only). A link
rewritten from a site page to an unpublished record (`docs/project/...`) or a source file that
changed on `develop` after the last tag resolves against the older `main` tree (or 404s if the
file is new since the release). Other docs already use `blob/develop/` links, so the site is
internally inconsistent.

**Evidence:** the built site's index links to `/blob/main/docs/project/pilot-differential.md`
and `/blob/main/examples/runtime-showcase/README.md` while its edit link is
`/edit/develop/docs/README.md`; the hook `_rewrite` probe produces
`.../blob/main/docs/project/pilot-differential.md`.

**Suggested fix:** Derive the branch from one setting (or use `develop`, the integration branch
the site documents) in both hooks and the landing template.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 4` (expected output:
`review/repros/docs/mkdocs-main-branch-links.md`). **Verification result:** reproduced;
`REPRODUCED [4]` with `edit_uri` branch `develop` vs rewritten `/blob/main/`, exit 1.

---

### 5. Links to the generated `spec-compliance.md` page 404 on GitHub — MEDIUM, confirmed

**Location:** `.gitignore:82`; examples `README.md:287`, `README.md:322`, `README.md:360`,
`README.md:364`, `README.md:370`, `docs/guide/06-behavior.md:1116`,
`docs/guide/modeling-product-lines.md:595`, `docs/reference/diagnostics.md:19`,
`docs/project/README.md` (Spec compliance link)

**What/where/impact:** `docs/project/spec-compliance.md` is gitignored and generated only when
the site is built (or committed on a release branch). `mkdocs.yml` says every docs page stays
readable on GitHub, yet 16 links across `README.md`, the guide, the reference, and
`docs/project/README.md` (plus many engineering records under `docs/project/`) point directly
at this absent `.md` file; on GitHub (`develop`/PR branches) those links 404.
`scripts/check-doc-links.py` whitelists `PAGE` so its gate does not catch this.

**Evidence:** `git ls-files docs/project/spec-compliance.md` is empty,
`git check-ignore -v docs/project/spec-compliance.md` gives `.gitignore:82`, and `verify.py 5`
counts 16 reader-facing links in `README.md`, `docs/guide`, `docs/reference` and
`docs/project/README.md`.

**Suggested fix:** Link `docs/project/spec-compliance/` (directory `README.md` exists on GitHub
and the site serves the generated page at that URL) or add a committed pointer page; keep the
link checker's special case aligned.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 5` (expected output:
`review/repros/docs/spec-compliance-md-link-github.md`). **Verification result:** reproduced;
`REPRODUCED [5]` with untracked/missing target and 16 links, exit 1.

---

### 6. Internals docs still say no faithful SysML printer exists — MEDIUM, confirmed

**Location:** `docs/internals/testing.md:73-77`, `docs/internals/architecture.md:761-765`

**What/where/impact:** Both pages state "Round-Trip Serialization — Status: Explicitly deferred
(no faithful SysML printer exists)" and propose future work if a printer is added. The tree
has `internal/syntax/format`, `%save` writes notation, `sysml -convert sysml` writes/reformats
notation, and round-trip gates exist (`tests/corpus/roundtrip_test.go`, `tests/export`). Both
pages are published on the site (`internals/testing` and `internals/architecture` are built,
just absent from nav), so contributors are told a core subsystem does not exist.

**Evidence:** both lines still carry the phrase; `internal/syntax/format` exists and
`docs/guide/07-saving-and-rdf.md` documents `-convert sysml` / `%save`.

**Suggested fix:** Replace the obsolete section with the actual writer/formatter and the
round-trip gates, or remove the duplicate stale section.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 6` (expected output:
`review/repros/docs/internals-printer-claim.md`). **Verification result:** reproduced;
`REPRODUCED [6]` with both stale lines and formatter evidence, exit 1.

---

### 7. Stale version pins in install snippets — MEDIUM, confirmed

**Location:** `docs/clients.md:52`, `docs/clients/rust.md:13`, `docs/reference/rust-api.md:12`,
`docs/guide/09-clients.md:85`, `README.md:473`

**What/where/impact:** Four Rust snippets tell users `opensysml = "0.9"` while the current
release is `v0.13.0` (`client/python/opensysml/_version.py`); for 0.x SemVer `"0.9"` installs
only 0.9.x, not the current client. `README.md:473` tells Go users `go get ...@v0.3.0`,
likewise an old tag.

**Evidence:** `_version.py` says `0.13.0`; the four docs lines say `"0.9"`; README line 473
names `@v0.3.0`.

**Suggested fix:** Update to the current version or use `cargo add opensysml` / `@latest` forms.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 7` (expected output:
`review/repros/docs/stale-version-pins.md`). **Verification result:** reproduced;
`REPRODUCED [7]` listing the four Rust pins and the Go pin, exit 1.

---

### 8. `service-transports.md` RPC count and capability table are stale — MEDIUM, confirmed

**Location:** `docs/reference/service-transports.md:23`, `docs/reference/service-transports.md:52-54`

**What/where/impact:** The page says the service exposes "the same twenty-five RPCs of
`api/proto/sysml.proto`", but the proto defines 33 `rpc` declarations. Its capability table
also omits three capabilities defined and served by `internal/frontend/grpc`:
`instance_paths`, `query_result_view`, and `symbol_member_direction` (all documented on other
reference pages). A client author following this reference misreads the contract and the
RPC count. (`client/rust/README.md:46` repeats the stale "All 25 service RPCs" count.)

**Evidence:** `grep -c '^  rpc ' api/proto/sysml.proto` is 33; the doc says "twenty-five";
`verify.py 8` finds the three capabilities absent from the table.

**Suggested fix:** Regenerate/update the count from the proto and add the missing capability
names to the appropriate rows; update the Rust README count.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 8` (expected output:
`review/repros/docs/service-transports-rpc-capabilities.md`). **Verification result:**
reproduced; `REPRODUCED [8]` with 33 vs 25 and the three missing capabilities, exit 1.

---

### 9. `architecture.md` duplicates a stale Development Status table — LOW, confirmed

**Location:** `docs/internals/architecture.md:702-727` (compare `README.md:317-350`)

**What/where/impact:** The architecture page's status table says `Expression evaluator & instance
model (Tiers 1-3) ✅ Complete` (README: `✅ Supported subset` with restrictions), says the LSP
server is `✅ Complete` (README notes semantic token deltas are not implemented), and omits the
gRPC service, MCP server, native document generation, constraint solving, migration, view
rendering and all clients present in the README table. The page also duplicates the
test-contract sections (which have their own stale printer claim, finding 6). Readers get
contradictory status depending on which page they open.

**Suggested fix:** Keep one status table (README or the compliance map) and link to it, or
regenerate the architecture table from the same source.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 9` (expected output:
`review/repros/docs/architecture-status-stale.md`). **Verification result:** reproduced;
`REPRODUCED [9]` with three status contradictions, exit 1.

---

### 10. `%budget` reference says five bounds; the REPL shows eight — LOW, confirmed

**Location:** `docs/reference/repl-commands.md:63`

**What/where/impact:** The reference row says "Show the five bounds one run may spend"; running
`%budget` prints eight bounds (`evaluation steps`, `action steps`, `state events`, `do action
steps`, `collection elements`, `nested calc depth`, `sweep runs`, `integer bits`). The count
drifted when budgets were added, so the reference understates what is enforced.

**Evidence:** `go run ./cmd/sysml` with `%budget` prints the eight rows listed above.

**Suggested fix:** Say "eight bounds" (or "the bounds") and keep the row synced with
`runtime.Budgets`.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 10` (expected output with
the eight printed rows: `review/repros/docs/repl-budget-count.md`). **Verification result:**
reproduced; `REPRODUCED [10]` comparing the doc sentence with eight live rows, exit 1.

---

### 11. `environment.md` says three `OPENSYSML_SMT*` variables; four are listed — LOW, confirmed

**Location:** `docs/reference/environment.md:21-24`, `docs/reference/environment.md:59`

**What/where/impact:** Prose says "The three `OPENSYSML_SMT*` variables belong to the
experimental solving extension (`%check`/`%explain`) and the `smt` model checker", while the
table immediately above lists four (`OPENSYSML_SMT`, `OPENSYSML_SMT_TIMEOUT`,
`OPENSYSML_SMT_CORE_BUDGET`, `OPENSYSML_SMT_MAX_CONFIGURATIONS`), and the table row also names
`%solve`, `%configure` and `%optimize`. A stale count and command list in the environment
reference.

**Suggested fix:** Say four and mention the full command set or defer to the table.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 11` (expected output:
`review/repros/docs/env-smt-count.md`). **Verification result:** reproduced; `REPRODUCED [11]`
with the four listed variables, exit 1.

---

### 12. `docs/reference/README.md` says seven ways to reach the engine; there are eight — LOW, confirmed

**Location:** `docs/reference/README.md:21` vs `docs/reference/clients.md:3-4`

**What/where/impact:** The reference index calls `clients.md` "the seven ways to reach the
engine from a program"; `clients.md` (and `docs/guide/09-clients.md`, `README.md:598`)
consistently count eight surfaces: the in-process Go API plus seven `sysml-grpc` clients.
Readers following the reference index are given the wrong number.

**Suggested fix:** "the eight ways (the Go API and seven clients)".

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 12` (expected output:
`review/repros/docs/reference-seven-vs-eight.md`). **Verification result:** reproduced;
`REPRODUCED [12]` quoting both sentences, exit 1.

---

### 13. `docs/project/roadmap.md` is still the v0.11.0 snapshot — LOW, confirmed staleness (may be intended historical record)

**Location:** `docs/project/roadmap.md:3-33`

**What/where/impact:** The roadmap still says baseline `v0.11.0`, develop head `76c98694c`
(2026-10-24), and that `changes/unreleased/` holds "the forty pull requests merged after
`v0.11.0` alone". Current release is `v0.13.0` (2026-11-24) and there are 178 unreleased
fragments; the page has no v0.12/0.13 updates and is not marked as a frozen snapshot while
`docs/project/README.md` presents it as "the known gaps, in the order they should be picked
up". Open items may have landed since.

**Suggested fix:** Either mark it explicitly as a dated v0.11.0 record and point to a current
gap source, or refresh it.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 13` (expected output:
`review/repros/docs/roadmap-stale.md`). **Verification result:** reproduced; `REPRODUCED [13]`
with baseline v0.11.0 vs current 0.13.0 and 178 fragments, exit 1.

---

### 14. Visible contact placeholder in README — LOW, confirmed

**Location:** `README.md:724-725`

**What/where/impact:** The README ends with `## Contact` and the literal placeholder
`[Contact information to be added]`, leaving an unfinished-looking public entry page.

**Suggested fix:** Fill in real contact guidance or remove the section.

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 14` (expected output:
`review/repros/docs/minor-readme-placeholder.md`). **Verification result:** reproduced;
`REPRODUCED [14]` quoting line 725, exit 1.

---

### 15. Stray untracked root prose files — INFO, confirmed (local working tree only)

**Location:** `ROADMAP.md`, `GO_REVIEW_FINDINGS.md`, `GO_REVIEW_FINDINGS.backup.md`,
`UPSTREAM_ASK_STATUS.md` (untracked in `git status --short`)

**What/where/impact:** These are untracked, unignored root files present in this working tree.
`ROADMAP.md` is a "PLAIN" project roadmap referencing nonexistent `third_party/OpenSysML` and
`library/docs/...` paths; `UPSTREAM_ASK_STATUS.md` predates the v0.13.0 tag and still says no
v0.13.0 tag exists; `GO_REVIEW_FINDINGS.md` is a dated review snapshot. They are not linked
from the repository docs and could be confused with tracked `docs/project/roadmap.md`. This is
a local-tree cleanup item, not a tracked upstream defect; on a clean clone the files are
absent.

**Suggested fix:** Remove/move them out of the tree or gitignore them if local working notes.
(Left untouched by this read-only review.)

**Reproduction / Evidence:** `python3 review/repros/docs/verify.py 15` (expected output and
local-only caveat: `review/repros/docs/untracked-root-docs.md`). **Verification result:**
reproduced in this working tree (`REPRODUCED [15]`, four untracked files); a clean clone
prints `N/A [15]`, so there is no upstream action unless these files are meant to be added.

## Coverage summary

Reviewed: root prose (`README.md`, `CONTRIBUTING.md`, `DEVELOPING.md`, `REVIEW.md`,
`AGENTS.md`, `SECURITY.md`, `CHANGELOG.md` structure/fragments), `docs/guide/**`,
`docs/reference/**`, `docs/manual/**`, `docs/clients/**`, `docs/internals/**`,
`docs/project/**`, `mkdocs.yml` and `scripts/mkdocs_*.py`, `docs-requirements.txt`, changelog
fragments, release/site pages (`docs/downloads.md`, `docs/community.md`, `docs/cli.md`).
Checked docs against the Go tree (proto, grpc capabilities, CLI usage/binary, REPL meta
commands, Python client, client READMEs) and against the built MkDocs site.

## Commands run

```bash
python3 review/repros/docs/verify.py         # 15 reproduced, 0 clean; exit 1 (expected on current tree)
python3 scripts/check-doc-links.py          # 0 broken tracked-Markdown links
python3 scripts/check-doc-ids.py            # no internal labels in checked reader docs
python3 scripts/check-doc-figures.py        # ok
python3 scripts/changelog.py check          # ok
python3 scripts/spec_compliance.py check    # 59 sources well-formed
go run -C tools ./cmd/doc-counts -check     # already current
go test -count=1 -run TestDocumentationStates ./tests/hygiene -v   # PASS
go test -count=1 -run TestCatalogueIsCurrent ./internal/check/codes # PASS (ran earlier)
/tmp/opencode/docs-venv/bin/python -m mkdocs build --strict --site-dir /tmp/opencode/site
# built 123 HTML pages, exit 0; checked every local href/src in the built site
go build -o /tmp/opencode/sysml ./cmd/sysml  # used for `-help` and REPL `%help`/`%budget` probes
printf '%%budget\n%%quit\n' | /tmp/opencode/sysml
```

The docs venv and site output were temporary under `/tmp/opencode/` and were removed after
verification; no tracked repository files were altered.

## Positive observations

- The checked-in documentation gates are clean: link checker (including anchors), internal-label
  hygiene, oracle-figure disclaimer check, changelog fragment validation, spec-compliance source
  validation, doc-counts and the documentation library-count/Go-floor tests all pass.
- The pinned MkDocs toolchain builds the site with `--strict` (123 pages), including generated
  spec-compliance, security.txt, census/suite figures and the py/griffe API docs.
- `docs/reference/cli.md`, `docs/reference/repl-commands.md`, `docs/reference/environment.md`,
  `docs/reference/diagnostics.md` and `docs/reference/client-parity.md` are generally detailed
  and closely match the implementation; the diagnostics catalogue and client capability
  checklist have drift tests, and the CLI/REPL reference is broad and current on flags and
  commands (only the small counts noted above drifted).
- `docs/project/spec-compliance/` source split and its generated-site workflow are coherent, and
  the generated figures/blocks in `README.md` were current at review time.
- The documentation site's security-policy embedding and security.txt generation work as
  documented (`docs/guide/security.md` embeds `SECURITY.md` without duplication in source).
