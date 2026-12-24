<p align="center">
  <a href="https://opensysml.org#gh-light-mode-only"><img src="docs/assets/opensysml-badge-light.svg" alt="OpenSysML" width="160"></a>
  <a href="https://opensysml.org#gh-dark-mode-only"><img src="docs/assets/opensysml-badge-dark.svg" alt="OpenSysML" width="160"></a>
</p>

# OpenSysML MDK — Runtime Environment and Development Kit

[![CircleCI](https://dl.circleci.com/status-badge/img/gh/Open-MBEE/OpenSysML/tree/main.svg?style=shield)](https://dl.circleci.com/status-badge/redirect/gh/Open-MBEE/OpenSysML/tree/main)
[![Quality gate](https://sonarcloud.io/api/project_badges/measure?project=Open-MBEE_OpenSysML&metric=alert_status)](https://sonarcloud.io/summary/new_code?id=Open-MBEE_OpenSysML)
[![Coverage](https://sonarcloud.io/api/project_badges/measure?project=Open-MBEE_OpenSysML&metric=coverage)](https://sonarcloud.io/component_measures?id=Open-MBEE_OpenSysML&metric=coverage)
[![Maintainability](https://sonarcloud.io/api/project_badges/measure?project=Open-MBEE_OpenSysML&metric=sqale_rating)](https://sonarcloud.io/component_measures?id=Open-MBEE_OpenSysML&metric=Maintainability)
[![Reliability](https://sonarcloud.io/api/project_badges/measure?project=Open-MBEE_OpenSysML&metric=reliability_rating)](https://sonarcloud.io/component_measures?id=Open-MBEE_OpenSysML&metric=Reliability)
[![Security](https://sonarcloud.io/api/project_badges/measure?project=Open-MBEE_OpenSysML&metric=security_rating)](https://sonarcloud.io/component_measures?id=Open-MBEE_OpenSysML&metric=Security)

[![Release](https://img.shields.io/github/v/release/Open-MBEE/OpenSysML?label=release)](https://github.com/Open-MBEE/OpenSysML/releases/latest)
[![Go reference](https://pkg.go.dev/badge/github.com/Open-MBEE/OpenSysML.svg)](https://pkg.go.dev/github.com/Open-MBEE/OpenSysML)
[![PyPI](https://img.shields.io/pypi/v/opensysml?label=pypi)](https://pypi.org/project/opensysml/)
[![Python versions](https://img.shields.io/pypi/pyversions/opensysml)](https://pypi.org/project/opensysml/)
[![License](https://img.shields.io/badge/license-Apache--2.0-blue)](LICENSE)
[![Documentation](https://img.shields.io/badge/docs-runtime.opensysml.org-blue)](https://runtime.opensysml.org/)

The OpenSysML Runtime Environment and Development Kit (OpenSysML MDK) is a SysML v2 and
KerML 1.1 implementation in Go. It provides a language server, an interactive REPL, an execution
runtime, an embeddable Go API, and Python, Node/TypeScript, Java, Rust, .NET, Julia and MATLAB client libraries,
covering the lifecycle from authoring through execution with the integrated tooling systems
engineers expect from a modern language ecosystem. It is the runtime of
[OpenSysML](https://opensysml.org/), the open source SysML v2 suite of the
[OpenMBEE](https://www.openmbee.org) community; this repository is the MDK, and the pages
below use "OpenSysML" for it where no confusion with the suite is possible. The MDK is
the second generation of OpenMBEE's Model Development Kit, expanded and updated for
SysML v2; its [Cameo plugin](editors/mdk/README.md) is Magic MDK.

**It runs the model.** A validator reads declarations; an expression evaluator computes a value
from the ones it is handed. OpenSysML materializes the instances a model describes, evaluates
their features through the whole part tree with units carried and checked, performs actions on
those objects and advances state machines on a clock, and decides requirements, analysis
objectives and satisfaction claims against what it finds. Because it runs the model, it finds
what reading cannot: a mass rollup whose one unvalued leaf makes the total incomputable, a
calculation whose result comes out in the wrong dimension, a well-formed action with no step to
start at. The [runtime showcase](examples/runtime-showcase/README.md) is a set of small models
built around exactly those questions, run and reported; the first of the [examples](#examples)
below is the shortest version.

It is fast. The public [Apollo 11 SysML v2 model](https://github.com/airbus/apollo-11-sysml-v2)
— 28 files, 7,200 lines — parses in **8 ms** (42 MB/s on one core) and loads, resolves and
validates against the full standard library in **0.27 s**. The measurement and how to repeat
it are in [performance](docs/internals/performance.md#a-real-model-apollo-11). The same model
is where the runtime earns its keep: the pinned OMG pilot validator passes it without a finding
and OpenSysML reports no error, yet its calculations and its mission action each stop at a
defect only execution reaches — see [the showcase's Apollo 11 section](examples/runtime-showcase/README.md#apollo-11).

The basis for these claims, and their limits, are documented in
[spec compliance](docs/project/spec-compliance/) and the
[pilot differential](docs/project/pilot-differential.md): every diagnostic is compared against the
pinned OMG pilot implementation over that implementation's own corpora, and no conformance
certification is claimed.

## Quick start

**Introductory material:** [the guide](docs/guide/) and the
[document generation manual](docs/manual/README.md)

**Complete searchable documentation:** <https://runtime.opensysml.org/> — the same pages as
[docs/](docs/), rendered from `develop`.

### Install

**Install script** — picks the release build for this machine, verifies it against the
release's `SHA256SUMS.txt`, and installs `sysml` and `sysml-lsp`:
```bash
# Linux and macOS: /usr/local/bin when writable, otherwise ~/.local/bin
curl -fsSL https://opensysml.org/install.sh | sh
```
```powershell
# Windows: %LOCALAPPDATA%\Programs\OpenSysML, added to the user PATH
irm https://opensysml.org/install.ps1 | iex
```
Both scripts take a release (`--version v0.14.1`, `nightly`), a tool list (`--tools sysml`,
`sysml-lsp`, `sysml-grpc`, `sysml-jupyter-kernel`, `sysml-mcp`, or `all` for every tool the chosen release
published, read from its `SHA256SUMS.txt`) and a destination (`--prefix`, or `-InstallDir` on
Windows), and `--dry-run` shows the choice without installing; `sh -s -- --help` lists the rest. The scripts are [`install.sh`](install.sh) and [`install.ps1`](install.ps1) in
this repository, so a checkout runs them as `./install.sh`.

**Download pre-built binaries by hand:**
```bash
# Linux x64 (use opensysml-linux-arm64.tar.gz on arm64)
wget https://github.com/Open-MBEE/OpenSysML/releases/latest/download/opensysml-linux-amd64.tar.gz
tar xzf opensysml-linux-amd64.tar.gz && sudo mv sysml sysml-lsp /usr/local/bin/

# macOS (Intel or Apple Silicon) — see the note below
brew install Open-MBEE/tap/opensysml
```

**With a Go toolchain (build locally instead of downloading pre-built binaries):**
```bash
go install github.com/Open-MBEE/OpenSysML/cmd/sysml@latest
go install github.com/Open-MBEE/OpenSysML/cmd/sysml-lsp@latest
```
`sysml -version` reports the module version for a tagged build and the commit
when that information was recorded by a checkout build.

**Or build from source:**
```bash
make build
./bin/sysml
```

> **macOS — use the install script or Homebrew.** The released binaries are not Developer ID
> signed or notarized, so a tarball downloaded *in a browser* carries `com.apple.quarantine`
> and Gatekeeper shows "cannot be opened because the developer cannot be verified". The
> install script and Homebrew both download with `curl`, which never sets that attribute, so
> neither meets the prompt.
> When the tarball is downloaded directly (`curl -fL ... opensysml-darwin-arm64.tar.gz`, followed
> by `xattr -d com.apple.quarantine`), see
> [the guide](docs/guide/01-install.md#macos-gatekeeper). Signing and notarization are the
> intended long-term resolution —
> [docs/project/macos-distribution.md](docs/project/macos-distribution.md).
>
> Install by the **fully-qualified** name. Homebrew 6 requires third-party taps to be trusted
> before their Ruby is loaded, and `brew install Open-MBEE/tap/opensysml` trusts just that
> formula. `brew tap Open-MBEE/tap && brew install opensysml` needs
> `brew trust --formula Open-MBEE/tap/opensysml` in between.

### Examples

**A model that runs.** `saturnIBAscent` is an analysis case bound to a two-stage rocket; its
outputs are computed from the rocket equation over the stages' masses and specific impulses,
with units, and its objective is a requirement. Arguments in parentheses rebind its inputs:

```bash
$ sysml -quiet -analysis DeltaVBudget::saturnIBAscent examples/runtime-showcase/delta-v-budget.sysml
✓ package DeltaVBudget
✓ DeltaVBudget::saturnIBAscent
  stage1DeltaV = [3037.6966629706967 [SI::'m/s']]
  stage2DeltaV = [6432.955324716369 [SI::'m/s']]
  margin = [70.65198768706614 [SI::'m/s']]
  objective reachesOrbit: satisfied
  standing: value (observed: 1 run under reverse)

$ sysml -quiet -analysis "DeltaVBudget::saturnIBAscent(required = 9800 ['m/s'])" examples/runtime-showcase/delta-v-budget.sysml
✓ package DeltaVBudget
✗ DeltaVBudget::saturnIBAscent(required = 9800 ['m/s'])
  stage1DeltaV = [3037.6966629706967 [SI::'m/s']]
  stage2DeltaV = [6432.955324716369 [SI::'m/s']]
  margin = [-329.34801231293386 [SI::'m/s']]
  objective reachesOrbit: not satisfied: margin > 0 ['m/s']
  standing: value (observed: 1 run under reverse)
```

The same file's `InjectionDeltaV` types a gravitational parameter as a force. Every name
resolves and every operator applies, so validation passes it; the runtime computes the number
and refuses to store it as a speed:

```bash
$ sysml -quiet -calc "DeltaVBudget::InjectionDeltaV(3.986E14 [SI::N], 6563000 [SI::m], 384400000 [SI::m])" examples/runtime-showcase/delta-v-budget.sysml
✓ package DeltaVBudget
sysml: calc invocation failed: calc DeltaVBudget::InjectionDeltaV: result: type mismatch: cannot write 3135.1638390999387 [kg**0.5/s] (dimension M^0.5·T^-1) to a feature typed by SpeedValue (dimension L·T^-1)
  standing: not covered (…)
```

The [runtime showcase](examples/runtime-showcase/README.md) continues from here: a recursive
mass rollup, a reliability requirement asserted of two missions, a mission action that branches
on its remaining budget, a clocked state machine, and the Apollo 11 model under the same tool.

**Interactive modeling:**
```bash
$ sysml
sysml> part def Wheel { attribute diameter = 16.0; }
✓ part def Wheel

sysml> %instantiate Wheel
✓ Created instance of Wheel
  ID: 1
  Use %features Wheel to inspect

sysml> %features Wheel
Instance: Wheel (ID: 1)
Features:
  diameter = 16.0
  ownedPorts = []
  performedActions = []
  ownedActions = []
  exhibitedStates = []
  ownedStates = []
  shape = []
  envelopingShapes = []
  boundingShapes = []
  voids = []
  isSolid = true
  subitems = []
  subparts = []
  checkedConstraints = []
```

**Behavioral execution:**
```bash
sysml> calc add { in x; in y; x + y }
✓ calc add

sysml> %calc add 10 20
✓ add(10, 20)
  = [30]
  standing: value (observed: 1 run under reverse)

sysml> constraint ValidSpeed { 65 <= 120 }
✓ constraint ValidSpeed

sysml> %constraint ValidSpeed
✓ Constraint ValidSpeed passed
  standing: holds (observed: 1 run under reverse)
```

**Action & state debugging:**
```bash
sysml> action MyWorkflow { attribute result = 0; first start; then action compute { assign result := 42; } then done; }
✓ action MyWorkflow

sysml> %action MyWorkflow
✓ Started action executor for "MyWorkflow"
  State: Running
  Tokens: 1

Use %step to advance, %tokens to inspect, %continue to run to completion

sysml> %break compute
✓ Breakpoint set at node "compute"
  %continue runs until a token reaches it

sysml> %continue
⏸ Paused at breakpoint "compute"
  State: Suspended
  Tokens: 1

Use %tokens to inspect, %step or %continue to resume

sysml> %tokens
Active tokens (1):
  Token 1 @ compute
  Values:
    result = 0

sysml> %continue
✓ Action completed
  Final state: Completed
  Results:
    result = 42

sysml> state TrafficLight { entry; then red; state red; state green; transition first red then green; }
✓ state TrafficLight

sysml> %state TrafficLight
✓ Started state machine executor for "TrafficLight"
  Current state: red
  Time: 0.0
  Events: 1

Use %events to see queue, %current for state, %advance <time> to step

sysml> %advance 30
✓ Advanced to 30.0 (1 event(s) processed)
  Current state: green
  Last event at: 0.0
  Remaining events: 0
  Action state: Completed
  Tokens: 0
  The action runs in a context of its own, whose clock advanced from 0.0 to 30.0

✓ Action completed
  Results:
    result = 42
```

**Further demonstrations are available in
[examples/repl-behavioral-demo.sysml](examples/repl-behavioral-demo.sysml).**

---

## Overview

The project provides the tooling familiar from the Python, Rust and Go ecosystems, applied to
SysML v2:

- **Execution Runtime** — More than a validator: instantiate parts, evaluate constraints against concrete values and execute calc and analysis cases. Actions and state machines run for the subset the compliance map lists (activity fork/join parallelism, decision guards, hierarchical/orthogonal states, choice/junction pseudostates, TimeEvent/ChangeEvent/AcceptEvent, sourceless transitions); every conformance case passes, self-assessed against the Kernel Semantic Library, since no external referee executes behavior. A default run is one tool-chosen linearization of the order the model states, and `explore`/`check` show the whole set, up to their budgets (a result that hit one says so). See [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) for the measured behavioral coverage and the [runtime showcase](examples/runtime-showcase/README.md) for what running a model finds that validating it cannot.
- **Language Server** — A standard LSP server (`sysml-lsp`) with live diagnostics, semantic hover, go-to-definition, find references, completion, signature help, workspace-wide symbol search, formatting, rename, semantic tokens, quick fixes, code lenses, inlay hints and folding ranges. A VS Code extension with TextMate grammars for `.sysml` and `.kerml` ships in [editors/vscode](editors/vscode) — its diagram panel draws the model beside the editor with zoom, pan and fit, click-to-select highlighting, show/hide of relationship kinds, drag-to-layout and an auto layout (Graphviz's, or ELK's where no `dot` is installed) that writes nothing — an Emacs package in [editors/emacs](editors/emacs) pairs `sysml-mode` and `kerml-mode` with an lsp-mode client and a text view of the model — and any editor with a generic LSP client can drive the server directly — [guide chapter 8](docs/guide/08-editors.md) walks through all of them. *Not yet:* the extension is not on a marketplace — install the nightly `opensysml.vsix` or build it from source — and the server answers no semantic token delta requests.
- **Interactive REPL** — An exploratory modeling environment: define models incrementally, evaluate expressions interactively, instantiate parts, run calculations and inspect runtime state, comparable to IPython or Jupyter for systems engineering.
- **Jupyter Kernel** — `sysml-jupyter-kernel` runs the REPL session behind the Jupyter protocol, so notebook cells hold SysML: declarations accumulate across cells, expressions evaluate, every `%` command works as at the prompt, and views and documents render as Mermaid, SVG, Markdown, tables, HTML or JSON. `pip install jupyter-opensysml-kernel && python -m jupyter_opensysml_kernel install` registers it ([guide chapter 12](docs/guide/12-jupyter.md)).
- **MCP Server for Coding Agents** — `sysml-mcp` serves the toolchain to OpenCode, Claude Code, Cursor, Codex, VS Code Copilot, Gemini CLI, Devin and any other Model Context Protocol host over stdio: the language server's workspace, the runtime's one-shot service and persistent REPL sessions as tools an agent calls. `npx -y @openmbee/sysml-mcp` (or `npx -y @openmbee/opensysml-mcp`, the same runner under the name the other npm packages share) runs it with nothing preinstalled, `sysml-mcp -http 8765` serves one long-lived server over Streamable HTTP for remote agents or several agents over one workspace (loopback as it is, any other address behind a bearer token), and `sysml-mcp -print-config <host>` writes the host's configuration block, in URL form with `-http` ([MCP server reference](docs/reference/sysml-mcp.md)).
- **Apache Airflow Provider** — `airflow-provider-opensysml` makes a model something an Airflow 3 DAG depends on, asks, waits for and is generated from: `sysml_model_asset` schedules a DAG on the model's content, `SysMLAnalysisOperator` and `SysMLVerifyOperator` run cases and ask requirement, constraint, satisfaction and object questions with the service's verdicts, `SysMLRequirementSensor` defers a task until a requirement holds, and `SysMLActionDag` turns an `action def` into the DAG itself from the `graphs:1` export, with the model's `satisfy … by` statements as gates. `pip install airflow-provider-opensysml` ([Airflow provider reference](docs/reference/airflow-provider.md)).
- **Constraint Solving** — In addition to evaluating what holds of an object, an external SMT solver determines whether a constraint, requirement or satisfaction assertion *can* hold, which conditions conflict when it cannot, which values would satisfy it, which variants a model permits, and what optimizes an `analysis def`'s objectives. The solver is optional and discovered at runtime. [The REPL command reference](docs/reference/repl-commands.md) documents each command, and [installing a solver](docs/guide/01-install.md#installing-a-solver-optional) describes how to obtain one. The design follows OpenMBEE's [HMF](https://github.com/hivecore-dev/hmf) (see [Acknowledgements](#acknowledgements)).
- **Embeddable Go API** — `client/opensysml` provides every service RPC in process through the engine the calling binary already links (no port, no child process and no serialization round trip), or over the Connect protocol against an externally hosted service. See [client/opensysml/README.md](client/opensysml/README.md).
- **Python Client Library** — gRPC-based Python bindings for programmatic access: parse models, resolve symbols, evaluate expressions, instantiate parts, execute actions/state machines. Includes IPython display hooks for Jupyter notebooks and pandas DataFrame integration. Constraint, requirement, satisfaction and calc verdicts are available as RPCs (`verify_constraint`, `verify_requirement`, `verify_satisfaction`, `calc`).
- **Node/TypeScript Client Library** — `@openmbee/opensysml` for Node and the browser, over the Connect protocol with protobuf bodies: parse, evaluate, look up symbols and instantiate, with values as discriminated unions. No native addon; optional npm packages supply a standalone service binary on supported platforms ([client/node/README.md](client/node/README.md)).
- **Java Client Library** — `org.openmbee:opensysml` uses the JDK's `java.net.http.HttpClient` for Connect calls. Its release verifier, `sigstore-java`, brings in gRPC libraries and shaded Netty at runtime ([client/java/README.md](client/java/README.md)).
- **Rust Client Library** — A blocking client for the local `sysml-grpc` service, with no asynchronous runtime in its default dependency tree, available from the [Rust crate documentation](client/rust/README.md).
- **.NET Client Library** — `OpenMBEE.OpenSysML`, an asynchronous C# client for .NET 10 over gRPC or the Connect protocol, with typed methods, a lower-level `CallAsync` for unwrapped RPCs, and packages on NuGet ([client/dotnet/README.md](client/dotnet/README.md)).
- **Julia Client Package** — `OpenSysML`, a thin JSON-over-HTTP client using `HTTP.jl` and `JSON.jl` for Julia 1.10+: parse, evaluate, instantiate, execute and query, with `call` reaching the whole RPC surface ([client/julia/OpenSysML/README.md](client/julia/OpenSysML/README.md)).
- **MATLAB/Octave Client Package** — `+opensysml`, the same thin JSON-over-HTTP client for MATLAB R2019b+ and GNU Octave 7+, so the environment a modeler already runs talks to the service directly ([client/matlab/README.md](client/matlab/README.md)).

See the [client libraries reference](docs/reference/clients.md) for help choosing a client, its transports and coverage.
- **Modern Toolchain** — Incremental compilation, a bundled standard library and persistent semantic caches. A model is a set of files, named on the command line or opened by the editor.

## Goals

- **Performance:** sub-millisecond parsing, a single static binary, and no JVM or Eclipse runtime
- **Completeness:** SysML v2 textual notation support (116 of 116 standard library files parse cleanly: 94 vendored OMG files and 22 OpenSysML extensions)
- **Executable models:** instantiate, evaluate and simulate, turning specifications into running systems
- **Practical ergonomics:** multi-file workspaces, incremental analysis and detailed diagnostics

## Status

The project is under active development, with the core infrastructure operational:

| Component | Status |
|-----------|--------|
| Lexer/Parser (structural + behavioral grammar) | ✅ Operational (116/116 stdlib clean - see [conformance gate](internal/workspace/libs/stdlib_conformance_test.go)) |
| Symbol resolution & type system | ✅ Complete |
| Semantic layer (operators, builtins, validation) | ✅ Complete |
| Feature chain resolution (member access) | ✅ Supported subset — Kernel Semantic Library members (`self`, `timeSlices`, `superoccurrence`, `localClock`, `predecessors`, …) stay out of an object's shape and are read-only, answered from what the runtime tracks, the library's declared value, the composition they invert or their multiplicity (see [spec compliance](https://runtime.opensysml.org/project/spec-compliance/#instantiation-and-feature-values-sysml-v2-763-usages-kerml-7411-feature-values-83)) |
| Validation passes (typing conformance, redefinition) | ✅ Complete |
| Native document generation | ✅ Document queries (`%run-query`, `-run-query`), document definitions with sections, paragraphs, inline runs, tables (including grouped, with computed columns), lists and embedded diagrams, rendered to Markdown (`-render-document`, `%render-document`), semantic HTML with an overridable stylesheet (`-doc-form html`), a linked multi-document set (`-render-documents`) with cross-document references, or PDF (`-doc-form pdf`) — see [the document generation manual](docs/manual/README.md) |
| Expression evaluator & instance model (runtime Tiers 1-3) | ✅ Supported subset — an object carries the Systems, Domain and OpenSysML library features of its kind; its Kernel Semantic Library members are read-only and answered by the Kernel-member read rule rather than materialized (see [spec compliance](https://runtime.opensysml.org/project/spec-compliance/#instantiation-and-feature-values-sysml-v2-763-usages-kerml-7411-feature-values-83)) |
| Runtime operators (equality, logical, negation) | ✅ Complete |
| Workspace/reindex/file watching | ✅ Complete |
| Behavioral parser (unified grammar with graceful fallback) | ✅ Complete (golden ASTs and negative tests, counted in [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) when the documentation site is built) |
| Calc invocation, constraint & requirement evaluation | ✅ Complete (conformance gate over the calc/constraint/requirement/satisfy cases) |
| Action execution engine (Tier 5) | ✅ Supported subset (conformance gate over the action cases passes; self-assessed, no external referee — the ✅/⚠️/🧩 rows are counted in [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) at site build) |
| State machine runtime (Tier 5) | ✅ Supported subset (conformance gate over the state cases passes: transitions, accept events, sourceless; pseudostates and call-event triggers are UML/PSSM-derived, 🧩 in [spec compliance](https://runtime.opensysml.org/project/spec-compliance/)) |
| REPL debugging commands | ✅ Complete — `%constraint`, `%requirement`, `%satisfy` and `%calc` also answer from the command line (`-constraint`, `-requirement`, `-satisfy`, `-calc`) and over gRPC, on one evaluation |
| Model save to notation (`%save model.sysml`, `sysml -convert sysml`) | ✅ Complete — writes the source through the formatter, so comments and spacing survive |
| SysML ↔ RDF Turtle conversion (`%save model.ttl`, `sysml -convert ttl`) | 🧪 **Experimental** — packages, definitions, usages, ports, connections, values, documentation, and the nodes an action or state body states (every one of the 346 models under `examples/` converts and round-trips; what is not mapped is refused with the construct named), but the vocabulary may change without a compatibility path. Every run says so; see [the RDF mapping's status](docs/reference/rdf-mapping.md#status-experimental) and [worked example](examples/rdf-interop-demo.sysml) |
| SysML v1 → v2 migration (`sysml Model.xmi -migrate sysml`, `.uml` and `.mdzip` too; migrated, not converted — `-convert` refuses a v1 model) | 🧪 **Experimental** — OMG UML 2.5 XMI with the SysML 1.x profile is read and written as v2 notation or RDF: packages, blocks, value types, properties, ports and connectors, requirements with satisfy/verify/derive, constraint blocks, instances and allocations, with a per-element migration report (mapped, approximated, unmapped, skipped). Behaviors, operations and units are not migrated yet, and the mapping may change without a compatibility path. Every run says so; see [the migration's status](docs/reference/sysml-v1-migration.md#status-experimental) |
| View rendering (`%render <view>`, `sysml -render`) | ✅ Complete for the kinds produced — containment tree, interconnection diagram, state machine, action flow, case diagram, mixed diagram, sequence diagram and table, as indented text or in the kind's machine-readable form (Mermaid, Markdown, Graphviz DOT with `-render-form dot`, PlantUML in the Pilot visualizer's B&W style with `-render-form plantuml`, [D2](https://d2lang.com) with `-render-form d2`). State and action renderings read the graph the runtime executes; the notation itself is tool-defined ([SysML v2 §10.2](https://runtime.opensysml.org/project/spec-compliance/)) |
| Constraint solving (`%check`, `%explain`, `%solve`, `%configure`, `%optimize`) | 🧩 OpenSysML extension, supported subset — an external SMT-LIB 2 solver decides whether conditions *can* be satisfied, explains an `unsat` with a minimal unsat core, synthesises satisfying values, enumerates the variant selections a model permits and optimizes an `analysis def`'s objectives (optimization needs z3, which implements it). The solver is optional and discovered on `PATH` or through `OPENSYSML_SMT`; a build with none reports that rather than a verdict, and a condition outside [the translated subset](docs/project/spec-compliance/16-constraint-solving.md) is refused by name. Verdicts about a model remain the evaluator's — see [installing a solver](docs/guide/01-install.md#installing-a-solver-optional) |
| Source-preserving model edits (`ApplyEdits`, `model.edit()`) | ✅ Complete for four operations — set a feature's value, rename a declaration, add a member, and delete a declaration — rewriting the bytes of the model's own source so every untouched byte is identical. A rename rewrites the references to the renamed element too, and a non-cascade deletion of a referenced element is refused rather than approximated |
| Standard library bundling | ✅ Complete |
| LSP server implementation | ✅ Diagnostics, hover, go-to-definition, references, symbols, completion, signature help, formatting, rename, semantic tokens (full + range), code actions (quick fixes), code lens (reference counts, Run/Evaluate), inlay hints (inferred types and values), folding ranges — semantic token deltas not implemented |
| gRPC service layer | ✅ Complete (parse, symbols, diagnostics, runtime, verification, conversion, edit and Query RPCs), served as gRPC, gRPC-Web and the Connect protocol on one port |
| Public Go API (`client/opensysml`) | ✅ Every service RPC, in process or over Connect ([client/opensysml/README.md](client/opensysml/README.md)) |
| Python client library | ✅ Complete for the RPCs that exist (connection lifecycle, parse/symbols/eval/instantiate/execute, constraint/requirement/satisfaction/calc verification, conversion, edits, Query, IPython hooks, DataFrame) |
| Apache Airflow provider | ✅ Model and requirement assets, analysis and verification operators, deferrable requirement sensors, DAGs generated from an `action def` with `satisfy` gates — over the Python client, in its own repository ([Airflow provider](docs/reference/airflow-provider.md)) |
| Rust client library | ✅ Blocking Connect client with no async runtime by default; `InstancePaths` and `GetInstance` require `Connection::call` ([client/rust/README.md](client/rust/README.md)) |
| Java client library | ✅ Typed immutable results over Connect via the JDK HTTP client; `sigstore-java` brings in gRPC libraries and shaded Netty at runtime; no public API for `GetInstance` ([client/java/README.md](client/java/README.md)) |
| Node/TypeScript client library | ✅ Connect in Node and the browser, with protobuf bodies and no native addon; `GetInstance` requires `connection.rpc`, and the separate WebAssembly adapter supports a subset ([client/node/README.md](client/node/README.md)) |
| .NET client library | ✅ Typed asynchronous methods over gRPC (protobuf) or Connect (protobuf or JSON), wrapping every service RPC. Install on .NET 10 from NuGet or use a checkout `ProjectReference` ([client/dotnet/README.md](client/dotnet/README.md)) |
| Julia client package | ✅ Thin Connect-JSON client over HTTP.jl + JSON.jl, without generated protobuf stubs: parse, diagnostics, symbols, evaluation, instantiation, action and state execution, OSLC query, and `call` reaching every RPC; the conformance runner drives every scenario ([client/julia/OpenSysML/README.md](client/julia/OpenSysML/README.md)) |
| MATLAB/Octave client package | ✅ Thin Connect-JSON client for MATLAB R2019b+ and GNU Octave 7+ — `matlab.net.http` under MATLAB, a `curl` subprocess under Octave. Without Java, connect to an existing service instead of spawning a private child ([client/matlab/README.md](client/matlab/README.md)) |

<!-- doc-counts:begin refereed-figures -->
**Measured against the pinned reference** (`PILOT_TAG=2026-10`, artifact `0.64.0`). Every number below is generated by `make docs-counts` from the committed baselines and gated; none of them is typed in by hand.

- **Corpus agreement:** 557 of 957 files agree diagnostic-by-diagnostic; 148 diagnostics are ours alone and 2474 the reference's alone, and the first number must be read by root: the aggregate includes candidate conformance differences, intentional execution-scope warnings on reference corpora and diagnostics from our own examples ([differential](docs/project/pilot-differential.md), `go run -C tools ./cmd/pilot-diff`).
- **Declared-diagnostic silence:** of the 514 declared `errors` rows in the reference's own Xpect suites, we report nothing for 0. 247 we report word-for-word; 248 wording-only and 7 location-only differences are agreement in substance and are not counted as gaps; 0 more we report as a warning and 2 elsewhere in the file ([Xpect oracle](docs/project/pilot-xpect.md), `go run -C tools ./cmd/pilot-xpect`).
- **Scope agreement:** 230 of 230 declared scope assertions match exactly (same source).
- **Permissiveness gaps:** of 366 invalid models we wrote ourselves, the reference rejects 2 that we accept by default, and 348 both reject; 2 further cases agree only when we are asked strictly. We authored every one of these cases ourselves, so the denominator measures the reach of our own corpus and not our conformance; agreement reached only under an opt-in strict mode is weaker evidence than agreement by default ([rejection oracle](docs/project/pilot-rejection.md), `go run -C tools ./cmd/pilot-reject`).
- **Declared errata:** the registry declares 13 defect(s) in the published reference material — 6 with a specification-derived correction, 7 documented without one, since no intended reading can be inferred ([OMG issues](docs/project/omg-issues.md), `tools/oracle/errata`). Every figure above is as published and stays the conformance statement; running the same oracles over the corrected text instead reports 558 of 957 files agreeing, 147 diagnostics ours alone and 2474 the reference's alone, 0 declared rows we are silent on, and 0 of 366 authored cases the reference alone rejects. The corrected figures are diagnostic only: an erratum never reclassifies a divergence category, and the published corpus is never edited.
- **Self-assessed surface:** the action, state-machine and classifier-behavior rows have no external referee at all — the four refereed figures above cannot see them, because the pinned artifact evaluates expressions but executes neither actions nor state machines. [Spec compliance](https://runtime.opensysml.org/project/spec-compliance/) counts them.

What these numbers cannot show: the OMG corpora are demonstrations rather than an official conformance suite; the differential is one-directional, comparing the diagnostics the two implementations report on the same files; the Xpect suites are the pilot authors' test intent rather than a certification oracle; and none of these is a percentage of the specification — no global compliance figure is claimed anywhere.

**Row bookkeeping:** the ✅/⚠️/❌/⛔ status of each tracked rule stays in [spec compliance](https://runtime.opensysml.org/project/spec-compliance/) as a census of our own row list, counted when the documentation site is built rather than committed. It moves when rows are rewritten and does not move when an oracle does, so it is not the progress measure.
<!-- doc-counts:end refereed-figures -->

**Current commit:** All tests pass (`go test -race ./...`), builds clean (`go build ./...`).
**Test coverage:** top-level `Test` functions (counted from the `_test.go` files, as `go test ./...` runs them) covering parsers, semantics, runtime (actions, states, instances, operators, validation), behind golden ASTs, negatives, execution conformance cases, golden traces, runtime robustness cases and gRPC conformance and robustness cases. The figures are counted from the tree when the documentation site is built into the test inventory of [spec compliance](https://runtime.opensysml.org/project/spec-compliance/), never committed, so a branch adding a test does not rewrite this page. A test skips only for want of something the run did not provide, and says what: the held-image round trip declines a conformance case that creates no instance, a few gate on a PDF or Mermaid toolchain, a pinned pilot artifact, the PSSM suite, a locale, a case-insensitive filesystem or a live Flexo stack, and the OMG corpus gates skip until the corpora are downloaded unless asked to fail.
**Parser coverage:** 116/116 bundled library files parse cleanly — the 94 official SysML v2 standard library files and the 22 non-normative OpenSysML extensions: `OpenSysML Libraries/AnalysisRecords.sysml`, `DiagramLayout.sysml`, `DocumentQueries.sysml`, `HDBK1009.sysml`, `IdentityMetadata.sysml`, `MOSA.sysml`, `MigrationMetadata.sysml`, `NASASTD7009.sysml`, `NPR7120.sysml`, `NPR7123.sysml`, `NPR7150.sysml`, `OOSEM.sysml`, `OpenSysMLMathFunctions.kerml`, `OpenSysMLRenderings.sysml`, `QVTSView.sysml`, `RandomFunctions.kerml`, `Simulation.sysml`, `StateActivity.kerml`, `StateMachines.sysml`, `StateSpaceIntegration.sysml`, `Stochastic.sysml` and `SysMLValidation.sysml`. Conformance verified by [stdlib_conformance_test.go](internal/workspace/libs/stdlib_conformance_test.go). Grammar reference: [OMG Xtext grammar](https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/tree/master/org.omg.kerml.xtext/src/org/omg/kerml/xtext).
**Behavioral execution:** Calc/constraint/requirement/satisfy functional. Action/state executors handle nested invocation, control flow keywords, loop and conditional statements and the send statement (<!-- doc-counts:begin conformance-passing -->every conformance case passing<!-- doc-counts:end conformance-passing -->). Coverage is self-assessed against the specification text and the normative library: the pinned OMG pilot implementation evaluates expressions but does not execute actions or state machines headlessly, so no external implementation currently adjudicates these rows. See [spec compliance](https://runtime.opensysml.org/project/spec-compliance/).
**Reference differential:** 957 files compared diagnostic-by-diagnostic against the pinned OMG pilot implementation (`2026-10`), 557 in full agreement; every divergence is enumerated and adjudicated in [the differential](docs/project/pilot-differential.md), reproducible with `go run -C tools ./cmd/pilot-diff`.
**Rejection oracle:** the reverse direction — do we reject what the reference rejects? 366 hand-written invalid models validated by both implementations, 350 rejected by both, 0 the pinned pilot rejects and we accept; the remainder only we reject — the control-node succession rules the pinned pilot leaves unimplemented and a non-Boolean succession guard it accepts once the standard library types it — and every permissiveness gap is enumerated with a reproducer and likely root cause in [the rejection oracle](docs/project/pilot-rejection.md), reproducible with `go run -C tools ./cmd/pilot-reject`. We wrote every case, so the count measures our coverage of the rejection surface, not our conformance — a sample, not a proof.
**Training examples:** 100/100 files report no semantic errors, gated by `tests/corpus/testdata/training_examples_expected.txt`; the gate does not count execution-scope warnings. Download with `./scripts/download-training-examples.sh` (from the [OMG training directory](https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/tree/master/sysml/src/training)). See [training examples](docs/project/training-examples.md) for analysis.
**Semantic layer:** a complete implementation of runtime operators, feature chains and validation rules. See [examples/semantic-layer/](examples/semantic-layer/) for a full demonstration.

## Architecture

```
┌─────────────────────────────────────────────────────────┐
│  Frontends: LSP Server │ Interactive REPL               │
├─────────────────────────────────────────────────────────┤
│  Workspace: Multi-file documents, incremental reindex   │
├─────────────────────────────────────────────────────────┤
│  Semantic Engine: Types, resolution, validation         │
├─────────────────────────────────────────────────────────┤
│  Execution Runtime: Expressions, instances, behaviors   │
├─────────────────────────────────────────────────────────┤
│  Parser/Lexer: Hand-written recursive descent           │
├─────────────────────────────────────────────────────────┤
│  AST: Syntax-only, immutable (semantics in side tables) │
└─────────────────────────────────────────────────────────┘
```

**Key design principles:**
- **Incremental and lazy:** parse immediately and resolve semantics on demand, following the precedent set by gopls and rust-analyzer
- **Immutable AST:** all semantic state resides in side tables keyed by node or symbol
- **Pluggable validation:** tiered passes (syntax → names → types → constraints)
- **Separated concerns:** the static analysis pipeline feeds the execution runtime

## Module structure

```
github.com/Open-MBEE/OpenSysML
├── cmd/
│   ├── sysml/              # Interactive REPL and CLI binary
│   ├── sysml-lsp/          # LSP server binary
│   ├── sysml-grpc/         # Service binary the clients talk to (gRPC, gRPC-Web, Connect)
│   ├── sysml-jupyter-kernel/ # Jupyter kernel binary
│   ├── sysml-mcp/          # Model Context Protocol server binary for coding agents
│   ├── sysml-wasm/         # Combined WebAssembly module
│   └── sysml-engine/, sysml-core/, sysml-syntax/   # Smaller WebAssembly builds
├── internal/               # One directory per layer; a package imports only the layers below it
│   ├── syntax/             # source, diag, lexer, parser, ast, pack, format, semtok
│   ├── semantic/           # symbols, resolve, suggest, semantics, identity, highlight, query
│   ├── ir/                 # lower, queryplan, docplan, view, imagefile
│   ├── check/              # passes, edit
│   ├── exec/               # runtime, solve, smt, analysis, engines, objref, fmi, hostcap, ingest, runtrace, simresults
│   ├── translate/          # rdf, export, xmi, mtip, migrate, deferred, convert, codegen, interop, fmi, filename
│   ├── doc/                # queryexec, docir, docrender, docpdf
│   ├── workspace/          # model, modeldoc, modelrt, notebook, libs, project, envvar
│   └── frontend/           # core, engine, combined, protoconv, grpc, jsonrpc, lsp, repl, jupyter, stdiorpc, symbolfacts, syntax, buildinfo, usage
├── client/opensysml/       # The public Go API (in-process and remote)
├── client/java/           # Java client (org.openmbee:opensysml)
├── client/node/           # Node/TypeScript client (@openmbee/opensysml)
├── client/python/         # Python client bindings (opensysml)
├── client/rust/           # Rust client (opensysml) and its conformance runner
├── client/dotnet/         # .NET client (OpenMBEE.OpenSysML) and its conformance runner
├── client/julia/          # Julia client package (OpenSysML) and its conformance runner
├── client/matlab/         # MATLAB/GNU Octave client (+opensysml) and its conformance runner
├── docs/                   # Design specs, architecture docs
└── tests/                  # Black-box suites, benchmarks, shared fixtures (tests/parser, tests/testdata, …)
```

## Technology

- **Language:** Go 1.26 or later (goroutines for concurrency, a single static binary, and an established record in language servers)
- **Parser:** hand-written recursive descent (no framework overhead, full error recovery, sub-millisecond parses)
- **Grammar source:** OMG pilot Xtext grammars (`SysML.xtext` and `KerMLExpressions`)
- **Spec compliance:** [OMG SysML v2.1 Beta 1 / KerML 1.1](https://www.omg.org/spec/SysML/2.0) (2026-10 release)
- **Standard library:** 94 files from [SysML v2 Pilot Implementation 2026-10](https://github.com/Systems-Modeling/SysML-v2-Pilot-Implementation/releases/tag/2026-10), byte-identical, plus the twenty-two non-normative `OpenSysML Libraries/` extensions (`OpenSysMLMathFunctions`, `DocumentQueries`, `IdentityMetadata`, `DiagramLayout`, [`OOSEM`](docs/project/oosem-library.md), [`MOSA`](docs/project/mosa-library.md), `StateSpaceIntegration`, `Stochastic`, `RandomFunctions`, `Simulation`, `MigrationMetadata`, `AnalysisRecords`, `OpenSysMLRenderings`, [`StateMachines`](docs/project/statemachines-library.md), [`SysMLValidation`](docs/project/validation-constraints.md), `StateActivity`, [`NPR7123`](docs/project/npr7123-library.md), [`NASASTD7009`](docs/project/nasastd7009-library.md), [`NPR7150`](docs/project/npr7150-library.md), [`HDBK1009`](docs/project/hdbk1009-library.md), `NPR7120` and `QVTSView`). The extensions are maintained upstream at [Open-MBEE/OpenSysML-Extensions-Library](https://github.com/Open-MBEE/OpenSysML-Extensions-Library) — for any SysML v2 tool — and bundled here from its Go module at the version `go.mod` requires ([requirement, sync and contract](docs/project/extension-libraries.md))
- **CI/CD:** GitHub Actions checks pull requests; CircleCI builds and tests `main` and `develop` and publishes releases from tags

## Releases

Pre-built binaries for Linux, macOS, and Windows are available on the [Releases page](https://github.com/Open-MBEE/OpenSysML/releases).

**Supported platforms:**
- Linux (x64, ARM64)
- macOS (Intel, Apple Silicon)
- Windows (x64)

**Release process:**
- Every commit: build and test
- Tagged releases (`v*`): the suite runs again on the tagged commit, then multi-platform
  binaries are published to GitHub Releases. Maintainer procedure:
  [docs/project/releasing.md](docs/project/releasing.md); what changed per release:
  [CHANGELOG.md](CHANGELOG.md)
- The Python client is released by the same `v*` tag, which uploads `opensysml` to PyPI at
  the core's version — `v0.9.0` publishes `opensysml` 0.9.0 — so pinning one version
  (`pip install opensysml==0.9.0`, `OPENSYSML_GRPC_VERSION=v0.9.0`) gets the package and
  the `sysml-grpc` binary that were tested together
- The Java client is released by the same `v*` tag, whose `release` workflow signs and
  uploads `org.openmbee:opensysml` to [Maven Central](https://central.sonatype.com/artifact/org.openmbee/opensysml) at the core's version
- The Node client is released by the same `v*` tag, which publishes
  `@openmbee/opensysml` and the five per-platform packages that carry the service binary
  at the core's version
- The Rust client is released by the same `v*` tag, which publishes
  `opensysml` to crates.io at the core's version
- The .NET client is published to [NuGet](https://www.nuget.org/packages/OpenMBEE.OpenSysML) at the core's version
- `client/opensysml`, the public Go API, requires no release of its own. It is part of this
  module, so a Go program can install the latest release with `go get github.com/Open-MBEE/OpenSysML@latest`

**Release artifacts:** per-binary archives (`sysml-<os>-<arch>.tar.gz`,
`sysml-lsp-<os>-<arch>.tar.gz`), `opensysml-<os>-<arch>.tar.gz` bundles containing both
binaries, `sysml-mcp-<os>-<arch>.tar.gz` (`.zip` on Windows) with the MCP server, its manual
page and the LICENSE, an SPDX software bill of materials `<asset>.spdx.json` beside each of
them, and `SHA256SUMS.txt` covering all of it, signed with cosign (see
[docs/project/releasing.md](docs/project/releasing.md#the-software-bills-of-materials)). Windows also gets an installer,
`opensysml-<x.y.z>-windows-amd64.msi` (`sysml`, `sysml-lsp`, `sysml-grpc`, `sysml-mcp`, optional bundled Z3
solver; see [packaging/msi](packaging/msi/README.md)), built by the GitHub Actions release
workflow after CircleCI publishes the release, with its digest and that of its input-derived
SBOM in `SHA256SUMS-windows-msi.txt`.
macOS binaries are not Developer ID signed or notarized; see
[docs/project/macos-distribution.md](docs/project/macos-distribution.md). Windows binaries and
the MSI are Authenticode signed through [SignPath Foundation](https://signpath.org) once the
project's application is approved; the signed files are published as separate `*-signed*`
assets beside the unsigned ones that `SHA256SUMS.txt` covers. See the
[Code signing policy](#code-signing-policy).

## Code signing policy

Free code signing provided by [SignPath.io](https://about.signpath.io), certificate by
[SignPath Foundation](https://signpath.org).

The Windows binaries (`sysml.exe`, `sysml-lsp.exe`, `sysml-grpc.exe`, `sysml-mcp.exe`) of a tagged release are
built by the GitHub Actions workflow
[`.github/workflows/release-windows.yml`](.github/workflows/release-windows.yml) from the
tagged commit of this repository and submitted to SignPath for signing from that workflow, so
every signed file traces back to a public commit and a public build log. The signed files are
published on the GitHub release as `sysml-windows-amd64-signed.zip`,
`sysml-lsp-windows-amd64-signed.zip`, `sysml-grpc-windows-amd64-signed.exe`,
`sysml-mcp-windows-amd64-signed.zip`, `opensysml-windows-amd64-signed.zip` and the installer `opensysml-<x.y.z>-windows-amd64-signed.msi`
(built from the signed executables and itself signed), with their digests in
`SHA256SUMS-windows-signed.txt`. Every signed executable carries `ProductName` `OpenSysML` and
the release tag as `ProductVersion`/`FileVersion`. The Z3 solver the MSI optionally bundles is
upstream open-source software and is never signed with the Foundation certificate; the
installer carries it unsigned, as the SignPath Foundation terms allow. Signing is not in effect
until the project's SignPath application is approved; releases made before that carry only
unsigned Windows assets (including the unsigned MSI).

**Team roles**

- **Authors** may commit to this repository without additional review:
  [`@Open-MBEE/opensysml-authors`](https://github.com/orgs/Open-MBEE/teams/opensysml-authors).
- **Reviewers** review all pull requests from non-committers before they are merged:
  [`@Open-MBEE/opensysml-reviewers`](https://github.com/orgs/Open-MBEE/teams/opensysml-reviewers).
- **Approvers** approve each signing request in SignPath before a certificate is applied; a
  release ships no signed Windows binaries without that manual approval:
  [`@Open-MBEE/opensysml-approvers`](https://github.com/orgs/Open-MBEE/teams/opensysml-approvers)
  and the [owners of the Open-MBEE organization](https://github.com/orgs/Open-MBEE/people?query=role%3Aowner).

All Authors, Reviewers and Approvers must have multi-factor authentication enabled on their
GitHub accounts and on their SignPath accounts.

**Privacy policy**

This program will not transfer any information to other networked systems unless specifically
requested by the user or the person installing or operating it.

In particular, none of `sysml`, `sysml-lsp` and `sysml-grpc` checks for updates, collects
telemetry or downloads anything on its own. The only network activity any of them performs is
what the operator asks for by name: `sysml-lsp` speaks only over its standard input and output,
`sysml-grpc` serves the address it is started with and answers only the clients that connect to
it, `sysml -sync-diff` / `sysml -sync-apply` contact a SysML v2 API / Flexo MMS repository
only when the operator names that endpoint's `http://` or `https://` URL on the command line,
and `sysml -convert` reads or pushes a Flexo MMS project branch only when the operator names
its branch URL (`http(s)://…/projects/{p}/branches/{b}` or `flexo://{p}/{b}`) there.
The OMG pilot corpora and reference tools used by the test suite are fetched by developer
scripts under `scripts/`, which are not part of the shipped binaries.

## Security

Report a vulnerability privately through
[GitHub's report form](https://github.com/Open-MBEE/OpenSysML/security/advisories/new); the
response deadlines, the disclosure process, the supported versions and the scope are in
[SECURITY.md](SECURITY.md), which the documentation site publishes as its
[Security page](https://runtime.opensysml.org/guide/security/) together with how to verify a
downloaded release (checksum manifest, cosign signature, provenance, packages and the container
image) and how to harden a served instance. The site also serves
[`/.well-known/security.txt`](https://runtime.opensysml.org/.well-known/security.txt) (RFC 9116).

## Building

```bash
# Build all binaries
go build ./...

# Run tests
go test ./...

# Build LSP server
go build -o bin/sysml-lsp ./cmd/sysml-lsp

# Build REPL
go build -o bin/sysml ./cmd/sysml

# Build gRPC service
go build -o bin/sysml-grpc ./cmd/sysml-grpc
```

## Test and conformance reports

Both cross-implementation harnesses write their results in machine-readable form as well as prose,
so a CI system can render them without parsing text:

```bash
make conformance      # bin/conformance-report.json + bin/conformance-report.xml
go run -C tools ./cmd/conformance -report - -junit bin/conformance-report.xml
go run -C tools ./cmd/pilot-diff   # build/pilot-diff/pilot-diff.{txt,json,xml,sarif}
```

- **JSON** stays the source of truth for both: aggregate totals, and per scenario or per file every
  outcome, status, duration and mismatch. The other renderings are derived from the same run.
- **JUnit XML** — `bin/conformance-report.xml` holds one suite per configuration and protocol and
  one case per scenario, so CI shows per-scenario results in its own test report;
  `build/pilot-diff/pilot-diff.xml` holds one suite per corpus root and one case per file that drew
  a diagnostic. CI stores the conformance XML as test results on every run, pass or fail.
- **SARIF 2.1.0** — `build/pilot-diff/pilot-diff.sarif` carries one result per disagreeing
  diagnostic group, located on the compared model file, for a code-scanning viewer.

The suites themselves are described in [conformance/README.md](conformance/README.md) and
[the pilot differential](docs/project/pilot-differential.md); nothing in the differential gates CI.

## Clients

Eight surfaces reach the same engine: the Go API, used in the calling process, and seven clients of
the `sysml-grpc` service. [Client libraries](docs/reference/clients.md) states what each covers and
how to choose; [guide chapter 9](docs/guide/09-clients.md) works through each one.

| Surface | Reaches the engine by | Published | API reference |
|---|---|---|---|
| Go, `client/opensysml` | in process, or Connect to a service | with the core (`v*` tags) | [Go packages](docs/reference/api.md) |
| Python, `opensysml` | gRPC, to a private child service or a named one | PyPI, on the core `v*` tags, at the core's version | [Python API](docs/reference/python-api.md) |
| Node/TypeScript, `@openmbee/opensysml` | Connect, from Node or a browser page | npm, with per-platform binary packages | [Node API](docs/reference/node-api.md) |
| Java, `org.openmbee:opensysml` | Connect, over the JDK's own HTTP client | Maven Central, at the core's version | [Java API](docs/reference/java-api.md) |
| Rust, `opensysml` | Connect, blocking, no async runtime | crates.io, on core `v*` tags | [Rust API](docs/reference/rust-api.md) |
| .NET, `OpenMBEE.OpenSysML` | gRPC by default, or Connect with protobuf or JSON | NuGet, at the core's version | [.NET API](docs/reference/dotnet-api.md) |
| Julia, `OpenSysML` | Connect-JSON, over `HTTP.jl` | not in General; develop from a checkout | [Julia API](docs/reference/julia-api.md) |
| MATLAB/Octave, `+opensysml` | Connect-JSON, over `matlab.net.http` or, under GNU Octave, a `curl` subprocess | source files; add to the MATLAB path | [MATLAB API](docs/reference/matlab-api.md) |

Go, Python, .NET and MATLAB/Octave wrap every service RPC. Rust, Node/TypeScript and Julia
use raw calls for RPCs without wrappers. Java has neither a public wrapper for `GetInstance`
nor a public raw call. The separate Node WebAssembly adapter serves a subset without a service.
See [RPC coverage by client](docs/reference/client-parity.md#rpc-coverage) for the exact gaps
and [client libraries](docs/reference/clients.md) for transport and feature differences.

### Python

**opensysml** is a Python client library providing programmatic access to OpenSysML's parsing and runtime capabilities over gRPC.

**Installation:**
```bash
pip install opensysml          # from PyPI

# Or from a checkout, in development mode
pip install -e client/python/
```

**Quick example:** Use the [sample `vehicle.sysml` model](docs/guide/09-clients.md#the-same-task-eight-ways).
```python
import opensysml

# Load and parse a SysML model
model = opensysml.load("vehicle.sysml")

# Evaluate expressions
result = model.eval("2 + 2")
print(result)  # 4

# Instantiate parts
instance = model.instantiate("Demo::sedan")
print(instance["mass"])  # 1800.0
```

**Features:**
- Jupyter notebook integration with rich HTML displays
- pandas DataFrame integration for model analysis
- automatic service lifecycle management
- full runtime API access (evaluation, instantiation, action and state execution)

See the [Python client guide](https://runtime.opensysml.org/clients/python/) for
installation and usage, the [Python API reference](https://runtime.opensysml.org/reference/python-api/),
and [client development instructions](client/python/DEVELOPING.md).

### Node/TypeScript

**@openmbee/opensysml** provides the same access over the Connect protocol, for Node and the
browser. It includes no native addon: installation is a standard registry fetch, and per-platform
optional packages supply standalone service binaries for supported platforms.

```ts
import { loads } from "@openmbee/opensysml";

await using model = await loads("part def Wheel { attribute radius : ScalarValues::Real = 0.3; }");
const radius = await model.eval("0.3 * 2");
```

The Connect transport covers every service RPC and negotiates against the capabilities the service
advertises. The client is published on npm with per-platform packages that carry
the service binary. See the
[Node API](docs/reference/node-api.md) and [client/node/README.md](client/node/README.md) for the
two lifecycle modes (a private child of the calling process, or an externally hosted service), the
capabilities and limitations of the browser entry point and the WebAssembly adapter.

### Go, Java, Rust and .NET

```go
client, err := opensysml.New()   // in process; opensysml.Dial(addr) for a running service
defer client.Close()
model, err := client.ParseFile(ctx, "vehicle.sysml")
mass, err := client.Evaluate(ctx, model, "mass", opensysml.WithSubject("Demo::sedan"))
```

The Go API is documented type by type in [Go packages](docs/reference/api.md) and
[client/opensysml/README.md](client/opensysml/README.md). The Java client is a `try`-with-resources
`Connection` over the JDK's HTTP client ([Java API](docs/reference/java-api.md),
[client/java/README.md](client/java/README.md)); the Rust client is published to crates.io at the core's version
(`cargo add opensysml`) and is blocking, with no async runtime in its default dependency tree
([Rust API](docs/reference/rust-api.md), [client/rust/README.md](client/rust/README.md)). The Java
artifact is on Maven Central at the core's version (`org.openmbee:opensysml`). The .NET client is an
asynchronous `Connection` installed from NuGet or referenced from a checkout by `ProjectReference`
([.NET API](docs/reference/dotnet-api.md), [client/dotnet/README.md](client/dotnet/README.md)).

## Documentation

- **[The guide](docs/guide/)** — install, first model, CLI, REPL, checks, behavior, saving, editors, and [driving it from your own program](docs/guide/09-clients.md)
- **[Client libraries](docs/reference/clients.md)** — the Go, Python, Node, Java, Rust, .NET, Julia and MATLAB surfaces, and how to choose between them
- **[Reference](docs/reference/)** — CLI flags, REPL commands, environment, each client's API, service transports, RDF mapping
- **[Internals](docs/internals/architecture.md)** — the pipeline, the tiers, testing and performance
- **[Project status](docs/project/README.md)** — spec compliance, roadmap and releasing
- **[Examples](examples/)** — runtime demonstrations and behavioral model examples
- **[Agent skills](packaging/agent-skills/)** — skills an LLM coding agent can load to write, check and run models with OpenSysML

A complete index is available in [docs/README.md](docs/README.md).

## License

Apache 2.0

## Acknowledgements

The constraint-solving capability set — satisfiability checking, conflict explanation
through unsat cores, value synthesis and objective optimization through an SMT solver —
follows the design of the `ConstraintSolverService` in OpenMBEE's
[HMF (Hivecore Model Framework)](https://github.com/hivecore-dev/hmf) (Apache 2.0). The
implementation in `internal/exec/solve` is independent: it translates conditions to
SMT-LIB 2 for an external `z3`/`cvc5` process rather than binding to Z3 in-process.

## Contributing

The project is under active development. See [CONTRIBUTING.md](CONTRIBUTING.md) for build, test and contribution guidelines.

## Contact

Ask questions or share ideas in [GitHub Discussions](https://github.com/Open-MBEE/OpenSysML/discussions).

### Migration report acceptance

The repository includes a Python 3 report checker that applies a team's acceptance rule to a migration report without changing migration output. Given `--model`, it refuses a report that was not written for that model; `--reject-layout-loss` and `--validate-with` add checks of the layout summary and of the model itself. An image file reached through a symbolic link is refused, and a `--validate-with` tool still running after `--validate-timeout` seconds (600 by default) is stopped, both with exit 2. On Windows, `--model` and `--source` refuse `\\?\` and `\\.\` paths and device names such as `CON` and `NUL` with exit 2; give an ordinary drive, relative or plain UNC path. See the [design note](docs/project/migration-acceptance-design.md) for usage, the supported contract and its limits. Run its focused tests with `python3 scripts/migration-acceptance-test.py`. After `make build-sysml`, run real-model tests with `python3 scripts/migration-acceptance-integration-test.py --sysml bin/sysml`. Invoke the checker only after migration exits successfully; a migration that does not exit 0 can still leave a file at the report path, an earlier report or a new one, that the checker would accept without `--model`. The checker is a repository script, separate from the shipped CLI and clients.
