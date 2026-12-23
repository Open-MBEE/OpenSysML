# SysML v1 migration configuration: research and plan

**Status:** proposal; no implementation authorized by this document.
**Research checked:** 4 December 2026.
**Scope:** the smallest useful configuration surface derived from existing migration decisions. Team requirements have not yet been established.

## Recommendation

Keep the existing migration behavior and its existing output controls. First make their effects and limitations explicit, then use representative team models to discover whether one additional control is needed. Do not start with a configuration framework, named team profiles, per-mapping switches, or a mapping language.

The initial surface should remain the existing `Strict`, `Portable`, layout input and image-base input, with clearer documentation and reproducible reporting. These are implementation choices already present, not evidence that teams want additional knobs. If discovery establishes a need to reject lossy migrations, the first new option should be one acceptance check over the completed report, separate from transformation semantics. Do not add it before establishing what losses users actually need to reject.

## Source authority and verified findings

### Normative transformation specification

The requested [OMG SysML 2.0 Part 2 PDF](https://www.omg.org/spec/SysML/2.0/Transformation/PDF) currently identifies itself as `formal/2026-03-03`, dated September 2025. Page references below use printed page numbers; PDF viewer pages are also given because the front matter offsets them.

- **Clause 1, p. 1 (PDF page 33):** defines semantic translation from SysML v1.7 to v2.0; it does not establish conformance for every earlier exporter dialect.
- **Clause 2, p. 3 (PDF page 35):** conformance requires the source and target abstract syntaxes and the specified transformation. XMI import and KerML interchange export are recommended, not mandatory. Partial conformance can identify a mapping subset, with dependencies respected. SysML v2 conformance alone does not require this transformation.
- **Clause 6.1, p. 11 (PDF page 43):** directional mappings compute target properties through OCL; execution order is left to implementations.
- **Clauses 7.1–7.2.1, p. 13 (PDF page 45):** distinguish reusable foundations, mappings and factories; unique and main mappings constrain target creation.

These provisions do not establish a general right to change mapping meanings and retain an unchanged conformance claim. Our inference: configurable packaging and acceptance are safer starting points than alternate semantic mappings.

The PDF was read through the OMG endpoint; the conformance and mapping-approach pages were also rendered for verification. No draft issue-tracker proposal was substituted for the published specification.

### Transition guidance: recommendations, not transformation requirements

The [OMG-hosted transition planning outline](https://www.omgwiki.org/MBSE/doku.php?id=mbse:sysml_v2_transition:sysml_v1_to_sysml_v2_transition_guidance), §1, explicitly invites tailoring. Sections 2.2–2.3 recommend incremental infrastructure, coexistence and pilots with metrics; §2.4.2 addresses evaluating customizations; §2.5 addresses conversion suitability and partial migration. These support investigating team needs before expanding configuration.

The [OMG-hosted model conversion approach](https://www.omgwiki.org/MBSE/doku.php?id=mbse:sysml_v2_transition:model_conversion_approach), **Steps 1–4**, separates preparation, transformation, post-processing and validation against source intent. Its **Other Considerations, items 2–3**, recommend incremental conversion and describe a one-way transformation. This supports keeping optional restructuring outside the core translation.

Attribution matters: these wiki pages identify the INCOSE SysML v1 to SysML v2 Transition Guidance Activity Team and acknowledge material derived from OUSD/OUSW R&E. They are community guidance hosted on the OMG wiki, not additional normative OMG conformance clauses. The planning page was directly readable; the conversion page's direct open failed, but the search tool retrieved its first-party indexed text. Its headings, rather than invented page numbers, are the locators here.

The [transition FAQ](https://www.omgwiki.org/MBSE/doku.php?id=mbse:sysml_v2_transition:frequently_asked_question_faq_s), §§5.2–5.6, reinforces the distinction between a conversion process and its transformation step, and recommends diagnostics and manual comparison. None of these sources prescribes OpenSysML option names, a configuration file, loss thresholds or a mapping DSL.

## What OpenSysML already decides

Evidence comes from [the migration reference](../reference/sysml-v1-migration.md), [the transformation census](sysml-v1-transformation-census.md), [Options and migration entry points](../../internal/translate/migrate/migrate.go), and [report types](../../internal/translate/migrate/report.go).

| Observed choice | Current behavior | Implication for a minimal plan |
|---|---|---|
| Extension use | `Strict` changes output: some extensions become approximations, others are refused | Keep the existing control; do not equate it with transformation fidelity |
| Library packaging | `Portable` appends referenced OpenSysML library packages and dependencies | Keep packaging distinct from semantic choices |
| Presentation inputs | `Layout`, `LayoutSource`, `ImageBaseURL` supply optional information | Keep explicit inputs; no generalized presentation policy is needed |
| Cancellation | `Context` stops migration between phases | Execution plumbing, not a team modeling preference |
| Missing information | Some untyped properties are inferred from aggregation or exporter markers; external resources are not generally loaded | Observed decisions, not proof that users need an inference toggle |
| Nonstandard source content | Exporter handling, documents, simulation and deferred signals have specialized support | Do not expose each implementation branch as a setting |
| Accounting | One entry per source element carries ID, kind, name, target, verdict and note | Reuse this ledger before inventing another policy mechanism |

The report distinguishes mapped, approximated, unmapped and skipped. It also records layout, image and portable-library summaries. `Count`, `Unreferenced`, `NothingWritten` and `Summary` already support aggregate assessment. `Unreferenced` currently recognizes a note prefix; future acceptance logic should use structured reasons rather than parse prose.

`MigrateOptions` validates the image base URL, checks cancellation and rejects an entirely unmatched nonempty layout export. `FromModelOptions` cannot return an error and reports unmatched layout instead. Any future invalid-option or acceptance failure must have a deliberate contract across these entry points, rather than being silently ignored by one.

There is an existing documentation tension: the `Strict` field comment promises no OpenSysML library references, but the reference's **Portable output with `-strict` / Deferred signals** describes retained `MigrationMetadata::DeferredEvent` and `DeferredKeeper` annotations; the state migrator defines these names. Resolve and test that boundary before describing `Strict` as a target-capability guarantee. A syntactically standard output can still lose behavior or depend on metadata understood by OpenSysML.

The census's **Candidate errata** are repository assessments, explicitly not filed upstream. Its **Migrator behaviour with no OMG mapping** separates additional behavior from the standard. Neither list licenses describing all default output as the normative transformation. Its source pin is `ptc/25-04-10` and a recorded XMI checksum, whereas the current PDF has a later formal document identifier. Equivalence of those artifacts has not been established by this research; do not silently update the pin or census.

## Decisions to keep fixed

This is an OpenSysML design recommendation, not an OMG configuration requirement.

Keep type classification, relationship direction, ownership, multiplicity, identity and dependency handling faithful to the applicable mapping and language rules. Keep collision avoidance and deterministic naming correct. Do not make source namespace provenance optional or treat an unrelated stereotype named `Block` as standard SysML by user preference.

Keep reporting mandatory, including losses, deliberate deviations and unsupported content. A user selection must never relabel an approximation as mapped. Preserve parse and semantic validity, typed failures and the immutable-AST architecture. A configuration cannot justify dangling references or invalid target notation.

Where a mapping and target-language validity appear inconsistent, retain a tested, documented adjudication until resolved. Do not introduce an “exact OMG” switch that knowingly writes invalid output, or call local candidate errata approved OMG corrections.

## Candidate options: evidence and disposition

| Candidate | Evidence versus hypothesis | Recommendation |
|---|---|---|
| Existing strict/portable controls | Implemented and documented choices | Retain; clarify interactions and limitations before changing defaults |
| Reject unacceptable loss | Ledger exists; team acceptance criteria are unknown | First possible addition, contingent on discovery; one acceptance control, not per-element overrides |
| Target capability profile | Strict/default differences exist; actual target tools and supported libraries are unknown | Defer profiles and capability matrices; test named target tools with current outputs first |
| Missing-source inference | Inference paths exist; no evidence teams disagree with them | Defer; gather concrete ambiguous examples and expected outcomes |
| Package/element selection | Incremental migration is guidance; selection and dependency closure would be substantial work | Defer; first try deliberately partitioned source exports |
| Requirement definition/usage, actor forms, units or multiplicity switches | These affect model semantics or cover implementation gaps | Reject as initial knobs; fix or explicitly document the mapping instead |
| Rename rules, custom stereotype mappings, script hooks or DSL | No demonstrated team requirement | Defer; high interaction and maintenance cost |
| Automatic refactoring to team modeling style | Guidance allows post-processing; desired conventions are unknown | Keep separate from translation; no initial option |

A rejected initial option can be reconsidered with a source example, expected target, owner and validation criterion. A hypothetical preference alone is insufficient.

## Phased work and validation

### Phase 1: characterize the existing choices

Document the default, strict, portable and combined modes using small real fixtures covering ordinary structure, a choice/history state, deferred events and diagram layout. Record notation, report entries and required libraries for each. Resolve the strict-reference discrepancy through evidence. Check CLI, conversion wrapper and gRPC behavior; do not assume every core option is exposed identically.

**Done when:** current behavior and supported combinations are explicit; unknown combinations are identified; no new user setting has been introduced. Reuse existing strict, portable, report and deferred-signal tests, adding only missing boundary coverage during a later implementation task.

### Phase 2: discover whether teams need one more decision

Ask model owners to supply a representative model, intended receiving tool and one example of an unacceptable result. Run existing modes and review the element ledger together. Distinguish a semantic defect from a target-tool limitation, an accepted approximation and missing source information. Record uncertain cases without turning them into requirements.

**Done when:** at least one actual workflow demonstrates either that existing controls suffice or that a specific additional decision recurs. Compare selected source/target hierarchies, requirements and behavior; parsing alone does not establish preserved intent. For executable examples compare meaningful traces/results and explain differences rather than assuming equality.

### Phase 3: add at most one justified control

If report acceptance is the recurring need, propose a single explicit “reject reported semantic loss” policy with a precisely enumerated definition of loss. Start from approximated and unmapped outcomes; review skipped user content separately from routine profile/library skips. Do not ship an acceptance rule until this classification is settled. It should assess a completed migration and retain its report for review, without changing how elements map. Define CLI exit status, API error/result behavior and file-writing behavior before implementation.

If a target capability or inference need proves more urgent, revise this plan around that concrete example instead of adding all three abstractions. Preserve existing defaults and reject unsupported option combinations before writing outputs. No standalone configuration file or precedence system is needed initially; extend the existing typed options and transport fields only as necessary.

**Done when:** a team example passes with the intended setting, fails for the intended reason without acceptance, and existing defaults produce unchanged results. Test invalid values, mixed verdicts, empty output, cancellation, report retention and transport parity. Keep transformation and acceptance independently testable.

### Phase 4: verify and publish the supported contract

For any eventual code change, run focused migration/report tests, `go test ./internal/translate/migrate ./tests/migrate ./internal/frontend/grpc`, and the repository's full `go build ./...`, `go vet ./...`, `gofmt -l .` and `go test ./...` gates. Exercise the pinned pilot for portability claims and the PSSM migration gate for behavioral changes; report missing toolchains or skipped corpora honestly.

Run `go run -C tools ./cmd/transformation-census -check`; adjudicate genuine mapping movements rather than re-recording unchanged measurements. Update reference documentation, affected client/wire contracts, changelog fragment and matching agent skills when public behavior changes. No mapping or census update is warranted merely for this planning document.

**Done when:** the new decision has a stable public contract, evidence from the originating workflow and no unexplained regression. Add another knob only after repeating discovery for it.

## Assumptions and unresolved questions

- Teams want some choice, but their migration goals, recipients and tolerated losses are unknown. Loss acceptance, target capabilities and inference are hypotheses, not established requirements.
- Existing defaults should remain compatible unless a demonstrated correctness defect requires change. This is our proposed compatibility policy.
- Earlier SysML versions and exporter variations need fixture-based evidence; the normative source scope is v1.7.
- The pinned XMI and current PDF need an explicit provenance comparison before any strengthened conformance claim. A mapping-class census is not proof of complete semantic equivalence.
- No target-tool compatibility run, corpus gate or execution comparison was performed for this research. Documentation and code were inspected; external sources were verified as described above.
- This plan does not implement configuration, alter mappings, update baselines, or commit changes.

## Report acceptance

The repository script `scripts/migration-acceptance.py` is a consumer of the existing JSON report, supported as an acceptance-policy evaluator under the contract in the [design note](migration-acceptance-design.md#what-the-checker-promises). It introduces no migration option, transport change or mapping change; the JSON report gained a `formatVersion` and the digests of the run's input, model and image files for it to read. Python 3's standard library is sufficient.

```bash
make build-sysml &&
run_dir=$(mktemp -d) &&
./bin/sysml tests/migrate/testdata/xmi/vehicle.xmi -migrate sysml \
  -o "$run_dir/vehicle.sysml" -migration-report "$run_dir/vehicle.report.json" &&
python3 scripts/migration-acceptance.py "$run_dir/vehicle.report.json" \
  --reject unmapped --reject approximated
```

The vehicle fixture contains reported losses, so the checker is expected to reject it. The `&&` operators prevent checking if the build, directory creation or migration fails. A report is one to check only after the migration that wrote it exited 0, whatever the output. After any other exit the path may hold no file, an empty file, an earlier run's report or a complete new one, and the checker can accept the last two; a report whose entries are all unmapped or skipped it refuses with exit 2. The [design note](migration-acceptance-design.md#what-works-today) illustrates the common local-file case.

By default, unmapped entries reject the report. Repeating `--reject` selects the exact set of rejected verdicts, replacing the default. Available choices are `unmapped`, `approximated` and `skipped`. Teams wanting both unmapped and approximated entries rejected must name both. Rejecting skipped entries includes routine profile/library content; it does not distinguish semantic loss. No mode certifies semantic equivalence. `--reject-layout-loss` rejects on the layout summary's loss counts, and `--validate-with` rejects a model the named `sysml` does not validate; neither shows compatibility with another tool.

Exit statuses are 0 for accepted, 1 for rejected and 2 for invalid input or usage. Empty reports, malformed entries, unknown verdicts and reports with no mapped or approximated entries fail closed. The command prints counts, the selected policy and each rejected entry as JSON, retaining its source ID and notes. It reads the report without modifying it or the migrated artifacts. With `--model` and `--source` it refuses a report that was not written for the model or input given, by the digests the report records. On Windows, `--model` and `--source` refuse `\\?\` and `\\.\` paths and device names such as `CON` and `NUL` with exit 2; give an ordinary drive, relative or plain UNC path (see the [design note](migration-acceptance-design.md)). It cannot establish whether a report is authentic or complete, or that its run exited 0; run migration and checking in sequence, proceeding only when migration succeeds.

The subprocess tests cover default and explicit policies, mixed verdicts, rejected-element identification, invalid input, invalid options and report preservation. The integration suite exercises a fully mapped minimal Block and the lossy vehicle fixture under default, strict, portable and combined modes. It checks file fingerprints before and after acceptance and covers the chained workflow's success, policy rejection and migration-failure paths.

Initial validation was limited to Python tests. The real-model and CI integration added afterward are recorded below. Shipped CLI and client integration remain outside the checker's scope.

### Real-model validation

Run `python3 scripts/migration-acceptance-integration-test.py --sysml bin/sysml` against a branch-built binary. In the suite's cases, each with a local output file and a report path of its own, an unparseable source in a fresh directory, an output-write failure and a failed rerun in a writable directory leave no report for standalone checking. The suite verifies that the chained workflow does not invoke the checker after a nonzero migration exit. The migration CI shard runs this suite and the focused Python tests. It also binds real reports to their models and inputs, refuses a report of another run and a model edited after its run, and runs the failures that leave a file at the report path. This provides no pilot or cross-tool equivalence claim.
