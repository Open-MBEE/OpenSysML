# Review report: semantic layer (`internal/semantic/**`)

Date: 2026-12-16
Scope: `internal/semantic/{symbols,resolve,semantics,metamodel,identity,naming,query,suggest,highlight}` and tests under `tests/{resolve,semantics,suggest,identity,model}` (selectively).

## Summary

The semantic layer is unusually well-commented and most of its derived tables are ordered or
explicitly sorted; the existing test suite passes. I found two user-visible cross-surface semantic
defects in query/highlight, two data-algebra defects in quantities/units, one parity defect in
suggestions, and one recorded/unknown document-kind inconsistency in metadata/metamodel code.

Baseline command run:
`go test ./internal/semantic/...` — all packages passed (`highlight`, `identity`, `metamodel`,
`naming`, `query`, `resolve`, `semantics`, `suggest`, `symbols`).

All findings below now have runnable reproducers under `review/repros/semantic/`. Run them from
the repository root:

```bash
go test ./review/repros/semantic -v
```

Verification result on the reviewed tree: all eight reproducer tests fail (the package reports
`FAIL`), one or more per finding. See `review/repros/semantic/README.md` for the per-finding test
map and expected failure lines.

---

## Findings

### 1. High — `query.MetamodelTypeNameOf` does not agree with `Model.MetaclassOf` for several element forms
**Confidence:** confirmed

**Locations:**
- `internal/semantic/query/metamodel.go:60-69`, `internal/semantic/query/metamodel.go:73-112`, `internal/semantic/query/metamodel.go:119-137`
- Counterpart derivation: `internal/semantic/semantics/annotations.go:1338-1366`
- Used by query `@type` / type filters: `internal/semantic/query/properties.go:74`, `internal/doc/queryexec/operations.go:372,395`

**What / why it matters:** `query.MetamodelTypeNameOf` implements its own reduced mapping instead
of using the model's `MetaclassOf` derivation. It misses:
- synthesized expression elements (`SymbolExpression`): `sym.Expr` is never inspected, so `@type` is
  empty even though the model and export classify it (`LiteralInteger`, `OperatorExpression`,
  `FeatureReferenceExpression`, …);
- `assert constraint` / `assert c` usages: map returns `ConstraintUsage` rather than
  `AssertConstraintUsage`;
- other refined forms derived in `sysmlMetaclassName` (`EventOccurrenceUsage` is returned by
  `UsageFormMetaclassName` but is absent from `refinedTypeNames`, so `IsMetamodelTypeName` also
  rejects it; control nodes such as `ForkNode`/`JoinNode`/`DecisionNode`/`MergeNode` similarly
  report their base usage kind instead of their declared metaclass);
- `IsMetamodelTypeName` only knows the names in its own maps and `refinedTypeNames`, so valid type
  filter names produced by `MetaclassOf` (e.g. `AssertConstraintUsage`, `EventOccurrenceUsage`) are
  treated as unknown classifications by the query translator.

Export already writes these as `LiteralInteger` / `AssertConstraintUsage`
(`internal/translate/export/kinds.go:229-292`, expression tests under `tests/export/`), so query
results disagree with both the model and RDF/API-JSON output.

**Reproduction / Evidence:**
- `review/repros/semantic/query_expression_type_test.go` (`TestQueryMetamodelTypeOfExpressionElement`)
- `review/repros/semantic/query_assert_constraint_type_test.go` (`TestQueryMetamodelTypeOfAssertConstraintUsage`)
- Commands:
  ```bash
  go test ./review/repros/semantic -run 'TestQueryMetamodelTypeOf(ExpressionElement|AssertConstraintUsage)' -v
  ```
- Expected/observed failing output:
  ```
  query_expression_type_test.go:56: @type of LiteralInteger expression = ""; Model.MetaclassOf says "LiteralInteger"
  query_assert_constraint_type_test.go:56: @type of asserted constraint = "ConstraintUsage"; Model.MetaclassOf says "AssertConstraintUsage"
  ```
- **Verification result:** both tests reproduce the defect and fail as expected on the reviewed tree.

