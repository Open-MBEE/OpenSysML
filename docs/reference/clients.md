# Client libraries

OpenSysML can be reached from a program in eight ways: the Go API, which runs in the calling
process, and seven clients of the `sysml-grpc` service. The Node client can also run the combined
`sysml-wasm` module directly. This page describes how to choose between them, what each covers
and what each intentionally leaves out. Each client has an API reference of its own, and the
[client guides](../clients.md) walk through a task with each one.

| Surface | Reaches the engine by | Published | Full reference |
|---|---|---|---|
| **Go**, `client/opensysml` | in process; or Connect, to a service someone else runs | with the core (`v*` tags) | [Go packages](api.md) |
| **Python**, `opensysml` | gRPC, to a private child service or a named service | PyPI, on the core `v*` tags, at the core's version | [Python API](python-api.md) |
| **Node/TypeScript**, `@openmbee/opensysml` | Connect to a service, or directly to the combined `sysml-wasm` module | npm, on core `v*` tags, with per-platform binary packages | [Node API](node-api.md) |
| **Java**, `org.openmbee:opensysml` | Connect, over the JDK's own HTTP client | Maven Central, at the core's version | [Java API](java-api.md) |
| **Rust**, `opensysml` | Connect, blocking, no async runtime | crates.io, on core `v*` tags, at the core version | [Rust API](rust-api.md) |
| **.NET**, `OpenMBEE.OpenSysML` | gRPC by default, or Connect with protobuf or JSON bodies, asynchronous | NuGet, at the core's version; a checkout `ProjectReference` is also supported | [.NET API](dotnet-api.md) |
| **Julia**, `OpenSysML` | Connect-JSON, over `HTTP.jl` | not in General; develop from a checkout | [Julia API](julia-api.md) |
| **MATLAB**, `+opensysml` | Connect-JSON, over `matlab.net.http` or, under GNU Octave, a `curl` subprocess | source files; add to the MATLAB path | [MATLAB API](matlab-api.md) |

The protocols and what the service serves on a single port are described in
[service transports](service-transports.md); the release process for each client is described in
[releasing](../project/releasing.md).

## Choosing a client

- **In a Go program: `client/opensysml`.** It links the parser, the semantic engine and the runtime
  directly, so there is no port, no child process and no serialization round trip. A Go program
  that starts a service to talk to itself is paying for a child process whose only job is to run
  code the program already links.
- **In a notebook: Python.** `opensysml` adds generated typed classes, Jupyter display hooks and
  DataFrame integration to the full RPC surface. To write SysML itself in the cells, install the
  [Jupyter kernel](jupyter-kernel.md) (`pip install jupyter-opensysml-kernel`) instead: it runs the
  REPL's session in the notebook, and is not a client of the service.
- **In a browser or a Node service: `@openmbee/opensysml`.** No native addon, and the browser entry
  point needs only `fetch` against a service that allows the page's origin. Node and browser
  callers can also use the combined `sysml-wasm` module without a service.
- **In a JVM host application the caller does not control (an Eclipse-based tool, a Cameo plugin,
  a web application): Java.** Connect calls use the JDK's `java.net.http.HttpClient`.
  Release verification uses `sigstore-java`, which brings in gRPC libraries and shaded Netty at runtime.
- **In a Rust program: `opensysml`.** Blocking, with no asynchronous runtime in its default
  dependency tree, and safe to call from inside one.
- **In a .NET 10 application: `OpenMBEE.OpenSysML`.** Asynchronous and typed, with
  gRPC through `Grpc.Net.Client` by default, or the Connect protocol over .NET's own HTTP stack
  when a proxy does not carry HTTP/2. It is installed from NuGet, and makes no Native AOT, trimming
  or browser claim.
- **In a Julia session or script: `OpenSysML`.** A thin JSON-over-HTTP client that uses
  `HTTP.jl` and `JSON.jl` alongside the `Base64` and `SHA` standard libraries. It parses,
  evaluates, instantiates, executes and queries, with `call` for anything not wrapped.
- **In MATLAB or GNU Octave: `+opensysml`.** The same thin client for the environments a
  modeler already runs; Octave 7+ is the tested path.
- **In an Apache Airflow DAG: the [Airflow provider](airflow-provider.md).** Not a client of its
  own but the Python one at work in a scheduler: model assets, analysis and verification
  operators, requirement sensors and gates, and a DAG generated from an `action def`.

## What the newer surfaces cover

The per-option and per-feature comparison, each cell linked to its proving test, is
[Client feature parity](client-parity.md). It also checks every capability the service
announces against every client, .NET included, and `TestClientCapabilityChecklist` holds that
table to each client's capabilities module.

