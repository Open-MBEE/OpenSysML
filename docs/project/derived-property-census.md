# Derived-property census

**What it is.** A measured gate over the metamodel's served derivation rules: every model file
under the corpus roots is analyzed, every element reachable from a document root through ownership
is read through the `metamodel.Evaluator`, and for every served rule (`internal/semantic/metamodel/rules.go`,
`metamodel.Rules()`) the census records how many carriers — elements whose metaclass carries the
property — answer **a value**, answer **nothing** (null or an empty collection), or are **not
derived** (the evaluator declined, with a reason `Explain` reports). The pinned OMG pilot's export
of the same files is the reference column: the same counts over the elements the pilot wrote. A rule
is **silent** when it answers nothing on every carrier while the pilot answers a value on at least
one; the committed baseline lists the silent rules, and `-check` fails when a rule joins that list.

The evaluator reads the elements through the symbol-backed `metamodel.SymbolStructure`
(`metamodel.New` over `metamodel.NewSymbolStructure`), the Structure `GetElementProperties` is
being moved onto from the API element form (`export.ModelElementForm`, the RDF graph); the report's
`structure` field states it, so a reader of the baseline knows which projection the counts
measured. The graph-versus-symbol differential
(`TestSymbolStructureMatchesGraphStructure`, `internal/translate/export/testdata/structure_differential_expected.txt`)
remains the correctness check between the two projections; the census measures what the served
one answers.

One recorded difference between the two is a known gap, not a defect of the served projection: the
symbol-backed structure answers `Feature::type` as the union KerML 1.1 §8.3.3.3.4
`deriveFeatureType` states (typings plus the types of the features subsetted, written or implied,
redundant supertypes removed), while the graph-backed one, and the `api-json` export it serves,
state the typings alone. The differential records that as `different` rows under `Feature::type`,
`Usage::definition` and the properties that subset them.

The pinned pilot is `2026-10` (`jupyter-sysml-kernel 0.64.0`), the artifact the reference
validators use (`scripts/pilot-pin.sh`); the exporter is the bridge the
[API-JSON differential](api-json-differential.md) builds.

## Provisioning and running

```sh
./scripts/download-pilot-json-exporter.sh      # builds build/pilot-json-exporter/export-json
./scripts/download-training-examples.sh && ./scripts/download-pilot-corpora.sh
go run -C tools ./cmd/derived-census           # writes build/derived-census/
go run -C tools ./cmd/derived-census -check    # fails on a newly silent rule or a baseline that does not reproduce
go run -C tools ./cmd/derived-census -update   # re-records internal/semantic/metamodel/derived_census_{baseline.json,records.tsv}
```