**Suggested fix direction:** expose one canonical metaclass-name derivation from `semantics`
(e.g. `Model.MetaclassNameOf`) and have `query.MetamodelTypeNameOf` and `IsMetamodelTypeName`
delegate to it / derive the closed vocabulary from the same table, including expression symbols
(using `sym.Expr` and `sym.Decl`) and `AssertConstraintUsage`/`EventOccurrenceUsage`/control nodes.
Add a parity test over representative declarations comparing `query.MetamodelTypeNameOf` with
`Model.MetaclassOf(...).Name`.

---

### 2. Medium — `highlight.Tokens` hardcodes SysML for every document, misclassifying KerML lexical tokens
**Confidence:** confirmed

**Location:** `internal/semantic/highlight/tokens.go:23-30` (hardcoded `semtok.Lexical(content, source.KindSysML)` at line 26); caller `internal/workspace/model/highlight.go:28-30` has `doc.Kind()` available but cannot pass it.

**What / why it matters:** Semantic highlighting lexes with `source.KindSysML` regardless of the
document's language. `semtok.Lexical` is explicitly kind-sensitive (`semtok/semtok_test.go:149-179`:
a word reserved only by one grammar is a name in the other). For a KerML document named
`model.kerml` or opened with `OpenWithKind(..., source.KindKerML)`, a name such as `while` in
`feature f : while;` is emitted as a `keyword` token (wrong semantic class and overlapping/duplicate
highlighting), while KerML-only forms can be lexed differently from the parser's own scanner.
`internal/frontend/syntax/syntax.go:292` already calls `semtok.Lexical(content, kind)` with the real
kind, showing the discrepancy.

**Reproduction / Evidence:**
- `review/repros/semantic/highlight_kerml_test.go` (`TestHighlightTokensUseDocumentKind`)
- Command: `go test ./review/repros/semantic -run TestHighlightTokensUseDocumentKind -v`
- Expected/observed failing output:
  ```
  highlight_kerml_test.go:24: highlight.Tokens classified KerML name "while" as keyword (token {Span:{Offset:12 Len:5} Class:keyword Modifiers:unknown}); semtok.Lexical for KindKerML emits 1 tokens
  ```
- **Verification result:** reproduces and fails as expected.

**Suggested fix direction:** add a `source.Kind` parameter to `highlight.Tokens` (or a resolver
interface that exposes it), pass `doc.Kind()` from `Workspace.HighlightTokens`, and pass the kind
to `semtok.Lexical`. Add a KerML semantic-token test (`while` name, `feature` keyword) alongside
the existing SysML token tests.

---

### 3. Medium — `Quantity.Clone` and coherent quantity operations drop `Quantity.Object`
**Confidence:** confirmed

**Locations:**
- `internal/semantic/semantics/quantity.go:53-56` (`Clone` omits `Object`)
- `internal/semantic/semantics/coherent_quantity.go:54` (`CoherentQuantity` rebuilds `Quantity{Num, Unit}`)
- `internal/semantic/semantics/coherent_quantity.go:73` (`CoherentSpelling` rebuilds without `Object`)
- `internal/semantic/semantics/quantity_eval.go:191` (`ConvertQuantity` through `InUnit` also rebuilds without preserving `Object`; check intended propagation)

**What / why it matters:** `Quantity.Object` is documented as "the object the quantity was read
from, whose other members a chain through the quantity reads". `Clone` claims to return an
independent copy of the quantity, and `queryexec.Value.Quantity` / `QuantityValue` rely on `Clone`;
dropping `Object` loses the backing object identity. `CoherentSpelling` only changes the unit
spelling yet also drops `Object`, and `CoherentQuantity`/`ConvertQuantity` re-express the same
quantity without preserving it. In the runtime, `Object` feeds `backingObject`/`keptObject`
(`internal/exec/runtime/array.go:394-418`) for structured values and object identity; dropping it
can make a converted/respelled value look object-less.

