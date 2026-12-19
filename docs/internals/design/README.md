# Design notes

How a subsystem is built and which normative reference it answers to. For
maintainers; the behavior a user sees is [the guide](../../guide/).

- **[The action executor](action-executor.md)** — how a token moves through a lowered
  `ActionGraph`
- **[The self-model as the source of truth](model-led-architecture.md)** — a proposal: a
  change to the architecture is a change to `examples/self-model/` in the same pull request as its
  implementation and tests; as-built facts generated from the code and compared with the design by
  requirements the tool evaluates, the tables the code and the documents then read from the model,
  and what the rule would cost measured over 100 merged pull requests
- **[Query outcomes](query-outcomes.md)** — how a document query's failures are told apart:
  a value (possibly empty), a path error that says where the path stopped resolving and what the
  model offers there, or a model error about the element; where the engine stands step by step
- **[The analysis framework](analysis-framework.md)** — one engine contract that the
  interpreter, `explore`, the sweep, the SMT solver, the model checkers and external tools
  register against, one scale for the strength of an answer (proved, bounded, witnessed,
  observed, not covered), dispatch by question with fallback, and runs isolated so they can be
  parallel; the contract, the registry and the four engines over existing code are
  implemented (`internal/exec/analysis`), the rest is a proposal
- **[Magic MDK, a Cameo Systems Modeler plugin](mdk-plugin.md)** — a plugin for Cameo
  2026x Refresh1, positioned as the successor to OpenMBEE's MDK, that exports the selection, runs `Convert(xmi→sysml)` and `ParseSources` over
  the Java client, executes and verifies on `sysml-grpc`, and lands each verdict on the Cameo
  element it came from through the migration report's `xmi:id → target` accounting; the vendor
  plugin mechanics, UI contribution points, export routes, Simulation Toolkit positioning and
  SysML v2 status answered from public documentation with every unverified claim marked, a
  migration benchmark over twenty public v1 models, a phased plan and the risks
- **[MTIP and diagram geometry in the Magic MDK](mdk-mtip.md)** — where OpenMBEE's
  MTIP plugin (HUDS XML export and import) fits the plugin's parity plan with OpenMBEE MDK: what the
  migrator already reads from a HUDS export (the diagram layer, as a layout augment), what the
  *Export as SysML v2* action writes for v1 and v2 projects, and the open decisions — port MTIP,
  bridge to an installed copy or write HUDS ourselves; HUDS as augment or as model input; how a
  v2 project's diagram geometry is read at all
- **[Bring your own engine](bring-your-own-engines.md)** — a proposal: a manifest and a
  protocol under which a user's own engine, scheduling policy, sampler or tool registers with
  the analysis framework as a process, a WebAssembly module or Go over the public package; every
  external witness is checked by the interpreter against the claim it supports, and a universal
  claim is *observed* only over executions the interpreter replayed, otherwise *not covered*
  until the site admits more against a referee record
- **[Bounded model checking of behaviors](bounded-model-checking.md)** — a proposal: explore
  every admissible interleaving up to a bound with partial-order reduction, and report the
  requirement violations, deadlocks and schedule-dependent outcomes it finds
