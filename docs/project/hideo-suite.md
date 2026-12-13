# The cross-MDK conformance suite as a per-case ratchet

`tools/cmd/hideo-suite` runs the OpenSysML readers of
[hideo67/sysmlv2-tests](https://github.com/hideo67/sysmlv2-tests), a common test suite for
SysML v2 MDKs, against this tree and holds **every case of every reader** to its committed
outcome in [`hideo-suite-baseline.tsv`](hideo-suite-baseline.tsv). It runs on every pull request that
changes Go or the Python client (`Cross-MDK conformance suite reproduces its baseline` in
[pr.yml](../../.github/workflows/pr.yml)), so a case that moves is adjudicated and recorded in
the change that moved it, and daily in the
[oracle reproduction](../../.github/workflows/oracle-reproduction.yml) workflow and on demand.

**What a pass means.** The suite's expectations are the answers of the OMG pilot implementation,
recorded by the suite's author. A pass is agreement with the pilot on one read of one model
through one API; a fail is a disagreement to adjudicate, which may be this implementation's gap,
the pilot's, or the suite's. It is never evidence of SysML v2 conformance.

## The suite, pinned

| | |
|---|---|
| Repository | <https://github.com/hideo67/sysmlv2-tests> |
| Commit | `a747a001406e55274c3333439323f2f0cabcc240`, the suite's release `v1.7.2` and the head of its default branch on 2026-12-13 |
| Pin | `scripts/hideo-suite-pin.sh` (`HIDEO_SUITE_REPO`, `HIDEO_SUITE_COMMIT`) |
| Download | `./scripts/download-hideo-suite.sh`, into the git-ignored `build/hideo-suite/`, idempotently; a checkout that is not the pinned commit, or that holds no case file, is refused, and the ratchet refuses to run a checkout whose commit or tracked files are not the pinned ones |
| Contents | 24 matrices (`A01` … `F10`) under `test-suite/data/matrices/`, the cases generated from them under `test-suite/data/cases/` (2,143 at this pin), and the models they read under `test-suite/data/` |

The suite is not vendored. It is its author's and states no licence, so nothing of it is
committed here: only this implementation's outcome per case id.

The suite reads the implementation under test from a directory named `OpenSysML` beside its
`test-suite/`: its Python readers install `OpenSysML/client/python` and drive
`OpenSysML/bin/sysml-grpc`, and its Go readers `replace` this module with that directory. The
download script makes that directory a symbolic link to the repository it is run from, so the
suite measures the working tree, and the ratchet refuses a link that points anywhere else.

Four of the suite's readers are run, in the baseline's column order:

| Suite | API | Client |
|---|---|---|
| `opensysml-py-props` | element properties (`GetElementProperties`) | Python, over `sysml-grpc` |
| `opensysml-go-props` | element properties | Go, in process |
| `opensysml-py` | Symbol API | Python, over `sysml-grpc` |
| `opensysml-go` | Symbol API | Go, in process |

The suite's Rust, TypeScript and Java readers of this implementation, and its readers of other
MDKs, are not run. Its cross-MDK report and the version record beside it need a pilot checkout
and Java; the ratchet reads the per-case CSV files each reader writes and needs neither, so it
runs the four readers itself, with the commands of the suite's `run-all.sh`, and leaves that
report out. A pin whose `run-all.sh` runs one of them differently is refused until the ratchet
is brought in line.

## Running it

```bash
./scripts/download-hideo-suite.sh             # once; needs git
go run -C tools ./cmd/hideo-suite             # run and print the movement, exit 0
go run -C tools ./cmd/hideo-suite -check      # the same, failing on any movement
go run -C tools ./cmd/hideo-suite -pin-current  # run nothing; fail when the suite's head measures more than the pin
```

It needs Go, Python 3.12 and [uv](https://docs.astral.sh/uv/) on `PATH`. Each run builds
`bin/sysml-grpc` with `make build-grpc`, provisions the suite's Python environment with
`uv sync`, and runs the four readers with Go's test cache off; a run takes about a minute and
a half. The command prints one line per reader and then the verdict; what a reader printed is
in its log. The results are left in
`build/hideo-suite/test-suite/results/`: one CSV per reader (`suite,matrix,id,outcome,detail`)
and its log under `logs/`. `-no-run` compares the results already there instead of running.
The readers are given this checkout's `bin/sysml-grpc` as `OPENSYSML_BINARY` and no
`OPENSYSML_SERVICE`, whatever the caller's environment names, so the outcomes are this tree's.

The suite's Go readers have a `go.mod` of their own, which pins the versions this module required
when the suite was recorded. Go refuses to build them once this module requires a newer version
of any of them, so the ratchet runs the Go readers with `-mod=mod -modfile=` over a temporary copy
of the suite's `go.mod` and `go.sum`: Go raises the copy to what this tree requires, the checkout
keeps the pinned files, and a dependency update here is measured rather than reported as a
provisioning failure.

The checkout holds the suite's own Go sources, one of which is not `gofmt`-formatted, so
`gofmt -l .` names it while the checkout is under `build/`. Set `HIDEO_SUITE_ROOT` to a
directory outside the repository for the download and pass the same directory as `-suite` to
keep the tree's own gates quiet.

When the checkout is absent the command says so and exits 0; the workflow sets
`OPENSYSML_REQUIRE_HIDEO_SUITE=1`, under which an absent checkout fails.

## What the ratchet compares

An outcome is `pass`, `fail`, `unsupported` (the reader does not implement the case's read),
`error` (the reader could not complete it) or `skip`. They are ordered for the ratchet in three
ranks: `pass`, then `unsupported` and `skip`, then `fail` and `error`.

| Movement | Example | Without `-check` | With `-check` |
|---|---|---|---|
| Worse | `pass` → anything else, `unsupported` → `fail` | named | fails |
| Better | `fail` → `pass`, `unsupported` → `pass` | named | fails until recorded with `-update` |
| Changed within a rank | `fail` → `error` | named | fails until recorded with `-update` |
| Provisioning failure | a reader wrote no results, wrote `error` for every case, or wrote a different set of case ids | named per reader | fails |

A provisioning failure is reported once per reader and its cases are not compared, so a service
that did not start is never read as hundreds of regressions; `-update` refuses to record such a
run, including one in which every reader lost the same cases while the pin did not move. The outcomes are deterministic: two runs of the same tree give the same outcome for every
case.

## Adjudicating a movement

The pull-request and daily runs fail when the tree no longer reproduces the baseline. The artifact
`hideo-suite-results` of that run holds the CSVs and logs; the `detail` column of a moved case
says what the reader got and what the pilot answered.

- **A case got worse.** Find the change that moved it and fix it, or, when the new answer is
  the right one and the suite's expectation is not, say so in the pull request and record it
  with `-update -accept-regressions`. `-update` alone refuses a run in which a case got worse.
- **A case got better.** Confirm the change that moved it meant to, then record it with
  `-update` in a pull request that says which change it was.
- **A provisioning failure.** Read the reader's log; nothing is recorded.
- **The pin moves.** Change `HIDEO_SUITE_COMMIT`, the commit and date in the table above and in
  the pin script's comment, re-download, and re-record with `-update`; a baseline measured at
  another commit is refused by `-check`, and `go test -C tools ./referee/hideo` fails until the
  baseline and this record name the pinned commit.
- **The pin is behind.** The daily run ends with `hideo-suite -pin-current`, which fetches the
  head of the suite's default branch and fails when it differs from the pin in what an outcome
  depends on: the cases and models under `test-suite/data/`, the two readers that are run, or
  `run-all.sh`. A head that moved only the suite's snapshots and discussion leaves the pin
  current. Move the pin as above; until then the baseline holds no outcome for the cases the
  suite has added, and the readers here leave unread what the suite's own have learned to read.

```bash
go run -C tools ./cmd/hideo-suite -update     # re-record the baseline and the table below
```

The baseline and the table below are written only by `-update`; neither is edited by hand, and
the tool's tests fail when the table is not the one the baseline gives.

## Current outcomes

Each cell is `pass / fail / unsupported` over the matrix's cases; an `error` or `skip` count is
named when there is one. The matrices themselves are described in the suite's
`test-suite/data/matrices/`.

<!-- hideo-suite:begin counts -->
| Matrix | Cases | `opensysml-py-props` | `opensysml-go-props` | `opensysml-py` | `opensysml-go` |
|---|---:|---:|---:|---:|---:|
| A01 | 117 | 117 / 0 / 0 | 117 / 0 / 0 | 117 / 0 / 0 | 117 / 0 / 0 |
| A02 | 50 | 40 / 0 / 10 | 40 / 0 / 10 | 50 / 0 / 0 | 50 / 0 / 0 |
| A03 | 128 | 128 / 0 / 0 | 128 / 0 / 0 | 128 / 0 / 0 | 128 / 0 / 0 |
| A10 | 36 | 36 / 0 / 0 | 36 / 0 / 0 | 36 / 0 / 0 | 36 / 0 / 0 |
| A20 | 100 | 100 / 0 / 0 | 100 / 0 / 0 | 100 / 0 / 0 | 100 / 0 / 0 |
| A30 | 44 | 44 / 0 / 0 | 44 / 0 / 0 | 44 / 0 / 0 | 44 / 0 / 0 |
| A40 | 45 | 45 / 0 / 0 | 45 / 0 / 0 | 45 / 0 / 0 | 45 / 0 / 0 |
| A50 | 54 | 54 / 0 / 0 | 54 / 0 / 0 | 54 / 0 / 0 | 54 / 0 / 0 |
| A60 | 32 | 32 / 0 / 0 | 32 / 0 / 0 | 32 / 0 / 0 | 32 / 0 / 0 |
| B10 | 98 | 98 / 0 / 0 | 98 / 0 / 0 | 98 / 0 / 0 | 98 / 0 / 0 |
| B11 | 90 | 90 / 0 / 0 | 90 / 0 / 0 | 90 / 0 / 0 | 90 / 0 / 0 |
| B12 | 108 | 108 / 0 / 0 | 108 / 0 / 0 | 108 / 0 / 0 | 108 / 0 / 0 |
| B13 | 165 | 165 / 0 / 0 | 165 / 0 / 0 | 165 / 0 / 0 | 165 / 0 / 0 |
| B20 | 105 | 99 / 3 / 3 | 99 / 3 / 3 | 87 / 15 / 3 | 87 / 15 / 3 |
| C01 | 114 | 114 / 0 / 0 | 114 / 0 / 0 | 114 / 0 / 0 | 114 / 0 / 0 |
| C10 | 116 | 96 / 0 / 20 | 96 / 0 / 20 | 96 / 0 / 20 | 96 / 0 / 20 |
| C20 | 168 | 168 / 0 / 0 | 168 / 0 / 0 | 168 / 0 / 0 | 168 / 0 / 0 |
| C21 | 252 | 252 / 0 / 0 | 252 / 0 / 0 | 252 / 0 / 0 | 252 / 0 / 0 |
| C30 | 108 | 108 / 0 / 0 | 108 / 0 / 0 | 108 / 0 / 0 | 108 / 0 / 0 |
| C31 | 42 | 42 / 0 / 0 | 42 / 0 / 0 | 42 / 0 / 0 | 42 / 0 / 0 |
| D10 | 45 | 45 / 0 / 0 | 45 / 0 / 0 | 45 / 0 / 0 | 45 / 0 / 0 |
| D20 | 48 | 48 / 0 / 0 | 48 / 0 / 0 | 48 / 0 / 0 | 48 / 0 / 0 |
| E10 | 48 | 48 / 0 / 0 | 48 / 0 / 0 | 48 / 0 / 0 | 48 / 0 / 0 |
| F10 | 30 | 30 / 0 / 0 | 30 / 0 / 0 | 30 / 0 / 0 | 30 / 0 / 0 |
| **All** | 2143 | 2107 / 3 / 33 | 2107 / 3 / 33 | 2105 / 15 / 23 | 2105 / 15 / 23 |
<!-- hideo-suite:end counts -->

The two element-properties readers agree on every case, and so do the two Symbol readers. Since
the suite's `v1.7.2` the Symbol readers read what a declaration writes and every derived property
through `GetSymbol` (`symbol_written_facts`, `symbol_derived_reads`), so the two APIs are read
over the same cases.

The `unsupported` cases, by the reader's note:

| Cases | Count | Readers | Note |
|---|---:|---|---|
| `A02-011` to `A02-020` | 10 | element properties | the closure of supertypes is the KerML operation `Type::allSupertypes()`, which `GetElementProperties` does not serve; the Symbol readers read `all_supertypes` |
| `B20-088` to `B20-090` | 3 | all four | `Connector::relatedFeature` is not derived for a flow written without ends |
| `C10-061` to `C10-080` | 20 | all four | no property holds an expression's source text |

The `fail` cases:

| Cases | Count | Readers | The read | Tracked in |
|---|---:|---|---|---|
| `B20-091` to `B20-102` | 12 | Symbol | a flow's children are its two ends; the pilot and `ownedFeature` also list its `payload` | [#3042](https://github.com/Open-MBEE/OpenSysML/issues/3042) |
| `B20-103` to `B20-105` | 3 | all four | a message's owned features are unnamed where the pilot names `sourceEvent` and `targetEvent`, and its Symbol lists no `payload` | [#2928](https://github.com/Open-MBEE/OpenSysML/issues/2928), #3042 |

## What the ratchet does not read

A count here moves only when a case of the suite reads the answer, so three kinds of defect pass
it unseen. Each has a guard of its own:

| Unread | How it was missed | Guard |
|---|---|---|
| Cases the suite added after the pin | The pin of 2026-12-02 predated the `ownedFeatureNames` cases `B20-091` to `B20-105` and the readers of `v1.7.2`; at that pin the Symbol readers reported 1,146 of 2,128 cases `unsupported`, the owner and every derived property among them, so #3042 had no case to fail | `hideo-suite -pin-current` in the daily run, above |
| Properties no case names | No matrix reads `owner` of a relationship. [#2929](https://github.com/Open-MBEE/OpenSysML/issues/2929) was found by the suite's value census (`census_values.py`), which compares every element's every value with the pilot's and is not run here: it needs a pilot checkout and Java | `TestOwnershipDerivationsHoldOnEveryElement` in `internal/frontend/grpc`, below |
| Two surfaces that agree with each other | `TestSymbolWrittenFactsAgreeWithElementProperties` walks `child_ids` and compares the Symbol with the element properties, so an owned feature `child_ids` omits is never reached, and an `owner` both surfaces derive from one function agrees while wrong | the same test, which walks `ownedRelationship` and checks each answer against the specification's derivation rather than against the other surface |

`TestOwnershipDerivationsHoldOnEveryElement` reads a model through `GetElementProperties`,
reaching every element by `ownedRelationship` and `ownedRelatedElement` with and without the
implied relationships, and holds each to the KerML derivations that relate the ownership
properties to one another, whatever its metaclass:

- `owner = owningRelationship.owningRelatedElement` (8.3.2.1.2, `deriveElementOwner`);
- `ownedElement = ownedRelationship.ownedRelatedElement` (`deriveElementOwnedElement`), and each
  owned element answers the element as its `owner`;
- an owned relationship answers the element as its `owningRelatedElement`, and each of its owned
  related elements answers it as its `owningRelationship`;
- each stated `ownedMember` has a Symbol, is among the `child_ids` of its namespace's Symbol, and
  is the element its own qualified name looks up.

An invariant the tree does not yet hold is listed in the test's `knownOwnershipGaps` with the
issue that tracks it: the relationship `owner` of #2929, and for #3042 the flow `payload` absent
from `child_ids` and the names of a flow's payload and ends, and of a transition's implied
`transitionLink` and `transitionLinkSource`, looking up the library features they redefine. The list is exact: a violation it does not name fails, and so does an entry
nothing violates any more, so the fix removes its entry and the invariant holds from then on.
