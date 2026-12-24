# RDF Corpus Round-Trip Gate

## Overview

**Corpus:** every `.sysml` and `.kerml` under `examples/` — the committed models, the OMG training
corpus (`./scripts/download-training-examples.sh` → `examples/sysml-v2-training`), the three
OMG pilot corpora (`./scripts/download-pilot-corpora.sh` → `examples/pilot-corpora/*`), all at the
pin in `scripts/pilot-pin.sh`, and the textual examples of the two specifications
(`./scripts/download-spec-examples.sh` → `examples/spec-examples/*`, see
[spec-examples.md](spec-examples.md)).

| Root | Files |
|---|---|
| `committed` (everything under `examples/` outside the downloaded roots) | 52 |
| `sysml-v2-training` | 100 |
| `pilot-corpora/kerml-examples` | 58 |
| `pilot-corpora/sysml-examples` | 99 |
| `pilot-corpora/sysml-validation` | 56 |
| `spec-examples/kerml` | 170 |
| `spec-examples/sysml` | 341 |
| **total** | **876** |

**Gate:** `TestExamplesSweepCommitted` and `TestExamplesSweepCorpora` in `tests/corpus/examples_sweep_test.go` between them load each file once (the
verdicts and expectation files are `tests/corpus/roundtrip_test.go`'s) and convert it
notation → Turtle (hop 1) → notation → Turtle (hop 2) and record one verdict per file in
`tests/corpus/testdata/corpus_roundtrip_expected.txt`, so a file whose verdict moves in
either direction, or that appears or disappears, fails the test
**Regenerate:** `go test ./tests/corpus -run TestExamplesSweep -update-corpus-roundtrip`
**Required in CI:** `OPENSYSML_REQUIRE_TRAINING_CORPUS=1`, `OPENSYSML_REQUIRE_PILOT_CORPORA=1` and
`OPENSYSML_REQUIRE_SPEC_EXAMPLES=1` in both `.circleci/config.yml` and `.github/workflows/pr.yml`, under which an absent or empty
downloaded root fails instead of skipping. Both configurations also run the gate on its own so
its summary line is legible in the log and a skip cannot pass.
**Subset:** under `OPENSYSML_CORPUS_SUBSET=construct-cover` both gates visit only the files of
`tests/corpus/testdata/construct_cover.txt` and check their verdicts against the expectation,
leaving the unvisited lines unchecked and printing `RATCHET INCOMPLETE: … left N of M recorded
files unchecked` to say so; the recorders refuse to run under it. See
[construct-cover-subset.md](construct-cover-subset.md).

## Why

The fixture round-trip tests in `tests/export/export_test.go` (`TestRoundTripIsLossless`,
`TestGoldenConversions` and the per-construct tests) assert byte-stability over a few dozen
authored models, and they pass. The example corpus is an order of magnitude larger and is not
clean under the mapping: some files are refused, some cannot be written back, and some come back
as a different graph. Those defects are documented one by one in
[rdf-mapping.md § Limitations](../reference/rdf-mapping.md#limitations), but nothing measured them
together, so a writer or encoder change could move a file from one verdict to another without
any test noticing. This gate is that measurement, pinned per file.

## Verdicts

Each file gets exactly one of:

| Verdict | Meaning |
|---|---|
| `stable` | Hop 2 is byte-identical to hop 1. |
| `whitespace-only` | The two Turtle documents differ as bytes, but their triple sets are equal once the whitespace inside every `sysx:sourceText` literal is collapsed to single spaces and the source positions (`sysx:sourceLine`, `sysx:sourceColumn`, `sysx:sourceEndLine`, `sysx:sourceEndColumn`) are set aside. This is the shape of the mapping's known instability: the writer re-indents a body, and the text the encoder records for it changes with the indentation; a file whose rendering drops a leading blank line moves every position by a line. |
| `graph-diff` | The triple sets differ beyond `sysx:sourceText` whitespace: hop 2 gained, lost or changed a triple. |
| `unwritable` | Hop 1 succeeded but Turtle → notation was refused. |
| `unparseable` | The notation written back was refused on its way to Turtle again. |
| `refused:<class>` | Notation → Turtle was refused on the first hop. `<class>` is the kind of construct the refusal names (`feature-declaration`, `event-declaration`, `succession`, `operator-expr`, `duplicate-declaration`, …), derived from `export.UnsupportedError.What` with its location and identifiers removed so the class is the same wherever in the file the construct sits; `syntax` for source that does not parse; `error` for anything else. |

The comparison is over triple sets, not bytes, so the order in which triples are written is never
a difference, and only `sysx:sourceText` is normalised: whitespace anywhere else, a datatype, a
language tag or a missing triple is a `graph-diff`.

## Baseline

Recorded against the corpus above, reproduced byte-identically on a second run:

| Verdict | Files |
|---|---|
| `stable` | 831 |
| `whitespace-only` | 7 |
| `graph-diff` | 0 |
| `unwritable` | 0 |
| `unparseable` | 0 |
| `refused:syntax` | 38 |
| **total** | **876** |

The 38 `refused:syntax` files are specification examples (29 SysML, 9 KerML) that do not parse on
their own — a fragment the text prints without the lines that would complete it — so hop 1 stops
at the parser, which is the only refusal left. Every one of the other 838 files converts to
Turtle and comes back: 831 byte-identical, and seven differing only in normalized source-text
whitespace. The decoder writes each file back from the `sysx:sourceText` it carries (see [What
the gate does not do](#what-the-gate-does-not-do)). The per-file ratchet records the seven
whitespace-only results separately; no file is graph-different, unwritable or unparseable.

The last `unwritable` file was SysML 8.4.12.1 example 3, `port p2 : ~Pd subsets
Parts::Part::ownedPorts;`: the decoder measured every relationship element the port owns against
its `sysx:conjugatedTyping` flag, so the explicit `Subsetting` was refused as a disagreement about
whether the type is written `~Pd`. The flag qualifies the typing alone; only a `FeatureTyping` or
`ConjugatedPortTyping` that contradicts it is refused now.

The last 40 refusals were one family: a synonym, portion, event or assertion keyword on a
declaration with no name of its own (`feature :>> x;`, `event m.start;`, `snapshot :>> start { … }`,
`assert c { … }`), which the encoder refused rather than let come back as the canonical keyword —
23 `feature-declaration`, 10 `event-declaration`, 3 each of `snapshot-declaration` and
`assert-declaration`, and 1 `timeslice-declaration`. Those declarations are now carried
structurally ([rdf-mapping.md § What each element
carries](../reference/rdf-mapping.md#what-each-element-carries)): the portion as
`sysml:portionKind`, the event and the assertion as `sysml:EventOccurrenceUsage` and
`sysml:AssertConstraintUsage` with the occurrence or constraint they name as `sysml:references`,
and KerML's `feature` as `sysx:declaredKeyword`, on anonymous and named declarations alike. All 40
moved to `stable`; none hid a second refusal behind the first. Seven of them do still stop on
the graph-only trip — `sysx:sourceText` stripped, the notation written from the structure alone —
at constructs the decoder does not yet write back and that stop on `main` in a file without any
anonymous keyword: a `message m of T;` head with no `sysx:endForm` (`Interaction
Example-2.sysml`, `17b-Sequence-Modeling.sysml`, `AHFSequences.sysml`), a `disjoint a from b;`
statement (`parser_features_demo_declarations.kerml`), a succession whose ends are body members
(`Simple Tests/Connectors.kerml`), and an invocation expression (`Simple
Tests/Expressions.kerml`, `SimpleVehicleModel.sysml`); one more, `TimeVaryingFeatures.kerml`,
comes back from the graph alone with a `featured by` name the second conversion no longer
resolves, which a named feature reproduces on `main`. An `accept after 1 [s]` written as an
action-body member rather than a transition trigger stops the same way
(`runtime-showcase/spacecraft-comms.sysml`): its time expression is carried as source text
alone, with no expression tree to write it back from. The gate measures the source-backed trip,
where all of these are `stable`; the graph-only shapes are the open items in
[rdf-mapping.md § Limitations](../reference/rdf-mapping.md#limitations).

Three files were once refused as a `duplicate-declaration` because the parser read the anonymous
binary connector `connector a to b;` as a connector *named* `a`; they convert now that the ends are
read as ends. The ends themselves — bare, behind a multiplicity, or named ahead of the feature they
reference (`connector a ::> a.x to b;`, carried as `sysx:endName`) — are structure the decoder
writes back without the source text
([rdf-mapping.md § End-binding heads](../reference/rdf-mapping.md#end-binding-heads)). No file is
refused for an expression any longer: a body's result expression is mapped
([rdf-mapping.md § Result expressions](../reference/rdf-mapping.md#result-expressions)), which
took the 13 files refused for one from `refused` to `stable` (12) or, for `Simple
Tests/Expressions.kerml`, to the anonymous `feature` refusal that has since been lifted, and the
one `unwritable` file (`ExtendedOccurrences.kerml`) with it.

Before metadata annotations were carried structurally, 285 files converted and 60 were refused,
19 of them `prefix-metadata`; of those 19, 17 now convert and 2 fall to the `feature-declaration`
and `event-declaration` refusals the metadata refusal had hidden. A 20th file, refused as a
`duplicate-declaration` because the parser had read `metadata M about x;` as a usage *named* `M`,
converts now that it is read as typed by `M`.

One of the refusals was a `stable` verdict while the body of an end-binding usage
(`connector = c2 { end feature references a; }`) travelled inside the head's `sysx:sourceText`:
`Simple Tests/Connectors.kerml`. Such a body is now mapped as members (see
[rdf-mapping.md § End-binding heads](../reference/rdf-mapping.md#end-binding-heads)), so the file
meets the mapping's standing refusal of an anonymous `feature` declaration — the refusal the same
member draws in any other body. The refusal is the honest verdict; the earlier one measured text,
not structure. `Cause and Effect Examples/CauseAndEffectExample.sysml`, whose `#causation connect b
to d { @CausationMetadata { … } }` body is a metadata annotation with a body, converts and comes
back `stable` now that such bodies are carried as members.

## Policy

This is a **per-file ratchet**, like the [pilot corpora gate](pilot-corpora.md), not an assertion
that the corpus round trips. The mapping is experimental and the corpus is not clean under it, so
there is nothing to assert yet; the verdicts are pinned instead, and every movement has to be
adjudicated:

- A verdict that improves (`graph-diff` → `stable`, `refused:…` → `whitespace-only`) fails the
  gate too. Regenerate the expectation file in the PR that made the improvement and review the
  diff: it should move only the files the change was meant to move, in the direction it was meant
  to move them.
- A verdict that regresses fails the gate and must be fixed at its root, not re-baselined. The
  update flag rewrites the whole file, so a regression can only be recorded by a PR whose diff
  shows it; review the movement, not the summary count.
- The header records the file count of each root, so a root whose count differs from the header
  is a provisioning question — a stale or partial download — before it is a behaviour question.

## The API element form

The same verdicts and policy run over the API's JSON element form on the same load of each file
(`api-json`, [rdf-mapping.md § The API element form](../reference/rdf-mapping.md#the-api-element-form)):
`TestExamplesSweep` converts each file notation → `api-json` (hop 1) → notation →
`api-json` (hop 2) and pins the verdict in `tests/corpus/testdata/api_json_roundtrip_expected.txt`.
`whitespace-only` compares the two JSON documents as the graphs `export.ReadAPIJSON` reads them
to, under the same `sysx:sourceText` normalisation.

**Regenerate:** `go test ./tests/corpus -run TestExamplesSweep -update-api-json-roundtrip`
**Required in CI:** the same two variables, in the same step as the Turtle gate.

| Verdict | Files |
|---|---|
| `stable` | 831 |
| `whitespace-only` | 7 |
| `refused:syntax` | 38 |
| every other verdict | 0 |
| **total** | **876** |

The two forms are one graph, so a file's two verdicts should agree, and they do for every file.
`Vehicle Example/Annex_A_VehicleViews.sysml` and `Vehicle Example/SysML v2 Spec Annex A
SimpleVehicleModel.sysml` once differed: they spell a real as `.1` and `.6`, which Turtle carries
as written and JSON cannot spell, so the element form carried `0.1` and `0.6` and hop 2's
`sysx:sourceText` differed from hop 1's; both files are `stable` now. A file whose element-form
verdict is worse than its Turtle verdict is a defect in `export/api_json_out.go` or
`export/api_json_in.go`, to be fixed at its root.

## Reading the element form without `sysx:` keys

`ParseFile` and `ParseSources` read a model a client sends as `api-json` or Turtle
(`parse_graph_formats`), and a graph another tool wrote holds no `sysx:sourceText` for the decoder
to write notation from. The two round trips above therefore say nothing about such a graph: they
start from OpenSysML's own output, which carries the source text. The read-back gate is the one
that does. On the same load of each file it writes the interchange form (`-interchange`, the
normative schema's properties and no `sysx:` key), reads that back through
`convert.ModelNotation`, as the service does, and converts the notation it wrote to the
interchange form again. The verdict is pinned in
`tests/corpus/testdata/api_json_readback_expected.txt`.

**Regenerate:** `go test ./tests/corpus -run TestExamplesSweep -update-api-json-readback`
**Required in CI:** the same two variables, in the same step as the other two gates.

| Verdict | Meaning | Files |
|---|---|---|
| `stable` | hop 2 is byte-identical to hop 1 | 219 |
| `graph-diff` | the model read back states something else | 153 |
| `unwritable` | the reader refused the graph: it could not write its notation | 499 |
| `unparseable` | the notation the reader wrote no longer converts | 1 |
| `refused:syntax` | notation → the interchange form refused, as in the other gates | 37 |
| **total** | | **909** |

Every verdict but `stable` and the shared `refused:syntax` is a defect in
`export/api_json_in.go` or the decoder: the reader refuses or misreads a graph the schema
admits. The file pins each one under the policy above, so a change that makes a file worse fails the
gate and a fix is recorded as a movement toward `stable`. A model that is `unwritable` here is refused by `ParseFile`
with `INVALID_ARGUMENT` when it arrives without `sysx:` keys.

### Models that import from a sibling file

The read-back gate converts each file alone. A model that imports from another file of its
directory then names an element the graph does not hold, and the interchange form has no place
for a name where the schema asks for a reference, so the reader refuses the import. That refusal
measures the gate's shape, not the reader: a project's graph reaches a reader whole.

`TestExamplesProjectReadBack` therefore measures each directory of two or more models committed
under `examples/` as one model: the directory's files converted together to the interchange
form, read back through `convert.ModelNotation`, and the notation converted to the interchange
form again. Its verdicts are the read-back gate's, one per directory, pinned in
`tests/corpus/testdata/api_json_project_readback_expected.txt` under the same policy.

**Regenerate:** `go test ./tests/corpus -run TestExamplesProjectReadBack -update-api-json-project-readback`

## What the gate does not do

- **It does not say the recorded verdicts are right.** A `stable` file's graph may still be a
  poor mapping of the model, and a `refused` file's refusal may be a defect. Correctness is the
  fixture tests' job; this gate measures whether the second hop reproduces the first.
- **It does not exercise the structural predicates on their own.** Every node carries
  `sysx:sourceText`, and the decoder writes notation from it while it still states the graph, so a
  `stable` verdict here does not prove the graph could be written back without the text. That is what the
  `sysx:sourceText`-stripping tests in `export_test.go` are for; see
  `.agents/skills/testing-rdf-roundtrip/SKILL.md`.
- **The ratchets are not checked when a downloaded corpus is absent**, except in CI, where the
  require variables make absence a failure. Locally the absence is announced with a `GATE NOT RUN`
  banner on stderr and the fetch command to run; the sweep's other properties still run over the
  models present.