**Reproduction / Evidence:**
- `review/repros/semantic/quantity_clone_test.go` (`TestQuantityCloneKeepsObject`)
- Command: `go test ./review/repros/semantic -run TestQuantityCloneKeepsObject -v`
- Expected/observed failing output:
  ```
  quantity_clone_test.go:16: Quantity.Clone() dropped Object: got 0, want 42 (whole clone: {Num:{Kind:1 Bool:false den:0 Int:3 Real:0 ext:<nil>} Unit:1 Object:0})
  ```
- **Verification result:** reproduces and fails as expected.

**Suggested fix direction:** copy every field in `Clone` (`Object: q.Object`), preserve `q.Object`
in `CoherentSpelling` (and decide/propagate consistently in `CoherentQuantity` and
`ConvertQuantity`/`InUnit`), and add tests that round-trip a quantity with nonzero `Object` through
clone and conversion.

---

### 4. Medium — `UnitTerm.Normalized` orders factors by simple `Name` only; same-named base units break commutativity and `DimensionKey`
**Confidence:** confirmed

**Locations:** `internal/semantic/semantics/units.go:245-253` (`DimensionKey` uses `f.Unit.Name`), `internal/semantic/semantics/units.go:334-355` (`normalizeTerm` comment says "orders by qualified name", code sorts by `Unit.Name` with a stable sort and no tie-breaker).

**What / why it matters:** `normalizeTerm`'s ordering is not total for distinct symbols sharing a
simple name (legal across packages/documents), and `DimensionKey` collapses them by `Name`.
Because the sort is stable, factors keep expression insertion order for equal names, so `a*b` and
`b*a` produce different factor sequences. `UnitTerm.Commensurable` then compares factors
positionally by symbol pointer and returns false for the same multiset of units; `DimensionKey`
also collides for distinct same-named units, which is used as a map key in coherent-unit indexing
(`semantics/coherent_quantity.go:156,204`) and runtime value/equality keys
(`exec/runtime/measurement_ref.go:80`, `set_order.go:54,134`, `value_equality.go:86,90`).
The comment on `normalizeTerm` itself states the intended qualified-name ordering, so this is a
direct implementation/contract mismatch.

**Reproduction / Evidence:**
- `review/repros/semantic/unit_term_order_test.go` (`TestUnitTermProductIsCommutativeForSameNamedBaseUnits`)
- Command: `go test ./review/repros/semantic -run TestUnitTermProductIsCommutativeForSameNamedBaseUnits -v`
- Expected/observed failing output:
  ```
  unit_term_order_test.go:23: u_A*u_B is not commensurable with u_B*u_A: u·u vs u·u
  ```
- **Verification result:** reproduces and fails as expected (minimal `UnitTerm` with two distinct
  `*symbols.Symbol{Name:"u"}` factors normalized in both orders).

**Suggested fix direction:** sort factors by a total identity key, e.g. `symbols.FQNOf(f.Unit)` (or
`symbols.KeyOf`) with a deterministic tie-breaker, and key `DimensionKey` on that same full identity
(plus exponent), not `Unit.Name`. Add a property test over permutations of a multi-factor term and
same-named units in different packages.

---

### 5. Low — `suggest.Qualified` and `suggest.Table.Qualified` disagree when >200 qualified names end in the same simple name; `scanLimit` truncates before ranking
**Confidence:** confirmed

**Locations:** `internal/semantic/suggest/suggest.go:129-147` (iterates `idx.FQNsEndingIn(name, scanLimit)`, which is lexicographic first 200 per `symbols/index.go:2281-2292`); `internal/semantic/suggest/table.go:148-171` (copies/sorts *all* `byName[name]` then truncates at `scanLimit`); comments `suggest.go:20-22`, `table.go:147`.

**What / why it matters:** The exported scan implementation takes the first `scanLimit` (200) FQNs
in lexicographic order *before* `nearest` ranks by short-vs-long and path length. Therefore a very
long `A...::Svc` declaration can displace a short, better `Z::Svc` candidate entirely. The `Table`
path ranks all names by length before truncating, so the two public APIs return different
suggestions; the existing `TestTableAgreesWithScan` only uses the standard library where each name
has far fewer than 200 registrations. Additionally, `Table.qualified` copies and sorts the entire
`byName[name]` slice despite the comment that `scanLimit` "bounds how many same-named registrations
are ranked", so a heavily re-exported name still costs O(n log n) and allocation per lookup.

