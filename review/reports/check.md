# Review report: Validation / check layer (`internal/check/**`)

Scope: `internal/check/**` (`codes`, `edit`, `passes`, `workspace`) and tests under `tests/diagnostics`, `tests/testdata/passes`, plus compliance-related checks. All findings below are **confirmed**; none are suspected. Findings 1–5 are behavioural defects with runnable reproducers that are expected to **fail** while the defect exists. Findings 6–9 are test/coverage gaps, each with a deterministic static-evidence script that exits 0 and prints what is missing. Reproducers live under `review/repros/check/`; run all commands from the repository root.

---

## Finding 1 — `invocation-ambiguous` is emitted as an error but registered/documented as a warning

- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/check/codes/table_type.go:115` (registry); `internal/check/passes/typecheck_expr.go:969-981` (emitter); `docs/reference/diagnostics.md:518`
- **What happens:** The registry entry declares `invocation-ambiguous` with `Severity: "warning"`. For a genuine tie between incomparable overload candidates, `inferInvocation` builds `diag.Diagnostic` with `Severity: diag.SeverityError` (`typecheck_expr.go:970`), and only changes it to `SeverityWarning` in the `sel.Undetermined` branch (`typecheck_expr.go:978`).
- **Impact / why it matters:** A genuine tie is a blocking error in validation and in `Analyze`/`Registry.Run`, so it gates later tiers and makes a workspace/model invalid. Meanwhile `codes.Lookup`, `sysml -explain invocation-ambiguous`, the LSP code description, the MCP catalogue and the generated diagnostics reference all advertise a warning. `codes.Entry.Severity` (`internal/check/codes/codes.go:58-61`) states that a code reported at both severities is listed at the more severe (`error`), so the registry violates its own contract. Clients that rely on severity from the registry (filters, diagnostics list styling, documentation) disagree with what the checker returns. Existing tests assert both severities intentionally (`invocation_test.go:48-56`, `:221-238`, `:423-452`), confirming the catalogue is stale.
- **Reproduction / Evidence pointer:** `review/repros/check/severity_mismatch/` — run:

      go test ./review/repros/check/severity_mismatch -run TestInvocationAmbiguousSeverityMismatch -v

- **Expected failing output (observed):**

      === RUN   TestInvocationAmbiguousSeverityMismatch
          repro_test.go:61: invocation-ambiguous: emitted error but registry/documentation says warning
      --- FAIL: TestInvocationAmbiguousSeverityMismatch (0.02s)

- **Verification result:** Ran; exits 1 as expected, printing the mismatch above. Model used: two calc overloads `A::pick(Integer, Real)` / `B::pick(Real, Integer)` called as `pick(1, 2)` inside `C :> A, B`, which produces one `invocation-ambiguous` diagnostic with `Severity: error`.
- **Suggested fix:** Set `Severity: "error"` in `table_type.go:115` and distinguish the blocking tie from the run-time-settled `undetermined` warning in the Meaning (or split into a family if one summary is insufficient). Regenerate `docs/reference/diagnostics.md` with `make diagnostics-catalogue` and update any documentation/compliance rows claiming warning.

---

## Finding 2 — `succession-order-cycle` is emitted as a warning but registered/documented as an error

- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/check/codes/table_constraint.go:797` (registry); `internal/check/passes/behavior_order.go:54-58` (emitter); `docs/reference/diagnostics.md:1049`
- **What happens:** `BehaviorOrderPass` emits `succession-order-cycle` with `Severity: diag.SeverityWarning` and message `"the succession orders performances in a cycle"`. The registry entry declares `Severity: "error"`. Existing `behavior_order_test.go:104-116` explicitly asserts `diag.SeverityWarning`, and `docs/project/behavior-semantic-oracle.md:2352` says "validation warns with the same code".
- **Impact / why it matters:** Single, stable severity mismatch. Every registry-driven surface (`sysml -explain`, generated diagnostics catalogue, severity filtering, LSP/MCP metadata) reports `error` for a diagnostic that is in fact a non-blocking warning, so a user or client treating documented errors as fatal will reject models the validator accepts, and a downstream gate that filters warnings will miss these cycles.
- **Reproduction / Evidence pointer:** `review/repros/check/severity_mismatch/` — run:

      go test ./review/repros/check/severity_mismatch -run TestSuccessionOrderCycleSeverityMismatch -v

