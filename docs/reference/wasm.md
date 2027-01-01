# WebAssembly builds

OpenSysML is Go, and Go compiles it for two WebAssembly targets. This page says what each is
for, how to build and run them, what works in them, and what a WebAssembly host cannot do —
with the message each limitation answers with, so a refusal is never mistaken for a defect.

Stable releases ship `sysml-wasm.wasm` and `sysml-prod.wasm.gz` (the gzip-compressed
browser build of the `sysml` REPL) with their matching `wasm_exec.js`, their Brotli forms
`sysml-wasm.wasm.br` and `sysml-prod.wasm.br`, and list all of them in the signed
`SHA256SUMS.txt`; the release's SLSA provenance covers the assets it publishes. Nightly
snapshots list the same assets in their cosign-signed checksum manifest; like every nightly
asset, they have no SLSA provenance. The npm package `@openmbee/opensysml-wasm` carries all
five assets. Other WebAssembly builds remain available from source for hosts that run modules
rather than executables.

## Building

```bash
make build-wasm          # both targets
make build-wasm-wasip1   # or one
make build-wasm-js
```

The output is one directory per target, with the commands stamped with the same version
information a native build carries:

```
bin/wasm/{js,wasip1}/{sysml,sysml-lsp,sysml-grpc,sysml-jupyter-kernel,sysml-mcp,sysml-engine,sysml-syntax,sysml-core,sysml-wasm}.wasm
bin/wasm/js/wasm_exec.js      # the runtime a browser page includes
bin/wasm/{js,wasip1}/sysml-lsp.wasm.br   # the lean language server, Brotli-compressed
```

`build-wasm` writes the language server's Brotli form beside its module; `build-release-wasm`
and `docs-engine-assets` write Brotli forms of the modules they ship. A server that serves
`Content-Encoding: br` should prefer them, because Brotli is about a quarter smaller than gzip
for these modules.

`wasm_exec.js` is the library, not a runner: a page loads it with a `<script>` tag, and Node
runs these modules with `$(go env GOROOT)/lib/wasm/wasm_exec_node.js`, which loads its own copy
beside it.

`make build` is unchanged and stays native; a WebAssembly build is always asked for.

`make build-engine`, `make build-core`, `make build-syntax` and `make build-sysml-wasm`
build the JSON commands natively into `bin/`, where each serves its JSON-RPC over standard
input and output as its WASI build does. They are opt-in as well: `make build` and
`make install` leave them out of the native executables; the combined JavaScript
WebAssembly module is published separately.

The `sysml` command comes in two builds, named after the two halves of the Runtime Environment and Development Kit: the **DK**
(Development Kit) build is the default `sysml` with every feature group, and the **RE** (Runtime
Environment) build leaves the optional and developer-only groups out. Both builds produce a binary named
`sysml`; the RE's goes in a `re/` directory (`bin/re/sysml`, `bin/wasm/{js,wasip1}/re/sysml.wasm`),
and it is the package that carries the RE or DK name. `make build-wasm-re` builds the smaller RE
`re/sysml.wasm` for each target with `-tags sysml_re` (`make build-re` is the native counterpart). It leaves out SysML v1 migration, repository sync, `-compile`, the HTML and PDF
document forms, FMU import, profiling, the refactorings (the flags `-fix`, `-rename`, `-extract-definition` and `-inline-definition`, and the prompt's `%refactor`), the model-wide validation (`-validate-all` and the prompt's `%validate-all`), the language reference flags (`-reference-lookup` and its companions) and the REPL's `%features … json`. A flag of a left-out
group is hidden from `-help` and refused with status 2. Each group also has a tag of its own (`sysml_nov1`, `sysml_nosync`, `sysml_nocodegen`, `sysml_nodocpdf`,
`sysml_nofmi`, `sysml_noprofile`, `sysml_noreplext`, `sysml_norewrite`, `sysml_novalidateall`, `sysml_noreference`).

## Running a WASI build