**Reproduction / Evidence:**
- `review/repros/semantic/suggest_qualified_test.go` (`TestSuggestQualifiedScanAndTableAgreePastScanLimit`)
- Command: `go test ./review/repros/semantic -run TestSuggestQualifiedScanAndTableAgreePastScanLimit -v`
- Expected/observed failing output:
  ```
  suggest_qualified_test.go:29: scan=[A_very_long_package_name_000::Svc A_very_long_package_name_001::Svc A_very_long_package_name_002::Svc] table=[Z::Svc A_very_long_package_name_000::Svc A_very_long_package_name_001::Svc]
  suggest_qualified_test.go:31: suggest.Qualified=[...] differs from Table.Qualified=[...]
  ```
- **Verification result:** reproduces and fails as expected.

**Suggested fix direction:** rank/select a bounded best set (e.g. partial top-`scanLimit` by the
`nearest` order) in both paths from a common helper, or increase/remove the pre-ranking lexicographic
truncation in `symbols.FQNsEndingIn` so the ranking key comes first. Add a >200-registration parity
test and an allocation test for `Table.Qualified` over a highly re-exported name.

---

### 6. Low — recorded/unknown document kind is ignored in two metadata/metamodel paths
**Confidence:** confirmed (both sub-cases now reproduced)

**Locations and what / why it matters:**
- **6a — metadata feature metaclass:** `internal/semantic/semantics/annotated_element.go:44-52`.
  `metadataFeatureMetaclass` checks only `Index.DocumentKind(scope.DocName()) == source.KindKerML`;
  a `KindUnknown` extensionless KerML buffer falls through to the SysML `MetadataUsage` metaclass.
  By contrast `isKerMLDoc` (`semantics/implicit.go:706-719`) explicitly falls back to
  `declaresKerML` for `KindUnknown`, and `TestExtensionlessBufferReadsAsKerMLOnlyWhenPurelyKerML`
  asserts that support. Impact: `OwnerAnnotatedElementViolation` (and the metadata-annotation pass)
  judges a KerML metadata feature as if it were a SysML `MetadataUsage`, so invalid annotations are
  silently accepted (in the repro, an annotation restricted to `SysML::MetadataUsage` accepts a
  KerML `MetadataFeature`, whereas the same text in a `.kerml` file correctly reports `Cannot
  annotate MetadataFeature`).
- **6b — metamodel completeness kind:** `internal/semantic/metamodel/evaluator.go:850` and
  `internal/semantic/metamodel/structure_rules.go:1449` use
  `source.KindOf(symbols.DocNameOf(super.Scope)) == source.KindKerML` instead of
  `e.resolver.Index().DocumentKind(...)`, ignoring explicit kinds set by `AddDocumentWithKind` /
  `OpenWithKind` (e.g. notebooks/in-memory buffers with explicit KerML kind). This contradicts
  `semantics/implicit_test.go:254` (`TestKerMLImplicitDefinitionBasesUseRecordedDocumentKind`) and
  `elementDocumentKind` later in the same evaluator (`structure_rules.go:5162-5174`), which does
  use the recorded kind. Impact: `completeSupertypes`/`completeMembers` checks the wrong
  `KindBaseFQNs` set — in the repro, a recorded-KerML `class C` with no library
  `Occurrences::Occurrence` is reported complete instead of incomplete with the missing base reason.

**Reproduction / Evidence:**
- 6a: `review/repros/semantic/metadata_unknown_kind_test.go` (`TestMetadataFeatureMetaclassUsesDeclaredKerMLForUnknownKindDoc`)
  - Command: `go test ./review/repros/semantic -run TestMetadataFeatureMetaclassUsesDeclaredKerMLForUnknownKindDoc -v`
  - Observed failing output:
    ```
    explicit KerML: violation = "MetadataFeature", true
    extensionless KerML buffer: violation = "", false
    extensionless KerML buffer violation = "", false; explicit .kerml = "MetadataFeature", true
    ```
