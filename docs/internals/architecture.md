# SysML v2 Execution Environment — Architecture

**Module:** `github.com/Open-MBEE/OpenSysML`  
**Language:** Go 1.26+

## Overview

A SysML v2 and KerML 1.1 implementation delivering the integrated tooling experience systems engineers expect from modern language ecosystems (Python, Rust, Go).

### Core Components

1. **Language Server (`sysml-lsp`)** — IDE support with live diagnostics, semantic hover, go-to-definition, intelligent completion, and workspace-wide symbol search
2. **Interactive REPL (`sysml`)** — Exploratory modeling: define models incrementally, evaluate expressions, instantiate parts, inspect runtime state
3. **Execution Runtime** — Instantiate parts, evaluate constraints, execute calc/analysis cases, simulate behavioral models
4. **Toolchain** — Workspace management, dependency resolution, incremental compilation, bundled stdlib, persistent caches

### Design Principles

- **Performance:** sub-millisecond parsing, a single static binary, and no JVM or Eclipse runtime
- **Completeness:** SysML v2 textual notation support — every bundled standard-library file parses cleanly (the measured count is the *Stdlib parser conformance* row of [the roadmap's gate table](../project/roadmap.md#where-the-repository-stands))
- **Executable models:** beyond validation, a runtime that instantiates, evaluates and simulates
- **Incremental and lazy:** parse immediately and resolve semantics on demand, following the precedent set by gopls and rust-analyzer
- **Immutable AST:** all semantic state resides in side tables keyed by node or symbol

This architecture is also written as a SysML v2 model of itself in
[examples/self-model/](../../examples/self-model/README.md), where the stages carry the Go
packages that implement them, the invariants below are requirements the tool evaluates, and
`make self-model` renders the diagrams.

---

## Architecture Layers

The layers are shown from highest to lowest. The import table below specifies
which lower layers each one may use; adjacency does not imply a dependency.

```text
frontend   CLI, REPL, LSP, gRPC, MCP, Jupyter and JSON-RPC surfaces
workspace  Documents, projects, libraries and caches
doc        Query execution and document rendering
translate  Model interchange, migration and code generation
exec       Evaluation, simulation and analysis
check      Tiered validation and workspace edits
ir         Lowered behavior, query, document and view plans
semantic   Symbols, name resolution and type information
syntax     Lexer, parser, immutable AST and formatter
```

---

## Module Structure

```
github.com/Open-MBEE/OpenSysML
├── cmd/                    # The binaries (Makefile COMMANDS; WASM_COMMANDS adds the last four as WebAssembly builds)
│   ├── sysml/              # Interactive REPL and command-line binary
│   ├── sysml-lsp/          # LSP server binary
│   ├── sysml-grpc/         # gRPC server binary
│   ├── sysml-jupyter-kernel/ # Jupyter kernel (frontend/jupyter)
│   ├── sysml-mcp/          # Model Context Protocol server for coding agents (frontend/mcp)
│   ├── sysml-engine/       # In-process engine over SysML text, JSON-RPC envelopes (frontend/engine)
│   ├── sysml-syntax/       # Purely syntactic RPCs for WebAssembly builds (frontend/syntax)
│   ├── sysml-core/         # Parsing, diagnostics and symbol facts without execution (frontend/core)
│   └── sysml-wasm/         # The browser bundle published as @openmbee/opensysml-wasm
├── internal/               # One directory per layer; a package imports only the layers below it
│   ├── syntax/
│   │   ├── source/         # Source files, spans, line indexing
│   │   ├── diag/           # Diagnostic and Severity, quick fixes, ConformanceMode
│   │   ├── lexer/          # Hand-written scanner (~200 keywords)
│   │   ├── parser/         # Recursive-descent parser
│   │   ├── ast/            # Syntax tree nodes (immutable); ast/astcodec encodes them
│   │   ├── pack/           # Packed model files
│   │   ├── format/         # Notation formatter
│   │   ├── nsmerge/        # Folding a re-stated namespace declaration into the one a document already holds
│   │   └── semtok/         # Semantic-token vocabulary, lexical classification and the LSP's relative UTF-16 encoding
│   ├── semantic/
│   │   ├── symbols/        # Symbol tables, scope trees
│   │   ├── resolve/        # Name resolution (lazy, memoized)
│   │   ├── suggest/        # Name suggestions for unresolved references
│   │   ├── semantics/      # Type system, conformance, multiplicity, invocation selection
│   │   ├── identity/       # Element identities and the normative ids
│   │   ├── naming/         # Qualified and positional (`Owner::@N`) names of declarations, shared by the export and the symbol facts
│   │   ├── metamodel/      # Derived SysML and KerML metamodel properties over a resolved model
│   │   ├── highlight/      # Semantic token classification
│   │   └── query/          # Metamodel property names and the reflective PropertyReader the query surfaces share
│   ├── ir/
│   │   ├── lower/          # AST → execution IR (ActionGraph/StateGraph)
│   │   ├── program/        # Execution-owned IR: the identity every lowered record carries independent of the syntax tree
│   │   ├── bir/            # Closed behavior IR: the lowered graphs as tables whose references are indexes into the same artifact
│   │   ├── queryplan/      # Document-query definitions → immutable query plans
│   │   ├── docplan/        # Document definitions → immutable document plans; docplan/markup parses Markdown and AsciiDoc prose bodies
│   │   ├── view/           # View and viewpoint evaluation
│   │   ├── imagefile/      # What picture some bytes are, and the file name to write them under
│   │   └── subprocess/     # Binding an external command's process tree to the context that cancels it
│   ├── check/
│   │   ├── passes/         # Validation passes (syntax → constraints); kit, behavior, document, diagram, identity
│   │   ├── codes/          # Registry of diagnostic codes, and the catalogue in docs/reference/diagnostics.md
│   │   ├── workspace/      # Checks of a workspace as a whole rather than of one document
│   │   └── edit/           # Workspace edits and the rename conflict check
│   ├── exec/
│   │   ├── runtime/        # Execution engine (eval, instances, builtins)
│   │   ├── solve/          # SMT-backed solving and configuration
│   │   ├── smt/            # SMT-LIB translation
│   │   ├── analysis/       # Analysis questions, engines and the graphs:1/sources forms (analysis/modelform, analysis/enginewire)
│   │   ├── engines/        # External analysis engines
│   │   ├── fmi/            # Functional Mock-up Units: modelDescription.xml and the `tool:fmi` engine
│   │   ├── sweep/          # Parameter sweeps and sampled (Monte Carlo) runs
│   │   ├── runtrace/       # Renderings of a recorded execution run
│   │   ├── ingest/         # CSV, TSV, JSON and JSON Lines data → feature values
│   │   ├── simresults/     # Result sidecar of a SysML v1 migration and its comparison with stored runs
│   │   ├── hostcap/        # What the host a build runs on can do beyond the language
│   │   └── objref/         # Object references
│   ├── translate/
│   │   ├── rdf/            # RDF graphs, Turtle reading and writing, the SysML vocabulary (rdf/ontology)
│   │   ├── export/         # The RDF mapping: ToRDF (tree → graph) and ToSysML (graph → notation)
│   │   ├── xmi/            # XMI element tree indexed by xmi:id; xmi/sysmlv1 reads SysML v1 exports over it
│   │   ├── migrate/        # SysML v1 XMI → SysML v2 notation
│   │   ├── mtip/           # Open-MBEE MTIP HUDS XML: diagram layout for a migration's views
│   │   ├── deferred/       # The standard SysML v2 encoding of a deferred signal
│   │   ├── fmi/            # The SysML notation an FMU imports as
│   │   ├── elementids/     # Addressing a model's elements by the ids its element form writes
│   │   ├── filename/       # File names derived from qualified names, fitted to common filesystems
│   │   ├── convert/        # Conversion entry point: formats, Convert, Migrate, SyntaxError
│   │   ├── codegen/        # Native compilation of a calc to Go or C (`sysml -compile`); reached only from cmd/sysml and tests/codegen
│   │   └── interop/        # Flexo MMS (interop/flexo) and repository sync (interop/reposync, interop/writethrough)
│   ├── doc/
│   │   ├── queryexec/      # Query plan execution → typed, ordered row sets
│   │   ├── querytranslate/ # OSLC Query text and the API Query → query plans (the shared translator core)
│   │   ├── docir/          # Document plan evaluation → backend-agnostic document tree
│   │   ├── docrender/      # Markdown, HTML and AsciiDoc document backends
│   │   ├── docset/         # One document of a model's set, end to end: plan, siblings, files, a backend's text (service, engine and workspace share it)
│   │   └── docpdf/         # PDF document backend
│   ├── workspace/
│   │   ├── model/          # Workspace, document management
│   │   ├── libs/           # Standard library bundling & caching; libs/errata declares its errata
│   │   ├── project/        # Project files
│   │   ├── modelrt/        # Execution runtimes over a workspace's documents
│   │   ├── modeldoc/       # Rendering a workspace's document definitions
│   │   ├── selfcheck/      # The reflective SysMLValidation constraints over every element (`-self-check`, `SelfCheck`)
│   │   ├── dataimport/     # Data rows → the edits that set feature values (`-import`, `ImportData`)
│   │   ├── notebook/       # Code cells of a Jupyter notebook, loaded where a model file can be
│   │   ├── reference/      # Lookup in one OMG release's metamodel and standard library
│   │   ├── editorconfig/   # `.editorconfig` layout applied to the notation formatter
│   │   └── envvar/         # Environment variables the binaries read
│   └── frontend/
│       ├── protoconv/      # Runtime values and instance graphs ↔ API protobuf messages
│       ├── symbolfacts/    # Symbol facts (attributes, bounds, metadata) the services report
│       ├── grpc/           # gRPC service implementation
│       ├── lsp/            # LSP protocol implementation
│       ├── repl/           # REPL loop implementation
│       ├── mcp/            # Model Context Protocol server
│       ├── jupyter/        # Jupyter messaging protocol over ZeroMQ
│       ├── engine/, syntax/, core/, combined/  # The engine, syntactic, core and combined RPC surfaces (WebAssembly-capable)
│       ├── stdiorpc/       # JSON-RPC over stdio; jsonrpc/ speaks its JSON half over a pipe
│       ├── guard/          # Bearer credentials and the loopback rule the network-reachable services share
│       ├── report/         # JUnit and SARIF report writers
│       ├── buildinfo/      # What a binary reports about its own build
│       └── usage/          # Command-line usage and manual pages
├── client/                 # Client libraries: python/, node/, java/, rust/, dotnet/, julia/, matlab/, jupyter-kernel/, and opensysml/ (the public Go API)
├── editors/                # VS Code extension, JupyterLab extension, Emacs modes, draw.io shape library, Magic MDK, SysON MDK
├── api/proto/              # Protobuf service definitions
├── tests/                  # Black-box suites, benchmarks, shared fixtures (tests/parser, tests/grpc, tests/testdata, …)
├── tools/                  # Nested module: referees, censuses and generators never linked by a shipped binary
├── examples/               # Example models and demos
└── docs/                   # Documentation
```

The layering test (`tests/hygiene/layering_test.go`) generates the package `OpenSysMLAsBuilt` from `go list -f '{{.Imports}}'` and evaluates the requirements of `examples/self-model/conformance.sysml` over it and the layer table of the self-model (`examples/self-model/layers.sysml`, the only copy of it); `make self-model-facts` does the same from the command line:

| layer | may import |
|---|---|
| `syntax` | `syntax` |
| `semantic` | `syntax` |
| `ir` | `syntax`, `semantic` |
| `check` | `syntax`, `semantic`, `ir` |
| `exec` | `syntax`, `semantic`, `ir` |
| `translate` | `syntax`, `semantic`, `ir`, `exec` |
| `doc` | `syntax`, `semantic`, `ir`, `exec`, `translate` |
| `workspace` | every layer below it, `check` included |
| `frontend` | every layer |

Two edges cross the order by design and stay pinned: `translate/export` imports `syntax/parser`, because the graph → notation decoder parses by nature, and `exec/runtime` receives its expression parser and argument typer from the caller (`SetExpressionParser`, `SetArgumentTyper`) rather than importing `check`. The remaining upward edges the layering tolerates are listed in `examples/self-model/layers.sysml` (`LayeredCodebase::tolerated`), each written `importer -> imported`.

`internal/translate/codegen`, the native compilation backend behind `sysml -compile`, is confined the other way round: `tests/hygiene/codegen_boundary_test.go` lists its importers, tests included — `cmd/sysml` and the black-box suite `tests/codegen` — so no core package's build or tests pay for it. Its own tests pin the compiler's typed refusals; the differential contract against the interpreter, which needs a REPL session and a C compiler, is `tests/codegen`.


---

## Core Pipeline

**Static Analysis Path:**

```
source → lexer → parser → AST → symbol index → resolve → passes
```

### 1. Source & Lexer (`internal/syntax/source`, `internal/syntax/lexer`)

- **SourceFile:** Input file (.sysml or .kerml) with byte content
- **Notation text:** `source` also owns the keyword sets (`Keywords`, `IsKeyword`, `IsKeywordIn`, `IsIdentifier`) and the helpers that read and write notation text without a parse — `NameText`/`QualifiedNameText`, `StringValue`/`StringText`, `CommentBody` — so layers that never tokenize (semantics, runtime, export) do not import the lexer
- **Lexer:** Hand-written scanner producing tokens with full position tracking
- **Trivia:** Comments and whitespace tracked as leading/trailing trivia
- **Keywords:** ~200 SysML keywords (case-sensitive, taken from `source.Keywords()`)

### 2. Parser (`internal/syntax/parser`)

- **Hand-written recursive descent** (chosen over ANTLR4/yacc/JNI bridge)
- **Rationale:** Zero overhead, full error recovery, sub-ms parses for keystroke-latency feedback
- **Entry:** `parser.New(source).ParseFile() → *ast.RootNamespace`
- **Always produces tree:** ErrorNodes on bad input, parsing never fails
- **Grammar source:** OMG pilot Xtext grammars (SysML.xtext + KerMLExpressions)

### 3. AST (`internal/syntax/ast`)

**Key architectural rule:** AST is syntax-only, **immutable after parse**

- **Node interface:** `{Span() source.Span; LeadingTrivia()/TrailingTrivia() []Trivia}`
- **NodeBase:** Embedded by all nodes
- **No semantic info in AST:** All derived data lives in **side tables keyed by node/symbol**
- **Expression AST:** Full SysML v2 expression grammar (literals, operators, feature refs, invocations, collections, lambdas)
- **Behavioral AST:** Action control-flow nodes (InitialNode, FinalNode, ForkNode, JoinNode, MergeNode, DecisionNode, ActionExecutionNode), succession edges with guards

### 4. Symbols & Resolution (`internal/semantic/symbols`, `internal/semantic/resolve`)

- **Symbol:** `{Name, Kind, Decl ast.Node, Visibility, Scope, OwnerScope}`
- **Scope:** `{Parent(), Node(), Children(), LookupLocal(name), MemberNames()}`
- **Index:** `DocumentRoot(name) *Scope` — global qualified-name index
- **Resolver:** Lazy name resolution, memoized, `ResolveQualified(scope, *ast.QualifiedName) (*Symbol, bool)`
- **Deduplication:** Short+primary names alias same `*Symbol` — dedupe by pointer when walking

### 5. Semantic Model (`internal/semantic/semantics`)

**Runtime's primary substrate. Built via `NewModel(*resolve.Resolver)`. All results memoized in side tables.**

- **`model.go`:**
  - `DirectSupertypes(sym)` — resolved generalization edges (specializes/subsets/redefines/typing)
  - `AllSupertypes(sym)` — transitive, cycle-safe
  - `Conforms(a, b) bool` — conformance checking
  - `HasSpecializationCycle(sym) bool`
- **`members.go`:**
  - `MembersOf(sym)` — local + inherited members with masking
  - `LookupMember(sym, name)` — member lookup
  - **Effective feature list per type** (substrate for runtime instantiation)
- **`multiplicity.go`:**
  - `MultiplicityOf(sym) (Range, bool)` — parse multiplicity bounds
  - `Range{Lower, Upper Bound}`; `Bound{Value int64, Infinite bool, Known bool}`
- **`eval.go`:**
  - `Eval(n ast.Node) (Value, bool)` — **constant-folder** (seed of runtime)
  - `Value{Kind ValueKind, Int, Real, Bool}` — int/real/bool/infinity only
  - Returns `ok=false` for feature refs, strings, null, invocations, collections
  - **Runtime Tier 3 extends this to full evaluator**
- **`invocation.go`:**
  - `SelectCall(scope, e, performs)` / `SelectInvocation(scope, e, args, performs)` — overload selection for a call, memoized per call site
  - `InvocationArgs(e)`, `ChainCallee(e)` — the positional arguments and the chain a call `x.f(a)` applies, as the checker and the runtime both read them
  - `ArgumentTyper` — the seam through which the checker's static argument typing (`passes.NewArgumentTyper`) is installed with `SetArgumentTyper`; `HasArgumentTyper` reports whether one is. Without one, `SelectCall` types arguments by arity and names alone

### 6. Validation Passes (`internal/check/passes`)

**Pluggable validation tiers:**

- **PassLevel:** `{LevelSyntax, LevelNameResolution, LevelType, LevelConstraint}`
- **Pass:** `{Level() PassLevel; Run(ctx, name, root) []diag.Diagnostic}`
- **Context:** Exposes `Resolver()` + `Model()` (both lazy, memoized) and `DownstreamOfFailure(ref)` — did a lower tier report a blocking diagnostic inside this reference?
- **DefaultRegistry:** SyntaxPass, NameResolutionPass, TypeCheckPass, ConstraintPass
- **Packages:** the framework — `Pass`, `PassLevel`, `Context`, `Options`, `Gathers` and the symbol and member walkers — is `internal/check/passes/kit`, a leaf the root re-exports as type aliases. The checks are grouped by domain: `passes/behavior` (state transitions, succession endpoints, control nodes), `passes/document` (document plans and queries), `passes/diagram` (layout, view renderings), `passes/identity` (identity metadata, with the workspace-wide identity gather), and the root for the rest — the registry, the static expression typer and the checks that call into it, the constraint checker and the structural rules. The root is the one place a check is registered, so it imports every domain package and no domain package imports the root; `tests/hygiene` pins both directions
- **Tiered execution:** a document-scoped pass at a higher tier is skipped once a lower tier errors; a pass marked `ElementScoped` runs and gates itself per subject through `Context.DownstreamOfFailure` ([element-scoped tier gating](../project/element-scoped-tier-gating.md))
- **Diagnostics:** `Diagnostic` and `Severity` live in `internal/syntax/diag`, a leaf package beside `source`, so the runtime and the parser report findings in the same type without importing the validation suite; the strict/default conformance switch is `diag.ConformanceMode` in the same package
- **Quick fixes:** A `Diagnostic` carries the `diag.Fix` values the layer reporting it attached, so an editor offers edits without parsing messages
- **Argument typing:** `NewArgumentTyper` is the checker's expression typing as a `semantics.ArgumentTyper`; `NewTypedModel(resolver)` is a semantic model with it installed, which is what every path that builds a `runtime.Model` (REPL, LSP workspace, gRPC cache, the analysis drivers) constructs. The runtime never installs it itself: a call selected on a model without one fails with `errNoArgumentTyper` rather than selecting on weaker typing than validation used, and `tests/hygiene` checks the production construction sites

### 6a. Highlighting (`internal/semantic/highlight`)

- **Semantic tokens:** `Tokens(content, root, scope, SegmentResolver)` — keywords, comments and literals from the lexer; declared names from the symbol table; reference segments from the resolver
- **Ordered and disjoint:** the result is sorted by offset with overlaps dropped, semantics winning, so a consumer encodes it directly
- **Vocabulary:** LSP token types and modifiers (`Classes()`, `Modifiers()` give legend order)

### 7. Workspace (`internal/workspace/model`)

- **Single source of truth:** Owns document set + global index + diagnostic cache
  + reverse reference index
- **Document:** `{source, AST, scope, version}`
- **One Workspace per session** (LSP/REPL)
- **Reverse reference index** (`refindex.go`): every name segment written in a
  workspace document, keyed by the element it denotes (`symbols.KeyOf`, i.e.
  declaring document + declaration span — stable across reindexing, unlike a
  `*Symbol`). Each segment is stored under two identities: the element it
  *reaches* (after invocation overload selection; a tied call reaches nothing)
  and the name it *writes* (an alias, where one was written), with the
  `resolve.Reference` it is a segment of. Find References matches either;
  Rename edits only the written name, and `RenameConflict` checks each
  occurrence for capture through `edit.CheckRename` — a trial reading of the
  reference with that segment respelled (`Resolver.ProbeReading`, which keeps
  what each segment reached even where the whole name then fails), so a chain
  member is read in its operand's type, a redefinition target among the
  generals, and a qualifier respelled onto an element lacking the rest of the
  name is still seen — the check the batch edit API shares. Built lazily on the first
  query after a change, over all documents with one shared resolver and
  semantic model, under the workspace's write lock; never built on the
  `didChange` path. Any mutation (`reindexLocked`, `removeLocked`, a
  conformance-mode switch) drops the whole index, because an edit to one
  document can change what a name in another resolves to (a shadowing
  declaration, an import target, an alias, an overload that ties a call).
  Library documents are never enumerated; only workspace documents are.

### 8. Standard library (`internal/workspace/libs`)

- **Source of truth:** the 116 library files under `internal/workspace/libs/stdlib/`, embedded in
  the binary; `OPENSYSML_LIBRARY_PATH` substitutes a directory of files for them.
- **Shared base:** `libs.SharedBase()` builds one frozen `symbols.Index` of the library per
  process; every model is an overlay over it (`NewOverlay`), reading the library without copying
  it.
- **Snapshot:** `internal/workspace/libs/stdlib.snapshot` is that frozen index — syntax
  trees, scopes, symbols, wildcard-import expansion, facts — serialized at build time
  (`make stdlib-snapshot`, which is `go generate ./internal/workspace/libs` and a prerequisite of
  every Makefile build and test target). The generator compresses it to `stdlib.snapshot.gz` and
  writes two generated, gitignored embed files whose `init` hands the snapshot to
  `stdlibSnapshot`: `snapshot_embedded_native.go` embeds the plain form so startup stays fast,
  and `snapshot_embedded_wasm.go` embeds the compressed form so a WebAssembly module carries
  1.2 MB instead of the 5.5 MB stream. A process decodes it instead of parsing, when the
  recorded digest of the library files, the format version and the CRC-32C over the stream all
  hold; otherwise (an edited file, a library-path override, a stale or damaged blob) it parses
  the files as before. The four files are generated artifacts, gitignored rather than committed:
  a tree without them — a
  `go install` from the module proxy — still compiles, and its binaries load the files, noted at
  debug level only; a snapshot that fails to decode is a build defect and is warned about.
  `TestEmbeddedSnapshotIsCurrent` fails when the snapshot a test build embeds lags the files.
- **Encoding:** `internal/syntax/pack` (varint scalars over a string table, one stream per kind of
  value so the gzip a wasm artefact is served with sees like values together) and
  `internal/syntax/ast/astcodec` (a node table, every node type, index references in place of
  pointers); `symbols.WriteSnapshot`/`ReadSnapshot` number scopes and symbols the same way. No
  reflection or `encoding/gob`. Decoding reproduces the object graph a fresh load builds, sharing
  and all, which `TestSnapshotIndexMatchesFreshLoad` checks structurally.
- **Facts cache:** `$XDG_CACHE_HOME/sysml-ls/libs` still holds derived facts for library sets
  the snapshot does not cover, keyed by content digest and build.

### 9. Conversion (`internal/translate/convert`, `internal/translate/export`, `internal/translate/migrate`)

- **Entry point:** `internal/translate/convert` names the formats (`ParseFormat`, `FormatOfPath`) and
  drives every conversion `sysml -convert`, `%save`, `%print` and the service's `Convert` make:
  `Convert`/`ConvertTolerant` parse notation and report a `SyntaxError`, `Migrate` runs the SysML
  v1 migration and writes its notation, `SysMLToRDF` parses and encodes. `cmd/sysml`, `repl`,
  `grpc` and `interop/flexo` call it; nothing below it imports it.
- **The mapping:** `internal/translate/export` translates between a parsed tree and a graph — `ToRDF`
  and `ToSysML` — and never migrates; it parses only where the decoder needs the grammar (to
  check preserved source text still encodes to the graph, to judge an expression's binding, and
  to read names). `internal/translate/migrate` reads SysML v1 XMI and writes SysML v2 notation, and
  knows nothing of RDF; the standard encoding of a deferred signal it writes — the ordered buffer,
  the do action's accept loop, the exit action's flush — is lowered by `internal/translate/deferred`,
  which the PSSM referee shares with it. A hygiene test pins `export` free of `migrate` and the entry point as the
  only package besides the CLI (which prints the migration report) that imports it. The result
  sidecar a migration writes (`-migration-results`) has its schema in `internal/exec/simresults`,
  which the migrator fills and the comparison (`repl`, `-compare-results`) reads without the migrator.

---

### 10. Queries and documents (`internal/ir/queryplan`, `internal/doc/queryexec`, `internal/ir/docplan`)

- **QVTS:** a document table, a `-run-query`, a REPL `%run-query` and the `RunDocumentQuery` RPC all run the same thing — a calc def over the non-normative `DocumentQueries` library, named or written inline as the body of one (`-run-inline-query`, `%run-query inline`, the request's `inline_query` under the `inline_document_query` capability) (`OpenSysML Libraries/DocumentQueries.sysml`), OpenSysML's implementation of QVTS (Query, View, Transformation for SysML v2; [the guide](../guide/qvts.md))
- **Plan:** `queryplan` compiles the calc def once into an immutable plan of `Operation`s — the library's calc defs bound by name, the expressions between them as parameters, literals, columns and lambdas; a document's plan (`docplan`) holds its tables' query plans beside its sections and prose
- **Outcome:** `queryexec` runs a plan step by step. A step answers a value — an empty collection is a value — or fails as a *path error* (the model lacks the name or feature asked for; the record carries the frontier it stopped at: the element reached, its members, features, kinds and nearest names) or a *model error* (the model breaks a constraint the step relies on — an ambiguous name, a multiplicity, a type, a unit, a duplicate key; the record carries the finding). One failing element fails a fan-out and every failing element is kept; only `Project` and `WhereFeature` may `tolerate`. The CLI exits 2 and writes the record at `checks[].outcome` under `-json`, the REPL prints it, the service fails the call with a `QueryOutcome` detail bounded for the wire — at most eight failures or findings and eight entries per frontier list, each with its whole count ([design note](design/query-outcomes.md))
- **Oracle:** the worked examples under `examples/qvts` record every command's output and exit status under `examples/qvts/expected`, and `tests/qvts` pins the recordings against the guide. The architecture self-model ([`examples/self-model`](../../examples/self-model/README.md)) models this path in `queries.sysml` and its own document's tables are such queries

## Execution Runtime Architecture

**Package:** `internal/exec/runtime`  
**Not a Pass:** Execution is stateful/iterative/value-producing (different shape than diagnostic-emitting pass)

### Tier 1 — Feature Flattening ✅

Harden `MembersOf` into stable, ordered **effective-feature list** per type:
- Own + inherited − redefined/masked
- Each entry: type + multiplicity + default-value expression
- **Schema for instance materialization**

### Tier 2 — Instance Model ✅

- **Value:** Extends `semantics.Value` → `null`, strings, **instance references**, **collections** (sequences/sets)
- **Instance:** Typed object with one feature value per effective feature (Tier 1)
- **Instantiation:** Materialize instance graph from `part`/`item` usage
  - Recursively instantiate composite features
  - Multiplicity governs feature value cardinality
  - Lazy feature value materialization

### Tier 3 — Expression Evaluator ✅

Full evaluator with **user-defined calc invocation**, **constraint evaluation**, and **requirement evaluation**:
- Feature access `x.y.z` resolved against instance feature values
- KerML operator library (`->select`, `->collect`, `size`, string ops)
- **Calc invocation:** Resolve calc symbol → extract params/return → bind args to parameters → evaluate return expression. Overloads are selected through `semantics.Model.SelectCall` with the argument typing the model carries (`errNoArgumentTyper` when it carries none)
- **Function values** (`function_value.go`, `ValFunction`): a calc definition, a calc usage with an unsupplied input or an `in calc` parameter read as a value is the calc's lowered `calcShape` plus the environment it was read in — declaring scope, the object it was read off, and, for a calc declared inside a behavior body, the frames through the innermost active run of that behavior (`EvalContext.enclosingRun`, by `frame.runs`) — never a caller's frames, and none when no such run is active. Invoking one (`f(a)` through a calc-typed parameter, or `SampledFunctions::Sample` applying its `calculation`) takes the calc invocation path (`invokeCalcShapeIn`), never a closure over statements; `valExpr` remains the distinct kind for an expression body a collection operation evaluates per element
- **Constraint evaluation:** Extract `assert`/`assume` members → evaluate boolean expressions → check satisfaction (with optional `not` negation)
- **Requirement evaluation:** Extract `subject`/`assume`/`require`/`actor` members → validate bindings → evaluate conditions
- **Scoped evaluation:** `EvalContext.scope` for name resolution, frame stack for parameter bindings
- **Membership unwrapping:** Runtime automatically unwraps AST Membership nodes when extracting members
- **Compiled calc tier** (`compile.go`, `compiled_ops.go`, `compiled_stmts.go`): a calc whose body is scalar — Integer/Real/Boolean literals, its effective `in` parameters (flattened through the specialization chain and redefinition exactly as `calcShape` lays them out for `bindCalcParameters`), the arithmetic, comparison, equality, identity, logical and conditional operators, body-local scalar declarations, `return` and `if`/`else` statements, invocations of other such calcs (cycles included, positional or by name), and the standard library's scalar functions and constants (`sqrt`, `ln`, `sin`, `TrigFunctions::pi`, … — dispatched through the resolved symbol to the same Go implementation the evaluator calls, never by bare name, so a model's own `sqrt` is an ordinary calc) — is compiled on its first invocation into a tree of Go closures over an unboxed scalar frame, held in a side table on the `Context`'s `calcShape` (the AST is untouched, and a new `Context` compiles afresh). Statements are compiled from the lowered `calcShape.Steps`: each declaration takes a fresh frame slot at compile time, masking an earlier binding of its name for the rest of its block, so shadowing and order behave as `stmtEngine` does, and a name read before its declaration is declined rather than guessed. It reproduces the evaluator's values, errors and per-node step charges exactly; the differential test (`compile_differential_test.go`) checks that over every calc in the fixture and example trees, and `compile_constructs_test.go` over focused fixtures in `testdata/compiled/`. Anything outside the subset — calc usages, `out` features, feature chains, `self`, collections and the library functions over them, quantities, strings, loops and assignments, a local without a value, a body that may run off its end, non-literal defaults — keeps the calc, and every calc calling it, on the evaluator.
  - **Fallback rule:** a traced `Context` (`ctx.trace != nil`), a non-scalar argument, an unbound parameter without a default, a receiver object where the body reads a library constant, and `OPENSYSML_CALC_COMPILE=0` run the whole invocation on the reference evaluator; the tier never falls back for a sub-expression. Argument checking (`calcShape.checkArgs`: arity and unknown names; the evaluator's refusal of a receiver beside named arguments) precedes the dispatch, so both tiers report those identically.
- **Unlocks:** Constraint checking against concrete values, `calc` execution, requirement validation, runtime behavioral verification

### Tier 4 — Behavioral AST ✅

Parse + model all behavioral bodies with unified fallback grammar:
- **Calc bodies** — `return` expressions + mixed parameter declarations (✅ **fully executable**)
- **Constraint bodies** — `assert`/`assume` with optional `not` negation (✅ **fully executable**)
- **Requirement bodies** — `subject`/`assume`/`require`/`actor` declarations (✅ **fully executable**)
- **Action bodies** — Control flow nodes (initial/final/fork/join/merge/decision) + action execution nodes + succession edges (✅ **parsed**; executed for the subset the compliance map lists)
- **State bodies** — Entry/do/exit behaviors, substates, transitions with triggers/guards/effects (✅ **parsed**; executed for the subset the compliance map lists)
- **Unified Grammar:** Body parsers use graceful fallback to general member grammar (no terminal keyword whitelists)
- **Status:** All parsers complete. Calc/constraint/requirement executable and refereed against the pilot's evaluator. Action/state executed for the subset below — control flow keywords, nested invocation, send statement — with no external referee.

### Tier 5 — Behavioral Interpreter ✅ Supported subset

**Package:** `internal/exec/runtime`  
**Status:** Executes the subset the [compliance map](https://runtime.opensysml.org/project/spec-compliance/#detailed-semantic-compliance-map) lists row by row — action flows (successions, fork/join/merge/decision, nested and typed action usages, accept and send, timed waits), state machines (hierarchical and orthogonal states, transitions with triggers/guards/effects, entry/do/exit, history, pseudostates, deferred events) and classifier behaviors over objects. Evidence: every conformance case passes (`TestExecutionConformance`; count in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/)), self-assessed against the Kernel Semantic Library — the pinned pilot evaluates expressions but executes neither actions nor state machines, so behavioral execution has **no external referee** ([what cannot be claimed](https://runtime.opensysml.org/project/spec-compliance/#what-cant-be-claimed-for-spec-compliance)). How many rows are ✅ faithful, how many ⚠️ approximate and how many 🧩 extension (UML/PSSM-derived or OpenSysML, not a SysML v2 claim) is counted from the map when the documentation site is built, not typed in here. A default run is one tool-chosen linearization (the `reverse` policy, [scheduling](design/scheduling.md)) of the partial order the model states; `explore` and `-engine check` are how the whole outcome set is seen.

**Spec Alignment:** The governing reference is the SysML v2 metamodel or the bundled KerML semantic library (`internal/workspace/libs/stdlib/`); UML 2.5.1 is a fallback only where the SysML v2 notation has no production for a concept *and* the KerML library no performance for it (state-body `fork`/`join`, history, regions). The runtime is not a UML or fUML activity engine: "token" names the executor's bookkeeping for where each performance is along the successions of the lowered graph, an implementation device, not the semantic model. What the tokens realize is succession order: a succession is a KerML `HappensBefore` link (`Occurrences.kerml`), which orders occurrences in time and carries no values — a `SuccessionFlow` is the form that carries a payload (`KerML.kerml`: `Succession specializes Connector`, `SuccessionFlow specializes Succession, Flow`). State machine execution is `Occurrences::Occurrence::isRunToCompletion` over its `runToCompletionScope` ("determines whether transition performances might happen during state entry performances within the run to completion scope"), with event dispatch `isDispatch` / `dispatchScope`. See [SPEC_COMPLIANCE.md](https://runtime.opensysml.org/project/spec-compliance/) for the detailed compliance mapping, and [the pilot differential](../project/pilot-differential.md) for what is checked against the reference implementation.

**Architecture:**

1. **ActionExecutor** — succession-ordered action execution, scheduled as a token queue over the lowered `ActionGraph`
   - Token-based control flow (initial → action → final, first/done keywords)
   - `fork`/`join` for parallelism, `decide`/`merge` for branching (`Actions::ForkAction`, `JoinAction`, `DecisionAction`, `MergeAction`)
   - Nested action invocation with attribute initialization
   - Send statement for message passing
   - ObjectFlow for pin-to-pin data routing
   - Deadlock detection via progress tracking
   - Golden trace recording with deterministic token ordering
   - APIs: `Step()`, `RunToCompletion()`, `Tokens()`, `SetBreakpoint()`, `SetTrace()`
   - Breakpoints and stepping observe action nodes, so a calc an action invokes is one step to them; only a `TraceRecorder` observes sub-expressions, and it keeps the calc on the evaluator (Tier 3's fallback rule)

2. **StateExecutor** — Event-driven state machine execution
   - Initial/final state keywords (initial/final)
   - Entry/exit/do behaviors (`do` runs while its state is active, one action per round, interleaved with the do behaviors of the states active alongside it)
   - TimeEvent waits registered on the `Context`'s `Clock`, which every executor of the context shares (`clock.go`, `advance.go`: `Context.Advance` runs all due work instant by instant; executors due together are a scheduler choice)
   - ChangeEvent condition polling
   - Guard evaluation for transitions
   - Transition effect actions
   - Hierarchical states with LCA-based entry/exit propagation
   - Orthogonal regions with multi-region event broadcasting; the order sibling regions react in is a scheduler choice, drawn per firing among the regions still active (`dispatchInOrder`), for change triggers as for queued events
   - Choice + Junction pseudostates
   - Golden trace recording for transitions/entry/exit
   - APIs: `ProcessNextEvent()`, `CurrentState()`, `EventQueue()`, `StateData()`, `SetTrace()`
   - Deferred signals in standard notation: an ordered buffer, a do-action accept loop that keeps each occurrence while the state is active, and an exit-action flush that sends each kept occurrence to `self`, executed by the ordinary do-behavior and `send` machinery (no deferral machinery of its own)
   - CallEvent matches the operation named by the trigger (`signal.go`, `state_executor.go`; `signal_test.go:TestCallEventMatchesOperationName`)

3. **Scheduler and choice points** — one resolution rule for what the library leaves unordered ([design note](design/scheduling.md))
   - Six `ChoiceKind`s (`choice.go`): token order within a step, decision branch, same-step write order, transition, region order, due order; each site resolves through the run's `scheduler` and then records a `ChoicePoint`, an informational `RunNote` (diagnostic code `choice-point`) that never alters the run
   - Every decision guard is evaluated so a second holding one is seen; a later guard that cannot be evaluated is an `UnevaluableGuard` note (`guard-unevaluable`), not a failure
   - `SchedulePolicy` (`scheduler.go`): `reverse` (default and zero value — exactly what every run did before policies existed), `declared`, `seed:<n>` (a PCG generator the run consumes, replayed by the seed), `replay:<file>` (a witness's choice lines followed move for move, then `reverse`'s picks one token a step; a move the run cannot make is a typed `ReplayError`, `replay.go`), `explore[:runs=N,depth=D]`
   - `Explore` (`explore.go`) replays whole runs from a fresh `Context` each, a recorded choice prefix then an untried alternative, the first run's choices each varied once, earliest first, before any twice (`explore_queue.go`), within `ExploreBudget` (default 1024 runs, 64 choice points); reports distinct outcomes by `Outcome.identity` with linearization counts and a witness, and `incomplete` when a bound stopped it
   - The scheduler lives in the run's `runState` beside the budget and notes; a run driven call by call (`beginExecutorRun`) keeps its own across interleaved runs, and a probe (`beginProbe`) restores the scheduler's position and notes nothing

4. **Context Integration** — Public runtime APIs
   - `InvokeCalc(symbol, args)` — Invoke calculation with arguments, return result
   - `EvaluateConstraint(symbol)` — Evaluate constraint, return satisfaction boolean (assert/assume)
   - `EvaluateRequirement(symbol)` — Evaluate requirement, return satisfaction boolean (require/subject/actor/assume/nested)
   - `ExecuteAction(symbol)` — Run action to completion, return results
   - `ExecuteState(symbol)` — Run state machine until final/suspended
   - `CreateActionExecutor(symbol)` — Create executor for debugging
   - `CreateStateExecutor(symbol)` — Create executor for debugging
   - `SetSchedule(policy)`, `Schedule()` — the policy runs started from now on resolve their choice points under (`explore` is refused: `Explore` drives it)
   - `Notes()`, `Choices()`, `unevaluableGuards()` — what the last run recorded

5. **Notation text the run reads** — the runtime imports no parser. The two places a run receives notation as text — a witness file's `input <feature> = <value>` lines (`replay.go`) and the unit a tool answers a value in (`tool.go`, `Context.UnitOf`) — are read through the `runtime.ExpressionParser` the frontend installs on the `Model` (`Model.SetExpressionParser`, normally `lower.ExpressionReader` over `parser.ParseOneExpression`), which parses the text and lowers it in the scope it is written in, so the runtime receives expression records and neither parses nor lowers text. Reaching either with none installed is the typed `errNoExpressionParser`, never a refused witness or a tool's malformed output; `tests/hygiene` checks that every shipped construction site installs it and that `internal/exec/runtime` does not depend on `internal/syntax/parser`.

**Implementation:**
- `context.go` (460 lines) — Public Execute/Invoke/Evaluate APIs, step budget enforcement
- `action_executor.go` (729 lines) — Token-flow engine with nested actions, send statement
- `state_executor.go` (1149 lines) — Event-driven state machine with do behaviors
- `executor_common.go` — Token, Event, EventQueue, ExecutionState
- `scheduler.go`, `choice.go`, `action_choice.go`, `explore.go` — scheduling policies, choice-point notes, bounded exploration
- `trace.go` (154 lines) — Deterministic execution trace recorder
- `eval.go` — Expression evaluation (binary/unary operators, literals, feature references, qualified names, type coercion)
- Lowering to execution IR lives in `internal/ir/lower/` (`ToActionGraph`, `ToStateGraph`)
- Graph-local record identity (`NodeID`, `StateID`, …, `Origin`, `GraphID`) is declared in `internal/ir/program/`, which reads no syntax; `lower` assigns it
- The closed form of a lowered graph (`ActionGraph.Closed`, `StateGraph.Closed`) is tables in `internal/ir/bir/`, which imports no other package of the module; its [canonical form](design/behavior-ir-schema.md) is what `GraphID` digests; `lower.CloseModel` writes a model's behaviors to one `bir.Model` with the shape, the relations, the traits, the connector ends and the metadata of every element they name, which `bir.Reader` answers supertype, redefinition, member, classification, attachment and annotation questions from

**Testing:**
- **Golden ASTs**: `tests/parser/testdata/parse/` — count in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/)
- **Negative tests**: `tests/parser/negative_test.go` and the `*Negative*` tests beside the parser — count in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/)
- **Unit tests**: `action_executor_test.go`, `state_executor_test.go` (action, state)
- **Conformance gate**: `.sysml` + `.expected.json` pairs, all passing - `conformance_test.go` — counts and per-category breakdown in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/); a case whose model admits several results lists them as `outcomes`, each cited to [the semantic oracle](../project/behavior-semantic-oracle.md), and is explored to prove every one reachable and nothing else; `TestExecutionConformanceUnderPolicies` re-runs the suite under `declared` and `seed:1`
- **Golden traces**: `.trace.golden` files - `trace_test.go` — count in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/); `.trace.order` files state the partial order a trace must respect (`a < b`), and a case with `outcomes` owns a `<case>.<policy>.trace.golden` per sweep policy
- **Exploration**: `explore_test.go` — every linearization reached once, determinism, each budget's incompleteness, an error as an outcome, transition, region and due order
- **Robustness**: failure-mode cases (deadlock, unbound params, missing features, dangling transitions, sourceless accept, step budget, pseudostate dead ends and cycles, history misuse, send/accept misrouting, calc arity/recursion, `perform` reference failures) - the per-feature `robustness_*_test.go` files, with the shared helpers in `robustness_test.go`
- **Coverage**: All behavioral types fully functional. Action: 14/14 features ✅. State: 13/13 features ✅. Calc: 8/8 ✅. Constraint: 5/5 ✅. Requirement: 5/5 ✅. Evaluation: 7/7 ✅.

**Measured Compliance:** See [SPEC_COMPLIANCE.md](https://runtime.opensysml.org/project/spec-compliance/) for semantic rule → implementation → test case mapping with status (✅ faithful / ⚠️ approximate / ❌ not yet implemented).

### Tier 6 — Analysis & Verification Drivers ✅

- Analysis case: subject → calc chain → result values
- Verification case: evaluate requirements → pass/fail
- Entry points: REPL `%analysis`, `%requirement`, `%satisfy`, `%constraint`, `%validate` and `%check`; CLI `-analysis`, `-requirement`, `-satisfy`, `-constraint` and `-validate`; the gRPC `RunAnalysis`, `VerifyRequirement`, `VerifySatisfaction` and `Validate*` calls
- Design: [the analysis framework](design/analysis-framework.md) — registered engines behind
  one contract, one scale for the strength of an answer, parallel isolated runs; and
  [bring your own engine](design/bring-your-own-engines.md) — how a user's engine, strategy
  or tool registers and what its answers are worth
- Landed: `internal/exec/analysis` — the contract (`Question`, `Engine`, `Result`, `Claim`,
  `Strength`, `Budget`), a per-owner `Registry` with `auto` dispatch, and the `run`, `explore`,
  `sweep` and `solve` engines as adapters over the runtime and `internal/exec/solve`; the REPL
  session and the gRPC service ask every check, run, exploration, sweep and solver question
  through it with no change to what they print or return
- Landed: `internal/exec/sweep` — sweep plans, ranges, rows, tables and the row work queue,
  and the Monte Carlo plan, layered on the runtime through the parameters a calc or case
  declares (`Context.Parameters`), the classification of a value against a type
  (`Context.ClassifyValue`) and the scalar-type reads a range is typed by
  (`Context.PositiveScalar`, `Context.QuantityNumber`); the runtime imports no package
  layered on it, and no `sweep*`, `montecarlo*`, `explore*`, `replay*`, `adopt*` or `check*`
  file may appear in it (`tests/hygiene/orchestration_test.go`); the files of those names
  still in the runtime are listed there until their feature leaves. The `montecarlo*` files
  are the runtime's own: they execute a `Simulation::MonteCarlo` case, binding the sample's
  statistics into the case's run, and leaving would export 73 identifiers of the calc run.
  The `explore*` files are the runtime's own as well: a scheduler choice-point hook
  (`Chooser`, `StepChooser`, `StepTokens`) would close the boundary at 904 exports, but 18 of
  the runtime's test files (110 tests of replay, the checker, the conformance corpus and the
  robustness suites) drive explorations as their harness, and a package's tests cannot import
  a package that imports it. Replay and the checker sit on that same hook, the held images and
  adoption copy frames, so each stays with the runtime. Eventual-response checking uses
  the same checker traversal and runtime-owned state observations. Its pending graph and
  witness search live in `internal/exec/internal/progress`, which has no runtime dependency.
  It receives only state identifiers, moves, and pending or terminal flags; the runtime
  combines the result with its search limits and errors.

---

## LSP Server

**Package:** `internal/frontend/lsp`  
**Binary:** `cmd/sysml-lsp`  
**Status:** ✅ Complete (stdio protocol, 10 LSP features, tested end to end)

### Features

**Lifecycle:**
- `initialize` — Advertise server capabilities, record the session's folders
- `initialized` — Register `workspace/didChangeWatchedFiles` for the model sources,
  archives and `.project.json` when the client accepts dynamic registration and
  does not advertise `openSysmlWatchesFiles` (watching them itself), then
  scan the folders and index every `.sysml`/`.kerml` file they hold, so cross-file
  names resolve without the editor opening each file
- `shutdown` / `exit` — Graceful termination

**Document Synchronization:**
- `textDocument/didOpen` — Track opened documents (the buffer becomes authoritative)
- `textDocument/didChange` — Incremental updates (UTF-8 byte offsets)
- `textDocument/didClose` — Revert to the file's on-disk content; the document
  stays indexed, since other documents resolve names through it, but its markers
  are withdrawn — only open documents carry diagnostics
- `textDocument/didSave` — Refresh diagnostics for every open document
- `workspace/didChangeWatchedFiles` — Reindex files created, edited or deleted
  outside the editor; a deletion leaves an open buffer alone
- `workspace/didChangeWorkspaceFolders` — Walk a folder added mid-session and
  unindex what a removed one contributed, open buffers aside

**Diagnostics:**
- Publish on document open/change; the edited document immediately, the other
  open ones on a coalesced sweep once the edit burst settles, since each sweep
  re-analyzes them
- Withdrawn (empty set) for a document the workspace no longer holds
- Syntax errors (parser)
- Semantic errors (name resolution, type checking, validation passes)
- Real-time feedback

**Hover (textDocument/hover):**
- Symbol info: name, kind, type, multiplicity
- Definition source location
- Documentation comments (future)

**Go-to-Definition (textDocument/definition):**
- Navigate to symbol declaration
- Follows qualified name chains
- Cross-document navigation

**Find References (textDocument/references):**
- Find all usages of symbol, in every workspace document, at whichever segment
  of a qualified name denotes it
- Include declaration option, reported in the declaring document
- Answered from the workspace's reverse reference index (a lookup, not a scan);
  Rename reads the same index

**Rename (textDocument/prepareRename, textDocument/rename):**
- Rewrites the name under the cursor — long or `<short>` — at its declaration
  and wherever a reference in any workspace document writes it
- Refused with an error naming the element the new name would mean when that
  name is already taken where the element is declared, or when a rewritten
  reference would afterwards read another element (`edit.CheckRename`)

**Completion (textDocument/completion):**
- Trigger characters: `:`, `.`
- Symbol-based suggestions
- Future: keyword completion, snippet support

**Semantic Tokens (textDocument/semanticTokens/full, /range):**
- Legend advertised at `initialize`; tokens classified by `internal/semantic/highlight`
- Keywords, comments and literals from the token stream; names from the symbol
  table and the resolver, with declaration/definition/readonly/abstract modifiers
- Encoded relative to the previous token, split per line; no delta support

**Code Actions (textDocument/codeAction):**
- Quick fixes only, from the `diag.Fix` values parser and resolver
  diagnostics carry — spelling of an unresolved name, importing the namespace
  declaring it, inserting a semicolon the parser located exactly

**Document Symbols (textDocument/documentSymbol):**
- Outline view (packages, parts, attributes, actions, states)
- Hierarchical structure
- Navigate within file

**Workspace Symbols (workspace/symbol):**
- Global symbol search
- Fuzzy matching
- Aggregates across every indexed document, opened or not

### Implementation

**Architecture:**
- `server.go` — Server lifecycle, stdio transport
- `base.go` — Stub handlers for unimplemented LSP methods
- `handler.go` — Custom didChange with pointer-valued Range (full vs incremental edits)
- `sync.go` — Document synchronization (didOpen/didChange/didClose/didSave)
- `files.go` — Folder scan and watched-file events (the on-disk half of the workspace)
- `lifecycle.go` — Initialize capabilities advertisement
- `diagnostics.go` — Error publishing
- `hover.go`, `completion.go`, `definition.go`, `references.go`, `symbols.go` — Feature implementations
- `posmap.go` — UTF-8 offset ↔ LSP line/character conversion
- `semantictokens.go`, `codeaction.go` — Semantic tokens and quick fixes
- `walk.go` — Reference lookup over `resolve.References`

**Testing:**
- Tests covering every feature — count in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/)
- Integration tests with mock clients
- Incremental sync edge cases (astral plane characters, multi-change, offset-zero insertion)

