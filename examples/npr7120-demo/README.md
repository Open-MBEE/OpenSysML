# NPR 7120.5 demo

[`npr7120-demo.sysml`](npr7120-demo.sysml) takes the *Dust Lidar Pathfinder* of the
[NPR 7123.1 demo](../npr7123-demo/README.md) through NASA NPR 7120.5F, the space flight program
and project management requirements, using the bundled
[`NPR7120`](../../docs/project/npr7120-library.md) library. The project is a Category 3 project
of an uncoupled program, in Phase B: KDP A and KDP B are behind it and KDP C is planned.

```sysml
#spaceFlightProject part dustLidarPathfinder {
    :>> category = ProjectCategory::category3;
    :>> phase = ProjectPhase::phaseB;
    part :>> decisionAuthority = scienceMDAA;
}
#spaceFlightKeyDecisionPoint occurrence kdpB : KDPB {
    ref part :>> decisionMemorandum = kdpBMemorandum;
}
#spaceFlightLifeCycleReview action srr : ProjectSRR {
    ref occurrence :>> keyDecisionPoint = kdpB;
    ref part :>> standingReviewBoard = pathfinderSRB;
}
requirement earnedValue : Req2_2_8 {
    @PMCompliance { comply = ComplyKind::notApplicable; justification = "…"; }
}
```

| Package | What it holds |
| --- | --- |
| `Program and Project` | the `#spaceFlightProgram`, the `#spaceFlightProject` with its category and phase, the `#decisionAuthority`, the governing `#managementCouncil` and the `#standingReviewBoard` |
| `Authority Documents` | the Formulation Authorization Document, the Formulation Agreement, the Project Plan in preparation and the KDP B Decision Memorandum, each an `#authorityDocument` with its maturity |
| `Life Cycle` | KDP A, KDP B and the planned KDP C, typed by the library's `KDPA`…`KDPC`; the MCR, the SRR and the MDR, typed by `ProjectMCR`, `ProjectSRR` and `ProjectMDROrSDR`, each naming the KDP it informs and stating NPR 7123.1 criteria and minimum products |
| `Compliance Entries` | `@PMCompliance`-annotated usages of the Table C-1 requirements the project has dispositioned: `FC`, a tailored entry with its justification and approval, and a non-applicable one with its justification |
| `Compliance Matrix` | a `PMComplianceMatrix` document whose table is Table C-1 generated from the entries |

## From the command line

Analyse the model:

```bash
./bin/sysml examples/npr7120-demo/npr7120-demo.sysml -validate
```

A review typed by an `NPR7120` definition is an `NPR7123::LifeCycleReview` of the kind the
definition fixes, so `-validate` also runs the NPR 7123.1D checks over the MCR, the SRR and the MDR: drop
the SRR's `sempAtSRR` and `npr7123-review-missing-minimum-product` names the missing SEMP.

Render the compliance matrix (Markdown by default; `-doc-form html` or `pdf` for the others):

```bash
./bin/sysml examples/npr7120-demo/npr7120-demo.sysml \
    -render-document "'Dust Lidar Pathfinder Management'::'Compliance Matrix'::'Pathfinder PM Compliance Matrix'"
```

The document's one table is Table C-1 over the project's entries; the statement column is
abridged here:

```markdown
| Para # | NPR 7120.5 Requirement Statement | Requirement Owner | Delegated | MDAA | CD | PM | Comply? | Justification | Approval |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 2.2.1 | Program and project managers shall follow their appropriate life cycle… | NASA AA | false | false | false | true | fullyCompliant |  |  |
| 2.2.5 | Program or project managers and an independent Standing Review Board (… | NASA AA | false | false | false | true | tailored | SIR and ORR are combined into one review with the SRB; … | NASA Associate Administrator |
| 2.2.8 | Projects, single-project programs (and other programs at the discretion… | OCFO-SID | false | true | false | true | notApplicable | The project's life-cycle cost is below the $250M threshold for EVM. |  |
| … | | | | | | | | | |
| Table I-4 T.3 | Project-Level, System, and Subsystem Requirements [Baseline project-level… | OCE | true | false | false | true | fullyCompliant |  |  |
```

The requirement statement, owner, delegation and applicability are read from the library's
requirement definition, so the NPR's text is stated once, in the library.
