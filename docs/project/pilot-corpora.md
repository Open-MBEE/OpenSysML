# Pilot Corpora Gate

## Overview

**Corpora:** the three pinned OMG pilot corpora, fetched by `./scripts/download-pilot-corpora.sh`
at release `2026-10`, commit `82d26f18a72569263f1971e1156c0f5f100e0b05` (`scripts/pilot-pin.sh`)

`scripts/check-upstream-drift.sh` (the weekly `Upstream drift` workflow) reports when either upstream repository publishes a release newer than this pin, when the pinned tag moves, whether the newest release changed the specification PDFs whose clause numbers [spec-compliance.md](https://runtime.opensysml.org/project/spec-compliance/) cites, and when the OMG specification pages list a version it has not recorded. It re-pins nothing: a failing run is the cue to move the pin here deliberately and re-run the downloads and gates below.

| Root | Directory | Files |
|---|---|---|
| `sysml-examples` | `examples/pilot-corpora/sysml-examples` | 99 `.sysml` |
| `sysml-validation` | `examples/pilot-corpora/sysml-validation` | 56 `.sysml` |
| `kerml-examples` | `examples/pilot-corpora/kerml-examples` | 58 `.kerml` |

**Gate:** `TestPilotCorporaDiagnostics` in `tests/corpus/pilot_corpora_test.go` records
every file's diagnostic count in `tests/corpus/testdata/pilot_corpora_expected.txt`, so a
count going up, a count going down, a file that becomes clean and a file that starts reporting all
fail the test
**Regenerate:** `go test ./tests/corpus -run TestPilotCorporaDiagnostics -update-pilot-corpora`
**Required in CI:** `OPENSYSML_REQUIRE_PILOT_CORPORA=1` in both `.circleci/config.yml` and
`.github/workflows/pr.yml`, under which an absent or empty corpus fails instead of skipping

## One mechanism, two policies

All four OMG model roots — these three plus the training corpus in
`examples/sysml-v2-training` — come from the same pinned pilot release and share one gate
mechanism in `tests/corpus/corpus_gate_test.go`: one walker, one whole-root loader, one
`GATE NOT RUN` skip banner, one expectation-file format, one cache-independence test
(`TestCorpusGatesCacheStateIndependent`, which covers all four roots), and one downloader
(`pilot_fetch_subtrees` in `scripts/pilot-pin.sh`, called with one entry by
`download-training-examples.sh` and three by `download-pilot-corpora.sh`). The downloader clones
the release tag and refuses it unless it resolves to the pinned commit, and stamps each root with
the tag, commit and repository it came from (`.pilot-pin`); a root stamped with another pin, or
not stamped at all, is re-fetched on the next run. It never reports success over nothing: a
subtree holding no file of the kinds asked for fails the run and installs none of its targets, and
a root already stamped at the current pin but holding no such file is re-fetched rather than
left alone, so a gate cannot be run against a stamped, empty directory. Nor against a partial or
altered one: `scripts/pilot-manifests.sha256` pins, per subtree and commit, the SHA-256 of a manifest
of every file's digest, a root already at the current pin is checked against it on every run (a
restored CI cache included) and re-fetched when it differs, and a fresh fetch that differs fails.
A root holding a link, or a file that cannot be hashed, is refused the same way, since what a link points at is never pinned.
Re-pin the lines with the commits; a fetch of a subtree with no line prints it. `scripts/pilot-pin-test.sh`
exercises these paths against a throwaway release repository, without the network, and CI runs
it before it fetches any corpus. The ratchet's header records the file count of
each root, so a root whose count differs from the header is a provisioning question — a stale or
partial copy — before it is a behaviour question; see [pilot-differential.md](pilot-differential.md).

The two *policies* over that mechanism deliberately differ:

- **Training asserts.** The reference validates all 100 files of `sysml/src/training` clean; our
  `TestTrainingExamplesSemanticErrors` gate asserts that none reports a semantic error.
  `action-step-multiplicity` separately warns on `takePhoto[*]` because its count is not fixed; the
  warning is intentionally outside this error-only gate. `training_examples_expected.txt` records
  the corpus size and nothing else, and a reporting file fails the gate instead of being recorded.
  `-update-training` refuses to write a per-file count, so the assertion cannot be ratcheted into a
  baseline by a future PR with a plausible-sounding justification.
- **The other three ratchet.** They are not clean under our implementation (109, 10 and 72 files'
  worth of diagnostics the reference does not report, per `tools/referee/diff`), so there is nothing to
  assert yet; the per-file counts are pinned instead, and every movement in either direction has to
  be adjudicated.