**Usage:**
```bash
go build -o sysml-lsp ./cmd/sysml-lsp
./sysml-lsp  # stdio mode for editors
```

**Editor Setup:**
- VS Code: Generic LSP Client extension + workspace settings
- Neovim: nvim-lspconfig custom server
- Emacs: lsp-mode manual server registration

See [the guide](../guide/) for VS Code configuration.

---

## REPL Integration

**Package:** `internal/frontend/repl`  
**Binary:** `cmd/sysml`

### Commands

**Document management:**
- `%help` — Show help
- `%list` — List current session declarations
- `%clear` — Reset session
- `%load [--cells <sel>] <path>...` — Load .sysml/.kerml files and the code cells of .ipynb notebooks

**Runtime execution:**
- `%instantiate <name>` — Create instance from part def
- `%eval <expr>` — Evaluate expression (feature refs + literals)
- `%features <object> [all|depth <n>] [json]` — Show an object's features and their values, bounded unless asked for whole or to a depth; `json` writes the graph in the API's `InstantiateResponse` shape
- `%instances` — List all created instances

**Behavioral execution:**
- `%calc <name> [args...]` — Invoke calculation with literal arguments (e.g., `%calc add 10 20`)
- `%constraint <name>` — Evaluate constraint, check assert/assume satisfaction
- `%requirement <name>` — Evaluate requirement, validate subject/require/actor conditions
- `%satisfy [name]` — Evaluate satisfaction assertions, with the requirement's subject bound to the object `by` names
- `%eval-all [name]` — Evaluate every attribute value the model states, under each definition and namespace-level usage holding it
- `%validate-all [name]` — Check every assertion about each namespace-level structure usage and the objects it holds, instantiating a usage no object is held under
- `%schedule [policy]` — Show or set the policy the next run resolves its choice points under (`reverse`, `declared`, `seed:<n>`, `replay:<file>`); `explore` is refused, since a debugging session steps one run