`wasip1` binaries run under any WASI preview 1 runtime. [Wasmtime](https://wasmtime.dev/) is
the one Go's own runner uses:

```bash
wasmtime run --dir=/ --env PWD="$PWD" bin/wasm/wasip1/sysml.wasm model.sysml -e 'total'
```

`--dir=/` preopens the filesystem root, which is how the working directory becomes reachable: a
runtime that preopens nothing can run `-version`, but can open no model. `--env PWD="$PWD"` is
what makes `model.sysml` resolve where you are — a `wasip1` program's `os.Getwd` is the `PWD` it
was given and nothing else, so without it the path resolves against `/`.

The Go toolchain ships the same runner as a script,
`$(go env GOROOT)/lib/wasm/go_wasip1_wasm_exec`: it opens `/`, supplies the working
directory and environment each runtime needs, and uses `wasmtime` unless `GOWASIRUNTIME` names
wasmer, wazero or wasmedge.

A host without one of those can use Node's WASI implementation directly:

```js
// wasi.mjs — node wasi.mjs <binary.wasm> [args...]
import { WASI } from 'node:wasi';
import fs from 'node:fs';

const [binary, ...args] = process.argv.slice(2);
const wasi = new WASI({
  version: 'preview1',
  args: [binary, ...args],
  // PWD is what a wasip1 program resolves relative paths against; process.cwd()
  // keeps it right where the shell does not export it.
  env: { ...process.env, PWD: process.cwd() },
  preopens: { '/': '/' },   // a deployment opens only the directories it needs
  returnOnExit: true,
});
const module = await WebAssembly.compile(fs.readFileSync(binary));
const instance = await WebAssembly.instantiate(module, wasi.getImportObject());
process.exit(wasi.start(instance));
```

Node's WASI host cannot block waiting for a pipe: a read from one with nothing ready comes back
`EAGAIN` rather than waiting. Drive its processes from a file, or from arguments — `-version`,
`-validate`, `-eval`, `-engines` and the prompt itself all work that way — and use a runtime that
reads pipes properly for anything that speaks a protocol over its standard input.

The interface-record cache lives under `$XDG_CACHE_HOME`, else `$HOME/.cache`. A host that
preopens only the model's directory leaves that root unreachable, and the command then holds every
file loaded for the run, silently — the same as `-no-record-cache`. To keep records across runs,
preopen a directory for them and point `XDG_CACHE_HOME` at it.

## Running a `js` build

`js` binaries run through the toolchain's `wasm_exec`, under Node or in a browser:

```bash
node --stack-size=8192 --no-concurrent-sparkplug "$(go env GOROOT)/lib/wasm/wasm_exec_node.js" bin/wasm/js/sysml.wasm -version
# the same, with the stack size the runner itself sets:
"$(go env GOROOT)/lib/wasm/go_js_wasm_exec" bin/wasm/js/sysml.wasm -version
```

Three constraints apply to `js` builds:

- **argv and the environment share about 8 KiB.** It writes both into linear memory at a fixed
  offset and refuses past `wasmMinDataAddr`; a large environment fails before `main` runs with
  `total length of command line and environment variables exceeds limit`. Run it with a small
  environment — `PATH`, `HOME`, `TMPDIR` are enough for these commands.
- **The stack needs raising.** Node's default JavaScript stack is too small for deep model
  traversal; `--stack-size=8192` is what Go's own runner passes.
- **Node can hang at exit.** A command that exits right after starting (`-version`, say)
  occasionally prints its output and then never exits: Node deadlocks while shutting down if its
  background compiler is still running. `--no-concurrent-sparkplug` avoids it.

In a browser, nothing wires a page's input to the module's standard input: an embedder provides
that itself. The commands take their input from arguments and files, so the parts that need no
interactive stream work as they do under Node.

## The execution engine

`sysml-engine` is the in-process half of [the service](service-transports.md): the execution
RPCs — `ParseSources`, `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState`, `RenderView`,
`RenderDocument` — answered
with the same JSON `sysml-grpc` emits, but without the protobuf machinery, the analysis
framework or a held-object store, which is what keeps a WebAssembly build small enough to
embed in a page. A model parsed through it hashes to the same `modelHash` the service
returns, and a request a service client encodes decodes identically here.

It also serves `RenderView`, returning drawing data for a declared view or a targeted
pseudo-view, as the protojson of the `RenderViewResponse`
[`sysml-grpc` answers the RPC with](wire-contract.md#renderview): the same `nodes`, `edges`,
`rows`, `notes`, `canvas`, `notices` and `shown`, each node's placement under `geometry` and
its colours under `style`, and each node, edge and row's declaration under `origin`. The one
field the engine leaves out is `elementId` on a node, port or edge: the service reads it from
the converter's element ids, and neither `sysml-engine` nor `sysml-wasm` links the converter.
A typed client decodes either transport's answer alike. A request names the cached model and a
declared view's qualified name or the target of a pseudo-view:

```json
{
  "modelHash": "…",
  "view": "#interconnection:OpenSysMLStack::stack",
  "ports": "minimal"
}
```

`ports` is optional: empty or `minimal` includes only the ports an interconnection edge ends at and the
ports a part usage declares itself, in an interconnection or mixed view, and `full` includes every port. Each node's optional `ports`
array has `id`, `name`, optional `type` and optional `direction`; undirected ports omit the
direction. An edge's optional
`fromPort` and `toPort` identify the endpoint ports by those IDs. The response also carries
the view kind, stated rendering, notices, canvas, nodes, edges, notes and, for tabular renderings
(tables and matrices), columns and rows. Empty fields are omitted, as protojson omits them.

`show` is optional: an array naming the [optional notation elements](../project/view-rendering-forms.md#optional-notation-elements)
to draw besides those the view's rendering shows (`parameter-symbols`, `port-symbols`,
`compartments`, `edge-labels`, `keywords`, `multiplicities`, `typings`, `qualifiers`, `annotations`, or `all`),
as `sysml -render-show` does; an unknown name is an invalid-argument error. The response's
`shown` lists the elements drawn.

`form` is optional: `text`, `mermaid`, `markdown`, `dot`, `plantuml`, `d2`, `drawio`, `csv` or `tsv`
also writes the rendering in that form into the response's `text`, byte for byte what
`sysml -render <view> -render-form <form>` writes, under the optional writer options `palette`,
`style`, `lines`, `direction`, `link` and `unplaced` [the service takes](api.md#native-documents-and-views-over-grpc).
An unknown form, or one the view's kind is not written in, is an invalid-argument error naming
the forms there are; the module advertises this as `render_view_form`.

The engine has no current-document context, so a pseudo-view must name an element, for
example `#tree:OpenSysMLStack::stack`. An untargeted `#tree`, `#interconnection` or `#matrix` is
refused with InvalidArgument and the supported pseudo-view spellings.

It also serves `RenderDocument`, running the document pipeline — the definition's queries,
its document plan and document tree, and a backend's text — as the protojson of the
`RenderDocumentResponse` [`sysml-grpc` answers the RPC with](wire-contract.md#queries):
`markdown`, `html` or `asciidoc` holds the text of the form asked for and `fileName` the
file a rendered set writes the document to. A request names the cached model, the document
definition's qualified name and, optionally, the form:

```json
{
  "modelHash": "…",
  "documentId": "Observatory::MassReport",
  "form": "html"
}
```

`form` is `markdown` (the default when empty), `html` or `asciidoc`, exactly the forms the
service renders; `pdf` or any other spelling is refused with InvalidArgument naming those
three, since the PDF backend drives converters no WebAssembly build can run. The engine
holds no objects, so a document reads the model alone, as the service does before an
`Instantiate`; a query's `elementId` column is empty, since neither `sysml-engine` nor
`sysml-wasm` links the converter the service reads ids from; and no Graphviz draws for it, so a diagram block whose view carries layout
positions is written as Mermaid with the renderer's notice (`drawn as Mermaid, not at its
stated positions: Graphviz (dot) is not installed`) where the service writes DOT. A document
that is not one — a part def not specializing `DocumentQueries::Document` — is InvalidArgument,
an unknown name NotFound, and a fault in the model's own queries FailedPrecondition, with the
source declaration named, as the service reports them.

The `js` build installs a host surface instead of reading a pipe: load it through
`wasm_exec.js` with no arguments and `globalThis.sysmlEngine` appears with

```js
const answer = JSON.parse(sysmlEngine.call(method, paramsJSON));
sysmlEngine.version;
```

where `call` is synchronous — it runs the method on the JS thread and returns the JSON-RPC
response envelope (`{"jsonrpc":"2.0","id":null,"result":…}` or `…"error":{"code":…,"message":…}}`)
as a string. Pass `-stdio` and the `js` build serves the pipe instead, as the native and
`wasip1` builds always do: the same `Content-Length` frames and JSON-RPC 2.0 bodies
`sysml-grpc -transport stdio` speaks, answered sequentially.

Measured on a `go1.25` `js/wasm` build of this tree: about 27.7 MB of module,
6.9 MB gzipped, 4.9 MB under Brotli.

Requests decode the lowerCamelCase field names protojson and protobuf-es emit; the proto
snake_case spellings protojson also accepts are not read. What it does not serve is refused
rather than dropped: an exploring schedule is answered
Unimplemented with `exploration is not served by sysml-engine: exploring schedules are served
by sysml-grpc`, and every other method name — verification, document queries, tools — answers
`<Method> is not served by sysml-engine`. Within the served methods: diagnostics are the
parser's syntax diagnostics only, since the engine does not run the analysis tier; a
`ParseSources` response carries no `roots`; and a frame whose `Content-Type` is a protobuf
body is answered `only application/json bodies are served`. Tool-backed engines are the
service's job too — the engine builds a runtime context directly, so behavior an external
engine would compute stays on `sysml-grpc`.

## The syntax service

`sysml-syntax` is the purely syntactic half: it answers `Parse`, `Format` and `Tokens` on
content a request carries, with no name resolution and no standard library, which is what keeps
it even smaller than the engine. Like the engine, the `js` build installs a host surface —
`globalThis.sysmlSyntax` with the same synchronous `call(method, paramsJSON)` — and the same
`-stdio` flag swaps it for the `Content-Length`-framed JSON-RPC 2.0 pipe the native and
`wasip1` builds always serve.

- `Parse` takes `{content, language}` and answers `{"diagnostics":[…]}`: the parser's syntax
  errors, then its warnings, each as the Diagnostic message a `ParseFile` answer carries;
  a clean document answers `{}`.
- `Format` takes `{content, language, tolerateSyntaxErrors, keepLineBreaks, indentWidth, useTabs,
  lineEnding, noFinalNewline}` and answers
  `{content, diagnostics, error}` as a `sysml`→`sysml` `Convert` does: the source laid out
  one statement per line and re-indented (re-indented only, the author's line breaks kept,
  when `keepLineBreaks` is true), or — when the input has syntax errors and the request did not tolerate them —
  `error` with the converter's message and `diagnostics` listing them. It refuses invalid
  input unless `tolerateSyntaxErrors` is set.
  The service reads no `.editorconfig`, having no file system: a caller that has one resolves
  it and passes `indentWidth` (default 4, at most 64), `useTabs`, `lineEnding` (`lf`, `crlf` or
  `cr`; default the input's own) and `noFinalNewline`. Token spacing is canonical and has no field.
- `Tokens` takes `{content, language}` and answers `{"legend":{…},"data":[…]}`: the full
  LSP semantic-tokens legend and the relative-encoded token data for the document's
  lexical classes only — keywords, comments, strings and numbers. With no symbol table it
  emits no declaration/reference classes and no modifiers.

`language` is `"sysml"` or `"kerml"` (empty means SysML), inline content is named `<content>`,
and every other method answers `<Method> is not served by sysml-syntax`. Being syntactic only,
it reports no semantic diagnostics.

Measured on a `go1.25` `js/wasm` build of this tree: about 5.0 MB of module,
1.32 MB gzipped, 0.97 MB under Brotli.

## The validation core

`sysml-core` serves the model-validation surface of `sysml-grpc` without protobuf, Connect,
or the execution runtime. It embeds the standard library, parses one or more SysML or KerML
documents together, runs the validation passes on models that parse cleanly, and reports
diagnostics and shared symbol facts.

- `ParseSources` parses a set of inline or file-backed documents as one model and returns its
  hash, one root per document, and diagnostics.
- `ParseFile` parses a single inline document or file and returns its hash, root and diagnostics.
- `GetDiagnostics` returns the parser and validation diagnostics for a cached model.
- `GetSymbol` returns the symbol's type, multiplicity, specialization and attribute facts, and
  the ids of its children, an unnamed member by its position (`Owner::@N`) as the service names it.
  A member no scope declares (a transition's link parameter, trigger, guard, succession and
  `transitionLink`) is listed under the element form's `@id`, which the core links the exporter to mint.
  `lookup` states whether `symbolId` is a qualified name (`LOOKUP_KIND_QUALIFIED_NAME`) or an
  element id (`LOOKUP_KIND_ELEMENT_ID`), each read only as that kind; without it the string is
  read name first, as the service's
  [`GetSymbol`](wire-contract.md#getsymbol-and-the-symbolinfo-metadata-keys) does.

The `js` build installs `globalThis.sysmlCore` with `version` and synchronous
`call(method, paramsJSON)`, which returns the JSON-RPC envelope string. Passing `-stdio`
selects the same sequential, `Content-Length`-framed JSON-RPC pipe used by the native and
`wasip1` builds. Requests and responses use the lowerCamelCase protojson field names.

The core does not execute models or serve conversion, query, document, verification or tool
methods. Those execution methods belong to `sysml-engine`; every other unsupported method
belongs to `sysml-grpc`. Such calls answer Unimplemented with that routing guidance rather
than being silently ignored. File-backed requests still require the host to make the requested
paths readable; the standard library itself is embedded.

Measured on a `go1.25` `js/wasm` build: 20,601,256 raw bytes, 5,444,030 bytes with gzip
`-9`, and 3,843,951 bytes with Brotli.

## The combined module

The Node and browser client adapter is documented in
[WebAssembly, without a service](../../client/node/README.md#webassembly-without-a-service).
Stable and nightly releases include the module and matching runtime; the npm
package is `@openmbee/opensysml-wasm`. The same assets and package carry
`sysml-prod.wasm.gz`, the gzip-compressed [`sysml_re`](#building) browser build of the
`sysml` REPL (about 14 MB; 69 MB inflated), built without inlining in the module's own packages to keep the download small. It is not a JSON-RPC module: a page inflates
it with `DecompressionStream` and runs it under `wasm_exec.js` with an emulated file
system and stdin, as the site's REPL page does.

The Python client runs the `wasip1` build in its own process under Wasmtime:
[`opensysml.connect_wasm`](../clients/python/service.md#without-a-service-the-in-process-engine).

`sysml-wasm` combines the parsing, validation and execution methods of `sysml-core` and
`sysml-engine` in one WebAssembly module. It serves `ParseSources`, `ParseFile`,
`GetDiagnostics`, `GetSymbol`, `Evaluate`, `Instantiate`, `ExecuteAction`, `ExecuteState`,
`RenderView`, `RenderDocument` and `GetServerInfo`. Parsing and symbol facts route through the core;
evaluation, execution, view rendering and document rendering route through the engine. `ParseSources` and
`ParseFile` check that both frontends produce the same model hash and return the core
response, including roots and diagnostics. `RenderView` answers with the protojson
`RenderViewResponse` the service returns, so the module advertises the `render_view`
capability and a service client's typed `renderView` works over it unchanged. A traced
`ExecuteState` likewise answers its `trace` as the service's `DocumentEvent` records and
the module advertises `state_trace`, so a typed `executeState` with `trace` works over it.
`RenderDocument` answers the protojson `RenderDocumentResponse` in the forms `markdown`,
`html` and `asciidoc`, and the module advertises `render_document`, `render_document_html`,
`render_document_asciidoc` and `render_document_file_name`, so a typed `renderDocument`
works over it too; `pdf` is refused naming the three forms, as [the engine](#the-execution-engine) refuses it.

A hash from either parse method is shared by every method that takes a `modelHash`, including
`GetDiagnostics`, `GetSymbol`, `Evaluate`, `Instantiate`, `ExecuteAction` and `ExecuteState`.
The module retains the 16 most recently used models; an evicted hash is evicted for every method.
`GetServerInfo` returns the build version and these capabilities, in order:
`type_facts`, `enum_values`, `evaluate_subject`, `symbol_attributes`, `symbol_members`, `unset_value`,
`feature_values`, `inline_language`, `strict_conformance`, `parse_sources`, `complex_values`,
`structured_values`, `measurement_refs`, `function_values`, `set_values`, `tensor_values`,
`infinity_value`, `diagnostic_codes`, `schedule`, `final_time`, `metaobject_values`,
`undetermined_value`, `performer`, `big_int_values`, `render_view`, `state_trace`,
`action_trace`, `render_document`, `render_document_html`, `render_document_asciidoc`,
`render_document_file_name`, `render_view_form`, `symbol_annotating_metadata`,
`symbol_lookup_kind`, `symbol_member_direction`, `coordinate_frame_values`, `render_node_shape`,
`symbol_written_facts`, `render_view_roles`, `run_lint_options`. `GetSymbol` there ignores `properties` and `allSupertypes`: the derived reads
need the full service (`symbol_derived_reads`), as does a read of an element that has no symbol by
its id.

`run_lint_options` means the module honors `seed`, `draws` and `clockStep` on
`ExecuteAction` and `ExecuteState`, and `disableLint` and `enableLint` on
`GetDiagnostics`. In-process clients must check for it before sending these options:
older modules can silently ignore them. The capability is independent of the build version,
which may be `dev` in local and CI builds. Calls without these options do not require it.

The `js` build installs one synchronous host surface, `globalThis.sysmlWasm`, with
`version` and `call(method, paramsJSON)`. The call returns a JSON-RPC envelope string.
Passing `-stdio` selects the sequential, `Content-Length`-framed JSON-RPC pipe instead;
native and `wasip1` builds always use that pipe. Every other method answers Unimplemented
with `<Method> is not served by sysml-wasm: it is served by sysml-grpc`.

It is built without inlining in the module's own packages (`COMBINED_WASM_GCFLAGS` in the
Makefile) to keep the download small. Measured on a `go1.27.4` `js/wasm` build with
`-s -w -trimpath`: 47,230,036 raw bytes, 10,753,735 bytes gzipped with gzip `-9` (12,416,862
with inlining), and about 7.9 MB with Brotli.

The documentation homepage runs on this module. `make docs-engine-assets` builds it from
the tree into `docs/assets/sysml-wasm.wasm.gz` (and the REPL's `sysml-repl.wasm.gz`), and
`make docs-landing-assets` bundles the page's diagram with the browser client from
`client/node/src/browser` and its `wasm-worker` entry; the page inflates the module with
`DecompressionStream` and runs it in a Worker through `connectWasm`. The module's URL is
the single `data-osml-wasm` attribute of the hero in `overrides/home.html`, so once a
release carrying `render_view` and `state_trace` is published, pointing the site at
`https://cdn.jsdelivr.net/npm/@openmbee/opensysml-wasm@<version>/sysml-wasm.wasm` is a
one-line change — with `data-osml-wasm-exec` pointed at the `wasm_exec.js` of the same
package, since a module runs only under the `wasm_exec.js` of the Go toolchain that built it.

## The language server

`sysml-lsp` runs at `-stdio` on both targets. The WebAssembly module is the **lean core**: it
serves every standard LSP method and `opensysml/relatedElements`, and leaves the diagram,
document, debug, model-edit and import-diagram extensions to the native binary. It does not
offer the `refactor.extract` and `refactor.inline` code actions yet either: they run the model
editor, which would take the module past its size budget, and reach the browser once the
editor is split so that the lean core links those two operations alone. The `source.fixAll`
action, which needs no editor, is served. A client that
needs those on a page uses the combined `sysml-wasm` module, which already serves
`RenderView`, `RenderDocument`, `ExecuteAction` and `ExecuteState`.

The lean module is compiled with `-tags sysml_lsp_core`, writes LSP messages through the
protocol library's reflection encoder instead of its generated append encoders, and compiles
every package without inlining. The PDF backend, repository-sync package, Graphviz process
launcher and execution/document stack are not linked, and the WebAssembly build inflates the
gzipped library snapshot once at startup. The native `sysml-lsp` keeps the full feature set,
the generated encoders and the plain snapshot.

Build the full WebAssembly module instead with an empty tag override:

```bash
make build-wasm-js LSP_WASM_TAGS=   # the full WebAssembly language server
```

Measured on a `go1.27.4` `js/wasm` build of this tree with `-s -w -trimpath`: the lean core is
36,024,203 raw bytes, 7,570,303 bytes gzipped with gzip `-9`, and 5,598,699 bytes with Brotli
`-q 11`; the full module built without the tag is 55,290,671 raw, 11,313,629 gzipped and
8,231,569 Brotli. The wasm gate embeds the library snapshot it generates for the run and
measures 36,024,195 raw / 7,639,241 gzipped for the lean core.

## What works

Everything that is the language implementation rather than the host around it:

- `-validate`, `-e`/`-eval`, `-query`, `-convert`, `-render` and every document form but PDF,
  `-engines`, and the rest of [the CLI](cli.md);
- the [prompt](../guide/04-repl.md), reading a line at a time from whatever the host wires up;
- `sysml-lsp -stdio`, the standard language server protocol and `opensysml/relatedElements`
  (the native binary adds the diagram, document, debug, model-edit and import-diagram methods);
- `sysml-grpc -transport stdio`, the service over the same framing, with its JSON-RPC bodies.

## What does not

Each of these is refused with the reason, not left to fail on the platform's own words.

| Not available | What it answers |
|---|---|
| External processes — SMT solvers, external engines, PDF rendering, `-compile` | `a WebAssembly build cannot start external processes`, named for what could not run: `an SMT solver cannot run: …` in `sysml -engines`, `weasyprint cannot run: …` from `-doc-form pdf`, `codegen: cc cannot run: …` from `-compile`, `codegen: go cannot run: …` from `-compile -target go`. Go's WebAssembly targets start no process at all, so installing the tool cannot help and the message says so instead of advising it |
| `sysml-grpc -transport grpc` and `-transport connect` | `… binds an address, and a WebAssembly build's network reaches only the process it runs in …; use -transport stdio`. Go's `net` on these targets reaches only the same process, so a listener would report an address no client outside could dial and wait on it forever |
| HTTP clients, such as the client that reads and pushes a Flexo branch | A transport error from the request. Outbound requests have no socket to make |
| Prompt history, tab completion, `Ctrl-C`, terminal width | Nothing is faked: lines are read without editing, renderings are written unbounded, and an interrupt is the host's to deliver |
| "Is it a terminal?" — for `at a terminal` status and for `-` on standard input | Never a terminal. Neither WASI preview 1 nor a browser offers the query, so a `-` reads the lines it is sent and ends at end of input, exactly as a redirected pipe does natively |

The prompt is the one behavior that differs by *degree*: a native build writes it only where
stdin is a terminal, and a WebAssembly build always writes it, because a host that cannot say
whether its input is a terminal still needs one to be usable. A script that does not want it can
drop it.

## The gate

```bash
make wasm-check
```

compiles and vets the whole tree for both targets, links each command once and shares the
binaries between its tests, and runs them under Node — the WASI host above for `wasip1`,
`wasm_exec` for `js`. The two cold compiles outlast `go test`'s default ten-minute budget on a
CI runner, so the target runs with `-timeout $(WASM_GATE_TIMEOUT)`; the Makefile states the measured
budget. Node 24 or later is required: Node 22's
WASI host crashes on the `wasip1` modules. Without Node, the run half skips with the reason, and
`OPENSYSML_REQUIRE_WASM=1`, which both CI systems set, turns that skip into a failure so a green
run cannot be a skipped one.

The `wasip1` cases are driven with files and end each server at end of input, for the reason
under [Running a WASI build](#running-a-wasi-build); the `js` cases hold a pipe open across a
request and its answer, and run a full service session and a full language server
`initialize`/`shutdown`. Both halves say so where they differ.
