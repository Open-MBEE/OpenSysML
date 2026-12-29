# Review report: documentation / rendering subsystem (`internal/doc/**`)

Scope reviewed: `internal/doc/docir`, `docpdf`, `docrender`, `docset`, `queryexec`, `querytranslate`, their tests/goldens, `tools/census/doccounts`, `scripts/mkdocs_suite_figures.py`, `scripts/check-doc-figures.py`, and the documentation PDF/HTML wiring (`cmd/sysml/render_document.go`, `render_pdf.go`, `scripts/download-doc-pdf-toolchain.sh`).

All reproducers are in `review/repros/doc/` (run from the repo root with `go run ./review/repros/doc`; see its `README.md`). The command runs checks 1–9 in order, prints `CONFIRMED` for each reproduced defect, and exits 1 while the defects remain. No tracked files were modified and temporary probe tests used during confirmation were removed.

Reproduction index: finding 1 → check 1; finding 2 → check 3; finding 3 → check 2; finding 4 → check 7; finding 5 → check 9; finding 6 → check 4; finding 7 → check 6; finding 8 → check 5; finding 9 → check 8. Every finding below states its expected wrong output and verification result.

## Findings

### High — Markdown backend does not escape leading `~~~` (tilde code fence), swallowing the rest of the document
- **Severity:** High
- **Confidence:** confirmed
- **Location:** `internal/doc/docrender/markdown.go:742` (`inlineEscaper`), `internal/doc/docrender/markdown.go:776` (`blockStart`), used by `renderContent`/`blockText`/`renderDefinitions` at lines 215, 578, 556.
- **Description:** `inlineEscaper` escapes backticks, `*`, `_`, `[`, `]`, `<`, `&`, `|`, `#`, `$`, but not `~`, and `blockStart` handles only `>`, `-`, `+` and ordered-list markers. CommonMark opens a fenced code block on a line of three or more tildes (`~~~`), so a paragraph whose text starts with `~~~` (a valid `Span`/`Markup` prose value) is emitted raw as a fence and consumes every following paragraph/section into a code block. GFM strikethrough (`~~x~~`) is also unescaped. This violates the escaping contract that content cannot corrupt the Markdown structure.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` from the repository root and inspect check 1:
  - observed output: Markdown `"# T\n\n~~~\n\nAfter paragraph.\n"`; goldmark converts it to `<h1>T</h1><pre><code>\nAfter paragraph.\n</code></pre>`; the second paragraph is no longer a paragraph. `pandoc -f commonmark -t html` produces the same `<pre><code>`.
  - expected while defective: check prints `[CONFIRMED] Markdown.escaper leaves leading ~~~ unescaped…` (and command eventually exits 1).
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED`.
- **Suggested fix:** add `"~", "\\~"` to `inlineEscaper` (which also covers table cells, captions, titles and definitions), or explicitly escape a leading `~` fence in `blockStart` in addition to inline escaping; add a regression case to `TestMarkdownEscaping` for `~~~`/`~~~lang` and `~~strike~~`.