**Action debugging:**
- `%action <name> [<object>]` — Start debugging action execution, optionally performed by an instantiated object
- `%step` — Advance all tokens one step
- `%continue` — Run action to completion, or to the first breakpoint hit
- `%tokens` — Show active tokens with location + data
- `%break <nodeName>` — Set breakpoint on node; `%continue` stops when a token reaches it

**State machine debugging:**
- `%state <name> [<object>]` — Start debugging state machine, optionally performed by an instantiated object
- `%events` — Show event queue length
- `%current` — Show current state, stack, stateData, time
- `%advance <time>` — Advance simulation time by `<time>` units, processing every event due
- `%stop` — Stop debugging session

### Implementation

- **Session:** Manages document + runtime context + instances + debugging sessions
- **getOrCreateRuntime():** Lazy init, builds index from current document
- **Runtime commands wire to:** 
  - `runtime.Context.Instantiate()`, `runtime.Context.Eval()`, `runtime.Context.InvokeCalc()`
  - `runtime.Context.EvaluateConstraint()`, `runtime.Context.EvaluateRequirement()`
  - `runtime.Context.ExecuteAction()`, `runtime.Context.ExecuteState()`
  - `runtime.Context.CreateActionExecutor()`, `runtime.Context.CreateStateExecutor()`
