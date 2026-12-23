# Migration acceptance: how it works and what comes next

**Status:** supported as an acceptance-policy evaluator for a report from a migration that exited successfully, under the [contract below](#what-the-checker-promises). It is not a detached migration gate. The checker is separate from the migrator; it is not built into the shipped CLI or clients.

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

The migration command produces the files. The checker only reads the report: it does not change the model or how migration works.

The checker prints the verdict counts and the entries that break the chosen rule. Its exit status lets a script or CI job act on the result:

| Exit status | Meaning |
|---|---|
| 0 | No selected verdict occurred and the report records mapped or approximated content |
| 1 | At least one selected verdict occurred |
| 2 | The report or command arguments were invalid |

Without `--reject`, only unmapped entries cause rejection. Explicit selections replace that default: `--reject approximated` alone allows unmapped entries. To reject both, name both as in the example above.

There is no configuration file. A team can share its command in a script or CI job. Existing migration options such as `-strict` and `-portable` still control the generated output separately.

Retain the `&&` between commands. The rule is one, for every kind of output: **a report is one to check only after the migration that wrote it exited 0.** After any other exit, nothing about the file at the `-migration-report` path is promised. It may be absent, empty, an earlier run's report or a complete new one, and the checker can accept the last two.

As an illustration, not a contract, this is what the migration does in the common case: `-o` names a local file, and `-migration-report` names a regular file of its own that is not also the model, the output, the results, the layout export or the sync state.

1. Before it reads the model, it withdraws a report an earlier run left there: it removes the file; where the directory lets no file be removed, it empties the file to zero bytes; where it can do neither, it exits 2 naming the file, which stays as it was.
2. It migrates and writes the model. A failure here (an unparseable source, a model that cannot be written) exits 2 before any report is written, so the path holds what step 1 left.
3. After the model, it writes the report and the `-migration-results` file. A failure here exits 2 and can leave the report either unwritten or complete. With results that cannot be written, a report that is a new file is not put in place, while one written into the file step 1 emptied already is.
4. It exits 0, or 3 when the report has entries and none is mapped or approximated (every entry is unmapped or skipped). The checker exits 2 on such a report.

Other cases differ. Where the report path also names the output, the run is refused with exit 2 and the file there, which may be an earlier report, is left untouched. A migration pushed to a repository branch (`-o` naming a branch URL) that has nothing mapped or approximated to push writes its report, pushes nothing and exits 2.

The checker cannot see the migration's exit status or tie a report to the model beside it, so only `&&` applies the rule, and a report moved or copied elsewhere needs stronger verification.

## What the checker promises

The checker is a policy evaluator with a fixed command line and a fixed reading of the report:

- **Command.** One report path and a repeatable `--reject` naming `approximated`, `unmapped` or `skipped`; without it, `unmapped`. The exit statuses are the three above. A report that is missing, unreadable or invalid is reported on standard error as one `migration acceptance:` line. A command line the checker cannot parse (an unknown `--reject` value, a missing or extra report path) is reported by Python's argument parser instead: its usage text and an error line, without that prefix.
- **Report fields read.** The top-level `entries` array and, in each entry, the strings `id`, `kind`, `name` and `verdict`, with `verdict` one of `mapped`, `approximated`, `unmapped` and `skipped`. These are the fields `-migration-report` writes for every entry of a report whose name ends in `.json`.
- **Other fields.** Any other field of the report or of an entry is ignored, so a report that gains fields is still read. A rejected entry is printed whole, with the fields the checker does not read.
- **Unknown input.** A verdict outside the four, a missing field or a report with no mapped or approximated entry exits 2. A report the checker does not understand is never accepted.

The report carries no format version; the promise is the field set above. The checker reads the report only: it does not see the migration's exit status or the model files, which is why it belongs after `&&`.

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

That function returns the decision and rejected entries. Command-line code handles files, messages and exit statuses. This makes the same rules easier to test and reuse.

## What “accepted” does not tell us

Today, acceptance means **“the report records some mapped or approximated content, and none of the selected verdicts appeared.”** This does not independently prove successful migration or useful output. Gaps remain before using it as a dependable gate on a report checked apart from its migration:

| Problem | Example | What we need |
|---|---|---|
| Nothing useful was produced | Every entry was skipped or unmapped | The checker now refuses this report; migration completion and actual output are still unverified |
| Migration did not succeed but a report is at the path | A failed rerun left an earlier report in place, or the run failed after writing its report | Stop on the migration's nonzero exit; a report alone cannot establish success |
| The report belongs to another run | Yesterday's report is checked against today's model | A way to connect the report to the exact files reviewed |
| A verdict is too broad | Inventing a name and changing behavior can both be approximations | More specific reasons, when a team needs to distinguish them |

A file fingerprint, also called a **digest**, can detect that a file changed or was swapped. It does not prove the file is authentic or the migration is correct.

The checker also does not independently assess layout-summary losses or prove that another tool can load the output. Passing it is not proof of preserved behavior.

## What to do next

1. **Exercise the evaluator.** A separate function now applies the policy; verify it against real reports.
2. **Verify detached reports.** The chained workflow checks the migration's exit status. A report checked later needs evidence of completion and its connection to the output files.
3. **Try real models.** Use a fully mapped Block model and a model with known losses, under default, strict and portable migration modes.
4. **Add detail only when needed.** Introduce more specific reasons or file fingerprints when a real workflow requires them. Version the report format before promising a stable shared format.

Keep configuration small. We do not yet need team profiles, per-element exceptions, custom mapping plugins or a policy language. Loading external model dependencies would be a separate migration feature.

## How we will test it

- A faithful model passes; a model containing a rejected verdict fails and identifies the affected element.
- Changing the acceptance rule changes only the decision, never the generated files.
- Malformed reports, unknown verdicts and missing required entry fields cannot silently pass. Ledger completeness remains a separate unverified property.
- The chained workflow stops on a failed migration. In the cases the suite runs, an output-write failure and a failed rerun in a writable directory leave no report for the standalone checker to accept.
- Reports with no mapped or approximated entry cannot pass checking.
- Rejected results keep their report and model available for review.
- Future file matching detects an old, missing or modified artifact.

The focused tests exercise report validation, policy evaluation, command handling and the fields the checker ignores. The real-model suite runs a minimal Block and the vehicle fixture under default, strict, portable and combined modes, checks three policies per report, and verifies file fingerprints remain unchanged. It also tests the chained workflow's acceptance and rejection results and its behavior when migration fails.

The failure cases the suite runs, each with a local output file and a report path of its own, have these outcomes:

- An unparseable source in a fresh directory leaves no report.
- An output-write failure leaves no report.
- A failed rerun in a writable directory removes the earlier run's report and keeps its model.

The `&&` workflow does not start the checker after a migration failure, and in these three cases the standalone checker exits 2 for the missing report. Cases that do leave a file are described under [What works today](#what-works-today). These tests do not implement report-to-output verification.

```bash
make build-sysml
python3 scripts/migration-acceptance-test.py
python3 scripts/migration-acceptance-integration-test.py --sysml bin/sysml
```

The integration command requires an existing binary and a POSIX shell (`sh`) and fails rather than skipping when either is absent. The migration shard in `.github/workflows/pr.yml` runs both suites against a freshly built binary. The focused suite is also included in `make scripts-coverage`.

These checks do not establish report completeness, associate a detached report with output bytes, or prove equivalent behavior. Current validation results and review status are recorded on [pull request #2899](https://github.com/Open-MBEE/OpenSysML/pull/2899).

## Tracking

- [Goal and scope: issue #2897](https://github.com/Open-MBEE/OpenSysML/issues/2897)
- [Real-model validation: issue #2898](https://github.com/Open-MBEE/OpenSysML/issues/2898)

## Where to look

- [Checker](../../scripts/migration-acceptance.py), [focused tests](../../scripts/migration-acceptance-test.py) and [real-model tests](../../scripts/migration-acceptance-integration-test.py)
- [Go migration entry point](../../internal/translate/convert/migrate.go) and [report definitions](../../internal/translate/migrate/report.go)
- [OMG research and configuration plan](sysml-v1-migration-configuration-plan.md)
- [Research on similar tools](migration-policy-patterns-research.md)

The research informs this proposal. Actual team needs still need to be tested with representative models.