`-roots examples,testdata` restricts a run to named roots (never with `-update`); `-exporter`,
`-out` and `-timeout` override the launcher, the output directory and the per-root time allowed to
the pilot (`-timeout 0` sets no limit). A run writes `derived-census.json` (the baseline's shape),
`derived-census-inputs.tsv` (the digest of each owned input file it measured: under `-roots` the named roots' and
the libraries' files only, where the JSON's `provenance.inputs` still names every input) and `derived-census.txt` (the
roots, the classes and every silent rule with its counts).

**Without the exporter.** Our side needs no Java, and the pilot's column changes only when the
pin, the bridge or a corpus does. When `build/pilot-json-exporter/export-json` is absent the run
re-measures our side and takes the pilot column from the committed baseline, root by root, saying
so; `-require-exporter` makes the absence a failure instead. A root the baseline does not record
then has an empty pilot column, which no rule can be silent against.

**When the exporter does not run.** The launcher exits 78 when it cannot start the bridge (no Java 21,
pinned jar or library) and the bridge exits 1 when it failed on some files, as in the
[API-JSON differential](api-json-differential.md). The census refuses a run in which the bridge did
not run (status 78, or status 1 with an `Error:` line or no document written), and `-check` and
`-update` refuse a run in which the pilot failed on every file of a root, naming
`./scripts/download-pilot-json-exporter.sh`.

**Re-recording.** The baseline moves whenever a rule, a fixture under a root, the standard library,
the pin or the bridge does. It records the inputs the pilot's column depends on by digest, and
`-check` digests the checkout's and names the one that moved before holding the counts to it. The
`provenance` block states the pin, the bridge and one digest for each pinned root, which move only
with the pin. The inputs this repository owns (`tests/testdata`, `examples/`, the probes, the
handbook's examples and the libraries) are recorded file by file in `derived_census_inputs.tsv`
beside the baseline, and the baseline carries no recording date: two branches that each edit a
model of ours and re-record move different lines, where one digest per input and the date were
lines both rewrote, so the second to land had to merge and re-record. `pilotRecords` is stated per
root for the same reason: two branches whose edits move the pilot's column in different roots
rewrite different lines, and two that move the pilot's column of one root rewrite one line the
merge driver merges (below). Two branches that edit the same file or files on neighbouring lines
still meet there. This repository's own rules are not digested (a branch would move
the baseline without moving a count), so a rule change is caught where it moves a count or the
`silent` list, and nowhere else. To re-record:

1. provision the exporter and the downloaded roots (above), so the pilot column is re-exported
   rather than carried over;
2. `go run -C tools ./cmd/derived-census -update`;
3. read the movement in `git diff internal/semantic/metamodel/derived_census_baseline.json` —
   every rule whose `ours` counts moved, and the `silent` list — and adjudicate it in the pull
   request: a rule leaving `silent` is the fix the change made, one joining it is a regression the
   gate exists to refuse;
4. `go run -C tools ./cmd/derived-census -check` reproduces the recorded baseline.

### Our side alone: `-recorded-pilot`

The pilot's column moves only with the pin, the bridge, a root or a library, never with this
repository's rules, and re-exporting it is what makes a run take a quarter of an hour. With
`-recorded-pilot` a run measures our side and takes the pilot's column from the committed records,
though the exporter is present:

```bash
go run -C tools ./cmd/derived-census -check -recorded-pilot    # what a pull request's CI runs: no Java, under a minute
go run -C tools ./cmd/derived-census -update -recorded-pilot   # re-records our columns; the pilot's stay as recorded
```

Every cell stays pinned. Our four columns are compared record by record; the pilot's five are held
with each root's pilot totals by that root's `pilotRecords` digest in the baseline, so one moved by anything but
a re-export (an edit, a bad merge) no longer reproduces; the provenance still names a moved pin, bridge, root or library, which
`-recorded-pilot` cannot answer and refuses, as it refuses a rule the recorded column does not
hold. The nightly oracle-reproduction workflow runs `-check -require-exporter`, which re-exports
the pilot's column and holds the committed records to it.

The records are written root by root, each root's under a line naming it, so two branches that
each edit a model under a different root rewrite no neighbouring lines and merge as plain text, which
is how GitHub's merge queue merges them; two that move the same root's counts on neighbouring lines
need the driver. The records and the baseline merge cell by cell rather than line by line (`.gitattributes`,
`tools/oracle/cellmerge`; run `./scripts/install-baseline-merge-driver.sh` once per clone): a count
one branch moved takes that branch's value and one both moved takes the sum of the two movements.
A merged file is the measurement only once `-check -recorded-pilot` reproduces it; when it does
not, `-update -recorded-pilot` re-records it without the pilot; a digest two branches did rewrite
differently is a conflict, not a merge, unless it is a `pilotRecords`. It re-records our columns only: where a root's pilot column no longer matches
its `pilotRecords`, it refuses, and the column is re-recorded by `-update` with the exporter.

**The `pilotRecords` digest merges.** It is written `xor-sha256:` and is the XOR of one SHA-256 per
line of the root's pilot column (its pilot totals, and each rule's five pilot counts), so the driver
states the column two branches wrote apart as base ^ ours ^ theirs with no access to the records:
two pull requests that each add rules to a root, or move different rules' pilot counts, merge and
`-check -recorded-pilot` reproduces the result with no re-record. The merged digest reproduces only
when every line of the merged column is a line one side's export wrote: where both branches moved
one pilot cell (the merge sums the movements, which no export measured), or wrote one line alike
beside lines they wrote apart (both digests hold it and the XOR drops it), or an edit moved a cell
or a total, `-check -recorded-pilot` and `-update -recorded-pilot` refuse the column and `-update`
with the exporter re-records it.