- **Argument parsing:** `%calc` parses literal args via wrapper parsing (`part { attribute arg = <expr>; }`) + Membership unwrapping
- **Debugging sessions:** Session tracks active ActionExecutor/StateExecutor for step-by-step control
- **Protobuf output:** `%features … json` serializes the instance graph through `internal/frontend/protoconv` (`InstanceGraphToProtoWithin`, `GraphBounds`), the same conversion the gRPC service uses for `Instantiate`; the REPL, and so `sysml`, do not link the service or its transports

---

## Technology Choices

### Why Go?

- **Goroutines:** Concurrent reindex/query handling
- **Single binary:** Cross-platform, no JVM/runtime dependencies
- **LSP track record:** gopls demonstrates Go's suitability for language servers
- **Performance:** Fast compilation, efficient memory model

### Why Hand-Written Parser?

**Alternatives rejected:** ANTLR4-Go, goyacc, JNI/gRPC bridge to pilot

**Rationale:**
- Zero runtime overhead
- Full control over error recovery
- Sub-millisecond parses (keystroke-latency diagnostics)
- **Trade-off accepted:** Manual grammar translation from Xtext

### Incremental & Lazy Analysis

**Precedents:** gopls, rust-analyzer

- Parse immediately (syntax errors visible instantly)
- Defer name resolution / type checking until requested
- Memoize all semantic queries
- **Result:** Interactive performance even on large workspaces