- **[The closed behavior IR's canonical form](behavior-ir-schema.md)** — version 1 of the form
  a lowered action or state machine is written in, every reference an index into a table of
  the same document, and what that version does not carry yet
- **[An embedded target for Class A flight software](embedded-target.md)** — a proposal: a
  closed, serializable behavior IR with a written semantics as the requirement basis, a
  freestanding C profile (no allocation, no recursion, static loop bounds, no extensions,
  structurally coverable emission) over static tables, static refusal of every admissible
  scheduling choice and every unbounded resource, the artifacts and traceability a tool
  qualification argument consumes, and a fixed-step host interface proved under Zephyr on QEMU
  and as an F´ component
- **[Reading installed packages](package-management.md)** — what OpenSysML reads and why it is
  only a reader: a project any package manager installs (`.project.json` at a git tag, usage IRIs
  such as the ECMA-427 `pkg:generic/<name>?vcs_url=…`, its `pkg:git/<host>/<path>@<version>` alias
  or `pkg:sysand/...`) is found under the
  well-known install directories (`.sysand/lib`, a plain `lib/`, further tools' as they appear) with
  `@<version>` honoured as an exact constraint; fetching, lock files and package indexes belong to
  the package manager and never to this repository; what exists today, what sysand does, and how a
  further package manager is added read-only
- **[Sealed packages](sealed-packages.md)** — a proposal: a `.skpar` container holding a
  conformant `.kpar` encrypted with age to per-recipient keys and signed, with `.project.json`
  in the clear so resolution, locking and installation stay keyless; why the interchange format
  and ZIP give no encryption, what a loaded model necessarily reveals, a sealed bit our own
  re-emitting surfaces honour, and — where the content itself is the secret — an interface stub
  over a compiled library (`-compile -lib`, native or WebAssembly) or a served one over the
  engine protocol
- **[Scheduling policies, choice points and exploration](scheduling.md)** — how a run
  resolves what the library leaves unordered, reports each such choice without changing the
  run, takes another linearization under `declared` or `seed:<n>`, and enumerates every one
  within a budget under `explore`
- **[Recording the order of orthogonal regions](region-order-scheduling.md)** — the entry and
  exit of a composite state's regions and the units of the firings one occurrence selects
  across regions as recorded choice points drawn on one front, with the kinds, the trace and
  witness lines, what each policy does at each, the rollback of a refused replay, the
  choice-point budget and the alignment row on firing granularity; and the designs, not yet
  implemented, of a do step against a dispatch and of a completion's firing inside the entry
  front
- **[Observing a run](observing-a-run.md)** — a proposal: the trace recorder as one event
  stream and the executors' configuration as one snapshot shape, a wire session over them
  (`OpenSession`, unary commands, one server-streamed subscription) the REPL debuggers become
  an implementation of, client callbacks and `@Observation::Listener` metadata by which a model
  names a co-simulation or visualization hook, what a listener may do to the run without
  becoming a scheduler, and why translating to SCXML is not the route
- **[Orthogonal regions](orthogonal-regions.md)** — concurrent substates, in the standard
  `parallel` notation; the bundled libraries give them no performance, so UML 2.5.1 supplies
  the semantics
- **[Frame feature identity](frame-feature-identity.md)** — how a performance's frames
  index their values by the feature name resolution denotes, beside the simple name a body
  writes and a user reads, so same-named features in one performance's reach never share a cell.
- **[Pseudostates](pseudostates.md)** — choice, junction, fork, join
  and history
- **[Alignment with the UML precise-semantics specifications](precise-semantics-alignment.md)** —
  an assessment: PSSM, fUML and PSCS mapped clause by clause against the SysML v2 notation, the
  KerML library and what the runtime does, with a verdict per row, a count of where a port could
  change behavior, the PSSM test suite assessed as a referee, options and a recommendation
- **[Python gRPC bindings](python-grpc-bindings.md)** — the service and client design
- **[The .NET client](dotnet-client.md)** — how `OpenMBEE.OpenSysML` is built: a typed method per
  RPC over gRPC or a hand-written Connect transport, private services shared by identity, the
  cross-client cache lock, trust by pinned digest rather than Sigstore, how it is published to
  NuGet, and the questions left for the maintainers
- **[Exact Rational values beside a binary64 Real](exact-rational-literals.md)** — a proposal:
  what a `big.Rat` value kind for literals and `Rational`-typed features would cost while
  `Real` stays binary64, measured against the tree, the pilot and sysml-toolkit as the two
  references, and why the arithmetic is left as it is
- **[SMT bounded model checking of behaviors](smt-model-checking.md)** — a proposal: unroll an
  action's token flow to a bounded number of moves and ask an SMT solver whether any schedule and
  any input violates a requirement, with every witness replayed in the interpreter and `explore`
  as the referee
- **[Surface parity](api-surface-parity.md)** — a proposal: the REPL, the CLI, the editor, the
  public Go package and the wire inventoried operation by operation, each difference sorted as
  shared already, missing and worth adding, interactive, protocol-bound or local-only, and the
  stages that give every operation one assembly the four surfaces call, add the stateless
  operations the wire lacks (satisfiability, checker options, replay, views, search), design a
  session API for the debuggers apart from the stateless calls, and make the agreement a
  conformance protocol rather than a claim
- **[A SysON plugin](syson-plugin.md)** — a discovery and design: how Eclipse SysON's Sirius
  Web backend and React frontend take contributions, its textual exporter and SysIDE importer,
  its partial SysML v2 REST API and normative library ids, the mapping between a qualified-name
  `Symbol.id` and an EMF element, `sysml -validate` over SysON's textual models, then the layout
  of `editors/syson/`, the "Run with OpenSysML" sequence and a four-phase plan; nothing is
  implemented
- **[Transport evaluation](transport-evaluation.md)** — Connect and stdio measured beside gRPC,
  with the lifecycle-code delta and a recommendation
- **[Visual modeling in VS Code](vscode-visual-modeling.md)** — the live diagram panel, the
  diagram-driven edits, and the graphical editor it builds to
