# NPR7120 library — design

Status: **implemented.** `internal/workspace/libs/stdlib/OpenSysML Libraries/NPR7120.sysml` —
maintained upstream at Open-MBEE/OpenSysML-Extensions-Library and vendored here pinned by
`scripts/extension-libraries-pin.sh` — is bundled with the other OpenSysML extensions, enters the
same conformance, strict-notation and snapshot gates, and is exercised by
`examples/npr7120-demo/npr7120-demo.sysml` (`TestExamplesAnalyseCleanly`). It builds on the
[NPR7123 library](npr7123-library.md), whose life-cycle phases and key decision points it fills in.

## The problem

NASA NPR 7120.5F, *NASA Space Flight Program and Project Management Requirements*
([NODIS](https://nodis3.gsfc.nasa.gov/displayDir.cfm?c=7120&s=5F&t=NPR)), is the procedural
requirement every NASA space flight program and project is managed and assessed against. NODIS
lists NASA Interim Directive NID 7120.148 (effective 2024-12-09) as holding the NPR's most recent
requirements, and the library follows the NID's text. The NPR names four program types and three
project categories (§2.1); four life cycles (Figures 2-2 to 2-5) with their stages, phases, key
decision points (KDPs) and life-cycle reviews, each KDP with an expected maturity state and each
review with its objectives (Tables 2-3 to 2-6); the Decision Authority, the management councils
and the Standing Review Board that oversee them (§2.3); the documents that authorize and commit
the work (§2.2.3, §2.4); and in Appendix C the *Compliance Matrix* — one row per requirement and
per required product, with `FC`, `T` or `NA`, a justification and an approval — that a program or
project attaches to its Formulation Agreement or Plan (§2.2.10).

NPR 7123.1D defers the life cycles to this NPR, and the `NPR7123` library accordingly keeps
`LifeCyclePhase` and `KeyDecisionPoint` thin. A project that models its systems engineering with
`NPR7123` needs the program-management half in the same model: which KDP a review informs, who
decides there, which document records the decision, and Table C-1 generated from the model.

## Design

**The NPR's names and numbers first**, as for `NPR7123`: every concept keeps the NPR's name,
numbering and, where the NPR defines the term or states a requirement, its words (the text is a
work of the United States Government). The library is non-normative and nothing in it is stricter
than the NPR's text. Each artefact is a definition specialising the native SysML type or the
`NPR7123` definition, an abstract base usage, and a `SemanticMetadata` keyword applying both:

```sysml
#spaceFlightProject part pathfinder { :>> category = ProjectCategory::category3; }
#spaceFlightKeyDecisionPoint occurrence kdpC : KDPC;      // designation "KDP C", closes phaseB
#spaceFlightLifeCycleReview action pdr : ProjectPDR {     // kind PDR, requires the SRB
    ref occurrence :>> keyDecisionPoint = kdpC;
}
```

| NPR 7120.5F | Library element |
| --- | --- |
| §2.1.2, program types | `ProgramKind` (`singleProject`, `uncoupled`, `looselyCoupled`, `tightlyCoupled`); `SpaceFlightProgram :> Part` with `kind`, `lifeCycle`, `decisionAuthority`, `governingPMC`, `projects` |
| §2.1.3, Table 2-1, project categories | `ProjectCategory` (`category1`…`category3`, each doc stating its Table 2-1 cells); `SpaceFlightProject :> Part` with `category`, `phase`, `decisionAuthority`, `governingPMC` |
| §2.2.1, Figures 2-2 to 2-5, the life cycles | `LifeCycleKind`; `LifeCycleStage` (`preFormulation`, `formulation`, `implementation`); `ProjectPhase` (`prePhaseA`…`phaseF`), each literal carrying the figure's `title` and its `stage` |
| §2.2.7, Tables 2-3 to 2-5, key decision points | `SpaceFlightKeyDecisionPoint :> NPR7123::KeyDecisionPoint` (`lifeCycle`, `closes`, `decisionAuthority`, `governingPMC`, `decisionMemorandum`); `KeyDecisionPoints` holds one definition per KDP — KDP 0, I, II of an uncoupled or loosely coupled program, KDP 0…IV and n of a tightly coupled one, KDP A…F and En of a project or single-project program — fixing the `designation` and documenting the table's expected maturity state |
| §2.2.4–2.2.5, Tables 2-3 to 2-5, life-cycle reviews | `SpaceFlightLifeCycleReview :> NPR7123::LifeCycleReview` (`lifeCycle`, `requiresStandingReviewBoard`, `standingReviewBoard`); `LifeCycleReviews` holds one definition per table row, fixing the `NPR7123::ReviewKind` and documenting the table's objectives; `AssessmentCriterion` holds the six criteria of §2.2.4 |
| Table 2-6, other reviews | `OtherReview :> Action` with `SystemAcceptanceReview`, `SafetyAndMissionSuccessReview`, `LaunchReadinessReview` |
| §2.3, oversight and approval | `DecisionAuthority :> Part` with `DecisionAuthorityKind`; `ManagementCouncil` with `ManagementCouncilKind` (APMC, DPMC, CMC, ICMC); `StandingReviewBoard` |
| §2.2.3, §2.4, authority documents | `AuthorityDocument :> Document, NPR7123::WorkProduct` with `PreFormulationApprovalLetter`, `FormulationAuthorizationDocument`, `ProgramCommitmentAgreement`, `FormulationAgreement`, `ProgramPlan`, `ProjectPlan` and `DecisionMemorandum` (`managementAgreement`, `jointConfidenceLevelPercent`, `establishesAgencyBaselineCommitment`) |
| Appendix C, Table C-1, the requirements | `PMRequirements` holds every row as a `PMRequirement` definition (doc = statement; `id`, `requirementOwner`, `tailoringDelegated`, `appliesToMDAA`, `appliesToCenterDirector`, `appliesToProgramOrProjectManager`): the 55 requirement statements of chapters 2 and 3 as `<'2.2.10'> Req2_2_10`, and the 186 required products of the Appendix I tables in `TableI1`…`TableI7` |
| Appendix C, compliance | `@PMCompliance { comply; justification; approval }` on a requirement usage, reusing `NPR7123::ComplyKind`; `PMComplianceEntries`/`PMComplianceRegister` queries; `PMComplianceMatrix :> Document`; `PMComplianceMatrixView` |

**One life cycle, two libraries.** Nothing in `NPR7123` changes. A KDP here *is* an
`NPR7123::KeyDecisionPoint` and a review here *is* an `NPR7123::LifeCycleReview`, so a model can
mix the two vocabularies, an `NPR7123` review can name an `NPR7120` KDP through
`keyDecisionPoint`, and `passes.NPR7123Pass` audits a review typed by an `NPR7120` definition
for the NPR 7123.1D criteria and minimum products of the kind that definition fixes. The phases
are a separate enumeration, `ProjectPhase`, rather than a redefinition of
`NPR7123::LifeCyclePhase`: the NPR separates *stages* (which every life cycle has) from *phases*
(which only projects and single-project programs have), where the `NPR7123` enumeration mixes
both, and a KDP states the phase it `closes` beside the inherited `phase`.

**Compliance matrix.** `PMComplianceMatrix` follows `NPR7123::ComplianceMatrix`: a model
specialises it and binds `root` to the usage holding its entries
(`calc rows : PMComplianceRegister { in :>> root = complianceEntries; }`). The register projects
the ten columns of Table C-1; the statement, owner, delegation and applicability come from the
library's definition (`type.documentation` and the definition's bound attributes), the last
three columns from the project's `@PMCompliance` annotation.

**No new checks.** The NPR's model-checkable review facts are NPR 7123.1D's and are already
audited. What NPR 7120.5 adds — whether an entry is needed for a row — depends on the program
type, the project category and the tailoring the Decision Authority has agreed, which the matrix
records rather than a tool decides; a rule the NPR does not state is not added at any severity.

## Alternatives considered

- **Extending `NPR7123::LifeCyclePhase` and `KeyDecisionPoint` in place.** Rejected: the `NPR7123`
  library describes NPR 7123.1D, which only illustrates the life cycles; the concrete ones belong
  with the NPR that defines them, and a project using only NPR 7123.1 should not inherit them.
- **One KDP definition with a `designation` enumeration.** Rejected: "KDP I" means a different
  decision in a tightly coupled program than in an uncoupled one, and each has its own expected
  maturity state, so each is its own definition.
- **A separate comply-code enumeration.** Rejected: Appendix C uses the `FC`, `T`, `NA` of NPR
  7123.1D's Appendix H, so `NPR7123::ComplyKind` is reused.
- **Product rows as work-product items rather than requirements.** Rejected for the matrix:
  Table C-1 lists each required product as a row to comply with, so each is a requirement
  definition a project annotates like any other row.

## Known limitations

- The per-review maturity cells of the Appendix I tables are not modelled; Table C-1 carries each
  product's baseline point in its statement. The templates of Appendices D to H and J and the
  roles and responsibilities of chapter 3 are not modelled either.
- Products the Appendix I tables mark Best Practice are not in Table C-1 and so not in the
  library, which is why product row numbers skip.
- Table C-1 marks the PM column of paragraph 2.2.5.a `A1` without printing a note 1; the library
  reads it as applicable.
- The library follows NID 7120.148, whose printed expiration date is 2025-12-09; NODIS still
  lists it as the NPR's current text. A revision of the NPR needs a library revision.
- NPR 7120.8 (research and technology) and NPR 7120.7 (IT and institutional infrastructure) life
  cycles are out of scope.