The digest pins the lines, not the files they were exported over; those are held by
`derived_census_inputs.tsv`, which merges file by file. A line one branch exported therefore merges
with the other branch's edit to a model of the same root, and is held to the merged inputs by the
nightly `-check -require-exporter`, not by the pull request's check.

A baseline recorded before this scheme states `sha256:` digests, one hash over the whole column,
which no merge restates. `go run -C tools ./cmd/derived-census -restate` rewrites them in place
without the pilot, each only once the recorded column verifies the digest it replaces and the
recorded inputs are the checkout's, and `-check` and `-update -recorded-pilot` refuse an
unrestated baseline by naming it.

A branch cut before the scheme that re-exported no root takes `develop`'s digests in the merge. One
that re-exported a root shares with `develop` an ancestor that states the former scheme, so the
driver leaves that root's digest in conflict, whether the branch restated first or not. Run in that
merge while the baseline is still unmerged, `-restate` reads the baseline and records of the ancestor and of both sides from git,
restates each digest of the former scheme once that commit's own column verifies it, and writes the
driver's merge of the three: `git add` the baseline, and `-check -recorded-pilot` reproduces it with
no re-export, under the same conditions as any merged digest.

`TestDerivedCensusBaselineKeysServedRules` (`internal/semantic/metamodel`) holds the committed
baseline to `rules.go` without corpora or Java: every rule it counts is served and its served total
is the registry's, so a rule added or withdrawn re-records the census.

## Counting

**Roots.** The corpus roots of the [pilot differential](pilot-differential.md) (`tools/referee/diff`)
plus the handbook's worked examples, as the API-JSON differential measures them: the training
examples, the three pilot corpora, the specification examples, `tests/testdata`, the repository's
own `examples/` (its downloaded roots excepted), the differential's probes and `docs/manual/examples`.
A root absent from the checkout is left out of the run and of the provenance; the provenance of a
baseline recorded with every root present therefore does not reproduce on a checkout without them,
and `-check` says which input is missing.

**Our side.** Each root's files are analyzed as one model, so a cross-file import resolves as the
pilot resolves it. From each document root the walk follows `Element::ownedRelationship` and
`Relationship::ownedRelatedElement` as the semantic model states them, which is the same walk the
graph-versus-symbol differential takes. For an element of metaclass *M*, every served rule whose
defining class *M* specializes is read once through `PropertyReadOnlyUncached`: a declined read is
*not derived*, a null or an empty sequence is *empty*, anything else is *a value*. A boolean
`false` is a value.

**The pilot's side.** The bridge writes, per input file, every element the pilot's traversal
reaches with the derived properties the API serializes. An element flagged `isLibraryElement` is
not the file's and is left out, as our walk never reaches a library element. For every other
element the same conformance test applies, from the standard library's metaclass declarations, and
a property **absent** from the payload is *not derived*, one written `null` or `[]` is *empty*,
anything else is *a value*.

**Pilot-nondeterministic cells.** Where the API-JSON referee declares a (metaclass, property) pair
pilot-nondeterministic (`tools/referee/apijson/nondeterminism.go`, the one list both tools read),
the pilot's side counts the carrier as *nondeterministic* instead, whatever the export states. The
declared pair is `FeatureChainExpression::featuringType`: the pilot fills it in transformation
order, so three expressions of the pilot corpora had a value under one JVM and none under another,
and a count of values there recorded the Java that ran the export rather than the model. Scored
apart, the records are the same under either. Our side is counted as everywhere else.

**The declared JVM.** `scripts/pilot-pin.sh` declares the Java feature release the pilot's column
is recorded under (`PILOT_JAVA`, the one the workflows install) and the baseline states it as
`provenance.pilotJava`. `-update` refuses to record under any other, `-check` fails on a baseline
whose `pilotJava` is not the declared one, and a run that only compares under another JVM says so
before it exports, so an undeclared JVM dependence is named where it appears.

