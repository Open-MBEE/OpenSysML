# TMT Migration Gate

## Overview

**Corpus:** the [OpenMBEE TMT SysML model](https://github.com/Open-MBEE/TMT-SysML-Model), the
Thirty Meter Telescope SysML v1 model published under Apache-2.0: one MagicDraw project archive
of 27 MB, fetched by `./scripts/download-tmt-model.sh` at the commit pinned in
`scripts/tmt-pin.sh` (checksum-verified) into `build/tmt/TMT.mdzip`. It is the largest v1 model
written by a modeling team, rather than for a test suite, that the migrator is measured on, and
the model the [migration reference](../reference/sysml-v1-migration.md) quotes its coverage
from. The gate migrates it as a user would (`sysml build/tmt/TMT.mdzip -migrate sysml`).

**Gate:** `TestTMTModelMigration` in `tests/corpus/tmt_migration_test.go`, the same two policies
as the [PSSM migration gate](pssm-migration.md), whose measurement it shares
(`tests/corpus/migration_ratchet_test.go`):

- **The notation is asserted to parse.** A syntax error fails the gate with its line and
  message; it is never recorded.
- **The report totals and the validation-error count ratchet.** The migration report's totals by
  verdict (`mapped`, `approximated`, `unmapped`, `skipped`) and the number of error diagnostics
  the written notation analyses with are pinned in
  `tests/corpus/testdata/tmt_migration_expected.txt`; a figure that moves in either direction
  fails the gate until it is adjudicated and the file regenerated.

**Regenerate:** `go test -timeout 30m ./tests/corpus -run TestTMTModelMigration -update-tmt-migration`
**Required in CI:** `OPENSYSML_REQUIRE_TMT_MODEL=1`, set on the gate's own step in both
`.circleci/config.yml` and `.github/workflows/pr.yml`, which also fetches the model. The gate
takes minutes where the PSSM one takes seconds, so no other job downloads the model or sets the
variable, and `go test ./...` skips the gate there.

## The measured baseline

At the pinned commit the migrator reports 49,116 elements:

| Figure | Count | Share of the elements |
| --- | ---: | ---: |
| `mapped` | 32,101 | 65.4 % |
| `approximated` | 12,379 | 25.2 % |
| `unmapped` | 4,636 | 9.4 % |
| `skipped` | 1,855 | not counted among the elements |
| `validation-errors` | 0 | |

Nine elements in ten are mapped or approximated, and the written notation analyses without an
error. Of the skipped, 1,091 are profile, library or notation-only content and 764 are model
elements nothing refers to.

The unmapped elements by v1 kind, from the migration report (`-migration-report`); the kinds
below the table's last row hold 157 elements between them:

| v1 kind | Unmapped | What the report says |
| --- | ---: | --- |
| `InstanceSpecification` | 2,447 | an instance specification without a classifier has no v2 form |
| `Slot` | 605 | mostly simulation verdicts stored in the slots of constraint properties |
| `DurationObservation` | 460 | no v2 form, or it observes no event |
| `StateInvariant` | 221 | its condition names something that resolves to nothing readable |
| `TimeConstraint` | 221 | no form in v2 sequence notation; the events it spans stay ordered |
| `TimeObservation` | 221 | no v2 form |
| `ObjectFlow` | 116 | the action names the value directly, or the flow's target has no v2 name |
| `DurationConstraint` | 80 | no form in v2 sequence notation |
| `ControlFlow` | 40 | the edge leaves a node that never fires |
| `Dependency` | 30 | its client or supplier is not in the document |
| `InputPin` | 19 | the called behavior has no matching parameter |
| `SendSignalAction` | 19 | the signal sent has no v2 declaration |

This breakdown is a measurement, not a ratchet: only the totals are pinned.

The table is a reading of the expectation file at the time this page was written; the file is
the record, and a pull request that regenerates it restates the table.

## Adjudicating a movement

The rule is the PSSM gate's: the expectation file is a snapshot, so `-update-tmt-migration`
re-baselines a regression as quietly as it records an improvement, and every figure that moves
must be explained against the v1 model before the new number is committed. `unmapped` going
down is an improvement only if the elements it lost now have a v2 form. `validation-errors` is
recorded at zero and stays a ratchet rather than an assertion so that it is measured the way the
PSSM figure is; a migrator change that raises it writes notation the toolchain rejects.

## What the gate does not do

- **It is not a conformance claim.** The verdict totals are the migrator's own report of what it
  kept, approximated and refused. They do not show that a mapped element means in v2 what it
  meant in v1.
- **It does not compare the written notation.** Two migrator revisions with the same totals may
  write different notation; the fixtures under `tests/migrate` pin the forms.
- **It does not migrate with a project id.** The identities the migrator writes under
  `-project-id` are not part of these figures.
- **It does not pin the diagrams.** The layout summary and the image files written beside the
  model are logged, not ratcheted.

## How the figures are measured

As the [PSSM gate](pssm-migration.md#how-the-figures-are-measured) measures them: through
`convert.Migrate`, the path `sysml -migrate sysml` takes, with the written notation opened into
one workspace on an empty semantic cache and its `SeverityError` diagnostics counted and logged.

## Local runs

The model is not vendored, so the gate skips while it is absent, announcing the skip on stderr
with a `GATE NOT RUN` banner. Fetch it once:

```bash
./scripts/download-tmt-model.sh
go test -count=1 -timeout 30m ./tests/corpus -run TestTMTModelMigration
```

The run takes several minutes, most of it analysing the 7 MB of notation the migrator writes.
