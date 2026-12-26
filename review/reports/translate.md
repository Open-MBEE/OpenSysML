# Translation and interchange review — `internal/translate/**`

Scope reviewed: `convert`, `export` (RDF/Turtle, API-JSON, element form),
`rdf` (graph model, Turtle reader/writer, annotation reconciliation, ontology),
`xmi` and `xmi/sysmlv1` (XMI/mdzip reader and symbol streams), `migrate`,
`mtip`, `fmi`, `codegen` (C/Go emitters and builder), `filename`, `deferred`,
`interop` (`sysmlapi`, `flexo`, `reposync`, `modelsync`), plus the export,
migrate, codegen, identity, ontology and corpus round-trip tests.

All confirmed findings have runnable reproducers in `review/repros/translate/`
(see its `README.md`). Run them from the repository root with:

    go test ./review/repros/translate -v -timeout 120s

Each reproducer asserts the correct behavior and currently **fails** on the
named defect; the single control test (`TestTurtleSingleLineStatements`) passes.
No tracked files were modified. Verification below reflects a re-run of every
reproducer on the current tree (`2026-12-16`).

## Findings

### 1. High (confirmed) — Generated C and Go embed raw SysML names in string literals and comments

**Location**
- `internal/translate/codegen/emit_c.go:822` (`fn.Name` inside a C string)
- `internal/translate/codegen/emit_c.go:1372` (`fn.Name` inside a C block
  comment; `*/` or a newline can terminate the comment)
- `internal/translate/codegen/emit_c.go:1422` and `:1494` (`cUsage(fn)`
  interpolates `p.Name` raw into the C `fprintf` format string)
- `internal/translate/codegen/emit_c.go:1439` (`p.Name` inside a C string)
- `internal/translate/codegen/emit_c.go:1446` (`fn.Name` inside the C error
  `fprintf` format string)
- `internal/translate/codegen/emit_go.go:1249` (`cUsage(fn)` raw in a Go string)
- `internal/translate/codegen/emit_go.go:1285` (`fn.Name` raw in a Go string)
- `internal/translate/codegen/emit_c_seq.go:580-581` (`cWhere` uses Go `%q` for
  a C string literal; same escaping class, lower impact)

**What / impact / why it matters** — SysML unrestricted names can contain quotes,
backslashes, line breaks and punctuation (`'a"b'`, `'p"q'`, `'x*/y'`). The C
emitter interpolates `Func.Name` and `Param.Name` with `%s`, and `cUsage` builds
the argument list from raw parameter names; the Go emitter does the same for
those two formats. A legal model therefore produces source that fails to
compile, and a name containing a newline and C/Go syntax can inject code into
the generated translation unit (which is then compiled and run). The Go emitter
already quotes the fallthrough message at `emit_go.go:940` with
`strconv.Quote`, showing the intended escaping was missed on the neighboring
messages.

**Reproduction / Evidence** — `review/repros/translate/codegen_ident_escape_test.go`
(`TestCodegenEscapesNamesInDiagnostics`) compiles
`calc def 'a"b' { in 'p"q' : Real; return : Real = 'p"q'; }` with
`codegen.Source` for both targets. Observed on the current tree:

```
C output:
fprintf(stderr, "usage: %s [--repeat N] <p"q:Real>\n", argv[0]);
sysml_num v_p_22_q = sysml_parse_num(argv[1], "p"q");
fprintf(stderr, "P::a"b: %s\n", sysml_error());

Go output: go/parser.ParseFile: main.go:942:53: missing ',' in argument list (and 9 more errors)
```

**Verification** — `go test ./review/repros/translate -run TestCodegenEscapesNamesInDiagnostics -v`
fails on the defect (`--- FAIL: TestCodegenEscapesNamesInDiagnostics`), as
expected.

