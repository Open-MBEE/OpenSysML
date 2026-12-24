# Migration acceptance: how it works and what comes next

**Status:** supported as an acceptance-policy evaluator for a migration report, under the [contract below](#what-the-checker-promises). Given the migrated model, it also verifies that the report records that model's bytes. It does not establish which run wrote the report, that the report is authentic or that the migration preserved meaning. The checker is separate from the migrator; it is not built into the shipped CLI or clients.

## The idea

Migration answers: **“What v2 model can we produce from this v1 model?”**

Acceptance answers: **“Is that result good enough for this team?”**

Keep these decisions separate. Teams can have different acceptance rules while seeing the same migration results.

## One example

Imagine migrating a vehicle model:

| Source content | What happened | Report verdict |
|---|---|---|
| Vehicle block | Translated faithfully | Mapped |
| Property with no type | Translated using an assumption | Approximated |
| Unsupported custom script | Not translated | Unmapped |
| Bundled UML profile | Intentionally left out | Skipped |

A team exploring the model might accept approximations but reject unmapped content. A team preparing a reviewed baseline might reject both.

The findings stay visible in either case. Accepting an approximation never makes it a faithful mapping.

## What works today

There are two separate commands. Chain them so the checker only runs after migration exits successfully:

```bash
sysml Model.xmi -migrate sysml -o Model.sysml \
  -migration-report Model.report.json &&
python3 scripts/migration-acceptance.py Model.report.json \
  --reject unmapped --reject approximated
```

The migration command produces the files. The checker only reads: it does not change the model, the report or how migration works.

Three further checks are opt-in, and each is named on the command line:

```bash
python3 scripts/migration-acceptance.py Model.report.json \
  --model Model.sysml --source Model.xmi \
  --reject-layout-loss --validate-with sysml
```

| Option | What it checks | When it fails |
|---|---|---|
| `--model FILE` | The file's SHA-256 digest and size are the ones the report records for the model the run wrote, and so are those of each image file the report lists, read beside the model; an image file reached through a symbolic link, or through a linked directory below the model's, is not read, and a report naming an image file with a Windows drive in it (`D:a.png`) is not a valid report | Exit 2: the report is not this model's, an image file is reached through a link, or the report names a file that is not beside the model |
| `--source FILE` | The file's digest and size are the ones the report records for the SysML v1 input | Exit 2: the report is not this input's |
| `--reject-layout-loss` | The report's layout summary counts no diagram content left unwritten | Exit 1, printing the nonzero counts |
| `--validate-with SYSML` | `SYSML -validate FILE` exits 0 for the `--model` file, which the option requires | Exit 1, printing the tool's exit status, when the tool runs and exits otherwise. Exit 2 when the tool cannot be started (no such file, not executable): nothing was validated |
| `--validate-timeout SECONDS` | The `--validate-with` tool finishes within this many seconds (600 unless given) | Exit 2: the tool, and on POSIX systems every process it started, is stopped, and nothing was validated. The tool is stopped the same way when the checker itself is interrupted |

On Windows, `--model` and `--source` refuse some path forms before opening anything, so the checker never waits on a pipe or a device. A path that begins `\\?\` (`\\?\UNC\` included) or `\\.\`, and a device name such as `CON` or `NUL` in any directory and with any extension, exits 2 with `is not a regular file`, even where the path names an ordinary file. Give the file as an ordinary drive path, a relative path or a plain UNC path (`\\server\share\model.sysml`). On Windows the checker asks whether each step of an image file's path is a link or a junction before opening the file, so a step replaced by a link between the question and the open is not caught there; on POSIX systems each step is opened inside the one before and no such moment exists.

The checker prints the verdict counts and the entries that break the chosen rule. Its exit status lets a script or CI job act on the result:

| Exit status | Meaning |
|---|---|
| 0 | No selected verdict occurred, the report records mapped or approximated content, and every check asked for passed |
| 1 | At least one selected verdict occurred, or `--reject-layout-loss` or `--validate-with` rejected |
| 2 | The report or command arguments were invalid, or the report was not written for the `--model` or `--source` file |

Without `--reject`, only unmapped entries cause rejection. Explicit selections replace that default: `--reject approximated` alone allows unmapped entries. To reject both, name both as in the example above.

There is no configuration file. A team can share its command in a script or CI job. Existing migration options such as `-strict` and `-portable` still control the generated output separately.

Retain the `&&` between commands. The rule is one, for every kind of output: **a report is one to check only after the migration that wrote it exited 0.** After any other exit, nothing about the file at the `-migration-report` path is promised. It may be absent, empty, an earlier run's report or a complete new one, and the checker can accept the last two.

As an illustration, not a contract, this is what the migration does in the common case: `-o` names a local file, and `-migration-report` names a regular file of its own that is not also the model, the output, the results, the layout export or the sync state.

1. Before it reads the model, it withdraws a report an earlier run left there: it removes the file; where the directory lets no file be removed, it empties the file to zero bytes; where it can do neither, it exits 2 naming the file, which stays as it was.
2. It migrates and writes the model. A failure here (an unparseable source, a model that cannot be written) exits 2 before any report is written, so the path holds what step 1 left.
3. After the model, it writes the report and the `-migration-results` file. A failure here exits 2 and can leave the report either unwritten or complete. With results that cannot be written, a report that is a new file is not put in place, while one written into the file step 1 emptied already is.
4. It exits 0, or 3 when the report has entries and none is mapped or approximated (every entry is unmapped or skipped). The checker exits 2 on such a report.

Other cases differ. Where the report path also names the output, the run is refused with exit 2 and the file there, which may be an earlier report, is left untouched. A migration pushed to a repository branch (`-o` naming a branch URL) that has nothing mapped or approximated to push writes its report, pushes nothing and exits 2.

The checker cannot see the migration's exit status, so without `--model` only `&&` applies the rule. With `--model`, a report that records other bytes than the model's is refused: one left by an earlier run that wrote a different model, or one moved or copied beside another model. The digests bind bytes, not a run. A report of an earlier run is accepted against a later model that is byte for byte the same, and `--model` does not show that the run exited 0: a run that wrote its model and report and then failed to write its `-migration-results` file leaves a report that matches its model. So `&&` stays with `--model` too.

## What the checker promises

The checker is a policy evaluator with a fixed command line and a fixed reading of the report:

- **Command.** One report path and a repeatable `--reject` naming `approximated`, `unmapped` or `skipped`; without it, `unmapped`. The options `--model FILE`, `--source FILE`, `--reject-layout-loss`, `--validate-with SYSML` and `--validate-timeout SECONDS` add the checks tabulated above; `--validate-with` without `--model` is a command line the checker cannot parse. The exit statuses are the three above. A report that is missing, unreadable or invalid is reported on standard error as one `migration acceptance:` line. A command line the checker cannot parse (an unknown `--reject` value, a missing or extra report path) is reported by Python's argument parser instead: its usage text and an error line, without that prefix.
- **Layout field.** `layout`, when present, is an object; `null` is malformed like any other value that is not one and exits 2. Only a report without the field has no layout summary.
- **Report fields read.** The top-level `entries` array and, in each entry, the strings `id`, `kind`, `name` and `verdict`, with `verdict` one of `mapped`, `approximated`, `unmapped` and `skipped`. These are the fields `-migration-report` writes for every entry of a report whose name ends in `.json`.
- **Format version.** `formatVersion` is `1` in every report this release writes. The checker reads version 1 and reports without the field, which earlier releases wrote; any other value exits 2. The version moves when a field read here is removed or changes meaning, not when a field is added.
- **Binding fields.** `input` and `output`, each `{sha256, bytes}`: the lowercase hexadecimal SHA-256 digest and the size of the v1 document read and of the model written. `files` maps each image file the run wrote, by its `/`-separated path relative to the model's directory, to the same pair. `--model` and `--source` exit 2 on a report without the field they compare, which is every report of an earlier release. On Windows they also exit 2, with `is not a regular file`, for a `\\?\` or `\\.\` path or a device name, as stated under the option table. A migration pushed to a repository branch records the digest of the bytes it pushed; there is no file to give `--model`.
- **Layout fields.** With `--reject-layout-loss`, these counts of the `layout` summary reject when any is nonzero: `diagramsUnmatched`, `geometryOmitted`, `placementsUnexposed`, `placementsDangling`, `routesUnexposed`, `routesDangling`, `malformed`, `picturesUndrawn`, and the totals of `unsupported` and `dropped`. A report with no `layout` summary, written when the migration read no layout, records no loss and is not rejected for it; the output says which case applied.
- **Other fields.** Any other field of the report, of an entry or of the layout summary is ignored, so a report that gains fields is still read. A rejected entry is printed whole, with the fields the checker does not read.
- **Unknown input.** A verdict outside the four, a missing field, a binding or layout field of the wrong shape, or a report with no mapped or approximated entry exits 2, whether or not the option that reads the field was given. A report the checker does not understand is never accepted.

The checker reads the report, the `--source` file when one is named, and the `--model` file and the image files beside it when one is named; `--validate-with` has the tool read the model. It never sees the migration's exit status, which is why it belongs after `&&`.

## The few concepts we need

| Term | Plain meaning |
|---|---|
| Transformation options | Choices that affect the model produced, such as strict output |
| Artifact | A file produced by migration: the model, report or an image |
| Finding | A fact about what happened to source content |
| Verdict | The broad outcome: mapped, approximated, unmapped or skipped |
| Reason | The explanation for that outcome |
| Report | The findings collected together |
| Acceptance policy | The team's rule, such as “reject unmapped content” |
| Decision | Whether the report meets that rule, and which entries break it |

## How the code should be organized

The intended split is small:

```text
Source + transformation options
              |
           Migrate
              |
       Model files + report
                        |
                Report + team rule
                        |
                     Evaluate
                        |
              Decision + explanations
```

The Go migrator already produces the model and report. The Python checker already applies a verdict rule.

The checker now separates evaluation from file reading and printing:

```text
evaluate(report, policy) -> decision
```

That function returns the decision and rejected entries. `check_binding`, `layout_loss` and `validate_model` are separate functions beside it, one per opt-in check. Command-line code handles files, messages and exit statuses. This makes the same rules easier to test and reuse.

## What “accepted” does not tell us

Acceptance means **“the report records some mapped or approximated content, none of the selected verdicts appeared, and each check asked for passed.”** This does not independently prove a successful migration. What each problem needs, and what the checker does about it:

| Problem | Example | What we need |
|---|---|---|
| Nothing useful was produced | Every entry was skipped or unmapped | The checker now refuses this report; migration completion and actual output are still unverified |
| Migration did not succeed but a report is at the path | A failed rerun left an earlier report in place, or the run failed after writing its report | Stop on the migration's nonzero exit; a report alone cannot establish success |
| The report belongs to another run | Yesterday's report is checked against today's model | `--model` and `--source` refuse it when the bytes differ: the report records the digests of the input, the model and the image files. A report of another run over the same bytes is not told apart |
| Diagram content was not written | An export's diagram matches no view, or a route is pinned to nothing | `--reject-layout-loss` rejects on the layout summary's counts |
| The output does not load | The written notation has an unresolved reference | `--validate-with` rejects unless the named `sysml` validates the model |
| A verdict is too broad | Inventing a name and changing behavior can both be approximations | More specific reasons, when a team needs to distinguish them |

A file fingerprint, also called a **digest**, can detect that a file changed or was swapped. It does not prove the file is authentic or the migration is correct: whoever can rewrite the model can rewrite the report beside it.

The layout check reads the counts the migrator reports; it does not compare drawings. `--validate-with` shows that the named `sysml` loads the model without errors, not that a different tool does or that the model behaves as the v1 model did. The `-migration-results` file and the `-layout` export are not bound: a report cannot show which layout export its layout summary was counted from. Passing the checker is not proof of preserved behavior.

## What to do next

1. **Exercise the evaluator.** A separate function now applies the policy; verify it against real reports.
2. **Verify detached reports.** Done for the model, its image files and the input, with `--model` and `--source`. Evidence that the run exited 0, and a binding for the results file, remain open.
3. **Try real models.** Use a fully mapped Block model and a model with known losses, under default, strict and portable migration modes.
4. **Add detail only when needed.** Introduce more specific reasons when a real workflow requires them. The report format is versioned; move the version rather than change the meaning of a field.

Keep configuration small. We do not yet need team profiles, per-element exceptions, custom mapping plugins or a policy language. Loading external model dependencies would be a separate migration feature.

## How we will test it

- A faithful model passes; a model containing a rejected verdict fails and identifies the affected element.
- Changing the acceptance rule changes only the decision, never the generated files.
- Malformed reports, unknown verdicts and missing required entry fields cannot silently pass. Ledger completeness remains a separate unverified property.
- The chained workflow stops on a failed migration. In the cases the suite runs, an output-write failure and a failed rerun in a writable directory leave no report for the standalone checker to accept.
- Reports with no mapped or approximated entry cannot pass checking.
- Rejected results keep their report and model available for review.
- File matching detects an old, missing or modified model, image file or input.
- An unsupported report format version cannot pass; an unversioned report passes the verdict policy and cannot be bound.
- Layout loss rejects only when asked, and a model the validating tool refuses is rejected.

The focused tests exercise report validation, policy evaluation, command handling, the fields the checker ignores, format versions, binding, layout loss and the validation tool's verdict. The real-model suite runs a minimal Block and the vehicle fixture under default, strict, portable and combined modes, checks three policies per report, and verifies file fingerprints remain unchanged. It also tests the chained workflow's acceptance and rejection results and its behavior when migration fails, binds real reports to their models and inputs, checks that a report of another run and a model edited after its run are refused, rejects the layout loss of a real MTIP export, and validates real output with the binary under test.

The failure cases the suite runs, each with a local output file and a report path of its own, have these outcomes:

- An unparseable source in a fresh directory leaves no report.
- An output-write failure leaves no report.
- A failed rerun in a writable directory removes the earlier run's report and keeps its model.

The `&&` workflow does not start the checker after a migration failure, and in these three cases the standalone checker exits 2 for the missing report.

The suite also runs the failures that do leave a file at the report path:

- A report path that also names the output is refused, and the earlier report stays byte-identical. The checker accepts it alone and refuses it against the input of the refused run.
- In a directory that lets no file be removed, a failed rerun empties the earlier report, which the checker refuses.
- In the same directory, a run whose results cannot be written exits 2 after writing a complete report. The checker accepts it with `--model`: it is that model's report.
- A report the run can neither remove nor empty stays as the earlier run wrote it. The checker accepts it alone and refuses it against the failed run's input.
- A migration with nothing mapped or approximated exits 3 and leaves a report the checker refuses.

The Go suite covers the remaining one: a migration pushed to a repository branch with nothing to push writes its report and exits 2 (`TestMigratePushRefusesAMigrationThatWroteNothing`). The permission cases are skipped when the suite runs as the superuser, who writes through a read-only directory.

```bash
make build-sysml
python3 scripts/migration-acceptance-test.py
python3 scripts/migration-acceptance-integration-test.py --sysml bin/sysml
```

The integration command requires an existing binary and a POSIX shell (`sh`) and fails rather than skipping when either is absent. The migration shard in `.github/workflows/pr.yml` runs both suites against a freshly built binary. The focused suite is also included in `make scripts-coverage`.

These checks do not establish report completeness or authenticity, or prove equivalent behavior. Current validation results and review status are recorded on [pull request #2899](https://github.com/Open-MBEE/OpenSysML/pull/2899).

## Tracking

- [Goal and scope: issue #2897](https://github.com/Open-MBEE/OpenSysML/issues/2897)
- [Real-model validation: issue #2898](https://github.com/Open-MBEE/OpenSysML/issues/2898)

## Where to look

- [Checker](../../scripts/migration-acceptance.py), [focused tests](../../scripts/migration-acceptance-test.py) and [real-model tests](../../scripts/migration-acceptance-integration-test.py)
- [Go migration entry point](../../internal/translate/convert/migrate.go) and [report definitions](../../internal/translate/migrate/report.go)
- [OMG research and configuration plan](sysml-v1-migration-configuration-plan.md)
- [Research on similar tools](migration-policy-patterns-research.md)

The research informs this proposal. Actual team needs still need to be tested with representative models.
