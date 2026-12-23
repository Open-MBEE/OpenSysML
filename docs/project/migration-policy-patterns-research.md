# Migration report acceptance: patterns from other tools

**Checked:** 4 December 2026. **Status:** research and recommendations, not an implementation specification or authorization. Five examples were selected for complementary evidence: AWS SCT, AWS DMS, Flyway, Terraform and GCC. These are analogies; none establishes SysML semantic fidelity or user acceptance criteria.

## Conclusion

Keep transformation choices separate from a completed report's acceptance. The verdict-set checker is useful as an acceptance-policy evaluator after a successful migration, and is [supported as that](migration-acceptance-design.md#what-the-checker-promises). Before promoting it to a reusable gate on a detached report, establish report completeness and artifact identity, and decide which omissions users actually need to reject. Structured reasons are the next useful reporting abstraction when verdicts prove too coarse. The evidence does not justify profiles, severity hierarchies, a policy language or configurable mappings now.

## Repository contract when this research was done

This section records the checker as inspected on the date above. [Later changes](#later-changes) lists what has moved since; the design note holds the current contract.

Inspected [the checker](../../scripts/migration-acceptance.py), [its subprocess tests](../../scripts/migration-acceptance-test.py), [the configuration plan](sysml-v1-migration-configuration-plan.md), and [report types](../../internal/translate/migrate/report.go).

- The checker reads JSON without changing migration artifacts. Default rejection is `{unmapped}`; explicit `--reject` occurrences replace that default. Thus `--reject approximated` accepts unmapped entries. This is documented and tested, but deserves a prominent example before release.
- Exit 0 means the selected verdict policy passed, 1 means rejection, and 2 means invalid input/usage. Unknown verdicts, malformed entries and an empty entry list produce 2. Additive unknown object fields are tolerated.
- It checks entry `id`, `kind` and `name` types, but does not establish unique/nonempty IDs, completeness, successful migration, output existence, source identity or correspondence to output bytes. Those are separate proposed contracts, not existing guarantees; valid exporter ID behavior needs investigation before imposing uniqueness requirements.
- The report has four outcomes and explanatory prose, without a schema version or structured reason field. `Unreferenced()` recognizes a note prefix. `skipped` includes routine profile/library/notation content and unreferenced user elements. Layout losses and unresolved portable libraries have separate summaries that the checker does not assess.
- Consequently, an all-skipped nonempty report could pass the default check even when `Report.NothingWritten()` would report that nothing was written; the checker has since refused such a report with exit 2. Acceptance then meant only “no selected verdict occurred.” It does not mean useful output, completeness, equivalence or portability.

## Comparison

| Example | Verified mechanism and boundary | Useful analogy for OpenSysML |
|---|---|---|
| AWS Schema Conversion Tool | Assessment action items identify schema objects requiring manual conversion. Report detail can be limited independently of conversion. | Keep findings tied to source elements; do not gate a truncated display report. |
| AWS Database Migration Service | Task-specific assessments distinguish completed failed validation from execution error and skipped assessment; JSON results are retained per run. | Keep rejection separate from inability to establish acceptance, and record coverage. |
| Flyway | Validation compares available migrations with applied history; SQL error remapping and validation ignore patterns are different controls. | Stable identifiers and explicit defaults help; severity remapping is not a synonym for post-report rejection. |
| Terraform / HCP policy | Machine-readable plans distinguish unknown values and failed planning; saved plans connect review with execution. Policy enforcement is separate from evaluation. | Bind acceptance to exact artifacts; unknown information cannot silently count as success. |
| GCC | Warning groups can be errors, warnings or suppressed; controls have explicit precedence and asymmetric enablement. | A nonblocking finding should remain visible; avoid inheriting a complex override grammar. |

## Primary-source findings

### 1. AWS SCT: actionable conversion findings, with presentation controls

SCT's assessment summarizes conversion work and identifies schema that cannot be automatically converted. Action items navigate to the affected schema object and provide manual-conversion recommendations. This is conversion evidence and remediation guidance, not a documented generic acceptance gate. See [assessment overview](https://docs.aws.amazon.com/SchemaConversionTool/latest/userguide/CHAP_AssessmentReport.html) and [action items](https://docs.aws.amazon.com/SchemaConversionTool/latest/userguide/CHAP_AssessmentReport.ActionItems.html).

The report can include only the first five occurrences of each action-item type, or all occurrences, and can limit listed analyzed SQL files. These settings control report detail; the page does not say they change conversion or approve omitted findings. See [assessment report configuration](https://docs.aws.amazon.com/SchemaConversionTool/latest/userguide/CHAP_AssessmentReport.Configure.html).

**Inference:** machine acceptance must consume a complete ledger, independently of human display limits. No stable action-code compatibility, report schema-version guarantee or artifact digest contract was established from these pages.

### 2. AWS DMS: assessment result and assessment failure are different

DMS selects available checks from task configuration; all available checks are selected by default. Enabling assessment when creating a task disables automatic task startup, with manual startup afterward. Individual results distinguish `failed` (check completed but validation failed), `error` (check did not complete), `skipped`, and other lifecycle states. Reports include `summary.json` plus named individual-assessment JSON files, such as `unsupported-data-types-in-source.json`, retained under the assessment run. See [assessment selection, statuses and JSON results](https://docs.aws.amazon.com/dms/latest/userguide/CHAP_Tasks.PremigrationAssessmentRuns.html).

**Inference:** evaluate both findings and whether the expected assessment completed. Run/task association is useful provenance, but does not establish cryptographic binding to transformed artifacts. DMS does not prove that OpenSysML should block on every skipped model element: a skipped assessment and a skipped source element have different meanings. No configurable severity remapping or waiver contract was verified here.

### 3. Flyway: do not conflate validation, SQL severity and exceptions

`validate` compares available migrations against applied history, including names, types and checksums; SQL migrations use CRC32. JSON reports expose success and invalid migrations. This detects migration-history inconsistency, not semantic preservation. See [Validate](https://documentation.red-gate.com/flyway/reference/commands/validate). Named failures include `CHECKSUM_MISMATCH` and `TYPE_MISMATCH`; [validation error codes](https://documentation.red-gate.com/fd/validate-error-codes-287015530.html) identify remediation.

`errorOverrides` matches SQL state and vendor error code and changes diagnostic handling to debug/info/warning/error; its default is an empty array. It is SQL error handling, not a documented override for arbitrary validation findings. See [errorOverrides](https://documentation.red-gate.com/fd/flyway-error-overrides-setting-277578996.html).

A separate `ignoreMigrationPatterns` setting excludes migration type/status combinations during validation and repair, with only missing migrations ignored during repair. Its default is `*:future`, which can be cleared explicitly. See [ignoreMigrationPatterns](https://documentation.red-gate.com/fd/flyway-ignore-migration-patterns-setting-277579002.html).

**Inference:** retain factual outcomes while changing acceptance separately. Checksums detect content drift; they do not certify correctness. Broad wildcard exceptions and multiple configuration sources are unnecessary for the present checker.

### 4. Terraform: versioned evidence, unknowns and an exact reviewed artifact

Terraform's JSON format defines compatible minor additions and rejection of unsupported major versions. Plans distinguish `applyable`, `complete` and `errored`; unknown planned values have explicit representations. These are distinct from an empty change list. See [JSON format, Plan Representation and Change Representation](https://developer.hashicorp.com/terraform/internals/json-format).

A saved binary plan contains configuration, planned values and options and can be passed to apply. JSON is an inspection representation of that plan, not itself the executable plan. See [plan's `-out` option](https://developer.hashicorp.com/terraform/cli/commands/plan#out-filename).

HCP policy separately controls enforcement. OPA integration offers an override setting for permitted users; Sentinel has its own enforcement levels. These are host workflow semantics, not inherent properties of JSON or OPA. See [policy sets and enforcement levels](https://developer.hashicorp.com/terraform/enterprise/policy-enforcement/manage-policy-sets).

**Inference:** bind a migration decision to the bytes reviewed and record unresolved information explicitly. Do not import HCP's authority model or policy runtime. The sources establish saved-plan workflow binding, not a universal signing requirement.

### 5. GCC: promotion, demotion and suppression differ

`-Werror` promotes warnings; `-Wno-error=foo` exempts a warning group from promotion while leaving it a warning. `-Werror=foo` also enables that warning; the negative form does not. Specific options outrank broad options, and equally specific options use the last occurrence. Unknown positive warning options error; unknown `-Wno-` options can remain silent unless another diagnostic occurs. See [Warning Options](https://gcc.gnu.org/onlinedocs/gcc/Warning-Options.html).

**Inference:** allowing a reported approximation should not erase it or relabel it mapped. GCC's compatibility exception for unknown negative switches would be a poor default for misspelled acceptance criteria. Warning selection can alter which evidence exists, so this is only a diagnostic-control analogy, not proof of transformation independence.

## Minimum abstractions now and later

These are recommendations derived from the comparison and repository inspection, not product requirements established by users.

| Timing | Minimum decision | Reason |
|---|---|---|
| Now | Keep the explicit rejected-verdict set, effective-policy output and 0/1/2 distinction. Document replacement semantics and that the default permits approximation. | Existing behavior supports discovering actual rejection needs without transformation knobs. |
| Now, before any production gate claim | Define whether useful output and complete migration are prerequisites. Until verifiable, retain the documented fresh-directory workflow and require successful migration before checking. | A well-formed report alone cannot establish either prerequisite. |
| First shared report contract | Introduce a report format version and explicit compatibility rules; record producer version and effective transformation options. | Consumers need to recognize incompatible evidence. Versioning must be introduced in the producer and consumer together. |
| When detached acceptance is needed | Bind the report to source and output digests, including relevant layout inputs, libraries and generated images; bind the decision to report bytes and effective acceptance settings. | Names and timestamps alone do not detect swapped/stale artifacts. Digests detect mismatch, not authenticity. No signing service is proposed. |
| When verdicts are insufficient | Add structured, documented reason IDs beside unchanged human notes; classify benign skips versus omitted user content. Decide whether one entry can require multiple reasons. | Avoid parsing prose or adding misleading severity labels. Unknown policy reason names should error; unknown evidence reasons must not satisfy a reason-specific assertion silently. |
| Defer | Profiles, severity overrides, per-element waivers, config-file precedence, policy DSL/OPA, custom semantic mappings and thresholds. | No demonstrated team use case requires these interactions. |

If exceptions become necessary, first require a real rejected example. A possible later design is an exact source-element/reason exception bound to an artifact, with rationale and expiry, recorded as accepted-by-exception without deleting the finding. Unused, expired or ambiguous exceptions should fail validation. This is a proposed contract, not a feature verified across the tools above.

## Concrete verification contract for a later implementation

1. **Existing policy:** preserve default rejection and explicit replacement; test every verdict alone and mixed, duplicate flags, counts and rejected IDs. Explicitly test that `--reject approximated` permits unmapped and that an all-skipped report is refused as invalid (exit 2) under every policy. Any change to those behaviors requires an intentional contract decision.
2. **Input validity:** malformed/truncated JSON, wrong field types, empty entries and unknown verdicts return 2, distinct from rejection. Verify additive metadata is tolerated. If versioning is added, test supported minor additions, unsupported majors and a deliberate legacy-report policy.
3. **Evidence integrity:** test failed migration with a stale prior report, missing output, swapped source/output and a one-byte artifact change. A future bound gate must refuse these; the current script cannot detect them. Cover image and portable-library artifacts, not only notation.
4. **Reason coverage:** distinguish profile skip, unreferenced user content, unsupported semantic construct, strict-mode geometry omission and library not inlined. Translate the same human note differently without changing a structured-reason decision. Unknown reasons and incomplete assessments must follow explicit contracts.
5. **Transformation independence:** run a fully mapped minimal Block and a real lossy fixture through default, strict, portable and combined modes. Hash notation, report and auxiliary files before/after acceptance. Policies may change the decision only; migration modes may legitimately change artifacts and findings.
6. **Operational result:** retain evidence on rejection and invalid assessment; include effective policy and producer/format provenance in any future machine decision output. Test deterministic ordering and read-only behavior. If exceptions are later added, test exact match, stale binding, expiry and visible original findings.

## Limits and validation

Research used first-party online documentation and Context7 lookups for Flyway, Terraform and GCC. Product pages are live documentation rather than pinned executable behavior; licensing/edition availability and undocumented error precedence were not tested. AWS SCT and DMS are separate products within one vendor, so these five examples are not five independent ecosystems. Microsoft and Liquibase were not added because the selected examples already cover conversion findings, assessment completeness, validation exceptions, artifact review and diagnostic controls.

No external products, real SysML migration fixtures, Go gates or target-tool compatibility checks were run. The existing Python subprocess suite was run during this research; its result is reported with the delivery. Proposed tests above are not claimed as passing. This work changes only this research note and does not establish team acceptance criteria, completeness of the current ledger or semantic equivalence.

## Later changes

The subsequent branch implementation extracts a side-effect-free evaluator and returns invalid assessment for reports with no mapped or approximated entries. The all-skipped acceptance behavior described above was the research starting point and is no longer current. The checker's Python tests cover these changes; report completeness, migration success and artifact matching remain unverified.

The checker is since supported as an acceptance-policy evaluator over a fixed set of report fields, as the [design note](migration-acceptance-design.md#what-the-checker-promises) states. Of the recommendations above for a detached gate, the report format version and the binding of the report to the input, model and image digests are since implemented, as are opt-in rejection of layout loss and validation of the model by `sysml`. Binding the decision to the report bytes and policy, and the results file to the run, remain open.
