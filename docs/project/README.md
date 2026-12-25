# Project

The current state of the project: what is implemented, what is known to be missing, and
how a release is produced.

The conformance records below are engineering records rather than user documentation: they state
what each oracle measures, which divergences are deliberate, and which rows are still open. Where
the divergence census still keys its rows by a short row number, that number is a cross-reference
within these records and means nothing outside this repository.

- **[Spec compliance](https://runtime.opensysml.org/project/spec-compliance/)** ([sources](spec-compliance/README.md); the page is combined from them when the site is built) — faithful, approximate, or not implemented,
  rule by rule
- **[Implicit specialization audit](implicit-specialization-audit.md)** — every implied
  generalization against KerML/SysML §8.4 and the pilot's map, row by row
- **[Training examples](training-examples.md)** — the OMG corpus, adjudicated per file
- **[Pilot corpora gate](pilot-corpora.md)** — OpenSysML diagnostics on the three pinned OMG pilot
  corpora, ratcheted in CI
- **[RDF corpus round-trip gate](rdf-corpus-roundtrip.md)** — the notation → Turtle → notation →
  Turtle verdict of every model under `examples/`, ratcheted per file in CI
- **[Construct-cover corpus subset](construct-cover-subset.md)** — the 95 models under
  `examples/` that exhibit every syntactic construct the 880 do, and the
  `OPENSYSML_CORPUS_SUBSET` switch that makes the sweeps iterate them alone
- **[PSSM migration gate](pssm-migration.md)** — the SysML v1 migrator over the OMG PSSM test
  suite: the notation asserted to parse, the report's verdict totals ratcheted in CI
- **[QVTS gates](qvts-gates.md)** — the gates of Open-MBEE/qvts run against the `sysml` built
  here, in the merge queue and each night: the two tiers, the pin, and how to read a run
- **[TMT migration gate](tmt-migration.md)** — the SysML v1 migrator over the OpenMBEE TMT
  model: the measured per-verdict baseline, ratcheted in CI
- **[Pilot differential](pilot-differential.md)** — OpenSysML diagnostics compared against the OMG
  pilot implementation, advisory
- **[Spec-vs-pilot gap register](spec-pilot-gap-register.md)** — places where OpenSysML's
  behaviour rests on the pilot or on no clause, ranked by modeler impact, with the question each
  puts to the specification authors
- **[Pilot execution referee](pilot-execution-referee.md)** — how far the pinned pilot's
  execution surface reaches, and which behavior rows it can adjudicate
- **[API-JSON derived-property differential](api-json-differential.md)** — every corpus model's
  API element JSON compared property by property with the pinned pilot's export, bucketed per
  (metaclass, property) as a scorecard of the metamodel's derived properties
- **[Derived-property census](derived-property-census.md)** — for every served derivation rule,
  how many elements of the corpus models answer a value, answer nothing or are not derived through
  the symbol-backed Structure `GetElementProperties` reads, against the pinned pilot's export; the
  rules silent where the pilot answers are the gate's baseline
- **[PSSM referee](pssm-referee.md)** — the OMG PSSM state-machine test suite, translated by rule
  into SysML v2 notation and run against the runtime as an advisory oracle, its bucket counts
  gated in CI; never evidence of SysML v2 conformance
- **[Cross-MDK conformance suite](hideo-suite.md)** — hideo67/sysmlv2-tests, a common test suite
  for SysML v2 MDKs whose expectations are the pilot's, run on pull requests and daily against the Python and Go
  clients as a per-case ratchet; never evidence of SysML v2 conformance
- **[LLM authoring benchmark](llm-benchmark.md)** — how well language models write SysML v2 with
  `sysml -validate` in the loop, with and without the `sysml-mcp` tools; 50-task corpus, method and per-model results
- **[fUML referee](fuml-referee.md)** — the fUML reference implementation's activity tests as
  an advisory oracle for the action executor: how the pinned models, jar and expected-record
  are provisioned, the rules that translate each activity, the output-value oracle, and the
  adjudication of every row's bucket
- **[Behavior semantic oracle](behavior-semantic-oracle.md)** — action and state-machine
  conformance cases whose expected outcomes are derived by hand from the Kernel Semantic and
  Systems Library text rather than recorded from the executor, and the three the executor fails
- **[Pilot Xpect expectations](pilot-xpect.md)** — the pilot's own inline `.xt` assertions as a
  declared-intent oracle, advisory
- **[Grammar coverage](grammar-coverage.md)** — which OMG grammar productions the project's inputs
  exercise, judged by whether an input for each exists, advisory
- **[Grammar-to-metaclass map](grammar-metaclass-map.md)** — how OMG grammar productions relate to
  the metaclasses and features OpenSysML recognizes, with a location-based differential, advisory
- **[Library and prefix sweep](library-and-prefix-sweep.md)** — every Systems and Domain library
  feature read on an object, every Kernel Function Library function called, and every grammar prefix
  crossed with every usage kind, each probe bucketed by what the runtime answered and the gap classes
  the sweep found.
- **[Validation-constraint census](validation-constraints.md)** — which of the pilot's named
  validation constraints OpenSysML reports, each mapped to the pass and message that reports it,
  with a violating model as evidence; the figures and the name list are gated in CI
- **[Constraint census triage](constraint-census-triage.md)** — the census's ❔ unknown rows
  triaged against the Beta 2 specifications and the pinned pilot: which are already reported
  under another name, which cannot be violated in text, and which are launch-ready gaps.
- **[SysML v1 to v2 transformation census](sysml-v1-transformation-census.md)** — which of the OMG
  transformation model's 783 mapping classes the migrator carries out, each tied to the code and
  test that backs it; the figures and the mapping list are gated in CI
- **[Graphical notation census](graphical-notation-census.md)** — which of the 523 productions of
  the SysML v2 graphical notation (§8.2.3) the view renderers draw, each with the code and golden
  that backs it and every gap with its reason; the figures and the gap list are gated in CI
- **[Adjudications](adjudications.md)** — the divergences from the pinned pilot implementation we
  keep, the rows still open against it, and the reading behind each one
- **[Protocol state machines](protocol-state-machines.md)** — whether SysML v2 has a construct for
  UML's protocol state machine, which of its guarantees an exhibited state machine on a port or
  part already gives at run time, and the runtime follow-up that is left
- **[Element-scoped tier gating](element-scoped-tier-gating.md)** — how a pass opts out of
  document-wide skipping and gates itself per subject, and what that measured
- **[Declared errata overlay](errata-overlay.md)** — how a defect in the published reference
  material is declared, cited and applied to what the oracles read a second time
- **[Lossless library records](lossless-library-records.md)** — the record format
  and version-compatibility surface roadmap L3 needs, the measurements that chose it, and the rows
  it leaves open
- **[Expansion regions](expansion-regions.md)** — whether a multiplicity on a performed action
  usage fed by a `flow` is SysML v2's spelling of concurrent per-element performance, adjudicated
  against the specifications, the library, the corpora and the pilot, and closed: the iterative
  form is `for`, the parallel form is not SysML v2
- **[Bitwise complement](bitwise-complement.md)** — whether the unary `~` has a meaning a runtime
  can give it, adjudicated against the specification, the Kernel Function Library, the corpora
  and the pinned pilot, and closed abstract-only: the runtime keeps its typed refusal and the
  checker warns on every use
- **[Constraint-body steps and the `all T` extent](constraint-body-steps.md)** — what a
  constraint body's statements and the extent of a type mean, derived from KerML and SysML, what
  the runtime executes, and what it leaves tool-defined or refuses
- **[Exception handlers](exception-handlers.md)** — whether SysML v2 spells an exception handler
  or exception propagation, adjudicated against the specifications, the library, the corpora and
  the pilot, and closed as not a SysML v2 construct, with the idiom that covers the need — a
  result routed by `decide`, or a failure signal accepted beside the work and a `terminate`
- **[Exact-rational evaluation](exact-rational-evaluation.md)** — whether the evaluator should
  compute `Real`/`Rational` arithmetic exactly rather than in binary64, adjudicated against the
  pinned pilot and the specification text, and declined
- **[HTML document backend](html-document-backend.md)** — the design for rendering documents as
  semantic, styleable HTML straight from the document IR
- **[View rendering forms](view-rendering-forms.md)** — the view engine's writers over one
  rendering tree: why Graphviz DOT is offered next to Mermaid, what the DOT writer emits, and the
  surfaces that accept it
- **[OOSEM library](oosem-library.md)** — the object-oriented systems engineering method as a
  bundled OpenSysML library: what it defines, what it reuses from the standard domain libraries,
  and the prior art it was checked against
- **[MOSA library](mosa-library.md)** — the Modular Open Systems Approach as a bundled OpenSysML
  library: the statute's vocabulary, openness as metadata over the standard model, the
  interface control document and the warning-only checks
- **[NPR7123 library](npr7123-library.md)** — NASA NPR 7123.1D as a bundled OpenSysML library:
  the 17 common technical processes, life-cycle reviews with the Appendix G criteria, work-product
  maturity, TRLs, the active SE requirements, the generated compliance matrix and the warning-only
  checks
- **[NASASTD7009 library](nasastd7009-library.md)** — NASA-STD-7009B, the Standard for Models and
  Simulations, as a bundled OpenSysML library: the 43 M&S requirements, the criticality assessment
  matrix, the capability and results assessment factors, the report of M&S results, the generated
  Requirements Identification Matrix and the warning-only checks
- **[HDBK1009 library](hdbk1009-library.md)** — NASA-HDBK-1009A as a bundled OpenSysML library:
  the Handbook's metamodel in SysML v2 terms, the verification and validation vocabulary, the
  generated requirements, verification and validation matrices and the warning-only checks
- **[NPR7150 library](npr7150-library.md)** — NASA NPR 7150.2D as a bundled OpenSysML library:
  the software classes, the SWE requirements, the Requirements Mapping Matrix with per-class
  applicability, the NASA-STD-8739.8B software assurance tasks, the generated mapping matrix and
  the warning-only checks
- **[NPR7120 library](npr7120-library.md)** — NASA NPR 7120.5F as a bundled OpenSysML library:
  program types and project categories, the four life cycles with their phases, key decision
  points and life-cycle reviews, oversight roles, authority documents, the Table C-1 requirements
  and the generated compliance matrix
- **[StateMachines library](statemachines-library.md)** — pseudostates as bundled
  `SemanticMetadata`, so a state machine's `choice`, `junction` and history pseudostates
  spell standard, conforming SysML v2
- **[Performance: `develop` before 0.14.0 against 0.13.0](performance-release-0.14.0-vs-0.13.0.md)** — the
  release-gate measurement taken before the cut: every benchmark on 0.13.0, 0.13.0 rebuilt and `develop`,
  the five regression fixes it led to (#3082 still open when it was written) with `develop` re-measured
  over them, and the 15–50 % rise on load and analysis rows that remains, with the merge a bisect names
  for each step;
- **[Performance: 0.13.0 against 0.12.1](performance-release-0.13.0-vs-0.12.1.md)** — the release-gate
  measurement of the release against the release before it, taken after the cut, in three columns so
  the Go toolchain change is told apart from the source changes: every benchmark on each, the rows in
  doubt re-run interleaved, whole-binary scaling, and each movement with the merge a bisect names for
  it, the `-convert api-json` regression first;
  the [0.12.0 against 0.11.0](performance-release-0.12.0-vs-0.11.0.md),
  [0.11.0 against 0.10.1](performance-release-0.11.0-vs-0.10.1.md) and
  [0.10.1 against 0.10.0](performance-release-0.10.1-vs-0.10.0.md) records precede it, and the records of the earlier releases and the September 2026 census, execution
  study and profile are in the [archive](archive/README.md)
- **[Roadmap](roadmap.md)** — the known gaps, in the order they should be picked up
- **[Nightly snapshots](nightly.md)** — the prerelease built from `develop` every night: where it
  is, what it contains, and how to verify one
- **[Releasing](releasing.md)** — the pre-tag gate, tagging, artifacts, Homebrew
- **[The release procedure as a model](release-procedure.md)** — the same procedure in SysML:
  its steps as actions, a release's evidence as constraints, and the 0.14.0 record read against it
- **[macOS distribution](macos-distribution.md)** — Gatekeeper and the signing decision
- **[Bugs in the OMG materials](omg-issues.md)** — defects in the vendored specification
  libraries
- **[Demo](demo.md)** — a scripted walkthrough of the whole surface