- 6b: `review/repros/semantic/metamodel_document_kind_test.go` (`TestMetamodelCompletenessUsesRecordedDocumentKind`)
  - Command: `go test ./review/repros/semantic -run TestMetamodelCompletenessUsesRecordedDocumentKind -v`
  - Observed failing output:
    ```
    document kind = KerML, source.KindOf(name)=unknown, Property(ok)=true Success=true reason=
    completeMembers treated the KerML class as complete even though its kind base Occurrences::Occurrence is absent (reason=)
    ```
- **Verification result:** both sub-cases reproduce and fail as expected; 6a contrasts an explicit
  `.kerml` document (correct violation) with the same text in a `KindUnknown` buffer (no violation).

**Suggested fix direction:** route all of these through `Index.DocumentKind` plus the existing
`declaresKerML` fallback (or expose a shared `Model.IsKerMLDocument(doc string) bool` helper) so
semantics and metamodel evaluators agree. Add regression tests using `AddDocumentWithKind` with a
non-`.kerml` name or `KindUnknown` pure KerML content.

---

## Coverage and positive observations

**Examined:** all packages under `internal/semantic/**` (full reads of `highlight`, `query`,
`identity`, `naming`, `suggest`; large parts of `resolve` resolver/imports/frames/filter/suggest/
distinguishability; `symbols` index/scope/layer/changes/filter/library cache; `semantics` model,
members, masking, redefinition, multiplicity, conjugation, roles, usage, shape, conformance,
expose, annotations/metadata/documentation, quantities/units; `metamodel` evaluator/structure kind
paths and related tests; spot-checked `tests/{resolve,semantics,suggest,identity,model}`.)

**Commands run:**
- `go test ./internal/semantic/...` (all pass; note `semantics` is the slow package in a loaded tree)
- `go test ./review/repros/semantic -v` (eight reproducer failures, all listed above)
- targeted AST/inspection probes for map-range ordering, `source.Kind` usage, and `OwnerScope` nil safety.

**Positive observations:**
- Resolution and semantic caches consistently use re-entrancy guards and `CutShort`/journaling in
  most places (`DirectSupertypes`, `RedefinedFeatures`, `parametersOf`, inherited-loss walk, etc.);
  cache ownership per document and cross-document dependency invalidation (`frames.go`,
  `shared.go`, `reads.go`) is well designed and tested.
- Import/re-export route handling has careful ordering (sorted docs/packages), private visibility
  handling, element-filter gating, and cycle/plain-region fast paths.
- `suggest.Rank`/`Neighbours`, `naming.Table` (except the pre-ranking truncation above), and most
  semantic collections have deterministic tie-breaks; map iteration found in the semantic layer is
  generally used only for set membership, not result order. One area worth guarding with a
  determinism test is `withUsageBases` (`semantics/model.go:1227-1255`), which iterates the
  `implicitUsageBases` map and can append matching base FQNs in map order when a symbol kind maps
  to multiple usage kinds (e.g. `SymbolCalcUsage` / `SymbolActionUsage`); its output was not shown
  to be observably nondeterministic in a standalone reproducer, so it is noted as a coverage gap
  rather than a confirmed finding.
- Documentation comments are detailed and generally match the implementation; tests are broad,
  including concurrency tests for highlighting/workspace reads and cache lifecycle tests.

**Test/coverage gaps identified from the findings (each now backed by a failing reproducer):**
1. No parity test between `query.MetamodelTypeNameOf`/`IsMetamodelTypeName` and
   `Model.MetaclassOf` across the declaration taxonomy (finding 1).
2. No KerML semantic-token test for lexical kind sensitivity (finding 2).
3. No test that `Quantity.Clone` / coherent conversions preserve `Object`, and no unit-algebra
   test with same-named base units in different packages (findings 3, 4).
4. `TestTableAgreesWithScan` only exercises names with far fewer than `scanLimit` registrations
   (finding 5).
5. No `AddDocumentWithKind`/`KindUnknown` regression test for metadata-feature metaclass or
   metamodel completeness (finding 6).
