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
| Commit | `a478b979b6f5bdf831f8aee5cfcd4d036181bb60`, the head of its default branch on 2026-12-02; the suite publishes no tags |
| Pin | `scripts/hideo-suite-pin.sh` (`HIDEO_SUITE_REPO`, `HIDEO_SUITE_COMMIT`) |
| Download | `./scripts/download-hideo-suite.sh`, into the git-ignored `build/hideo-suite/`, idempotently; a checkout that is not the pinned commit, or that holds no case file, is refused, and the ratchet refuses to run a checkout whose commit or tracked files are not the pinned ones |
| Contents | 24 matrices (`A01` … `F10`) under `test-suite/data/matrices/`, the cases generated from them under `test-suite/data/cases/` (2,128 at this pin), and the models they read under `test-suite/data/` |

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
| A01 | 117 | 117 / 0 / 0 | 117 / 0 / 0 | 87 / 0 / 30 | 87 / 0 / 30 |
| A02 | 50 | 40 / 0 / 10 | 40 / 0 / 10 | 40 / 0 / 10 | 40 / 0 / 10 |
| A03 | 128 | 128 / 0 / 0 | 128 / 0 / 0 | 96 / 0 / 32 | 96 / 0 / 32 |
| A10 | 36 | 36 / 0 / 0 | 36 / 0 / 0 | 20 / 0 / 16 | 20 / 0 / 16 |
| A20 | 100 | 100 / 0 / 0 | 100 / 0 / 0 | 80 / 0 / 20 | 80 / 0 / 20 |
| A30 | 44 | 44 / 0 / 0 | 44 / 0 / 0 | 44 / 0 / 0 | 44 / 0 / 0 |
| A40 | 45 | 45 / 0 / 0 | 45 / 0 / 0 | 45 / 0 / 0 | 45 / 0 / 0 |
| A50 | 54 | 54 / 0 / 0 | 54 / 0 / 0 | 36 / 0 / 18 | 36 / 0 / 18 |
| A60 | 32 | 32 / 0 / 0 | 32 / 0 / 0 | 32 / 0 / 0 | 32 / 0 / 0 |
| B10 | 98 | 98 / 0 / 0 | 98 / 0 / 0 | 36 / 0 / 62 | 36 / 0 / 62 |
| B11 | 90 | 90 / 0 / 0 | 90 / 0 / 0 | 36 / 0 / 54 | 36 / 0 / 54 |
| B12 | 108 | 108 / 0 / 0 | 108 / 0 / 0 | 54 / 0 / 54 | 54 / 0 / 54 |
| B13 | 165 | 150 / 15 / 0 | 150 / 15 / 0 | 28 / 38 / 99 | 28 / 38 / 99 |
| B20 | 90 | 87 / 0 / 3 | 87 / 0 / 3 | 27 / 3 / 60 | 27 / 3 / 60 |
| C01 | 114 | 114 / 0 / 0 | 114 / 0 / 0 | 76 / 0 / 38 | 76 / 0 / 38 |
| C10 | 116 | 96 / 0 / 20 | 96 / 0 / 20 | 36 / 0 / 80 | 36 / 0 / 80 |
| C20 | 168 | 168 / 0 / 0 | 168 / 0 / 0 | 24 / 0 / 144 | 24 / 0 / 144 |
| C21 | 252 | 252 / 0 / 0 | 252 / 0 / 0 | 0 / 0 / 252 | 0 / 0 / 252 |
| C30 | 108 | 108 / 0 / 0 | 108 / 0 / 0 | 6 / 0 / 102 | 6 / 0 / 102 |
| C31 | 42 | 42 / 0 / 0 | 42 / 0 / 0 | 30 / 0 / 12 | 30 / 0 / 12 |
| D10 | 45 | 45 / 0 / 0 | 45 / 0 / 0 | 30 / 0 / 15 | 30 / 0 / 15 |
| D20 | 48 | 48 / 0 / 0 | 48 / 0 / 0 | 0 / 0 / 48 | 0 / 0 / 48 |
| E10 | 48 | 48 / 0 / 0 | 48 / 0 / 0 | 48 / 0 / 0 | 48 / 0 / 0 |
| F10 | 30 | 30 / 0 / 0 | 30 / 0 / 0 | 30 / 0 / 0 | 30 / 0 / 0 |
| **All** | 2128 | 2080 / 15 / 33 | 2080 / 15 / 33 | 941 / 41 / 1146 | 941 / 41 / 1146 |
<!-- hideo-suite:end counts -->