**Suggested fix** — Route every generated string literal through `cString` (C),
`strconv.Quote`/`sysmlQuote` (Go), and sanitize the `/* ... */` comment (`*/`
and line terminators). Replace `cUsage`'s raw interpolation with an escaped
literal per target and use `cString` in `cWhere`. Add model-level tests with
quoted/unrestricted names containing `"`, `\`, newline, `*/`, and control
characters, asserting both generated outputs compile and execute.

---

### 2. High (confirmed) — `rdf.WriteTurtle` emits unvalidated language tags, allowing RDF statement injection

**Location** — `internal/translate/rdf/turtle_write.go:71-80`
(`return out + "@" + t.Lang()`), reachable from
`internal/translate/interop/flexo/client.go:213-224` where SPARQL JSON
`xml:lang` is passed straight into `rdf.LangString`.

**What / impact / why it matters** — RDF literal language tags are external
input (SPARQL results and graphs built through the exported `rdf` API).
`WriteTurtle` concatenates a tag after `@` with no validation or escaping. A tag
containing a newline and Turtle punctuation closes the statement and injects
arbitrary triples into the serialized document; other punctuation makes the
document unparseable. The test suite only covers benign tags (`en`).

**Reproduction / Evidence** — `review/repros/translate/turtle_lang_injection_test.go`
(`TestTurtleLanguageTagIsNotEscaped`) builds a graph with
`rdf.LangString("hi", "en .\n<urn:s> <urn:p> \"injected\" .\n#")`. `WriteTurtle`
produces:

```
<urn:s>
    sysml:note "hi"@en .
<urn:s> <urn:p> "injected" .
#> .
```

Parsing the output yields the extra triple `<urn:s> <urn:p> "injected"`, which
was never in the graph.

**Verification** — `go test ./review/repros/translate -run TestTurtleLanguageTagIsNotEscaped -v`
fails with `language tag injected a triple into the graph`, as expected.

**Suggested fix** — Validate language tags at the term/graph boundary (BCP 47
shape: non-empty letters/digits/hyphens) and escape/reject forbidden tag
characters in `WriteTurtle`; make `ParseTurtle` reject malformed `@` tags instead
of treating an empty tag as a plain string. Add a hostile-tag round-trip test.

---

### 3. Medium (confirmed) — Prefix-binding writer and parser allow IRI break-out and injection

**Location**
- `internal/translate/rdf/turtle_write.go:24-35` (`writePrefixes` writes
  `label` and `Prefixes[label]` raw, unlike `term`, which calls `escapeIRI`)
- `internal/translate/rdf/turtle_parse.go:255-286` (`readIRIRef` accepts
  `\u` escapes decoded into characters an `IRIREF` cannot hold, and does not
  reject most forbidden raw characters)

**What / impact / why it matters** — `WriteTurtle` escapes ordinary IRI terms
through `escapeIRI` but writes prefix labels and namespace IRIs without escaping
or validation. `ParseTurtle` decodes `\uXXXX` inside `<...>` without checking
that the decoded character is legal in an IRIREF. A parsed Turtle file can
therefore carry a prefix namespace that closes its own IRI and injects
statements when the graph is written back out; labels/namespaces on an exported
`Graph` are likewise injected unfiltered.

**Reproduction / Evidence** — `review/repros/translate/turtle_prefix_escape_test.go`
(`TestTurtlePrefixNamespaceInjection`) parses a prefix whose namespace decodes
to `urn:x> .\n<urn:inj> <urn:p> "yes" .\n#`; `WriteTurtle` emits:

```
@prefix ex: <urn:x> .
<urn:inj> <urn:p> "yes" .
#> .
```

and reparsing produces the injected triple.

**Verification** — `go test ./review/repros/translate -run TestTurtlePrefixNamespaceInjection -v`
fails with `prefix namespace injected a triple`, as expected.

**Suggested fix** — Validate prefix labels and escape namespace IRIs with
`escapeIRI` in `writePrefixes`; validate decoded and raw IRI characters in
`readIRIRef` (reject forbidden values). Add hostile prefix and IRI tests in both
directions.

---

### 4. Medium (confirmed) — Migrated UML integer literal values are inserted into SysML notation unchecked

**Location** — `internal/translate/migrate/values.go:101-113` (`directValue`,
cases `LiteralInteger`/`LiteralUnlimitedNatural`).

**What / impact / why it matters** — Unlike `LiteralReal` (validated with
`ParseFloat` at `:119-122`), integer/unlimited-natural values are returned as raw
attribute text. A malformed or hostile XMI value containing a newline or SysML
punctuation breaks out of the generated expression and injects declarations. The
same raw value reaches multiplicity bounds and other literal consumers through
`literalKind`/`scalarLiteral`.

