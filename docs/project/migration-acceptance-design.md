# Migration acceptance: how it works and what comes next

**Status:** an experiment on the feature branch. The checker is separate from the migrator; it is not built into the shipped CLI or clients.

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

There are two separate commands:

```bash
# Produce the v2 model and a JSON report.
sysml Model.xmi -migrate sysml -o Model.sysml -migration-report Model.report.json

# Check whether the report meets the team's rule.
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

Run the checker only after migration succeeds, using fresh output paths so an old report cannot be mistaken for the new one.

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

The Go migrator already produces the model and report. The experimental Python checker already applies a verdict rule.

The checker now separates evaluation from file reading and printing:

```text
evaluate(report, policy) -> decision
```

That function returns the decision and rejected entries. Command-line code handles files, messages and exit statuses. This makes the same rules easier to test and reuse.

## What “accepted” does not yet tell us

Today, acceptance means **“the report records some mapped or approximated content, and none of the selected verdicts appeared.”** This does not independently prove successful migration or useful output. Gaps remain before using it as a dependable gate:

| Problem | Example | What we need |
|---|---|---|
| Nothing useful was produced | Every entry was skipped | The checker now refuses this report; migration completion and actual output are still unverified |
| The report belongs to another run | Yesterday's report is checked against today's model | A way to connect the report to the exact files reviewed |
| A verdict is too broad | Inventing a name and changing behavior can both be approximations | More specific reasons, when a team needs to distinguish them |

A file fingerprint, also called a **digest**, can detect that a file changed or was swapped. It does not prove the file is authentic or the migration is correct.

The checker also does not independently assess layout-summary losses or prove that another tool can load the output. Passing it is not proof of preserved behavior.

## What to do next

1. **Exercise the evaluator.** A separate function now applies the policy; verify it against real reports.
2. **Define when evaluation is valid.** Decide how failed migrations and reports with no useful output should be handled.
3. **Try real models.** Use a fully mapped Block model and a model with known losses, under default, strict and portable migration modes.
4. **Add detail only when needed.** Introduce more specific reasons or file fingerprints when a real workflow requires them. Version the report format before promising a stable shared format.

Keep configuration small. We do not yet need team profiles, per-element exceptions, custom mapping plugins or a policy language. Loading external model dependencies would be a separate migration feature.

## How we will test it

- A faithful model passes; a model containing a rejected verdict fails and identifies the affected element.
- Changing the acceptance rule changes only the decision, never the generated files.
- Invalid or incomplete report input cannot silently pass.
- Failed migrations and all-skipped reports follow an explicit, tested rule.
- Rejected results keep their report and model available for review.
- Future file matching detects an old, missing or modified artifact.

Ten Python tests pass, including the extracted evaluator and reports with no mapped or approximated content. Real-model migration and the repository Go checks have not run in that environment because `go` and `gofmt` were unavailable. The checks above describe the remaining work.

## Tracking

- [Goal and scope: issue #2897](https://github.com/Open-MBEE/OpenSysML/issues/2897)
- [Real-model validation: issue #2898](https://github.com/Open-MBEE/OpenSysML/issues/2898)

## Where to look

- [Experimental checker](../../scripts/migration-acceptance.py) and [tests](../../scripts/migration-acceptance-test.py)
- [Go migration entry point](../../internal/translate/convert/migrate.go) and [report definitions](../../internal/translate/migrate/report.go)
- [OMG research and configuration plan](sysml-v1-migration-configuration-plan.md)
- [Research on similar tools](migration-policy-patterns-research.md)

The research informs this proposal. Actual team needs still need to be tested with representative models.