### High — Exact Rational equality is evaluated in `float64`, making distinct Rationals compare equal
- **Severity:** High
- **Confidence:** confirmed
- **Location:** `internal/doc/queryexec/navigate.go:435` (`valuesEqual`, lines 451–457); also used by `distinctValues`/`applySetFunction` (`navigate.go`), `evaluateDiffer`/`keyBucketOf` (`differ.go:33`, `differ.go:56`), and computed `==`/`!=`.
- **Description:** `valuesEqual` handles two `ValueInteger`s exactly but for any other pair of arithmetic kinds (including `ValueRational` vs `ValueRational`) compares `realOperand(left) == realOperand(right)`, i.e. `float64`. `compareValue`/`compareNumeric` elsewhere uses `semantics.CompareRat` for exact values, so `WhereFeature` comparisons and computed-column `==` disagree. Two distinct exact Rationals within one float64 ULP compare equal; this silently merges rows in `Differ` keys (and can report a spurious duplicate-key model error), collapses them in `distinct`/`including`/`excluding`, and makes `==` return the wrong Boolean.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 3: the computed column `(1 / 3) == (1000000000000000001 / 3000000000000000000)` returns `true`, while `semantics.ParseRationalText` + `semantics.CompareRat` report the two exact Rationals differ.
  - expected while defective: check prints `[CONFIRMED] queryexec.valuesEqual compares distinct exact Rationals by float64: ... returned true (exact comparator says different)`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED`. (A direct temporary probe also showed `valuesEqual(RationalOf(0.1), RationalOf(0.1000...0555...)) == true` with `CompareRat != 0`; that probe was removed.)
- **Suggested fix:** compare exact-values exactly: if both operands are exact (`exactKind`, i.e. Integer/Rational), use `semantics.CompareRat(exactOperand(left), exactOperand(right)) == 0`; only use float comparison when one side is a `ValueReal`. Also make `keyBucketOf` distinguish rational buckets (e.g. exact key or rational numerator/denominator) so equal-by-exact values share a bucket and unequal rationals do not rely on float hashing.

### Medium — Drawn diagrams drop `view.Rendering.Notices` in HTML/Markdown/AsciiDoc (and the PDF pipeline)
- **Severity:** Medium
- **Confidence:** confirmed (HTML/Markdown; AsciiDoc/PDF by the same code path, inspected)
- **Location:** `internal/doc/docrender/html.go:1155` (`writeFigure` emits `fallback` and `ExpansionFoldNotice` at 1196–1200 but never `rendering.Notices`); `internal/doc/docrender/markdown.go:300` (`diagramFigure` writes notices only because they are comments inside the fenced source; when `DiagramSVG` replaces the fence they disappear); `internal/doc/docrender/asciidoc.go:330` (`diagramFigure` likewise); PDF `docpdf.Render` supplies `DiagramImages` and the Lua filter swaps the fence for an image (`docpdf/pandoc.go`), also losing source comments.
- **Description:** `view` renderers encode notices as comments inside the diagram source (`// not represented: ...`, `%% not represented: ...`). The HTML backend preserves `Rendering.Notices` only for tabular views (`writeRenderingTable`, html.go:1249) and writes source comments in `<pre>` when the source is shown; as soon as a pre-drawn SVG/image replaces the source (the normal HTML/Markdown path when Graphviz/mermaid-cli is installed, and all `-doc-form pdf` renders), the notices vanish. Users are not told that nodes were left undrawn, pictures refused, or notes omitted.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 2, which uses `placed_report.sysml` (one unplaced node): baseline HTML with `DiagramForm:"dot"` contains `not represented: 1 node(s) without a position`; HTML with the same document plus `DiagramSVG: []string{"<svg ...></svg>"}` contains no `not represented`. Markdown behaves the same when `DiagramSVG` is supplied.
  - expected while defective: check prints `[CONFIRMED] docrender.HTML (and Markdown/AsciiDoc) drops view.Rendering.Notices when DiagramSVG/DiagramImages is supplied`.
  - **Verification:** reproduced for HTML and Markdown by check 2 on 2026-12-16; `CONFIRMED`. AsciiDoc and the PDF image-swap path were verified by code inspection of the identical source/figure code paths (`asciidoc.go:330`, `docpdf/pandoc.go`), not by a separate runtime probe.
- **Suggested fix:** render `rendering.Notices` as notices independent of source/drawing (e.g. HTML `<p class="sysml-diagram-notice">` or sanitized HTML comments, Markdown/AsciiDoc comments or notice paragraphs/ahead of figure, and in the PDF path add them to the figure/captions or print/notice output), and test both source and drawn variants.

### Medium — `docpdf` buffers external tool stderr without bound and puts an unbounded line into `Error.Detail`
- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/doc/docpdf/converter.go:224` (`toolRun.run` `var stderr strings.Builder` / `cmd.Stderr = &stderr`), `internal/doc/docpdf/converter.go:250` (`tail` keeps last 8 lines but no byte limit); `plantumlRasterizer.draw` also captures stdout into an unbounded `bytes.Buffer` (`internal/doc/docpdf/plantuml.go:39`).
- **Description:** A misbehaving or malicious converter/diagram tool can emit arbitrarily many bytes on stderr; `strings.Builder` grows to hold all of it. On failure `tail` only truncates by line count, so a tool emitting one very long line (or a single 2 MB line, as probed) puts the entire line into `Error.Detail` and into the command's/log's error output. This violates the project's rule to bound everything originating outside the process. The stdout capture of PlantUML has no byte bound either.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 7, which creates a fake `OPENSYSML_WEASYPRINT` script emitting one ~2 MB stderr line and exiting 1: `docpdf.Render` returns `*docpdf.Error` with `len(Detail) == 2,096,128` bytes.
  - expected while defective: check prints `[CONFIRMED] docpdf toolRun buffers unbounded stderr and keeps its single line in Error.Detail (2096128 bytes)…`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED`. A temporary probe (removed) also confirmed 4,194,303 bytes of stderr are fully buffered before `tail`.