**Reproduction / Evidence** — `review/repros/translate/migrate_literal_injection_test.go`
(`TestMigrateLiteralIntegerInjectsNotation`) migrates a model whose
`defaultValue` is a `LiteralInteger` with value `0\ninjected\n`; output contains:

```
attribute p : ScalarValues::Integer default = 0
injected
;
```

**Verification** — `go test ./review/repros/translate -run TestMigrateLiteralIntegerInjectsNotation -v`
fails with `unvalidated LiteralInteger value injected raw notation`, as expected.

**Suggested fix** — Validate integer literal lexicals with a strict integer
grammar (optional sign plus ASCII digits) before emitting; refuse or report an
approximation for invalid values as `LiteralReal` already does. Apply the same
validation to array/instance consumers.

---

### 5. Medium (confirmed) — FMI import inserts unvalidated `start` text and uses Go-only String escapes

**Location**
- `internal/translate/fmi/notation.go:316-348` (`literal`/`scalarLiteral`:
  `KindInteger`/`KindEnumeration` return `text` unchanged; a `KindReal` whose
  `ParseFloat` fails also returns raw `text`)
- `internal/translate/fmi/notation.go:49,229,346` (`strconv.Quote` for `uri`,
  `ToolVariable.name`, and `KindString`)

**What / impact / why it matters** — `scalarLiteral` trusts the FMU
`modelDescription.xml` `start` attribute for Integer/Enumeration (and the error
path of Real), so an attribute containing a newline injects declarations into
the generated calc def. For String values, `strconv.Quote` produces Go syntax
(`\xNN`, `\uXXXX`, `\v`, `\a`) that is not the KerML string escape set; those
escapes are flagged as bad escapes or decode to the letter text, silently
changing the value.

**Reproduction / Evidence**
- `review/repros/translate/fmi_start_injection_test.go` (`TestFMIStartTextInjectsNotation`)
  passes `Start: "0\n\t\tattribute injected : Integer = 1"`; the generated calc
  contains the injected `attribute injected : Integer = 1 { @ToolVariable ... }`
  line.
- `review/repros/translate/fmi_string_escape_test.go` (`TestFMIStringStartIsNotGoQuoted`)
  passes `Start: "a\u2028b\x01c"`; the generated literal is
  `"a\u2028b\x01c"`, i.e. Go escapes inside a KerML literal (the lexer does not
  accept `\u`/`\x`).

**Verification** — `go test ./review/repros/translate -run 'TestFMIStartTextInjectsNotation|TestFMIStringStartIsNotGoQuoted' -v`
fails both tests with the injected line and Go-only escape output, as expected.

**Suggested fix** — Validate Integer/Enumeration/Real start lexicals per FMI
type and refuse/skip invalid ones; render SysML string literals with
`internal/syntax/source.StringText` (or equivalent KerML escaping), not
`strconv.Quote`. Add tests for hostile/malformed starts and non-printable String
values.

---

### 6. Medium (confirmed) — `sysmlapi.Client.Elements` silently returns a partial listing past `maxPages` or on an empty last id

**Location** — `internal/translate/interop/sysmlapi/client.go:629-631` and
`:645-648`; consumed without a truncation check by
`internal/translate/interop/sysmlapi/repository.go:95-100` (`GraphAt`).