**Implied relationships — carriers on both sides.** The pilot materializes the relationships it
implies (the implicit specializations, typings and subsettings `isImpliedIncluded` controls) as
elements only when asked to, and the bridge asks: it runs the transformation adding them, as the
[API-JSON differential](api-json-differential.md) needs to compare them, so the pilot's column
holds them and the features and memberships the pilot keeps for them. The semantic model
synthesizes the relationships it implies and our walk visits them like the stated ones, because the
rules apply to them too and a reader of `GetElementProperties` is handed them. Each root's `implied`
and `pilotImplied` counts record how many each side flags `isImplied`; the pilot leaves some of the
relationships its transformation generates unflagged, so its count is a lower bound. No detector
compares the two populations, and the gate reads only whether a rule answers anywhere, which a
population difference cannot turn into a failure. The census the gate grew out of excluded implied
relationships from its walk, and the bridge left the pilot's out until the differential compared
them; this one keeps and counts them on both sides.

Re-recording with the bridge adding them moved the pilot's column alone: none of our figures
changed, no rule began or stopped answering on either side, the pilot's elements roughly tripled
or quadrupled in every root, and 23 rule-and-root lines appeared for metaclasses only the pilot's
implied relationships carry there (`TypeFeaturing::owningFeatureOfType`, `CrossSubsetting`'s two
rules and, in `probes`, the `Connector`, `FeatureTyping`, `ReferenceSubsetting` and
`FeatureChaining` rules).

**What the counts are not.** Carriers are not matched element to element across the two sides —
the two populations differ by which relationships each side implies and by what each side represents — so a
rule's `ours` and `pilot` rows are two scorecards over two populations of the same files, and the
gate compares only *answers somewhere* against *answers nowhere*. Property-by-property agreement is
the [API-JSON differential](api-json-differential.md)'s measurement.

## Results (pilot `2026-09`)