- **Suggested fix:** cap stderr (and PlantUML stdout) with an `io.Writer` that retains only the first/last bounded bytes (e.g. a ring buffer or bounded capture sized to the detail limit), and cap `tail` output to a byte limit (e.g. 8 KiB) with a marker; add negative tests with a fake tool emitting oversized stderr/stdout.

### Medium — External converter cancellation/timeout handling does not bound descendants or propagate caller cancellation
- **Severity:** Medium
- **Confidence:** confirmed (API/context ignores caller cancellation and the no-`WaitDelay` pipe pattern is reproduced) / suspected for a specific real-tool orphan beyond the 5-minute timeout (not waited out)
- **Location:** `internal/doc/docpdf/docpdf.go:155` (`Render` has no `context.Context`), `internal/doc/docpdf/converter.go:224-247` (`toolRun.run` uses `context.WithTimeout(context.Background(), toolTimeout)`, `exec.CommandContext` without `cmd.WaitDelay` or process-group kill), `internal/doc/docpdf/converter.go:182` (`runTool` wrapper).
- **Description:** `toolRun.run` always creates its timeout from `context.Background()`; there is no way for a caller (service request, CLI signal, document set evaluation) to cancel a running converter. On timeout, `CommandContext` kills only the direct child. Common path: `mmdc` launches Puppeteer/Chrome, and `pandoc` may spawn a PDF engine; children can outlive mmdc/pandoc, keeping inherited stderr/stdout pipes open while `cmd.Run` waits on its copy goroutines because `cmd.WaitDelay` is unset. Even when only the timeout fires, the render worker can block beyond the 5-minute deadline and leave orphan browser/java processes.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 9. It (a) reflects `docpdf.Render`'s signature (`func(*docir.Document, string, docpdf.Options) ([]uint8, error)`) showing no `context.Context` parameter, and (b) runs the identical `exec.CommandContext` + `strings.Builder` stderr pattern with a 100 ms timeout, where the shell spawns `sleep 1 & wait` and the grandchild inherits stderr. Observed: elapsed `~1.005s` after the 100 ms timeout, because `Run` waits for the pipe copy goroutine until the grandchild closes stderr.
  - expected while defective: check prints `[CONFIRMED] docpdf.Render signature is … (has context.Context param=false), so callers cannot cancel; the toolRun CommandContext pattern with a grandchild holding stderr took ~1s to return after a 100ms timeout (WaitDelay/process-group kill absent)`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED` for the missing caller context and the exact `CommandContext` pipe-hold hang pattern. The specific 5-minute real-tool timeout/orphan scenario was not run to completion; that residual occurrence remains suspected by code inspection (same missing `WaitDelay`/process-group handling).
- **Suggested fix:** add a context parameter through `docpdf.Render`/`Converter.Convert`/`toolRun` (with `context.Background()` only at the CLI boundary), derive the timeout from it, set `cmd.WaitDelay` (and/or kill the process group with `Setpgid` and `kill(-pgid, SIGKILL)` on Unix), and close/reap descendants; add a fake-tool test that spawns a background child and asserts `Run` returns promptly on cancellation.

### Medium — `docset.FaultOf` classifies document-authoring `docir.Error`s as `FaultInternal`
- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/doc/docset/docset.go:244-291` (default branch at 288–290), compared with comment at 242–243 and `internal/doc/docir/errors.go:11-29`.
- **Description:** `FaultOf` documents that only a wrong binding/form/non-document is the caller's, budgets are budget faults, missing library/context is internal, and “the rest [is] the model's.” It handles `docplan.Error` and `queryexec.Error` kinds, but has no `docir.Error` case: an unwrapped `docir.Error` (or a `docir.Error` not wrapping a query execution error) falls through to `default: FaultInternal`. Authoring errors such as `ErrorBlankMath`, `ErrorInvalidRunStyle`, `ErrorInvalidRunTarget`, `ErrorUnknownRunColumn`, `ErrorUnknownGroup`, `ErrorUnknownDefinitionColumn`, `ErrorMissingImageLocation`, `ErrorValueEvaluation`, `ErrorEmptyValue` are caused by the model's document definition and should be `FaultModel` (transports map that to FailedPrecondition/invalid argument rather than `INTERNAL`/500). Only `ErrorInvalidContext`/`ErrorInvalidPlan` (and arguably missing rendering) are pipeline-internal.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 4: `docset.FaultOf(&docir.Error{Kind: docir.ErrorBlankMath}) == docset.FaultInternal` (0).
  - expected while defective: check prints `[CONFIRMED] docset.FaultOf(&docir.Error{Kind: ErrorBlankMath}) = FaultInternal (0); an authoring fault is reported as a server-internal error`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED`. The existing `docset/render_test.go:54` only tests `docir.ErrorInvalidContext -> FaultInternal`, so the classification gap is not covered.
- **Suggested fix:** add an `errors.As(err, &docirErr)` branch before the default, returning `FaultModel` for the model/authoring kinds and `FaultInternal` only for `ErrorInvalidContext`/`ErrorInvalidPlan`; add table cases for `ErrorBlankMath`, `ErrorInvalidRunStyle`, `ErrorMissingImageLocation`, etc.

### Medium — OSLC/structured query translator does not refuse non-numeric operands for equality on numeric properties
- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/doc/querytranslate/translate.go:332-371` (`validateComparison`, `case Equal, NotEqual, In` validates `kindBoolean` only, not `kindNumber`), while ordering operators at 354–365 do validate `numeric(c.Values[0])`.
- **Description:** `Translate`'s contract is to refuse before any element is read “what no model could evaluate: … a value it cannot compare.” For a property whose table kind is `kindNumber` (e.g. `multiplicityUpper`), the ordered operators reject non-numeric values, and booleans validate `true`/`false`, but `=`, `!=`, and `in` accept any quoted string such as `"many"`. `WHERE sysx:multiplicityUpper="many"` therefore translates successfully; if the source row set is empty (or all rows lack the property/tolerate), execution succeeds and returns no rows instead of a typed refusal; with rows it fails later at runtime with `invalid-argument`. The same asymmetry exists for structured API queries via `Translate`.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 6: `Translate(Query{Where: Comparison{Property:"multiplicityUpper", Operator: Equal, Values: []string{"many"}}}, Context{}, "Test")` returns `err == nil`.
  - expected while defective: check prints `[CONFIRMED] querytranslate.Translate accepts = "many" on numeric property multiplicityUpper (no ErrUnparsableValue); rejection is deferred to runtime where an empty row set even succeeds`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED`. Existing test `TestTranslateRefusesBeforeAnyElementIsRead` covers `Less` only (`oslc_test.go:615`).
- **Suggested fix:** in the `Equal, NotEqual, In` branch, when `kind == kindNumber`, require each value to satisfy `numeric(value)` and otherwise return `ErrUnparsableValue` (mirroring the boolean branch); add translation tests for `=`, `!=`, and `in` on numeric properties, including empty-row execution.

### Low — `ParseOSLC` misclassifies plain where text as URL parameters when a quoted value contains `&oslc.`
- **Severity:** Low
- **Confidence:** confirmed
- **Location:** `internal/doc/querytranslate/oslc.go:98-107` (`isParameterText` splits on every `&` and checks only for an `oslc.` prefix, ignoring quoted strings).
- **Description:** Plain OSLC where expressions are allowed to contain `&` inside quoted literals. `ParseOSLC("sysml:name=\"a&oslc.b\"", ...)` splits the text at `&`, sees the second part starting with `oslc.b"`, and routes the whole expression through `ParseParameters`; `url.ParseQuery` then reports `unknown OSLC query parameter "oslc.b\""` instead of evaluating the `sysml:name` comparison. A literal value like `"R&D&oslc.update"` or any value containing `&oslc.` triggers this.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 5: `ParseOSLC("sysml:name=\"a&oslc.b\"", ...)` returns `unknown OSLC query parameter "oslc.b\""; this implementation reads …`.
  - expected while defective: check prints `[CONFIRMED] querytranslate.ParseOSLC misreads a where text whose quoted value contains "&oslc." as parameter form: unknown OSLC query parameter "oslc.b\""…`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED`.