Do not "simplify" the training gate into the ratchet: an absolute gate that can be re-baselined is
not an absolute gate. The scopes also differ on purpose — training counts `SeverityError` over
`.sysml` only, the corpora count every severity over `.sysml` and `.kerml`. The narrower training
scope is deliberate: an execution-scope warning is not a semantic error or a reason to weaken the
assertion.

The two require-env vars stay separate (`OPENSYSML_REQUIRE_TRAINING_CORPUS`,
`OPENSYSML_REQUIRE_PILOT_CORPORA`), because the two corpora are fetched, cached and run
independently in both CI configurations: one absent corpus must fail its own gate, not silently
un-gate the other.

## What the gate does not do

- **It is not a conformance claim.** The counts are *our* verdicts on those 212 files, recorded as
  measured. Many of them are diagnostics the reference implementation does not report; the starting
  baseline is where the implementation actually is, not where it should be.
- **It is not a comparison against the reference implementation.** That is
  [pilot-differential.md](pilot-differential.md) (`go run -C tools ./cmd/pilot-diff`), which needs the pinned
  Java validators, is advisory, and is deliberately not wired into CI. This gate needs no validator:
  it is pure Go and runs in seconds, which is why it can gate every PR.
- **It does not adjudicate.** Like the [training-examples](training-examples.md) gate, the
  expectation file is a snapshot, so `-update-pilot-corpora` re-baselines a regression as quietly as
  it records a fix. Every count that moves must be judged against the OMG model that produced it
  before the new number is committed; a file going clean is only an improvement if the references it
  used to report now resolve, since a file also goes clean when a construct stops being checked.

## How the counts are measured

- Every file of a root is opened into one workspace **before** any diagnostic is read, because the
  corpora import across files: diagnosing a file while later ones are unopened would measure the
  alphabetical order of the corpus rather than the implementation. This is what the training gate
  and `tools/referee/diff` both do.
- Each root is loaded as one batch per language, mirroring `tools/referee/diff`, where a KerML file and
  a SysML file do not share a resource set.
- Diagnostics of **every** severity are counted, not errors alone, so a warning that appears or
  disappears is a movement the gate reports. Only the count is recorded, so a diagnostic that merely
  changes severity leaves the count untouched and passes. Paths are recorded relative to their root,
  so the file is machine-independent.
- The run sets `XDG_CACHE_HOME` to a temporary directory, so it measures the implementation on an
  empty semantic cache — what a fresh checkout and CI do — rather than the developer's machine.
- `TestCorpusGatesCacheStateIndependent` pins that a run restored from a populated library cache
  agrees with a cold one, over all four roots in one test — the training corpus for SysML, and
  `kerml-examples` for the KerML half it contains no files for.

## Starting baseline

Generated from the code at the time the gate was added, and reproduced byte-identically across
repeated runs:

| Root | Files reporting diagnostics | Diagnostics |
|---|---|---|
| `sysml-examples` | 28 / 98 | 138 |
| `sysml-validation` | 6 / 56 | 22 |
| `kerml-examples` | 20 / 58 | 80 |

## Imported memberships the specification hides

KerML 7.2.5.4 hides from a namespace every imported membership whose name another import also
brings for a distinct element, so an unqualified reference to such a name in that namespace is
unresolved unless an enclosing namespace has it ([spec-pilot-gap-register.md](spec-pilot-gap-register.md),
"Imported memberships"). The pilot binds the first import's member and is silent; its acceptance
does not make the models valid. Four files reference a hidden name unqualified, and the ratchet
moved by the 32 diagnostics they gain — each an `unresolved reference` error with the hint naming
the imports that hide the name, or a consequence of one:

| File | Before → after | What moved |
|---|---|---|
| `kerml-examples/Simple Tests/Imports.kerml` | 4 → 7 | `class X :> A;` twice and `class Y :> D;` once: `A` is brought by `import P::*` and `import Q::**` (and, in the second namespace, `import R::*`), `D` twice by `import Q::**` (`Q::D` and `Q::Q1::D`); each pair is two classes, so each name is hidden |
| `sysml-validation/13-Model Containment/13a-Model Containment.sysml` | 6 → 9 | `alias 'Sport Sedan' for vehicle1_c1;`, `public import Engine;` and `public import Transmission;` name members that `'2a-Parts Interconnection'::*` and `'8-Requirements'::*` both bring as distinct definitions and usages |
| `sysml-examples/Vehicle Example/Annex_A_VehicleViews.sysml` | 87 → 93 | six unqualified `vehicle_b` in the analysis and verification cases (`subject = vehicle_b;`, `vehicle_b.engine`, `vehicle_b.mass`, `:> vehicle_b`): the recursive `import …VehicleConfiguration_b::**` brings `PartsTree::vehicle_b` and the two `CruiseControl…::vehicle_b` |
| `sysml-examples/Vehicle Example/SysML v2 Spec Annex A SimpleVehicleModel.sysml` | 134 → 154 | the same `vehicle_b` references (nine), `part engine redefines engine` twice (`engine` is brought three times, once under each `vehicle_b`) and `perform … redefines providePower` (`PartsTree::vehicle_b::providePower` beside `ActionTree::providePower`); the other eight — `peakHorsePower`, `fuelEfficiency` and `cost` redefined under each unresolved `engine`, and `vehicle_b_1.ignitionCmdPort`, `vehicle_b_1.vehicleToRoadPort` where `vehicle_b_1 :> vehicle_b` — are consequences of those, a redefinition or a member read through a feature whose general did not resolve |

`AHFSequences.sysml` and `AHFNorwayTopics.sysml` reference no hidden name unqualified. The
training corpus references no hidden name and stays clean. The two vehicle files conform once
their fifteen `vehicle_b` are written `PartsTree::vehicle_b`: a copy with those edits and nothing
else loads with zero diagnostics, and the pinned pilot is silent on it as on the original.

### The hiding is not reported

The same clause makes the hiding a derivation and says the names left "will always be distinct",
so the `Duplicate of imported member name` warning the round above left beside each hidden name
marked well-formed models; KerML 7.3.2 hides an import under an inherited name the same way.
The warning is retired, in default and strict mode, and an import an inherited name hides is no
longer inherited by a specialization, so the `Duplicate of inherited member name` warnings that
followed it in `Annex_A_VehicleViews.sysml` and `SimpleVehicleModel.sysml` go with it. The
ratchet moved by the 235 warnings six files lose; every `unresolved reference` error of the table
above stands:

| File | Before → after |
|---|---|
| `kerml-examples/Simple Tests/Imports.kerml` | 7 → 3 |
| `sysml-validation/13-Model Containment/13a-Model Containment.sysml` | 9 → 3 |
| `sysml-examples/Vehicle Example/Annex_A_VehicleViews.sysml` | 93 → 6 |
| `sysml-examples/Vehicle Example/SysML v2 Spec Annex A SimpleVehicleModel.sysml` | 154 → 20 |
| `sysml-examples/Arrowhead Framework Example/AHFNorwayTopics.sysml` | 2 → 0 |
| `sysml-validation/04-Functional Allocation/4a-Functional Allocation.sysml` | 2 → 0 |

## Local runs

The corpora are not vendored, so the gate skips while they are absent — and announces the skip on
stderr with a `GATE NOT RUN` banner, because a gate that never ran must not look like a gate that
passed. `go test` discards the output of a passing package it is given by path, the banner included,
so pass `-v` to see it. Fetch them once:

```bash
./scripts/download-pilot-corpora.sh
go test -count=1 ./tests/corpus -run TestPilotCorpora
```

Under `OPENSYSML_CORPUS_SUBSET=construct-cover` the gate still opens each root whole (its files
import across each other) but diagnoses only the files listed in
`tests/corpus/testdata/construct_cover.txt` and checks their counts against the expectation,
leaving the other recorded lines unchecked and printing `RATCHET INCOMPLETE: … left N of M recorded
files unchecked` to say so; `-update-pilot-corpora` refuses to run under it. A recorded file that is
no longer in its root fails the gate, with or without the subset. See
[construct-cover-subset.md](construct-cover-subset.md).

The pilot's XMI serialization of the standard library is fetched the same way, from the release
repository at the pin in `scripts/pilot-pin.sh`, into `build/pilot-library-xmi/`; the identity gate
over it (`TestPilotLibraryXMI` in `tests/identity`) skips while it is absent and fails under
`OPENSYSML_REQUIRE_PILOT_LIBRARY_XMI=1`, which CI sets:

```bash
./scripts/download-pilot-library-xmi.sh
go test -count=1 ./internal/core/identity -run TestPilotLibraryXMI
```

An environment that sets any of `OPENSYSML_REQUIRE_TRAINING_CORPUS`,
`OPENSYSML_REQUIRE_PILOT_CORPORA` or `OPENSYSML_REQUIRE_PILOT_LIBRARY_XMI` must run the matching
download script before `go test ./...`, unconditionally and with its exit status honoured; each
script leaves a root already at the pin alone, so running them on every start costs one `find`.
