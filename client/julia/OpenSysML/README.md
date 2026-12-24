# OpenSysML for Julia

`OpenSysML` is a Julia 1.10+ client for the `sysml-grpc` service. It uses
Connect-JSON over `HTTP.jl`, with `JSON.jl` for the wire format. Install it
from a checkout:

For a task-oriented walkthrough, see the
[Julia client guide](https://runtime.opensysml.org/clients/julia/).

```julia
using Pkg
Pkg.develop(path = "client/julia/OpenSysML")
using OpenSysML
```

```julia
conn = connect()
model = parse_source(conn,
    "package Demo { part def Car { attribute mass : Integer = 5; } }")
car = instantiate(model, "Demo::Car")
close(conn)
```

## Connections and capabilities

`connect(; timeout=30, version=nothing, require_capabilities=[])` connects to
`$OPENSYSML_SERVICE` when set, otherwise it starts a private service child.
`external(address; token=nothing, ...)` connects to a service owned by another
process — one serving an address other machines reach requires a bearer token,
sent as `Authorization: Bearer` on every call: `token`, or `$OPENSYSML_GRPC_TOKEN`
(`TOKEN_ENV`) when none is given — and
`private(; binary=nothing, ...)` starts one directly, without `$OPENSYSML_GRPC_TOKEN`
in its environment: a private child needs no token. `close(conn)` stops a
private child; it does not stop an external service. `call(conn, method,
request)` is the JSON-level escape hatch for any RPC.

`server_info(conn)` returns the service version and its advertised capability
set. `has_capability(conn, name)`, `name in server_info(conn)`, and
`require_capability(conn, name)` support capability-aware code. Connection and
capability failures include `ConnectError`, `TransportError`,
`MissingCapabilityError`, and `StaleServiceError`.

A private service can load additional models with `private(user_library_path=...)`
or `connect(user_library_path=...)`. Use `diagnostics(conn; user_library=true)`
to read the configured library's diagnostics on either a private or external
service. To opt in to running named manifest engines on the private child, pass
`serve_external_engines=["my_engine"]`; `list_engines(conn)` shows which are served.

Binary resolution checks `$OPENSYSML_BINARY`, then
`$OPENSYSML_GRPC_BINARY`, the executable at `~/.opensysml/bin/sysml-grpc`
(`sysml-grpc.exe` on Windows), a requested release download, and then `PATH`.
Without a requested version, a missing binary is an error rather than an
implicit download. `$OPENSYSML_GRPC_VERSION=latest` or a release tag enables
download and can also be supplied as `version=` to `private` or `connect`.
`$OPENSYSML_GITHUB_REPO` overrides the release repository (default
`Open-MBEE/OpenSysML`). Downloads are size-bounded, checked against the
package's SHA-256 release pins, installed atomically, and made executable.
An unpinned release is refused unless
`$OPENSYSML_ALLOW_UNPINNED_DOWNLOAD` names the repository or is `1`; then the
release's `.sha256` sidecar is used.

### In-process engine (optional)

Build the WASI preview 1 module with `make build-wasm-wasip1 WASM_COMMANDS=sysml-wasm`
from the repository root. Install the optional runtime with `Pkg.add("Wasmtime_jll")`.
On POSIX hosts with `/dev/fd` and a Wasmtime artifact, the engine runs inside the
Julia process: no service, port, or child process is needed.

```julia
using OpenSysML, Wasmtime_jll

connect_wasm(; wasm="bin/wasm/wasip1/sysml-wasm.wasm") do conn
    model = parse_source(conn, "package Demo {}")
    evaluate(model, "2 + 2")
end
```

Omit `wasm=` to use `OPENSYSML_WASM_WASIP1`. The file must be a WASI build,
not the browser build. File paths are resolved inside the read-only
`workspace` (the working directory at connection time by default); pass
`workspace=nothing` for inline sources only. Always close a connection opened
without a do-block. Calls on one connection are serialized. A request's deadline
includes its wait for the connection; a call that times out or is interrupted
while queued leaves the active call alone. A deadline or an
`InterruptException` during request I/O closes the connection. Each open engine
uses one libuv worker, so Julia can host up to three concurrently with the default
`UV_THREADPOOL_SIZE=4`.

With `connect_wasm`, setting `seed`, `draws`, or a nonzero `clock_step` on an
action or state run, or selecting lints with `disable_lint` or `enable_lint`,
requires the module to advertise `run_lint_options` in `GetServerInfo`. If it
does not, Julia raises `MissingCapabilityError` before sending the request.
Calls with default options work without the flag. Service connections send
these options as before; the flag describes support in the WASI module.

When Julia is configured to throw on Ctrl+C (as in the REPL), an interrupt
delivered during `connect_wasm` raises `InterruptException`. If the module is
compiling, it can take a few seconds: startup waits for compilation to finish
before releasing its resources.

The calling task performs request I/O itself. If Julia delivers
`InterruptException` to that task during I/O, the exception reaches the caller
and a new `connect_wasm` can be opened. Ctrl+C targets whichever Julia task is
running on thread 1 at delivery, not the call itself. If another task is
runnable there, it can receive the exception instead (without a visible error,
for example, in an unwatched `@async` task). The request then continues until
it receives a reply or reaches its deadline.

To keep background work off the caller's thread, start Julia with
`--threads=N,1` (for example, `--threads=2,1`), call from thread 1, and launch
background work with `Threads.@spawn :default`. That puts background work on
the default worker pool and leaves thread 1 in the interactive pool.

This is not a process-wide guarantee. On Julia 1.10.12 and 1.10.14, a single
Ctrl+C can still terminate Julia in `task_done_hook` when another Julia task
has just finished, even in a pipe-only program without Wasmtime. Interrupting
Julia while it compiles native code for the first call can also leave Julia
itself unusable; the same failure occurs without OpenSysML. Rapidly
repeating Ctrl+C can force an interrupt inside Julia's runtime and cause the
process to crash or hang.

The engine advertises only its supported capabilities: text parsing, model
diagnostics and symbol lookup, evaluation, instantiation, action and state
execution, and view/document rendering. Service-only operations such as
queries, verification, graph conversion and external tools still require
`private()` or `external(address)`.

## Models, values, and RPCs

```julia
model = parse_file(conn, "model.sysml"; language="sysml")
model = parse_source(conn, source; name="inline.sysml")
model = parse_sources(conn, [("a.sysml", source_a), ("b.sysml", source_b)])
model = parse_source(conn, source; strict=true, strict_conformance=true)

diagnostics(model)
symbol(model, "Demo::Car")
find(model, "Car")
get(model, "Demo::Car", nothing)
evaluate(model, "2 + 2")
car = instantiate(model, "Demo::Car")
get_instance(model, car.id)
instance_paths(model, car)
diagnostics(car)
execute_action(model, "Demo::Action"; inputs=Dict("x" => 1))
execute_state(model, "Demo::Machine"; events=["start"])
```

Use `reached_by(instance)` for the edge that first reached a nested instance
and `diagnostics(instance)` for graph-response diagnostics.

`execute_action` returns `ActionOutputs`, a dictionary of output parameters
with performer attributes in its `performer` field. `execute_state` returns a
`StateRun` with `states_visited`, `final_context`, and `final_time`. Both report
ordering-dependent outputs or context entries via `order_dependent`.

Use `get_symbol(model, name; include_library_members=true, all_supertypes=true)`
to read symbol facts and member provenance. For a query result as SysML text,
pass `as_view=true` to `query`, `query_oslc`, or `run_document_query` and read
`.result_view`. OSLC rows for held objects carry a `.path` that can be passed to
`get_instance`; `.id` still names the declaration. For an existing view use
`render_view(model, name; form="dot").text`;
`render_document(model, name; with_file_name=true)` also returns its published file name.

`strict=true` raises `ModelError` when parsing reports error-severity
diagnostics, matching the Python client. The separate wire option is
`strict_conformance=true`; it asks the service for strict conformance checks.
`parse_sources` accepts an ordered sequence of paths, `(name, content)` pairs,
or `SourceDocument`s.

`decode_value` and `encode_value` handle all service `Value` arms, including
exact `Int64` and `BigInt` Integers, quantities, units, enum literals,
instances, collections, arrays, vectors, tensors, functions, metaobjects,
infinity and undetermined values, and coordinate frames and transformations
(`CoordinateFrame`, `CoordinateTransformation`, read only). `Quantity`, `Unit`, `UnitFactor`,
`MeasurementRef`, `VectorQuantity`, and `TensorQuantity` are Julia types. Use
`in_unit(q, unit)` to inspect a magnitude in a unit and `to_unit(q, unit)` to
convert it.

The typed wrappers cover verification (`verify_constraint`,
`verify_requirement`, `verify_satisfaction`, `satisfied`, and
`validate_instance`), calculations (`calc`), analyses (`run_analysis`),
parameter sweeps (`run_sweep`), and schedule exploration. `list_engines`
lists available engines. Sweep ranges accept one `Pair`, an ordered vector of
pairs, or a dictionary with at most one entry.

Query helpers include `build_query`, `query`, `build_document_bindings`,
`run_document_query`, and `render_document`. Conversion is available through
`convert_file`, `convert_source`, `convert_model`, `to_sysml`, `to_turtle`,
`to_api_json`, and `save`. RDF/Turtle and API-JSON conversions emit an
experimental-feature warning. A SysML v1 model (`.mdzip`, `.xmi`, `.uml`) is
migrated, not converted: `convert_file` refuses it, and `migrate_file(conn,
path, to_format; report=true)` or `migrate_source(conn, bytes, to_format;
from_format="mdzip")` answer a `Migration` whose `report` gives every
element's verdict (`by_verdict(migration.report, "unmapped")`) and which
`save(migration, path)` writes with its image files beside the model.

## Authoring

```julia
result = edit(model) do editor
    set_value(editor, "Demo::Car::mass", "6")
    add_attribute(editor, "Demo::Car", "wheelCount"; type="Integer", value="4")
end
result.content
result.applied
result.documents
```

`edit(model)` also returns an `Editor` for non-do-block use. `apply_edits`
accepts that editor, a `Model` and raw operations, or a `Connection`, model
hash, and raw operations. `Editor` methods cover set-value, rename, move,
delete, declarations, imports, metadata, comments, documentation,
requirements, transitions, connections, and action bodies. `Body` builds
nested action-body statements. Every authoring operation is checked against
the service capability it needs before `ApplyEdits` is sent; multi-document
edits require `edit_documents`.

The result types are `EditResult`, `AppliedEdit`, `EditedDocument`, and
`Referrer`. Edit failures are typed under `EditError`; each concrete error is
a direct subtype. In particular, `IllegalMemberKindError` is not a subtype
of `InvalidEditError`.

## Typed generation

`generate_source(model, source_text)` returns a Julia module with a wrapper
for each model definition and typed feature accessor functions. Multiplicity
determines whether accessors return one value, `Union{Nothing,T}`, or
`Vector{T}`. The generated module records the generator version and a
normalized SHA-256 hash of its source text.

The command-line entry point accepts a source file, `-o`/`--output`,
`--host`, `--port`, and `--check`:

```sh
julia --project=client/julia/OpenSysML \
  -e 'using OpenSysML; OpenSysML.generate_main(ARGS)' -- model.sysml -o model_types.jl
```

## Not provided

- Sigstore signature verification of `SHA256SUMS.txt`; pinned release digests
  are checked, and explicitly allowed unpinned downloads use the served
  `.sha256` sidecar.
- The Python FMI reference runner, which relies on FMPy.
- A process-wide shared/refcounted private child or fork-disown behavior;
  Julia has no fork model, and each `private()` connection owns its child.

The [Julia API reference](../../../docs/reference/julia-api.md) has the complete
surface and the [conformance runner](conformance/run.jl) exercises the shared
service scenarios.
