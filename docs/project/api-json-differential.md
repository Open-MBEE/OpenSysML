# API-JSON derived-property differential

**Labels.** This record cross-references the other conformance records under `docs/project/` by
their private labels — `derive*` names the metamodel's derivation constraints as
`docs/project/constraint-manifest.json` lists them (`deriveElementQualifiedName`, …), and OMG issue
keys (`KERML11-191`, `SYSML21-419`) name the Beta 2 corrections the referee can adjudicate. A
reader outside the records needs none of them.

**What it is.** An advisory referee, in the shape of the [pilot differential](pilot-differential.md)
and the [execution referee](pilot-execution-referee.md): every model file under the corpus roots is
exported as the SysML v2 API's element JSON twice — by this repository's writer
(`sysml -convert api-json`, `internal/translate/export`) and by the pinned OMG pilot
implementation — the elements are matched by a stable key, and every property of every matched
element is bucketed. Bucketed per (metaclass, property), the counts read as a scorecard of the
metamodel's derived properties: SysML v2's abstract syntax is mostly derivation (235 `derive*`
constraints in the manifest, nearly all of status *unknown* before this referee), and the pilot's
export is the only reference for what each derived property should hold. The referee never
decides a pass; it measures.

The pinned pilot is `2026-10` (`jupyter-sysml-kernel 0.64.0`), the artifact the reference
validators use (`scripts/pilot-pin.sh`).

## Provisioning and running

```sh
./scripts/download-pilot-json-exporter.sh      # builds build/pilot-json-exporter/export-json
./scripts/download-training-examples.sh && ./scripts/download-pilot-corpora.sh
go run -C tools ./cmd/pilot-apijson-diff          # writes build/pilot-apijson-diff/
go run -C tools ./cmd/pilot-apijson-diff -check   # fails unless the committed baseline reproduces
go run -C tools ./cmd/pilot-apijson-diff -update  # re-records docs/project/api-json-differential/
go run -C tools ./cmd/pilot-apijson-diff -reindex # rebuilds its index.json from the committed fragments, without the pilot (no input, pin or tool may have moved)
```

`-roots training,probes` restricts a run to named roots (with `-update`, re-records those roots'
fragments alone and refolds the index; with `-check`, holds those roots' fragments and, with the
other roots' committed fragments, the index figures — the full `-check` is CI's); `-exporter`,
`-out` and `-timeout` override the launcher, the output directory and the per-root time allowed to
the pilot (`-timeout 0` sets no limit). A run writes `pilot-apijson-diff.json` (the whole run's figures and scorecard in one
document, the shape the baseline had before it was split), `pilot-apijson-diff.txt`
(the ranked scorecard with one concrete example per differing row, the unmatched elements by
metaclass and the pilot's diagnostics), `pilot-apijson-diff-examples.json` and
`pilot-apijson-diff-matches.json`, the run's inventory of every key per root under the fate the
matching gave it (matched, ours-only, pilot-only). `-lost-against <earlier run>/pilot-apijson-diff-matches.json`
then names, in `pilot-apijson-diff-movements.txt` and `.json`, each element the earlier run matched
and this one does not (*lost*) and the reverse (*gained*), grouped by root and metaclass, each with
the key's fate in the run that does not match it; a change to either side's naming is read from
that list rather than from a moved total.

### The committed baseline

The baseline is the directory `docs/project/api-json-differential/`, laid out by the shared
`tools/referee/baseline` package (`tools/referee/baseline/doc.go`), which the other referee
baselines can migrate onto: only the storage and the comparison are shared, the rows and the ratchet
policy stay this referee's.

- **One fragment per compared source file**, at `<root>/<relative path>.json` (`probes/alias-supertype-lru.sysml.json`,
  `spec-examples/kerml/…​.kerml.json`): the file's `summary` — what each side did with it (refused,
  unconvertible, colliding, converted separately; the pilot failed, its library elements) and the
  figures of the elements attributed to it (matched, ours-only, pilot-only, the seven property
  buckets, unkeyed references, extension properties, duplicate, ambiguous and unkeyable elements per
  side) — and its `rows`, one line per `Metaclass.property` in key order holding the seven buckets in
  scorecard order. A matched pair is attributed to the file our writer declares the element in (the
  pilot writes an element into every file whose traversal reaches it), a pilot-only element to the
  pilot's file, an ours-only one to ours; an ownerless tree that states no document (a `sysx:Note`,
  an unowned expression) to the file of the element outside it that refers into it. A writer change therefore touches the fragments of the files whose
  verdicts it moves and nothing else.
- **`index.json`**, the one file every re-recording may touch: the `provenance` block described
  below, the recorded `files` per root, and the `summary` — the exporter, the normalizations, the
  declared nondeterminism, the totals and one report per root — every figure of which is a fold
  over the fragments. It is shared because provenance and totals are whole-corpus facts; it moves
  only when a provenance line or an aggregate figure moves, and it is never hand-merged: `-reindex`
  rebuilds it from the committed fragments with no pilot run — refusing when a provenance line
  moved, since it re-measured nothing — and
  `TestCommittedIndexSumsItsFragments` holds the committed index to the committed fragments without
  Java. This record stays shared for the same reason: it states the aggregate figures
  (`make docs-counts`).
- **`-check`** holds the run to the directory and names what moved: a provenance line, a fragment
  the index lists that is not on disk (missing) or one on disk the index does not list (orphaned), a file's summary, every added, removed or moved row of every fragment, and every
  stale index figure — with the refresh command, or `-reindex` when only the index lags its
  fragments. The run also holds its own directly summed figures to the fold of its fragments
  (`sameFigures`), so no figure can enter the totals without a fragment carrying it.
- **Re-recording and conflicts.** `-update` re-records the whole directory (removing the fragments
  of files no longer in a root); `-update -roots <roots>` re-records the named roots alone and
  refolds the index. A partial re-record vouches only for what it re-measured: `-update -roots`
  may move the named roots' input digests and nothing else, `-reindex` nothing at all — a moved
  pilot pin, bridge, errata digest or library needs the full `-update`. Two branches that moved
  different files' verdicts merge without conflict except possibly in `index.json`, which is
  resolved by taking either side and running `-reindex` on the merged tree; a fragment both
  branches moved, or a root both branches added files to or removed files from (its index entry and
  its directory then disagree, and its digest moved), is resolved by re-recording that root on the
  merged tree (`-update -roots <root>`, which reads the other roots strictly and that root not at
  all) and adjudicating the result here. Never re-record a baseline whose figures did not move.

### The pilot's exporter

`scripts/download-pilot-json-exporter.sh` shares `scripts/pilot-pin.sh` with the validators,
compiles `scripts/pilot-json-exporter/ExportJSON.java` against the pinned shaded jar and writes the
launcher `build/pilot-json-exporter/export-json --library <sysml.library> --root <dir> --out <dir>
[--extension-library <dir>]... <files>` (the library defaults to the pinned one). The launcher exits
78 when it cannot start the bridge (no Java 21, pinned jar or library), and the bridge exits 1 when it
failed on some files; the referee refuses a run in which the bridge did not run (status 78, or status 1
with an `Error:` line or no document written), and `-check` and `-update` refuse a run in which the
pilot failed on every file of a root, naming `./scripts/download-pilot-json-exporter.sh`. The bridge is the
pilot's own export path, the one the Jupyter kernel's `%export` magic runs
(`SysMLInteractive.export`):

- the standard library is read first, as `SysMLInteractive.loadLibrary` reads it (`Kernel
  Libraries` as KerML, then `Systems Library` and `Domain Libraries` as SysML, all as library
  resources); then each `--extension-library` directory is read the same way — its `.kerml` files, then
  its `.sysml` files, as library resources — which is how the pilot's command-line utilities read
  the library paths that follow their input. The referee passes this repository's own libraries,
  `build/extension-libraries/OpenSysML Libraries/`, the directory the [pilot
  differential](pilot-differential.md) hands its validators: the one inside the standard-library
  root OpenSysML itself loads (the bundled tree unless `OPENSYSML_LIBRARY_PATH` names another),
  never a free command-line choice, so both sides resolve the same library text; the baseline
  records it as the `opensysml-libraries` input. A member whose naming feature, type or redefined
  feature lives in `DocumentQueries`, `AnalysisRecords` or `OpenSysMLRenderings` thus resolves on
  the pilot's side as it does on ours;
- the files of one corpus root are read into one resource set with those libraries
  (`org.omg.sysml.io.SysMLUtil`, the KerML and SysML Xtext setups both registered, so `.kerml` and
  `.sysml` inputs alike resolve), then `transformAll(true)` runs the pilot's model transformation
  and adds the implied relationships as elements, so that the two sides compare them; a root is one
  resource set, and the largest outgrows the JVM's default quarter of memory, so the launcher lets the
  heap take up to 60% of it;
- each input resource's root elements are visited by
  `org.omg.sysml.util.traversal.facade.impl.JsonElementProcessingFacade` with
  `setIsIncludeDerived(true)` through `org.omg.sysml.util.traversal.Traversal`, and the tree is
  `toJsonTree(true)` — the exact calls `SysMLInteractive.export` makes; standard-library elements
  are referenced, never written, as in the pilot, and the elements of this repository's libraries
  are written as library elements (`isLibraryElement` true, the `library package` keyword deciding
  it) and left out of the comparison like the standard library's;
- one document per input file is written under `--out`, mirroring the file's path:
  `{"file", "elements": [{"payload": {…}, "identity": {"@id"}}], "keys": {"<elementId>": "<key>"}}`,
  `keys` resolving every id the elements mention, library elements included, to the stable key
  described below; nulls are serialized as the facade emits them (`Gson.serializeNulls`).

The pilot mints a fresh random UUID for every user-model element on each run (library elements
keep their name-based ones), so the export is never byte-identical twice; the keys are what make
it comparable.

### Our side

Each root's files are parsed and converted together (`export.ModelToRDFWith` with qualified-name
ids, then `export.WriteAPIJSON`), so cross-file imports resolve as they do for the pilot. A file the
parser cannot read whole is refused and counted (`oursRefused`), as `sysml -convert` refuses it; a
file the pilot failed on is left out (`pilotFailed`), so that its elements do not count as
ours-only against an export that never existed. Two documents that declare the same element
(`tests/testdata` holds two versions of one library package; the interchange fixtures redeclare
their packages) cannot share one graph, since the qualified-name ids collide: each document is
first converted alone, the documents whose ids collide stay converted alone (`oursColliding`),
and the rest are converted together. Only if the rest still do not convert as one model is every
document kept alone (`oursSeparate`); a document the writer refuses alone is counted under
`oursUnconvertible`. A document the inclusion of implied relationships refuses by itself is converted again with the
other documents of its root beside it; one still refused is compared as it is written
without them and counted under `oursWithoutImplied`. Cross-file references out of a document converted alone stay unresolved and
are measured as such.

## Matching and normalization

Elements are matched by a **stable key**, computed identically on both sides:

- a named element by its `qualifiedName`, spelled with every segment unquoted
  (`'Derived Probe'::Vehicle` and `Derived Probe::Vehicle` are one key; the `qualifiedName`
  *property* is still compared as written, so the quoting difference is measured). The empty
  unrestricted name `''` (KerML 1.1 §8.2.2.3: the repetition between the quotes admits no
  character) is a name on both sides, `declaredName` and `name` `""`; ours writes its segment as
  §8.3.2.1.2 `escapedName()` spells an empty non-basic name, `P::''`, where the pilot writes the
  bare `P::`. The two are one key, and the property difference is the pilot's departure from the
  clause, not copied here; no compared file declares such a name, so no figure carries it;
- an unnamed element by its owner: `<ownerKey>/<metaclass>[i]`, `i` counting the owner's preceding
  owned relationships (for a relationship, counted under its `owningRelatedElement`) or owned
  elements (otherwise) of the same metaclass; the owned elements are the owned relationships'
  owned related elements, in order, which is how the metamodel derives `ownedElement`;
- a document's root elements by the document: `/<file>/<metaclass>#i`.

A positional address this repository's writer spells for an unnamed element (`Demo::@1`,
`Legacy::@4::@trigger`) is not a name — the metamodel derives no `qualifiedName` for an unnamed
element, and the writer states the address as `sysx:positionalName`, not as `qualifiedName` — so
such an element is keyed structurally, and its `qualifiedName` is measured as the pilot's null. Identical copies of one element on a side are one element (the pilot
writes an element in every file whose traversal reaches it; `duplicateElements`); elements two of
which compute one key but differ are dropped from matching (`ambiguousKeys`); elements no key
addresses (`unkeyableElements`: on the pilot's side the ownerless connectors it synthesizes and
what they own) are counted and left out.

Every normalization equates representations of one fact, never two facts; the list is written into
every report (`normalizations`):

1. the pilot's `{payload, identity}` envelope is unwrapped;
2. every `{"@id": x}` reference compares as the key of `x`, the pilot's key table covering library
   elements; a reference no key addresses is counted (`unkeyedReferences`) and makes the
   comparison *indeterminate* (two unknown targets are not known equal, nor different), a bucket
   kept apart from the four the scorecard ranks;
3. `elementId`, `memberElementId` and `ownedMemberElementId` hold ids as strings and are mapped
   through the same keys; `elementId` is identity, not derivation, and is not bucketed;
4. JSON null, a missing property and an empty collection all state nothing — *absent*;
5. a Boolean attribute written at its metamodel default (`model/kerml.ecore` and `model/SysML.ecore`
   in the pinned jar: `isUnique` defaults to `true`, every other defaulted Boolean to `false`)
   against a side that leaves it out is absent on both sides, since leaving it out states the
   default; a value the other side lacks is missing; the derived Booleans (`isConjugated`,
   `isLibraryElement`, `isModelLevelEvaluable`, `isReference`, `mayTimeVary`), `isVariation` and a
   `LiteralBoolean`'s `value` have no default, so leaving one out states nothing;