- **Expected failing output (observed):**

      === RUN   TestSuccessionOrderCycleSeverityMismatch
          repro_test.go:49: succession-order-cycle: emitted warning but registry/documentation says error
      --- FAIL: TestSuccessionOrderCycleSeverityMismatch (0.21s)

- **Verification result:** Ran; exits 1 as expected, printing the mismatch above. The model defines `Base` with `action a; action b; first a then b;` and `Derived :> Base` redefining both with `first b then a;`, which emits `succession-order-cycle` diagnostics with warning severity.
- **Suggested fix:** Change `table_constraint.go:797` to `Severity: "warning"` to match the emitter, its test, and the semantic-oracle note; if an error is genuinely intended instead, change `behavior_order.go:54` and the test in the same commit. Regenerate the catalogue (`make diagnostics-catalogue`/`make diagnostics-check`) and update docs figures if needed.

---

## Finding 3 — Edit validation refuses a rename on an already-invalid model because diagnostic messages embed the renamed symbol name

- **Severity:** Medium
- **Confidence:** confirmed
- **Location:** `internal/check/edit/validate.go:180-199` (`introduced`/`diagKey`), called from `validate.go:124-130`
- **What happens:** `validate` decides whether an edit introduced a validation error by comparing before/after diagnostics keyed only by `Source + Code + Message` (`diagKey` at `validate.go:197-198`), deliberately ignoring spans because splices move offsets. Several validation messages embed the declared symbol's name (e.g. `specialization-cycle` in `constraint.go:173`: `"%s participates in a specialization cycle"`; also `multiplicity-range` at `constraint.go:348`, `port-conjugation`, `disjoint-feature-types`, etc.). Renaming such an element in a model that already has that error changes the pre-existing diagnostic's message (`A participates ...` → `C participates ...`), so `introduced` counts it as newly introduced and refuses the edit with `FailureResultInvalid`.
- **Impact / why it matters:** An edit that leaves the model with exactly the same errors it already had is rejected. Worse, this blocks renames/repairs in partially-broken models — precisely the scenario `validate.go:111-118` and tests like `TestPreExistingErrorsDoNotRefuseAnEdit` (`edit_test.go:701-718`) intend to support. The edit service becomes unusable for fixing names in any model with a name-bearing validation diagnostic.
- **Reproduction / Evidence pointer:** `review/repros/check/edit_rename_message_identity/` — run:

      go test ./review/repros/check/edit_rename_message_identity -v

- **Expected failing output (observed):**

      === RUN   TestRenameOnModelWithNamedDiagnostic
          repro_test.go:36: reported as introduced: specialization-cycle: C participates in a specialization cycle
          repro_test.go:39: rename refused on an already-invalid model: the edited model is not valid: C participates in a specialization cycle
      --- FAIL: TestRenameOnModelWithNamedDiagnostic (0.03s)

- **Verification result:** Ran; exits 1 as expected. Source `package P { part def A :> B; part def B :> A; }` has two pre-existing `specialization-cycle` errors (`A ...`, `B ...`); `edit.Rename("P::A", "C")` is refused though the resulting source `package P { part def C :> B; part def B :> C; }` still has exactly the same two cycle errors (`C ...`, `B ...`).
- **Suggested fix:** Make diagnostic identity rename-aware: for `OpRename`, normalize the baseline messages by substituting the old name with the new name before comparison, or key diagnostics by `(Source, Code, normalized message, anchor relative to a declaration translated through the splices)` rather than raw message+absolute offset. Add a regression test renaming a declaration that already carries a name-bearing diagnostic (e.g. `specialization-cycle`) and verify the edit is accepted with unchanged error count.

---

## Finding 4 — Grouped `library-declared-twice` finding is attached to one file but lists packages from other files; its documented "removing it resolves the finding" contract is false