- **Suggested fix:** detect parameter form only if the *whole* text parses as a query string whose every non-empty key is `oslc.*` (or is in the ignored set), or scan for `oslc.` only outside quotes; fall back to where-expression parsing when the `&`-separated part is inside a quoted literal.

### Medium — Markdown and AsciiDoc backends emit `javascript:`/`data:` link targets that the HTML backend intentionally neutralizes
- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/doc/docrender/markdown.go:603-604` (`runText` `docir.RunLink` writes Markdown link syntax with `<target>` via `destination` only), `internal/doc/docrender/asciidoc.go:440-441` (`link:` + `asciiDocTarget`), versus `internal/doc/docrender/html.go:1308-1313` + `navigableURL` at 1485–1504.
- **Description:** The HTML backend refuses to put non-navigable schemes (`javascript:`, `vbscript:`, `data:text/html`, …) in `href`, keeping them as `data-href`. The Markdown backend writes the target verbatim inside a link destination, and AsciiDoc writes it as a `link:` macro target, so a model-provided `Link.target` such as `javascript:alert(1)` becomes an executable/navigable link when the Markdown/AsciiDoc output is rendered by a viewer or site generator that does not sanitize it. This is a cross-backend escaping/sanitization parity gap.
- **Reproduction / Evidence:** run `go run ./review/repros/doc` and inspect check 8, which renders a paragraph with a Markdown-body link `[click](javascript:alert(1))`: HTML contains `data-href="javascript:alert(1)"` (no `href`), while Markdown contains `[click](<javascript:alert(1)>)`.
  - expected while defective: check prints `[CONFIRMED] HTML keeps javascript: as data-href (true), but Markdown emits it as a link destination: "# Links\n\n[click](<javascript:alert(1)>)"`.
  - **Verification:** reproduced on the current tree on 2026-12-16; `CONFIRMED` (Markdown output observed; AsciiDoc path at `asciidoc.go:440-441` confirmed by inspection).
- **Suggested fix:** apply the same `navigableURL` check in `docrender` before writing a link in Markdown/AsciiDoc (emit the label as plain text, or keep the target in an inert form/comment when non-navigable), and add parity tests for `javascript:`/`data:` targets across all three backends.

## Coverage / commands run

- Read `AGENTS.md`, `REVIEW.md`, and the doc subsystem sources and tests: `docir` (`evaluate.go`, `ir.go`, `queryresult.go`, `errors.go`), `docpdf` (`converter.go`, `docpdf.go`, `diagrams.go`, `mermaid.go`, `graphviz.go`, `plantuml.go`, `d2.go`, `katex.go`, `pandoc.go`, `errors.go`, integration/test fixtures), `docrender` (`html.go`, `markdown.go`, `asciidoc.go`, `artwork.go`, `inert.go`, `captions.go`, `reflabels.go`, `errors.go`, tests/goldens), `docset` (`docset.go`, tests), `queryexec` (most production files plus selected tests), `querytranslate` (`translate.go`, `oslc.go`, `properties.go`, tests), `tools/census/doccounts` (`command.go`, `sources.go`), `scripts/mkdocs_suite_figures.py`, `scripts/check-doc-figures.py`, `cmd/sysml/render_document.go`, `render_pdf.go`, and `scripts/download-doc-pdf-toolchain.sh`.
- Commands run (all existing tests passed):
  - `go test ./internal/doc/...` — all packages `ok` (`docir`, `docpdf`, `docrender`, `docset`, `queryexec`, `querytranslate`); PDF toolchain integration tests are skipped without `OPENSYSML_REQUIRE_PDF_TOOLCHAIN`/env wiring (the pinned tools exist under `build/doc-pdf/` but env vars were not exported).
  - `go test -C tools ./census/doccounts` — `ok`.
  - `go run ./review/repros/doc` — all nine checks report `CONFIRMED`, exit 1 (expected while defects are present).
  - `go vet ./review/repros/doc` — clean; temporary probe tests removed; `git status --short` shows only the untracked review documents/findings files present before and after.

## Positive observations

- HTML escaping is thorough (`htmlText`, `attr`, `htmlComment`, URL scheme allowlist, inline stylesheet `</style` refusal) and has dedicated escaping/link-scheme/determinism tests.
- `docrender.inert.checkInert` and `imagefile.CheckSVG`/`CheckStaticSVG` provide substantive active-content checks for typeset formulas, inline SVG, and nested data-URI SVG pictures; PDF `embedImages` recursively handles local/data pictures and refuses remote/unsafe ones.
- Table layout/splitting (`tableParts`, `columnShares`, `fitShares`), caption numbering, cross-document anchors/files, and AsciiDoc/Markdown structure escaping are well structured and covered by extensive goldens and focused tests.
- `queryexec` has strong typed errors, budget/cancellation checks in traversals, deterministic ordering of maps/sorted outputs, shadowed-builtin regression tests, and evidence-preservation tests; the defects found are localized semantic/validation gaps rather than broad architectural issues.
- `docset` atomic document-set commit (`commitDocumentSet`) carefully handles staging, backups, symlink aliases, case-folding collisions, and rollback; `doccounts` command tests pass.
