# QVTS gates

[QVTS](https://github.com/Open-MBEE/qvts) (a private repository) builds on `sysml`: its gates run
the binary over its own models and compare what it writes with what QVTS recorded. A change here
can therefore break QVTS without failing one test of this repository. The workflow
`.github/workflows/qvts-gates.yml` runs those gates against the `sysml` this repository builds, so
that such a change is seen when it is queued rather than at QVTS's next repin.

## The two tiers

`scripts/qvts-gates.sh <light|heavy> <qvts checkout> <candidate sysml> [<base sysml>]` runs a tier
and reports each gate's result and wall seconds.

| Tier | Gates | When | Measured (4 cores, gates alone) |
|---|---|---|---|
| light | 17: the 8 gates of QVTS's `make check`, `native`, `vocabulary`, `sysml-kind`, `reflection`, `reflection-edit`, `reflection-compare`, `reflection-edits`, `reflection-lean`, `synthetic-compose --coverage` | every merge-queue commit and the dispatched full tier (`pr.yml` calls the workflow) | about 3 minutes |
| heavy | all 23, in 24 runs (`synthetic-compose` runs in both its modes): the light tier and `synthetic`, `synthetic-run`, `synthetic-edit`, `reflection-sparql`, `reflection-run`, `synthetic-values`, `synthetic-compose --admissibility` | each night on `develop` (09:41 UTC) and on a dispatch of the workflow | about 39 minutes |

A pull-request push runs neither. Neither is a required check, and `Build and test` does not wait
for the light tier, so the merge queue is not slowed and not blocked by it.

The 8 gates of `make check` run the OpenSysML release QVTS pins, not the candidate: they show that
the pinned QVTS is itself sound in this environment, and cannot fail because of the queued change.

## What a run does

1. **Skips without the secret.** QVTS is read with the repository secret `QVTS_READ_TOKEN`, a
   fine-grained token with *Contents: read* on `Open-MBEE/qvts` alone. A run that does not receive
   it (a fork's, or a repository without the secret) reports the skip and passes.
2. **Builds the candidate `sysml`**, and in the merge queue the base's (the commit the entry is
   queued on), both with `-trimpath -buildvcs=false`, no version stamp and the Go release their own `go.mod` names
   (`scripts/qvts-build-sysml.sh`), so a toolchain bump is two different binaries. When the two are byte
   for byte the same, the gates are skipped: the change cannot have moved them.
3. **Checks out QVTS at the pinned commit** and verifies it: the workflow's `QVTS_COMMIT` and
   `QVTS_SHA256`, the sha256 of `git archive --format=tar` of that commit. Nothing of QVTS is
   copied into this repository, cached or uploaded.
4. **Runs the gates** with `SYSML_NATIVE` and `SYSML_REFLECTION` naming the candidate, so that QVTS
   builds no OpenSysML of its own. A gate the candidate fails is run again with the base's binary:
   - it fails there too: a **baseline** failure, reported and not held against the candidate;
   - it passes there: a **regression**, and the job fails.

   The nightly and a dispatch have no base: every failing gate fails the job, which is how the
   baseline of `develop` is read.

The job summary holds the table of gates, results and seconds. Because the log is public and QVTS
is not, a passing gate prints nothing and a failing one its last 25 lines.

## Moving the pin

```bash
git -C <qvts checkout> archive --format=tar <commit> | sha256sum
```

Set `QVTS_COMMIT` to the full commit hash and `QVTS_SHA256` to that digest, together, in
`.github/workflows/qvts-gates.yml`, then dispatch the workflow on the branch (`heavy`) and read
the table. Move the pin when QVTS records new expectations for a change made here; until then
the gates that change moved fail as baseline failures in the queue and fail the nightly.

## A regression in the queue

The queued change moved something QVTS records. Either it is a defect, fixed here, or the change is
intended, and QVTS follows it: its expectations are re-recorded there and the pin is then moved
here. The check is not required, so the entry merges either way; the nightly stays red until one
of the two is done. QVTS runs the same gates against the head of `develop` each night on its side
and opens an issue on the first failing night.