The baseline recorded on the pinned pilot over 935 files, every root present (38 of the
`spec-examples` files are rejected). The figures below are that recording, not the current baseline —
`internal/semantic/metamodel/derived_census_baseline.json` (the provenance and each root's figures)
with `derived_census_records.tsv` beside it (one line per rule and root, root by root and by rule
within a root, so two branches moving different rules or different roots merge without a conflict;
the totals are derived on read) and
`derived_census_inputs.tsv` (one line per file of our own inputs) is, and
`build/derived-census/derived-census.txt` renders a run.

| Root | Files | Elements (implied) | Pilot elements (copies dropped, files failed) |
|---|---:|---:|---:|
| `training` | 100 | 11093 (6419) | 11906 (5797, 0) |
| `pilot-examples` | 99 | 39101 (22833) | 40642 (10940, 3) |
| `pilot-validation` | 56 | 13618 (7933) | 14222 (3066, 0) |
| `kerml-examples` | 58 | 8331 (5037) | 8762 (1105, 0) |
| `spec-examples` | 511 | 11636 (6630) | 12233 (37, 52) |
| `testdata` | 40 | 2079 (1143) | 2284 (52, 4) |
| `examples` | 56 | 46437 (26750) | 50715 (76235, 0) |
| `probes` | 4 | 45 (26) | 53 (0, 0) |
| `manual-examples` | 11 | 8390 (4803) | 9379 (0, 0) |

Of the 293 served rules, **287 answer a value** on at least one element, **5 are empty
everywhere** they apply and **1 is never derived**; every rule applies to some element, and the pilot
answers a value for 289. **5 rules are silent** — ours never a value, the pilot a value somewhere:

| Silent rule | Ours: empty / not derived / carriers | Pilot: values / carriers |
|---|---:|---:|
| `Namespace::importedMembership` | 57636 / 672 / 58308 | 634 / 63157 |
| `PortConjugation::originalPortDefinition` | 0 / 134 / 134 | 127 / 127 |
| `RequirementDefinition::text` | 71 / 66 / 137 | 66 / 134 |
| `RequirementUsage::text` | 402 / 104 / 506 | 103 / 492 |
| `Usage::nestedViewpoint` | 17706 / 0 / 17706 | 1 / 18777 |

`ConjugatedPortTyping::conjugatedPortDefinition` left the list when the Structure began deriving it
as the typing's target rather than as the owner a `PortConjugation` has: it answers 61 of its 64
carriers, the three it declines typing a port by the conjugate of a port definition the fragment
never declares (`port p : ~Pd;`), which the pilot still answers.

Three of the seventeen are one derivation stated three ways (`TransitionUsage::source`, `::target`
and `::succession`; `Flow::flowEnd`, `::sourceOutputFeature` and `::targetInputFeature`). The rules
counted *not derived* are declined on every carrier with a reason `Explain` reports —
`Import::importedElement` because the evaluator reads the import's syntax node, which a
symbol-backed element does not carry; the rest answer an empty collection.

The rules the issue's census named, read through the symbol-backed Structure, are not silent but
answer on a fraction of their carriers. `SendActionUsage::payloadArgument` applies to no element on
our side: the symbol-backed structure classifies the `send` actions of these corpora as
`ActionUsage`.

| Rule | Ours: value / empty / not derived / carriers | Pilot: value / empty / not derived / carriers |
|---|---:|---:|
| `Function::result` | 458 / 0 / 8 / 466 | 466 / 0 / 0 / 466 |
| `Expression::result` | 8582 / 0 / 5317 / 13899 | 13654 / 0 / 0 / 13654 |
| `Behavior::step` | 739 / 43 / 10 / 792 | 790 / 0 / 0 / 790 |
| `Import::importedElement` | 1191 / 0 / 65 / 1256 | 1193 / 0 / 9 / 1202 |
| `Connector::association` | 953 / 773 / 22 / 1748 | 1741 / 0 / 0 / 1741 |
| `InstantiationExpression::instantiatedType` | 1684 / 0 / 2212 / 3896 | 3764 / 0 / 0 / 3764 |
| `Feature::ownedTypeFeaturing` | 80 / 53736 / 0 / 53816 | 78 / 57326 / 0 / 57404 |
| `Usage::isReference` | 17706 / 0 / 0 / 17706 | 18777 / 0 / 0 / 18777 |
| `Step::behavior` | 3082 / 13128 / 121 / 16331 | 16083 / 66 / 0 / 16149 |
| `Expression::function` | 1628 / 12108 / 163 / 13899 | 13654 / 0 / 0 / 13654 |
| `SendActionUsage::payloadArgument` | 64 / 3 / 0 / 67 | 55 / 0 / 1 / 56 |
| `Type::endFeature` | 1992 / 54187 / 763 / 56942 | 2440 / 58506 / 0 / 60946 |

The pilot's `Feature::ownedTypeFeaturing` is empty on all but 72 of its carriers as well: the
property holds the `TypeFeaturing` relationships a feature *owns*, which only a `featured by`
clause states.

## Movement at pilot `2026-09.1`

The re-pin from `2026-09` to `2026-09.1` moves only the pilot's columns. `2026-09.1` stops the
implied-relationship builders from adopting an unresolved proxy as an owned element, so the
exporter no longer fails on a file with an unresolved cross-file name: the files it failed on go
from 3, 52 and 4 to **0** on `pilot-examples`, `spec-examples` and `testdata`, and those roots'
pilot element counts rise to 40861 (10940 copies dropped), 15900 (40) and 2448 (169). The other
six roots are unchanged. In `derived_census_records.tsv` the pilot's figures move on 608 rule-root
lines, all in those three roots; ours move on none, the set of silent rules is the same, and the
rules answering a value on each side are the same 276 and 289.

## Movement at pilot `2026-10`

The re-pin from `2026-09.1` to `2026-10` moves only the pilot's columns, by implied `Subsetting`
relationships: the pilot's export holds one fewer on `kerml-examples` (23089 elements, 9384
implied) and on `spec-examples` (43553, 17040), and three more on `examples` (278533, 118241). The
other six roots are unchanged and the exporter still fails on no file. In
`derived_census_records.tsv` the pilot's figures move on 66 rule-root lines, the 22 `Element`,
`Relationship`, `Specialization::owningType` and `Subsetting::owningFeature` rules of each of
those three roots, each by the same one or three carriers; ours move on none, the set of silent
rules is the same four, and the served rules answering a value are 317 for us and 316 for the pilot
as before.