Go and Python wrap every service RPC. The [RPC coverage table](client-parity.md#rpc-coverage)
lists the gaps and raw calls for the other clients. Node's `connectWasm()` adapter exposes
only the combined module's supported subset without a service.

The Java client wraps every service RPC except `GetInstance`, with typed immutable results:

- the v1 calls — parsing, diagnostics, symbol lookup, evaluation and instantiation — plus
  `parseSources` for a model of several documents, `convert`/`convertFile`/`Model.convert`
  for conversion between notations and `migrate`/`migrateFile` for migrating a SysML v1 model
  with its element-by-element report;
- verification (`VerifyConstraint`, `VerifyRequirement`, `VerifySatisfaction`, `ValidateInstance`),
  keeping a false verdict as an answer rather than a failure;
- `EvaluateCalc` and `RunAnalysis`, with `ListEngines` and the `engine` selection they take, and
  the partial result a failed analysis leaves behind;
- behaviour execution (`ExecuteAction`, `ExecuteState`), single runs and exploration of every
  schedule, and `RunSweep` parameter sweeps;
- the edit API (`applyEdits`, with the `Edit` kinds sealed over set-value, rename, add-member,
  delete and move);
- `Query` and OSLC query, and the native document calls (`runDocumentQuery`, `renderDocument`).
- `ExportGraphs`, the lowered graph of an action or state machine as `graphs:1` JSON (`exportGraphs`).
- `RunRuns`, an action or Monte Carlo case run repeatedly, every run tabled with its observed features and their distributions (`runRuns`, `RunAction`/`RunMonteCarlo`); `SelfCheck`, every `SysMLValidation` rule constraint applied to the model (`selfCheck`); `RecordRun`, a case's run, sweep or sample recorded into the model as a new model (`recordRun`).
- `EditElements`, a transaction of set, create and remove changes on elements, checked without changing anything or committed all together (`editElements`; typed in Go and Python so far).
- `ImportData`, the feature values tabular or JSON data assigns, every assignment made and the edited model (`importData`); `CompareResults`, a SysML v1 tool's results index run again with the tool's distributions tabled beside the runs' (`compareResults`).
- `ImportDiagram`, a draw.io file a view was rendered to and a user edited, read back as the view's layout metadata and the elements' names, with every edit applied and every cell left alone (`importDiagram`, `Model.ImportDiagram`); `dry_run` plans without changing the model, and `structure` lets the file author it: a shape or line drawn in draw.io is declared and an element whose cells were deleted is deleted, by a service reporting `import_diagram_structure`.
- `CheckBehavior`, every schedule of an action or state machine searched for violated properties, deadlocks, failures and divergent values, each witnessed by a replay schedule (`checkAction`, `checkStateMachine`).

It has neither a public raw call nor generated model-ergonomics types; see
[what the Java client does not do](java-api.md#what-the-client-does-not-do).

The Rust client offers typed results for `parse_sources`, `convert`,
`query`/`query_oslc`, the document calls, behaviour execution and exploration, verification,
`calc`, `run_analysis`, `run_sweep`, `list_engines` and an `Editor` over `ApplyEdits` — as the
[Rust API](rust-api.md) describes. Use `Connection::call` for `InstancePaths` and `GetInstance`.

The .NET client wraps every service RPC; `Model.GetInstanceAsync` and `GetInstanceAtAsync` fetch a
held object by id or path. The typed API includes an element's metamodel properties (`Model.ElementPropertiesAsync`),
every path to an object (`Model.InstancePathsAsync`, `InstancePathsAtAsync`, beside
`Instance.ReachedBy`) and a symbol's own and inherited members (`Symbol.Members`). The
[.NET API](dotnet-api.md) lists them by area.

Those RPCs exist and are served. `ApplyEdits` also edits a model of several documents, parsed
together by `ParseSources`, as one atomic batch — every document the edits reach is answered in
`ApplyEditsResponse.documents` under the name the parse gave it, and the sole-document `content`
stays filled for a model of one document ([the wire contract](wire-contract.md#applyedits-one-document-or-several)).
A request must set `accept_documents` for that; one that does not is refused on a model of several
documents as before, so a client of the previous schema is answered as it always was. The service
advertises the `edit_documents` capability for it; one without the capability answers `content`
alone and refuses a model of several documents, so a client reads `documents` only from a service
that advertises it. The Go, Python, Java, Node, Rust and .NET clients set it and expose the documents.

Each client's conformance report names, per scenario, why a skipped scenario is skipped, so a
shrinking surface cannot pass quietly.

Only the generated model-ergonomics types differ: the Node client generates typed modules with
`opensysml-generate` and the .NET client typed interfaces and classes with its checkout's
`OpenMBEE.OpenSysML.Generate`, and the Go, Java and Rust APIs read models through `Symbol`, `Instance`
and `Value` instead.

## Two lifecycle modes, and one guarantee

Every client that can start a service starts a **private child** of the calling process
(`sysml-grpc -port 0 -health-port 0 -report-address -exit-with-parent`) and reads the address the
kernel assigned from the child's first line of stdout. No port is chosen, probed or retried, so two
processes starting at once cannot collide, and a service left listening by someone else is never
adopted. The child is shared within a scope, and so is its parse cache: per interpreter in
Python, per thread in Node, per classloader in Java (`isolatedService(true)` opts out), per
process in Rust, per assembly load context in .NET (`IsolatedService` opts out). `client/opensysml` starts nothing, because in process there is nothing to start.

Connecting to a service the client did not start is always explicit, through an address argument or
`$OPENSYSML_SERVICE`, and closing such a connection disconnects and does nothing further.

**No orphans, and the mechanism is not an exit hook.** Each client holds the write end of the
child's stdin pipe and never writes to it; the child exits at end of file. The kernel closes that
pipe when the holder dies, however it dies, which covers cases a shutdown hook does not:
`SIGKILL`, `Runtime.halt`, `process.abort()`, a crash during shutdown. Every client pins this
behavior with a test that kills its own parent process and asserts the service is gone.

## Protobuf bodies, and JSON for debugging

Every client sends protobuf bodies by default and offers JSON for `curl`-based debugging. This
reflects a measurement rather than a preference: a 468 KB response costs about 6.5 ms with
a protobuf body against about 42 ms with JSON, and the difference is `protojson` and `json_format`
CPU time rather than bytes on the wire. See [service transports](service-transports.md).

## Runtime integrations

An analysis environment with no client above — R, C, a shell script — can still
reach the service, because Connect with a JSON body is an ordinary HTTP `POST` its own HTTP
library can make. What such a hand-written client has to decode is written down once, field by
field and with every example captured from a running service, on
[the wire contract](wire-contract.md): the `ParseSources` session and how long a `modelHash`
lives, every arm of `Value` and how to tell them apart, diagnostics against Connect errors, the
behavior and query answer shapes, and a short illustrative decoder in each of the four
languages. The Julia and MATLAB illustrations are superseded by the shipped `client/julia` and
`client/matlab` packages; the R and C snippets remain illustrations, and a client that claims to
be one runs the conformance scenarios below through its own API.

## Providing the service binary

Python, Node, Java and Julia download binaries pinned by per-release-asset SHA-256 digests; Python,
Node and Java verify the release's Sigstore-signed manifest, but Julia does not. A crate published from a Rust
release tag embeds that release's service digests and downloads its built-against release by default;
Rust does not verify the manifest's Sigstore signature itself. Clients also look for explicitly
supplied or already-installed binaries, using the same lookup order:
`$OPENSYSML_GRPC_BINARY` (`$OPENSYSML_BINARY` in the Node and Python clients) first, then
`~/.opensysml/bin/sysml-grpc` (where a verified download puts it), then `PATH`. The Node client
also checks its per-platform npm package, whose tarball npm verifies, with no postinstall script;
that package is preferred over a download, which happens only when no package matches the platform.
The Java client additionally verifies a digest the caller pins with `expectedBinarySha256`.

The .NET client downloads only releases its checkout pins (the embedded copy of
`client/release-digests.json`) and, like Rust, does not verify the manifest's Sigstore signature,
so a release with no pin is refused unless `OPENSYSML_ALLOW_UNPINNED_DOWNLOAD` grants same-origin
trust. Its order is `ConnectionOptions.BinaryPath`, then `$OPENSYSML_GRPC_BINARY`, then the shared
cache, downloading the release asked for into it, and `PATH` only when the release it was built with
cannot be had. `ConnectionOptions.ExpectedBinarySha256` pins a digest the binary must have.

If no binary can be found or downloaded, the result is an error naming every way to supply one.

## Every client runs the same conformance suite

The scenarios in [`conformance/`](https://github.com/Open-MBEE/OpenSysML/tree/main/conformance)
are the service contract. The Go, Node, Java, Rust and .NET runners drive them **through the
client's own public API** rather than through generated stubs, so conformance with `sysml-grpc` is
measured per language, over the same scenarios and comparing the same results. The Julia and MATLAB
runners send each scenario's request as written over the client's Connect transport, which checks
the transport and its encoding but not the typed calls, and the Python client has no runner:

```bash
make conformance             # the reference runner: gRPC, Connect, Connect-JSON
make conformance-pkg         # the public Go API, in process and remote
make conformance-rust
make conformance-dotnet
make conformance-julia
make conformance-matlab
npm --prefix client/node run conformance -- --allow-skips
```

The Java runner is launched from its own classpath rather than by a Maven goal; the two exact
commands are given in [client/java/README.md](../../client/java/README.md#conformance).

The reference runner also takes `-junit <file>`, writing the same run as JUnit XML (one suite per
configuration and protocol, one case per scenario). That is what `make conformance` stores beside
the JSON report and what CI renders as its test report. The JSON report stays the source of truth.

Each runner writes the report format produced by `tools/cmd/conformance`. The Node, Java and .NET
runners are also checked against deliberate corruption (a mutated response must fail a scenario),
so a runner that asserts nothing cannot pass. Current per-client scenario counts are given in each
client's README; they change as v1 gaps close, which is why they are maintained beside the code
rather than here.
