# OpenSysML modelled in SysML v2

This is OpenSysML's own architecture written in the language OpenSysML implements: the
analysis pipeline as parts, ports and item flows, the analysis framework that answers
questions over it, the tier ladder and the two execution engines as state machines, the
invariants of
[AGENTS.md §4](../../AGENTS.md) as requirements the tool itself checks, and views that
render the diagrams. Nothing here is a special case in the tool — it is analysed,
executed and rendered by the same `bin/sysml` any other model goes through.

Two things follow from that, and are the reason it lives in the repository rather than in
the documentation as prose. The architecture diagrams are *generated* from one model, so
they cannot drift apart from each other; and the invariants are *evaluated*, so a claim
that stops describing the implementation fails a test
([`../self_model_test.go`](../self_model_test.go)) instead of quietly reading as true in a
diagram.

The twelve files:

| File | What it holds |
| --- | --- |
| [pipeline.sysml](pipeline.sysml) | `OpenSysMLArtifacts` — what travels between stages (source text, tokens, tree, spans, symbol index, the library snapshot, side tables, diagnostics, IR graphs, traces, RDF, document trees), the ports and channels it travels over, and the layer metadata the filtered views select on. `OpenSysMLPipeline` — the fourteen stages from `internal/syntax/source` to the analysis framework, each naming the Go package that implements it; `PassRegistry`, holding all seventy registered validation passes with the tier each runs at and whether it gates itself per element; the standard library with the embedded snapshot its index is decoded from, the codec and generator units behind it and the variable that overrides it; the runtime's eight independent budgets with their defaults and environment variables, and the evaluator with the compiled tier beside it and the variable that switches that tier off; the runtime's split of model-derived from run-derived state, with the snapshot store and the exploration queue that split makes possible; `AnalysisFramework` — the seven question kinds and three freedoms, the five-step evidence scale and ten claims, the per-owner engine registry, the dispatcher with its three selections, the eight-field plan budget with the `OPENSYSML_JOBS` variable, the worker fleet, and the seven engines this build registers (`check`, `explore`, `run`, `smt`, `solve`, `sweep`, `tool:fmi`), each declaring what it answers, what bounds it, and the strongest evidence it can produce; and `AnalysisPipeline`, which wires the stages together and puts the framework's questions to the runtime and the solver |
| [behavior.sysml](behavior.sysml) | one document analysed end to end (`AnalyzeDocument`, whose four decision nodes are the tier gates), the editor's edit-then-sweep path (`ServeEdit`), the library loaded once per process (`LoadLibrary`, whose two decision nodes are the digest and checksum checks that decide between the snapshot and the files), one calc invoked (`InvokeCalc`, whose three decision nodes — tracing, body, arguments — send it to the compiled tier or to the evaluator), one feature read (`ReadFeatureValue`, whose eleven decision nodes are the cases a feature can be in — undeclared, a Kernel Semantic Library member the shape leaves out and the run answers, bound, already held, a variation, a `default` yielding to contributions, a stated value, an abstract or optional connector or composite holding only contributions, a connector, a composite, and a plain feature with nothing to hold, empty when optional and uninitialized when required — each ending in the value admitted, held or refused), and five state machines: the validation tier ladder, the runtime's five tiers, token flow over the action graph with its waiting, deadlock, termination and budget exits, run-to-completion event dispatch with deferral, and the eight ways a run ends early when a budget is exhausted; then the analysis framework: one question answered (`AnswerQuestion`, whose decision nodes are the selection — `auto` by authority, `all` by name, a name alone, each over the engines declaring the question's kind — the coverage check, the fault and the standing that decides whether the plan goes on to the next candidate, with every engine consulted — answering, refusing or faulting — a step of the plan), a behavior's outcomes explored over a fleet of workers (`ExploreOutcomes`, whose decision nodes after each run are the choices the run meets on its way down, each taken at its first alternative — within the depth bound each leaves its second alternative on the queue, beyond it the depth bound is hit — the next alternative of the choice its prefix ended at, which it leaves while one is untried, the run budget, which caps the queue at the runs left and drops the rest, hitting the runs bound, and the head of the queue in plan order, every departure from the first run before any second one — so that the queue always drains, proves when neither bound was hit and observes otherwise), and three more state machines — the evidence ladder from not covered to proved, a worker's life in a plan, and a snapshot as a mark between steps with the two asks it refuses |
| [execution.sysml](execution.sysml) | the runtime's instance layer, deep enough to draw: the effective feature a type's schema is made of, the object and the feature value it holds, and the six units the layer is — the schema built once per type (`FeaturesOf`), the allocator that claims an identity and folds only constant defaults (`materialize`), the lazy reader that makes a value on its first read (`GetFeatureValue`), the binding propagator that reads a bound feature from its far end, the admission every held value passes (multiplicity, type, uniqueness, the preferred unit), and the dependency tracker that sends a derived value back to be derived again when a value it read is written — with the value flows between them; around it, the run context, the scheduler with its thirteen kinds of choice and its policy spellings, and `ExecuteAction`, one action executed as an interaction: the surface's request, the declaration lowered to an action graph, the executor stepped with every choice put to the scheduler, each guard evaluated, each feature read lazily and each write invalidating what depended on it, then the trace and the results returned |
| [surfaces.sysml](surfaces.sysml) | the eleven interfaces over one pipeline (REPL, LSP with every capability it advertises, gRPC/Connect service, stdio service, CLI with its report formats, the MCP server that serves a coding agent over stdio or HTTP, the Jupyter kernel, and the four JSON-RPC commands a WebAssembly host runs), the three that ask questions of the analysis framework with the engine selector, jobs setting and engine listing each exposes (`%engine`/`%jobs`/`%engines`, the `engine` request field, `OPENSYSML_JOBS` and `ListEngines`, `-engine`/`-jobs`/`-engines`), the protobuf schema they are generated from with its thirty-five RPCs, the six generated clients, the Julia and MATLAB clients that speak Connect-JSON by the wire contract instead, the VS Code extension with its commands and diagram panel, the Jupyter kernel package and JupyterLab extension, and the Cameo and SysON integrations over the Java client, the editor pipeline (highlighting, quick fixes, suggestions, source edits, formatting, provenance), the view engine with the eight rendering kinds it recognises and the six it produces, the document path from a query in the model through the plan, the backend-agnostic tree and the three backends to Markdown, HTML or PDF (`RenderDocument` branches on the form, and on whether the PDF converters are installed), the Markdown and AsciiDoc parsers a prose body goes through, the exporter and its accepted format names, the SysML v1 migrator and the calc code generator, the twenty-one conformance oracles with their committed baselines and the pin, errata and census infrastructure behind them, and `Toolchain`, which holds all of it |
| [identity.sysml](identity.sysml) | the element-identity path: the `IdentityMetadata` library the ids are carried by, the encoder that derives an id from a qualified name, the side table that computes each element's effective id, the constraint-tier pass that checks the generated id space, the RDF writer and reader that carry identity through a graph, the Flexo harness that measures a live round trip, the repository sync that diffs a local model against its repository by effective id (`SyncModel`: scope, state, diff, conflicts, minting, write-back) with the `sysml -sync-*` flags that drive it, and the one phase of the [design record](../../docs/project/element-identity-annotations.md) not built — the notation extension filed with OMG |
| [layers.sysml](layers.sysml) | `OpenSysMLLayers` — the nine layers under `internal/`, the layers each may import as references to them, and every Go package of the root module under `internal/` and `cmd/` in the layer it belongs to, with the `api/` and `client/` packages those import; the imports that cross the layers and are tolerated until they are removed, and the ones that were removed and stay removed; it is the only copy of the layer table |
| [conformance.sysml](conformance.sysml) | `OpenSysMLConformance` — what is built held to what is designed: the built tree as packages with the imports `go list` reports, a calc per kind of drift that returns the packages or imports at fault, and six requirements that hold when there are none (every built package has a layer, and only one; every designed package is built; imports follow the layers; removed imports stay removed; tolerated imports still exist). `make self-model-facts` generates the built tree as the package `OpenSysMLAsBuilt` under `build/self-model/` and evaluates the requirements over it, and `tests/hygiene/layering_test.go` does the same in the test suite and names what drifted |
| [quality.sysml](quality.sysml) | fourteen architecture invariants as `requirement def`s bound to the modelled parts, the test runs that verify them as `verification def`s with the race suite's shards, the contributor's use case as the pull-request workflow runs it, and the allocation of every logical unit onto its directory in the source tree |
| [document.sysml](document.sysml) | the architecture document itself, written in the notation: the queries it runs over the model, the sections and prose it is made of, the diagrams it embeds from [views.sysml](views.sysml), and the tables it generates from the model — so the document is a model element rather than a file someone maintains alongside one |
| [units.sysml](units.sysml) | `OpenSysMLUnits` — the seventy-five packages under `internal/` that carry no stage, engine, surface or oracle of their own, one `part def` each with what the package does and the `goPackage` it is; with the units of the other files they name every package of the module, which [`../self_model_layers_test.go`](../self_model_layers_test.go) fails without |
| [views.sysml](views.sysml) | forty-four views — the pipeline, toolchain, instance layer, analysis framework, editor pipeline and identity path as interconnection diagrams, the stage, layer, engine, rendering-kind, surface, markup-parser and invariant tables, the action and state flows including the library load, the calc invocation, the feature read, the question answered and the outcomes explored, the action executed as a sequence diagram, the document and identity round trips, the sync diff, the budget exits, the evidence ladder and the worker and snapshot lifecycles, the architectural layers as filtered exposes, and an overview that frames a maintainer's concern |
| [queries.sysml](queries.sysml) | `OpenSysMLQueries` — the query path, QVTS (Query, View, Transformation for SysML v2) as this implementation has it: the `DocumentQueries` library with its twenty-six calc defs and the twenty-two plan operations the compiler binds them to, the compiler and its immutable plans, the executor and the outcome record — the ten step kinds, the five constraints a model error names, and `StepOutcome`, the state machine by which a step answers a value (an empty collection is a value), fails as a path error with its frontier or as a model error with its finding; the four surfaces a query is run from and how each shows the outcome (`-run-query` with exit status 2 and `checks[].outcome`, `%run-query`, `RunDocumentQuery` with its `QueryOutcome` detail, a document table); the QVTS recordings as a conformance oracle; the invariant `outcomesAreDistinct`; and the satisfactions by which the toolchain meets its invariants, which `Verdicts` tables from the model |

## Analyse it

```bash
./bin/sysml examples/self-model/*.sysml -validate
```

```
✓ package OpenSysMLBehavior
✓ package OpenSysMLConformance
✓ package OpenSysMLDocument
✓ package OpenSysMLExecution
✓ package OpenSysMLIdentity
✓ package OpenSysMLLayers
✓ package OpenSysMLArtifacts
✓ package OpenSysMLPipeline
✓ package OpenSysMLInvariants
✓ package OpenSysMLGates
✓ package OpenSysMLCodebase
✓ package OpenSysMLQueries
✓ package OpenSysMLSurfaces
✓ package OpenSysMLUnits
✓ package OpenSysMLViews
✓ examples/self-model/behavior.sysml, examples/self-model/conformance.sysml, examples/self-model/document.sysml, examples/self-model/execution.sysml, examples/self-model/identity.sysml, examples/self-model/layers.sysml, examples/self-model/pipeline.sysml, examples/self-model/quality.sysml, examples/self-model/queries.sysml, examples/self-model/surfaces.sysml, examples/self-model/units.sysml, examples/self-model/views.sysml: no errors
```

## Ask whether the invariants hold

Each invariant is a requirement whose subject is a part of the modelled toolchain, so its
condition is evaluated against that part rather than left abstract. `%requirement`
evaluates one; `%check` asks the solver whether it *can* hold and reports the assignment
that satisfies it (needs `z3` or `cvc5` — see
[installing a solver](../../docs/guide/01-install.md#installing-a-solver-optional)).

```bash
./bin/sysml examples/self-model/*.sysml
```

```
> %requirement OpenSysMLInvariants::treeIsImmutable
✓ Requirement OpenSysMLInvariants::treeIsImmutable satisfied
  standing: holds (observed: 1 run under reverse)

> %requirement OpenSysMLInvariants::tiersAreGated
✓ Requirement OpenSysMLInvariants::tiersAreGated satisfied
  standing: holds (observed: 1 run under reverse)

> %check OpenSysMLInvariants::executionIsBounded
✓ Requirement executionIsBounded is satisfiable (z3, 8ms)
  OpenSysMLInvariants::executionIsBounded::'runtime.actionSteps.defaultBound' = 1
  OpenSysMLInvariants::executionIsBounded::'runtime.budgetCount' = 8
  …
  OpenSysMLInvariants::executionIsBounded::'runtime.stepBudgeted' = true
  OpenSysMLInvariants::executionIsBounded::'runtime.sweepRuns.defaultBound' = 1
  standing: satisfiable (witnessed: 1 query by solve)
```

The solver timing is whatever your machine reports; `%check` lists every
feature of the assignment it found, one per budget. The fourteen in `OpenSysMLInvariants` are
`treeIsImmutable`, `parserRecovers`, `resolutionIsLazy`, `tiersAreGated`,
`loweringIsLossless`, `executionIsBounded`, `libraryIsClean`, `snapshotIsDerived`,
`evaluatorIsReference`, `exportRoundTrips`, and four over the analysis framework —
`questionsHaveOneContract`, that every question goes through one per-owner registry and a
dispatcher that records every engine it consults; `evidenceIsHonest`, that no engine claims
above its declared authority and an existential claim is only ever witnessed;
`runsAreIsolated`, that each job has a worker of its own, each run a fresh context, and the
result is the same at any job count; and `snapshotsAreRunState`, that a snapshot captures
what a run made and no part of the model it ran over; four
more in `OpenSysMLIdentity` state what the identity design turns on —
`identityRoundTrips`, `idsDoNotCollide`, `identityIsBesideTheTree` and `syncIsExplicit`; and
two in `OpenSysMLSurfaces`: `documentsAreTraceable`, that every rendered node can be traced
back to the element it came from, and `viewsAreHonest`, that a rendering kind the engine
recognises but cannot produce says so; and one in `OpenSysMLQueries`: `outcomesAreDistinct`,
that an empty collection is only ever a value, never the answer to a path or model failure,
and that every failing element of a fan-out is kept. [`../self_model_test.go`](../self_model_test.go)
and [`../self_model_queries_test.go`](../self_model_queries_test.go) evaluate all twenty-one,
so an invariant the implementation stops satisfying — the standard library growing past its
clean file count, say — fails `go test ./examples/`.

## Read a view

```
> %view OpenSysMLViews::overview
view OpenSysMLViews::overview
  exposes
    OpenSysMLSurfaces::opensysml (part)
    OpenSysMLSurfaces::Toolchain::lsp (part)
  nested views
    OpenSysMLViews::overview::pipelineSubview (view)
  viewpoint conformance
    satisfy maintainerPerspective: conforms
      concern latency: conforms
```

The concern the viewpoint frames is keystroke latency, and it conforms because the exposed
language server declares incremental synchronisation. Expose a server that does not, and
the overview stops conforming.

## Render the diagrams

```bash
make self-model
```

That writes every view into `build/self-model/` — Mermaid for the structure, action and
state views, Markdown for the tables. Override the destination with
`make self-model SELF_MODEL_OUT=/tmp/views`, or render one view at a time in the REPL
(`-render` takes a single file, and this model is eleven):

```
> %render OpenSysMLViews::tierStates mermaid
```

```
%% OpenSysMLViews::tierStates — state rendering (view def StateTransitionView)
stateDiagram-v2
  state "«state def»<br>TierProgression" as n0 {
    state "«state»<br>syntaxTier<br>initial" as n1
    ...
    [*] --> n1
  }
  n1 --> n2 : [failures == 0]
  n1 --> n8 : [failures #gt; 0]
```

The stage table is the model's answer to "which package implements this stage"; like the
Mermaid above, its first line is a comment naming the view, elided here:

```
> %render OpenSysMLViews::stageTable markdown
```

| Element | Kind | Type | Declared in |
| --- | --- | --- | --- |
| OpenSysMLPipeline::AnalysisPipeline | part def |  |  |
| sources | part | SourceStore | OpenSysMLPipeline::AnalysisPipeline |
| lexer | part | Lexer | OpenSysMLPipeline::AnalysisPipeline |
| parser | part | Parser | OpenSysMLPipeline::AnalysisPipeline |
| … | | | |

To turn the Mermaid into images, pipe it through the Mermaid CLI:

```bash
npx -y @mermaid-js/mermaid-cli -i build/self-model/OpenSysMLViews.pipelineStructure.mmd \
  -o pipeline.svg
```

## Render the architecture document

[document.sysml](document.sysml) declares `OpenSysMLDocument::ArchitectureDocument`, an
architecture document written in the notation: its prose is authored, its diagrams are the
views above, and its tables are queries evaluated over the model. `make self-model` renders
it beside the views, or render it alone with:

```bash
./bin/sysml examples/self-model/*.sysml -render-documents build/self-model
```

```
wrote build/self-model/OpenSysMLDocument-ArchitectureDocument.md (markdown, …)
```

The stage table in it is written nowhere; it is what the query returned:

| name | goPackage |
| --- | --- |
| sources | internal/syntax/source |
| lexer | internal/syntax/lexer |
| parser | internal/syntax/parser |
| … | |

So moving a stage to another package rewrites that table on the next render, and a stage
added to the model appears in it without anyone editing the document.

The same document renders to semantic HTML:

```bash
./bin/sysml examples/self-model/*.sysml \
    -render-document OpenSysMLDocument::ArchitectureDocument \
    -doc-form html -doc-toc -o build/self-model/architecture.html
```

and to PDF, converters installed:

```bash
./scripts/download-doc-pdf-toolchain.sh   # prints the variables to export
./bin/sysml examples/self-model/*.sysml \
    -render-document OpenSysMLDocument::ArchitectureDocument \
    -doc-form pdf -doc-title-page -doc-toc -doc-number-sections \
    -o build/self-model/architecture.pdf
```

That writes thirty-four pages with the views pre-rendered as vector diagrams.

### The AsciiDoc note

[asciidoc/markup.sysml](asciidoc/markup.sysml) declares a second, smaller document,
`OpenSysMLAsciiDoc::MarkupNote`, whose prose is written as `rep language "asciidoc"` bodies: it
reads its figures from the model with `sysml:value[…]`, cross-references its sections with
`<<xref>>`, opens one of them with a `[[converter]] == The converter` heading, and tabulates the
two markup parsers with the same `MarkupLanguages` query the architecture document uses. An
AsciiDoc body is parsed by Asciidoctor.js outside the process, so the file sits in a directory
of its own: every command above globs `examples/self-model/*.sysml` and keeps working with no
converter installed. To render the note, install the converter and name both file sets:

```bash
./scripts/download-doc-pdf-toolchain.sh   # prints the variables to export
export OPENSYSML_ASCIIDOCTOR=$PWD/build/doc-pdf/asciidoctor/asciidoctor-json.js
./bin/sysml examples/self-model/*.sysml examples/self-model/asciidoc/*.sysml \
    -render-document OpenSysMLAsciiDoc::MarkupNote
```

```
# Prose in Two Markups

The architecture document is written in Markdown; this note is written in *AsciiDoc*, the
other of the markups a prose body may be written in — markdown, asciidoc — and it is
rendered by the same planner, so [One planner, two parsers](#parsers) describes one planner
fed by two parsers and [The converter](#converter) what AsciiDoc needs that Markdown does
not.
…
```

`-doc-form html` and `-doc-form asciidoc` render the same note as HTML and back to AsciiDoc.
Without the converter the command fails to plan the document with an error naming
`OPENSYSML_ASCIIDOCTOR` and the download script, and nothing is rendered as literal text;
`-validate` over the model instead warns once that the note's bodies went unchecked. The
note's test, `TestSelfModelAsciiDocNoteRendersInstalled` in
[`../self_model_asciidoc_test.go`](../self_model_asciidoc_test.go), renders all three forms and
pins every value run against the model; it skips with the same instruction when the converter is
absent and runs in CI's PDF-toolchain job, where an absent converter is a failure.

## Run a query over the model

Every table in the document is a query over the model — a calc def specialising
`DocumentQueries::Query`, as [the QVTS guide](../../docs/guide/qvts.md) describes — and the
same queries run from the command line. This one asks the model for the kinds of step a query
outcome is reported at, keeping only the members of the enumeration by their own metaclass
(`WhereType` with `exact = true`):

```
$ ./bin/sysml examples/self-model/*.sysml -run-query OpenSysMLDocument::StepKinds
✓ Query OpenSysMLDocument::StepKinds returned 10 rows
  Columns: name
  Row 1: OpenSysMLQueries::StepKind::Named
    name = "Named"
  Row 2: OpenSysMLQueries::StepKind::Owned
    name = "Owned"
  Row 3: OpenSysMLQueries::StepKind::Descendants
    name = "Descendants"
  Row 4: OpenSysMLQueries::StepKind::Feature
    name = "Feature"
  Row 5: OpenSysMLQueries::StepKind::Value
    name = "Value"
  Row 6: OpenSysMLQueries::StepKind::OfType
    name = "OfType"
  Row 7: OpenSysMLQueries::StepKind::Related
    name = "Related"
  Row 8: OpenSysMLQueries::StepKind::WhereFeature
    name = "WhereFeature"
  Row 9: OpenSysMLQueries::StepKind::Project
    name = "Project"
  Row 10: OpenSysMLQueries::StepKind::Differ
    name = "Differ"
```

A query whose root is a parameter (`in root : Element`) is bound by the table that uses it, so
it runs from the document rather than from the command line; a query that names a feature the
model lacks does not answer an empty table but fails with the outcome the "Queries and outcomes"
section of the document describes — exit status 2, and under `-json` the record at
`checks[].outcome` ([design note](../../docs/internals/design/query-outcomes.md)).
[`../self_model_queries_test.go`](../self_model_queries_test.go) reads every figure and name
[queries.sysml](queries.sysml) states back from the library file, `queryplan`, `queryexec`, the
CLI, the REPL and the protobuf schema, and renders the section to check each of its tables has
rows.

## Keeping it honest

The model describes this implementation, so it goes stale the way documentation does. Three
things push back, in [`../self_model_test.go`](../self_model_test.go) and
[`../self_model_surfaces_test.go`](../self_model_surfaces_test.go): the model must
analyse clean, its invariant requirements must evaluate true, and the facts it declares are
read back out of the analysed model and compared against the implementation. The figures
first — the keyword count against `source.Keywords()`, the bundled library count against
`libs.DefaultSource()`, the tier count against `passes.PassLevel`, and every `goPackage` and
file path against the directory or file it names. Then each part of the model against the
package it describes: the pass registry against `passes.DefaultRegistry()` (every registered
pass modelled, at the level it declares, element-scoped only if it implements
`passes.ElementScoped`), the eight budgets against `runtime.Budgets` (field, default,
environment variable and the error each exhaustion returns), the rendering kinds against
`view.Kinds()` and which of them `Supported()`, the standard library against `libs` (the
override variable it names, that a snapshot the test binary embeds decodes for the bundled
files while a build without one is tolerated, that the snapshot is gitignored rather than
tracked, the Make target that writes it and that the test targets run it first), the evaluator's memoization against the side tables `runtime.Context` keys by syntax
node, the compiled calc tier against `runtime.CalcCompileEnvVar` and the environment reference
that documents it, whether a fresh `runtime.Context` compiles calcs until that variable says
otherwise, and — invoking the model's own `StepBudget` calc through both tiers — that they agree
and that a traced run takes the evaluator, the export names against `export.FormatNames()`, the RPCs against the protobuf service descriptor, the language
server's capabilities against the ones its `initialize` result actually advertises, the
editor pipeline against `highlight.Classes()` and `edit.OpKind`, and the sync model against
`reposync`'s change and conflict kinds, its state-file suffix and the `-sync-*` flags
`cmd/sysml` defines. The analysis framework is checked against `internal/exec/analysis`
itself: the engine names against `analysis.Default()`, the question kinds and their
spellings against `analysis.Kind`, the strengths and claims against `analysis.Strength` and
`analysis.Claim` in order, each engine's answered kind, bounds, replay support, external
process and authority against what its `Describe()` declares, the budget fields against
`analysis.Budget` by reflection, the jobs variable against `analysis.JobsEnvVar`, the default
against `runtime.NumCPU()` and the rejections against `analysis.ParseJobs`, the selections
against `analysis.ParseSelection`, the exploration defaults against
`runtime.DefaultExploreBudget`, the snapshot refusals against the runtime's two snapshot
errors, and the `%engine`/`%jobs`/`%engines` commands and `-engine`/`-jobs`/`-engines` flags
against the REPL and CLI that define them. Worker isolation is exercised rather than read:
two workers of one analysis model are checked to hold distinct runtime models over the same
frozen index, and two contexts on one worker to be distinct. The identity model is held to the same standard: the metadata
definitions it names are compared against `identity.ElementIdFQN` and
`identity.ProjectRefFQN`, the library file it points at must exist, and the tier it models
the identity pass at must be the tier `identity.MetadataPass` declares. So is the
document path: the converters it lists are compared against `docpdf.Engines()` and the
library it names must exist, and the architecture document must render with its tables
filled — a query that stops binding, or an embedded view that is renamed, fails the test
rather than silently dropping a section. The surfaces the toolchain gained are read back in
[`../self_model_surfaces2_test.go`](../self_model_surfaces2_test.go): the service's `-host`,
token and `-allow-*` flags against `cmd/sysml-grpc`'s flag table, its token variable against
the constant the command reads and its call logging against the access interceptor; the
language server's notebook synchronization against its `initialize` result, its cell
languages and settings keys against the constants the server declares, and its
`-keep-line-breaks` and `-strict` flags against `cmd/sysml-lsp`; the rendering forms against
`view.Forms()`, `view.DiagramForms()` and `view.ViewForms()`, with the draw.io form the one
the CLI verb, the LSP request and the MCP tool read back; every CLI verb against a flag
`cmd/sysml` defines and an invocation its usage shows; project discovery against
`project.ProjectFile`, `project.LibraryRootsEnvVar` and the well-known library directories
`project.IsLibraryDir` accepts; each client's token option and variable against its
connection code; the Emacs package's files, modes, lsp-mode client and Make targets, the
Tree-sitter editors against the guide's section, and the two MDK plugins against their
`pom.xml`; the MCP npm package against its `package.json` and README; and the oracles the
model gained — the API-JSON and structure differentials, the Flexo gate, the four censuses
and the specification-examples gate — against the baseline paths, gate variables and test
names their tools declare, with the compliance map's combined page checked to be gitignored
rather than tracked.

What that cannot do is re-verify behaviour: the invariants are conditions over the model's
own attributes, so they catch a claim edited out of agreement with itself or with the
implementation's declared shape, not a regression inside the parser. The `verification def`s
in [quality.sysml](quality.sysml) name the gates that do that — `TestGolden`/`TestNegative`,
`TestStdlibConformance`, the snapshot tests of `libs` and `symbols` over a snapshot
`make stdlib-snapshot` writes, the `TestCompiledCalc` parity and differential tests,
`TestExecutionConformance`/`TestRuntimeRobustness`, the export tests, the race-enabled
analysis package tests, and the runtime's snapshot and `ExploreWith` tests.

When a stage moves, a pass is added or a client lands, the model is the place the change is
recorded once and every diagram picks it up.

The authoritative prose account of the same architecture is
[docs/internals/architecture.md](../../docs/internals/architecture.md); this model is the
structured view of it, not a replacement.