The two element-properties readers agree on every case, and so do the two Symbol readers. The
Symbol API covers fewer of the suite's reads than the element-properties API does, which is what
its `unsupported` column counts.

## What the Symbol readers would need to read

The suite's readers live in its repository, so an answer the Symbol API gains moves no count here
until a reader reads it. `GetSymbol` now carries what a declaration writes of itself
(`symbol_written_facts`) and derives more when the request names it (`symbol_derived_reads`:
`GetSymbolRequest.properties`, answered in `SymbolInfo.properties` as `GetElementProperties` answers
them, and `all_supertypes`). An unnamed element is read by the id a derived read or `child_ids`
reports for it, with `LOOKUP_KIND_ELEMENT_ID`. The 1,146 `unsupported` cases of the Symbol readers
at this pin, by the read that answers each:

| Reader note | Cases | Read |
|---|---:|---|
| Short name, `isIndividual`, `isComposite`, `isReference`, owner | 96 | `short_name`, `is_individual`, `is_composite`, `is_reference`, `owner_id` |
| A default told from a bound value | 20 | `value.is_default` |
| The end features of a definition | 8 | `is_end` |
| Comments, documentation, textual representation | 48 | `comments`, `documentation`, `textual_representations` |
| What a metadata usage annotates | 15 | `annotated_element_ids` |
| An exhibited state told from a state usage | 12 | `metaclass` (`ExhibitStateUsage`) |
| `relatedFeature`, `sourceFeature`, `targetFeature`, unnamed elements included | 276 | `properties` of those names |
| `entryAction`, `doAction`, `exitAction`, `source`, `target`, `triggerAction`, `guardExpression`, `effectAction`, `isParallel` | 102 | `properties` of those names |
| `Type::input`, `loopVariable` and the loop's owned features in order, the result and subject parameters | 86 | `properties`: `input`, `loopVariable`, `ownedFeature`, `result`, `subjectParameter` |
| A flow's `payloadType`, `sourceOutputFeature`, `targetInputFeature` | 45 | `properties` of those names |
| The closure of supertypes | 10 | `all_supertypes` |
| Action arguments and expression structure | 408 | `value.expression_id` names the value expression; `properties` on it and on each operand (`operator`, `argument`, `referent`, `instantiatedType`, `function`, `result`, `value`), as the element-properties readers walk it |
| An expression's source text | 20 | none: no property holds it, and the element-properties readers report these `unsupported` too |

A named read answers what `GetElementProperties` answers, so it carries that API's outcomes with
it: of these cases the element-properties readers fail 3 in `C20` and report 3 in `B20` and 3 in
`C20` `unsupported`, and a Symbol reader reading the same properties would too.

The 41 `fail` cases of the Symbol readers are reads of answers the service gives correctly, and
stay as they are until the readers change:

| Cases | Count | The reader | The answer |
|---|---:|---|---|
| `B13-106` to `B13-129` | 24 | counts only children of kind `connectorEnd` | an end declared in a connection or interface body keeps its written kind (`referenceUsage`, `portUsage`); `is_end` marks it whatever the kind |
| `B13-017`, `018`, `020`, `021`, `038`, `039`, `041`, `042` | 8 | keeps only ids under the usage's qualified name | the transition's succession is an unnamed element with an id of its own, whose ends are right |
| `B13-031` to `B13-036` | 6 | writes any unnamed element as null | the unnamed accept node has an addressable id |
| `B20-067` to `B20-069` | 3 | builds a list per end, so cannot answer `[null, null]` | the message's two ends, referencing what it relates |