- **Severity:** Low
- **Confidence:** confirmed
- **Location:** `internal/check/workspace/duplicate_library.go:25-35` (`Finding.Document` contract), `:128-179` (`group`); existing test `internal/check/workspace/duplicate_library_test.go:97-122` (`TestDuplicateLibrariesGroupsATreeDeclaredTwice`)
- **What happens:** `Finding.Document` is documented as "the document the diagnostic is reported in: the one holding the declaration references do not resolve to, where removing or renaming it resolves the finding. Its span lies in that document's text." For duplicates spread across files in one tree, `group` merges all duplicates of a tree pair into a single `Finding` (`duplicate_library.go:128-146`), attaches it to the lexicographically smallest shadowed document (`:141-142`, `:162`), takes the span of that document's one package (`:157-159`), but stores every package name from every shadowed file in `Packages` and the message (`message()` at `:193-204`). Removing the flagged file leaves another finding on the remaining file(s), so an editor/client offering "remove this file" or expecting one actionable document per finding is misled. The existing test locks in the grouping, including `Packages` listing `Colors`/`Fonts` declared in `sub/Colors.sysml` and `sub/Fonts.sysml` while the finding is on `vendor/lib/Shapes.sysml`.
- **Impact / why it matters:** Contradicts the type's own contract and can misdirect automated fixes or users: deleting the named file does not clear the warning; the span highlights a package in one file while the message reports several packages spanning multiple files.
- **Reproduction / Evidence pointer:** `review/repros/check/duplicate_library_grouped_document/` — run:

      go test ./review/repros/check/duplicate_library_grouped_document -v

- **Expected failing output (observed, abbreviated):**

      === RUN   TestDuplicateLibraryGroupedAcrossFiles
          repro_test.go:20: finding attached to /ws/used/P.sysml (span {Offset:16 Len:1}) listing packages [P Q]: library packages P, Q are declared both under /ws/used and under /ws/copy; ...
          repro_test.go:22: finding on /ws/used/P.sysml lists 2 packages [P Q] although the document declares one
          repro_test.go:26: removing the flagged document /ws/used/P.sysml did not resolve the finding: 1 finding(s) remain: [{Document:/ws/used/Q.sysml ... Packages:[Q] ...}]
      --- FAIL: TestDuplicateLibraryGroupedAcrossFiles (0.01s)