**What / impact / why it matters** — `Elements` bounds paging at `maxPages`, but
on reaching the bound (or when a full page's last item has no id, at `:646-648`)
it returns the partial `Listing` with a `nil` error. `Repository.GraphAt` builds
the repository graph directly from `listing.Elements`, so a synchronising client
can diff and apply against an incomplete repository snapshot (false
creates/deletes or missed changes), with no warning. Unlike `paged`
(`client.go:427`), which reports an error after `maxPages`, `Elements` does not.

**Reproduction / Evidence** — `review/repros/translate/sysmlapi_truncation_test.go`
(`TestElementsSilentTruncation`) serves a full page per request from an
`httptest` server. Observed:

```
Elements returned 1001 elements after 1001 requests with nil error (IgnoredPaging=false)
```

**Verification** — `go test ./review/repros/translate -run TestElementsSilentTruncation -v`
fails with `paging past maxPages returned a partial listing with nil error`, as
expected.

**Suggested fix** — Return a typed truncation error (or a `Truncated` flag that
`GraphAt` must reject) when the page bound is hit or a full page has no cursor
id; add tests for max-page truncation and missing cursor ids. `Elements`'
`IgnoredPaging` path should likewise be reported where a complete graph is
required.

---

### 7. Medium (confirmed) — Protocol-relative `<img src="//host/...">` escapes the configured `-image-base-url` host

**Location** — `internal/translate/migrate/documents.go:680-710`
(`isRemoteImage`, `serverImagePath`, `imageLocation`).

**What / impact / why it matters** — `serverImagePath` rejects `http(s)://` and
`\\` paths but accepts a network-path reference (`//host/path`) because
`url.Parse` gives it no scheme (`!u.IsAbs()`). `imageLocation` then resolves it
with `m.imageBase.ResolveReference(ref)`, which replaces the configured host
with the model-controlled host. A migrated document then points a viewer at an
arbitrary external URL, bypassing the configured trusted server.

**Reproduction / Evidence** — `review/repros/translate/migrate_image_url_test.go`
(`TestMigrateImageBaseURLAllowsProtocolRelativeHost`) migrates a comment with
`<img src="//evil.example/x.png">` under `ImageBaseURL: "https://mms.example.org"`;
the notation contains `https://evil.example/x.png` (test logs this before
failing).

**Verification** — `go test ./review/repros/translate -run TestMigrateImageBaseURLAllowsProtocolRelativeHost -v`
fails with `protocol-relative image src escaped the configured image base host`,
as expected.

**Suggested fix** — Reject references with `u.Host != ""` (and `//` prefixes)
in `serverImagePath`, or assert the resolved URL keeps `m.imageBase.Host`; add
tests for `//host`, `/abs`, `rel`, `..`, and backslash variants.

---

### 8. Medium (confirmed) — Non-finite MagicDraw stream geometry is accepted and written as `NaN`/`+Inf` layout values

**Location** — `internal/translate/xmi/sysmlv1/stream.go:663-672` (`numbers`
uses `strconv.ParseFloat` without finite check) and
`internal/translate/migrate/diagrams.go:1689-1691` (`layoutNumber`).

**What / impact / why it matters** — `mtip.number` (`mtip/mtip.go:241-244`)
explicitly rejects `NaN` and `Inf` as malformed rather than writing invalid
tokens, but the diagram-stream geometry reader does not. `strconv.ParseFloat`
accepts `"NaN"`, `"+Inf"`, `"-Inf"`, `"Infinity"`; the bounds propagate to
`DiagramLayout` attributes, producing non-finite coordinates and invalid SysML
numeric expressions.

**Reproduction / Evidence** — `review/repros/translate/migrate_nonfinite_geometry_test.go`
(`TestMigrateNonFiniteStreamGeometry`) zips a modified `figures.xmi` with stream
geometry `NaN, +Inf, 10, 10`; migrated notation contains:

```
metadata DiagramLayout::Layout about Tank { x = NaN; y = +Inf; width = 10; height = 10; }
```

**Verification** — `go test ./review/repros/translate -run TestMigrateNonFiniteStreamGeometry -v`
fails with `non-finite geometry written into SysML notation near ... x = NaN; y = +Inf; ...`,
as expected.

**Suggested fix** — Reject `math.IsNaN`/`math.IsInf` in `numbers` (return
`nil, nil` for malformed geometry, consistent with `mtip.number`) and guard
`layoutNumber` defensively. Add tests for `NaN`, `Inf`, and overflow lexicals.

---

### 9. Medium (confirmed) — Archive symbol streams bypass cumulative size bounds and stream read errors are silently swallowed

**Location** — `internal/translate/xmi/sysmlv1/xmi.go:408-426`
(`checkModelSize`), `:445-500` (`parseArchive` checks only project/module/document
entries before `m.readStreams(entries)`), `:536-556` (`readEntry` per-entry
`maxEntrySize = 512 MiB`), `internal/translate/xmi/sysmlv1/stream.go:694-717`
(`readStreams` loads every referenced stream and retains `Symbol.Image` bytes;
read errors are skipped with `continue`).

**What / impact / why it matters** — `checkModelSize` sums only the model
documents, not the diagram stream entries (or attachments). Each stream can
expand up to 512 MiB, `readStreams` retains inline image bytes in
`Model.Symbols`, and read errors are silently skipped
(`stream.go:703-709`). A crafted `.mdzip` with many individually-compressible
stream entries can exhaust memory without ever tripping the archive's stated
bounds, while oversized streams are silently treated as absent diagrams. This
contradicts the project rule to bound archive entries cumulatively, not just per
entry. Related recursive XML walks (`mtip.node.UnmarshalXML` at
`mtip/mtip.go:69-85`, `xmi.Element.Walk` at `xmi/xmi.go:191-204`,
`walkDiagram` at `sysmlv1/diagram.go:187-192`) also have no depth bound on
hostile nested XML (suspected stack exhaustion; not triggered here due resource
cost).

**Reproduction / Evidence** — `review/repros/translate/archive_stream_bounds_test.go`
(`TestArchiveStreamBoundsAreNotEnforced`) patches zip headers so declared
uncompressed sizes exercise the bounds without allocating them. Observed on the
current tree:

```
--- FAIL: TestArchiveStreamBoundsAreNotEnforced/single_entry_over_maxEntrySize_is_silently_skipped
    Parse accepted an archive with a 629145600-byte stream entry and silently dropped it
--- FAIL: TestArchiveStreamBoundsAreNotEnforced/cumulative_stream_entries_over_maxModelSize_are_accepted
    Parse accepted an archive whose stream entries declare 2202009600 bytes together
```

Static evidence for the cumulative and recursion gaps (deterministic commands
and observed output):

```
$ sed -n '416,426p;463,499p' internal/translate/xmi/sysmlv1/xmi.go
func checkModelSize(groups ...[]*zip.File) error { ... }
    if len(project) > 0 {
        if err := checkModelSize(project, modules); err != nil { ... }
...
    } else {
        if err := checkModelSize(documents); err != nil { ... }
...
    m.readStreams(entries)

$ sed -n '696,709p' internal/translate/xmi/sysmlv1/stream.go
func (m *Model) readStreams(entries map[string]*zip.File) {
    ...
        data, err := readEntry(f)
        if err != nil {
            continue
        }
```

and for the unbounded recursive paths:

```
$ grep -n "func (n \*node) UnmarshalXML\|DecodeElement(c, &t)" internal/translate/mtip/mtip.go
69:func (n *node) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
84:            if err := d.DecodeElement(c, &t); err != nil {

$ grep -n "func (e \*Element) Walk\|walk = func" internal/translate/xmi/xmi.go
191:func (e *Element) Walk(fn func(*Element) bool) {
193:    walk = func(n *Element) bool {
```

**Verification** — `go test ./review/repros/translate -run TestArchiveStreamBoundsAreNotEnforced -v`
fails both subtests on the current tree, as expected. The recursive-XML depth
claim is labeled suspected (static inspection above; no crash induced).

**Suggested fix** — Include stream and attachment entries in a single cumulative
uncompressed-size budget shared by the archive reader; make oversized or
unreadable streams a reported error rather than silently skipped; bound XML
nesting depth for MTIP/XMI parsing.

---

### 10. Low/Medium (confirmed) — `rdf.ParseTurtle` rejects legal single-line statements ending in a prefixed name

**Location** — `internal/translate/rdf/turtle_parse.go:289-324`
(`readPrefixedName` / `atStatementEnd`).

**What / impact / why it matters** — `atStatementEnd` only treats `.` as the end
of a prefixed local name when the remainder of the line is
whitespace/comment/end-of-line. In legal Turtle, `.` followed by whitespace and
another statement on the same line (`ex:a ex:p ex:b. ex:c ...`) terminates the
statement. The parser consumes the dot into the local name, trims it with
`TrimSuffix(local, ".")`, and then fails because the terminator is gone.
Full-IRI statements (`<urn:a> <urn:p> <urn:b>. <urn:c> ...`) already work, so the
defect is specific to prefixed names.

**Reproduction / Evidence** — `review/repros/translate/turtle_parse_test.go`:
`TestTurtlePrefixedNameFollowedByDot` fails with
`turtle: line 2: expected ';' or '.', found "e"`, while
`TestTurtleSingleLineStatements` (full IRIs) passes as a control.

**Verification** — `go test ./review/repros/translate -run 'TestTurtlePrefixedNameFollowedByDot|TestTurtleSingleLineStatements' -v`
shows the prefixed test failing and the full-IRI control passing, as expected.

**Suggested fix** — Treat a `.` as the end of `PN_LOCAL` whenever the next byte
is whitespace/comment/EOL/EOF (or parse PN_LOCAL per the Turtle grammar rather
than a hand-rolled lookahead); add both prefixed and full-IRI same-line tests,
including local names with interior dots (`ex:a.b`).

---

### 11. Low (confirmed) — Non-deterministic ordering/diagnostics from map iteration

**Location**
- `internal/translate/interop/reposync/diff.go:481-493` (`settleViews` iterates
  the `views` map and returns the first `AmbiguousMetaclassError`, so which
  subject is named varies between runs when several ambiguous subjects exist)
- `internal/translate/export/names.go:235-243` (iterating `want.references`
  selects an arbitrary missing-reference diagnostic)
- `internal/translate/export/api_json_structure.go:199-214`
  (`apiJSONEvaluationGraph` appends library-stub triples while ranging over
  `libraryReferences`, making the returned graph's subject order nondeterministic)
- `internal/translate/interop/reposync/mint.go:52-58` (`WriteBack` appends
  `declaredId` triples in `mints` map order)

**What / impact / why it matters** — These violate the project's "map iteration
is not an order" invariant: repeated conversions on identical input can produce
different diagnostic text, graph order, or serialized bytes depending on map
iteration order. `apiJSONEvaluationGraph` feeds name/identity analysis during
API-JSON reads, so the order can leak into name-resolution tie-breaking or
diagnostics.

**Reproduction / Evidence** — `review/repros/translate/reposync_determinism_test.go`
(`TestReposyncAmbiguousMetaclassDiagnosticIsNondeterministic`) calls
`reposync.Diff` 20 times on one graph with three ambiguous subjects. Observed on
the current tree:

```
the same graph produced 3 different diagnostics across 20 runs:
map[A states the classes PartUsage and ItemUsage, and the repository holds an element under one SysML metaclass only:12
    B states ...:4  C states ...:4]
```

Static evidence for the other map-ordered sites (deterministic commands and
observed output):

```
$ sed -n '235,243p' internal/translate/export/names.go
    for key := range want.references {
        if _, ok := occurrences[key]; !ok {
            return nil, false, &UnsupportedError{ ... key.target ... key.member ... }
        }
    }

$ sed -n '199,204p' internal/translate/export/api_json_structure.go
    additions := make([]rdf.Triple, 0, len(libraryReferences)*5)
    add := func(subject, predicate, object rdf.Term) {
        additions = append(additions, rdf.Triple{Subject: subject, Predicate: predicate, Object: object})
    }
    for subjectValue, library := range libraryReferences {

$ sed -n '52,58p' internal/translate/interop/reposync/mint.go
    for old, minted := range mints {
        subject := rdf.IRI(rdf.Element + minted)
        ...
        out.Add(subject, rdf.IRI(rdf.OpenSysML+"declaredId"), rdf.Bool(true))
```

**Verification** — `go test ./review/repros/translate -run TestReposyncAmbiguousMetaclassDiagnosticIsNondeterministic -v`
fails with multiple diagnostics across 20 runs, as expected. The additional
map-ordered sites are confirmed by the static evidence above (not separately
executable without constructing additional API-JSON/lint fixtures).

**Suggested fix** — Sort keys before iterating (`slices.Sorted(maps.Keys(...))`)
in every loop that emits diagnostics, triples, or error choices; add
repeated-run determinism tests for the affected surfaces.

---

### 12. Low (confirmed) — `mtip.keyed` uses a non-strict-weak-ordering comparator

**Location** — `internal/translate/mtip/mtip.go:116-123`.

**What / impact / why it matters** — The comparator returns `false` both ways
whenever either key is non-numeric, making numeric keys around a non-numeric key
appear equivalent to it while still ordered among themselves. This is not a
valid `sort.Interface` ordering; with mixed numeric/non-numeric keys numeric
keys are not sorted at all, contrary to the comment "stable-sorted by numeric
key. A non-numeric key leaves the document order as the file wrote it."

**Reproduction / Evidence** — `review/repros/translate/mtip_keyed_test.go`
(`TestMTIPKeyedDoesNotSortNumericKeysAroundNonNumeric`) parses an MTIP export
with placement keys `[10, x, 2]`. Observed:

```
numeric placements are not sorted across a non-numeric key: keys [10 x 2] -> [_e10 _ex _e2]
```

**Verification** — `go test ./review/repros/translate -run TestMTIPKeyedDoesNotSortNumericKeysAroundNonNumeric -v`
fails with the order above, as expected.

**Suggested fix** — Partition/stably sort numeric keys separately, or compare by
`(numeric?, value, original index)` with explicit tie-breaking; add a mixed-key
unit test.

---

### 13. Low (confirmed performance) — API-JSON collection import performs quadratic duplicate detection

**Location** — `internal/translate/export/api_json_in.go:1602-1614`
(`apiJSONCollection`).

**What / impact / why it matters** — For every member of an input JSON array, the
code scans all earlier members and calls `rdf.Term.Equal`; it also calls
`ontology.PropertyOf(p.metaclass, name)` inside the duplicate branch. A large
owned collection in an API-JSON document (thousands of members) makes import
O(n²), contrary to the linear-scan rule for per-item loops. This matters for
large-model API-JSON imports and the corpus sweep.

**Reproduction / Evidence** — `review/repros/translate/api_json_collection_scaling_test.go`
(`TestAPIJSONCollectionImportIsQuadratic`) imports one `Package` with a
unique-valued `ownedRelationship` array of 2,000 then 4,000 references (best of
3 runs each). Observed:

```
2000 members: 20.494326ms; 4000 members: 94.388681ms; ratio 4.61x
import time grew 4.61x for 2x members ... showing quadratic duplicate detection
```

**Verification** — `go test ./review/repros/translate -run TestAPIJSONCollectionImportIsQuadratic -v`
fails with the quadratic growth ratio above, as expected.

**Suggested fix** — Build a `map[rdf.Term]struct{}`/index while walking the
array, resolve the `Nonunique` flag once outside the loop, and report the first
duplicate in input order.

---

## Coverage summary

**Commands run**
- `go test ./internal/translate/...` — all packages pass in normal mode
  (`codegen`, `convert`, `deferred`, `export`, `filename`, `fmi`,
  `interop/flexo`, `interop/modelsync`, `interop/sysmlapi`, `migrate`, `mtip`,
  `rdf`, `rdf/ontology`, `xmi`, `xmi/sysmlv1`).
- `go test ./review/repros/translate -v -timeout 120s` — re-ran every repro;
  14 tests fail on the named defects and the single control passes.
- `go test -race ...` was attempted, but this environment's Go toolchain cannot
  link the race runtime (`relocation target __tsan_* not defined`), so race
  results were not obtained here. Normal tests pass; no race finding is claimed.
- Read `AGENTS.md`, `REVIEW.md`, and `docs/internals/architecture.md`, and
  inspected the corpus/round-trip gates in `tests/corpus`, `tests/export`,
  `tests/migrate`, `tests/codegen`, `tests/identity`, `tests/ontology` and the
  longer unit suites under `internal/translate/export`.

**Positive observations**
- The RDF graph model has careful copy-on-write/dedup indexing, deterministic
  insertion-order storage, and good round-trip tests; the turtle writer already
  escapes ordinary IRI terms and literal bodies (the two gaps above are the
  exceptions).
- `export` has unusually thorough checks for collection reconciliation,
  cardinality, literal datatype validation, source-text verification/demotion,
  and API-JSON readback/interchange; the library-index locking and prepared-model
  cancellation paths are thoughtfully designed.
- `migrate` writes names through `writeName`/`StandardStringText` almost
  everywhere, with a comprehensive report and golden/fixture coverage; the
  literal-integer path above is the notable escaping exception found.
- `migrate/imagefile.go` and `migrate/documents.go` sanitize sidecar image file
  names, and the CLI stages migration output and sidecars before committing them.
- `codegen` has strong differential tests against the interpreter and guards C
  strings with `cString` in the shared prelude/emitter; the missed sites are
  localized.
- `filename`, `deferred`, and `convert` are small and clean with focused tests;
  `write.go`'s atomic staging, permission preservation, and symlink handling are
  solid (the non-regular destination path buffers whole output by design, which
  is worth noting only as a large-output memory trade-off).