---

## Development Status

See the [README's status table](../../README.md#status) for component status.

**Parser coverage:** 116/116 bundled library files parse cleanly — the 94 official SysML v2 standard library files and the 22 non-normative OpenSysML extensions: `OpenSysML Libraries/AnalysisRecords.sysml`, `DiagramLayout.sysml`, `DocumentQueries.sysml`, `HDBK1009.sysml`, `IdentityMetadata.sysml`, `MOSA.sysml`, `MigrationMetadata.sysml`, `NASASTD7009.sysml`, `NPR7120.sysml`, `NPR7123.sysml`, `NPR7150.sysml`, `OOSEM.sysml`, `OpenSysMLMathFunctions.kerml`, `OpenSysMLRenderings.sysml`, `QVTSView.sysml`, `RandomFunctions.kerml`, `Simulation.sysml`, `StateActivity.kerml`, `StateMachines.sysml`, `StateSpaceIntegration.sysml`, `Stochastic.sysml` and `SysMLValidation.sysml`. The extensions are maintained upstream at [Open-MBEE/OpenSysML-Extensions-Library](https://github.com/Open-MBEE/OpenSysML-Extensions-Library) and bundled here from its Go module at the version `go.mod` requires; its `engine-contract.json` records the names the engine binds. Conformance verified by [stdlib_conformance_test.go](../../internal/workspace/libs/stdlib_conformance_test.go). Grammar reference available at [OMG Xtext grammar](https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/tree/master/org.omg.kerml.xtext/src/org/omg/kerml/xtext).

---

## Testing Strategy

### Parser Test Contract

New grammar features require a **four-layer test contract** to ensure correctness and prevent regressions:

#### 1. Conformance Gate
- **Purpose:** Ensure stdlib continues to parse cleanly
- **Location:** `internal/workspace/libs/stdlib_conformance_test.go`
- **Test:** `TestStdlibConformance` loads all 116 bundled library files
- **Acceptance:** 116/116 files parse without errors
- **Allowlist:** `testdata/stdlib_known_failures.txt` (currently empty)
- **Failure mode:** Regression breaks previously-working stdlib files

**Usage:**
```bash
go test -v -run TestStdlibConformance ./internal/workspace/libs
```

#### 2. Golden AST Snapshots
- **Purpose:** Verify AST structure matches expected output
- **Location:** `tests/parser/golden_test.go`
- **Fixtures:** `testdata/parse/*.sysml` and `*.kerml` (one representative file per construct)
- **Goldens:** `testdata/parse/*.golden` (AST dumps)
- **Acceptance:** Parse output matches golden file
- **Update flag:** `go test -run TestGolden -update` (regenerate goldens after intentional changes)

**Coverage:**
- Package/namespace declarations
- Part/attribute definitions and usages
- Connections and relationships
- Requirements and constraints
- State machines
- Calculations
- Enumerations
- Imports and aliases
- Metadata annotations

#### 3. Round-Trip Serialization
See [round-trip serialization in the testing guide](testing.md#3-round-trip-serialization) for the
formatter, the REPL's `%save` round trip, and the interchange round-trip gates.

#### 4. Negative Test Suite
- **Purpose:** Verify parser rejects malformed input gracefully
- **Location:** `tests/parser/negative_test.go`
- **Test:** `TestNegative`, one subtest per malformed input
- **Acceptance:** each case produces diagnostics rather than panicking
- **Coverage:** Unclosed blocks, unexpected tokens, invalid syntax, incomplete behavioral members

**Example:**
```go
{
    name: "unclosed_package",
    input: "package Foo {",
    wantError: true,
},
```

---

### Behavioral Test Contract

New behavioral features (actions, states, calc, constraints, requirements) require a **four-layer test contract** to ensure execution correctness:

#### 1. Golden AST Fixtures
- **Purpose:** Lock in parse structure before execution changes
- **Location:** `tests/parser/testdata/parse/` (behavioral fixtures)
- **Coverage:** the behavioral fixtures (action, calc, constraint, requirement, state) among the whole set
- **Acceptance:** `TestGolden` passes, AST dumps match expectations
- **Update flag:** `go test -run TestGolden -update`

**Behavioral fixtures:**
- `action_control_flow.sysml`, `action_if_branch_body.sysml`, `action_mixed_params.sysml`, `action_send_port.sysml`
- `state.sysml`, `state_full.sysml`, `state_transition_variants.sysml`, `state_call_trigger.sysml`, `state_def_region_pseudostate.sysml`, `defer_ordinary_name.sysml`, `state_fork_join.sysml`, `state_history.sysml`, `state_timed_triggers.sysml`
- `calc.sysml`, `calc_defaults_and_invocation.sysml`, `calc_return.sysml`, `calc_return_parameter.sysml`
- `constraint_assert_assume.sysml`
- `requirement.sysml`, `requirement_members.sysml`

#### 2. Execution Conformance Gate
- **Purpose:** Verify behavioral execution produces expected outcomes
- **Location:** `internal/exec/runtime/conformance_test.go`
- **Test:** `TestExecutionConformance` runs `.sysml` + `.expected.json` pairs; `TestExecutionConformanceUnderPolicies` runs them again under `declared` and `seed:1`
- **Schema:** `internal/exec/runtime/testdata/conformance/README.md` (outcome format for each behavioral type; `outcomes` with an `admissible` citation when the model admits several)
- **Allowlist:** `known_failures.txt` (currently empty — all cases pass)
- **Acceptance:** Expected outputs/satisfaction match actual execution results under every policy; a case listing `outcomes` is explored, and every listed outcome must be reached and no other ([design note](design/scheduling.md#the-conformance-contract))

**Coverage (by fixture prefix, all passing; counts in [the measured counts](https://runtime.opensysml.org/project/spec-compliance/)):**
- Calc: parameter binding, return values, defaults, inherited parameters, unary operators, type coercion, qualified names, body-local usages, statement bodies, nested and from-constraint invocation
- Action: token flow, outputs, nested invocation, send/accept, port communication, `perform` reference and shorthand, accept...then, flows, loops and decisions
- State: simple, do behavior, concurrent do, transition effect, choice/junction/fork-join pseudostates, orthogonal regions and region pseudostates, shallow/deep history, deferred signals in the standard buffer encoding, call and timed triggers, signal discrimination/unmatched, self signal
- Requirement: require/subject/actor/assume satisfaction, nested
- Instance: derived feature values, constraint binding, inherited constraints, nested usage bodies
- Unit and quantity evaluation
- Constraint: assert/assume satisfaction, negation
- Satisfy assertions, variations, redefinitions, variants, feature chains, string operations, nested behaviors, element filters, the ball-and-chain model, and one each of attribute, connector, cubesat and view

**Usage:**
```bash
go test -v -run TestExecutionConformance ./internal/exec/runtime
```

#### 3. Golden Execution Traces
- **Purpose:** verify *how* execution proceeds (ordering, scheduling), not only the final result
- **Location:** `internal/exec/runtime/trace_test.go`
- **Test:** `TestExecutionTrace` compares executor traces against `.trace.golden`, and against the partial order a `.trace.order` states (`a < b` per line)
- **Determinism:** Token sorting by ID, fixed event queue tie-breaking; each `choice` the run made is a trace line, so a golden pins one linearization and a case with `outcomes` owns one golden per sweep policy (`<case>.<policy>.trace.golden`)
- **Acceptance:** Trace output matches golden file
- **Update flag:** `go test -run TestExecutionTrace -update-traces`
- **Coverage:** `.trace.golden` files for action, calc, state, constraint, accept and string execution

**Trace format:**
- Action: `step N: token T1@node1, token T2@node2` (sorted)
- State: `entry: StateName [hasEntryAction]`, `transition: From -> To [event]`, `exit: StateName [hasExitAction]`

#### 4. Runtime Robustness Tests
- **Purpose:** Verify malformed/pathological behaviors fail gracefully (typed errors, no panics/hangs)
- **Location:** one `internal/exec/runtime/robustness_<feature>_test.go` per feature, with the shared helpers in `robustness_test.go`
- **Test:** the `TestRuntimeRobustness*` functions, one subtest per failure mode; a feature's cases live in its own file and function, so two features never edit one registry
- **Acceptance:** All return typed errors, never panic, timeout guard (60s) prevents hangs

**Failure modes:**
- Deadlocked action (join starvation)
- Decision with no satisfied guard
- State machine with dangling transition
- Sourceless accept...then written first in its body or after a member that is not a state
- Calc with unbound parameter, surplus or unknown-named arguments, no result, non-calc target, direct or mutual recursion
- Constraint referencing missing feature
- Step budget exceeded
- Fork/join misuse (branches sharing a region, join with one incoming branch)
- Region pseudostate with no satisfied guard, or a cycle
- Non-numeric time trigger
- Send that reaches only its addressee, accept of an unsent type, send through an unconnected port
- History outside a composite state, or without a record or default
- Non-terminating do behavior
- Call of an unhandled operation, call argument of the wrong type
- `perform` of a missing action, `perform` reference cycle

**Usage:**
```bash
go test -v -run TestRuntimeRobustness -timeout 60s ./internal/exec/runtime
```

---

### Declared errata (`tools/oracle/errata`)

The three pilot oracles read OMG-published material, which is sometimes wrong itself.
`tools/oracle/errata` is the registry of those defects: file, line, published bytes, the specification
clause violated, the derivation, and the corrected text where the intended reading is unambiguous.
The overlay mechanism and the entries for the bundled standard library live in the product's
`internal/workspace/libs/errata`, which `internal/workspace/libs` applies on read; the registry adds the
corpus entries and the corrected copy of a corpus root an oracle runs over a second time.
The published corpus is never written to — corrections are applied to a copy under the oracle's
output directory — and an entry whose published text no longer matches the bytes on disk fails a
test rather than rotting. Each oracle reports both censuses; the as-published one stays the
conformance statement. See [the declared errata overlay](../project/errata-overlay.md).

---

### Behavioral Semantics Map

**See:** [SPEC_COMPLIANCE.md](https://runtime.opensysml.org/project/spec-compliance/) for semantic rule → implementation → test case → status mapping.

Every behavioral feature must have:
- Semantic rule reference: the SysML v2 metamodel or the bundled KerML semantic library, and UML 2.5.1 only where neither has the concept
- Implementation location (file:function)
- Test case(s) exercising the feature
- Status: ✅ Faithful / ⚠️ Approximate / ❌ Not Yet Implemented / ⛔ Deliberate Divergence / 🚧 Known Failure

<!-- doc-counts:begin refereed-figures -->
**Measured against the pinned reference** (`PILOT_TAG=2026-10`, artifact `0.64.0`). Every number below is generated by `make docs-counts` from the committed baselines and gated; none of them is typed in by hand.

- **Corpus agreement:** 558 of 958 files agree diagnostic-by-diagnostic; 148 diagnostics are ours alone and 2474 the reference's alone, and the first number must be read by root: the aggregate includes candidate conformance differences, intentional execution-scope warnings on reference corpora and diagnostics from our own examples ([differential](../project/pilot-differential.md), `go run -C tools ./cmd/pilot-diff`).
- **Declared-diagnostic silence:** of the 514 declared `errors` rows in the reference's own Xpect suites, we report nothing for 0. 245 we report word-for-word; 248 wording-only and 7 location-only differences are agreement in substance and are not counted as gaps; 0 more we report as a warning and 2 elsewhere in the file ([Xpect oracle](../project/pilot-xpect.md), `go run -C tools ./cmd/pilot-xpect`).
- **Scope agreement:** 230 of 230 declared scope assertions match exactly (same source).
- **Permissiveness gaps:** of 374 invalid models we wrote ourselves, the reference rejects 2 that we accept by default, and 350 both reject; 2 further cases agree only when we are asked strictly. We authored every one of these cases ourselves, so the denominator measures the reach of our own corpus and not our conformance; agreement reached only under an opt-in strict mode is weaker evidence than agreement by default ([rejection oracle](../project/pilot-rejection.md), `go run -C tools ./cmd/pilot-reject`).
- **Declared errata:** the registry declares 13 defect(s) in the published reference material — 6 with a specification-derived correction, 7 documented without one, since no intended reading can be inferred ([OMG issues](../project/omg-issues.md), `tools/oracle/errata`). Every figure above is as published and stays the conformance statement; running the same oracles over the corrected text instead reports 559 of 958 files agreeing, 147 diagnostics ours alone and 2474 the reference's alone, 0 declared rows we are silent on, and 0 of 374 authored cases the reference alone rejects. The corrected figures are diagnostic only: an erratum never reclassifies a divergence category, and the published corpus is never edited.
- **Self-assessed surface:** the action, state-machine and classifier-behavior rows have no external referee at all — the four refereed figures above cannot see them, because the pinned artifact evaluates expressions but executes neither actions nor state machines. [Spec compliance](https://runtime.opensysml.org/project/spec-compliance/) counts them.

What these numbers cannot show: the OMG corpora are demonstrations rather than an official conformance suite; the differential is one-directional, comparing the diagnostics the two implementations report on the same files; the Xpect suites are the pilot authors' test intent rather than a certification oracle; and none of these is a percentage of the specification — no global compliance figure is claimed anywhere.

**Row bookkeeping:** the ✅/⚠️/❌/⛔ status of each tracked rule stays in [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) as a census of our own row list, counted when the documentation site is built rather than committed. It moves when rows are rewritten and does not move when an oracle does, so it is not the progress measure.
<!-- doc-counts:end refereed-figures -->

Calc/constraint/requirement functional and refereed. Action/state executed for the supported subset (fork/join/decision, TimeEvent/ChangeEvent, guards, hierarchy, orthogonal regions all tested); every conformance case passes, with no external behavioral referee. Fork/join, shallow/deep history and deferred events are implemented and reachable from source text — see [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) and the [grammar reference](../reference/grammar/README.md).

---

### Unit & Integration Tests
- **Unit tests:** Per-package test coverage (lexer, parser, semantics, runtime)
- **Integration tests:** End-to-end REPL/runtime scenarios
- **Test fixtures:** `tests/testdata/*.sysml`, `tests/testdata/*.kerml`
- **Golden files:** Expected parse/resolve/diagnostic outputs
- **Verification:** `go test ./...` (all tests pass), `go build ./...` (clean build)

### Contributing New Grammar Features

When adding parser support for new SysML v2 constructs:

1. ✅ Add representative example to `testdata/parse/*.sysml`
2. ✅ Run `go test -run TestGolden -update` to generate golden
3. ✅ Verify `TestStdlibConformance` still passes (no regressions)
4. ✅ Add negative test case if construct has error conditions

### Contributing New Behavioral Features

When adding execution support for behavioral constructs (actions, states, calc, constraints, requirements):

1. ✅ Add golden AST fixture to `tests/parser/testdata/parse/` (if not already covered)
2. ✅ Implement semantics in `internal/exec/runtime/` (executor or evaluator)
3. ✅ Add conformance case: `.sysml` + `.expected.json` in `internal/exec/runtime/testdata/conformance/`
4. ✅ Add golden trace case: `.trace.golden` for ordering-sensitive features (fork/join, transitions)
5. ✅ Add robustness test for failure modes (deadlock, unbound params, missing refs)
6. ✅ Update the area's source under [`docs/project/spec-compliance/`](../project/spec-compliance/README.md) with semantic rule → implementation → test → status
7. ✅ Verify all tests pass: `go test ./internal/syntax/parser/ ./internal/exec/runtime/`

See [CONTRIBUTING.md](../../CONTRIBUTING.md) for full contribution guidelines.

---

## References

- **OMG SysML v2.1 Beta 1 Spec:** [https://www.omg.org/spec/SysML/2.0](https://www.omg.org/spec/SysML/2.0) (2026-10 release)
- **Pilot Implementation:** [SysML-v2-Pilot-Implementation 2026-10](https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/releases/tag/2026-10)
- **Pilot Xtext Grammar:** `SysML.xtext` + `KerMLExpressions` (OMG reference implementation)
- **Metamodel:** OMG SysML v2 metamodel (semantic foundation)
- **Precedents:** gopls (Go LSP), rust-analyzer (Rust LSP), IPython/Jupyter (REPL design)
