# QVTS gates

[QVTS](https://github.com/Open-MBEE/qvts) (a private repository) builds on `sysml`: its gates run
the binary over its own models and compare what it writes with what QVTS recorded. A change here
can therefore break QVTS without failing one test of this repository. The workflow
`.github/workflows/qvts-gates.yml` runs those gates each night against the `sysml` that `develop`
builds, so that such a change is seen the night after it merges rather than at QVTS's next repin.

## Nightly on develop only

Because QVTS is private, only `develop` runs beside its checkout and the token that reads it. The
workflow has a schedule and a dispatch, and its job runs on `develop` alone: a pull request and
the merge queue never start it, no other workflow calls it, and a dispatch on another branch is
skipped. It is not a required check and nothing waits for it.

## The two tiers

`scripts/qvts-gates.sh <light|heavy> <qvts checkout> <sysml>` runs a tier and reports each gate's
result and wall seconds.

| Tier | Gates | When | Measured (4 cores, gates alone) |
|---|---|---|---|
| light | 17: the 8 gates of QVTS's `make check`, `native`, `vocabulary`, `sysml-kind`, `reflection`, `reflection-edit`, `reflection-compare`, `reflection-edits`, `reflection-lean`, `synthetic-compose --coverage` | a dispatch on `develop` that asks for it | about 3 minutes |
| heavy | all 23, in 24 runs (`synthetic-compose` runs in both its modes): the light tier and `synthetic`, `synthetic-run`, `synthetic-edit`, `reflection-sparql`, `reflection-run`, `synthetic-values`, `synthetic-compose --admissibility` | each night on `develop` (09:41 UTC), and a dispatch on `develop` by default | about 39 minutes |

The 8 gates of `make check` run the OpenSysML release QVTS pins, not the binary built here: they
show that the pinned QVTS is itself sound in this environment.

## What a run does

1. **Skips without the secret.** QVTS is read with the repository secret `QVTS_READ_TOKEN`, a
   fine-grained token with *Contents: read* on `Open-MBEE/qvts` alone. A run that does not receive
   it (a fork's schedule, or a repository without the secret) reports the skip and passes.
2. **Builds `sysml`** from the head of `develop` with `-trimpath -buildvcs=false`, no version
   stamp and the Go release `go.mod` names. The build is compared with no other: every night runs
   all the gates, so a change of the Go toolchain alone is run like any other.
3. **Checks out QVTS at the pinned commit** and verifies it: the workflow's `QVTS_COMMIT` and
   `QVTS_SHA256`, the sha256 of `git archive --format=tar` of that commit. Nothing of QVTS is
   copied into this repository, cached or uploaded, and its token is not left in the checkout.
4. **Runs the gates** with `SYSML_NATIVE` and `SYSML_REFLECTION` naming that binary, so that QVTS
   builds no OpenSysML of its own. Every failing gate fails the job.

The job summary holds the table of gates, results and seconds. Because the log is public and QVTS
is not, a passing gate prints nothing and a failing one its last 25 lines.

## Moving the pin

```bash
git -C <qvts checkout> archive --format=tar <commit> | sha256sum
```

Set `QVTS_COMMIT` to the full commit hash and `QVTS_SHA256` to that digest, together, in
`.github/workflows/qvts-gates.yml`. The pull request that moves them does not run the gates; the
next night, or a dispatch on `develop` once it is merged, does. Move the pin when QVTS records new
expectations for a change made here; until then the gates that change moved fail the nightly.

## A red night

A change merged since the last green night moved something QVTS records. Either it is a defect,
fixed here, or the change is intended, and QVTS follows it: its expectations are re-recorded there
and the pin is then moved here. QVTS runs the same gates against the head of `develop` each night
on its side and opens an issue on the first failing night.
