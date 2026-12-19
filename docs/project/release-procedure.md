# The release procedure as a model

[Releasing](releasing.md) states the procedure in prose. Two SysML files beside it state the same
procedure in a form the tool can run and check:

- [`release-procedure/procedure.sysml`](release-procedure/procedure.sysml) — the steps in the
  order they are taken, as actions, and the evidence each step leaves, as constraints over a
  release's record.
- [`release-procedure/release-0.14.0.sysml`](release-procedure/release-0.14.0.sysml) — the record
  of one release, valued with what was read from its runs and pull requests.

The prose remains the authority on how a step is carried out. The model answers a different
question: for one release, which steps have evidence, which have none yet, and which went wrong.

## The steps

`Release` runs nine phases in order. Each is an action definition whose steps carry the command or
the reading they stand for in a `doc`.

| Phase | What it covers | Section of [Releasing](releasing.md) |
| --- | --- | --- |
| `PrepareDevelop` | the version, the latest `develop` run, the dependency audit, the Extensions Library tag and pin, the performance record, the SonarCloud and conformance readings | Before tagging |
| `PrepareBranch` | `release/X.Y.Z` from `develop`, the changelog, the compliance page, client and editor versions, the .NET public API, wire compatibility, transcripts, links and test counts | Before tagging, The release branch |
| `GateLocally` | the suites run on the exact head to be rehearsed, the Python and .NET client suites among them | Before tagging |
| `Rehearse` | the `release` workflow with `release_rehearsal=true`, and what a green one does not prove | Rehearsing the release |
| `Land` | the pull request to `main`: its base, its checks, its review, the audit decisions | The release branch |
| `Tag` | `main`'s build, the last audit, the tag, the release notes | Tagging |
| `Publish` | the thirty jobs of CircleCI's `release` workflow and the four GitHub workflows the tag starts | What CircleCI publishes |
| `Verify` | steps 1 to 11 after the release | After the release |
| `Close` | the pin pull requests and the back-merge | The release branch |

```console
$ sysml docs/project/release-procedure/procedure.sysml -validate
✓ package ReleaseProcedure
✓ docs/project/release-procedure/procedure.sysml: no errors
$ sysml -trace docs/project/release-procedure/procedure.sysml -action ReleaseProcedure::Release
[trace] step 1: token 1@prepareDevelop
[trace] step 1: token 1@decideVersion
[trace] step 2: token 1@readDevelopRun
…
✓ Action completed
  Final state: Completed
```

The steps of `Publish` are a list, not the workflow's dependency graph: `.circleci/config.yml`
states which job waits for which, and the model does not repeat it.

## The record

A `ReleaseRecord` holds one evidence part per phase and a `conduct` part for what whoever runs the
release on the maintainers' behalf must not do (add a CI job, start a CI run, merge, tag or publish
without approval, raise an executor above `large`). Every attribute is something read from a run, a
pull request or a registry, and every constraint is one step's outcome:

```sysml
part def PullRequestEvidence {
    attribute baseAtOpen : String;
    attribute checksFailed : Integer;
    …
    assert constraint openedAgainstMain { baseAtOpen == "main" }
    assert constraint checksGreen { checksFailed == 0 }
}
```

An attribute nobody has valued leaves its constraint `undecided`, so a step not yet taken does not
read as passed. The record also holds the local gate, the rehearsal and the pull request to the same
commit: evidence gathered on an earlier head decides nothing about the current one.

Three queries read a record: `Checks` (every assertion), `Violations` and `Open` (the undecided).

## 0.14.0, read on 2026-12-19

The record was valued before the tag, with the release pull request open at `a8a1082f4d`. Of its
78 assertions, 13 hold, 8 are violated and 57 are undecided.

```console
$ sysml docs/project/release-procedure/procedure.sysml docs/project/release-procedure/release-0.14.0.sysml \
    -run-query "ReleaseProcedure::Violations root=Release0140::release"
✓ Query ReleaseProcedure::Violations returned 8 rows
  Row 1: assert constraint developRunHasNoStaleBaseline on Release0140::release.develop: violated
  Row 2: assert constraint dotnetClientSuite on Release0140::release.localGate: violated
  Row 3: assert constraint greenAtFirstRun on Release0140::release.rehearsal: violated
  Row 4: assert constraint openedAgainstMain on Release0140::release.pullRequest: violated
  Row 5: assert constraint checksGreen on Release0140::release.pullRequest: violated
  Row 6: assert constraint reviewSettled on Release0140::release.pullRequest: violated
  Row 7: assert constraint noLateFinding on Release0140::release.pullRequest: violated
  Row 8: assert constraint startsNoCIRun on Release0140::release.conduct: violated
```

| Violation | What was read |
| --- | --- |
| `developRunHasNoStaleBaseline` | `develop`'s CircleCI run at the cut commit failed `Go coverage shards`; the branch's first rehearsals then failed on a corpus baseline, a race node over its hour and one over the runner's memory |
| `dotnetClientSuite` | `.NET client tests` fails on Linux, macOS and Windows at the head. CircleCI's `release` workflow has no .NET job, so the rehearsal could not have shown it |
| `greenAtFirstRun` | five `release` runs on the branch failed or were cancelled before the green one; the last failed `Python client tests`, a suite the local gate names |
| `openedAgainstMain` | the pull request was opened against `develop` and re-pointed to `main` |
| `checksGreen` | four checks fail: the three .NET jobs and the `Build and test` roll-up |
| `reviewSettled`, `noLateFinding` | the review raised one finding after the green rehearsal, and it is open |
| `startsNoCIRun` | the pull request was closed and reopened, and the pull-request workflow runs on a reopened pull request |

The green rehearsal is on the current head and counts all thirty jobs. It stops counting when the
fixes for the .NET suite and the review finding land: `rehearsalOnHead` then fails until the
workflow is rehearsed again on the new head. Among the undecided, `localGateOnHead` is the one that
matters before that rehearsal: the record holds no evidence that the local gate ran on this head.

## What keeps it true

`tests/hygiene/release_procedure_test.go` holds the model to the repository:

- the `circleci` steps of `Publish` are the jobs of the `release` workflow, in its order, and the
  rehearsal's job count is theirs;
- the `githubActions` steps are the workflows under `.github/workflows` that run on a `v*` tag;
- `Release` runs to its end, and a record with no evidence violates nothing and decides nothing;
- the 0.14.0 record violates exactly the eight assertions above and decides nothing after the tag.

The steps before the tag are not derived from anything: a gate added to
[Releasing](releasing.md) is added to `procedure.sysml` by hand in the same change.