6. property order and object-key order are ignored; the order of collections is compared;
7. properties outside the metamodel (this repository's `sysx:` annotations) are left out and
   counted (`extensionProperties`);
8. both sides include their implied relationships (`isImplied`) as elements, the pilot through
   `transformAll(true)` and this repository through `ModelElementGraphIncludingImplied`, and they are
   keyed, matched and bucketed as any other element; a pilot one no element of ours matches is counted
   under `pilotOnlyImplied`, within `pilotOnly`;
9. standard-library elements the pilot writes (`isLibraryElement`, one copy per file that refers
   to them) are left out and counted (`pilotLibraryElements`); this repository's writer refers to
   library elements and never writes them.

Each property of each matched pair lands in one bucket: **present-equal**, **present-different**,
**ours-missing** (the pilot states a value, we state nothing), **pilot-missing** (the reverse), or
*absent-both* (neither states anything — agreement, but not evidence that either side derives the
property, so it is kept apart from the four the scorecard ranks). A property declared
*pilot-nondeterministic* (below) lands in a seventh column whatever the two sides state. The row is
named by the pilot's metaclass when the two sides disagree on the metaclass (`typeMismatch`).

## Detectors

- **Determinism.** The report is sorted throughout (roots in order, elements by key, properties by
  name, rows by differing count then name); two runs over one checkout write byte-identical reports,
  which is what `-check` verifies in the pull-request workflow's `apijson-differential` job and in
  the oracle-reproduction workflow, and what `TestReportIsDeterministic` pins without Java. The pilot's own output is not
  deterministic across JVMs for every property; a property shown to move is declared
  pilot-nondeterministic (below) rather than re-recorded, so `-check` holds on any JVM.
- **Disagreement.** `TestDisagreementDetectorIsLive` compares the committed pilot export of
  `tools/referee/apijson/testdata/probe.sysml` with itself (no row differs), then with a scratch copy
  in which one derived collection of `Derived Probe::Vehicle` is emptied (`ownedUsage` → exactly one
  ours-missing in that row, nowhere else) and one in which one attribute is flipped (`isAbstract` →
  exactly one present-different), each with one example naming the element.
- **Provenance.** The `provenance` block of the baseline's `index.json` names the reference side of the comparison
  and the inputs: the pilot pin (`pilotTag`, `pilotCommit`, `pilotArtifact`), the errata-registry
  digest, the `pilot-json-exporter` tool — the bridge source `scripts/pilot-json-exporter/ExportJSON.java`
  digested against the pinned release — every root's file digest and, as the `opensysml-libraries`
  input, the digest of the library directory the bridge reads beside the standard library. Every one
  of those lines moves only on a pin bump, an errata change or an edit to a compared input. The block
  deliberately states nothing about this repository's writer and carries no recording date: the
  figures are the writer's record, so an edit under `internal/translate/export` moves the baseline
  only where it moves a verdict, one line per bucket like the corpus ratchets, and two branches
  re-recording it conflict only where their verdicts differ. (A writer digest and a date were once
  recorded; every export PR rewrote those lines differently, and the second to land conflicted in a
  generated file.) `TestCommittedBaselineStatesThisRepositorysProvenance` checks, without Java, that
  every recorded field is this checkout's; `TestProvenanceStatesOnlyTheReferenceSide` pins that no
  recorded tool is this repository's and that no date is stamped; `TestProvenanceGuardFailsOnAMovedPin`
  and `TestProvenanceGuardFailsOnAnEditedBridge` pin that a moved pin and an edited bridge are each
  named with the refresh command. `-check` holds the same block to the baseline before the counts,
  so a provenance mismatch stops it at `provenance.…: baseline records …, repository now has …`
  rather than at bare count drift. What proves the figures current against a writer edit is the
  differential itself: the pull-request workflow's `apijson-differential` job runs `-check` on every
  change under the writer, the referee, the bridge, the pin or the baseline (the `apijson` area of
  `scripts/ci-changed-areas.sh`), and the oracle-reproduction workflow runs it daily for movement
  upstream of the writer — the parser, name resolution, the metamodel or the library — which no digest
  ever named. `TestRecordStatesTheBaselinesFigures` (`make docs-counts`) ties this record's figures
  to the baseline.

The pinned pilot's verdict on the probe (`validate-sysml-batch`): clean.

## Declared pilot nondeterminism

The oracle is one process per root over sorted files, and two runs of it on one machine write the
same elements and values. Across JVMs they do not, for one property: `FeatureChainExpression.featuringType`.
At pin `2026-08` (`0.62.0`) the export under OpenJDK 21 (the workflow's `setup-java`) and under
OpenJDK 25 of the same checkout differ on exactly nine values, the three `FeatureChainExpression`s
valuing the event occurrences of `ServerSequenceModelOutside::PubSubSequenceOutside` in
`examples/pilot-corpora/sysml-examples/Interaction Sequencing Examples/ServerSequenceModelOutside.sysml`
(`then event occurrence :>> publish_target_event = publish_message.done;` and its two siblings), each
written again by `ServerSequenceOutsideRealization-2.sysml` and `-3.sysml`, which import it; the
copies collapse to three matched elements. Under one JVM each has no `featuringType`; under the other
each has one reference, to the enclosing `SuccessionAsUsage`'s `defaultFeaturingType`, an element the
pilot neither exports nor keys (the one `unkeyed` reference in the row). Nothing else moves: no other
element, property or key differs between the two exports, and a run from a differently named checkout
matches the first. The pilot derives an expression's `featuringType` from its adapter's implicit
featuring types, which are filled while the owner is transformed (`FeatureAdapter.addImplicitFeaturingTypesIfNecessary`,
`FeatureUtil.insertImplicitTypeFeaturings` in `org.omg.sysml.logic`), so the value depends on
transformation order, not on the model. At pin `2026-09` (`0.63.0`) the disagreement reproduces: two exports of the
same corpus moved three comparisons of this row between ours-missing and absent-both (284/230 against
287/227, three unkeyed references) and nothing else. The metamodel (KerML 1.1 Beta 2 8.3.3.3.4, `featuringType :
Type [0..*] {ordered}`, `deriveFeatureFeaturingType`) derives it from the `typeFeaturing`s and the
first chaining feature, which this expression has neither of, so the stable answer — none — is the one
this repository's writer states; the other is not a different fact but a different run.

A single comparison cannot tell the two answers apart (each is a legitimate shape), so the referee
carries a **declared list** (`pilotNondeterminism` in `tools/referee/apijson/nondeterminism.go`, written
into the report and the baseline as `pilotNondeterministic` with the evidence). Every comparison of a
declared `(metaclass, property)` row is scored **pilot-nondeterministic**, the seventh column, and in
no other bucket: the row is reproducible on every JVM and the instability stays visible in the
scorecard and the headline rather than being dropped or tolerated. An undeclared property is scored
exactly as before, the same metaclass's other properties included. The declaration is kept honest by
`TestDeclaredNondeterminismScoresTheWholeRow` (the column takes every comparison of the declared row,
nothing else, and never an example) and `TestDeclaredNondeterminismIsEvidencedAndRecorded` (the
baseline's list is the comparison's, every declared row has evidence and sits wholly in the seventh
column, and no undeclared row is in it). An entry is removed when a pin stops reproducing the
disagreement, which `-check` then shows as that row moving out of the column.

## Results (pilot `2026-10`, 965 files)

<!-- doc-counts:begin apijson-scorecard -->
The scorecard headline, rendered from the baseline when the site builds.
<!-- doc-counts:end apijson-scorecard -->

Re-recorded on the message abstractness fix (a `message` states `isAbstract` = `true` whether or not its declaration has the word, SysML v2 §7.16.2 and the §8.2.2.16 `Message` production's `{ isAbstract = true }`; ours stated `false` unless `abstract` was written): `index.json` and 14 fragments move (5 under `training`, 3 each under `examples` and `pilot-examples`, 2 under `pilot-validation`, 1 under `spec-examples`), in one row only. `FlowUsage.isAbstract` moves 70 from present-different to present-equal (present-equal 4297234 → 4297304, present-different 640587 → 640517), every one a message; no element match is lost or gained and no other row moves. Verdict: a defect of ours, fixed.

Re-recorded on the named-body resolution change (an action written as the body of a loop or the branch of a conditional is declared by the action usage it is written on, so it and its members resolve by qualified name, SysML v2 §8.2.2.17.7 `ActionBodyParameterMember`): one fragment moves, `spec-examples/sysml/7.17.11/1.sysml`, in one count, one ours-only element fewer (ours-only 44394 → 44393, 60 → 59 in the fragment). The element is the implied `Subsetting` of `test::increase`, the then-branch of `action test if speed < lowerLimit action increase : IncreaseSpeed { } else action main : MaintainSpeed { }`, to `Actions::actions`, which we stated beside the branch's implied `Redefinition` of `Actions::IfThenElseAction::thenClause` and the pilot never stated. It was a defect of ours: `thenClause` is an action usage of the library and so specializes `Actions::actions` itself, the branch that redefines it specializes `Actions::actions` indirectly, which is all `checkActionUsageSpecialization` asks (SysML v2 §8.3.17.4), and KerML 1.1 §8.4.2 leaves an implied Specialization out when an owned one has a general that specializes the same. The else-branch `main` stated the redefinition alone before and does now, and the redefinitions of both branches are unchanged. No match is gained or lost, pilot-only stays, and no property bucket moves.

Re-recorded on the owner derivation fix (#2929: `Element::owner = owningRelationship.owningRelatedElement`, KerML 1.1 §8.3.2.1 `deriveElementOwner`, so a relationship its related element owns directly states `owningRelatedElement` and no `owner`, where ours had stated that element as its owner; and a top-level import is an owned relationship of the root Namespace with no membership between): 930 fragments move. `owner` leaves pilot-missing on every relationship metaclass (209486 values, pilot-missing 245660 → 36184) and no `owner` value moves into another bucket: the pilot states none there. The comparison keys a relationship without an owner under its `owningRelatedElement`, as the pilot's exporter does. 10 top-level imports the pilot wrote alone now match (matched 270568 → 270578, ours-only 44176 → 44166, pilot-only 66634 → 66624), and with them the root Namespace's `ownedImport`, `ownedMembership`, `ownedMember` and `importedMembership` and the memberships of the roots after an import go from different or ours-missing to equal; the 10 imports join the rows every import already carries (`relatedElement` and `importedElement` ours-missing, `owningNamespace` pilot-missing). Properties: present-equal 4285189 → 4285437, present-different 638425 → 638309, ours-missing 85650 → 85645, absent-both 4262002 → 4262102, indeterminate 207036 → 207039. No row loses an equal value. Merged with the control-node and transition re-records below, the fix moves `index.json` and 10 of their fragments once more (3 under `training`, 3 under `pilot-examples`, 2 under `examples`, 2 under `spec-examples`): only `owner` on the directly owned relationships those rounds recorded, pilot-missing 36216 → 36187, every other figure as they left it.

Re-recorded with the control-node and transition implied relationships stated on our side (`checkDecisionNodeOutgoingSuccessionSpecialization`, `checkMergeNodeIncomingSuccessionSpecialization`, `checkTransitionUsagePayloadSpecialization`, `checkTransitionUsageTransitionFeatureSpecialization`, `checkControlNodeSpecialization`): 58 fragments move (16 under `examples`, 13 `training`, 12 `pilot-examples`, 10 `spec-examples`, 5 `pilot-validation`, 1 each `manual-examples` and `testdata`), in two counts only. 212 more elements are ours-only (46018 → 46230, in 15 fragments) and 872 more of ours are unkeyable (`unkeyableElements.ours` 306662 → 307534, in 46 fragments). No match is gained or lost (266467), pilot-only and its implied count stay (67130, 19573), and no property bucket moves. Converting the 57 moved files that convert alone with the two builds (`develop` before this change and with it; `Annex_A_VehicleViews.sysml` is exported with its folder and was not split) gives 1060 new elements and none removed: 295 chain `Feature`s, the 590 `FeatureChaining`s of their two links, 167 `Subsetting`s and 8 `Redefinition`s. The chain features are the ones the clauses require a succession or a payload parameter to subset (`d.outgoingHBLink`, `m.incomingHBLink`, the trigger action and its payload), and 140 of the subsettings target them; 23 target `Actions::TransitionAction::effect`, 4 `TransitionPerformances::TransitionPerformance::guard`, and the 8 redefinitions are on a guard's result parameter, which follows the guard's new general. A payload parameter's implied subsetting now targets its chain where it targeted the `ReferenceUsage` default, and its `type` follows the trigger's payload; those parameters were not matched before and are not now. Ours is the constraint's reading (SysML 8.3.17.6, 8.3.17.7, 8.3.17.13, 8.3.18.9). The pilot states implied subsettings at the same owners (`TransitionUsage/ReferenceUsage[1]/Subsetting[0]`, `DecisionNode/Subsetting[0]`), pilot-only before and after; successions and transition parameters are anonymous, so the two sides key them differently and the pairs were not compared element by element.

Re-recorded again once an unnamed `decide;`, `merge;`, `fork;` or `join;` with no body has an element on the symbol side, as it always had in the export graph, and a guard keeps its function under `-include-implied`: `index.json` and 19 fragments move (8 under `spec-examples`, 4 each `pilot-examples` and `training`, 2 `examples`, 1 `pilot-validation`). 22 elements are newly matched (266467 → 266489) and leave pilot-only (67130 → 67108, implied 19573 → 19551): the implied `Subsetting` and `TypeFeaturing` of 9 unnamed decision and 2 unnamed fork nodes, which we now state where the pilot does. Present-equal grows by 441 (4217756 → 4218197) and ours-missing falls by 220 (84728 → 84508): the 11 nodes now answer `type`, `definition`, `actionDefinition`, `behavior`, `occurrenceDefinition` and their owned relationships as the pilot does, and 22 action usages that redefine a library feature (the body of a `while` or `loop`, the clause of an `if`) are typed through what that feature's kind implies, `Actions::Action` where they were `Occurrences::Occurrence`, so they agree on `type`, `definition` and `occurrenceDefinition` and answer `actionDefinition` and `behavior`; one `Feature.type` comparison joins them. Present-different grows by 32 (632104 → 632136) and pilot-missing by 22 (241864 → 241886), none of it a property that agreed before: 77 comparisons of the 11 nodes' `feature`, `featureMembership`, `inheritedFeature`, `inheritedMembership`, `member`, `membership` and `usage` move from ours-missing to present-different, where every named control node already stands (all 53 `DecisionNode.feature` comparisons differ), the 22 new relationships differ in `isImpliedIncluded` and lack the pilot's `owner` as every implied `Subsetting` and `TypeFeaturing` does, and 67 comparisons leave present-different for present-equal. `unkeyableElements.ours` grows 307534 → 307872 by the chain features and relationships of the successions around those nodes; ours-only (46230) and type mismatches (471) hold. Merged with the implied-subsetting feature-type change recorded below, which types the same 22 action usages and the one `Feature` by the same rule, the totals stand and that share is its own (present-equal 111, present-different −67, ours-missing −44): what this change adds to it is present-equal 4217867 → 4218197, ours-missing 84684 → 84508 and present-different 632037 → 632136, the 77 and 22 comparisons above.

Re-recorded on the pilot `2026-10` re-pin (`0.64.0`; the corpora, the metamodel and the library models are byte-identical to `2026-09.1`, so the 965 files are the same files and our side writes what it wrote): 60 fragments move in six roots (`spec-examples` 20, `pilot-examples` 17, `kerml-examples` 12, `examples` 7, `training` 3, `pilot-validation` 1; `testdata`, `probes` and `manual-examples` are byte-identical), every movement on the pilot's side. No matched element moves (266467) and ours-only stays 46018; pilot-only is 67130 → 67131 and its implied 19573 → 19574, the implied `Subsetting` relationships the derived-property census also counts (one fewer in `kerml-examples` and `spec-examples`, three more in `examples`). Properties: present-equal 4217756 → 4217100, present-different 632104 → 632818, indeterminate 204352 → 204294; ours-missing, pilot-missing, absent-both and pilot-nondeterministic are unchanged. The rows that move are `feature` and `inheritedFeature` (244 values each) and `featureMembership` (236) on `Feature` (587), `AttributeUsage` (122), `ReferenceUsage` (21) and `PartUsage` (6), with `ownedSubsetting` and `ownedSpecialization` (5 each) and `ownedRelationship` (2) where the implied subsettings moved. It is the order of inherited members, already adjudicated below as the order of bases: for `derived var feature vin[1] = identifier;` in `kerml-examples/Simple Tests/Features.kerml` the pilot's `inheritedFeature` was `Base::Anything::self`, `Base::things::that` at `0.63.1` and is `Base::things::that`, `Base::Anything::self` at `0.64.0`, the same two members. Ours lists `self` first on most of the affected features, so 213 rows move present-equal → present-different and 9 the other way (that file among them), and 16 leave indeterminate. Which of the 16 pilot commits between the two tags reorders them was not isolated.

Re-recorded on the message-event change (a message's `from` and `to` events are its `in` parameters and redefine `Flows::Message::sourceEvent` and `targetEvent`, so each is named after the one it redefines, states `direction` = `in` and varies in time; a message, owning no ends, takes its inherited ends from `Flows::messages`, SysML v2 §8.4.12.2 with KerML `checkFeatureParameterRedefinition`, §8.3.6.4 `deriveUsageMayTimeVary`): 24 fragments move, the files that write a message or a flow, 10 under `pilot-examples`, 5 under `training`, 4 under `examples`, 3 under `spec-examples` and 2 under `pilot-validation`; `kerml-examples`, `testdata`, `probes` and `manual-examples` reproduce unchanged, and `oursWithoutImplied` stays 7. No fragment loses a match or a present-equal value. The events and what they own, nameless before and so matched to nothing, now match the pilot's by name, and so do their implied redefinitions, each recorded under `checkFeatureParameterRedefinition`: matched 266171 → 267262, ours-only 45982 → 45323, pilot-only 67426 → 66335 (19869 → 19653 of them implied). Their properties join the buckets, most of them equal: present-equal 4213947 → 4232610, present-different 632518 → 634206, ours-missing 85420 → 85658, pilot-missing 241463 → 242449, absent-both 4188493 → 4208742, indeterminate 203207 → 203282. What the newly compared events add outside present-equal is what every other event occurrence usage already shows: `isImpliedIncluded` and `isImplied` on the elements newly matched (the two deviations by decision below); `owner` on their memberships, which the pilot does not state (pilot-missing); `type`, `definition`, `occurrenceDefinition` and `eventOccurrence`, not completed for an event that only references its occurrence (ours-missing); `featuringType` (indeterminate); and the inherited-member family, `member`, `membership`, `inheritedMembership`, `inheritedFeature`, `feature` and `featureMembership` (present-different). Five of the fragments move no matched element and no property (`ConnectionTest.sysml`, `Annex_A_VehicleViews.sysml`, `self-model/document.sysml`, `spec-examples/sysml/7.16.2/2.sysml`, `7.25.2/1.sysml`): a message without a name has its events' implied redefinitions written under no key, so `unkeyableElements` grows on our side, and in a model of several files (`Annex_A_VehicleViews.sysml`, `self-model/document.sysml`) the pilot-only count falls by the elements another file of the model now matches. These figures are the ones measured before the four implied relationships of the next paragraph were stated; with both changes the record holds 267558 matched elements, 45359 ours-only and 66039 pilot-only (19357 implied).

Re-recorded with four more implied relationships stated on our side (`checkConnectorBinaryObjectSpecialization`, `checkLiteralExpressionSpecialization`, `checkMetadataFeatureSemanticSpecialization`, `checkSatisfyRequirementUsageBindingConnector`): 35 fragments move and no match is lost. 296 more elements match (266171 → 266467), all implied specializations the pilot wrote alone before, 240 `Subsetting` and 56 `Subclassification` (pilot-only 67426 → 67130, implied 19869 → 19573); 36 more are ours-only (45982 → 46018). Properties: present-equal 4213947 → 4217698, present-different 632518 → 631748, ours-missing 85420 → 85144, pilot-missing 241463 → 241807. The newly matched specializations fall under the readings below (`isImplied` equal on all 296, `isImpliedIncluded` different and `owner` pilot-missing on the 240 subsettings), and the collections of their owners (`ownedSpecialization`, `ownedSubsetting`, `ownedRelationship`, `inheritedFeature`) move with them. The 36 elements new on our side are adjudicated, none open. Twelve are the membership of the binding connector on the 12 `SatisfyRequirementUsage` elements written without a satisfying feature (`satisfy r;`, one per fragment in 12 fragments): ours is right and the pilot a declared difference, reason `satisfy-that-binding`, since `checkSatisfyRequirementUsageBindingConnector` (SysML 8.3.21.10, 8.4.17.3) requires a binding between the subject and `Base::things::that` and the pilot adds a binding only for the value a `by` gives the subject; on those 12 usages `ownedFeature`, `ownedMember` and their memberships go from absent-both to pilot-missing and `ownedRelationship` and `ownedElement` from equal to different. A satisfaction whose body writes its own binding of the subject (SysML 8.4.17.3 examples 2 and 4) already meets the constraint and does not move. Eight are the implied `Subsetting` of `CausationConnections::causes` or `effects` on the features `#cause` or `#effect` annotates in `pilot-examples/Cause and Effect Examples/CauseAndEffectExample.sysml` (the four ends of `MultiCauseEffect`, and `causeA`, `causeB`, `effectC`, `effectD`): ours is right and the pilot a declared difference, reason `semantic-metadata-as-cast`. `checkMetadataFeatureSemanticSpecialization` (KerML 8.3.4.12.3) and SysML 7.27.3 have an annotated usage subset a usage base type, and SysML 9.5.3.2.3 and 9.5.3.2.4 give `CauseMetadata` and `EffectMetadata` the base types `causes` and `effects`; the library binds those two as `causes as SysML::Usage` where its other semantic metadata write `meta`, and the pilot implies the specialization only for a `meta` binding. Of the `#multicausation` and `#causation` elements in the same file, the one counted match is the implied `Subclassification` of `MultiCauseEffect` (matched 140 → 141, pilot-only implied 1 → 0); the annotated connections are anonymous, so the six implied subsettings we write on them are unkeyable and not compared. The four anonymous ends written `end #cause ::> a;` to `end #effect ::> d;` get the same `causes` or `effects` subsetting; they too are unkeyable, counted in `unkeyableElements` and outside the 36. Sixteen are implied specializations of the same constraint in `pilot-examples/Arrowhead Framework Example/AHFCoreLib.sysml` (14 `Subsetting`, 2 `Subclassification`), a file in which the pilot's export matches 2 of our elements and attributes none of its own, so every element we write there is ours-only whatever it states.

Re-recorded on the refinery flare and relief example (`examples/refinery-flare-relief`, eight files, joins the `examples` root, 74 → 82 files and 957 → 965 overall), with the implied relationships included on both sides as below: no existing fragment moves, and the eight new fragments are compared with their implied relationships (`oursWithoutImplied` stays 7, `oursUnconvertible` 0). They add 7612 matched elements (258559 → 266171), 1415 ours-only (45982) and 1845 pilot-only (67426), 405 of those implied (19869); properties: present-equal +121487 (4213947), present-different +20606 (632518), ours-missing +2432 (85420), pilot-missing +7113 (241463). Read by row totals, not element by element, the eight fall under the readings below: `isImpliedIncluded` is 6084 of the present-different and `isImplied` 541, `Relationship::owner` 5833 of the pilot-missing, and the rest are the owned and inherited collections and featuring types the two sides order or own differently. Four rows are new, all on `AllocationUsage`, which no other file of the corpora gives a matched element with these properties: `owningDefinition`, `owningFeatureMembership` and `owningType` equal on 19, and `defaultFeaturingType` ours-missing on 19, as on every other connector metaclass of the record (`ConnectionUsage` 106, `FlowUsage` 41, `Connector` 36) and as develop's record of the same file has it without implied relationships: ours does not state `Connector::defaultFeaturingType`. The figures in the next paragraph and its readings are the ones measured over 957 files.

Re-recorded with the implied relationships included on both sides (#2415: the pilot's bridge runs `transformAll(true)` and this repository's side converts through `ModelElementGraphIncludingImplied`, where both had left them out and the pilot's were not compared). 129271 more elements match (129288 → 258559), the implied `Subsetting`, `Redefinition`, `TypeFeaturing`, `FeatureTyping` and `Subclassification` elements and the features and memberships held for them; 44567 are ours-only and 65581 pilot-only, 19464 of those implied. Properties: present-equal 2690414 → 4092460, present-different 174810 → 611912, ours-missing 172249 → 82988, pilot-missing 93862 → 234350. Every moved row falls under one of these readings; a figure inside a reading is the one measured when the reading was made, before the bridge resolved its references first, unless that reading (the last but one) restates it:

- **The implied relationships themselves** (present-equal +1360823 net). `isImplied` is equal on 172843 matched elements, and the ends of the implied specializations agree (`general` +54038, `subsettedFeature` +48770, `target` +86641, `owningType` +61350 equal). With its implied specializations stated, a feature's derived typing follows: `Feature.type` ours-missing 12930 → 1171 and `ReferenceUsage.definition` 1611 → 115, the derived-typing family of KerML 1.1 §8.3.3.3.4 and SysML v2 §8.3.6.4 closing from the relationships the inclusion states.
- **`isImpliedIncluded`** (201784 present-different, every matched element of a document compared with its implied relationships: ours `true`, the pilot `false`). Ours-right, a deviation by decision: KerML 1.1 §8.3.2.1.2 has `isImpliedIncluded` say whether all necessary implied relationships are among the element's `ownedRelationship`, and `validateElementIsImpliedIncluded` forbids an element owning an implied relationship while it is `false`. The pilot adds the relationships and leaves the flag at its default.
- **`isImplied` on what the pilot's transformation generates** (22456 present-different: ours `true`, the pilot `false`). Ours-right, a deviation by decision: the memberships, redefinitions, type featurings and feature chainings of the features the pilot's transformation creates (the featuring-type feature of a nested usage, an expression's result) are relationships "generated by tooling to meet semantic rules" (KerML 1.1 §8.3.2.1.3 `Relationship::isImplied`), which the pilot adds as plain elements and does not flag.
- **`owner` on a relationship** (pilot-missing +119586). The pilot leaves `owner` null on a relationship owned directly and ours stated its `owningRelatedElement` there, a defect of ours since fixed (see the owner derivation re-record above); the row grew with the relationships then compared. `owningType` (+4028) and `owningNamespace` (+4018) pilot-missing are the same reading on the features and memberships held for an implied relationship.
- **`relatedElement` on an implied relationship** (present-equal 67442 → 154078, ours-missing 2272 → 2274). The inclusion states an implied relationship's `relatedElement` as its source then its target (KerML 1.1 §8.3.2.1.3), as it states `source`, `target` and the specific ends. What is left follows `target`: present-different 16736 and indeterminate 22149, where the featuring-type feature an implied `TypeFeaturing` targets is keyed differently on each side (next reading).
- **The featuring type of a nested feature** (`TypeFeaturing.ownedRelatedElement` 4625 ours-missing and 7698 pilot-missing, `TypeFeaturing.featuringType`/`target` different, `Multiplicity.ownedElement` 3485 and `Feature.declaredName` 3853 ours-missing, `featuringType` present-different +27075). Both sides state the implied `TypeFeaturing` of a feature nested in a feature and the feature that stands for its featuring type. They place it differently: the pilot's `TypeFeaturing` owns one such feature per featured element, a multiplicity and an expression each owning their own, and gives it a `declaredName` (`Focus_snapshots`); ours holds one under the owning usage, shared by the usage's nested features, and names it by the feature it redefines. Open, not adjudicated to one side: the specification requires the featuring type and not its owner, and no clause gives the generated feature a declared name.
- **A default multiplicity's base** (`Subsetting.general`/`target` on a `Multiplicity`: ours `Base::naturals`, the pilot `Base::exactlyOne`). Ours-right, a deviation by decision already recorded in `implicit-specialization-audit.md`: `checkMultiplicitySpecialization` (KerML 1.1 §8.3.3.1.9) names `Base::naturals` only, and `exactlyOne` is the pilot's default for a feature's multiplicity.
- **Owned collections that now list implied elements** (`ownedRelationship` present-different +23052, `ownedSpecialization` +9388, `ownedSubsetting` +5944, `ownedElement`/`ownedMember` equal → different or indeterminate on expressions and usages, `isImpliedIncluded`-bearing memberships' `visibility` +5147). The lists are compared in order, and the two sides order implied relationships among the written ones differently (the pilot appends them as its transformation runs; ours states them after the written ones of their kind). The unnamed-element key counts same-metaclass siblings in that order, so where the orders differ an implied relationship is paired with a different one of its metaclass and its ends, visibility and owned element read as different, or as indeterminate where the reference has no key. This is the residue behind the ours-only and pilot-only implied elements too; a key by owner and target was measured and rejected (it lost 8755 matches for 5790 gained on two roots, since several implied relationships of one owner share a target on one side and not the other).
- **The inherited family** (`inheritedMembership` present-different +16270 against ours-missing −12166, and the same on `inheritedFeature`, `featureMembership`, `feature`, `member`, `membership`). The rows that were ours-missing because structure mode reached no implied base are now stated; they differ where the matched implied bases differ as above and in the order of bases already adjudicated in step 5.
- **Documents compared without their implied relationships** (`oursWithoutImplied` 7; `oursUnconvertible` stays 0). The inclusion refuses a document in which an implied relationship belongs to an element the output does not write, since writing the others would state a partial set as complete (KerML 1.1 §8.3.2.1.2: `isImpliedIncluded` says all of them are there). A document refused when converted by itself is converted again with the other documents of its root beside it, and falls back only if it is still refused: `examples/self-model/views.sysml`, `pilot-examples/Vehicle Example/Annex_A_VehicleViews.sysml` and `training/42. Views/Views Example.sysml` filter on metadata a sibling file declares, convert that way and are compared with their implied relationships. The differential compares a document that stays refused as it is written without implied relationships, so it keeps the matches it had: 187 matched elements before and after. Its pilot-side implied elements stay pilot-only. All seven are specification examples, each refused with `cannot convert an implied relationship, or an element held for one, of the element at <file>:<line>:<column>: it, or the element it is implied for, is not written in this output`, on a name the fragment uses and no file of the corpus declares (the specification's own text abridges the declaring package):

  | File | Refused at | Undeclared name |
  |---|---|---|
  | `spec-examples/kerml/7.2.5.4/5.kerml` | 8:32 `private import NA::*[@Approved];` | `Approved` (and `NA`, `Annotations`) |
  | `spec-examples/kerml/7.4.14/2.kerml` | 13:18 `filter @Annotations::ApprovalAnnotation and` | `Annotations` |
  | `spec-examples/kerml/7.4.14/3.kerml` | 11:41 `public import DesignModel::**[@ApprovalAnnotation and approved and level > 1];` | `ApprovalAnnotation` |
  | `spec-examples/kerml/7.4.14/4.kerml` | 12:34 `@ApprovalAnnotation and` | `ApprovalAnnotation` |
  | `spec-examples/sysml/7.5.4/1.sysml` | 13:18 `filter @ApprovalMetadata::Approval and` | `ApprovalMetadata` |
  | `spec-examples/sysml/7.5.4/2.sysml` | 11:41 `public import DesignModel::**[@Approval and approved and level > 1];` | `Approval` |
  | `spec-examples/sysml/7.5.4/3.sysml` | 12:34 `@Approval and` | `Approval` |

  The refusal is correct by the specification in all seven and none is a gap against a clause: a name that resolves to nothing is not a valid model (KerML 1.1 §8.2.3.5), no clause says what an export states for one, and `validateElementIsImpliedIncluded` forbids stating part of the implied set as the whole. The filters leave the operand expression of the unresolved `@Type` out of the output, where the pilot writes the element with nothing referenced; that is a difference of tools on an invalid input, not adjudicated to either side. A succession to an end no file declares (`first action1 then join1;` in `spec-examples/sysml/7.17.3/4.sysml` and `8.sysml`) had been refused the same way; the conversion this record was last merged with writes the unresolved end, so both convert and are compared with their implied relationships.

  Present-equal on the seven is 3366 → 3228. Ours-right, not matched to the pilot: our output for them is what it was, and the 138 are values the pilot now states with its implied relationships in them: `isImpliedIncluded` 60, `ownedRelationship` 30, `ownedMembership` 20, `ownedElement` 14, `ownedMember` 14.
- **A control node's body members** (`pilot-examples/Simple Tests/ControlNodeTest.sysml`: 33 → 84 matched, 620 → 1410 present-equal, none pilot-only). `fork F { in a; }` is a valid model whose declared member the conversion had dropped; the member is written, and its implied Subsetting with it, so the file is compared with its implied relationships.
- **Implied Subsettings the specification requires and the semantic model had lacked**, found in this differential and added: `Metadata::metadataItems` from a prefix metadata usage, `@M;` and `#M part c;` (SysML v2 §8.3.25 `checkMetadataUsageSpecialization`; an `@ElementId` or `@ProjectRef` annotation is written as an id, so it states none); `Base::things` from the argument Feature of an invocation whose function does not resolve (KerML 1.1 §8.3.3.3 `checkFeatureSpecialization`); `Items::Item::subparts` from a `view` nested in a view and from a view's `render asX;` (SysML v2 §8.3.11 `checkPartUsageSubpartSpecialization`). The `render` short form is composite (SysML v2 §8.2.2.6.2 note 1 lists no exception for it); commit `531f76815b` had pinned it as "stays a reference" and cited no clause. There are 36 short forms in 12 files; the model and the exported graph were compared usage by usage in two roots (21 under `examples`, 4 in the training corpus) and not in the pilot corpora or the specification examples. The sample behind `Base::things` was not exhaustive. The structure differential (`structure_differential_expected.txt`) follows the composite short form in its `examples` root: `Feature::isComposite` and `Usage::isReference` no longer differ on any element, so the two rows go, and `Namespace::member`, `Namespace::membership`, `Type::feature`, `Type::inheritedFeature` and `Type::inheritedMembership` are equal on one more element per short form, 22 there with the refinery example's `render OpenSysMLRenderings::asCaseDiagram;` (`examples/refinery-flare-relief/views.sysml`).
- **Written feature chains (our gap, fixed in a separate PR).** For `d.c.n` as an operand (KerML 1.1 §8.2.5.8.2) and as an assignment target (SysML v2 §8.2.2.17.5) the notation maps to one expression on `d` that owns one Feature with the chainings `c`, `n`, and that Feature subsets `Base::things` (KerML 1.1 §8.3.3.3 `checkFeatureSpecialization`). Ours writes one nested FeatureChainExpression per segment, so the owned Feature and its Subsetting are absent. It is not changed here for three reasons: the parser's tree holds one member per chain node; the semantic model derives the implied set (parameters, Redefinitions, binding connectors, held chains) per node; and Turtle shares the exported graph, so its output, its reader and the round-trip baselines would move with api-json.
- **Values equal before the inclusion and not after** (measured element by element against the tree this was merged with: 128819 values, 78195 of them `isImpliedIncluded`; the rows above net them against the gains). 126877 are the readings above: the two sides were equal while neither stated its implied relationships (`isImpliedIncluded`, the owned collections, the order of inherited bases). The rest is what this repository's conversion already did under `-include-implied`, which the differential compares here for the first time; this change does not cause it and does not fix it.
  - **Ours states what the pilot does not, or orders it differently (1815 values; adjudicated class by class below).** `ownedSpecialization` 562 and `ownedSubsetting` 559 (`part p1 :> p2;` in `pilot-examples/Simple Tests/PartTest.sysml`: ours lists an implied Subsetting to `Parts::parts` beside the declared one, the pilot the declared one alone); `ownedSubclassification` 7 (`class X :> A;` in `kerml-examples/Simple Tests/Imports.kerml`, the same shape); `ownedTyping` 5 and `ownedTypeFeaturing` 5 (the owned cross feature `inCart` in `kerml-examples/Association Examples/ProductSelection_N_ary.kerml`: an implied typing by `ShoppingCart`); `ownedFeatureMembership`, `ownedMember` and `ownedMembership` 22 each (the second `accept` of `a1` in `pilot-examples/Simple Tests/ActionTest.sysml`: a second, implied FeatureMembership); `usage` 232 (the `while` loop of `ChargeBattery` in `training/17. Control/Control Structures Example.sysml`: ours adds `Actions::Action::subactions::this`); `featureMembership` 109, `feature` 101 and `inheritedFeature` 101 (the loop variable of `ComputeMotion` in `training/20. Assignment Actions/Assignment Example.sysml`: `Base::Anything::self` before `Base::things::that`, the pilot the reverse); `type` 22 and `definition` 22 (`explanation = engineTradeOffAnalysis;` in `pilot-examples/Metadata Examples/RationaleMetadataExample.sysml`: ours `TradeStudies::TradeStudy` through the implied Subsetting of the bound value, the pilot `Base::Anything`); `behavior` 18 (the condition of `if selectedSensor != null` in `spec-examples/sysml/7.17.11/2.sysml`: ours adds `Performances::BooleanEvaluation` to `BaseFunctions::'!='`); `actionDefinition` 2 and `occurrenceDefinition` 2 (`untilTest` of `loop1` in `spec-examples/sysml/8.4.13.10/2.sysml`: ours adds `Calculations::Calculation`); `inheritedMembership` 1 (`'Part Structure View'` in `spec-examples/sysml/7.26.2/1.sysml`); `featuringType` 1 (`onOffCmdFlow` in `pilot-examples/Flashlight Example/Flashlight Example.sysml`).
    The 1815 were measured element by element against the pilot's recorded export and grouped by the property, the metaclass and the relationships each side owns. The specification decides each class; the pilot's output is evidence, not the rule.
    - **Defects of ours, fixed.** (1) *An implied Specialization beside an owned one with the same or a more specific general* (the `PartTest` and `Imports` shapes above, and every usage that states `:>`, `:>>` or `::>`): KerML 1.1 §8.4.2 leaves the implied Specialization out when an ownedSpecialization has the same general or one that specializes it, and a ReferenceSubsetting is an ownedSpecialization; the redundancy rules had read only the supertypes inheritance uses, which a ReferenceSubsetting is not among. (2) *A bare `variant x;`* is a ReferenceUsage (SysML v2 §8.2.2.6.4 VariantReference), so no kind's base (`Parts::parts`, `Actions::actions`) is implied for it. (3) *A metadata body's `k = 5;`* owns the Redefinition of the feature it names, so `checkFeatureValuationSpecialization` (KerML 1.1 §8.3.3.3), which holds only of a feature whose ownedSpecializations are all implied, implies no Subsetting of the value's result. (4) *A composite `snapshot` or `timeslice`* subsets `Occurrences::Occurrence::suboccurrences` beside `snapshots` or `timeSlices` (SysML v2 §8.3.9 `checkOccurrenceUsageSuboccurrenceSpecialization`; neither library feature subsets `suboccurrences`). The portion Subsetting itself follows `portionKind` alone (`checkOccurrenceUsageSnapshotSpecialization`, `checkOccurrenceUsageTimeSliceSpecialization`): a `snapshot part` or `timeslice part` in a part states it beside `Items::Item::subparts`, one at package level beside `Parts::parts`, and a `ref snapshot` or `ref timeslice` states it alone, where each had stated none. A `variant snapshot part` states it too; `portionKind` being a property of OccurrenceUsage, a `snapshot attribute` states none. (5) *A port owned by a part* subsets `Parts::Part::ownedPorts` whether or not it is composite (SysML v2 §8.3.12 `checkPortUsageOwnedPortSpecialization` reads the owning type alone); an `end port` of a connection or interface definition and a `ref port` had subsetted `Ports::ports` (`p1` of `connection def A` in `pilot-examples/Simple Tests/ConjugationTest.sysml`). A flow is an action and no part (SysML v2 §8.3.16.2 FlowDefinition, §8.3.16.3 FlowUsage), so the clause does not reach a port a flow definition or usage owns, composite or not: it subsets `Ports::ports` (`end port supplierPort : FuelOutPort;` of `flow def FuelFlow` in `training/13. Flows/Flow Definition Example.sysml`). (6) *A usage that names what it references stays composite* unless it is an event occurrence usage: SysML v2 §8.2.2.6.2 lists the referential usages (`ref`, an end, a directed usage, `perform`, `exhibit`, `include`, and the kinds that are always referential), and a ReferenceSubsetting alone is not among them. So `require r;` in a requirement or an objective subsets `Requirements::RequirementCheck::constraints` beside its reference (§8.3.20.4 `checkConstraintUsageRequirementConstraintSpecialization`; `objective obj { require massReq; }`), `requirement r1 ::> r;` in a requirement `RequirementCheck::subrequirements` (§8.3.21 `checkRequirementUsageSubrequirementSpecialization`), and an `assert` or `assert not` of a named constraint `Constraints::assertedConstraintChecks` or `negatedConstraintChecks` (§8.3.20.2 `checkAssertConstraintUsageSpecialization`), with `Items::Item::checkedConstraints` where an item or part owns it; the conversion had read every such usage as a reference and stated the kind's base, which rule (1) then left out as redundant, so nothing was stated. (7) *An `include use case` in a part* is a perform action usage (§8.3.25.3 IncludeUseCaseUsage) and subsets `Parts::Part::performedActions`; it had subsetted `ownedActions`. A flow being no part, what a flow definition or usage includes, performs or exhibits (`perform action`, `exhibit state`) subsets `Performances::Performance::enclosedPerformances` and neither `performedActions` nor `exhibitedStates` (`checkPerformActionUsageSpecialization` and `checkExhibitStateUsageSpecialization` read an owning PartDefinition or PartUsage). The re-record with these, all nine roots, against the record before them, fragment by fragment (113 fragments move): 140 implied relationships of the pilot are matched that were pilot-only and 4 that were matched are pilot-only (next paragraph), 136 net; 1942 fewer elements are ours-only and none more; present-equal +3373 and −22, present-different −2349 and +97, ours-missing −32, pilot-missing +135 and −12.
    The 4 matches lost are the pilot stating a redundant implied Subsetting where ours, under (1) and (3), states none; with each match its own values leave the comparison, which is the whole of the 22 fewer present-equal (8, 6 and 8 in the three files); the 97 more present-different are values of newly matched relationships, in 14 fragments that each gain matches. `selectedProduct1` of `SingleProductSelection3` in `kerml-examples/Association Examples/ProductSelection_OwnedEnds.kerml` (`subsets selectedProducts`): the pilot states the owned Subsetting and an implied one to the same `selectedProducts`, which KerML 1.1 §8.4.2 leaves out. `classificationLevel = ClassificationLevel::secret;` under `#Security #Classified metadata Classified` of `z` in `pilot-examples/Simple Tests/MetadataTest.sysml`, and `toolName = …;` and `uri = …;` of `metadata ToolExecution` in `training/39. Metadata/Metadata Example-2.sysml`: the pilot states an implied Subsetting to `Base::things` beside the owned Redefinition, whose redefined feature already specializes it; it states none for the same assignment in the `@Classified` bodies of `x` and `y` or the six `@ToolVariable { name = …; }` bodies of the second file, and ours had stated the implied Subsetting of the value's result that (3) removes.
    - **Ours right, the pilot states less.** *A composite part in a state or action* subsets `Occurrences::Occurrence::suboccurrences` (SysML v2 §8.3.9 `checkOccurrenceUsageSuboccurrenceSpecialization`; `counter` of `Counting` in `AssignmentTest.sysml`); the pilot states `Parts::parts` alone. *An `event` in an occurrence* subsets `Occurrences::Occurrence::timeEnclosedOccurrences` (SysML v2 §8.3.9 `checkEventOccurrenceUsageSpecialization`); the pilot states the ReferenceSubsetting alone. *An `accept` action's second, implied FeatureMembership* is the BindingConnector between its payload parameter and the inherited one (SysML v2 §8.3.17 `checkAcceptActionUsageReceiverBindingConnector`; `ownedFeatureMembership`, `ownedMember`, `ownedMembership` 22 each). *An operator expression that is a condition* is a BooleanExpression, whose type specializes `Performances::BooleanEvaluation` (KerML 1.1 §8.3.4.7 `checkBooleanExpressionSpecialization`; `behavior` 18, `actionDefinition` and `occurrenceDefinition` 2). *A feature bound to a value with no stated type* takes the type of the value's result through the implied Subsetting (`type` and `definition` of `explanation = engineTradeOffAnalysis;`; the pilot answers `Base::Anything`). *An end annotated `#cause` or `#effect`*, and any other usage under semantic metadata whose `baseType` is a feature, subsets that feature under (4); the pilot states it for a definition and not for these usages (8 `Usage.ownedRelationship` in `pilot-examples/Cause and Effect Examples/CauseAndEffectExample.sysml` moved from equal to different with the fix, and 2 `Subsetting` elements in `examples/disposal-team-demo/team.sysml` from (5)).
    - **Order only.** `featureMembership`, `feature`, `inheritedFeature` and `usage` hold the same elements in another order (`Base::Anything::self` before `Base::things::that`). KerML 1.1 §8.3.3.1 derives `inheritedMembership` from the ownedSpecializations and gives no order among the generals of implied ones, so neither order is a defect; with the implied Specializations now equal, the `featureMembership` values the redundant ones had reordered are no longer different.
    - **The pilot's transformation or reference resolution.** `Imports::S::Y` and the redefinitions whose pilot target is a feature its transformation added (`vehicle_b_engine4cyl::engine` and its attributes in `Annex_A_VehicleViews.sysml`): the two sides resolve the same name to different elements, the class of the filtered-import reading below. *A name two imports bring for distinct elements* (`class X :> A;` under `import P::*; import Q::**;` in `Imports.kerml`, `subject vehicleAlternatives :> vehicle_b;` in the vehicle model) is hidden in ours and resolved to one of them by the pilot, so ours states the kind's base where the pilot's general reaches it; a difference of tools on a name that is not distinguishable (KerML 1.1 §8.3.2.4 `validateNamespaceDistinguishibility`), not adjudicated to either side. A feature whose stated generals form a cycle (`feature x :> z;` in `Circular.kerml`) reaches `Base::things` through none of them, so ours states it and the pilot does not.
    - **Ours states more than a clause requires, open (20 values).** `end feature redefines earlierOccurrence : MyDry;` in `A-3-8-ChangingFeatureValues.kerml`, a `feature` typed by a behavior: ours states an implied Subsetting of `Performances::performances` and names `checkStepSpecialization` for it, which holds of a Step, and this Feature is not one; `checkFeatureOccurrenceSpecialization` (KerML 1.1 §8.3.3.3) asks for `Occurrences::occurrences`, which the redefined feature reaches. The Subsetting is true of every value (the type is a Performance) and no clause forbids it; the semantic model reads a behavior-typed feature as a performance throughout (`TestW7AInteractionTypedFeatureSubsetsPerformances`), so it is left for a change of that reading and not narrowed in the export alone.
    - **Our gap, open.** *An association with more than two ends* (`kerml-examples/Association Examples/ProductSelection_N_ary.kerml`, and the owned cross features of `ProductSelection_OwnedEnds` and `ProductSelection_UnownedEnds`; 5 `ownedTyping`, 5 `ownedTypeFeaturing` and 9 `ownedSpecialization` values): KerML 1.1 §8.4.4.5 makes the cross feature of an end of an n-ary association a chain whose first feature is typed by the Cartesian product of the other ends, and the pilot states an implied CrossSubsetting to it. Ours derives cross features for binary associations only and states the kind's base (`Occurrences::occurrences`, `Items::items`) and a second TypeFeaturing instead. Not fixed here: it needs the product feature as an element of the model, which the semantic layer does not hold.
    The classes were measured on the 562 `ownedSpecialization`, 5 `ownedTypeFeaturing` and 22 `ownedFeatureMembership` values, of which 477, 0 and 0 were equal after fixes (1) to (3); the derived properties (`usage`, `feature`, `type`, `behavior`) were read from the examples named above and follow from the owned ones, and were not grouped value by value.
  - **A derived value ours answers without implied relationships and leaves out with them (76 values; a defect of ours, since fixed in part: the implied derived-value re-record below, which also says what still drops).** `function` 15 (the same `selectedSensor != null`: `BaseFunctions::'!='` without, absent with); `calculationDefinition` 2 (the same `untilTest`); `type` 6 (`sameThing` of `binding ab of a = b;` in `kerml-examples/Simple Tests/Connectors.kerml`: `Connectors::A` without, absent with, and its `feature`, `featureMembership`, `inheritedFeature` and `inheritedMembership` with it); `endFeature` 4 (`bindmSIHBL::sameThing` in `kerml-examples/KerML Spec Annex A Examples/A-3-7-DecisionsAndMerges.kerml`); `feature` 13, `inheritedFeature` 13 and `featureMembership` 17 (`in tank` of `isFull` in `spec-examples/sysml/7.20.2/1.sysml`); `usage` 4 (`owner` of `SoleOwnership` in `spec-examples/sysml/7.13.2/12.sysml`); `importedMembership` 2 (`ClientA` in `testdata/filters/namesake_a.sysml`, with its `member` and `membership`). The two examples named for `feature` and `usage` are not among the fixed: `in tank : FuelTank` and `end [1..*] item owner : LegalEntity` are typed by names those two files do not declare, and what `tank` of `isFull` and `owner` of `SoleOwnership` inherit through their implied Redefinition of such a feature stays unstated (7 values: `feature`, `inheritedFeature` and `featureMembership` of each, and `usage` of `owner`).
  - **A filtered import under the pilot's transformation (73 values; the pilot's output and the order of its bridge).** Once the transformation has added the implied relationships, the pilot answers `isModelLevelEvaluable` `false` for a filter condition it answered `true` for (`@Meta::Safety` in `private import LibA::*[@Meta::Safety];`, `testdata/filters/namesake_a.sysml`), and the filter package's `importedMembership` is empty where it held `LibA`'s membership of `belt`; ours left the property out with its implied relationships (the defect above, since fixed), so 37 filter packages no longer compared it. The bridge runs `transformAll(true)` before anything resolves a reference, so a name reached only through such an import is linked after the filter stopped selecting: `part a :> belt;` in the same file has an unnamed, unowned `Feature` as its `general` where the pilot had `LibA::belt`, and the reference has no key (`general`, `target` and `relatedElement` 9 each, `subsettedFeature` 6, `superclassifier` 3, in five files). The bridge now resolves every input before the transformation (next reading), which gives `LibA::belt` again and leaves the import empty.
- **The bridge resolves its references before the pilot's transformation** (`scripts/pilot-json-exporter/ExportJSON.java`; the pilot record re-exported once, all nine roots). Measured on the pilot's side alone, the two exports compared element by element under the same keys: 320 of 957 files move, 104961 values on elements keyed in both, and the transformation generates 20285 more `TypeFeaturing`, 9994 `Redefinition`, 9958 `Feature`, 122 `Subsetting`, 7 `ReferenceUsage` and 1 `InterfaceUsage` elements and no longer generates 3624 `Feature`, 3623 `Redefinition`, 3623 `TypeFeaturing`, 7 `Subsetting` and 4 `Subclassification`. None of it is a change to this repository's output. By class, one worked case each:
  - **An expression is featured by its owner's featuring type** (102843 values, all nine roots; `featuringType` 37732, `ownedRelationship` 10329, `ownedTypeFeaturing` 10329, `ownedElement` 13579, `target` and `relatedElement` 13578 each, `ownedRelatedElement` 3660, `member` 58). `attribute charge = 0.8;` in `examples/rdf-interop-demo.sysml`: the pilot's `LiteralRational` owned no `TypeFeaturing` and had no `featuringType`; it now owns an implied one whose featuring type is a `Feature` the `TypeFeaturing` owns (`checkExpressionTypeFeaturing`, KerML 1.1 §8.4.2). Ours stated the featuring type already, so `LiteralString.featuringType` goes from 1140 pilot-missing to 1147 present-different and the like on each expression metaclass; the two sides key the generated feature differently, the open reading above (*The featuring type of a nested feature*), which this grows and does not change. The same resolution moves where the pilot hangs a generated featuring feature (`attribute mass` in `examples/disposal-team-demo/team.sysml`: under `OperatorExpression[0]` where it was under `Multiplicity[0]`, 3622 `Multiplicity.ownedElement` now empty) and keys 6333 `TypeFeaturing` targets that were unresolved references (`ActionSemantics::IterateSequence` in `examples/parser_features_demo_action_semantics.sysml`); 491 expressions gain a `featuringType` that is still an unkeyed library feature (`corner#(1)` in `examples/expressions-demo.sysml`). In the committed rows: `TypeFeaturing.target` present-equal +3565, present-different +6283, indeterminate −1829.
  - **A second implied Subsetting beside the one for a bound value** (1133 values in 7 roots; `ownedSpecialization` 168, `ownedRelationship` 168, `ownedSubsetting` 164, `general`, `subsettedFeature`, `target` and `relatedElement` 53 each, `owningRelationship` 37, `membership` 221 and `member` 163 through the new general). `attribute useE = MathConstants::e;` in `examples/semantic-layer/demo.sysml`: the pilot stated one implied `Subsetting`, to the feature generated for the value; it now states `Base::dataValues` first and that one second (`abstract connector c2 = c1;` in `kerml-examples/Simple Tests/Connectors.kerml`: `Links::links`). Ours states the one to the value's feature. Not adjudicated to one side: `checkFeatureDataValueSpecialization` and `checkConnectorSpecialization` (KerML 1.1 §8.4.2) are met directly or indirectly, and the value's feature specializes the base, so the pilot's second is redundant and not forbidden. The key counts same-metaclass siblings in order, so the pilot's `Subsetting[0]` is now paired with ours and reads different.
  - **A second implied Redefinition of a parameter** (52 values in 5 roots; `ownedRedefinition` 38, `redefinedFeature` 14). The target parameter of `assign x := 1;` in `pilot-examples/Simple Tests/AssignmentTest.sysml`: the pilot stated a `Redefinition` of `Actions::Action::assignments::target` and now states `Actions::assignmentActions::target` before it. The pilot's own two are compared with ours' one as the reading on owned collections says.
  - **A reference reached only through a filtered import is keyed** (87 values in 2 roots: `general`, `target` and `relatedElement` 10 each, `subsettedFeature` 6, `superclassifier` 4, the 36 of the reading above and 4 more in the same files; `inheritedMembership` 23, `featuringType` 8, `nestedMetadata` 6, `ownedSubclassification` 4, and `feature`, `featureMembership` and `inheritedFeature` 2 each in `training/27. Occurrences/Time Slice and Snapshot Example.sysml`). `part a :> belt;` in `testdata/filters/namesake_a.sysml`: `general` is `LibA::belt` where it was an unnamed, unowned `Feature`; `Test` in `kerml-examples/Simple Tests/Filtering.kerml` has one `Subclassification`, of `Filtering::DesignModel::System`, where the pilot had added an implied second for the general it could not resolve. Pilot corrected by the bridge's order; ours stated the resolved reference throughout. A test of the tools module pins it (`TestTheBridgeResolvesReferencesBeforeItTransforms`).
  - **The order of inherited members** (846 values in 6 roots: `membership` and `member` 164 each, `inheritedMembership` 154, `feature`, `featureMembership` and `inheritedFeature` 117 each, `usage` 9, `type` 4). `sameThing` of `edgeBinding` in `examples/parser_features_demo_binding.kerml`: the same members, the ones inherited through the newly generated general listed first. The order of bases, already adjudicated in step 5.

  What that re-record moved in the committed rows beside it was the tree it was merged with (assignment targets and their features); the two were recorded together and are not separated row by row. Net over the record then: matched 252563 → 255821, present-equal 4027632 → 4050320, present-different 588947 → 610687 (`isImpliedIncluded` +23506 and `isImplied` +2809 on the elements newly matched, the two deviations by decision above; `featuringType` +10910; `target` and `relatedElement` +6714 each), ours-missing 79160 → 83681 (`TypeFeaturing.ownedRelatedElement` +2725, `ownedElement` +1445: the pilot's `TypeFeaturing` owning its featuring feature, the open reading), pilot-missing 236124 → 232692. The figures at the head of this entry are those of the record as it stands: recorded once more, with no new pilot export, on the merge with the written feature chain and unresolved connector end changes. An assignment through a chain (`assign counter.count := 0;`) converts with its implied relationships again, where that merge had left three documents refused.
- **Not attributed.** Pilot-only implied Subsettings to `Items::Item::subparts` on 37 `PartUsage` and 5 `InterfaceUsage` elements in `oosem-demo`, `hdbk1009-demo`, `mosa-demo`, `npr7150-demo` and `npr7123-demo`, and 74 more in `Annex_A_VehicleViews.sysml`, measured before the fixes above and while that file was still compared without implied relationships; their shape was not found.

Re-recorded on the implied-subsetting feature-type change (`Feature::type` unions the types of the features a feature subsets through its implied relationships as well, KerML 1.1 §8.3.3.3.4 `deriveFeatureType`; the element form still states the typings alone and moves only where it already read the semantic model, the types of a standard-library feature the document's feature subsets, redefines or references, which now carry that library feature's own implied types): no element match moved; 10 fragments move in 5 roots, 22 `ActionUsage` elements in 5 rows each and one `Feature`. The action usages are the bodies of an `if`, a `while` and a `loop`: 10 in 6 fragments of `spec-examples` (`Sysml 7.17.11` examples 2 and 3, `7.17.12` examples 2 and 3, `8.4.13.10` examples 1 and 2), 5 in `pilot-examples/Simple Tests/StructuredControlTest.sysml`, 4 in `examples/parser_features_demo_action_semantics.sysml`, 2 in `training/17. Control/Control Structures Example.sysml` and 1 in `pilot-validation/03-Function-based Behavior/3a-Function-based Behavior-3.sysml`: `in action body1 redefines Actions::WhileLoopAction::body` was typed by the `Occurrences::Occurrence` the library's `body` inherits and is typed now by the `Actions::Action` that `body`, an action usage, takes from its implied subsetting of `Actions::actions` (SysML v2.1 §8.3.16.6 `checkActionUsageSpecialization`), `Occurrence` leaving as its supertype, which is the pilot's answer. `type`, `definition` and `occurrenceDefinition` move 22 values each from present-different to present-equal, and `actionDefinition` and `behavior` 22 each from ours-missing to present-equal, an `Occurrence` being no `Behavior`. The one `Feature.type` value, present-different to present-equal, is in the training example: a feature of the condition `until charging.monitor.charge >= 100` that is typed by what the loop's body `charging` is typed by. Present-equal 4213947 → 4214058, present-different 632518 → 632451, ours-missing 85420 → 85376. No row lost a present-equal value. A library feature with no implied type of its own moves nothing: `end port p1 subsets Links::Link::participant` is still typed by `Base::Anything`, the family of the entry below.

Re-recorded on the implied derived-value change (#2415: derived values the conversion answers without implied relationships and left out with them, among the 76 of the defect above and what read through them, are answered with them). Three derivations refused once the implied relationships were in the model. `Expression::function` and `CalculationUsage::calculationDefinition` read the types of the feature in their range, and an implied Redefinition adds one: `selectedSensor != null` as the test of an `if` is typed by `BaseFunctions::'!='` and redefines `Actions::IfThenAction::ifTest`, a `Performances::BooleanEvaluation`; `Feature::type` is ordered, the feature's own typings first (KerML 1.1 §8.3.3.3.4), and the property is the first of them where two had been refused as an invalid cardinality. A feature that specializes `Links::SelfLink::thisThing` or `sameThing`, as the ends of every binding connector implicitly do, was refused for the specialization cycle those two library features declare between themselves (KerML §9.2.3.1); a cycle the standard library declares is the specification's own and what is derived through it is complete, so only a cycle a model wrote refuses. The type argument of a filter's `@T` was read from the general types of the operator's parameter, which the parameter's implied Redefinition widens; it is the type the parameter's own FeatureTyping states. No element match moved; 38 fragments move, in every root but `probes` and `manual-examples`. Ours-missing 85420 → 85046, present-equal 4213947 → 4214002, present-different 632518 → 632835, pilot-missing 241463 → 241520, absent-both 4188493 → 4188454, indeterminate 203207 → 203209. No row lost a present-equal value and none gained an ours-missing one. Present-equal gains `type` 20, `function` 16, `definition` 4, `endFeature` 4, `usage` 4, `calculationDefinition` 2, `importedMembership` 2 and one each of `featureMembership`, `inheritedMembership` and `membership`. The values that leave ours-missing for present-different are lists the readings above already hold: `feature`, `featureMembership`, `inheritedFeature` and `inheritedMembership` 22 each and their `member` and `membership` (the order of inherited members, and the `?` of an unkeyed library reference), and the `importedMembership` 34, `member` and `membership` of a filtered import or expose, which ours filters and the pilot, whose condition stops being model-level evaluable under its transformation, leaves unfiltered or empty. The 39 `importedMembership` values that leave absent-both for pilot-missing are those filter packages where the pilot's list is empty (`expose Robot::**[@Robot::Critical];` in `examples/disposal-robot-demo/robot.sysml`), the pilot's output as the filtered-import reading above has it; `Feature.definition` 16 and `Feature.usage` 2 pilot-missing are the SysML properties of a KerML feature the rows beside them already hold. A fourth derivation, recorded after those three: a recursive import or expose (`expose SystemModel::**;`) reaches the result parameter of an operator expression (`limit <= 5`), whose name is that of the library function's unnamed `return` it redefines once the implied relationships are stated; the redefinitions of a library feature the document only references were looked for in the document, the name was refused and the import list with it. They are read from the semantic model. No element match moved; 6 fragments move (`general-views-demo/vehicle.sysml`, `oosem-demo/oosem-demo.sysml`, `refinery-flare-relief/views.sysml`, `Annex_A_VehicleViews.sysml`, `SysML v2 Spec Annex A SimpleVehicleModel.sysml`, `VehicleGeometryAndCoordinateFrames.sysml`): ours-missing 85046 → 85004, present-different 632835 → 632874, present-equal 4214002 → 4214005, no row losing a present-equal value or gaining an ours-missing one. `importedMembership`, `member` and `membership` 13 each leave ours-missing for present-different (7 `ViewUsage`, 6 `Package`: the readings of an import list above), and `name`, `memberName` and `ownedMemberName` of one such parameter become equal. The derived census moves with it (`derived_census_records.tsv`): `Element::shortName`, `Membership::memberShortName` and `OwningMembership::ownedMemberShortName` of 107 such parameters each (pilot-examples 75, examples 16, pilot-validation 9, spec-examples 5, kerml-examples 1, probes 1) were not derived and are now empty, as the pilot has them; no value count moves. The external-form baseline of the normative schema gate (`tests/export/testdata/api_json_normative_schema_external_form_baseline.json`) moves toward the schema for the same reason: invalid elements 487 → 484, with the 3 missing-required `shortName` and 3 `ownedMemberShortName` gone and no other figure changed.

  **What still drops.** Not every value answered without implied relationships is answered with them, and the 76 are not all restored: the 7 values of the two named examples stay unstated for the unresolved type, so 69 are, counted as the 76 less those 7 rather than taken again value by value. Measured on this side alone, each of the 950 model files under `examples/` and `tests/testdata/` converted on its own with `-inherited-members` (47 do not convert alone): 2282 values were stated without implied relationships and absent with them before this change, 587 after. By group, with the reason the conversion records for the omission:
  - **Inherited members and `usage` of a feature with an implied Redefinition (145 values, 23 elements in 11 files; "has unresolved specialization references").** `membership`, `member`, `inheritedMembership`, `inheritedFeature`, `featureMembership` and `feature` 23 each, `usage` 7. The two named examples are here. 74 are in eight files that name something they do not declare (`LegalEntity`, `FuelTank`); a value that depends on an unresolved name is refused, and with the type declared both shapes are stated without implied relationships and with them (`TestImpliedRelationshipsRefuseThroughAnUnresolvedType`). The other 71 are in three files that import a package another file declares (`ServerSequenceRealization-3.sysml`, `ServerSequenceOutsideRealization-3.sysml`, `refinery-flare-relief/use-cases.sysml`); converted together with the files beside them, none of the 71 drops.
  - **`definition`, its subsetting `*Definition` properties and `type` (289 values in 7 files; "typing target unavailable" for `type`).** `definition` 65, `type` 58, `occurrenceDefinition` 57, `itemDefinition` 57, `partDefinition` 52. 278 are in four files of `examples/self-model` (`surfaces` 131, `identity` 63, `execution` 56, `queries` 28), each converted without the files it imports from; the nine files of that model converted together drop none of them. The other 11 are in `VehicleIndividuals.sysml` and `Individuals and Roles-1.sysml` (4 each) and `TimeVaryingFeaturesEnhanced.kerml` (3 `type`), not traced further.
  - **`TransitionUsage.output` (151 values in 36 files).** Same on `develop`, no reason recorded. The self-model converted whole still drops 3 of them.
  - **`payloadType` (2 values, in `examples/self-model/identity.sysml` converted alone).** Same on `develop`, no reason recorded. The self-model converted whole does not drop them.

Re-recorded on the library feature-type change (`Feature::type` of a feature reads the types of a standard-library feature it subsets, redefines or references, or its chain ends in, from the semantic model — KerML 1.1 §8.3.3.3.4 `deriveFeatureType` — where a library feature the document only names answered nothing; a type another of the feature's types specializes is left out whether that specialization is stated or implied by the type's kind, §8.3.3.1.10 `checkTypeSpecialization`): no element match moved; 194 fragments move in 1049 rows, every one a `type` or a property that subsets it (`definition` and the `*Definition` of each usage kind, `behavior`, `function`). Present-equal 2643867 → 2648469, ours-missing 176304 → 170278, indeterminate 83108 → 84431 (lists that agree up to the unkeyed library references both sides state), present-different 176663 → 176764, pilot-missing 92699 → 92776. No row lost a present-equal value. `type` gains 1661 equal values and `definition` 1635, `attributeDefinition` 641, `occurrenceDefinition` 228, `itemDefinition` 117, `partDefinition` 104, `behavior` 69, `actionDefinition` 53, `function` 37, `calculationDefinition` 24, `constraintDefinition` 13, `portDefinition` 8, `requirementDefinition` 7, `stateDefinition` 5: the features typed only through a library feature (`first start then a`'s ends, `:>> Item::shape`, `redefines AnalysisCases::AnalysisCase::obj`). The 38 values that leave ours-missing for present-different are the document's implied-free answer beside the pilot's implied-included one, the family the `type` rows already hold: `end port p1 subsets Links::Link::participant` is typed by `Base::Anything` here and by the `Ports::Port` its implied subsetting of `Ports::ports` adds in the pilot, `in action body1 redefines Actions::WhileLoopAction::body` by `Occurrences::Occurrence` against `Actions::Action` (`Sysml 8.4.10.1 example 1`, `8.4.13.10 example 2`, `8.4.19.2 example 1`, the two geometry examples, the two `ServerSequence…-2` examples, `CartSample`, `Local Clock Example`); 7 `Feature.type` values leave present-different for present-equal (`TakePicture`, `A-3-5-TimingForStructures`). A usage whose semantic metadata names a `baseType` takes that feature's types with no Subsetting stated (KerML §8.3.4.12.3 `checkMetadataFeatureSemanticSpecialization`): `#derivation connection d` is typed by `DerivationConnections::Derivation` as `connection d : Derivation` is, and its 70 values leave ours-missing for the present-different those written typings already hold, the pilot adding the `Objects::BinaryLinkObject` that `Derivation` specializes (`cookbook`, `trace-3-derivation`, `trace-4-program`, `CauseAndEffectExample`). The 77 pilot-missing are `definition` on the KerML features this writer types as usages (`Feature.definition` 76, `Succession.definition` 1), a property the pilot's `Feature` metaclass does not have — the counts the `isReference` and `mayTimeVary` rows of the same metaclasses already carry.

Re-recorded on the standalone-featuring change (the element form's `featuringType` is the derived `Feature::featuringType`, which reads every TypeFeaturing of the feature, KerML 8.3.3.3.4 `deriveFeatureFeaturingType` — a `featuring f by T;` declaration of its own as well as a `featured by` clause — where it was the graph's `sysml:featuringType`, the clauses alone, which stays as the `featuringType` entry of `sysx:mappingValues`): no element match moved and one row moved, in one fragment. `kerml-examples/Simple Tests/Features.kerml` declares `feature y; featuring F of y by C;`, so `y` now states `featuringType` `C` where both sides stated none: `Feature.featuringType` absent-both 13 → 12 and pilot-missing 0 → 1 there, absent-both 2642516 → 2642515 and pilot-missing 92358 → 92359 overall. The pilot exports the declaration as a `TypeFeaturing` with `featureOfType` `y` and `featuringType` `C` and leaves `y` without a featuring type: its derivation reads the TypeFeaturings the feature owns. The clause reads them all, so the row is the pilot's gap and stays pilot-missing.

Re-recorded when a conjugated feature remains a feature: in `kerml-examples/Simple Tests/Features.kerml`, `spec-examples/kerml/7.3.4.2/4.kerml`, and `testdata/passes/f90_conjugation.kerml`, `feature fuelOutPort ~ fuelInPort;` now owns the implied `TypeFeaturing` by `Tanks` (KerML `checkFeatureFeatureMembershipTypeFeaturing`). Each relationship moves from pilot-only implied to matched, and each `Feature.ownedTypeFeaturing` moves one value from ours-missing to present-equal. Each newly matched relationship contributes one comparison to the existing `isImpliedIncluded` difference above; no previously equal comparison is lost.

Re-recorded on the accept-payload direction change (the payload parameter of an accept action or of a transition's trigger states `direction` = `inout`, as the `Actions::AcceptAction::payload` it redefines is, SysML v2 §8.4.13.6; before, `in`): 25 fragments move, the files that write an accept. The clause over the pilot, which exports the payload as `in`: `ReferenceUsage.direction` moves 38 values from present-equal to present-different (2458530 → 2458492, 177048 → 177086), and the `output` of the accept that owns each payload, with the `output` of an owner that inherits it, moves 77 values from absent-both to pilot-missing (2655345 → 2655268, 92790 → 92867), the payload now an output as well as an input (§8.3.17.2 `validateAcceptActionUsageParameters`). No element match and no other row moves.

Re-recorded on the accept node usage declaration (an accept node states a full usage declaration before `accept`, SysML.xtext `AcceptNodeDeclaration`): one fragment moves, `spec-examples/sysml/8.4.13.6/8.sysml`, refused at the parser before and compared now (`oursRefused` 38 → 37). Its elements join every bucket: matched 122494 → 122537, ours-only 16662 → 16666, pilot-only 25057 → 25014; present-equal 2494605 → 2495509, present-different 179480 → 179525, ours-missing 199607 → 199710, pilot-missing 94372 → 94403, absent-both 2696891 → 2697800, indeterminate 80942 → 80955. No other fragment moves.

Re-recorded on the nested-library-feature member change (a usage specializing a composite library feature nested in a type inherits through that feature's implied positional subsetting, so `action z :> Actions::TransitionAction::effect;` lists `Actions::Action::subactions::this` where it listed `Occurrences::Occurrence::this`, SysML v2 §8.3.6.4; a state's `entry action`, `do action` and `exit action` are perform action usages, referential, and subset no `subactions` or `subperformances`, §8.3.17.14, as the pilot exports them): 4 fragments move, each toward the pilot. `PerformActionUsage.featureMembership` moves 2 of 3 values from present-different to present-equal, and `feature` and `inheritedFeature` 2 of 3 to indeterminate, in each of `spec-examples/sysml/8.4.14.1/2` and `8.4.14.2/4`; `PartUsage.featureMembership` 1 value to present-equal and `feature`, `inheritedFeature` 1 to indeterminate in `examples/oosem-demo`; `OccurrenceUsage.usage` 1 value to present-equal in `pilot-examples/Individuals Examples/AnalysisIndividualExample`. In all, present-different 177086 → 177070, present-equal 2458492 → 2458498, indeterminate 77312 → 77322. No element match moves and no row moves away from the pilot.

Re-recorded on the semantic-metadata inheritance change (a type annotated with semantic metadata inherits through the `baseType` it implicitly specializes, SysML v2 §7.27.3, in the inherited-member family as in the symbol's members: `#goal constraint c;` lists what `constraint c :> goals;` lists; no specialization element is written for the implied general): no element match moved; 16 fragments move, 5 each under `examples` and `pilot-examples`, 3 under `manual-examples`, 1 each under `pilot-validation` and `training`, in 67 rows, every one a `member`, `membership`, `inheritedMembership`, `inheritedFeature`, `feature`, `featureMembership`, `usage`, `directedFeature`, `directedUsage`, `input`, `output` or `result` of an annotated type or of a type that inherits from one. Present-equal 2446855 → 2446986, present-different 176468 → 176154, ours-missing 196070 → 196055, indeterminate 76636 → 76834 (lists that now agree up to the unkeyed library references both sides state). `membership` and `inheritedMembership` gain 48 equal rows each, `usage` 24, and `member`, `feature`, `featureMembership` and `inheritedFeature` leave present-different, 31–47 rows each to indeterminate, in `mosa-demo`, `oosem-demo`, `hdbk1009-demo`, the Arrowhead examples, `14c-Language Extensions` and `User Keyword Example`. Two groups of rows move away from the pilot. The two `ConstraintUsage.result` rows of `RequirementMetadataExample` (`assume #goal constraint payloadMassLimit;`) go equal → different while the same elements' `input`, `output`, `directedFeature`, `directedUsage` and `usage` go to equal: this repository now answers `Requirements::RequirementConstraintCheck::result`, the result both sides answer for the written form `assume constraint c :> goals;`, where the pilot answers `Performances::BooleanEvaluation::result` for the keyword form alone — the pilot's inconsistency, not a difference in the implied general, since its `type` for these elements is `Goal` as ours is. The 13 `ItemUsage.featureMembership` and `usage` rows of `npr7123-demo` (`#stakeholderIdentificationAndExpectationsDefinition item expectations`) go equal → different, and its `feature` and `inheritedFeature` rows indeterminate → different: the items now inherit from the keyword's library `baseType` as the pilot's do, and with it the metadata usages a library item definition's body owns (`@MaturityExpectation { … }` in `NPR7123::StakeholderIdentificationAndExpectationsDefinition`), which this repository lists among the features of every type that inherits from a library type, written typing included (`item x : NPR7123::StakeholderIdentificationAndExpectationsDefinition;` lists the same five), and the pilot lists among the inherited memberships but not the features — a difference of the library member reader that these rows now show, not one of the implied general.

Re-recorded on the terminate-usage target change (a declared terminate action usage that names the occurrence it terminates, `action stop terminate process;`, owns the target expression its `sysx:expression` states, as the `terminate process;` statement does; before, the declaration wrote no target): two fragments move, both under `spec-examples`, the two files that declare such a usage. Ten more ours-only elements (15816 → 15826), the `FeatureReferenceExpression` of each target with its membership, its result `Feature` and that result's `ReturnParameterMembership` and referent `Membership`, which match nothing because the pilot owns the expression through a `ParameterMembership` and its `terminatedOccurrence` parameter (SysML.xtext `TerminateNode`), the shape the statement's row already differs by. In `Sysml 7.17.10 example 1` the `TerminateActionUsage` rows `ownedElement`, `ownedMember`, `ownedMembership` and `ownedRelationship` move one value each from ours-missing to present-different (196070 → 196066, 175497 → 175501), `terminate1` joining the unnamed `terminate this;` beside it. In `Sysml 8.4.13.8 example 1` the same four rows of `trm` move from absent-both to pilot-missing (2642516 → 2642512, 92358 → 92362): the pilot exports `action trm terminate occ;` as a plain `ActionUsage` owning nothing, so the row is the pilot's metaclass and the target is ours alone. No element match and no other row moves.

Re-recorded on the owned-member change (#2717: the element form's `ownedMember` is the derived `Namespace::ownedMember` — the `ownedMemberElement` of every `ownedMembership`, KerML 8.3.2.4.5 `deriveNamespaceOwnedMember` — where it was the graph's `sysml:ownedMember` whenever the graph stated one, which stays as the `ownedMember` entry of `sysx:mappingValues`; the graph leaves out the members it maps otherwise, a feature value, an `if` condition, an assignment's parameters, a loop's parts): 124 fragments move, only in `ownedMember` rows, and no element match moves. 970 rows move present-different → present-equal (`AttributeUsage` 820, `Feature` 52, `PartUsage` 33, `ReferenceUsage` 33, `ItemUsage` 16, `StateUsage` 7, `IfActionUsage` 5, `MultiplicityRange` 2, `PortUsage` 1, `WhileLoopActionUsage` 1), the owners whose list held their multiplicity or prefix members and left out their value; one `StateDefinition.ownedMember` moves present-different → indeterminate, the two lists now agreeing in length and differing only at a target neither key table addresses. Present-equal 2446855 → 2447825, present-different 176468 → 175497, indeterminate 76636 → 76637; the 1123 more extension properties (309216 → 310339) are the mapping values that keep the graph's narrower lists. No row moves away from agreement.

Re-recorded on the action-node parameter change (an `assign` owns its target parameter, the target feature and its value parameter, a `while`/`loop` its condition, its body action and its `until` condition, and a `for` its collection parameter and its body action, each through the `ParameterMembership` or `FeatureMembership` SysML.xtext `AssignmentNode`, `WhileLoopNode` and `ForLoopNode` give it; a braced body is a referential `in` `ActionUsage` the loop owns, where the loop owned the body's members itself, and a body written `action a { … }` is that action): 39 fragments move, 16 under `spec-examples`, 11 under `examples`, 4 each under `training` and `pilot-validation`, 2 under `pilot-examples` and one each under `manual-examples` and `testdata`, the models that write one of the three nodes. 2736 more elements match (114802 → 117538; ours-only 17474 → 15922, pilot-only 26823 → 24087): the parameters, their memberships, and the subtrees under a loop body and an assigned value, which the pilot keys under the parameter that owns them. `AssignmentActionUsage.input` moves from 114 ours-missing to 115 equal and 14 different, `ForLoopActionUsage.input` from 8 ours-missing to 7 equal and 1 different, `WhileLoopActionUsage.input` to 2 equal and 6 different, and `ownedFeatureMembership` of both loops from 8 different to 8 equal; the `AssignmentActionUsage.value` row (114 pilot-missing) is gone, the value being the parameter's. A loop body's `direction`, `isComposite`, `isVariable` and `mayTimeVary` are equal where they were missing or different (`ActionUsage.direction` 2 → 17 equal, `ActionUsage.isComposite` 12 → 9 different, the 9 left being `if` branches, which this change does not touch). Present-equal 2334838 → 2395011, present-different 168391 → 173585, ours-missing 186071 → 192691, pilot-missing 88795 → 90321, absent-both 2511668 → 2581409 and indeterminate 69583 → 70771 are otherwise the newly matched elements' properties joining the buckets their metaclasses already hold: the membership families of every expression and `ReferenceUsage` (`member`, `membership`, `inheritedMembership`, `feature`), a relationship's `owner`, which the pilot states on none, and the names of the new parameters. The pilot names a parameter by the library feature it redefines where it resolves one (`target`, `replacementValues`, `seq`, `whileTest`), and this repository states no name for them (`ReferenceUsage.name` 50 → 534 ours-missing, with `definition` and `type` beside it): the effective-name derivation does not reach the node parameters yet, a follow-up, and it is why the `input` lists that differ do. The `WhileLoopActionUsage` lists of `pilot-examples/Simple Tests/StructuredControlTest.sysml` differ too, at unnamed loops the two sides key by different positions; that file's keys were not adjudicated further. One file moves two cells from equal to different, `spec-examples/sysml/8.4.13.7/1.sysml` (`ActionUsage.featureMembership` and `usage`): its `assign tgt.rfnt := val;` names features the example does not declare, so the pilot exports the node with no parameter and we state the two the statement writes. No other row moves away from agreement.

Re-recorded on the KerML classifier metaclass change (a KerML `class`, `struct`, `assoc`, `assoc struct`, `behavior`, `predicate`, `interaction` or `type` declaration is written as the `Class`, `Structure`, `Association`, `AssociationStructure`, `Behavior`, `Predicate`, `Interaction` or `Type` it declares, KerML 1.0 §8.2.4 and §8.2.5, where it was a `ClassUsage`, `StructureUsage`, … the metamodel does not have; `classifier` is a `Classifier` where it was a `Class`; and the `specializes` of each is a `Subclassification` with the `_sc<n>` id, §8.3.3.2.3, where it was a `Specialization` with `_sp<n>`): 160 fragments move, 93 under `spec-examples`, 54 under `kerml-examples`, 7 under `examples` and 6 under `testdata`, every one a file that declares one of those kinds. 489 type mismatches close (`typeMismatch` 1806 → 1317) and the 136 subclassifications of those declarations match the pilot's where each side had an element the other lacked (matched 114137 → 114273, ours-only 17592 → 17454, pilot-only 27061 → 26925). The element form completes the derived properties of a metaclass the metamodel declares, so 3171 properties those declarations did not state are stated (`oursMissing` 189518 → 186347): 4063 more are equal (`presentEqual` 2319509 → 2323572), 1740 of them on the newly matched `Subclassification`s and the rest on `Class`, `Association`, `Behavior`, `Structure`, `Type`, `AssociationStructure`, `Predicate` and `Interaction` (`isConjugated`, `ownedSubclassification`, `ownedElement`, `directedFeature`, `input`, `output`, …). 785 are stated and differ (`presentDifferent` 167417 → 168202), all in the membership families every definition already has in the gap tables (`feature`, `featureMembership`, `member`, `membership`, `inheritedFeature`, `inheritedMembership`, `ownedElement`: the inherited and library members the two sides enumerate differently), now counted on these metaclasses where they were not compared at all. `pilotMissing` grows 88251 → 88412: the `owner` of each of the 136 newly matched `Subclassification`s, which the pilot states on no relationship, and 28 feature collections on `Class` and `Type` (`feature`, `featureMembership`, `directedFeature`, `input`, `ownedSubclassification`) that move from `absentBoth`, less the 3 `Feature.definition` values we no longer state for a feature typed by such a declaration. `indeterminate` grows 69110 → 69201 on the same membership rows. No other row moves, and no cell moves from equal to different.

Re-recorded on the typed-reference specialization change (a SysML reference usage typed by a data type, a structure or a class subsets `Base::dataValues`, `Objects::objects` or `Occurrences::occurrences` for each such type, KerML 1.1 §8.4.2 Table 9 checkFeatureDataValueSpecialization, checkFeatureObjectSpecialization and checkFeatureOccurrenceSpecialization, where it subset `Base::things` before): five fragments move, `examples/gridview-relationship-matrix`, `examples/mosa-demo/mosa-demo`, `examples/npr7123-demo/npr7123-demo`, `examples/self-model/document` and `manual-examples/observatory`, and only in three `ReferenceUsage` rows, on the usages that redefine `DocumentQueries::Diagram::source` or another reference a library types by a structure and so inherit that base's features as the pilot's do. `featureMembership` moves from `presentDifferent` to `presentEqual` (34 values, 2319509 → 2319543), `feature` and `inheritedFeature` from `presentDifferent` to `indeterminate` (34 each, 69110 → 69178; `presentDifferent` 167417 → 167315): the lists now agree in length and differ only at library features neither key table addresses. No element matching changes, no row moves away from agreement and no other row moves.

Re-recorded on the self-model's query-path update (`examples/self-model/queries.sysml` is a new file — the `DocumentQueries` library, the plan compiler, the executor, the step outcomes and the query surfaces as parts, attributes, enumerations and a state definition — and `document.sysml`, `surfaces.sysml` and `views.sysml` carry its section's tables, prose, pipeline parts and views): 948 files (947 before), 1981 more elements match (110420 → 112401; ours-only 19237 → 19328, pilot-only 28510 → 28797), every one under the `examples` root (36432 → 38413, 5693 → 5784, 10802 → 11089; its pilot library elements 30920 → 30925) and no other root moving; present-equal 2234290 → 2276244, present-different 162796 → 165367, ours-missing 187345 → 190133, pilot-missing 85769 → 87266, absent-both 2353402 → 2397905, indeterminate 67074 → 68511 and pilot-nondeterministic 548 → 551 are the new elements' properties joining the buckets their metaclasses already hold. Nine fragments move, all under `examples/self-model/`: the four files above carry the section, and `asciidoc/markup`, `execution`, `identity`, `pipeline` and `quality` move only in the pilot's duplicate (+72) and unkeyable (+16) element counts, which the pilot's export of the self-model folder as one model repeats on every sibling file once `queries.sysml` is in it.

Re-recorded on the connection-definition sufficiency change (the RDF writer and the element form state `isSufficient = true` on a connection, interface and allocation definition, as SysML v2.1 §8.3.13.3 redefines the attribute — `isSufficient : Boolean = true {redefines isSufficient}`, "A ConnectionDefinition always has isSufficient = true", `validateConnectionDefinitionIsSufficient` — and as the reflective read already answered, where they stated nothing and the element form completed the default `false`): no element match moved and no row appeared or disappeared; 82 cells in 51 fragments moved present-equal → present-different, every one an `isSufficient` row (`ConnectionDefinition` 43, `InterfaceDefinition` 31, `AllocationDefinition` 8), 2173330 → 2173248 present-equal and 147737 → 147819 present-different overall. The pilot exports `false` there, the `Type::isSufficient` default of its metamodel, which the clause above rules out; the difference is the pilot's, and it is left standing rather than matched.

Re-recorded on the feature-type change (#2198: the element form's `type` is the derived `Feature::type` — a feature's own typings with the types of the features it subsets or redefines, less the ones another already specializes, KerML 1.1 §8.3.3.3.4 `deriveFeatureType` — where it was the written typings alone whenever the feature had one, which stay as the `type` entry of `sysx:mappingValues`; and the evaluator decides whether one type specializes another from the graph's own specializations where it could answer only for two source symbols): no element match moved and no row appeared or disappeared; 183 fragment rows moved in 44 files, every one a `type` or a property derived from it (`definition` and the typed definitions — `partDefinition`, `itemDefinition`, `occurrenceDefinition`, `portDefinition`, `attributeDefinition`, `actionDefinition`, `calculationDefinition`, `constraintDefinition`, `requirementDefinition` — `behavior` and `function`). Present-equal 2093866 → 2094489, ours-missing 301463 → 300846, present-different 147594 → 147588, pilot-missing 84343 → 84419. `type` itself gains 85 present-equal (`Feature` 47, `PartUsage` 17, `RequirementUsage` 12, `ConstraintUsage` 6, `ItemUsage` 2, `OccurrenceUsage` 1), 9 of them from present-different (a typed feature that also subsets or redefines a typed one: `Feature` 7, `PartUsage` 1, `ItemUsage` 1) and 76 from ours-missing (a feature whose candidate types the evaluator could not rank); the derived rows follow, ours-missing → present-equal. Two movements are not towards the pilot, and both carry a cause already recorded: `Feature.definition` grows 76 pilot-missing over 16 KerML files — the KerML features this writer types as usages, whose `definition` now derives with their `type` and which the pilot's `Feature` has no such property for (the rows were pilot-missing already, 615 → 691); and `ItemUsage.definition`/`itemDefinition`/`occurrenceDefinition` move 1 ours-missing → present-different in `Simple Tests/IndividualTest.sysml` (`individual item :>> i : II2` redefining `part i : I`): the pilot lists the implied `Parts::Part` of the redefined part beside `II2`, this writer `II2` alone, as its `ItemUsage.type` row already differs there (`type` is derived from written typings, not from an implied base). Merged with the occurrence-prefix classification change below, the two together move one more row than either alone: the two `in individual :>> testVehicle : TestVehicleN` parameters of `training/34. Verification/Verification Case Usage Example.sysml`, `OccurrenceUsage`s by that change, take their `occurrenceDefinition` from the derived `type` (`OccurrenceUsage.occurrenceDefinition` 2 ours-missing → present-equal, as their `definition` already was); no other row moved.

Re-recorded on the self-model's pipeline, runtime, identity and quality update (`examples/self-model/{behavior,execution,identity,pipeline,quality}.sysml` gain the facts of loop performances, the execution trace, run shots, the shared model's memo tables, workspace project discovery, the solver's pins and derived values, the identity table's languages and the race suite, the CI tiers and the source tree): 577 more elements match (107344 → 107921; ours-only 19142 → 19198, pilot-only 28488 → 28655), every one under the `examples` root (33563 → 34140, 5589 → 5645, 10573 → 10740) and no other root moving; present-equal 2093993 → 2105391, present-different 147578 → 148392, ours-missing 301469 → 303031, pilot-missing 84347 → 84781, absent-both 2282452 → 2296141, indeterminate 35820 → 36020 and pilot-nondeterministic 546 → 547 are the new elements' properties joining the comparison. 2350 rows moved, no row appears or disappears and no row has fewer equal; the 166 that gained present-different do so for the causes the tables already state — the `Multiplicity` inherited family (3491 → 3556, the implied multiplicities of the new attributes, no multiplicity implied base in the side table), the `PartUsage` inherited family (1720 → 1731 on `featureMembership`, `inheritedFeature`, `member` and `membership`; `feature` 1721 → 1732, `inheritedMembership` 1723 → 1734) and `AttributeUsage.ownedMember` (1871/738 → 1885/791 equal/different, the new string attributes' implied multiplicity members). In `document.sysml`, `surfaces.sysml` and `views.sysml`, which the change leaves as they were, only the pilot's own figures move (`document.sysml` pilot-only 2171 → 2201, its duplicate and unkeyable elements 5393 → 5583 and 4229 → 4317): the pilot writes the elements of the imported packages again under each importing file.

Re-recorded on the satisfy reference-subsetting change (the requirement a `satisfy r by v;` or a `verify r;` names is the usage's `ast.RelReferences`, SysML v2 §8.2.2.21.2 `OwnedReferenceSubsetting`; the writer no longer turns every `subsets` of a satisfy, verify or end-form head into a ReferenceSubsetting): 46 fragments move. The collapsed head property of the requirement named is `references` where it was `subsets`, so 114 pilot-missing cells move from the `SatisfyRequirementUsage.subsets`/`RequirementUsage.subsets` rows to the `.references` rows of the same owners, no bucket changing: both are this mapping's own shorthand the pilot does not state. Nine more elements match (107335 → 107344), each a `Subsetting` a specialization written after the head's reference owns (`satisfy r :> other`, an `interface a to b :> c`, a KerML `succession`), which was written as a second ReferenceSubsetting the pilot has none of: `InterfaceUsage.ownedReferenceSubsetting` 4, `SatisfyRequirementUsage.ownedReferenceSubsetting` 2 and `Succession.ownedReferenceSubsetting` 1 pilot-missing go, `InterfaceUsage.ownedRelationship`/`ownedSpecialization` 4 different → equal, `ownedSubsetting` 4 different → equal. The newly matched Subsettings bring their own rows into the comparison in the classes those rows already hold: `Subsetting.owner` 9 pilot-missing (stated on our side for every relationship), and one `Subsetting.general`/`subsettedFeature`/`target`/`relatedElement` ours-missing (a target outside the compared file). Nothing matched before stops matching.

Re-recorded on the transitionLink change (a transition owns its `transitionLink` last, a nameless `ReferenceUsage` through a `FeatureMembership` after its succession, on both legs and however it is written, as the pilot exports `TransitionUsage::transitionLink`): 55 fragments move. 64 of the pilot's transitionLink memberships now match ours by position — `TransitionUsage.ownedFeatureMembership` 64 different → equal, `ownedMembership`/`ownedRelationship` 63 each — and their structural rows land equal (`isImplied`, `visibility`, `owningType`, `source`, `membershipOwningNamespace` 64 each). Their `memberName`/`ownedMemberName` 64 ours-missing and `memberElement`/`ownedMemberElement`/`target`/`relatedElement` 63 different are one gap: the pilot names the member `transitionLink` by the library feature it implicitly redefines and keys it by that name, where ours is minted nameless — the family `ParameterMembership.memberName` 4863 already holds (`transitionLinkSource`). `FeatureMembership.owner` 64 pilot-missing is the pilot's as on every membership. The one transitionLink element matched lands its flags equal and its `name`, `type` and `definition` ours-missing, the same gap. No other row moved.

Re-recorded on the pilot `2026-09.1` re-pin (the supplemental release corrects the reference-link resolution regression of `2026-09`: an implied specialization, type featuring or connector end no longer adopts an unresolved proxy as an owned element, and an unresolved redefined feature is not cached — the library and the corpora are unchanged, so the 935 files are the same files): our side writes what it wrote, and the pilot's export now succeeds on the 59 files it had failed on (`pilotFailed` 59 → 0: `pilot-examples` 3, `spec-examples` 52, `testdata` 4), so those files enter the comparison for the first time — 107270 elements matched (105427 before; `spec-examples` 7630 → 9254, `pilot-examples` 29194 → 29398, `testdata` 1537 → 1552), ours-only 18143 → 19087 and pilot-only 26894 → 28562 for the same reason, present-equal 2058517 → 2093123, present-different 144369 → 147281, ours-missing 295216 → 301333, pilot-missing 82842 → 84281; 62 fragments move, every one in those three roots. Ours refused 36 → 38 and converted alone 45 → 49 count the two refused specification examples and four colliding `testdata` documents that were skipped as pilot failures before, not a change on our side; the other six roots are byte-identical.

Re-recorded on the flow relationship-ends change (a flow states `Relationship::relatedElement`, `source` and `target` as the features before its payloads — `a` and `b` for `flow a.x to b.y`, which its `relatedFeature`, `sourceFeature` and `targetFeature` already name; a bare `from a to b` states none): 10 fragments move, every `FlowUsage`, `SuccessionFlowUsage` and `SuccessionFlow` row landing in the bucket its `*Feature` sibling already held — `FlowUsage.relatedElement`/`source`/`target` 42 ours-missing → 36/37/39 equal, the AHF sequences' 4 present-different, 2 ours-missing and 1 pilot-missing `relatedElement` rows exactly its `relatedFeature`'s, the 3 `SuccessionFlow(Usage)` rows → equal; the `source` rows' absent-both column is the pilot's `source: []` beside its absent `sourceFeature` on the bare flows.

Re-recorded on the chained-end relationship-ends change (a connector states `Relationship::relatedElement`, `source` and `target` for an end written as a feature chain too — the chain Feature its end's ReferenceSubsetting references, the element `relatedFeature`, `sourceFeature` and `targetFeature` already name, KerML 1.1 §8.3.4.5.1/§8.3.4.5.3; a flow's end keeps stating the three redefining properties alone; the decoder counts the three as the connector's derived end statements, so the end path alone spells the chain): no element match moved; 21 rows moved over 21 files, every one a `relatedElement`, `source` or `target` of a connector metaclass, and each landing in the bucket its `relatedFeature`, `sourceFeature` or `targetFeature` row already holds. Ours-missing → present-equal: `ConnectionUsage` 69/69/70, `InterfaceUsage` 9/9/9, `AllocationUsage` 1/3/1 (and its `relatedElement` present-different 2 → 0, the pilot's two-element list met once the chained end is stated), `BindingConnector` 1/1/1, `BindingConnectorAsUsage` 1/1/1, `Connector` 1/1/1, `SuccessionAsUsage` 2/3/2 (its `relatedElement` present-different 1 → 0 likewise; `ConnectionUsage.relatedElement` 1 → 0 the same). Ours-missing → present-different: `BindingConnector` 2/4/2 (`parser_features_demo_binding.kerml`, KerML 7.4.6.3 example 1) — the anonymous-chain pairing its `relatedFeature`/`sourceFeature`/`targetFeature` rows already sit in, not a new disagreement.

Re-recorded on the association relationship-ends change (the RDF writer states an allocation, connection, flow or interface definition's `Relationship::relatedElement`, `source` and `target` as its ends' types in order, the first the source, the targets unique — KerML 1.1 §8.3.4.4.2 `relatedType`/`sourceType`/`targetType`, the derivation the query leg reads since the association relationship-ends change; a `~P` end names the conjugated port definition the writer mints): no element match moved; 12 rows moved over 28 files, the three properties of `AllocationDefinition`, `ConnectionDefinition`, `FlowDefinition` and `InterfaceDefinition`. `source` and `target` leave ours-missing for present-equal on every carrier (3/23/3/12). `relatedElement` leaves ours-missing for present-equal on 2/3/1/5 and for present-different on 1/20/2/7: the definitions whose two ends share one type (`end producer : ArtifactPort; end consumer : ArtifactPort;`), where the pilot lists the type twice and a graph, a set of triples, states the triple once — their `source` and `target` are equal, so the difference is the repeat alone, a mapping-level question (an ordered-list representation for a repeated object value) held as a follow-up.

Re-recorded on the `Usage::isReference` completion (a usage states `isReference` as `not isComposite`, SysML v2.1 Beta 2 §8.3.6.4 `deriveUsageIsReference`, a composite one as `false`; it was written only where the graph stated it): no element match moves, and only `isReference` rows do — 11659 values leave ours-missing, 11639 of them present-equal and 20 present-different, over the 47 usage metaclasses the pilot states it on, none of which is ours-missing any longer. The 20 are the elements whose `isComposite` already differs from the pilot's, negated: 7 `ActionUsage` (a loop's body action, ours composite) and 13 `Usage` (a usage a user keyword declares, ours referential), the same counts the `isComposite` rows carry. Seven rows appear, all pilot-missing — `Feature` 1240, `Succession` 26, `BindingConnector` 8, `Flow` 3, `Invariant`, `MetadataFeature` and `SuccessionFlow` 1 each: the KerML features this writer types as usages, on which the pilot's metaclass has no such property — the counts the `mayTimeVary` rows of the same metaclasses already carry (11770 → 11777 rows).

Re-recorded on the bare state-subaction change (a bare `entry;`, `do;` or `exit;` performs an anonymous empty `ActionUsage` its `StateSubactionMembership` owns, SysML.xtext EmptyActionUsage, where before the membership stood alone with no member): the 46 such memberships across the roots now state `memberElement`, `ownedMemberElement`, `ownedMemberFeature`, `ownedRelatedElement`, `relatedElement` and `target`, each row 46 ours-missing → present-different since the element matcher pairs no anonymous action of ours with the pilot's (elements ours-only +46, the same 46 the pilot states on its side; a matcher follow-up), `source` 46 → present-equal, and their states' `entryAction`/`doAction`/`exitAction` (`StateDefinition` 18, `StateUsage` 17, `ExhibitStateUsage` 11) ours-missing → present-different for the same reason while their `ownedFeatureMembership` (16/15/11) moves present-different → present-equal, the membership list now agreeing. Present-equal 2045864 → 2045952, ours-missing 308343 → 307883, present-different 143898 → 144270, pilot-missing 81606 → 81560.

Re-recorded on the connector relationship-ends change (a connector's `Relationship::relatedElement`, `source` and `target` are the features its `relatedFeature`, `sourceFeature` and `targetFeature` redefine them as, KerML 1.1 §8.3.4.5.1, stated for an end written as a plain feature name; a chained end keeps the three redefining properties alone, since the readers refuse a graph naming a chain's last feature from the connector): no element match moved; every moved row a `relatedElement`, `source` or `target` of a connector metaclass, each landing in the bucket its redefining property already holds. Present-equal 2045864 → 2046101, ours-missing 308343 → 308095, present-different 143898 → 143909 (the eleven inherit `relatedFeature`'s: `BindingConnector` 4/4/2, `SuccessionAsUsage.relatedElement` 1 for the succession whose two ends name the same feature), pilot-missing 81606 → 81608 (`AHFSequences.sysml` `FlowUsage.relatedElement`/`source`: a `message` with a plain-named end states them where the pilot states none, as it already did for `relatedFeature`). The ours-missing that remain are the chained ends and the causes the related-feature change did not reach.

Re-recorded on the objective and body-constraint change (an objective is the RequirementUsage its ObjectiveMembership — a FeatureMembership — owns: composite, undirected, no `ownedMemberParameter`; a `require`/`assume` body constraint carries `isVariable`/`mayTimeVary` as the model derives them): no element match moved; 36 rows moved, every one toward the pilot — `RequirementUsage.direction` pilot-missing 86 → 0 (absent on both sides now, 278 → 364), `RequirementUsage.isComposite` present-different 86 → 0, `ConstraintUsage.isVariable`/`mayTimeVary` present-different 174 → 0 each, the `ObjectiveMembership.ownedMemberParameter` row (88 pilot-missing) gone, and every case kind's `directedFeature`/`directedUsage`/`input` present-different down (`VerificationCaseUsage` 42/42/41 → 8/8/0, `AnalysisCaseUsage` 25/25/24 → 1/1/0, `UseCaseUsage` 15/15/7 → 8/8/0, `ActionUsage`, `CaseDefinition` and `PerformActionUsage` `input` → 0). Present-equal 2045067 → 2045864, present-different 144702 → 143898, pilot-missing 81780 → 81606; ours-missing 308336 → 308343, the one bucket that grows: the `input` lists of `AnalysisCaseDefinition`, `VerificationCaseDefinition` and `VerificationCaseUsage` that held only the objective are empty now against the pilot's `subj` (3/8/2 → 8/9/9), while six `AnalysisCaseDefinition.subjectParameter` rows (14 → 8) are stated now that the objective no longer stands among the parameters.

Re-recorded on the implied-generalization audit (a `satisfy` usage subsets `Requirements::RequirementCheck::satisfiedRequirementChecks`/`notSatisfiedRequirementChecks` where it had only `Base::things`, SysML v2 1.1 §8.4.13; accept, send and terminate actions, control nodes, transitions, actors, stakeholders, framed concerns, event occurrences, flows and KerML composite, portion, metadata and end features take the §8.4 generals the audit page lists): six more elements match (104414 → 104420, ours-only 15222 → 15216, pilot-only 26900 → 26894), all in `Sysml 8.4.17.3 example 1` — the `satisfy … by` subject of `sr`, now `subj` by the `RequirementCheck::subj` it redefines, with its `FeatureValue`, `FeatureReferenceExpression` and that expression's result `Feature`, `Membership` and `ReturnParameterMembership`; present-equal 2024264 → 2024412, ours-missing 306820 → 306833 and pilot-missing 80902 → 80957 for the newly matched elements' properties. Eighteen gap rows grow by the one new result parameter (`Feature` inherited family and `type`/`name`/`membership`/`member`, `ReturnParameterMembership` names, `Membership.membershipOwningNamespace`) for the causes they already state; no other row moved. On the census, `Type::output` gains 221 values (6376 → 6597) as the action, flow and satisfy usages reach the output parameters of the library generals they now specialize, and four more features take a name through them. Re-recorded again when the graph-backed rules were given the same roles (`ImpliedSubsettingFQNForMetaclass` reads the accept/send/terminate/event metaclasses, `RequirementVerificationMembership`, `ObjectiveMembership` and the owner's `isParallel`; the metaclass bases name `acceptActions`/`sendActions`/`terminateActions`) and a parameter masks by position the parameters of the behaviors a direct implied base feature is typed by: present-equal rises in every root (+224 against the develop baseline, which also matches six more elements — one Feature, FeatureReferenceExpression, FeatureValue, Membership, ReferenceUsage and ReturnParameterMembership each, moving one comparison per property of those classes: `AcceptActionUsage.directedFeature` 5 → 30, `SendActionUsage.directedFeature` 2 → 9, `TerminateActionUsage.directedFeature`/`directedUsage`/`input` 1 → 6, `CalculationUsage.directedFeature`/`output` 30 → 37, `Expression.output` 30 → 32, `AnalysisCaseUsage.output` 33 → 35); ours-missing falls by 976, mostly `EventOccurrenceUsage.feature`/`featureMembership`/`inheritedFeature`/`inheritedMembership` 174 → 7 and `member`/`membership` 105 → 1 turning present-different (the event occurrence now inherits through `timeEnclosedOccurrences`; the lists differ from the pilot's by the key of that feature's anonymous multiplicity member, which the referee cannot join) and `SendActionUsage.inheritedFeature` 26 → 0; the one equal cell lost is `ActionUsage.usage` 132 → 131 (the owning action's `usage` now lists what its send and accept subactions inherit).

Re-recorded on the source-notes change (a `//` or `//* */` note, or a `/* */` comment written where the grammar admits no `Comment` element, is kept as a `sysx:Note` node of the element whose lines hold it, an entry of its own in the element form; see `docs/reference/rdf-mapping.md` § Notes): 2858 more ours-only elements (15222 → 18080), every one a `sysx:Note` entry the pilot has no counterpart for, as it has none for the `sysx:` behavioral nodes; the matched and pilot-only elements and every property figure are unchanged, the notes being entries beside the elements rather than properties of them, while the extension properties grow by their `sysx:note` references and `sysx:noteText`/`sysx:noteToken`/`sysx:noteOwnLine`/`sysx:noteTail`/`sysx:noteTrailing` fields (271250 → 272781).

Re-recorded on the redefined-parameter inheritance change (a behavior with several generals inherits the parameters its own leave unredefined from each of them, KerML 1.1 §7.4.7.2 / §8.3.3.1, so `Calculations::Calculation` has `Evaluation::result` and a `calc def`'s declared `return` redefines it by position, §8.4.4.6; a return a clause leaves nameless is identified by the name of the result it redefines, §8.2.4 / §8.3.3.3, `Performances::BooleanEvaluation::result` where it was a minted positional id): 1044 more elements match (103370 → 104414), the same 1044 leaving ours-only (16266 → 15222) and pilot-only (27944 → 26900) — the standard library's nameless returns and the parameters identified through them; on the matched elements 23052 more properties are present-equal (2001212 → 2024264) and 830 fewer present-different (143764 → 142934), while ours-missing (302723 → 306820) and pilot-missing (80256 → 80902) grow by the properties of the newly matched elements neither side states for the other yet; 8 more pilot-nondeterministic (526 → 534) are declared rows the newly matched elements fall in. No row grew in present-different.

Re-recorded on the connector related-feature change (a connector's `relatedFeature`, `sourceFeature` and `targetFeature` are the features its ends' ReferenceSubsettings reference, KerML 1.1 §8.3.4.5.3 `deriveConnectorRelatedFeature` — for an end written as a feature chain the anonymous chain Feature the writer already mints for the subsetting, where before it stated nothing; for a flow end the chain before its last link; on every connector kind): no element match moved; 33 rows moved, every one a `relatedFeature`, `sourceFeature` or `targetFeature` of a connector metaclass, and no row grew in ours-missing. Present-equal 2000752 → 2001212 (`ConnectionUsage` 11/11/10 → 81/80/80, `InterfaceUsage` 0 → 31/30/30, `FlowUsage` 0 → 36/37/39, `Connector` 22/24/20 → 28/30/26, `SuccessionAsUsage` 7/8/9 → 10/11/11, `AllocationUsage` 6/6/8 → 9, `BindingConnector` 3/3/5 → 4/4/6, `BindingConnectorAsUsage` 2 → 3, `SuccessionFlow` and `SuccessionFlowUsage` 0 → all), ours-missing 303219 → 302723, pilot-missing 80259 → 80256 (the three `Flow` rows: a KerML flow end written as a lone name states no related feature on either side now). Present-different 143728 → 143764, the 36 all in these rows (`InterfaceUsage` 0 → 8 each, `BindingConnector` 2/0/0 → 4/4/2, `Connector.targetFeature` 0 → 4, `FlowUsage.relatedFeature` 0 → 4): the two sides state the same chain, but the pilot keys an end's chain Feature as its second owned `Feature` and this repository as its first (`Annex_A_VehicleViews.sysml` `wheelToleftHalAxleInterface::lugNutCompositePort/Feature[1]` against `…/Feature[0]`, `demo_binding::Shape::edgeBinding::thisThing/Feature[1]`), the implied redefinition the pilot writes first and this mapping does not state; `SuccessionAsUsage.relatedFeature` 2 → 1 trades two ours-missing for the older present-different of a succession whose two ends name the same feature (`Camera::multiFocusing`, `first focus then focus`: the graph, a set, holds the one triple where the pilot's list holds two). The ours-missing that remain (`ConnectionUsage` 8/9/9, `Connector` 4/6/6, `FlowUsage` 10/13/11, `InterfaceUsage` 4/5/5, `AllocationUsage` 1, `SuccessionAsUsage` 1/1/0, `BindingConnector` 0, `Flow` 1) have causes the change does not reach: ends declared in the connector's body (`connection a : A { end port p3 : P ::> p.p1; … }`, `connector = c2 { end feature references a; … }`), ends inherited through the connector's own subsetting (`connector c2 = c1`), an end naming an end of the connector that owns it (`flow call_getItems … from tlu.cll to apsph.cll` inside `interface APIS_transfer_interface connect (tlu ::> …)`), which the writer does not yet resolve to the end's term, and the specification examples whose pilot targets have no key of their own (`→?`: `Sysml 8.4.11.2 example 1::a`, `Kerml 7.4.10.3 example 3::vehicle::fuelFlow`, `Sysml 7.17.5 example 1::conditionalOnActive`). A `message` states a plain-named end as its related feature and nothing for a chained one (the pilot states none for either): `FlowUsage` keeps its one pilot-missing.

Re-recorded on the action-node classification change (an action written as a node is the `AcceptActionUsage`/`AssignmentActionUsage`/`PerformActionUsage`/`IfActionUsage`/`WhileLoopActionUsage`/`ForLoopActionUsage`/`TerminateActionUsage` of its statement, SysML v2 §8.2.2.17, a `succession flow` a `SuccessionFlowUsage`, §8.2.2.14): six fewer ours-only elements (16216 → 16210) as a named `if`/`while`/`for` node is written as the node that carries the name rather than an anonymous node under a plain `ActionUsage` (`StructuredControlTest` and `Sysml 7.17.12 example 4::dynamicScenario`); type mismatches 1821 → 1820, three fewer in `pilot-examples` and `examples` where the pilot already names the node, two more in `spec-examples` where `Sysml 7.17.11 example 1::test` (`action test if speed < lowerLimit …`, its `lowerLimit`, `IncreaseSpeed` and `MaintainSpeed` undeclared) is now the `IfActionUsage` the grammar states while the pilot's export of that incomplete example gives an `ActionUsage` without condition or branches — the same element adds the one pilot-missing on `ActionUsage.input`, `directedFeature` and `directedUsage`; 746 properties move from ours-missing to present-different (303821 → 303075, 149129 → 149876) because the node metaclasses' `inheritedFeature`, `inheritedMembership`, `feature`, `featureMembership`, `member`, `membership` and `usage` rows now list the library-inherited members the pilot lists, under our ids; `IfActionUsage.usage` goes 0/4 → 3/1 equal/different and `ActionUsage.usage` 136 → 132 equal as four named nodes leave the generic row; `WhileLoopActionUsage.nestedConnection` pilot-missing 2 → 3 is a `succession flow` inside a loop the pilot does not report as a nested connection.

Re-recorded on the positional-redefinition and naming-feature change (a positional parameter redefinition masks the parameter it redefines, KerML 1.1 §8.3.3.3.4 / SysML v2 §8.3.6.3; and a feature its clause leaves nameless is named by its naming feature on the symbol-backed and the graph-backed reader alike: a `satisfy … by lander` or `subject = p` parameter by the subject it redefines — `subj`, the definition's — not by the feature it references, a chained connector end by the end it occupies, an expression body's `in i` parameter as an element of its own beside the nameless body, a transition's `do` statement by nothing (its action *specializes* `Actions::TransitionAction::effect`, SysML v2 §8.4.11 `checkTransitionUsageTransitionFeatureSpecialization`, which is no redefinition), an `alias` Membership by nothing but its `memberName`): 87 more elements match (102568 → 102655; ours-only 16299 → 16212, pilot-only 28746 → 28659), every one a by-reference subject the pilot keys by that name (`Descent::FuelBudget::reserveHeld::lander`, `AnalysisTest::AnalysisCase::obj::subj`, `MassAnalysisCase::obj::mass`) with the subtree under it — its `FeatureValue`, the `FeatureReferenceExpression`, that expression's result `Feature` and `ReturnParameterMembership`; no match is lost. Present-equal 1982570 → 1985402, present-different 149977 → 149232 (`ReferenceUsage.name` 78 rows to equal, `RequirementUsage`/`SatisfyRequirementUsage`/`VerificationCaseUsage`/`AnalysisCaseUsage.subjectParameter` 44/35/30/17), ours-missing 303717 → 303867: the newly matched subtrees bring under comparison properties this repository leaves absent for causes the tables already state — a by-reference subject's `definition`/`type`/`isReference` (17 each), the result `Feature`'s `name`/`ReturnParameterMembership.memberName` `result` (13/12, the `Evaluation::result` redefinition the expression implied-base work completes) — and the 16 `TransitionFeatureMembership.memberName`/`ownedMemberName` rows the pilot states as `effect`/`accepter` and this repository no longer does: the pinned specification derives a Membership's `memberName` from its member's `effectiveName`, which a `do` statement has none of, so the pilot is followed only where the text supports it and the disagreement is kept here. Indeterminate 33556 → 33582 and pilot-nondeterministic 523 → 525 are the pilot's own run-to-run movement on the newly compared subtrees.

Re-recorded on the effective-name change (a feature its clause leaves nameless is named, on every reader, by the feature it implicitly redefines, as KerML 1.1 §8.3.3.3 derives `Feature::effectiveName`: a positional parameter by its behavior's — `in item;` under `action shoot : Shoot` is `shoot::image` — a `return` parameter by `result`, a nameless objective by `obj`, a connector or allocation end by the end it occupies, `source`/`target`, `logical`/`physical`; `declaredName` stays the written one): 2734 more elements match (99834 → 102568; ours-only 19033 → 16299, pilot-only 31480 → 28746, type-mismatched 1682 → 1821, the newly matched ends and objectives this repository types otherwise), present-equal 1926398 → 1982570 and present-different 148945 → 149977 — the newly matched elements bring their subtrees under comparison, differences included. The seven `EndFeatureMembership` member rows go from 129 equal / 395 present-different to 524 / 0, `FeatureMembership.memberElement` 9537 / 573 → 9552 / 560, `Feature.name` 1115 → 1254 equal and `ReferenceUsage.name` 2203 → 2430, and the `FeatureChaining` rows 627 → 1130 equal, the chains under the newly named ends and parameters. Of the 1917 rows that moved, no row has fewer equal; the 151 that gained present-different rows are the subtrees the newly matched ends and objectives bring under comparison for causes the tables already state — an end's `definition`/`type`/`multiplicity` and its `ReferenceSubsetting`'s ends (`ReferenceUsage.definition` 4 → 39, `ReferenceSubsetting.referencedFeature` 15 → 35), an interface end's `PortUsage` rows, and an objective's `verify` requirements (`RequirementUsage.isComposite` 27 → 86, `RequirementVerificationMembership.referencedConstraint` 2 → 43). An end states its derived name alone and no `qualifiedName`: it is positional in this mapping, its name the end it redefines rather than an address of its own, so `Feature.qualifiedName` moves only by the parameters it names (1114 → 1253 equal). A membership names its member by the model's effective name whatever the member's identity, as before — `require q.k;` is `k` to its `RequirementConstraintMembership` and positional in its id.

Re-recorded on develop's individual-definition change (#1943: an `individual def`/`individual usage` is written as `OccurrenceDefinition`/`OccurrenceUsage` with `isIndividual`): 88 more elements match (99534 → 99622), and the 32 `OccurrenceDefinition` rows of the inherited family move from ours-missing to present-different for the causes the paragraph below already lists; no row grew.

Re-recorded again on develop's further defaults (#1942: an `individual def` owns its empty `Multiplicity` first and a named connector end its `[1..1]` last): 160 more elements match (99622 → 99782, the new default `Multiplicity` elements and their memberships), the seven `Multiplicity` rows of the gap table grow 3047 → 3127 for the cause they already state (no multiplicity implied base in the side table), and the `OwningMembership` pilot-missing counts fall by four; no new row.

Re-recorded on the operand visibility change (an operator's operand, a `->` form's receiver and its body are owned by private `ParameterMembership`s, an argument list's arguments and a trigger's `after`/`at`/`when` argument by public ones — the pilot's `OperandEList` against KerMLExpressions.xtext `ArgumentMember`): `ParameterMembership.visibility` moves from 1296 equal / 3289 present-different to 4557 equal / 28 present-different, present-different properties 128353 → 125092; no other row moved and no element's match changed. The 28 left are the operand-less forms `(as T)`, `@T` and `istype T` of a filter: the pilot gives them an implicit self operand (`operand += SelfReferenceExpression`), owned first by a private `ParameterMembership`, and writes a cast's type as a `ReturnParameterMembership` (`TypeResultMember`); this repository writes the type argument alone, as a public `ParameterMembership` — a writer follow-up.

Re-recorded when the self-model's build pipeline moved the library snapshot to build time (`pipeline.sysml` loses the `checkTarget` attribute, `quality.sysml`'s invariant gains a `not`): 99784 → 99783 elements matched. The removed attribute, its string literal and its implied multiplicity take one row off every `AttributeUsage`, `Multiplicity`, `LiteralString` and `OwningMembership` family; the `not` adds one `OperatorExpression` with its `ParameterMembership` and `ReturnParameterMembership`, so those families, the `FeatureMembership` and `FeatureTyping` rows of the new parameters and the `Feature` rows that count them gain one or two. No row appears or disappears and no verdict changes.

The pilot's export fails on no file at `2026-09.1` (`pilotFailed` 0; at `2026-09` it had thrown on an element without a resource in 59 — 52 specification examples, 4 test fixtures and the three `Metadata Examples/{Requirement,Risk,Verification}MetadataExample.sysml` whose enumeration-valued metadata bindings it evaluates into elements — and `2026-09.1` stops its implied relationships from adopting an unresolved proxy as an owned element). Ours refused 38 (all of them specification examples the parser could not read whole; two of them, `sysml/7.18.3/4.sysml` and `sysml/8.4.14.3/2.kerml`, were left out as pilot failures before) and converted 49 documents alone for declaring an element another document of their root declares (`oursColliding`); no root fell back to per-document conversion. 11786 (metaclass, property) rows carry a comparison; 163179 references compared through the unkeyed sentinel, 280441 of our `sysx:` annotations were left out, and 322/385 elements (ours/pilot) were dropped for ambiguous keys, 19397/32846 for having none.

Re-recorded on the positional transition heads change (a state body's `then x;` and a decision's `if g then x;` or `else x;` branch own the Membership naming the member before them and their `transitionLinkSource` link parameter through a ParameterMembership ahead of their guard, as the pilot exports a TargetTransitionUsage): the matched-element and every property-family count hold; only `unkeyableElements.ours` grows, 19987 → 20381, by the new memberships and nameless parameters, which the matcher keys no more than it keys a `transition`'s own (the unnamed-minted-member family above).


Re-recorded on the positional succession ends change (a `then x;` succession whose source is reached by position and carries no multiplicity — `entry; then idle;`, an unnamed action followed by `then a2;` — owns its two end features on the native walk and in the conversion, as every `TargetSuccession` does): no row moves; `unkeyableElements.ours` grows by 520 across 43 files (20381 → 20901). The new elements are the minted end `ReferenceUsage`s, their `EndFeatureMembership`s and `ReferenceSubsetting`s, owned by positional successions that are unkeyable on both sides already (an unnamed member is keyed from its owner; `SuccessionAsUsage` is the largest unkeyable family after the end family on either side), so they are counted and left out of matching as the pilot's own are.

Re-recorded on the occurrence-prefix classification change (a usage whose prefix states `individual` or a portion kind is an `OccurrenceUsage` named or not, `SysML.xtext` `IndividualUsage`/`PortionUsage`, SysML v2 §8.3.9.4, and an unnamed enumerated value an `EnumerationUsage`, `EnumeratedValue`, where each had been written a `ReferenceUsage` for lacking a name): two fragments move. `training/34. Verification/Verification Case Usage Example.sysml` loses its two type mismatches (`typeMismatch` 1838 → 1836), the two `in individual :>> testVehicle` parameters the pilot exports as `OccurrenceUsage`, so `PerformActionUsage.nestedOccurrence` is equal where it differed and `nestedReference` no longer lists them. `pilot-examples/Simple Tests/EnumerationTest.sysml` matches the three unnamed values of `SizeChoice` (`= 60.0;`) with their value memberships and literals: 9 more matched elements (107344 → 107353), 9 fewer on each unmatched side, 9 fewer present-different properties (147578 → 147569) and `EnumerationDefinition.ownedMember`, `ownedElement` and `variant` equal. The ours-missing (301469 → 301521) and pilot-missing (84347 → 84354) figures grow only by the properties of those newly compared elements, in the families already listed for every `EnumerationUsage`, `FeatureValue` and literal expression; `EnumerationDefinition.ownedAttribute` gains the one pilot-missing entry the named values of an enumeration already have.

Re-recorded on the feature chain operator change (a `FeatureChainExpression` — `d.a` as a value, an operand or a constraint's result — states `operator "."` in the conversion, as KerML 1.0 § 8.3.4.8.4 defines it and the pilot exports it): one row moves, `FeatureChainExpression.operator`, from `oursMissing` to `presentEqual` in the 122 fragments whose models chain a feature, 547 values in all (`presentEqual` 2105606 → 2106153, `oursMissing` 303083 → 302536). No element matching changes and no other row moves; the native walk had answered the operator already, so the two legs now agree on the cell.

Re-recorded on the flow end feature naming change (the `ReferenceUsage` a flow's end owns, redefining the last feature the end names, is named by that feature — `name` on the usage, `memberName` on its `FeatureMembership`, derived as KerML 1.1 § 8.3.3.3.4 Feature::namingFeature defines them and the pilot exports them): one row moves, `FeatureMembership.memberName`, from `oursMissing` to `presentEqual` in the 11 fragments whose flows name their ends, 92 values in all (`presentEqual` 2106153 → 2106245, `oursMissing` 302536 → 302444) — the interaction-sequencing, Arrowhead and room models with many flows carry most of them, and `kerml-examples/Behavior Examples/TakePicture.kerml` two, a KerML flow's ends being named the same way. No element matching changes and no other row moves; the usage's `isVariable` and `mayTimeVary`, which the conversion already stated true, now agree with the native walk too.

Re-recorded on the conjugate declared-name change (a port definition's implied `ConjugatedPortDefinition` states no `declaredName`: the notation writes none for it, and `~P` is the `name` its `effectiveName()` derives from the original's, SysML v2.1 §8.3.12.2 — KerML 1.1 §8.3.2.1.2 `declaredName` being the declared one and `name = effectiveName()` — as the pilot exports it): one row moves, `ConjugatedPortDefinition.declaredName`, from `pilotMissing` to `absentBoth` in the 45 fragments whose port definitions are named, 127 values in all (`pilotMissing` 86655 → 86528, `absentBoth` 2335399 → 2335526). No element matching changes and no other row moves; `ConjugatedPortDefinition.name` and `OwningMembership.memberName` stay equal.

Re-recorded on the usage-collection derivation change (`nestedMetadata` and `ownedMetadata` select from `ownedMember`, every other `nested*`/`owned*` usage collection from `ownedFeature`, SysML v2.1 deriveUsageNestedMetadata, deriveUsageNestedUsage and the `Definition` pair, so a collection lists no usage its owner holds through a membership that is no `FeatureMembership` — a metadata usage, a variant, a transition's succession; before, every one of them selected from `ownedMember`): 100 fragments move, and only in the `nested*` and `owned*` usage rows. `pilotMissing` 86655 → 85240, the collections we stated for an owner whose only usages are such members and the pilot leaves empty, now `absentBoth` (2335399 → 2336699); `presentDifferent` 147737 → 147375, the collections that listed such a member beside the features, of which 351 are now `presentEqual` (2173330 → 2173681) and 11 `indeterminate` (49290 → 49301: the lists now agree in length and differ only at a target neither key table addresses). The 115 comparisons that leave are the `Feature.nested*` rows of the KerML fragments, stated for a KerML feature's members owned through an `OwningMembership` and no longer written; no row moves away from agreement, no element matching changes and no other row moves.

Re-recorded on the NPR7150 library (`NPR7150.sysml` joins the supplied `OpenSysML Libraries`, 18 → 19 files, `examples/npr7150-demo/npr7150-demo.sysml` joins the `examples` root, 69 → 70 files and 950 → 951 overall, and `examples/self-model/pipeline.sysml` gains the `npr7150` constraint check): no existing row changes bucket. The demo is a new fragment — 1613 elements matched, 12 ours-only, 12 pilot-only, converted alone like `npr7123-demo.sysml` (`oursColliding` 53 → 54), with 15305 of the pilot's elements left out as library elements, which is `pilotLibraryElements` 53632 → 68937 — and the pipeline's one new part is 10 more matched elements (3259 → 3269) with their properties in the buckets its sibling checks already hold; together 114688 → 116311 matched, ours-only 17461 → 17473, pilot-only 26925 → 26937, present-equal 2332874 → 2364879, present-different 168588 → 170811, ours-missing 186524 → 188699, pilot-missing 88681 → 89965, absent-both 2443223 → 2480499 and indeterminate 69577 → 73811, every one under the `examples` root. The other self-model fragments that moved do so only in the pilot's duplicate-element count, each by the same 10 elements of the pipeline the pilot exports again with every file that imports it.

Re-recorded on the redefined member-name change (an owning membership states `memberName` and `memberShortName` beside `ownedMemberName` and `ownedMemberShortName`, with their values, null where the member has no such name: KerML 1.0 § 10.4.5 serializes a redefined property whose redefining property has a different name, and § 8.3.2.4.8 has the owned pair redefine them): 912 fragments move, only in `memberName` and `memberShortName` rows. 175 `memberName` rows move from ours-missing to present-equal (`FeatureMembership` 95, `StateSubactionMembership` 80), the memberships whose name the element form completed as `ownedMemberName` alone; 18941 `memberName` and 48097 `memberShortName` rows are new both-absent ones, the null the pilot writes too. No row moved to present-different or pilot-missing.

Re-recorded on the merge of the two: the NPR7150 demo fragment and the pipeline's new part take the member-name rows like every other fragment — the demo's 827 `memberName` and `memberShortName` rows are all absent on both sides (`absentBoth` 37040 → 37867) — and no other bucket moves.

Re-recorded on the cast and extent result typing change (`x as T`, `x meta T`, `(as T)` and `all T` type their result by the type they name through an owned `FeatureTyping`, KerMLExpressions.xtext `TypeResultMember`, where the type had typed an extra `in` parameter as it does for `istype`, `hastype` and `@`, and `all T` had taken it as an argument too): 24 fragments move in 64 rows. 120 ours-only elements go — the surplus parameter, its `ParameterMembership` and its `FeatureTyping` — and two `FeatureTyping`s gain a match; present-equal properties rise by 582 and present-different fall by 572, in the `OperatorExpression` rows that list parameters, features and memberships (`parameter`, `result`, `input`, `ownedFeature` and the rest) and the result's own membership rows. Five rows hold a movement that is not to present-equal, each one or two properties: the two newly matched `FeatureTyping`s join the `FeatureTyping.owner` pilot-missing row every other one is in; in `Classifications.kerml` the result of `all T` now states `type` where it stated none, the pilot listing the library's `Object` beside `T` (`Feature.type` ours-missing to present-different, and `Feature.member` and `Feature.membership` present-different to ours-missing for one feature); and in `10b-Trade-off Among Alternative Configurations.sysml` one result whose `type` is now equal states an `inheritedMembership` it did not, which differs from the pilot's as the present-different rows of that property do.

Re-recorded on the HDBK1009 library (`HDBK1009.sysml` joins the supplied `OpenSysML Libraries`, 19 → 20 files, `examples/hdbk1009-demo/hdbk1009-demo.sysml` joins the `examples` root, 70 → 71 files and 951 → 952 overall, and `examples/self-model/pipeline.sysml` gains the `hdbk1009` constraint check): no existing row changes bucket. The demo is a new fragment — 898 elements matched, none ours-only, 2 pilot-only, converted alone like `npr7123-demo.sysml` (`oursColliding` 54 → 55), with 5680 of the pilot's elements left out as library elements, which is `pilotLibraryElements` 68941 → 74621, and one `FeatureChainExpression::featuringType` row in the pilot-nondeterministic bucket the record already declares (586 → 587) — and the pipeline's one new part is 10 more matched elements (3279 → 3289) with their properties in the buckets its sibling checks already hold; together 119163 → 120071 matched, pilot-only 24097 → 24099, present-equal 2427598 → 2445733, present-different 175236 → 176392, ours-missing 194858 → 196053, pilot-missing 91597 → 92314, absent-both 2619548 → 2641266 and indeterminate 75029 → 76600, every one under the `examples` root. The other self-model fragments that moved do so only in the pilot's duplicate-element count, each by the same 10 elements of the pipeline the pilot exports again with every file that imports it.

Re-recorded on the positional connector end change (a connector's `sourceFeature` and `targetFeature`, with the `source` and `target` they redefine, are the first and the next of its `relatedFeature`, KerML 1.1 §8.3.4.5.3, read by end position, so a connector whose first end names nothing states no `sourceFeature` and its second end's feature as its `targetFeature`; a connector of more than two ends states the `source` of its first end and the `target` of each later one; an unnamed or shorthand succession to a chained target states the chain `Feature` its end owns, and a `first x then y;` whose `x` resolves to nothing owns its two ends like any other): eight properties move, all from ours-missing to present-equal (172257 → 172249 and 2690406 → 2690414) — the `source` and `target` of the n-ary connectors of `AHFSequences.sysml` and `ConnectionTest.sysml` under `pilot-examples` (four) and of `ProductSelection_N_ary.kerml` under `kerml-examples` (four), which the pilot states and the conversion had left out. No other property bucket moved in any root — an end that references a feature the graph links no element for keeps its position, so the three flows of `AHFSequences.sysml` whose source end names an interface end stay equal to the pilot's `target` and `targetFeature`. The other movement is `unkeyableElements.ours`, 22155 → 22179, in the `spec-examples` fragments `7.17.3/4.sysml` and `7.17.3/8.sysml` (2 → 14 each): the two `first actionN then …;` successions of each name a start the fragment does not declare, and now own their two ends, with the memberships and reference subsettings of those, which carry no key the pilot's side matches.

Re-recorded on the declared feature chain change (a feature whose own clause is `chains a.b` owns one `FeatureChaining` per link, KerML 1.1 §8.2.3.5.2 and KerML.xtext `OwnedFeatureChaining`, where the conversion had stated the clause as text alone; a later `chains` clause resolves in the feature the clause before it chains last; and such a feature with no typing of its own takes the types of its last chaining feature, §8.3.3.3.4 `deriveFeatureType`): 5 fragments move — `parser_features_demo_relationships.kerml`, `Simple Tests/FeatureChains.kerml`, `A-3-8-ChangingFeatureValues.kerml` and the specification's `kerml/7.3.4.2/7` and `kerml/7.3.4.6/1`. The two changes are recorded in one run, so the counts here are the chain's share of it: 58 of the pilot's `FeatureChaining`s gain a match (48 under `kerml-examples`, 6 under `spec-examples`, 4 under `examples`), with `Feature.chainingFeature`, `Feature.ownedFeatureChaining`, `Feature.featureTarget` and `Feature.ownedRelationship` moving from ours-missing or present-different to present-equal for their features and `Feature.type` to present-equal for the 16 features typed by their chain; the new elements' own rows land where every other `FeatureChaining`'s do (`owner` pilot-missing, as on every relationship element). Two movements are not to present-equal. The 12 further `FeatureChaining`s are the links of the four nameless `chains …` features of `A-3-8-ChangingFeatureValues.kerml` — every one the `ownedFeatureChaining` §8.2.3.5.2 requires of its clause — which pair with the pilot's only through the metaclass correction below, since a nameless member is keyed by its metaclass and position. The six `FeatureChaining`s of the two specification examples chain `parents.siblings.children`, which those fragments never declare, so their `chainingFeature`, `target` and `relatedElement` are ours-missing as an unresolved name's are everywhere. And in `kerml/7.3.4.6/1` the untyped `cousins` no longer answers `feature`, `member`, `membership` and their inherited forms from `Base::Anything` (seven rows, present-different to ours-missing, one property each), since the type of an unresolved chain is not known.

Re-recorded, in the same run, on the KerML `feature` metaclass correction (a `feature` declared in a KerML document is written as a `Feature`, as the pilot writes it, where the conversion had written the SysML `AttributeUsage`; KerML has no `AttributeUsage`, and a SysML `feature` is one still): 144 fragments move with the chain change's 5 among them. Named features already paired by name and leave the type-mismatch count, 1317 → 471 (`kerml-examples` 822 → 313, `spec-examples` 306 → 110, `testdata` 16 → 3, `examples` 171 → 43); nameless ones, keyed by metaclass and position, and everything they own pair for the first time, 85 elements (`kerml-examples` 80, of which 60 in `A-3-8-ChangingFeatureValues.kerml` with the 12 chain links above; `testdata` 2; `examples` 3; `spec-examples` none). With the chain change's 58 that is 120203 → 120346 matched, ours-only 15826 → 15753 and pilot-only 24101 → 23958, per root: `kerml-examples` matched 7142 → 7270, ours-only 925 → 857, pilot-only 1099 → 971; `spec-examples` matched 9784 → 9790, pilot-only 3134 → 3128; `testdata` matched 2190 → 2192, ours-only 158 → 156, pilot-only 396 → 394; `examples` matched 42607 → 42614, ours-only 4985 → 4982, pilot-only 9503 → 9496. The property buckets follow the type: the usage properties a KerML feature no longer states (`isReference`, `isVariation`, `mayTimeVary`, `definition`, `usage` and the nested lists) leave pilot-missing, 92414 → 88756, and present-different falls 175578 → 174494; ours-missing rises 196207 → 197647, because a KerML `Feature` no longer takes the attribute base `Base::dataValues` and so answers no inherited members from an implied library base, as every other KerML metaclass already does not; present-equal 2449504 → 2451044, absent-both 2644229 → 2646131, indeterminate 76675 → 76706.

The same change moves the external-form baseline of the normative schema gate (`tests/export/testdata/api_json_normative_schema_external_form_baseline.json`) by its element count alone: elements 984 → 986, with invalid elements (517) and every missing-required, non-schema-key and invalid-value figure unchanged. The two elements are the library stubs of `library_identity.toolkit.full.json` and `library_unmatched.toolkit.full.json`, the fixtures' own elements copied through. A stub is kept only when its id is not a bundled library element's and no library-reference table names it, since its qualified name is then all that identifies the element; the conversion had dropped both and left seven references to each dangling, so neither document read back. The interchange form states a kept stub in full, as the schema requires of its metaclass: its name and declared name from its qualified name, each derived flag by its rule from what the stub states (`isReference` against `isComposite`, `mayTimeVary` with `isVariable`, `isConjugated` for a conjugated port definition, `featureTarget` the last stated chaining feature or the feature itself), each other boolean at its default, and every other property empty, so both stubs are schema-valid. A stub of a metaclass with a mandatory value it cannot know (a relationship's ends, a function's `result`, a comment's `body`: 109 of the 175 metaclasses) is still kept, with that value written empty, and the schema gate pins that such a stub is invalid on those values alone. A kept stub's `qualifiedName` is spelled with each segment as an escaped name, so one that needs quoting (`Missing::'it\'s'`) keeps its name and is refused by it. Those empty values are the form's completion of an element the conversion knows only by id, type and qualified name, not statements about the library element of that name. The pilot never writes a library element in a user model's element form and its library ids are the bundled ones, so it cannot produce the case.

Re-recorded on the NPR7150 register queries (`RequirementMappingEntries` and `SoftwareClassificationRegister` in the supplied `NPR7150.sysml` keep usages only, each through one more `WhereType` invocation): no row changes bucket and no element or property count moves. The two invocations are 26 more library elements in the pilot's export of `examples/npr7150-demo/npr7150-demo.sysml`, left out as every library element is, which is `pilotLibraryElements` 15305 → 15331 in that fragment, 59289 → 59315 under the `examples` root and 82006 → 82032 overall.

Re-recorded on the body-declared connector-end change (a connector the graph states no ends for — a connection or interface whose ends are declared in its body, `connection k : C { end :>> e1 ::> d1; end :>> e2 ::> d2; }`, and a message — completes `Connector::connectorEnd`, `relatedFeature`, `sourceFeature` and `targetFeature` from the metamodel evaluator, KerML 1.1 §8.3.3.4.4 `deriveConnectorRelatedFeature` with `connectorEnd` redefining `Type::endFeature`): 23 fragments move, every moved row a `connectorEnd`, `relatedFeature`, `sourceFeature` or `targetFeature` row leaving ours-missing, 199607 → 199493. The 57 that land in present-equal (2494605 → 2494662) are on the `ConnectionUsage`, `InterfaceUsage` and `Connector` rows of connectors with body-declared ends and on `FlowUsage` and `Flow` rows of messages whose inherited ends the pilot states alike. A message's `connectorEnd` is the two ends it inherits, the value its `endFeature` already states, so it lands where that row is: 15 in present-different (179480 → 179495) on the `FlowUsage` rows whose `endFeature` differs from the pilot's in the same way, and 42 in indeterminate (80942 → 80984, `unkeyedReferences` 210956 → 210998) where the inherited ends are library elements the referee has no key for. No row leaves present-equal.

Re-recorded on the implied effective-name change (a feature its clause leaves nameless states the `name` of the feature it implicitly redefines, and its owning membership the same `memberName`, KerML 1.1 §8.3.3.3.4 `Feature::namingFeature`/`effectiveName`: a transition's `transitionLinkSource` and `transitionLink`, an expression's `x`, `y` and `result`, an invocation's parameters and result by the invoked function's own; and a `send` whose head states no message, `via` or `to` owns no empty payload parameter, as the pilot's does not): 344 fragments move. `memberName` and `ownedMemberName` gain 12093 present-equal and `name` 11883, out of ours-missing. The pairing reads names, so 1438 more elements pair (matched 122494 → 123932, ours-only 16662 → 15196, pilot-only 25057 → 23619) and every property row of theirs is counted for the first time: that is the whole growth of present-different and ours-missing under `member`, `membership`, `inheritedMembership`, `feature`, `type` and `definition`, gaps of those elements that were unmeasured before. Over the elements already paired no fragment row loses a present-equal count: the membership ends, `ownedMemberParameter`, `directedFeature`, `input` and the send arguments move present-different → present-equal (178 at most), 41 values move to indeterminate (`usage` 36, `ownedMember` 5), and 2 `parameter` values move to ours-missing, the body-declared parameters of a bare `send`. The newly paired elements are 270 `Feature` (`type`, `inheritedFeature` and `inheritedMembership` each +270 ours-missing, `feature` and `featureMembership` +266, `member` and `membership` +166), 326 `ReferenceUsage` (`definition` and `type` +320), 120 `Membership` (`membershipOwningNamespace` +120) and the expressions under them (`FeatureReferenceExpression.isModelLevelEvaluable` +84 and `featuringType` +57, `OperatorExpression.instantiatedType` and `isModelLevelEvaluable` +28 and `featuringType` 831 → 848): 57 rows rise by 3083 ours-missing in all, 56 of them by no more than their element total rose, the 57th being `SendActionUsage.parameter` above, and nine rows fall by 35057 (`Feature.name` 10952 → 137). A change trigger's result then took the `result` of the reference wrapping its condition, which shares its node, where the pilot states `TriggerWhen::changeSignal`; it states `changeSignal` now, and 3 fragments re-record with `name`, `memberName` and `ownedMemberName` +6 present-equal each, out of present-different and ours-missing. A sequence of more than two items then nests, `(a, b, c)` as `','(a, ','(b, c))` (KerML 1.1 §8.2.5.8.2: the `,` operator is binary and its second operand is the rest of the list), where the writer had stated one `,` over all the items, and an import states one `ElementFilterMembership` per bracket of `[c1][c2]` (§8.2.3.4.2 `FilterPackage`, one `FilterPackageMember` each), where it had stated one membership of their conjunction: the nested `,` expressions, the second filter conditions and everything under them pair for the first time: against the baseline before these changes 346 fragments move, matched goes 122680 → 127225, ours-only 16593 → 13266 and pilot-only 24871 → 20326, and no row loses a present-equal count. The classification rows below rose from 59 and 29 to 62 and 30, and the chain targets from 108 to 113, only because the nested `,` expressions and the second filter conditions pair now and bring theirs into the comparison. The structure differential (`internal/translate/export/testdata/structure_differential_expected.txt`) moves with it, and its only falls in `equal` are elements the writer no longer states, none a value that was equal and is now different: in `examples/pilot-corpora`, `Feature::type` falls by one in `kerml-examples/Simple Tests/Filtering.kerml`, where the conjunction the writer had made of `[c1][c2]` is gone with its features (`equal` 41 → 40, `different` 38 → 35), and `Usage::isReference`, `nestedAction`, `nestedMetadata`, `nestedOccurrence`, `owningDefinition` and `owningUsage` each fall by one in `sysml-examples/Simple Tests/ActionTest.sysml`, as do `Usage::isReference` and `Usage::owningUsage` in `examples/spec-examples/sysml/7.17.7/2.sysml`: each file has one bare `send` whose body declares its payload (`action s send { in payload; … }`, `in :>> payload = s;`), for which the writer had stated an unnamed payload parameter beside the declared one, and the pilot owns the three declared parameters only. Eight rows leave that file because nothing on them differs any longer: `FeatureMembership::owningType` and `Membership::membershipOwningNamespace` in `examples/pilot-corpora` (1 different each), those two with `Expression::result` and `Relationship::owningRelatedElement` in `examples/spec-examples` (2 each), and `Element::name` and `Membership::memberName` in `tests/testdata` (245 each). That send is also the one new row of the element-properties agreement, `SendActionUsage::parameter` in `value.txt`, keyed by hand under the existing clause `symbol-64` because the recorder wrote it without a key, and the import-filter edge of the syntax tree adds `Filtering.kerml` to `tests/corpus/testdata/construct_cover.txt` (95 → 96 files). Still different after that are 65 `Feature.name` and 31 `ParameterMembership.memberName` values, and 113 `Feature.name` pilot-missing, none of them a name the two sides give the same feature differently: the comparison pairs unnamed owned features by position, and on these the pilot owns a feature this writer does not, so each name is read against its neighbour's. Three causes account for all of them, and each is adjudicated, not a gap of the writer.

Re-recorded on the self-model's model-hygiene passes (`examples/self-model/pipeline.sysml` gains the `ModelHygienePass` and `UnusedDefinitionPass` parts of the pass registry and counts 72 passes): the `examples` root alone, in the shapes its other pass parts already have, and no class of difference joins or leaves. With the pilot's implied relationships in the comparison, `examples` gains 54 matched elements, 21 ours-only and 18 pilot-only, with 68 more of our elements unkeyable. Our side moves in the `pipeline.sysml` fragment alone (54 more matched, 21 more ours-only); the other seven `self-model` fragments, which import it, move in their pilot-side counts only, and no fragment gains or loses a row.

- **A feature chain's target** (113 `Feature.name` pilot-missing). The pilot owns a nameless feature under the `source` parameter of every `FeatureChainExpression`, so the expression's `result` is read against it. KerML 1.1 §8.4.4.9.6 has a feature chain expression "parsed with an argument Expression for the source parameter and, additionally, a non-parameter Membership for its targetFeature": the feature nested in `source` is not parsed but held for the implied redefinitions of Table 11, Note 5, and this writer states it with the other implied content, under `-include-implied`, named `target`. For `package H { part def P { attribute v : ScalarValues::Integer; } part p : P; attribute w = p.v; }` the plain conversion states 27 elements and `source` owns nothing; with `-include-implied` it states 109 and `source` owns the `Feature` `target` through a `FeatureMembership`. Both were so before this change.
- **A classification's implicit operand** (62 `Feature.name`, 30 `memberName`). The pilot gives a prefix `@T` the self-reference operand `seq` before `type`, so `type` is read against `seq` and `result` against `type`. §8.2.5.8.1 `ClassificationExpression` makes the first `ArgumentMember` optional, and §7.4.9.2 says the operand is then "implicitly Anything::self": the grammar owns no operand for it, which is what this writer states, and the pilot writes the implicit one out as an owned parameter. Four of the rows are a `result` read against `seq` where the type after the operator does not resolve in the fragment and this writer owns no `type` parameter either.
- **An operand-less `not`** (3 `Feature.name`, 1 `memberName`, one specification example). For `[not @T]` the pilot states `@` over a `not` that owns no operand; §8.2.5.8.1 `UnaryOperatorExpression` requires the `ArgumentMember` of a unary operator, and this writer states `not` over `@T`.

Re-recorded on the connection context metadata (`ConnectionContext` joins the supplied `OpenSysMLRenderings.sysml`, and `DiagramLayout.sysml` gains its arrangement and rank vocabulary): no row changes bucket and no element or property count moves. `examples/views-demo.sysml` imports `OpenSysMLRenderings::*`, so the definition, its documentation and its two features are 23 more library elements in the pilot's export of that file, left out as every library element is, which is `pilotLibraryElements` 47 → 70 in that fragment, 59315 → 59338 under the `examples` root and 82032 → 82055 overall. The `DiagramLayout` additions reach no export.

Re-recorded on the NPR7120 demo (`examples/npr7120-demo/npr7120-demo.sysml` joins the `examples` root, 73 → 74 files and 956 → 957 overall; the `NPR7120` library it uses was already supplied): no existing fragment moves. The demo is a new fragment — 810 elements matched, 39 ours-only and 61 pilot-only, the proportions `npr7123-demo.sysml` holds for the same compliance-register shape, no type mismatch, converted alone like it (`oursColliding` 56 → 57, 26 → 27 under `examples`), with 23636 of the pilot's elements left out as library elements, which is `pilotLibraryElements` 82055 → 105691 (59338 → 82974 under `examples`), and six of the pilot's nameless `Feature`s unkeyable — together 127225 → 128035 matched, ours-only 13266 → 13305, pilot-only 20326 → 20387, present-equal 2648486 → 2664340, present-different 176764 → 177765, ours-missing 170221 → 170889, pilot-missing 92777 → 93465, absent-both 2805245 → 2823800 and indeterminate 84471 → 86419, every one under the `examples` root; pilot-nondeterministic does not move.

Re-recorded on the assignment-target change (the target an assignment writes is what SysML.xtext `FeatureChainMember` gives it, a `Membership` the assignment owns to the one feature written, `assign x := 1;` or `b` of `a.b`, or an owned chain `Feature` with one `FeatureChaining` per link, `b.c` of `a.b.c`; the base `a` is owned once, by the target parameter through a `FeatureValue`, SysML.xtext `TargetBinding`; before, a `FeatureReferenceExpression` or `FeatureChainExpression` with a result parameter wrapped every target): 36 fragments move, 14 under `spec-examples`, 12 under `examples`, 3 each under `pilot-validation` and `training`, 2 under `pilot-examples` and one each under `manual-examples` and `testdata`, the models that state an assignment. 217 more elements match (128140 → 128357, pilot-only 20282 → 20065), the target `Membership`s and the base expressions under the target parameter, and 879 fewer are ours alone (13192 → 12313): the wrapping expression of each target with its owning membership, its result `Feature`, that result's `ReturnParameterMembership` and its referent `Membership`, none of which the pilot writes; with them go 8 duplicate and 50 unkeyable elements of ours (631 → 623, 22221 → 22171). Present-equal 2666809 → 2670394 and present-different 177925 → 177340, the `AssignmentActionUsage` rows `ownedRelationship`, `ownedMembership`, `ownedMember` and `ownedElement` now listing what the pilot lists; ours-missing 171158 → 171325, pilot-missing 93524 → 93724, absent-both 2826445 → 2829546 and indeterminate 86459 → 86488 are the newly matched elements' properties joining the buckets their metaclasses already hold.

Re-recorded on the written feature chain change (`d.c.n` is one `FeatureChainExpression` applied to `d` that owns a chain `Feature` with one `FeatureChaining` per name after the first, KerML 1.1 §8.2.5.8.2 `OwnedFeatureChainMember`, wherever it is written as an expression, an assignment's value included, where the conversion had written one nested `FeatureChainExpression` per name): 39 fragments move, in every root but `kerml-examples` and `probes`. The 113 chains of two or more names the pilot's corpora write now key their elements against the pilot's: 931 more matched elements (128357 → 129288), 931 fewer pilot-only (20065 → 19134) and 1761 fewer ours-only (12313 → 10552), the nested expressions with their `source` and `result` parameters being gone. By class, `FeatureChaining` gains 253 matched, `Feature` 226 (the 113 chain Features and the 113 `result` parameters now read against them), and `FeatureReferenceExpression`, `Membership`, `OwningMembership` and `ReturnParameterMembership` 113 each, the source operand and its memberships. Present-equal grows 2670394 → 2690406 and present-different shrinks 177340 → 174810: `FeatureChainExpression.argument`, `parameter`, `result`, `output`, `directedFeature`, `ownedFeature`, `ownedMember`, `ownedElement`, `ownedMembership` and `ownedRelationship`, and the `memberElement` of the `FeatureValue` binding the source, lose 113 present-different values each, and `Feature.ownedFeatureChaining`, `ownedRelationship` and `chainingFeature` 113, 113 and 111 ours-missing. Ours-missing (171325 → 172257) and pilot-missing (93724 → 93862) grow only by the properties of the newly compared elements, in the families their classes already carry: `owner` on each new relationship is pilot-missing (253 `FeatureChaining`, 113 each `Membership`, `OwningMembership`, `ReturnParameterMembership`), as on every relationship element; the chain Features join the rows every plain `Feature` is ours-missing on (`feature`, `featureMembership`, `inheritedFeature`, `inheritedMembership`, `member`, `membership`: 121 each; `type` 129, a library type the comparison cannot key); and the source `FeatureReferenceExpression`s add 112 each to `featuringType` and `isModelLevelEvaluable`. The 113 pilot-missing `Feature.name`, `direction`, `owningFeatureMembership` and `owningType` of a feature chain's target, listed above, are gone with the nested expressions. No row loses an equal value.

Re-recorded on the library-annotation change (a metadata usage a library type owns in its body is held by an OwningMembership, SysML.xtext `AnnotatingMember`, so a type that inherits it lists it under `inheritedMembership` and not under `feature`, `inheritedFeature`, `featureMembership` or `usage`): no element match moved; 3 fragments move, all under `examples`, in 17 rows, every one a `feature`, `inheritedFeature`, `featureMembership` or `usage` of a usage typed by an annotated library definition. Present-equal 4222444 → 4222490, present-different 629911 → 629448, indeterminate 205125 → 205542 (lists that now agree up to the unkeyed library references both sides state); no other bucket moves. `npr7120-demo`: `ItemUsage.featureMembership` and `ItemUsage.usage` 9 rows each different → equal, `ItemUsage.feature` and `ItemUsage.inheritedFeature` 9 each different → indeterminate, `PartUsage.usage` 2 different → indeterminate. `npr7123-demo`: `ItemUsage.featureMembership` and `ItemUsage.usage` 13 each different → equal, `ItemUsage.feature` and `ItemUsage.inheritedFeature` 13 each different → indeterminate, `PartUsage.feature` and `PartUsage.inheritedFeature` 2 each different → indeterminate, `PartUsage.featureMembership` 1 different → equal and 1 → indeterminate, `PartUsage.usage` 1 different → equal and 2 → indeterminate. `npr7150-demo`: `RequirementUsage.feature`, `featureMembership`, `inheritedFeature` and `usage` 91 each different → indeterminate. No row moves away from the pilot.

Re-recorded on the referenced-member change (a `verify r;`, `assume c;`, `require c;` or `frame c;` membership answers `referencedConstraint` with the feature its owned usage's ReferenceSubsetting references, as `RequirementConstraintMembership::referencedConstraint` is derived, SysML v2 §8.3.20.9, where it had answered the owned usage): 33 fragments move, in the `examples`, `manual-examples`, `pilot-examples`, `pilot-validation`, `spec-examples` and `training` roots, and only on that property. Present-equal grows 4217867 → 4217950 and present-different shrinks 632037 → 631954: `RequirementVerificationMembership.referencedConstraint` loses its 53 present-different values, `RequirementConstraintMembership.referencedConstraint` its 25 and `FramedConcernMembership.referencedConstraint` 5, each now equal. The other two `FramedConcernMembership` values, both in the specification fragment `sysml/7.26.3/2.sysml`, stay present-different: its `frame 'system breakdown';` and `frame 'modularity';` name concerns the fragment does not declare, and a reference that names no feature (it does not resolve, or it names a definition) answers the owned usage, as the derivation states (`let referencedFeature : Feature = ownedConstraint.referencedFeatureTarget() in if referencedFeature = null then ownedConstraint else if referencedFeature.oclIsKindOf(ConstraintUsage) then referencedFeature.oclAsType(ConstraintUsage) else null`) and as the pilot answers. Both sides name that owned usage; the values differ only in how each identifies it, this writer by the name the reference states and the pilot by position, as the same memberships' `ownedConcern` does. No element count moves.

Re-recorded on the `bool` feature change (a KerML `bool` feature is typed `BooleanExpression`, KerML §8.3.4.7.2, where the graph had typed it `BooleanUsage`, a name the metamodel does not declare): 3 fragments move, `examples/parser_features_demo_advanced_bodies.kerml`, `spec-examples/kerml/7.4.8.5/1.kerml` and `spec-examples/sysml/8.4.13.3/2.kerml`, each a file that declares a `bool` feature. The element is now matched under the pilot's own metaclass: matched elements grow 271304 → 271311 and type mismatches shrink 471 → 467; present-equal grows 4296396 → 4296593, present-different shrinks 640537 → 640535, ours-missing 85615 → 85534 and pilot-missing 36247 → 36243. No row moves away from agreement.

Re-recorded on the invariant change (a KerML `inv` is typed `Invariant`, KerML §8.3.4.7.4, where the graph had typed it `ConstraintUsage`, a SysML usage): 2 fragments move, `kerml-examples/Individuals Examples/JohnIndividualExample.kerml` and `kerml-examples/Simple Tests/TextualRepresentation.kerml`, the two compared files that declare an `inv`. The invariant and what it owns, which had stood unmatched on both sides, are matched: matched elements grow 271311 → 271350, ours-only shrinks 44433 → 44394 and pilot-only 66634 → 66595, and type mismatches shrink 467 → 466. Present-equal grows 4296593 → 4297234 and pilot-missing shrinks 36243 → 36235. Present-different grows 640535 → 640596 and ours-missing 85534 → 85543: these are properties of the newly matched elements, compared now for the first time, in rows the same metaclasses already carry elsewhere (`Feature.feature`, `Feature.inheritedMembership`, `Feature.member`); the `Invariant` rows that held SysML-only properties the pilot's element does not have (`constraintDefinition`, `definition`, `usage`, `isReference`, `mayTimeVary`) are gone.

Re-recorded on the bare-name change (a bare name the model leaves unresolved stays a name: the writer had looked it up among the short names of every library element, whatever the model imports, and stated the element it found; it now reaches a library member only through an import visible where the name is used, and a qualified name such as `ScalarValues::Real` resolves as before): 25 fragments move, 21 under `spec-examples`, 2 under `pilot-examples` and one each under `examples` and `testdata`. No element match moves and no row loses a present-equal count; every moved value lands in ours-missing, 110 out of indeterminate and 9 out of present-different (ours-missing 85543 → 85662, indeterminate 207628 → 207518, present-different 640596 → 640587), with unkeyed references 414056 → 414018 and extension properties 504803 → 504839 for the names now carried as names. Each moved value is a reference this repository's own name resolution does not answer for the file as it is compared, alone, and the element the lookup had stated for it was a guess by spelling. Adjudicated file by file:

Re-recorded on the inherited subject and objective change (a requirement, case or viewpoint that declares no subject states the library subject it inherits as its `subjectParameter`, SysML v2 §8.3.20.9 and §8.3.17.2, and a case that declares no objective the library objective it inherits as its `objectiveRequirement`, §8.3.17.2; the evaluator had refused both where the inherited member is a library element the model's structure holds no rows for): 88 fragments and `index.json` move, 24 under `examples`, 19 under `pilot-examples`, 15 under `spec-examples`, 11 under `pilot-validation`, 8 each under `manual-examples` and `training` and 3 under `testdata`. No element match moves and only these two properties do: 589 `subjectParameter` values and 96 `objectiveRequirement` values leave ours-missing for present-equal (ours-missing 85662 → 84977, present-equal 4297304 → 4297989), each now the element the pilot states. No value lands in present-different, pilot-missing or indeterminate.

- `spec-examples/sysml/8.4.12.1/1`–`3` and `8.4.12.2/1`–`4`: the examples type an item or a payload by `I` and a flow by `M`, which they do not declare (`sysml -validate` reports both unresolved); the lookup had typed them by `ISQBase::'International System of Quantities'::I` and `::M`, the dimension symbols of electric current and mass. `ItemUsage.type`, `PayloadFeature.type`, `ReferenceUsage.type`, `FlowUsage.type` and the `type`, `general`, `target` and `relatedElement` of their `FeatureTyping` move indeterminate → ours-missing; the `PayloadFeature.type` of `8.4.12.2/1` and `/3` moves present-different → ours-missing.
- `spec-examples/sysml/8.4.13.6/2`–`4`, `8.4.13.10/3`–`4`, `8.4.18.1/2` and `8.4.19.1/1`: a parameter typed by an undeclared `T` (reported unresolved) had been typed by the dimension symbol `ISQBase::'International System of Quantities'::T`. `ReferenceUsage.type` and the four `FeatureTyping` ends move indeterminate → ours-missing.
- `spec-examples/kerml/7.3.4.2/1`–`2` and `spec-examples/sysml/7.6.3/1`–`2`: `subsets f` names an undeclared `f` (reported unresolved), which had become `SampledFunctions::interpolateLinear::Linear::f`, a feature nested in a library calculation. `Subsetting.subsettedFeature`, `general`, `target` and `relatedElement` move indeterminate → ours-missing.
- `spec-examples/sysml/8.4.17.3/1`–`2`: the expression names the same undeclared `f`; `FeatureReferenceExpression.referent` and its `Membership.memberElement` move indeterminate → ours-missing.
- `spec-examples/sysml/7.17.12/5`: `position` is undeclared (reported unresolved) and had become `Interfaces::excludingOnce::position`; `FeatureReferenceExpression.referent` and `Membership.memberElement` move indeterminate → ours-missing.
- `testdata/lex/basic.sysml`: `attribute mass : Real;` with no import of `ScalarValues` (reported unresolved, with the import to add). `AttributeUsage.type` moves present-different → ours-missing and the `FeatureTyping` ends indeterminate → ours-missing.
- `examples/qvts/queries.sysml`: `row.mass` where `row : Lander::Payload` is declared in the sibling `lander.sysml`, which a file compared alone does not load; the lookup had answered `ISQBase::mass`, a different element from the `Payload::mass` the pilot states. `FeatureChainExpression.targetFeature` and `Membership.memberElement` move present-different → ours-missing.
- `pilot-examples/Vehicle Example/Annex_A_VehicleViews.sysml` and `SysML v2 Spec Annex A SimpleVehicleModel.sysml`: one `vehicle_b.mass` each, where `vehicle_b` does not resolve (reported unresolved), so the chain has no type to find `mass` in; the lookup had answered `ISQBase::mass`, which is not the `mass` the pilot states. `FeatureChainExpression.targetFeature` and `Membership.memberElement` move present-different → ours-missing in both.

The same change moves the convert-fixture baseline of the normative schema gate (`tests/export/testdata/api_json_normative_schema_baseline.json`) away from the schema, on purpose: `missingRequired/type` 104 → 121 over the same 6726 elements, every other figure unchanged (246 invalid elements; the 17 typings were already invalid on other properties). The recorder refuses a growth over the same elements, so the baseline was removed and recorded anew. The 17 are the `FeatureTyping` elements of features the fixtures type by a bare `ScalarValues` name with no import, each of which `sysml -validate` reports as `unresolved reference` with the import to add, so the absent `type` is the model's own state and the element the lookup had stated was not something the model says:

| Fixture | Feature | Written type |
| --- | --- | --- |
| `bounds.sysml` | `Bounds::Fleet::count` | `Integer` |
| `docs_before_members.sysml` | `Documented::Wheel::radius` | `Real` |
| `metadata_bodies.sysml` | `Annotated::Safety::level` | `Integer` |
| `metadata_bodies.sysml` | `Annotated::Safety::reviewer` | `String` |
| `metadata_bodies.sysml` | `Annotated::Safety::isSet` | `Boolean` |
| `metadata_bodies.sysml` | `Annotated::Safety::audit::year` | `Integer` |
| `metadata_bodies.sysml` | `Annotated::Car::mass` | `Real` |
| `metadata_bodies.sysml` | `Annotated::car::range` | `Real` |
| `requirements.sysml` | `Reqs::Positive::value` | `Real` |
| `requirements.sysml` | `Reqs::Safe::margin` | `Real` |
| `values.sysml` | `Values::Total::x` | `Real` |
| `values.sysml` | `Values::Total::y` | `Real` |
| `values.sysml` | `Values::Total::result` | `Real` |
| `values.sysml` | `Values::Sized::size` | `Real` |
| `values.sysml` | `Values::Sized::label` | `String` |
| `values.sysml` | `Values::Sized::total` | `Real` |
| `views_flows_parameters.sysml` | `FlowsAndViews::Measure::mass` | `Real` |

<!-- doc-counts:begin apijson-roots -->
The per-root table, rendered from the baseline when the site builds.
<!-- doc-counts:end apijson-roots -->

The .NET client self-model additions keep the corpus at 935 files and add 53 matched elements in the
`examples` root: the new client definition with its connection code and token option, instance,
service connection and allocation, not a change to either exporter's treatment of the existing
model. They add 2 ours-only elements there, the `sysx:Note` entries of the two `//` notes the
client's definition carries, which the pilot has no counterpart for; no other root's elements move.

**An `about` clause's Annotation** (re-recorded when the writer began stating one `Annotation`
element per element an annotating element's `about` names — `@M about x, y;`, `metadata m : M
about x;`, `comment about x` — owned by the annotating element after its typing and ahead of its
body through `ownedAnnotatingRelationship`, as KerML 8.3.2.3.2 and the pilot state it, where the
collapsed `annotatedElement` alone stood; a metadata usage's typing is owned ahead of its body
members, as the pilot orders it): 29 rows moved, every one an `Annotation`, `Comment`,
`MetadataUsage` or `MetadataFeature` row, none with fewer equal. 36 more `Annotation` elements match
(43 with the seven a dependency owns for its prefix metadata): `annotatingElement` and
`owningRelatedElement` 43 equal, `owningAnnotatingElement` and `source` 36 equal (a prefix's annotation
states neither, as before), `MetadataUsage.ownedRelationship`
279 → 384 equal and 105 → 0 different, `MetadataUsage.ownedAnnotatingRelationship` 13 and
`Comment.ownedAnnotatingRelationship` 15 ours-missing → equal. What stays: seven annotations whose
`about` names an element the specification snippet never declares (`sysml/7.27.2/3`,
`kerml/7.4.13/3`: `about SecurityRequirements, SecurityDesign`) carry no `target`,
`annotatedElement` or `relatedElement` on our side — an unresolved name is written as no reference,
as everywhere — and their owners' derived `annotation` is ours-missing for the same reason (4
`MetadataUsage`, 1 `Comment`); one `Annotation.annotatedElement` is present-different
(`Simple Tests/Comments.kerml`, `comment about a` where `a` is `doc <a>`): both sides target the
documentation, which the referee keys `Comments::A::a` on ours and `Comments::A/Documentation[0]` on
the pilot's; and one comment's annotation is pilot-missing (`Simple Tests/CommentTest.sysml`), the
pilot listing none for it.

**A `crosses` clause's CrossSubsetting and a type's operand relationships** (re-recorded when the
writer began stating the `CrossSubsetting` an end owns for `crosses x` or `=> x`, with the chain
`Feature` and `FeatureChaining`s of a chain target, and one `Unioning`, `Intersecting` or
`Differencing` per operand of `unions`, `intersects` and `differences` — KerML.xtext
`OwnedCrossSubsetting`, `UnioningPart`, `IntersectingPart`, `DifferencingPart`, each an
`ownedRelationship` of the feature or type — where the collapsed `crosses`, `unions`, `intersects`
and `differences` alone stood): 25 fragments moved. 201 more elements match, every one a pilot-only
element before (matched 109597 → 109798, pilot-only 28700 → 28499; ours-only and type mismatches
unchanged): 26 `CrossSubsetting`, 59 `Unioning`, 10 `Intersecting`, 13 `Differencing`, 31 chain
`Feature`s and their 62 `FeatureChaining`s. Present-equal grows 2173330 → 2175849 and ours-missing
falls 264043 → 263988: `ownedCrossSubsetting`, `ownedUnioning`, `ownedIntersecting` and
`ownedDifferencing` go from ours-missing to equal on every owner (26, 25, 5 and 6 values), and
`ownedRelationship`, `ownedElement`, `ownedSpecialization` and `ownedSubsetting` lose 34, 19, 26 and
8 present-different values on the owners. No row loses an equal value. What the new elements add
to the other buckets is what their classes already carry: `owner` on each of the 170 relationships
is pilot-missing, as on every relationship element (the pilot states none); the 31 chain Features
join the rows every plain `Feature` disagrees on (`member`, `membership`, `feature`,
`featureMembership`, `inheritedFeature`, `inheritedMembership`: 28 present-different, 3
ours-missing; `featuringType` 8 ours-missing and 6 indeterminate, as on the other chain Features);
and the operands and links a specification snippet never declares are written as no reference, as
everywhere — five `Unioning` targets (`kerml/7.3.2.7/2`–`4`: `unions Adult, Child`) and two chain
links (`kerml/7.4.5.2/4`: `crosses ownedAsset.owningEntities`) are ours-missing with the
`relatedElement`, `chainingFeature`, `featureTarget` and `type` derived from them.

**A declaration's Disjoining, FeatureInverting and TypeFeaturing** (re-recorded when the writer
began stating one `Disjoining`, `FeatureInverting` or `TypeFeaturing` per target of a declaration's
`disjoint from`, `inverse of` and `featured by` clause, with the chain `Feature` and
`FeatureChaining`s of a chain target — KerML.xtext `OwnedDisjoining`, `OwnedFeatureInverting`,
`OwnedTypeFeaturing`, each an `ownedRelationship` of the type or feature — where the collapsed
`disjointFrom`, `inverseOf` and `featuringType` alone stood): 23 fragments moved. 96 more elements
match, every one a pilot-only element before (matched 114698 → 114794, pilot-only 26925 → 26829;
ours-only and type mismatches unchanged): 79 `TypeFeaturing`, 10 `Disjoining` and 7
`FeatureInverting`. Present-equal grows 2333281 → 2334432, present-different falls 168600 → 168515
and ours-missing falls 186353 → 186247: `ownedTypeFeaturing`, `ownedDisjoining` and
`ownedFeatureInverting` go from ours-missing to equal on every owner (78, 9 and 7 values),
`ownedRelationship` gains 89 equal values on the owners, and `featuringType` goes from ours-missing
to equal on 6 `Feature`s and 26 `MultiplicityRange`s. No row loses an equal value. What the new
elements add to the other buckets is what their classes already carry: `owner` on each of the 96
relationships is pilot-missing, as on every relationship element (the pilot states none), and two
of them join the unkeyable elements. The targets a specification snippet never declares are written
as no reference, as everywhere — four `Disjoining` targets (`kerml/7.3.2.2/1`, `kerml/7.3.2.5/3`),
two `TypeFeaturing` targets and one `FeatureInverting` target (`kerml/7.3.4.2/7`) are ours-missing
with the `relatedElement` and `target` derived from them. One `TypeFeaturing` of
`sysml/8.4.13.3/2` (`featured by AC` on a member the snippet completes with undeclared names)
states a `featuringType` that differs from the pilot's; which of the three there it is was not
determined.

**Every connector end's `[1..1]`** (re-recorded when the writer began stating the implicit `[1..1]`
of a positional end — `connect a to b`, `bind a = b`, `first s1 then s2`, `allocate a to b` — as it
already did a named end's, SysML v2 §7.13.2 "If a multiplicity is not explicitly declared for an end
feature, then a default of 1..1 is implicitly declared for it"; the pinned pilot states one on every
such end (`source`/`target`, `thisThing`/`sameThing`, `earlierOccurrence`/`laterOccurrence`, an
interface definition's ends) and none on a flow usage's `FlowEnd`s, which the writer leaves alone):
90 rows moved. 490 Multiplicity elements are ours-only, not matched: the positional end owning each
is an end the referee cannot pair (the pilot names it `source`/`target`, ours is positional —
`ConnectionUsage.ownedEndFeature` 8 equal, 81 different, unchanged), so its Multiplicity has no pilot
counterpart to pair with either. The one positional end it does pair gains its Multiplicity:
`ReferenceUsage.multiplicity` ours-missing 1 → 0, every `Multiplicity` row 3127 → 3128 and
`OwningMembership` row 12824 → 12825 (the same columns as before), `ReferenceUsage.ownedElement`,
`ownedMember` and `ownedMembership` ours-missing 10/9/9 → 9/8/8; matched elements 99782 → 99784,
ours-only 18470 → 18960, pilot-only 31543 → 31541; nothing else moved (the same 90 rows against develop's
#1915 writer as against the one before it; the gap table's seven `Multiplicity` rows grow 3127 → 3128 for the
cause they already state).

**Every multiplicity specializes `Base::naturals`, an `individual` definition's its own `Base::zeroOrOne`**
(re-recorded with the implied specializations of KerML 8.3.3.1.9 `checkMultiplicitySpecialization` and
SysML 8.3.9.3 `checkOccurrenceDefinitionMultiplicitySpecialization`, on the writer of #1950, #1990, #1970 and #1932 — develop's
#1915 write-time completion with every connector end's `[1..1]`, keyed by its id, the nested usages'
subsettings and the disjoint port types): 127 rows moved, matched elements 99773 → 99834,
present-equal +1286, present-different +23211, ours-missing −23603, pilot-missing +61, ours-only +73,
pilot-only −61. (1) With a base to read, the completed lists now reach every `Multiplicity`: its `feature`,
`featureMembership`, `inheritedFeature`, `inheritedMembership`, `member` and `membership` rows (61–67 of
§ Launch-ready gaps) move 3126 ours-missing → 3125 present-different (1 stays ours-missing), and `MultiplicityRange`'s four 1215 → 1215
present-different — different, not equal, for the reasons the inherited family already carries (causes 1–2
above: the pilot lists `Base::naturals`' members by ids the key does not reach and orders implied bases first);
`Multiplicity.type` (3128) and `MultiplicityRange.type` (1215) stay ours-missing as `PartUsage.type` (580) does:
the writer states `type` for a written typing only, not from an implied base. (2) The Turtle and API-JSON
stubs now name `Base::naturals`, its range and memberships, which the completed lists reference: the library
owners' `ownedFeature`/`ownedFeatureMembership`/`ownedMember`/`ownedMembership`/`ownedRelationship` rows move
present-different → present-equal (`Class` 152, `Feature` 90, `Type` 70, `Structure` 67, `Behavior` 33,
`Association`/`Step` 4, `Predicate` 1), and the stubs' `FeatureMembership`, `OwningMembership` and
`Specialization` properties leave absent-both for present-equal (540, 99 and 217) with the pilot missing a few
(30, 9, 22 — members the pilot's stubs do not state; `OwningMembership.relatedElement`/`target`/
`memberElementId` 432 → 437 pilot-missing, `Feature.owningFeatureMembership` 221 → 191); `Specialization.
general` gains 3 ours-missing and `BooleanExpression.type` 1 (library targets the key does not reach). An
earlier record of this branch read a KerML `multiplicity m subsets n;` member's `subsets` as its declared
general (22 more `Specialization` and 30 more `FeatureMembership` elements matched, all in `kerml-examples`,
`spec-examples` and `tests/testdata`); that movement is part of the figures above. The empty `Multiplicity`
an `individual` definition is parsed with is the one #1942's entry already matches (its `multiplicity` rows
stay present-equal). Not copied from the pilot, the clauses in hand: its `Base::exactlyOne` for a
feature-owned and `Base::zeroOrOne` for every classifier-owned `Multiplicity` (`ImplicitGeneralizationMap`),
which no clause requires — only an `individual` definition's takes `zeroOrOne`.

**A satisfy or verify usage is a requirement check** (re-recorded when the implied-generalization
audit gave `satisfy requirement` and an objective's `verify requirement` their library bases,
`Requirements::satisfiedRequirementChecks` / `requirementChecks`, where they had only `Base::things`):
in `examples/spec-examples` the subject memberships of two such usages now state the inherited
`subj` as the pilot does (`SubjectMembership.memberName`/`ownedMemberName` 372 → 374 present-equal,
2 → 0 present-different) and one `ReferenceUsage` reports `isVariable`/`mayTimeVary` as the pilot
does (2322 → 2323 equal, 5 → 4 different); the root moved 119498 → 119504 present-equal,
2469 → 2467 present-different, 29346 → 29342 ours-missing. No other root or row moved.

**Defaulted parameters of an invocation** (re-recorded with the extension libraries at
`DocumentQueries::WhereType(…, exact = false)` and `Differ`): the pilot's `InvocationExpression.parameter`
and `.input` list every parameter of the called calculation, a defaulted one the call does not bind
included, while this repository's writer lists the bound ones — so the 34 `WhereType` calls of
`examples` and `docs/manual/examples` moved from present-equal to present-different on both
properties (`InvocationExpression.input` 368 → 359 equal, `.parameter` 382 → 374) when the library
gained the parameter. The further pilot-library elements (198 for `exact`, 810 for `Differ`) are the
new declarations themselves. No other row moved. Listing the defaulted parameters is a writer follow-up.

**A body's result membership is a FeatureMembership** (re-recorded when the writer began stating a
`ResultExpressionMembership` as the `FeatureMembership` subclass it is, KerML 8.3.4.1): the body
Expression of `{ in x; … }` now lists it under `ownedFeatureMembership` and its result under
`ownedFeature`, and the membership states `ownedMemberFeature`, as the pilot does — so
`Expression.ownedFeatureMembership` moved 11 → 39 present-equal (26 present-different, 1 ours-missing
gone), `Expression.ownedFeature` 6 → 25 equal (30 → 13 different) and
`ResultExpressionMembership.ownedMemberFeature` 382 → 428 equal (29 → 2 ours-missing). The
`Expression.ownedFeature` rows still different are bodies whose `in` parameter the pilot types
`Feature` where ours writes `ReferenceUsage` (`Simple Tests/Expansion.kerml`), so the two
parameters key apart. No other row moved.

**A receiver-reached call instantiates a chain Feature** (re-recorded when the writer began spelling
`q.p.f(1)` as KerML 8.2.5.8.3 does — an `OwningMembership` owning a chain `Feature` with one
`FeatureChaining` per link, `sysml:function` the Function typing the final link, the arguments alone as
parameters — where it had written the receiver `q.p` as an unowned `operand`): the receiver-reached
calls of the pilot and specification corpora now key their chain Features against the pilot's (`Feature`
+6 matched, `FeatureChaining` +8, `OwningMembership` +4; 93417 → 93445 matched overall, 1156659 → 1157055
present-equal, 28156 → 28075 present-different), so `InvocationExpression.ownedFeature`/`.result` moved
533 → 537 equal (4 → 0 different), `.ownedMembership`/`.ownedRelationship` 508 → 512, `.parameter`
374 → 378, `.input` 359 → 362, `.argument` 495 → 498, `.operand` lost its 4 pilot-missing rows,
`Feature.chainingFeature` 195 → 199 equal and `Feature.ownedFeatureChaining` 271 → 275 (4 ours-missing
gone each), with the chains' `ReturnParameterMembership`/`ParameterMembership`/`LiteralInteger` rows
following. `InvocationExpression.function` moved 117 → 119 equal, 17 → 13 ours-missing, 397 → 399 indeterminate:
the writer now states the `Function` typing the chain's final link (`Expression::function`, KerML
8.3.4.7.3) — the link's effective type set as the reflective read derives it: declared, inherited
through a subsetting or redefinition, or the library Function its kind implies — so every
receiver-reached call states one; two agree with the pilot, the other two state the Function the
final link inherits or its kind implies, a library element the comparison cannot key (indeterminate).
The chains' `FeatureReferenceExpression.function` and `LiteralInteger.function` rows gain an
ours-missing each from the newly matched expressions, as the rest of that family does. No other row moved.

The writer now states `isConstant = true` for an end that varies in time — a declared `end` usage of a
connection, flow, interface or allocation definition, and the implied end usage of a connector inside an
Occurrence — as SysML v2.1 §8.2.2.6.1 derives it (`isEnd` ∧ `mayTimeVary` ⇒ `isConstant`, satisfying
KerML `checkFeatureEndIsConstant`) and as the reflective read already did, where the export stated only
the `constant` keyword: every `isConstant` row that was different is now equal — `ReferenceUsage` 2236 → 2327
(91 → 0), `PortUsage` 397 → 493 (96 → 0), `PartUsage` 1968 → 1989 (21 → 0), `ItemUsage` 345 → 368 (21 → 0),
`Usage` 21 → 30 (9 → 0) — 1157055 → 1157295 present-equal, 28075 → 27835 present-different overall. No other
row moved.

**A conjugated typing types by the ConjugatedPortDefinition** (re-recorded when the writer began stating
the type of `port p : ~P` as P's `ConjugatedPortDefinition`, the element its `ConjugatedPortTyping` already
named as `type`/`conjugatedPortDefinition`, SysML v2.1 §8.3.12.3 `conjugatedPortDefinition {redefines
type}`, where the collapsed `sysml:type` had named P itself): every `PortUsage.type` row that differed by the
conjugate alone is now equal — 408 → 463 present-equal (56 → 1 present-different; the 91 ours-missing are
ports declaring no typing, whose type the pilot derives, unchanged) — and the `ref`/`usage` features typed by
a conjugate follow, `ReferenceUsage.type` 1348 → 1349 equal (41 → 40 different) and `Usage.type` 9 → 11
(5 → 3); 1985911 → 1985969 present-equal, 149129 → 149071 present-different overall. The one `PortUsage.type`
still different is the connector end `engineToTransmissionInterface::p2` of the pilot's
`IssueMetadataExample`, bound to a `~DrivePwrPort` port where the interface definition's end is a `ClutchPort`:
the pilot's `type` lists both, this writer the bound port's conjugate alone, the inherited `ClutchPort` the
same gap as before. `ConjugatedPortTyping.type`, `.conjugatedPortDefinition` and `.portDefinition` (61 equal
each) and `PortUsage.portDefinition`/`.definition` did not move. No other row moved.

**A port's `input` and `output` are relative to the port** (re-recorded when the element properties began
answering a port's directed features by `Type::directionOf`, KerML 1.1 §8.3.3.1.10: a feature the port owns
keeps the direction it is declared with, and one it inherits is reversed once per conjugation on the way,
through a port it subsets or redefines as through its own `ConjugatedPortTyping`, SysML v2.1 §8.3.12.3; a
port typed `~P` had reversed the features it declares itself as well, and a port subsetting a conjugated one
had reversed none): the `PortUsage.input` and `.output` rows of `ServerSequenceRealization-3` and
`ServerSequenceOutsideRealization-3` in the pilot's Interaction Sequencing Examples, whose conjugated ports
redeclare the features of their definition, move toward the pilot in both files alike — `input` 4 → 5 equal
(1 → 0 different, 2 → 1 pilot-missing, 2 → 3 absent on both sides), `output` 2 → 4 equal (1 → 0 different,
4 → 3 ours-missing): six rows newly equal, 2058517 → 2058523 present-equal, 144369 → 144365
present-different overall. No other row moved; the `FlowEnd.input`/`.output` rows of the same files read as
before.

The scorecard is mostly **ours-missing**: this repository's writer emits a subset of the metamodel's properties, and the referee now measures which, per metaclass. The full ranked scorecard with one concrete example per differing row is `build/pilot-apijson-diff/pilot-apijson-diff.txt` after a run; the baseline keeps every row's seven counts.

**A membership states its ends and its member's names** (re-recorded when the writer began stating
`Membership::source`, `target`, `relatedElement`, `memberName` and `memberShortName` as KerML 8.3.2.4.3 and
8.3.2.1.3 derive them — the owning namespace, the member, both in that order, the member's effective
names — on every membership shape it mints, and the reflective read began deriving `memberName` as the
member's *effective* name, KerML 8.3.3.3.4, so an unnamed parameter is named by the one it redefines):
75 rows moved, all of them `source`, `target`, `relatedElement`, `memberName` or `memberShortName` of a
membership metaclass; 1157295 → 1291382 present-equal, 1067050 → 923659 ours-missing, 27835 → 32953
present-different, 26342 → 30528 indeterminate, 69936 → 70249 pilot-missing. `source` is now equal
wherever the pilot states it (42604 rows, 0 different). `target` and `relatedElement` inherit each
metaclass's `memberElement` row verbatim — `FeatureMembership` 9476 equal / 570 different / 898
indeterminate, `OwningMembership` 9046 / 431 / 226, `ReturnParameterMembership` 4512 / 343, … — because the
end *is* the member, so where the member keys apart (an unnamed member we key positionally, a
library element the comparison cannot key) the end does too; no new disagreement is introduced.
`memberName` moved 15290 rows to equal; the 158 different are memberships keyed by position whose
n-th member differs between the two sides — the rows `memberElement` already counts different, e.g.
`Comment Example/OwningMembership[0]` names `Comment1` on our side and the pilot's `Comment[0]` — not two
names for one member: re-exporting the training, pilot and specification roots with the pilot and
joining the memberships by their member's qualified name finds no membership named differently. The
309 pilot-missing are the pilot's: it leaves `memberName` null on the `OwningMembership` of a
`Comment` (`Comment Example::Comment1`), on a `VariantMembership` (`Vehicle::engine` → `smallEngine`),
a `FramedConcernMembership` and a `ViewRenderingMembership`, where ours states the member's name as the
clause derives it. The 136 `Membership.source` / 137 `.target` still
ours-missing are the Memberships an expression owns to a name it could not resolve to an element
(`sysml:memberElement "StraightLineDynamicsEquations"`, a literal): with no element to be the end,
none is stated. The `memberName` rows still ours-missing — `ParameterMembership` 4545,
`ReturnParameterMembership` 4724, `EndFeatureMembership` 523, `TransitionFeatureMembership`,
`StateSubactionMembership`, `SubjectMembership` 67 — are the pilot naming an implied parameter or end by the
library feature it implicitly redefines (`result`, `source`, `logical`, `accepter`, `vehicle`): our
effective name follows a declared redefinition or reference, not an implied one, on both ledgers; a
separate family. No other row moved.

**An implied membership states its member's name and an import its ends** (re-recorded when the
writer began stating `memberName` on the memberships it mints without a written member — a connector
end's `EndFeatureMembership`, named `source`/`target` for a binary connector or by the end it redefines,
a conjugated port definition's `OwningMembership` (`~P`), a satisfy subject's `SubjectMembership`
(`subj`) — and `Import::source` and `target`, KerML 8.3.2.4.2, as the import's owning namespace and the
namespace or membership it imports; and when the reflective read stopped naming the plain Membership
an expression owns to its referent, which only an alias specifies, KerML 8.3.2.4.3 — the pilot leaves
it null on all 3089 such rows): 11 scorecard rows moved; 1291410 → 1293814 present-equal, 923659 →
920639 ours-missing, 32925 → 32931 present-different, 70249 → 70251 pilot-missing, 30528 → 31138
indeterminate. `source` is equal on every import (670 `NamespaceImport`, 389 `MembershipImport`, 29 +
75 exposes); `NamespaceImport.target` is equal on 318, indeterminate on 344 — a library namespace the
comparison cannot key — and ours-missing on 8 whose name resolves to nothing; `MembershipImport.target`
110 equal / 3 different / 10 ours-missing / 266 indeterminate and `MembershipExpose.target` 71 / 3 / 1
inherit the imported `OwningMembership[n]`'s positional key, as a membership's `target` inherits its
member's. `EndFeatureMembership.memberName` moved all 523 rows to equal — a binding's ends read `thisThing`/`sameThing`, a
succession's `earlierOccurrence`/`laterOccurrence` on both sides, the ends of `Links::selfLinks` and
`Occurrences::happensBeforeLinks` they redefine, and a declared connector's ends the end of its type they
redefine, under its effective name (below). `SubjectMembership.memberName` moved 65 rows to equal; the
3 different predate this change. `OwningMembership.memberName` moved 125 rows to equal (the conjugated
definitions); the 2 new pilot-missing are conjugated definitions of an unnamed port definition, where
the pilot states no name either way.

**A binding and a succession subset their KerML bases** (re-recorded when the model began giving a
SysML binding connector `Links::selfLinks` and a succession `Occurrences::happensBeforeLinks` as their
implied base, KerML 1.1 §8.3.4.5.2 and §8.4.4.6.2 for a binding, §8.3.4.5.4 and §8.4.4.6.3 for a succession, where both had fallen back to `Base::things`): 4
scorecard rows moved, all to equal; 1291382 → 1291410 present-equal, 32953 → 32925 present-different.
`BindingConnectorAsUsage.isVariable`/`mayTimeVary` (3 rows each) and `SuccessionAsUsage.isVariable`/
`mayTimeVary` (12 each) now read `false` on both sides: SysML v2 §8.3.6.4 derives `mayTimeVary` false
for a usage conforming to `Links::SelfLink` or `Occurrences::HappensLink`, which the model could not
see while the base was missing. The 18 `EndFeatureMembership.memberName` rows those usages' implied
ends still differ on (`source`/`target` here, `thisThing`/`sameThing` and `earlierOccurrence`/
`laterOccurrence` in the pilot) are the end names the ends now redefine; they moved when the writer
began stating a minted end's `memberName` (the implied membership names, above).

**A succession's ends are named** (re-recorded when the writer began stating `memberName` on the ends of a
succession the notation mints — `first`, `then` and transition successions — as `earlierOccurrence` and
`laterOccurrence`, the ends of `Occurrences::happensBeforeLinks` they redefine, and on the ends of a
declared succession by the end of its declared type they redefine, under that end's effective name —
`succession s1 : AB first a then b` with `connection def AB { end a; end b; }` names them `a`/`b`
(`ConnectionTest::P::s1`), `succession redefines d_before_s : MyDry_Before_Ship_Link` whose association
declares `end feature redefines earlierOccurrence` names them `earlierOccurrence`/`laterOccurrence`
(`ChangingFeatureValuesExecution::MyManufacture::d_before_s`); and when a general that declares end
features — `Links::selfLinks`, `Occurrences::happensBeforeLinks`, library features rather than connectors —
began naming the ends that redefine them, so a KerML `binding`'s ends are `thisThing`/`sameThing`
(`Connectors::A::ab`, where they were `source`/`target`); the decoder reads a named end as the
positional end it is, not as an alias or an addressable element): `EndFeatureMembership.memberName`
alone moved, to 523 equal, no row different or ours-missing; it is counted with the implied membership
names above.

**The OpenSysML Libraries pin moves to `Descendants(relationships = true)`** (re-recorded when the vendored
libraries took OpenSysML-Extensions-Library's merge of its #19, which adds the optional `relationships`
parameter to `DocumentQueries::Descendants`; the baselines record the libraries' digest): the pin moves 25
`InvocationExpression.input` and `InvocationExpression.parameter` rows from equal to different
(1293814 → 1293764 present-equal), every one in the `examples` and `manual-examples` roots — the invocations of
`DocumentQueries::Descendants` that pass no `relationships` argument; the training, KerML-example and
specification-example roots read as before. The pilot lists among an invocation's `input` and `parameter` the
parameters of the invoked function that no argument binds (`DocumentQueries::Descendants::relationships` here;
`Time::DurationOf::clock` in the training corpus's `Time Constraints::healthStates`, different before and after
this record), where this repository lists only the argument features the invocation owns. A fix of its own
follows; until it lands, a library parameter gaining a default moves the rows of every caller that omits it.

**The OpenSysML Libraries pin gains `QVTS`, and `examples/qvts` its result views** (re-recorded when the
vendored libraries took the `QVTS` library — 17 → 18 files — and eleven files joined the `examples` root: nine
recorded `QVTSView::QueryResult` views under `examples/qvts/expected/views/` and the QVTS repository's
`observatory.sysml` and `result.sysml`): only the `examples` root moves, 57 → 68 files, and by the new files'
own elements — 622 more matched (109597 → 110219), 6 ours-only, 11 pilot-only, 413 more
`pilotLibraryElements` (library elements in the pilot's exports of the new files, left out as every library element is),
and three more colliding keys of ours (50 → 53). No file is newly refused or failed on either side (38 and
0 as before), no scorecard row is added or removed (11785), and the other roots read as recorded. The new
files' properties fall in the buckets their metaclasses already had — the view usages, `expose` imports and
attribute redefinitions of the result views, and the parts, actions and attributes of `observatory.sysml` —
so the counts of existing rows grow by what the new files add; no existing example imports `QVTS`. The
self-model's `bundledFileCount` literal moves 111 → 112 with the library, changing the digest and no count.

**An invocation lists the parameters no argument binds** (re-recorded when the writer began listing
under `InvocationExpression.parameter` the invoked behavior's parameters that no argument binds and no
owned feature redefines — `Time::DurationOf::clock` for `DurationOf(o)`, a defaulted parameter the call
leaves to its default, a behavior's `out` for `A().y` — by the parameter's own element, after the owned
arguments and the result, the `in` ones under `.input` too, as KerML 8.3.4.8.8 derives an invocation's
parameters from its function's and the pilot lists and orders them; this closes the writer follow-up the
`WhereType(…, exact = false)` record above left open): 2 scorecard rows moved, present-different →
indeterminate — a library parameter has no key on either side, the bucket every reference to a
standard-library element already lands in
([below](#references-into-this-repositorys-libraries-link-by-id)): `InvocationExpression.input`
[337 equal, 183 different, 1 ours-missing, 16 absent-both] → [338, 0, 0, 16, 183 indeterminate] and `.parameter` [353, 184] → [354, 0, 183 indeterminate]. Totals: 1293764 → 1293766 present-equal,
32981 → 32614 present-different, 920639 → 920638 ours-missing, 31138 → 31504 indeterminate; no element count
moved. The row to equal on each is `A().y` (`Simple Tests/Behaviors.kerml`), whose unbound `A::x` and `A::y` are features of the file and so keyed; the 183 are calls of a library function — the 25 `Descendants(…)` calls of `examples` and `docs/manual/examples` the library pin above moved, the `WhereType(…, exact = false)` calls, every `TimeOf`/`DurationOf`. No other row moved.

**The self-model drops its `port-type-mismatch` pass** (re-recorded when `examples/self-model/pipeline.sysml`
lost the `part portTypeMismatch : ConstraintCheck { attribute :>> goType = "PortTypeMismatchPass"; }`
declaration together with the lint it described): the `examples` root lost that declaration's 10 matched
elements — the `PartUsage` with its `FeatureTyping`, implied `Multiplicity` and the `OwningMembership` of that
multiplicity, the `AttributeUsage` with its `Redefinition`, `FeatureValue` and `LiteralString`, and the two
`FeatureMembership`s; 99783 → 99773 matched, 1925327 → 1925112 present-equal, 125740 → 125734
present-different, 321317 → 321288 ours-missing, 77522 → 77514 pilot-missing, 32774 → 32771 indeterminate;
the ours-only and pilot-only counts are unchanged. Each scorecard row of those nine kinds fell by one per
element in the column it already occupied; no row changed column and no other root moved.

### The element form completes the derived properties

The writer now completes, from the metamodel evaluator in its graph-structure mode over the exported
graph and the library, the derived properties the graph does not state (`docs/reference/rdf-mapping.md`
§ Derived properties; the table is `apiJSONCompletedProperties` in `export/api_json_derived.go`), each as
its `derive*` constraint defines it, and names them per element in `sysx:completedProperties`. Measured in
four steps against the baseline above it (1293766 present-equal, 32614 present-different, 920638
ours-missing):

1. `Element::isLibraryElement` (KerML 1.1 Beta 2 §8.3.2.1.2 `deriveElementIsLibraryElement`): 93013 rows
   ours-missing → present-equal, none to present-different; 1386779 / 32614 / 827625. The 432 still
   missing sit on elements whose metaclass the two sides state differently.
2. `Membership::memberElementId` (§8.3.2.4.3 `deriveMembershipMemberElementId`),
   `OwningMembership::ownedMemberElementId`, `ownedMemberName`, `ownedMemberShortName` (§8.3.2.4.8; the
   ids and names redefine `memberElementId`, `memberName`, `memberShortName`, so a stated member name is
   the owned member name): 1476607 / 37735 / 729459. Each id row inherits its metaclass's `memberElement`
   row verbatim — the 5121 new present-different are the positionally keyed members the `memberElement`
   row already counts different (the `target`/`relatedElement` adjudication above); the 88
   `Membership.memberElementId` still missing name a member that resolves to no element.
3. A `Membership`'s `visibility` the graph leaves at its default is completed as `public` (§8.3.2.4.3), an
   `Import`'s as `private` (§8.3.2.4.2): 39407 rows present-equal, 3331 present-different. 3289 of the
   different are `ParameterMembership`s of expression arguments, which the pilot states `private`: the
   notation's `ArgumentMember` (§8.2.5.8.4) carries no visibility indicator and the metamodel's default is
   `public`, so the spec's value stands. 24 `MembershipImport`s and 7 `NamespaceImport`s without an indicator
   the pilot states `public`; the metamodel's `Import::visibility` default is `private`, which stands.
   11 `FeatureMembership`s of a `for` loop's variable the pilot states `protected` (its grammar's own
   choice; the metamodel default stands).
4. The ownership, naming, typing and owned-collection properties (§8.3.2.1.2 `name`, `shortName`,
   `owningMembership`, `owningNamespace`, `ownedElement`, `documentation`, `textualRepresentation`;
   §8.3.2.4.5 `ownedMembership`, `ownedMember`, `ownedImport`, `importedMembership`; §8.3.2.3.2/§8.3.2.3.5
   the annotation ends; §8.3.3.1.10 `isConjugated`, `multiplicity`, the owned specializations, feature
   memberships, features, end features and conjugator; §8.3.3.2.2 `ownedSubclassification`; §8.3.3.3.4
   `owningType`, `owningFeatureMembership`, `endOwningType`, `featureTarget`, `featuringType`, `type` and
   the owned typings, subsettings, redefinitions, type featurings, chainings; the `owningType` of a
   FeatureMembership, Specialization, Conjugation, Disjoining, Differencing, Intersecting and Unioning;
   §8.3.4.6.3 `Step::behavior`; §8.3.4.7.3 `Expression::function`, `result`; §8.3.4.9.2 the flow ends,
   payload feature and type; §8.3.4.11.2 `MultiplicityRange::bound`; SysML 2.1 Beta 2 §8.4 a usage's
   `owningDefinition`, `owningUsage`, `definition`, nested usages and variants, a definition's owned usages
   and variants, each usage kind's `*Definition`, the requirement, case, state, accept/send properties):
   1757296 present-equal, 49342 present-different, 421300 ours-missing, 73331 pilot-missing, 50584
   indeterminate. `owningType` 40891, `owningNamespace` 19350, `name` 13378, `owningUsage` 5089,
   `owningDefinition` 4324, `bound` 1215, `endOwningType` 482 and the `*Definition` properties moved to
   present-equal without a present-different row; `isConjugated` 34849 / 7, `featuringType` 12641 / 20
   (8652 indeterminate: a value naming a library type the pilot keys differently), `featureTarget`
   32111 / 131 (the 131 are a `FeatureChainExpression`'s chain, where the pilot targets the referenced
   usage and we the chain's last link), `owningFeatureMembership` 19617 / 441 (ours `ParameterMembership`
   where the pilot's is a `ReturnParameterMembership` — the owning membership's own metaclass row). The
   collection rows inherit the `ownedRelationship`/`ownedMembership` differences recorded above —
   `ownedElement` 17874 / 3665, `ownedMember` 12438 / 1951, `nestedUsage` 2113 / 519, `ownedUsage`
   1122 / 235 and the narrower nested/owned kinds in proportion: the pilot lists an implied member
   (a `Multiplicity`, a result parameter) the graph does not state. `definition` and the typed
   `*Definition` rows are indeterminate where the type is a library element (2640 / 1584 / 447 / 411).

5. The inherited-member family — `Type::inheritedMembership`, `feature`, `featureMembership`, `inheritedFeature`,
   `directedFeature`, `input`, `output` (§8.3.3.1.10), a type's `Namespace::membership`/`member` (§8.3.2.4.5),
   `Usage::usage`/`directedUsage` and `Definition::usage`/`directedUsage` (SysML 2.1 Beta 2 §8.3.6.4/§8.3.6.2) —
   is completed from the semantic model's inheritance table rather than from the graph alone: a general type the
   graph does not describe (an explicit or implied library base, `Parts::Part` for a part definition,
   `Parts::parts` for a part usage) contributes its `nonPrivateMemberships` (public, then protected, then its own
   inherited ones; a private membership is not inherited, §8.3.3.1.10 `inheritableMemberships`), anonymous
   members (documentation, invariants, unnamed features) included, with `removeRedefinedFeatures` applied
   across graph and library features by one key. Measured against step 4: 1806828 present-equal (+49538),
   130800 present-different (+81456), 309622 ours-missing (−111682), 74321 pilot-missing (+990), 31238
   indeterminate (−19346). Per property (present-equal / present-different / ours-missing, summed over
   metaclasses): `member` 1602 / 19721 / 15964, `membership` 1650 / 19719 / 15964, `feature` 561 / 10916 /
   21328, `featureMembership` 2978 / 10837 / 21328, `inheritedMembership` 155 / 8793 / 26337,
   `inheritedFeature` 560 / 5870 / 26338, `directedFeature` 5157 / 1521 / 5683, `input` 3007 / 629 / 1256,
   `output` 5486 / 785 / 5306, `usage` 4988 / 2019 / 3384, `directedUsage` 1001 / 705 / 580; no row outside
   the family moved by more than 44 (`function`), and none grew in ours-missing. An unnamed library member has
   no normative id, so the writer mints one (`identity.AnonymousMemberID`: uuid5 under the owner's id of the
   member's metaclass and ordinal among the owner's anonymous members of that metaclass); the referee joins it
   to the bridge's positional key through the standard library's declaration order (`anonymousLibraryKeys`),
   which is what turned 19346 indeterminate rows into equal ones. The Turtle form changes additively for
   this: so that every id the element form leaves unheld is one the graph names, the encoder states the
   library members a type inherits — named ones by metaclass, id and qualified name under their owning
   membership, unnamed ones by `sysx:libraryPath`, the bridge's positional path `Owner/Metaclass[i]`
   (`identity.AnonymousMemberOf`, one derivation for the writer, the reader, the decoder and the referee)
   — and the compact form's `libraryReferences` table carries that path as `libraryPath`; no existing
   statement changes. The reader of the element form restates the stubs from the ids the completed lists
   reference (and, in the compact form, from every `libraryReferences` entry, typed as the entry states).
   Fallout: an inherited member's stub states the metaclass the semantic model classifies it by (a KerML
   `feature` as `Feature`), while the pre-existing stub of a member the model text references directly
   kept its declaration's (`AttributeUsage` for the same feature) until the KerML `feature` metaclass
   correction below wrote both as `Feature`. Re-recorded once more on this writer (the `ReferenceUsage`
   correction: a reference usage has no kind base beyond `Base::things`, so its lists no longer carry
   `Base::DataValue`'s members): present-equal +775, present-different −1642, indeterminate +867,
   ours-missing unchanged — `ReferenceUsage.featureMembership` 507 rows different → equal;
   `ReferenceUsage.feature`/`inheritedFeature` 506 rows different → 83 equal and 424 indeterminate, lists that
   now agree at every keyed position and reference a library member neither key table addresses; `Feature`
   27 rows different → equal in each of the three; `Usage`, `OccurrenceUsage` and `PartUsage` by one to
   fourteen rows. The present-different rows were classified
   on the training root by the exact difference of the two lists, and fall into four causes:
   - Elements the structure-mode evaluator gives no implied base: expressions, their anonymous result
     features (the `Feature` rows of the gap table below) and multiplicity ranges. The semantic model
     derives their bases (`Performances::evaluations`, `Performances::Evaluation::result`, `Base::naturals`,
     KerML §8.3.4.7, §8.3.4.11) from the AST node, which a graph element does not have, and
     `ImpliedBaseFQNsForMetaclass` answers usage and definition metaclasses only. These rows are also the
     bulk of what remains ours-missing.
   - Implied relationships the graph does not state and the metaclass alone does not determine: a nested
     usage's implied subsettings (SysML §8.3.6.4 — a part usage owned by a part definition subsets
     `Items::Item::subparts`, `subitems` and `Occurrences::Occurrence::suboccurrences`, whose members the
     pilot inherits and we do not), and the positional redefinition of an unnamed parameter by its
     definition's parameter (SysML §8.3.6.4 `Usage` parameters; the pilot's `in item;` of `action shoot :
     Shoot` redefines `Shoot::image` and takes its name, so `Shoot::image` leaves `usage`, `input` and
     `feature`; ours keeps it). The semantic model computes both for AST nodes (`ImplicitSubsettings`,
     `ImpliedBaseFQNs`); structure mode would need rules keyed on metaclass, owner and position.
   - Two side-table gaps, recorded rather than approximated: a library feature's owned `MultiplicityRange` was
     not a member symbol of the feature (`Parts::parts/MultiplicityRange[0]` and its `OwningMembership` were
     absent from every usage's `member`/`membership`/`inheritedMembership`, one per implied usage base) — closed
     since the semantic model states a usage's written range as an owned `MultiplicityRange` member (see the
     re-record below) — and a plain `comment` in a library type's body is not a scope member
     (`Occurrences::Occurrence/Comment[0]` is absent from every occurrence-derived type's lists). On a part
     usage these two accounted for the whole difference (99 of the pilot's 105 inherited memberships).
   - Order: 14 `featureMembership` lists hold the same memberships in a different order. §8.3.3.1.10
     `supertypes()` orders `ownedSpecialization.general` as declared and gives an implied Specialization no
     place among the declared ones; the pilot lists the implied bases' memberships first, we list the
     declared generals' first. Both are conformant; ours stands. The bridge cannot key a library type's
     anonymous connectors (`?` on the pilot's side), which leaves those items indeterminate, not different;
     and one inherited membership (`Occurrences::Occurrence::suboccurrences::localClock`, a redefinition
     nested in a library feature's body) resolves to the redefined feature's id and so appears twice.

   Re-recorded on the writer merged with `develop`, where the semantic model now states a usage's multiplicity
   as an owned member: its written range as an unnamed `MultiplicityRange` and its implicit `[1..1]` as an
   unnamed `Multiplicity` (SysML §7.6.3), both implied symbols with no declaration of their own. Two
   movements, adjudicated separately. (1) The implied-default `Multiplicity` the writer now emits per model
   usage (3047 matched elements) gets from the pilot the inherited family and `type` from `Base::naturals`
   (KerML §8.3.3.3.4), while the semantic model computes no implied base for a multiplicity — the seven
   `Multiplicity` rows of the gap table, recorded rather than approximated. (2) A library usage's range is now a
   member of the usage, so `Parts::parts/MultiplicityRange[0]` enters the inherited lists of every part usage,
   closing the first side-table gap above; but an implied member is not among the scope's declared anonymous
   members, which is where the identity derivation looked, so its id could not be minted and the writer withheld
   the whole family from every usage with an implied usage base — a regression the first merged record carried
   as 39768 ours-missing (`PartUsage` 1689 per property, `ReferenceUsage` 1018, `PortUsage` 473,
   `ActionUsage` 471, …; `internal/translate/export` and the service's `convert_library_references` case
   fail on it). `identity.AnonymousMemberOf` and the shared index now derive every unnamed member — declared
   or implied — from the owner's `ownedMember` order (ordinal and positional path alike; declared members keep
   their ids), which restores the lists: 128450 present-different (+39330), 322654 ours-missing (−39768),
   32682 indeterminate (+438), 12 `Feature.feature`/`featureMembership` rows absent-both → pilot-missing;
   present-equal unchanged, no row grew in ours-missing, element counts unchanged. The lists that return are
   different, not equal, for the reasons already itemised (causes 1–2 and the `comment` gap); the
   `MultiplicityRange` stub and its `OwningMembership` join the Turtle stubs and the `libraryReferences`
   table (`Parts::parts/MultiplicityRange[0]`), additively.

   The present-different movement against `develop`'s record (+85166, every row in the family) by
   property, with the verdict of the training-root classification above: `member` +19584 and
   `membership` +19581 — pilot-right where the pilot's list carries a nested usage's implied-subsetting
   members, a positional parameter redefinition or a library `comment` member (causes 2 and 3, recorded
   gaps), ours-right where only the order differs (implied bases first on the pilot's side, declared generals
   first on ours; §8.3.3.1.10 fixes neither); `feature` +12278, `featureMembership` +12221,
   `inheritedMembership` +8655 and `inheritedFeature` +7247 — the same two verdicts plus the pilot-right
   expression, result-feature and multiplicity rows whose implied bases structure mode does not reach (cause
   1, a side-table gap); `usage` +2019, `directedUsage` +705, `directedFeature` +1521, `input` +448 and
   `output` +785 — projections of the same lists, so they inherit the verdict of their `feature` row;
   identity noise is confined to the one `localClock` duplicate. Nothing in the movement is a list ours
   states and the spec forbids; each pilot-right row is an itemised gap, not an approximation.

   Re-recorded with a nested usage's implied subsetting derived in structure mode (SysML 2.1 Beta 2 §8.3.6.4,
   the `check*Specialization` constraints: `checkPartUsageSubpartSpecialization` — "A composite PartUsage
   whose owningType is a ItemDefinition or ItemUsage must directly or indirectly specialize the PartUsage
   Items::Item::subparts" — and its siblings for items, occurrences, actions, states, constraints,
   requirements, cases, ports and views). The semantic model's declaration-keyed rule chains (`nested.go`)
   are now also answered for a graph element from what the graph states — its metaclass, its owning type's
   metaclass, `isComposite` and `portionKind` (`ImpliedSubsettingFQNForMetaclass`; the perform, exhibit and
   include forms are metaclasses of their own there, and the owning membership's metaclass and `kind` tell a
   requirement's `assume`/`require` constraint, a state's `entry`/`exit` action and a variant apart), with the KerML step fallback consulted when the owning
   type is a library symbol — and the feature named joins the element's general types, so its
   `nonPrivateMemberships` are inherited like an implied kind base's. Movement against the record above:
   present-equal +353, present-different +643, ours-missing −1001, indeterminate +5, elements unchanged, no
   row grew in ours-missing. By metaclass: `PerformActionUsage` `feature`/`featureMembership` 86,
   `inheritedMembership` 110, `inheritedFeature` 112, `member`/`membership` 83 rows ours-missing →
   present-different and `usage` 39 → equal, 44 → different; `AssertConstraintUsage` 52 inherited rows and 39
   `directedFeature`/`output` rows → different, `usage` 39 → equal; `ExhibitStateUsage` 23 inherited and 5
   `member`/`feature` rows → different, `usage` 14 → equal; `SatisfyRequirementUsage` 16 inherited and 16
   `output` rows → different; `IncludeUseCaseUsage` one row per property → different; `StateUsage.usage` 216,
   `ActionUsage.usage` 35, `CalculationUsage.usage` 6 and `UseCaseUsage.usage` 2 different → equal;
   `FlowUsage.usage` 2 different → indeterminate. Verdicts: the ours-missing → present rows are the nested
   forms whose metaclass has no kind base in `ImpliedBaseFQNsForMetaclass` (a `perform action` is an
   `ActionUsage` by `Actions::actions`, SysML §8.3.16.3), so until now nothing was inherited and the family
   withheld; the nesting feature (`Parts::Part::performedActions`, `exhibitedStates`,
   `Requirements::RequirementCheck::assumptions`/`constraints`, …) now carries most of the pilot's list, and
   the rows are different where the pilot's also carries the kind base's own members — the kind base of
   these metaclasses is the recorded gap (cause 1's metaclass-keyed bases), not an approximation. The `usage`
   rows → equal are lists the nesting feature completes exactly. The `PartUsage`, `ItemUsage` and
   `OccurrenceUsage` rows stay present-different with a smaller difference: a part usage's lists now carry
   `Items::Item::subparts/MultiplicityRange[0]`, its documentation and `suboccurrences`' members (the
   pilot's `eng` of the training `Part Definition Example` lists 113 inherited memberships, ours 105, from
   100), and the pilot's also carry the `MultiplicityRange` of each intermediate feature of the subsetting
   chain (`Items::Item::subitems/OwningMembership[1]`, `Objects::Object::subobjects/OwningMembership[1]`),
   which the semantic model inherits through a subsetting only for the directly subsetted feature — a
   side-table gap recorded here. The Turtle and compact forms change additively (the new stubs and
   `libraryReferences` rows; two conversion goldens cross 200 KiB into digest form); the unkeyed
   references rise by 774, the pilot keying a nesting feature's `OwningMembership`s positionally while the
   compact form spells a membership stub without a `libraryPath`.

   Re-recorded with the expression implied bases derived (KerML 1.1 §8.4.4.7, §8.4.4.8: an `Expression`
   specializes `Performances::evaluations`, a `LiteralInteger` `literalIntegerEvaluations`, a `NullExpression`
   `nullEvaluations`, a `ConstructorExpression` `constructorEvaluations`, …; the pilot reads `*` as an integer
   literal). One side table in `semantics/implicit.go` (`impliedExpressionBases`) names the evaluations
   feature per expression metaclass, read for a symbol and for a graph element known by metaclass alone, and a
   feature declaring no typing takes its types from what it implicitly specializes (`metamodel/structure_implied_types.go`):
   the function an operator, chain, select, collect or trigger invokes or a stated callee resolves to,
   else the implied base's type. Movement against the record this branch stacks on (develop's with the NPR7123 library and its example):
   present-equal +37158 (2138604 → 2175762), present-different +36238 (149181 → 185419),
   ours-missing −75607 (307485 → 231878), indeterminate +2211 (39130 → 41341), elements unchanged, 128 rows
   moved, no row grew in ours-missing, no new row. `type`, `function` and `behavior` ours-missing → equal for
   `FeatureReferenceExpression` (2453; the one present-different is a `while` condition the pilot types by
   `Performances::BooleanEvaluation`, `StructuredControlTest`), `LiteralInteger` (2051), `LiteralString` (1426),
   `FeatureChainExpression` (547), `LiteralBoolean` (431), `LiteralRational` (342), `LiteralInfinity` (320),
   `OperatorExpression` (1429, 1419 on `type` — the 10 present-different, 20 on `type`, are boolean positions where the pilot
   types the expression by `Performances::BooleanEvaluation` beside the operator's function; 6 indeterminate),
   `ConstructorExpression` (64), `IndexExpression` (47: the `#` form invokes `BaseFunctions::'#'` as the bracket
   form does `'['`, on the symbol-backed and the graph-backed reader alike), `Expression` (35; one KerML body
   the pilot types by `BooleanEvaluation`, 5 left ours-missing), `NullExpression` (15), `MetadataAccessExpression`,
   `TriggerInvocationExpression` (6 each), `SelectExpression` (3), `CollectExpression` (1); `InvocationExpression`
   261 equal (257 on `type`), 5 different (9 on `type`), 291 indeterminate — the callee is a Function of the model the
   referee keys differently on the two sides — and none left ours-missing. Two `Feature.type`
   rows move ours-missing → equal (10419 → 10417). The inherited families (`inheritedMembership`,
   `inheritedFeature`, and for a literal `member`, `membership`, `feature`, `featureMembership`) move
   ours-missing → present-different for every expression metaclass (`FeatureReferenceExpression` 2454,
   `LiteralInteger` 2051, `OperatorExpression` 1445, `LiteralString` 1426, `InvocationExpression` 557,
   `FeatureChainExpression` 547, `LiteralBoolean` 431, `LiteralRational` 342, `LiteralInfinity` 320,
   `ConstructorExpression` 64, `IndexExpression` 47, `NullExpression` 15, the rest under 10; where the invoked
   function is one the referee keys differently on the two sides, part of the `inheritedFeature`,
   `featureMembership` and `feature` rows is indeterminate instead — `FeatureChainExpression` 533/533/437,
   `OperatorExpression` 26/25/54, `InvocationExpression` 1 each — which with the 291 `InvocationExpression`
   `type`/`behavior` and the 6 `OperatorExpression` boolean positions is the indeterminate +2211): the pilot's lists
   also carry the documentation memberships and the `self` feature of the typing function, and ours carry
   the typing behavior's own `result` (`Performances::LiteralIntegerEvaluation::result`, `BooleanEvaluation::result`, …),
   which redefines `Evaluation::result` (§8.4.4.7.1) and masks it now that the implied-generalization audit lets a direct
   implied base feature's behavior stand in for it (KerML 1.1 §8.4.4.6); `Evaluation::result` itself appears only where
   no behavior of its own redefines it. For an expression owning a result parameter `output` and `directedFeature` do not move (develop's record
   already carries the inherited `result` beside the own one in both lists); for a literal, which owns no result
   parameter, the two rows move ours-missing → equal (`LiteralInteger` 2051, `LiteralString` 1426, `LiteralBoolean`
   431, `LiteralRational` 342, `LiteralInfinity` 320, `NullExpression` 15, `MetadataAccessExpression` 6), the
   inherited `result` alone on both sides. The unkeyed references rise by 29751, the library membership stubs
   these families name; the Turtle changes additively (the stubs; two conversion goldens cross 200 KiB into
   digest form).

6. A general type the model states that lives in the library (`attribute a : ScalarValues::Integer`,
   `part g : Parts::Part`) contributes its members to the same family as an implied base does: the evaluator
   resolves the library reference the graph carries through `LibrarySymbolResolver`, which the graph
   structure implements over the library catalog, where before only the symbol structure was asked and
   every such feature was withheld the whole family. `Type::endFeature` (§8.3.3.1.10
   `deriveTypeEndFeature`) joins the table: the owned ends, then the inherited ones an owned end does not
   redefine — by an explicit redefinition or by position (§8.3.3.3.4 `checkFeatureEndRedefinition`), the
   redefinitions of every general applied before any general's ends are inherited, so an end redefined
   along one general is not inherited along another. Two classifications are corrected with it, each
   decided by the clause and each also what the pilot exports: a type's multiplicity is owned through an
   `OwningMembership`, not a `FeatureMembership` (§8.3.3.1.10 `Type::multiplicity`), so an inherited
   `MultiplicityRange` stays in `inheritedMembership`, `membership` and `member` and leaves `feature`,
   `featureMembership` and `inheritedFeature`; an enumerated value is held by a `VariantMembership`
   (SysML 2.1 Beta 2 §8.3.6.5), which is no `FeatureMembership` either. Measured against step 5 as
   re-recorded above (718 of 935 fragments move): 2123042 present-equal (+29182), 143317 present-different
   (−4281), 269059 ours-missing (−32406), 84409 pilot-missing (+64), 43325 indeterminate (+7505); no
   element match moves, and no row of any file loses a present-equal comparison. Per property (change in
   present-equal / present-different / ours-missing / indeterminate, summed over metaclasses):
   `featureMembership` +10979 / −6226 / −4923 / +170, `feature` +7832 / −6210 / −4923 / +3301,
   `inheritedFeature` +7831 / −6253 / −4907 / +3329, `usage` +1813 / −71 / −2115 / +373, `endFeature`
   +355 / +15 / −410 / +40, `inheritedMembership` +84 / +4811 / −4912 / +17, `membership` +84 / +4768 /
   −4869 / +17, `member` +28 / +4770 / −4869 / +71, `directedFeature` +43 / +44 / −148 / +61,
   `directedUsage` +27 / +44 / −132 / +61, `output` +63 / +3 / −127 / +61, `input` +35 / +21 / −60 / +4,
   `subjectParameter` +8 / +3 / −11 / 0; no property outside these moves. Adjudication:
   - The feature lists move from different to equal because the multiplicity ranges and enumerated values
     left them; the unkeyed references fall by 10233 with them, an inherited library `MultiplicityRange`
     being a member neither key table addresses.
   - `inheritedMembership`, `membership` and `member` move from ours-missing to present-different rather
     than to equal: these are the features with a stated library general, and their membership lists
     differ from the pilot's by the causes already itemised under step 5 (the order of members inherited
     through several generals, the `MultiplicityRange` of an intermediate feature of a subsetting chain),
     not by a cause this step adds.
   - The new indeterminate rows are lists that agree at every keyed position and reference an unnamed
     library member neither key table addresses, the family step 5 describes.
   - The 64 new pilot-missing rows are all `usage` (`Feature.usage` 63, `Succession.usage` 1) in the KerML
     roots: the element is one this writer states as a SysML usage where the pilot states a KerML
     `Feature` (a `typeMismatch` pair, counted under the pilot's metaclass and unchanged in number), so
     the pilot has no `usage` to state; the row follows from the existing metaclass difference.
   - `endFeature` present-different (15, all `FlowUsage`: a `message` with no ends inherits
     `Flows::flows::source`/`target` where the pilot states those of `Flows::messages`) is an implied-base
     difference this step does not change.
   - The residue of `directedFeature`, `input` and `output`, by class (rows over the five roots, the
     three properties counted separately):
     - fixed here, the clause and the pilot agreeing: a subject is an `in` parameter (KerML §8.3.4.6.4
       `parameterDirection`) that redefines the subject of every general of its owner, an implied base
       feature included (SysML §7.17.2), so `Requirements::RequirementCheck::subj` and its kin are
       inputs until a stated subject redefines them; an objective redefines the objective of the case
       its owner specializes and inherits from it (SysML §8.3.21.9
       `checkRequirementUsageObjectiveRedefinition`); an accept's payload parameter was `in`, where the
       export stated `out` (SysML.xtext `PayloadParameterMember`, `validateAcceptActionUsageParameters`);
       it has since become `inout`, the clause over the pilot (SysML §8.4.13.6).
       `directedFeature` present-different 1093 → 768, `input` ours-missing 1439 → 1102, `output`
       pilot-missing 146 → 97.
     - ours-missing, every row assigned to one cause from the omission the writer records for it
       (`endFeature` 113, `directedFeature` 5268, `input` 579, `output` 5014; none unassigned):

       | Cause | `endFeature` | `directedFeature` | `input` | `output` |
       |---|---:|---:|---:|---:|
       | an expression element or a parameter of one: no implied base in the element form, a separate change | 21 | 4959 | 306 | 4872 |
       | withheld: a general or a redefined feature is not resolved in the graph of a file converted alone | 23 | 96 | 84 | 84 |
       | withheld: an element the graph does not represent | 0 | 8 | 8 | 0 |
       | a KerML classifier or feature exported under a SysML usage metaclass, which has no such property (the existing metaclass difference) | 65 | 43 | 37 | 31 |
       | evaluated empty where the pilot states a value | 4 | 162 | 144 | 27 |

       The last cause is a value difference, not a withheld one, and is not adjudicated per metaclass:
       `AssignmentActionUsage` (113 `directedFeature`, 113 `input`), `AssertConstraintUsage` (21, 0,
       21 `output`), `ForLoopActionUsage` and `WhileLoopActionUsage` (8 each, inputs),
       `AttributeUsage` (6, 6, 2), `FlowDefinition` (2, 2), `FlowEnd` (2, 1, 1), and one to two rows
       each on `CalculationUsage`, `ConstraintUsage`, `ForkNode`, `Function` and `ReferenceUsage`;
       `endFeature` one each on a `Connector`, an `InterfaceUsage`, a `ReferenceUsage` and a
       `TransitionUsage`.
     - a `FlowFeature` has the direction of the feature it redefines, read from its `FlowEnd`
       (KerML.xtext `FlowFeature`), so a flow end states its `input` or `output`; a performed feature
       chain inherits the parameters of the last feature it names (KerML §8.3.3.3.4 `featureTarget`).
     - the clause over the pilot: a `ConjugatedPortDefinition` and a port typed by one take the
       original definition's features with the directions reversed (KerML §8.3.3.1.10 `supertypes` of
       a conjugated type); the pilot states `[]` (`directedFeature` 96, `input` 67, `output` 52
       pilot-missing: the conjugated definitions, the ports typed by one, and the connector and flow
       ends that subset such a port). A feature the conjugated port itself declares keeps the
       direction it states.
     - not adjudicated: a `TransitionUsage` keeps the inherited `StateTransitionAction::payload` beside
       its own payload parameter (64 rows per property, 55 `output` pilot-missing). The OCL of
       `checkFeatureParameterRedefinition` (KerML §8.4.4.7) reads the direct general's owned
       parameters, which the implied `stateTransitions` feature has none of; its prose and the pilot
       read the inherited ones.
     - the same elements under another name: the unnamed parameters of a send, an accept and a
       transition are referenced by position here and by the name they take from the feature they
       redefine in the pilot (`SendActionUsage` 20–29, `AcceptActionUsage` 20–45 rows); a flow's ends
       (`FlowUsage` 56, `FlowEnd`) are the flow-end difference above.
   - Re-measured on the tree this step is merged into (660 of 935 fragments differ from the record
     without it, 10938 rows): 2141037 present-equal (+34161), 145631 present-different (−2742), 260894
     ours-missing (−40929), 85030 pilot-missing (+168), 45530 indeterminate (+9510); no element match
     moves. Sixteen properties move and no other: the six of the inherited family, `usage`,
     `directedFeature`, `directedUsage`, `input`, `output`, `endFeature`, `direction`, and
     `subjectParameter`, `actorParameter` and `stakeholderParameter` (`actorParameter` 4 and
     `stakeholderParameter` 1, each ours-missing → present-equal). The per-property figures above are the earlier
     measurement and were not re-derived row by row on this tree.

7. `Namespace::importedMembership`, and with it the `membership` and `member` of a namespace that imports
   (KerML §8.3.2.4.5, §8.3.2.4.2 `Import::importedMemberships`, §8.3.2.4.4 `Package::includeAsMember`,
   §8.3.3.1.10 for the public and protected imports a type inherits), derived over the graph alone and
   written with the inherited members. Measured against step 6 over the 357 rows of each property that
   moved: `importedMembership` 601 ours-missing rows are stated (436 present-equal, 153 present-different,
   12 indeterminate), 2 rows the pilot leaves absent are stated (pilot-missing); `membership` and `member`
   each state 605 ours-missing rows (14 present-equal, 591 present-different, the lists that already
   differed in their inherited part under step 5). The 153 `importedMembership` lists that differ:
     - 75: `import ISQ::*` (directly or through a public re-export). `ISQ` publicly imports its
       subpackages, several of which declare the same name (`volumeFlowRate` an alias in `ISQAcoustics` and
       a feature of `ISQMechanics`; the `MagneticDipoleMoment…` definitions of `ISQAtomicNuclear` and
       `ISQElectromagnetism`): 22 memberships (23 on one row) the pilot keeps and this record hides, both of
       each pair, as §7.2.5.4 and `Namespace::importedMemberships` require of memberships that are not
       distinguishable. Seven of these rows also name an element neither key table addresses.
     - 63: the pilot's list is a superset for the same reason in the model's own namespaces (an imported
       name the importer also owns or inherits, or two imports bringing one name, as the `ProjectDiscovery`
       that `OpenSysMLPipeline` and `OpenSysMLSurfaces` of `examples/self-model` both declare, 6 rows), or
       because the import or expose is filtered and the pilot's `importedMembership` is the unfiltered
       list (§8.3.2.4.4,
       SysML §8.3.26). Thirteen also name an unaddressed element.
     - 4: this record's list is the superset. A namespace import of a type (`import RiskLevelEnum::*`)
       brings the type's inherited memberships, `Type::visibleMemberships` (§8.3.3.1.10) including them
       (3 rows); a membership import of a feature named through an imported type
       (`import Occurrence::spaceTimeCoincidentOccurrences`) is stated here and absent in the pilot (1 row).
     - 11: recursive imports and exposes over large models, decided by `Namespace::visibleMemberships`
       ("If isRecursive = true, also recursively include all visible Memberships of any public owned
       Namespaces", §8.3.2.4.5) and `Type::visibleMemberships` ("The visible Memberships of a Type include
       inheritedMemberships", §8.3.3.1.10). Both sides walk that recursion, into features and expressions
       alike; no entry this record alone names comes from the import derivation. Each is a Membership of a
       nested namespace whose own lists already differ: in the six packages and one view of
       `SimpleVehicleModel` that import or expose `VehicleConfiguration_b` recursively, the memberships
       under the unnamed parameters of a `send`/`accept` action (keyed by position here and by the
       effective name `payload`, `sender`, `receiver` in the pilot, whose `via a.b` operand is a
       `FeatureChainExpression`), under a connector end's `[1]` (the pilot owns the range through the
       `OwnedCrossMultiplicity` feature of the pinned grammar, this implementation directly) and under a
       sequence expression `(a, b, c)` (nested binary `,` operators in the pilot and the pinned grammar,
       one n-ary operator here); in three `OOSEM Views` views the documentation membership a redefining
       part inherits from the library feature it redefines (the inherited part, step 5); in
       `relationshipMatrix` the model's package, the third owned membership of a root namespace whose two
       imports are written as owned members (see below). In the three owned-structure cases the pilot's
       tree is the one the pinned grammar gives; they are differences of `ownedRelationship`, not of
       imports, and are not changed here. The pilot's own surplus on these rows is the collision and
       filter superset of the 57.
   An import of an alias no longer differs (6 rows, and the `MembershipImport` rows with them; 4 more were
   indeterminate): "The importedMembership of a MembershipImport is the single case in which the Element
   required from the resolution [QualifiedName] is the actual Membership identified by the QualifedName,
   not the memberElement of that Membership" (§8.2.3.4.2), and "the imported membership may be for an
   alias of the imported member" (§7.2.5.4). The pilot's alias Membership is right; this record stated
   the owning membership of the alias's target for a library alias (`ISQBase`'s `TemperatureValue`
   through `ISQThermodynamics`, `ISQSpaceTime`, `ShapeItems`) and now states the alias Membership.
   The 22 rows still ours-missing: 7 root namespaces (a root-level import is written as an owned member of
   the wrapper Namespace, not as its `ownedImport`, so nothing is derived for it), 6 namespaces importing
   from a file the single-file graph does not carry, 6 one of whose imports names nothing the model
   declares in the specification's fragments, 2 where every imported membership is hidden by a collision (so the list
   is empty, which the form spells by omission) and 1 KerML class whose whole family is withheld.

Not completed, and why: the `importedMembership` of a root namespace, of a namespace one of whose imports
reaches outside the graph or applies a filter condition the evaluator does not read over the graph;
the family of a type one of whose generals the single-file graph does not resolve; and the
causes itemised under step 5. `Behavior::step` (0 equal / 257 different),
`Step::parameter` and `Behavior::parameter` (21 / 530), `InstantiationExpression::instantiatedType`
(143 / 464), `Usage::nestedTransition`, `Definition::ownedTransition`,
`Definition::ownedRequirement` were measured and withdrawn: the pilot's lists differ from the evaluator's in
content or order and the difference is not yet adjudicated. `objectiveRequirement` is stated for a case
that declares an objective or inherits one through a stated specialization (SysML 8.3.22.2, 8.3.22.3); a
case whose only route to an objective is the implied library specialization stays unanswered, since the
export reads implied-free. The pilot states the library's objective for such a case, 102 ours-missing
values (`examples` 13, `pilot-examples` 36, `manual-examples` 16, `spec-examples` 13, `testdata` 9,
`training` 7, `pilot-validation` 8): for `use case def 'Add Fuel'` in
`examples/general-views-demo/use-cases.sysml`, which declares a subject and an actor only, it states
`UseCases::UseCase::obj`. A subject or objective masks the same role of every case its owner specializes
whether or not it names one in a clause (SysML 8.3.21.9), so
`case def C :> A, B { objective oc redefines A::oa; }` states `oc` and does not inherit `B::ob`; in
`examples/runtime-showcase/delta-v-budget.sysml` the objective's `subject :>> rocket` no longer inherits
`Cases::Case::obj::subj`, and its `directedFeature`, `directedUsage`, `input` and `usage` equal the pilot's.
`Relationship::relatedElement`, `source` and
`target` of a non-membership relationship were withdrawn because an import's library-membership end is
derivable only on the first write, not after a read. `Expression::isModelLevelEvaluable`,
`Import::importedElement`, `MetadataFeature::metaclass`, `EventOccurrenceUsage::eventOccurrence`,
`AssertConstraintUsage::assertedConstraint`,
`ActionDefinition::action`, `AssignmentActionUsage::referent`/`valueExpression`, `ViewUsage::exposedElement`,
`SatisfyRequirementUsage::satisfyingFeature`, `VerificationCaseUsage::verifiedRequirement`,
`Package::filterCondition`, the loop, `if` and analysis-result properties have no evaluator rule yet
(`docs/project/constraint-manifest.json` lists them as not implemented).

### Where the two sides state different values

The largest **present-different** rows, with the reading the examples support:

<!-- doc-counts:begin apijson-present-different -->
| metaclass | property |
|---|---|
| `Feature` | `ownedRelationship` |
| `AttributeUsage` | `ownedRelationship` |
| `PartUsage` | `ownedRelationship` |
| `PartUsage` | `ownedMember` |
| `AttributeUsage` | `ownedMembership` |
| `PartUsage` | `ownedMembership` |
| `Feature` | `ownedMembership` |
| `FeatureMembership` | `memberElement` |
| `FeatureMembership` | `ownedMemberElement` |
| `FeatureMembership` | `ownedRelatedElement` |
<!-- doc-counts:end apijson-present-different -->

### Where the pilot states nothing and we do

<!-- doc-counts:begin apijson-pilot-missing -->
| metaclass | property | clause |
|---|---|---|
| `TypeFeaturing` | `ownedRelatedElement` | the feature held for a nested feature's featuring type, which the two sides place differently (open, see Results) |
| `Feature` | `owningType` | `Feature::owningType = owningFeatureMembership.owningType` (KerML 8.3.3.3.4), on the features held for an implied relationship |
| `Feature` | `owningNamespace` | `Element::owningNamespace = owningMembership.membershipOwningNamespace` (KerML 8.3.2.1), on the same features |
| `AttributeUsage` | `value` | none: written outside the metamodel's spelling |
| `ReferenceUsage` | `value` | none: written outside the metamodel's spelling |
<!-- doc-counts:end apijson-pilot-missing -->

No `owner` row is among them: a relationship its related element owns directly has no `owningRelationship`, so `Element::owner = owningRelationship.owningRelatedElement` (KerML 8.3.2.1, `deriveElementOwner`) leaves it null on both sides, and `owningRelatedElement` names that element. The remaining pilot-missing rows are properties this repository writes outside the metamodel's spelling (`value` on usages) or states for unnamed elements the metamodel leaves null (`qualifiedName`).

### Where a member is named by a library feature

A member that takes its name from a naming feature is keyed by that name on both sides: KerML
`Feature::effectiveName` is the effective name of `namingFeature()` when nothing is declared
(8.3.3.3.4 Feature, `body: if declaredShortName <> null or declaredName <> null then declaredName
else … namingFeature.effectiveName()`), and the default `namingFeature()` is
`ownedRedefinition->at(1).redefinedFeature`; SysML redefines it for a variant (8.3.6.4 Usage,
`ownedReferenceSubsetting.referencedFeature`), a transition payload (8.3.6.3 ReferenceUsage), a
performed action (8.3.17.14 PerformActionUsage, `performedAction`), a requirement constraint
(8.3.20.4 ConstraintUsage) and a view rendering (8.3.26.6 RenderingUsage). The pilot derives the
same name when it resolves the naming feature, which is why the bridge reads this repository's
own libraries beside the standard one: `attribute redefines title = "…";` in a `Section` names
`DocumentQueries::Section::title` on both sides and is keyed `…::coverage::title` on both.

Reading those libraries moved 2983 elements from unmatched to matched and lost none:
`docs/manual/examples` from 6663 to 7020 (87 members — 84 `AttributeUsage` and 3 `ReferenceUsage`,
each an `attribute redefines caption|title|text|term|description|kind|direction|style|groupBy = …`
or `ref redefines source|target = …` of a `DocumentQueries` feature — with the 270 elements they
own) and `examples` from 23379 to 26005: 914 such members and owned elements of `DocumentQueries`
and `AnalysisRecords` features, with the two `render` members of `OpenSysMLRenderings` renderings,
in six files the pilot already exported, and the 1712 elements of `mosa-demo/mosa-demo.sysml` and
`oosem-demo/oosem-demo.sysml`, whose export the pilot had abandoned (`pilotFailed`, an element
without a resource) while `MOSA` and `OOSEM` were unloaded. `tests/testdata` matched the same 1201
elements with two more properties present-equal; no other root moved, and the pilot reported no
diagnostic on any library file (its batch validator reads the sixteen as one resource set without
an error). The members that gained a match disagreed with the pilot in three shapes when the libraries were
first loaded, none of them a derivation this repository gets wrong and none new — each a shape the
scorecard already carried for the standard library or for members the model declares itself, now
measured on library-backed members too. The first and the third are closed (the first in the next section, the third by the writer owning the referent `Membership`, below); the second remains:

- a reference to an element of this repository's libraries was spelled as a name, `{"@ref":
  "caption"}`, where the pilot writes the element: `Redefinition::redefinedFeature` (KerML
  8.3.3.3.8) on all 327 of those redefinitions, `FeatureTyping::type` (8.3.3.3.7) on 157, the `type`
  of 123 `MetadataUsage` and 16 `ViewUsage` typed by `MOSA` and `OOSEM` metadata and view
  definitions, `FeatureReferenceExpression::referent` (8.3.4.8.5) and the `memberElement` of its
  `Membership` on 28 enumeration literals, and `ReferenceSubsetting::referencedFeature` on the two
  `render` members. The writer gave a library element an id only where the pilot's XMI of the
  standard library fixes one; this repository's libraries have no such norm, so a reference to one
  of their elements fell back to the name as written, and the library element itself was not
  stated. Every `Element` has an `elementId` (KerML 8.3.2.1.2) and the API's JSON refers to an
  element by it, so the pilot's reading is the metamodel's — the writer now fixes an id for these
  elements too;
- the order of `ownedRelationship` on a usage that both redefines and has a value: the pilot lists
  the `Redefinition` before the `FeatureValue`, in the order the notation declares them, where ours
  listed the value first (275 `AttributeUsage`, 97 `ReferenceUsage`, 2 `RenderingUsage`).
  `ownedRelationship` is ordered (KerML 8.3.2.1.2 Element, `ownedRelationship : Relationship [0..*]
  {ordered}`), and the textual notation adds an element's owned relationships as it parses each
  clause (KerML 8.2.1 Table 3, `ownedRelationship += …`), so the pilot's order is the notation's. The
  writer now owns a head's relationships in that order (the row below records the re-measurement),
  and these sites agree;
- a `FeatureReferenceExpression` owns a `Membership` of its referent, which both sides now write:
  `referent` is derived as the `memberElement` of the first `ownedMembership` that is not a
  `ParameterMembership` (KerML 8.3.4.8.5, deriveFeatureReferenceExpressionReferent), and the
  notation maps the reference to that owned `Membership` (8.2.5.8.3, `FeatureReferenceMember`), so
  the `Membership` is part of the abstract syntax; the writer owns it before the result parameter
  and lists it under `ownedMembership`, as it does the target-feature `Membership` of a
  `FeatureChainExpression` (8.3.4.8.4) and the callee `Membership` of an invocation. The
  `FeatureReferenceExpression` `ownedMembership` row keeps 7 differing elements, all of them a
  function named as an argument (`->reduce '+'`), which the pilot owns as a `FeatureMembership` of
  an `Expression` typed by the function (8.2.5.8.3, `FunctionReferenceMember`) where ours writes a
  `Membership` of the function itself.

The two files the pilot now exports add, besides those three shapes, every shape the scorecard
already carries for user models (the pilot quoting a `qualifiedName` segment that holds a space,
`'Modular Ground Vehicle'::vehicle`, where ours does not; the structural ordinals of unnamed
members; the naming of connector ends). The other roots' movements under earlier changes to the
keys were of the first kind too: `spec-examples` names 13 members by a naming feature the pinned
excerpt leaves undeclared (`perform VehicleActions::move`, `individual timeslice redefines
preflight`, `render asMyTreeDiagram` under an undefined view definition, …), which the pilot,
resolving nothing, does not name. A run's own list of such movements comes from `-lost-against`.

### References into this repository's libraries link by id

Every named element of this repository's own libraries (`DocumentQueries`, `MOSA`, `OOSEM`, …)
now carries a fixed id, derived as a standard library element's normative id is — a library
package's id is `uuid5(URL name space, "https://github.com/Open-MBEE/OpenSysML-Extensions-Library/" +
package)`, each named element under it `uuid5(package id, escaped qualified name)` — so a reference
to one is written by id, `{"@id": …}`, the element itself named by a library stub in the graph, and
never as `{"@ref": "name"}` ([the RDF mapping](../reference/rdf-mapping.md#normative-library-identity)).
Those ids are deterministic and the same on every run, but they are **not the pilot's**: no
specification fixes ids for a non-normative library, and the pilot, reading the same files as a
library directory, hashes every library package under `https://www.omg.org/spec/SysML/`, so the two
sides' ids for `MOSA::ConsensusStandard` differ by that prefix alone. The referee cannot therefore
call such a reference equal: our side writes no element for a library target (the element form
carries the model's own elements only, [above](#our-side)), so the id has no key and the comparison
is **indeterminate** — the bucket that already holds references to standard library elements —
rather than equal or different. What this measures is presence and shape: the property is stated,
as an element reference, where it was stated as a name.

Movement on the same 920 files, pilot and keys unchanged (the exact movement a `-check` after this
change reports): present-different 50027 → 45688 (−4339), indeterminate 21034 → 25703 (+4669),
present-equal 618674 → 619268 (+594), absent-both 2102500 → 2103094 (+594), elements matched 89957
→ 90023 (+66, pilot-only 38863 → 38797), ours-missing 1058325 → 1058259 (−66), pilot-missing
68494 → 68560 (+66); no row's present-equal count fell, and no root but `examples/spec-examples`
(−5 present-different), `tests/testdata` (−10), `examples` (−2875) and `docs/manual/examples` (−1449)
moved. By row, present-different → indeterminate, one movement per site, the end properties of a
relationship (`target`, `relatedElement`, `general`, `subsettedFeature`) moving with the end they
restate:

| row | present-different | indeterminate | what moved |
|---|---:|---:|---|
| `Redefinition.redefinedFeature` (and `target`, `relatedElement`, `general`, `subsettedFeature`) | 388 → 58 | 542 → 938 | 330 redefinitions of a library feature (`attribute redefines caption = …`, `:>> organization = …`), plus 66 redefinitions newly matched (below); the 58 left are redefinitions the writer cannot link inside the model itself (`vehicle_b_1::providePower` redefining the feature inherited through `vehicle_b`) |
| `FeatureTyping.type` (and `target`, `relatedElement`, `general`) | 670 → 338 | 1904 → 2236 | 332 features typed by a library definition (`item ethernet : ConsensusStandard`, metadata typed by `MOSA` and `OOSEM` definitions) |
| `MetadataUsage.type` | 147 → 13 | 82 → 216 | 134 metadata usages typed by a library metadata definition (`#majorSystemComponent`, `@MOSAPackage`) |
| `ViewUsage.type` | 19 → 3 | 29 → 45 | 16 views typed by a `MOSA` or `OOSEM` view definition |
| `FeatureReferenceExpression.referent` | 99 → 71 | 436 → 464 | 28 references to a library enumeration literal (`MOSAPillar::openStandards`) |
| `Membership.memberElement` | 353 → 99 | 646 → 900 | 254 memberships of a referenced library element, the `referent` memberships among them |
| `InvocationExpression.function` | 245 → 19 | 107 → 333 | 226 calls of a calculation or function of these libraries |
| `Subclassification.superclassifier` (and `target`, `relatedElement`, `general`) | 126 → 13 | 136 → 249 | 113 definitions specializing a library definition (`:> MOSA::Standard`) |
| `PartUsage.type` | 235 → 63 | 0 → 172 | 172 parts typed by a definition of these libraries |
| `Subsetting.subsettedFeature` (and `target`, `relatedElement`, `general`) | 44 → 34 | 425 → 435 | 10 features subsetting a library feature |
| `NamespaceImport.importedNamespace`, `MembershipImport.importedMembership` | 25 → 8, 15 → 13 | 331 → 348, 265 → 267 | 17 imports of a library package, 2 of a library member |
| `CalculationUsage.type`, `ItemUsage.type`, `ReferenceUsage.type`, `ReferenceSubsetting.referencedFeature` (and its ends) | 7 → 3, 20 → 16, 48 → 46, 40 → 38 | 0 → 4, 16 → 20, 501 → 503, 24 → 26 | 4, 4, 2 and 2 references to a library element |

The 66 newly matched elements are `Redefinition`s: a feature in a metadata usage's body that
binds a feature of the metadata definition by name (`@MOSAPackage { pillar = MOSAPillar::openStandards; }`,
which redefines `MOSAPackage::pillar`) was written as a
`ReferenceUsage` with the declared name `pillar` and a value, because its redefinition reached a
library feature the writer could not link; it is now written as the pilot writes it — unnamed, with
an owned `Redefinition` of `MOSAPackage::pillar` — so `ReferenceUsage.declaredName` falls from 70
to 4 pilot-missing, `ReferenceUsage.ownedRedefinition`/`ownedSpecialization`/`ownedSubsetting`
gain 66 present-equal each, and the 66 `Redefinition`s match the pilot's, carrying every shape the
`Redefinition` rows already carry (`isLibraryElement`, `owningType` ours-missing; `owner`
pilot-missing; `redefinedFeature` indeterminate).

## Launch-ready gaps

The (metaclass, property) rows ranked by the corpus elements on which the pilot states a value and we state nothing (**ours-missing**), each with the derivation clause to implement and the in-flight work that already covers it, so that each row can be handed on as it stands. Where a property is an owned attribute with a default rather than a derivation, the row says so: the gap is in the writer, not in a derivation. The missing derivations are not implemented here.

<!-- doc-counts:begin apijson-launch-ready-gaps -->
| metaclass | property | in-flight overlap | derivation clause |
|---|---|---|---|
| `Feature` | `inheritedMembership` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::inheritedMembership = inheritedMemberships(excluded)` over the supertypes (KerML 8.3.3.1, deriveTypeInheritedMembership) |
| `Feature` | `inheritedFeature` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::inheritedFeature = inheritedMembership.memberElement->selectByKind(Feature)` (KerML 8.3.3.1, deriveTypeInheritedFeature) |
| `Feature` | `featureMembership` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::featureMembership = ownedFeatureMembership->union(inheritedMembership->selectByKind(FeatureMembership))` (KerML 8.3.3.1; KERML11-191 restricts the inherited part to the supertypes) |
| `Feature` | `feature` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::feature = featureMembership.ownedMemberFeature` (KerML 8.3.3.1, deriveTypeFeature) |
| `Feature` | `type` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Feature::type = typing.type` with the types inherited through chaining and redefinition (KerML 8.3.3.3, deriveFeatureType) |
| `Feature` | `name` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Element::name = effectiveName()`: the declared name, or for a feature the name of the feature it redefines (KerML 8.3.2.1, deriveElementName) |
| `Feature` | `membership` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Namespace::membership = ownedMembership->union(importedMembership)`, and for a Type also `inheritedMembership` (KerML 8.3.2.4, 8.3.3.1) |
| `Feature` | `member` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Namespace::member = membership.memberElement` (KerML 8.3.2.4, deriveNamespaceMember) |
| `ReturnParameterMembership` | `ownedMemberName` | closed (#2842) — the conversion states the effective name a nameless result parameter takes from the feature it redefines, on the parameter and on its membership | `OwningMembership::ownedMemberName = ownedMemberElement.name`, redefining `memberName` (KerML 8.3.2.4.8); the pilot states it on anonymous result parameters whose name is their effective name |
| `ReturnParameterMembership` | `memberName` | closed (#2842, as `ownedMemberName`) | `Membership::memberName`, the owned member's name (KerML 8.3.2.4.3) |
| `ParameterMembership` | `ownedMemberName` | closed (#2842, as `ReturnParameterMembership::ownedMemberName`) but for a residue the pilot names and the conversion does not | `OwningMembership::ownedMemberName = ownedMemberElement.name` (KerML 8.3.2.4.8); the pilot states the effective name of an unnamed parameter that redefines a named one by position |
| `ParameterMembership` | `memberName` | closed (#2842, as `ownedMemberName`) but for the same residue | `Membership::memberName`, the owned member's name (KerML 8.3.2.4.3) |
| `Membership` | `membershipOwningNamespace` | not completed | `Membership::membershipOwningNamespace`, the owning Namespace of the Membership, which redefines `owningRelatedElement` (KerML 8.3.2.4.3) |
| `AttributeUsage` | `isReference` | closed — the element form completes it on every usage | `Usage::isReference = not isComposite` (SysML 8.3.6.4, deriveUsageIsReference); the pilot states it on every attribute usage |
| `ReferenceUsage` | `isReference` | closed — the element form completes it on every usage | `Usage::isReference = not isComposite` (SysML 8.3.6.4, deriveUsageIsReference); the pilot states it on every reference usage, the connector ends and positional parameters the effective-name change now matches among them |
| `AttributeUsage` | `membership` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Namespace::membership = ownedMembership->union(importedMembership)`, for a Type with the inherited memberships (KerML 8.3.2.4.5, deriveNamespaceMembership; 8.3.3.1.10) |
| `AttributeUsage` | `member` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Namespace::member = membership.memberElement` (KerML 8.3.2.4.5, deriveNamespaceMember) |
| `AttributeUsage` | `inheritedMembership` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::inheritedMembership = inheritedMemberships(Set{}, Set{}, false)` (KerML 8.3.3.1.10, deriveTypeInheritedMembership) |
| `AttributeUsage` | `inheritedFeature` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::inheritedFeature = inheritedMembership.memberElement->selectByKind(Feature)` (KerML 8.3.3.1.10, deriveTypeInheritedFeature) |
| `AttributeUsage` | `featureMembership` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::featureMembership = ownedFeatureMembership->union(inheritedMembership->selectByKind(FeatureMembership))` (KerML 8.3.3.1.10, deriveTypeFeatureMembership) |
| `AttributeUsage` | `feature` | this record's step 5 (completed from the semantic inheritance table; the rows still ours-missing are the expression, result-feature and multiplicity elements whose implied bases structure mode does not reach, and the lists still different are itemised there) | `Type::feature = featureMembership.ownedMemberFeature` (KerML 8.3.3.1.10, deriveTypeFeature) |
| `FeatureReferenceExpression` | `type` | completed — the expression's implied base and its function type it (this record's step 5, the expression paragraph) | `Feature::type`: the general of every FeatureTyping of the expression, including the implied typing by `Performances::Evaluation` (KerML 8.3.4.8.4; the implied base is `Performances::evaluations`) |
| `FeatureReferenceExpression` | `isModelLevelEvaluable` | not completed — no evaluator rule (`docs/project/constraint-manifest.json`) | `Expression::isModelLevelEvaluable = modelLevelEvaluable(Set{})` (KerML 8.3.4.7.3, deriveExpressionIsModelLevelEvaluable) |
| `FeatureReferenceExpression` | `inheritedMembership` | completed from `Performances::evaluations` (this record's step 5, the expression paragraph); present-different for the causes that paragraph states | `Type::inheritedMembership = inheritedMemberships(Set{}, Set{}, false)` (KerML 8.3.3.1.10, deriveTypeInheritedMembership) |
| `FeatureReferenceExpression` | `inheritedFeature` | completed from `Performances::evaluations` (this record's step 5, the expression paragraph); present-different for the causes that paragraph states | `Type::inheritedFeature = inheritedMembership.memberElement->selectByKind(Feature)` (KerML 8.3.3.1.10, deriveTypeInheritedFeature) |
| `FeatureReferenceExpression` | `behavior` | completed — the expression's implied base and its function type it (this record's step 5, the expression paragraph) | `Step::behavior = type->selectByKind(Behavior)` (KerML 8.3.4.6.3, deriveStepBehavior); for an expression the implied `Performances::Evaluation` typing |
| `FeatureReferenceExpression` | `featuringType` | not completed — this record's step 5 types the expression from its implied base but states no featuring type for it; the pilot's answer is the adapter's implicit featuring type, filled while the owner is transformed (the `FeatureChainExpression.featuringType` paragraph above) | `Feature::featuringType = typeFeaturing.featuringType`, plus the owning type of an owned feature (KerML 8.3.3.3.4, deriveFeatureFeaturingType); an expression owned through a `FeatureValue` has neither, so the stable answer is the valued feature's featuring types (`FeatureUtil.insertImplicitTypeFeaturings`) |
| `FeatureReferenceExpression` | `function` | completed — the expression's implied base and its function type it (this record's step 5, the expression paragraph) | `Expression::function = behavior->selectByKind(Function)` (KerML 8.3.4.7.3, deriveExpressionFunction); for an expression the implied `Performances::Evaluation` typing |
| `FeatureMembership` | `memberName` | closed for a named member — the conversion states `memberName` as the member's effective name; the 357 left are implied parameters the pilot names by the library feature they implicitly redefine | `Membership::memberName = memberElement.name` (KerML 8.3.2.4.3, deriveMembershipMemberName) |
| `FeatureMembership` | `ownedMemberName` | PR #1232 (`feature/api-json-derived-properties-layered`) | `OwningMembership::ownedMemberName = ownedMemberElement.name` (KerML 8.3.2.3.6) |
| `Feature` | `featuringType` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Feature::featuringType = typeFeaturing.featuringType`, plus the owning type of an owned feature (KerML 8.3.3.3, deriveFeatureFeaturingType; KERML11-3/4 multiplicity featuring) |
| `Redefinition` | `redefinedFeature` | closed for this repository's libraries (above) | `Redefinition::redefinedFeature : Feature` (KerML 8.3.3.3.8) is an element reference, and every `Element` carries an `elementId` (KerML 8.3.2.1.2) the API's JSON refers to it by; the 330 redefinitions of a feature of this repository's libraries once spelled as a name, `{"@ref": "caption"}`, now link by the element's fixed id — the same movement for `FeatureTyping::type`, `MetadataUsage::type`, `FeatureReferenceExpression::referent` and `ReferenceSubsetting::referencedFeature` into those libraries — and the 58 left are redefinitions of a feature inherited within the model itself that the writer spells as a name (`vehicle_b_1::providePower`) |
| `AttributeUsage` | `ownedRelationship` | none found | `Element::ownedRelationship : Relationship [0..*] {ordered}` (KerML 8.3.2.1.2), in the order the notation adds them (KerML 8.2.1 Table 3; `FeatureSpecializationPart`, then `ValuePart`, then the body): a head's typings, specializations and multiplicity as spelled, then its `FeatureValue`, then its members. The writer seated the materialized relationships last, in a fixed kind order; it now owns them as spelled, which moved 4861 properties over 101 rows (67 `ownedRelationship`, 22 `ownedSpecialization`, 12 `ownedSubsetting`) from present-different to present-equal, no other bucket touched (at that re-record this row 2332 → 1197, `PartDefinition` 215 → 20, `PartUsage` 1554 → 1004, `Feature` 1802 → 1401; the current baseline, with the re-pinned libraries and the examples that say `tolerate`, reads 1245, 20, 1054 and 1535). What remains (1245 on this row) is a different shape: on a usage that writes no multiplicity part (`attribute cargoMass : MassValue;`) the pilot owns an `OwningMembership` of a `Multiplicity`, not implied, after the `FeatureTyping`; ours states none |
| `Feature` | `featureTarget` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Feature::featureTarget`: the last `chainingFeature`, else the feature itself (KerML 8.3.3.3, deriveFeatureFeatureTarget; KERML11-1 crossFeature) |
| `Feature` | `owningNamespace` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Element::owningNamespace = owningMembership.membershipOwningNamespace` (KerML 8.3.2.1, deriveElementOwningNamespace) |
| `Feature` | `owningFeatureMembership` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Feature::owningFeatureMembership = owningMembership->selectByKind(FeatureMembership)` (KerML 8.3.3.3) |
| `Feature` | `owningType` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Feature::owningType = owningFeatureMembership.owningType` (KerML 8.3.3.3, deriveFeatureOwningType) |
| `FeatureMembership` | `target` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::target`, which Membership redefines as `[memberElement]` (KerML 8.3.2.4.3) |
| `FeatureMembership` | `relatedElement` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::relatedElement = source->union(target)`, ordered (KerML 8.3.2.1.3, deriveRelationshipRelatedElement) |
| `FeatureMembership` | `ownedMemberElementId` | PR #1232 (`feature/api-json-derived-properties-layered`) | `OwningMembership::ownedMemberElementId = ownedMemberElement.elementId` (KerML 8.3.2.3.6) |
| `FeatureMembership` | `memberElementId` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Membership::memberElementId = memberElement.elementId` (KerML 8.3.2.4.3, deriveMembershipMemberElementId) |
| `OwningMembership` | `relatedElement` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::relatedElement = source->union(target)`, ordered (KerML 8.3.2.1.3, deriveRelationshipRelatedElement) |
| `OwningMembership` | `target` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::target`, which Membership redefines as `[memberElement]` (KerML 8.3.2.4.3) |
| `OwningMembership` | `ownedMemberElementId` | PR #1232 (`feature/api-json-derived-properties-layered`) | `OwningMembership::ownedMemberElementId = ownedMemberElement.elementId` (KerML 8.3.2.3.6) |
| `OwningMembership` | `memberElementId` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Membership::memberElementId = memberElement.elementId` (KerML 8.3.2.4.3, deriveMembershipMemberElementId) |
| `FeatureValue` | `target` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::target`, which Membership redefines as `[memberElement]` (KerML 8.3.2.4.3) |
| `FeatureValue` | `relatedElement` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::relatedElement = source->union(target)`, ordered (KerML 8.3.2.1.3, deriveRelationshipRelatedElement) |
| `FeatureValue` | `ownedMemberElementId` | PR #1232 (`feature/api-json-derived-properties-layered`) | `OwningMembership::ownedMemberElementId = ownedMemberElement.elementId` (KerML 8.3.2.3.6) |
| `FeatureValue` | `memberElementId` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Membership::memberElementId = memberElement.elementId` (KerML 8.3.2.4.3, deriveMembershipMemberElementId) |
| `FeatureMembership` | `visibility` | PR #1232 (`feature/api-json-derived-properties-layered`) | owned attribute `Membership::visibility : VisibilityKind`, default `public` (KerML 8.3.2.4.3); not derived |
| `FeatureReferenceExpression` | `ownedMembership` | the writer owns the `Membership` (`export/rdf_expr.go` `featureReferent`); the 7 left are the `FunctionReferenceMember` shape, a `FeatureMembership` owning an `Expression` typed by the named function (KerML 8.2.5.8.3), which ours writes as a `Membership` of the function | `FeatureReferenceExpression::referent` is the `memberElement` of the first `ownedMembership` that is not a `ParameterMembership` (KerML 8.3.4.8.5, deriveFeatureReferenceExpressionReferent); the notation maps a feature reference to that owned `Membership` (8.2.5.8.3, `FeatureReferenceMember`) |
| `Feature` | `isConjugated` | none found | `Type::isConjugated = ownedConjugator <> null` (KerML 8.3.3.1 Type; a derived attribute without a named derive constraint); the pilot writes `false` on every type |
| `OwningMembership` | `visibility` | PR #1232 (`feature/api-json-derived-properties-layered`) | owned attribute `Membership::visibility : VisibilityKind`, default `public` (KerML 8.3.2.4.3); not derived |
| `OwningMembership` | `source` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::source`, which Membership redefines as `[membershipOwningNamespace]` (KerML 8.3.2.4.3) |
| `OwningMembership` | `isLibraryElement` | PR #1232 (`feature/api-json-derived-properties-layered`; writes `true` on library elements only, never `false`) | `Element::isLibraryElement = libraryNamespace() <> null` (KerML 8.3.2.1, deriveElementIsLibraryElement); the pilot writes `false` on every user element |
| `FeatureValue` | `visibility` | PR #1232 (`feature/api-json-derived-properties-layered`) | owned attribute `Membership::visibility : VisibilityKind`, default `public` (KerML 8.3.2.4.3); not derived |
| `FeatureValue` | `source` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::source`, which Membership redefines as `[membershipOwningNamespace]` (KerML 8.3.2.4.3) |
| `FeatureValue` | `isLibraryElement` | PR #1232 (`feature/api-json-derived-properties-layered`; writes `true` on library elements only, never `false`) | `Element::isLibraryElement = libraryNamespace() <> null` (KerML 8.3.2.1, deriveElementIsLibraryElement); the pilot writes `false` on every user element |
| `FeatureTyping` | `owningType` | PR #1232 (`feature/api-json-derived-properties-layered`) | `Feature::owningType = owningFeatureMembership.owningType` (KerML 8.3.3.3, deriveFeatureOwningType) |
| `FeatureTyping` | `isLibraryElement` | PR #1232 (`feature/api-json-derived-properties-layered`; writes `true` on library elements only, never `false`) | `Element::isLibraryElement = libraryNamespace() <> null` (KerML 8.3.2.1, deriveElementIsLibraryElement); the pilot writes `false` on every user element |
| `FeatureMembership` | `source` | closed — the RDF conversion states a membership's ends (this record's membership paragraph); the present-different are the member's own keying, as `memberElement` | `Relationship::source`, which Membership redefines as `[membershipOwningNamespace]` (KerML 8.3.2.4.3) |
| `FeatureMembership` | `isLibraryElement` | PR #1232 (`feature/api-json-derived-properties-layered`; writes `true` on library elements only, never `false`) | `Element::isLibraryElement = libraryNamespace() <> null` (KerML 8.3.2.1, deriveElementIsLibraryElement); the pilot writes `false` on every user element |
| `Feature` | `isLibraryElement` | PR #1232 (`feature/api-json-derived-properties-layered`; writes `true` on library elements only, never `false`) | `Element::isLibraryElement = libraryNamespace() <> null` (KerML 8.3.2.1, deriveElementIsLibraryElement); the pilot writes `false` on every user element |
| `Multiplicity` | `feature` | present-different as the rest of the inherited family (the base `Base::naturals` is stated; causes 1–2 of the inherited-member entry: library member ids the key does not reach, implied bases ordered first) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `Multiplicity` | `featureMembership` | present-different as the rest of the inherited family (the base `Base::naturals` is stated; causes 1–2 of the inherited-member entry: library member ids the key does not reach, implied bases ordered first) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `Multiplicity` | `inheritedFeature` | present-different as the rest of the inherited family (the base `Base::naturals` is stated; causes 1–2 of the inherited-member entry: library member ids the key does not reach, implied bases ordered first) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `Multiplicity` | `type` | open: the base is stated (`Base::naturals`, KerML 8.3.3.1.9) but the writer states `type` for a written typing only, as for `PartUsage.type` (580 ours-missing) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `Multiplicity` | `inheritedMembership` | present-different as the rest of the inherited family (the base `Base::naturals` is stated; causes 1–2 of the inherited-member entry: library member ids the key does not reach, implied bases ordered first) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `Multiplicity` | `member` | present-different as the rest of the inherited family (the base `Base::naturals` is stated; causes 1–2 of the inherited-member entry: library member ids the key does not reach, implied bases ordered first) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `Multiplicity` | `membership` | present-different as the rest of the inherited family (the base `Base::naturals` is stated; causes 1–2 of the inherited-member entry: library member ids the key does not reach, implied bases ordered first) | `Multiplicity`/`MultiplicityRange` must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization, 8.3.3.3.5); the semantic side tables compute no implied base for a multiplicity (`ImpliedBaseFQNs` has no multiplicity case, and `Base::naturals` is named nowhere in `internal/semantic/semantics`), so structure mode inherits nothing for the implied-default `Multiplicity` elements develop writes since #1930 — a side-table gap, recorded rather than approximated |
| `LiteralInteger` | `isModelLevelEvaluable` | not completed — no evaluator rule (`docs/project/constraint-manifest.json`) | `Expression::isModelLevelEvaluable = modelLevelEvaluable(Set{})` (KerML 8.3.4.7.3, deriveExpressionIsModelLevelEvaluable) |
| `LiteralInteger` | `parameter` | not completed — a literal owns no result parameter, so the pilot's `parameter` is the `Evaluation::result` it inherits through the implied base (this record's step 6), which this repository states as `directedFeature` and `output` but derives `Step::parameter` from the owned feature memberships alone | `Step::parameter` redefines `Type::directedFeature` (KerML 8.3.5.1.4) |
| `LiteralInteger` | `result` | not completed — as `parameter`: the inherited `Evaluation::result` is the pilot's result parameter, and the rule reads the owned `ReturnParameterMembership` alone | `Expression::result = featureMemberships->selectByKind(ReturnParameterMembership).ownedMemberParameter->first()` (KerML 8.3.4.7.3, deriveExpressionResult) |
| `LiteralInteger` | `function` | completed — the expression's implied base and its function type it (this record's step 5, the expression paragraph) | `Expression::function = behavior->selectByKind(Function)` (KerML 8.3.4.7.3, deriveExpressionFunction); for an expression the implied `Performances::Evaluation` typing |
| `LiteralInteger` | `behavior` | completed — the expression's implied base and its function type it (this record's step 5, the expression paragraph) | `Step::behavior = type->selectByKind(Behavior)` (KerML 8.3.4.6.3, deriveStepBehavior); for an expression the implied `Performances::Evaluation` typing |
| `LiteralInteger` | `featureMembership` | completed from `Performances::evaluations` (this record's step 5, the expression paragraph); present-different for the causes that paragraph states | `Type::featureMembership = ownedFeatureMembership->union(inheritedMembership->selectByKind(FeatureMembership))` (KerML 8.3.3.1.10, deriveTypeFeatureMembership) |
| `LiteralInteger` | `feature` | completed from `Performances::evaluations` (this record's step 5, the expression paragraph); present-different for the causes that paragraph states | `Type::feature = featureMembership.ownedMemberFeature` (KerML 8.3.3.1.10, deriveTypeFeature) |
| `LiteralInteger` | `directedFeature` | completed from `Performances::evaluations` (this record's step 5, the expression paragraph): a literal owns no result parameter, so the inherited `result` alone is directed on both sides | `Type::directedFeature = feature->select(f &#124; directionOf(f) <> null)` (KerML 8.3.3.1.10, deriveTypeDirectedFeature) |
| `LiteralInteger` | `featuringType` | not completed — this record's step 5 types the expression from its implied base but states no featuring type for it; the pilot's answer is the adapter's implicit featuring type, filled while the owner is transformed (the `FeatureChainExpression.featuringType` paragraph above) | `Feature::featuringType = typeFeaturing.featuringType`, plus the owning type of an owned feature (KerML 8.3.3.3.4, deriveFeatureFeaturingType); an expression owned through a `FeatureValue` has neither, so the stable answer is the valued feature's featuring types (`FeatureUtil.insertImplicitTypeFeaturings`) |
| `ReferenceUsage` | `definition` | not completed — a usage declared without a type (`out image;` in `action focus : Focus`) takes its type through the feature it redefines; the pilot states that redefined feature's classifier as `definition`, this repository derives `Usage::definition` from the usage's own typing | `Usage::definition` redefines `Feature::type` (SysML 8.3.3.1 Usage, `/definition : Classifier [0..*]`) |
| `OperatorExpression` | `instantiatedType` | not completed — the pilot states the operator's function (`DataFunctions::&`) as the `instantiatedType` of an operator invocation; this repository answers `instantiatedType` for an instantiation whose target resolves to a Type and leaves an operator invocation unsupported (`internal/semantic/metamodel/evaluator.go`) | `InstantiationExpression::instantiatedType` (KerML 8.3.4.8.4, deriveInstantiationExpressionInstantiatedType) |
| `OperatorExpression` | `isModelLevelEvaluable` | not completed — no evaluator rule (`docs/project/constraint-manifest.json`) | `Expression::isModelLevelEvaluable = modelLevelEvaluable(Set{})` (KerML 8.3.4.7.3, deriveExpressionIsModelLevelEvaluable) |
| `LiteralString` | `isModelLevelEvaluable` | not completed — no evaluator rule (`docs/project/constraint-manifest.json`) | `Expression::isModelLevelEvaluable = modelLevelEvaluable(Set{})` (KerML 8.3.4.7.3, deriveExpressionIsModelLevelEvaluable) |
| `LiteralString` | `parameter` | not completed — a literal owns no result parameter, so the pilot's `parameter` is the `Evaluation::result` it inherits through the implied base (this record's step 6), which this repository states as `directedFeature` and `output` but derives `Step::parameter` from the owned feature memberships alone | `Step::parameter` redefines `Type::directedFeature` (KerML 8.3.5.1.4) |
| `ReferenceUsage` | `type` | open: as `ReferenceUsage.definition` — the writer states `type` for a written typing only, and a usage declared without one (`out image;` in `action focus : Focus`, a positional or implied parameter) takes its type through the feature it redefines or its implied library base | `Feature::type = typing.type` with the types inherited through chaining and redefinition (KerML 8.3.3.3, deriveFeatureType) |
| `MultiplicityRange` | `type` | open: as `Multiplicity.type` — the pilot states `ScalarValues::Natural` for a written range (`[1]` on `takePhoto` in the training `Action Performance Example`); the writer states `type` for a written typing only and the side tables compute no implied typing for a multiplicity | `Feature::type = typing.type` with the types inherited through chaining and redefinition (KerML 8.3.3.3.4, deriveFeatureType); a `MultiplicityRange` is a `Multiplicity` (KerML 8.3.4.11.2), which must specialize `Base::naturals` (KerML 8.3.3.3.4 checkMultiplicitySpecialization) |
| `AttributeUsage` | `attributeDefinition` | open: as `AttributeUsage.definition` — the same elements, the property redefining it | `AttributeUsage::attributeDefinition : DataType [0..*] {redefines definition, ordered}` (SysML 8.3.7.3) |
| `AttributeUsage` | `definition` | open: as `ReferenceUsage.definition` — an attribute declared without a type (`attribute drag = Cd * v;` in the training `Calculation Definitions`) is typed through its implied base only, and the pilot states that base's type (`Base::DataValue`) as `definition`; this repository derives `Usage::definition` from the usage's own typing | `Usage::definition : Classifier [0..*] {redefines type, ordered}` (SysML 8.3.6.4); an `AttributeUsage` must specialize `Base::dataValues` (SysML 8.3.7.3) |
| `Feature` | `ownedSpecialization` | open: the pilot owns a `Redefinition` on the argument feature of an invocation or operator expression (`.../InvocationExpression[0]/Feature[0]` in the training `Verification Case Definition Example`), to the parameter it binds; the writer names that feature (#2842) but owns no relationship on it, so `ownedRedefinition` and `ownedSubsetting` miss on the same elements | `Type::ownedSpecialization : Specialization [0..*] {subsets specialization, ownedRelationship, ordered}` (KerML 8.3.3.1.10): the owned relationships of the type that are specializations |
| `Feature` | `ownedRedefinition` | open, the cause of `Feature.ownedSpecialization`: the `Redefinition` the pilot owns on the argument feature of an invocation or operator expression, to the parameter it binds, is one the writer does not own on the feature it names; the nested `,` expressions of a sequence of more than two items bring their argument features into the comparison | `Feature::ownedRedefinition : Redefinition [0..*] {subsets ownedSubsetting}` (KerML 8.3.3.3.4): the owned subsettings of the feature that are redefinitions |
| `Feature` | `ownedSubsetting` | open, as `Feature.ownedRedefinition`: every redefinition is a subsetting, so the same argument features miss the same relationship here | `Feature::ownedSubsetting : Subsetting [0..*] {subsets ownedSpecialization}` (KerML 8.3.3.3.4): the owned specializations of the feature that are subsettings |
| `OperatorExpression` | `featuringType` | not completed — as `LiteralInteger.featuringType`: an operator expression nested as another's argument is featured by the expression that owns it in the pilot; this record's step 5 types the expression from its implied base but states no featuring type for it | `Feature::featuringType = typeFeaturing.featuringType`, plus the owning type of an owned feature (KerML 8.3.3.3.4, deriveFeatureFeaturingType) |
| `TypeFeaturing` | `relatedElement` | closed — the inclusion of implied relationships states an implied relationship's `relatedElement` with its `source`, `target` and specific ends | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `Subsetting` | `relatedElement` | closed: as `TypeFeaturing.relatedElement` | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `Redefinition` | `relatedElement` | closed: as `TypeFeaturing.relatedElement` | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `TypeFeaturing` | `ownedRelatedElement` | open, not adjudicated to one side — the pilot's implied `TypeFeaturing` of a nested feature owns the feature standing for its featuring type; ours holds one such feature under the owning usage | `Relationship::ownedRelatedElement : Element [0..*] {subsets relatedElement}` (KerML 8.3.2.1.3) |
| `FeatureTyping` | `relatedElement` | closed: as `TypeFeaturing.relatedElement` | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `Feature` | `declaredName` | not a derivation — the pilot gives the feature it generates for a featuring type a `declaredName` (`Focus_snapshots`); no clause names a generated feature, and ours states the `name` it derives and no declared one | `Element::declaredName` is an owned attribute (KerML 8.3.2.1.2) |
| `Multiplicity` | `ownedElement` | open: as `TypeFeaturing.ownedRelatedElement` — the pilot's multiplicity owns the feature standing for its featuring type | `Element::ownedElement = ownedRelationship.ownedRelatedElement` (KerML 8.3.2.1.2) |
| `LiteralString` | `ownedElement` | open: as `TypeFeaturing.ownedRelatedElement` — the pilot's literal owns the feature standing for its featuring type (`attribute charge = 0.8;`, the bridge reading) | `Element::ownedElement = ownedRelationship.ownedRelatedElement` (KerML 8.3.2.1.2) |
| `LiteralInteger` | `ownedElement` | open: as `LiteralString.ownedElement` | `Element::ownedElement = ownedRelationship.ownedRelatedElement` (KerML 8.3.2.1.2) |
| `Subclassification` | `relatedElement` | closed: as `TypeFeaturing.relatedElement` | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `FeatureChaining` | `relatedElement` | closed: as `TypeFeaturing.relatedElement` | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `MetadataUsage` | `metaclass` | not completed — withdrawn from the element form with the properties not derivable after a read (the withdrawn-properties paragraph above) | `MetadataFeature::metaclass`: the `type` of the MetadataFeature that is a Metaclass (KerML 8.3.4.12.3, deriveMetadataFeatureMetaclass) |
| `NamespaceImport` | `importedElement` | not completed — withdrawn as `MetadataUsage.metaclass` | `Import::importedElement`, for a NamespaceImport its `importedNamespace` (KerML 8.3.2.4.6, deriveNamespaceImportImportedElement) |
| `NamespaceImport` | `relatedElement` | not completed — withdrawn for a non-membership relationship: an import's library-membership end is derivable only on the first write, not after a read (the withdrawn-properties paragraph above) | `Relationship::relatedElement`: source then target (KerML 8.3.2.1.3) |
| `FeatureChainExpression` | `instantiatedType` | not completed: as `OperatorExpression.instantiatedType` — the pilot states the `.` function (`ControlFunctions::'.'`) of a chain expression | `InstantiationExpression::instantiatedType` (KerML 8.3.4.8.7, deriveInstantiationExpressionInstantiatedType) |
| `FeatureChainExpression` | `isModelLevelEvaluable` | not completed — no evaluator rule (`docs/project/constraint-manifest.json`) | `Expression::isModelLevelEvaluable = modelLevelEvaluable(Set{})` (KerML 8.3.4.7.3, deriveExpressionIsModelLevelEvaluable) |
| `RequirementUsage` | `isModelLevelEvaluable` | not completed — no evaluator rule (`docs/project/constraint-manifest.json`) | `Expression::isModelLevelEvaluable = modelLevelEvaluable(Set{})` (KerML 8.3.4.7.3, deriveExpressionIsModelLevelEvaluable) |
<!-- doc-counts:end apijson-launch-ready-gaps -->

Rows an evaluator rule in PR #1232 (`internal/semantic/metamodel/rules.go`) already names are marked; that PR adds a lazy metamodel evaluator and layers its derived values into the API-JSON writer, so its merge is expected to move those rows from ours-missing to present-equal or present-different, and this referee is how that movement is measured.