- **Verification result:** Ran; exits 1 as expected with both wrong behaviours above. Workspace opens `/ws/used/{P,Q}.sysml` and `/ws/copy/{P,Q}.sysml`; `WorkspaceFindings()` returns one grouped finding on `/ws/used/P.sysml` with `Packages: [P Q]`; `ws.Remove("/ws/used/P.sysml")` leaves one finding on `/ws/used/Q.sysml`.
- **Suggested fix:** Either emit one finding per shadowed document (group only that document's packages; keep tree-level wording if desired), or keep the single tree-level finding but make its attachment/contract explicit (attach to the shadowed tree/workspace rather than one document and update `Finding.Document`/clients accordingly). If grouping remains, state in the message and contract that all copies under the shadowed tree must be removed, not just the attached document.

---

## Finding 5 — `Registry.Run` does not gate document-scoped higher-tier passes on blocking `ctx.ParseDiagnostics` unless `SyntaxPass` is registered

- **Severity:** Low
- **Confidence:** confirmed
- **Location:** `internal/check/passes/registry.go:50-60` (initialization vs loop), `registry.go:44-50` and `pass.go:15-19` (documented tier contract)
- **What happens:** `Registry.Run` initializes `byLevel[LevelSyntax] = blockingSpans(ctx.ParseDiagnostics)` for per-element failure spans, but leaves `failed := false` and `failedLevel` unset (`registry.go:52-56`). The skip condition `if failed && p.Level() > failedLevel && !elementScoped` (`:60`) therefore only applies after a *registered* pass returns a blocking diagnostic — in practice `SyntaxPass`. A custom registry made with `NewRegistry()` that registers a document-scoped `LevelType`/`LevelConstraint` pass without `SyntaxPass` runs that pass even though the context carries blocking parse diagnostics.
- **Impact / why it matters:** Violates the documented tiered architecture ("A pass whose subject is the document is skipped once a strictly lower level emitted a blocking diagnostic") for any caller composing a custom registry (the API is exported and used in tests/benchmarks). Production `Analyze` is unaffected only because `DefaultRegistry` happens to list `SyntaxPass` first, which is fragile.
- **Reproduction / Evidence pointer:** `review/repros/check/registry_parse_gate/` — run:

      go test ./review/repros/check/registry_parse_gate -v

- **Expected failing output (observed):**

      === RUN   TestRegistryRunsDocumentPassDespiteParseErrorsWithoutSyntaxPass
          repro_test.go:26: diagnostic: late: ran despite parse error
          repro_test.go:29: document-scoped LevelType pass ran despite blocking parse errors on the context (no SyntaxPass registered): [{Severity:error Span:{Offset:0 Len:0} Message:ran despite parse error Code: Source:late Fixes:[] Notation:false}]
      --- FAIL: TestRegistryRunsDocumentPassDespiteParseErrorsWithoutSyntaxPass (0.00s)

- **Verification result:** Ran; exits 1 as expected. A `passes.NewRegistry()` with one document-scoped `LevelType` stub, given `passes.NewContext("t.sysml", nil, []diag.Diagnostic{{Severity: error, Span: {0,2}, ...}})`, runs the stub and returns its diagnostic.
- **Suggested fix:** After seeding `byLevel[LevelSyntax]` from `ctx.ParseDiagnostics`, set `failed = true; failedLevel = LevelSyntax` when those diagnostics contain any blocking span. Keep `byLevel` seeding for per-element `DownstreamSpan` gating. Add a registry test combining non-nil `ParseDiagnostics` with a document-scoped higher-tier pass and no `SyntaxPass`.

---

## Finding 6 — Coverage gap: the diagnostics sweep does not compare emitted severity with the registry

- **Severity:** Info
- **Confidence:** confirmed
- **Location:** `tests/diagnostics/codes_test.go:27-30, 55-63, 118-155`; `internal/check/codes/catalogue_test.go:20-40`
- **What happens:** `TestEveryEmittedCodeIsRegistered` records the first emission's `Severity` in `emission.severity` (`codes_test.go:29, 61`) and logs it (`:126`), but never compares it against `codes.Lookup(...).Severity` / `Entry.Severity`. The catalogue drift test (`catalogue_test.go:20-40`) only compares `docs/reference/diagnostics.md` against the same registry, so both sides can carry the same wrong severity and still pass.
- **Impact / why it matters:** This gap is why findings 1 and 2 (`invocation-ambiguous`, `succession-order-cycle`) survived: a test with a green suite still advertises wrong severities. It also leaves future registry/emitter severity drift unguarded.
- **Reproduction / Evidence pointer:** `review/repros/check/coverage_codes_severity_gate/check.sh` — run:

      ./review/repros/check/coverage_codes_severity_gate/check.sh

  The script prints the only `severity` occurrences in `tests/diagnostics/codes_test.go` (assignment + log, no registry comparison), confirms no `codes.Lookup(...).Severity`/`entry.Severity` comparison exists, shows the catalogue test compares docs-to-registry only, and runs the existing `internal/check/codes` tests, which pass despite findings 1–2. Findings 1–2 repros (`../severity_mismatch`) are the executable demonstration of the missed defect.
- **Expected wrong/evidence output (observed):** script prints lines 29/61/126 of `codes_test.go`, then `(no match)` for the registry comparison grep, and `ok github.com/Open-MBEE/OpenSysML/internal/check/codes 0.010s`; exit 0.
- **Verification result:** Ran; exit 0, printed the evidence above. The two mismatches are separately confirmed by failing tests in `review/repros/check/severity_mismatch`.
- **Suggested fix:** In the diagnostics sweep, compare each emitted diagnostic's severity with `codes.Lookup(d.Code)` (using `MemberSeverity` for families) and add a dedicated test asserting every code's observed severity set matches the registry's declared `Severity`/`KindSeverities`. Extend `codes` tests to assert cross-checks against actual emitter constants where feasible.

---

## Finding 7 — Coverage gap: edit tests never exercise a rename when an existing diagnostic message embeds the renamed symbol

- **Severity:** Info
- **Confidence:** confirmed
- **Location:** `internal/check/edit/edit_test.go:701-760`, `validate_test.go`, `w6g4_rename_references_test.go`; blind spot exercised by Finding 3 at `internal/check/edit/validate.go:180-199`
- **What happens:** The already-invalid-model edit tests cover only `SetValue` on a model with a name-resolution error whose message (`unresolved reference: Missing::Type`) does not embed the edited declaration's name (`TestPreExistingErrorsDoNotRefuseAnEdit`, `edit_test.go:701-718`; parse-error variants at `:720-760`). No edit test uses a name-bearing diagnostic such as `specialization-cycle` with an `OpRename`.
- **Impact / why it matters:** The suite's "pre-existing errors do not refuse an edit" guarantee is tested only for errors whose messages are invariant under the edit, so Finding 3 and similar message-changing edits remain untested.
- **Reproduction / Evidence pointer:** `review/repros/check/coverage_edit_rename_gap/check.sh` — run:

      ./review/repros/check/coverage_edit_rename_gap/check.sh

  The script lists the existing already-invalid edit tests, prints `TestPreExistingErrorsDoNotRefuseAnEdit` showing it is a `SetValue` edit, and greps `internal/check/edit/*_test.go` for `specialization-cycle` showing no match. Finding 3's reproducer (`../edit_rename_message_identity`) is the executable demonstration.
- **Expected wrong/evidence output (observed):** script prints the three test names (lines 703/721/745), the value-edit fixture, `(no match)` for `specialization-cycle`, and exit 0.
- **Verification result:** Ran; exit 0, printed the evidence above. `edit_rename_message_identity` fails as expected.
- **Suggested fix:** Add a regression test in `internal/check/edit` renaming a declaration in a model carrying a name-bearing diagnostic (e.g. `specialization-cycle`) and asserting the edit succeeds; extend coverage of pre-existing parse errors plus renames.

---

## Finding 8 — Coverage gap: no test checks that removing the flagged document resolves a grouped `library-declared-twice` finding

- **Severity:** Info
- **Confidence:** confirmed
- **Location:** `internal/check/workspace/duplicate_library_test.go:97-122` (`TestDuplicateLibrariesGroupsATreeDeclaredTwice`); contract at `internal/check/workspace/duplicate_library.go:26-29`; only `ws.Remove` use at `duplicate_library_test.go:67` (single-file case)
- **What happens:** The multi-file grouping test checks `Document`, `Used`, `Packages`, and the message, but never removes `f.Document` or asserts the finding disappears. The only workspace test that calls `ws.Remove` is `TestDuplicateLibrariesReportsAUserLibraryDeclaredTwice` in the single-file case.
- **Impact / why it matters:** This gap is why Finding 4's false `Finding.Document` contract ("where removing or renaming it resolves the finding") passes CI. A client relying on that contract will believe deleting the flagged file resolves a grouped finding when it does not.
- **Reproduction / Evidence pointer:** `review/repros/check/coverage_workspace_contract_gap/check.sh` — run:

      ./review/repros/check/coverage_workspace_contract_gap/check.sh

  The script prints the `Finding.Document` contract, the grouped multi-file test body showing no removal assertion, and `grep -n "ws.Remove" internal/check/workspace/*_test.go` showing only the single-file case at line 67. Finding 4's reproducer (`../duplicate_library_grouped_document`) is the executable demonstration.
- **Expected wrong/evidence output (observed):** script prints doc-comment lines 24-35, test lines 112-122 ending without any `Remove`, and `internal/check/workspace/duplicate_library_test.go:67: ws.Remove("/ws/b.sysml")`; exit 0.
- **Verification result:** Ran; exit 0, printed the evidence above. `duplicate_library_grouped_document` fails as expected.
- **Suggested fix:** Add a multi-file test that removes the flagged document and asserts either the finding disappears (if per-file findings are adopted) or the remaining finding names the remaining file/package (if tree-level grouping is kept, align the contract and test accordingly).

---

## Finding 9 — Coverage gap: no registry test runs a document-scoped higher-tier pass with `ctx.ParseDiagnostics` and a registry lacking `SyntaxPass`

- **Severity:** Info
- **Confidence:** confirmed
- **Location:** `internal/check/passes/registry_test.go:36-47, 115-123`; defect at `internal/check/passes/registry.go:50-60`
- **What happens:** `TestRegistrySkipsHigherLevelAfterError` registers a `LevelSyntax` stub returning an error, not parse diagnostics on the context. `TestRegistryGatesOnParseFailure` uses parse diagnostics but registers only `subjectPass`, which is `ElementScoped` (`registry_test.go:115-123`), so the documented skip of document-scoped passes is never tested against `ctx.ParseDiagnostics`.
- **Impact / why it matters:** This gap let Finding 5's `failed=false` initialization pass CI; any custom registry missing `SyntaxPass` runs higher-tier document passes on parse-failing documents.
- **Reproduction / Evidence pointer:** `review/repros/check/coverage_registry_parse_gate_gap/check.sh` — run:

      ./review/repros/check/coverage_registry_parse_gate_gap/check.sh

  The script prints `TestRegistryGatesOnParseFailure` (only element-scoped pass), `TestRegistrySkipsHigherLevelAfterError` (syntax stub instead of parse diagnostics), lists all `NewRegistry` uses in `registry_test.go`, and notes none combines non-nil `ParseDiagnostics` with a document-scoped `LevelType+` pass. Finding 5's reproducer (`../registry_parse_gate`) is the executable demonstration.
- **Expected wrong/evidence output (observed):** script prints both test bodies and the 8 `NewRegistry` line numbers (`24, 37, 54, 88, 105, 118, 126, 149`), exit 0.
- **Verification result:** Ran; exit 0, printed the evidence above. `registry_parse_gate` fails as expected.
- **Suggested fix:** Add a `registry_test.go` case with `NewRegistry()` + document-scoped `LevelType` stub + non-nil blocking `ctx.ParseDiagnostics` and assert no diagnostics; keep the element-scoped parse-failure test as the complementary per-element contract.

---

## Coverage summary

**Areas examined:** `internal/check/codes/**` (registry, families, catalogue drift test); `internal/check/passes/kit` (`pass.go`, `registry.go`, `gathers.go`, `walker.go`, `symbols.go`); `internal/check/passes/analyze.go` and the full `DefaultRegistry` pass list, level/`ElementScoped` markers, gating helpers (`DownstreamOfFailure`, `DownstreamSpan`, `DownstreamAnchoredIn`); syntax/name-resolution/conformance passes; type checker and expression/operator checks; constraint checker and W8/W9/W10/W11/NPR/MOSA/OOSEM/HDBK passes sampled in detail; lints (`lints.go`, signal/deferred-keeper lints, rounded-real); `internal/check/edit` (`edit.go`, `validate.go`, `rename.go`, `rename_conflict.go`, `delete.go`, `move.go`, `add.go`, `documentation.go`, `comment.go`, `deferred.go`, `segments.go`, `errors.go`, `verify.go`); `internal/check/workspace`; `tests/diagnostics`, `tests/testdata/passes` goldens and check/pass tests.

**Commands run:** `go test ./internal/check/... ./tests/diagnostics/...` (package `passes` hit my 10-minute wall-clock timeout under heavy parallel load from other test processes; stack was in `workspace/libs` record loading; other check subpackages passed; not reproduced as an isolation hang); `go test ./review/repros/check/...` and each repro/script individually; temporary probes in tracked packages were removed and all review artifacts live under `review/`.

**Reproducer inventory and verification:**
- `review/repros/check/severity_mismatch` — two tests, both fail as expected (Findings 1, 2).
- `review/repros/check/edit_rename_message_identity` — fails as expected (Finding 3).
- `review/repros/check/duplicate_library_grouped_document` — fails as expected (Finding 4).
- `review/repros/check/registry_parse_gate` — fails as expected (Finding 5).
- `review/repros/check/coverage_codes_severity_gate/check.sh` — exits 0 printing static gap evidence (Finding 6).
- `review/repros/check/coverage_edit_rename_gap/check.sh` — exits 0 printing static gap evidence (Finding 7).
- `review/repros/check/coverage_workspace_contract_gap/check.sh` — exits 0 printing static gap evidence (Finding 8).
- `review/repros/check/coverage_registry_parse_gate_gap/check.sh` — exits 0 printing static gap evidence (Finding 9).

**Positive observations:** tier architecture is clean and documented; `DefaultRegistry` registers `SyntaxPass` first and element-scoped gating works as tested; diagnostics are deterministically sorted by offset/source/message with stable pass order; `Gathers` uses sorted map keys and locking for shared workspace state; `edit` has a `TestMain` differential observer comparing segment/batch application against sequential application and a thorough cross-document/overlapping-splice test suite; `edit` refuses edits that introduce parse/validation errors in the cases tested; `codes` has a strong catalogue drift gate and well-formedness tests; lints are consistently opt-in/disable-able by code.
