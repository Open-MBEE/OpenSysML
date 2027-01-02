# Service transports and encodings

This page describes what `sysml-grpc` serves on its port, which body encoding a client should
choose, and the flags that control it. It is written for someone about to write a client. The
measurements and the reasoning behind the choices are in
[the transport evaluation](../internals/design/transport-evaluation.md).

## One port, four ways in

`sysml-grpc` serves, by default, all of these on `-port` (50051):

| Protocol | Content type | Who speaks it |
|----------|--------------|---------------|
| gRPC | `application/grpc` | `grpc-go`, `grpc-java`, `tonic`, `grpcio` (the Python client), `Grpc.Net.Client` (the .NET client's default), `grpcurl` |
| gRPC-Web | `application/grpc-web`, `application/grpc-web+json` | browser clients using `fetch` |
| Connect protocol | `application/proto`, `application/json` | `connect-go`, `@connectrpc/connect-web`, the .NET client when asked, and any HTTP client at all |
| gRPC server reflection | — | `grpcurl`, `grpcui` |

Plus `GET /health`, described below. A Connect unary call is an ordinary POST to
`/sysml.SysMLService/<Method>` whose whole body is the request message, so `curl` is a
first-class client and no generated code is needed to reach the service.

One implementation sits behind all of them: the RPCs defined in
[`api/proto/sysml.proto`](https://github.com/Open-MBEE/OpenSysML/blob/main/api/proto/sysml.proto),
the same semantics, the same status codes. An existing gRPC client (including a generated
`grpc-go` stub, `grpcurl` and the `opensysml` Python client) reaches the default server
unchanged.

`-transport grpc` serves the `grpc-go` server alone, as releases before this one did: no
Connect, no gRPC-Web, no `curl`, health on `-health-port` only. It is an escape hatch, not the
recommended path. `-transport stdio` is a prototype, described below.

A WebAssembly build has no address to bind: its network reaches only the process it runs in, so
`-transport grpc` and `-transport connect` are refused naming that, and `-transport stdio` —
which binds no address — is what serves there (see
[WebAssembly builds](wasm.md)).

`grpc-go` itself is confined to that escape hatch, to tests, to the conformance runner's real
`grpc-go` client, and to committed generated code. The service logic, the public Go API and the
stdio prototype construct errors with `connect-go`, whose codes have the same numbers as the
canonical gRPC status codes, so every transport answers with the same code and message.
`scripts/check-grpc-imports.sh` fails CI if production code imports `grpc-go` again.

The clients this repository ships are described on [client libraries](clients.md): the Python
client speaks gRPC, the Node, Java and Rust clients speak Connect with protobuf bodies, the .NET
client speaks gRPC by default and Connect with protobuf or JSON bodies when its connection asks for
it, and the public Go API answers in process without a transport at all.

## Capabilities, and what an absent one does

`GetServerInfo` reports a version string and a list of capability **names**. Negotiate on the
names: a version string tells a client what release answered, not what that release can do for
the call it is about to make.

If a capability is absent, the service may refuse the request or answer without the optional
behavior. The table places every capability; see [client feature parity](client-parity.md) for which
client binds each.

| The capability describes | A request that needs it | What a client should do |
|---|---|---|
| what the service can be *asked*: `strict_conformance`, `inline_language`, `parse_graph_formats`, `parse_sources`, `evaluate_subject`, `unit_system`, `verification`, `convert`, `convert_library_stubs`, `convert_inherited_members`, `element_properties`, `element_operations`, `instance_fetch`, `instance_paths`, `user_library`, `apply_edits`, `authoring`, `connection_authoring`, `edit_documents`, `query`, `query_order_by`, `query_result_view`, `runs`, `self_check`, `record_run`, `oslc_query`, `document_query`, `inline_document_query`, `render_document`, `render_document_html`, `render_document_asciidoc`, `render_view`, `render_view_form`, `render_view_roles`, `export_graphs`, `import_data`, `import_diagram`, `import_diagram_structure`, `compare_results`, `schedule`, `performer`, `state_trace`, `action_trace`, `satisfy_authoring`, `requirement_constraint_authoring`, `member_modifiers`, `transition_authoring`, `verification_objective_authoring`, `metadata_authoring`, `metadata_prefix_authoring`, `sequence_authoring`, `implicit_parameters`, `action_body_statement_authoring`, `constraint_body_authoring`, `state_action_authoring`, `import_authoring`, `documentation_authoring`, `comment_authoring`, `migrate`, `convert_documents`, `convert_compact`, `convert_check_diagnostics`, `convert_projection`, `migrate_project_id`, `parse_sources_affected`, `parse_sources_keep`, `schedule_explore`, `verification_questions`, `verification_arguments`, `engines_external`, `check`, `set_values`, `tensor_values` | is **refused** with `UNIMPLEMENTED`, naming the capability | check the advertised list first, and report the missing capability locally rather than spending a round trip |
| how a response is *populated*: `type_facts`, `convert_library_references`, `symbol_attributes`, `symbol_members`, `symbol_name_resolution`, `symbol_annotating_metadata`, `symbol_lookup_kind`, `symbol_member_direction`, `instance_paths`, `query_result_view`, `feature_values`, `enum_values`, `unset_value`, `undetermined_value`, `coordinate_frame_values`, `complex_values`, `structured_values`, `measurement_refs`, `function_values`, `metaobject_values`, `set_values`, `tensor_values`, `big_int_values`, `rational_values`, `verification_verdicts`, `case_evaluations`, `infinity_value`, `diagnostic_codes`, `final_time`, `order_dependence`, `engines`, `edit_documents`, `render_document_file_name`, `verdict_notes`, `render_node_shape`, `symbol_written_facts`, `symbol_derived_reads`, `element_properties_implied`, `graph_cutoff_warnings` | is answered with those fields **omitted** | check before reading the fields; an omitted field is not an error |

Without `symbol_member_direction`, `GetSymbol` still answers but ignores `member_of`; do not
interpret that answer as direction relative to the requested type. Without
`element_properties_implied`, a request with `include_implied` is answered with the declared
relationships alone; without `symbol_derived_reads`, `GetSymbol` ignores `properties` and
`all_supertypes`; and without `graph_cutoff_warnings`, a graph cut short carries no warning saying so.

`edit_documents` sits in both rows: without it `ApplyEdits` still edits a model of one document
and answers `content`, but omits `documents`, `referrers` and each applied edit's `document`;
a request naming a `document` is refused with `UNIMPLEMENTED`, and a model of several documents
with `FAILED_PRECONDITION` (a service advertising it refuses such a model the same way when the
request leaves `accept_documents` unset; see [the wire contract](wire-contract.md)).

`complex_values`, `structured_values`, `measurement_refs`, `function_values`, `metaobject_values`, `set_values`, `tensor_values` and `infinity_value` sit in both
rows: a complex — or an array, vector or vector quantity, a bare measurement reference, a calc held as a
value, a metaobject, a set, a tensor quantity, or the unbounded value `*` — in a response is
reported as an `unsupported` null without it, and one in an action input or calc argument is
refused with `UNIMPLEMENTED` rather than read as another value — a service that predates the
arm would read it as an unknown field, so every client checks the list before sending one
(each covers its value nested inside a sequence or array as well as one at the top level;
`measurement_refs` is its own capability rather than part of `structured_values`, so a client
built against the three structured arms keeps reading a bare reference as the unsupported null
it read before). In the other direction, a client built
before an arm existed parses a newer service's answer as an unknown field — a `Value` with no
kind set — and no client this repository ships reads that as a plain null or crashes: Python
raises `UnsupportedValueError`, Rust returns `Error::Decode`, .NET raises `UnsupportedValueException`, Go reads an `unsupported` null
naming the case, Java reports a top-level result as `Optional.empty()` and refuses one nested
in a sequence, feature or array with `TransportException`, and Node reports the `absent`
kind, which `encodeValue` refuses to send back (`MalformedValueError`) and whose vector
components are refused when read.

For `ApplyEdits`, ordinary sequence items require `authoring` and `sequence_authoring`. Recursive
action-body statements and source-end multiplicities also require
`action_body_statement_authoring`; nested statements remain `AddSequenceEdit` items. The forms
follow SysML.xtext:878, 887, 1607 ActionBodyParameter, 1442 AcceptNode, 1499 SendNode,
1535 AssignmentNode, 1596 IfNode, 1615 WhileLoopNode, 1624 ForLoopNode, 1641 TerminateNode,
1703 TargetSuccession, 1708 GuardedTargetSuccession, 1714 DefaultTargetSuccession and formal/2026-03-02.

So a client cannot treat "the call succeeded" as "the field was computed", and cannot treat
"no refusal" as "the capability is there". Every client this repository ships checks the list
before making a capability-gated call, and maps the service's refusal onto the same error it
raises itself: `MissingCapabilityError` in Python, `CapabilityException` in Java and .NET,
`CodeUnimplemented` in Go. The conformance suite runs against the default service and against
a test-only configuration with capabilities withheld, so both columns of that table are
exercised, not just described.

## Choose protobuf, not JSON

**Protobuf is the body encoding for every client shipped or documented by this project. JSON is
the debugging affordance.** This is not a style preference; it is the strongest measurement in the
evaluation:

| 468 KB `Query` response | p50 | p95 | p99 |
|---|---|---|---|
| protobuf body | 6.34 ms | 9.18 ms | 9.88 ms |
| JSON body | 37.88 ms | 41.82 ms | 44.99 ms |

Six times slower, reproducible across runs. The cause is **not** payload size: the same
answer is 467,971 bytes as protobuf and 513,339 as JSON, only 9.7% more. The cost is `protojson`
encode plus `json_format` decode CPU time, so a faster link does not help and the cost falls on
both ends. Small answers show no measurable difference between the encodings, which is why the
warning is about large ones.

The server also says so at runtime: a JSON-encoded response whose message exceeds 256 KiB logs
a warning naming the procedure and the size. The check uses `proto.Size` for the threshold, so
it costs no second encoding; the number logged is the protobuf size of the answer, a few percent
under what the JSON body will weigh. There is no cheaper JSON path to switch to: `connect-go`
marshals such a response once, not twice, so there is no double marshal to remove, and
`protojson` has no streaming encoder to substitute. The available mitigation is the choice of
encoding, and that belongs to the client.

A browser client written by hand against `application/json` has no protobuf option for its
*body*. `@connectrpc/connect-web`, however, speaks `application/proto` in the browser, and
should be generated rather than hand-written for exactly this reason. `Query` over the whole
model is the call where this decides whether a UI feels responsive.

## Two things a hand-written JSON client must know

```console
$ curl -X POST http://localhost:50051/sysml.SysMLService/ParseFile \
    -H "Content-Type: application/json" \
    -d '{"content":"package Demo { part def Rover { attribute mass = 12.5; } }"}'
{"modelHash":"6245ef48…e78d","root":{"kind":"RootNamespace","childIds":["Demo"]}}

$ curl -X POST http://localhost:50051/sysml.SysMLService/Evaluate \
    -H "Content-Type: application/json" \
    -d '{"expression":"1 + 2 * 3","modelHash":"6245ef48…e78d"}'
{"result":{"intValue":"7"}}
```

1. **An `int64` is a JSON string.** `"7"`, not `7` — the proto3 JSON mapping, not a quirk of
   this service. `intValue`, `modelHash` lengths, step counts and every other 64-bit field
   read this way.
2. **Errors are an HTTP status plus a body**, not gRPC trailers:
   `{"code":"not_found","message":"…"}`. The code names are the Connect protocol's spelling of
   the same gRPC codes a gRPC client sees, so `not_found` here and `NOT_FOUND` there are one
   status. Every client in every protocol must map them identically; the conformance suite
   asserts that it does.

Those two are the minimum. The rest of what a hand-written JSON client has to decode — every
arm of `Value`, the four ways to have no value, the diagnostics and verdict shapes, the code
table, and how long a `modelHash` stays valid — is on
[the wire contract](wire-contract.md), with every example captured from a running service.

## A browser client

Three prerequisites, in the order you will run into them:

**CORS.** `-cors-allowed-origins` takes a comma-separated list of exact origins
(`https://studio.example.org,http://localhost:5173`) and is off when empty. A `*` entry is
**refused at startup**: a service that answers every origin is not a default worth having.
The allowed set drives the preflight response, and the response exposes gRPC-Web's trailer
headers (`Grpc-Status`, `Grpc-Message`, `Grpc-Status-Details-Bin`); a gRPC-Web client whose
trailers are not exposed fails in a way that looks like a server bug. CORS is a browser-side
control, not authentication: a non-browser client is unaffected by the list; the token below
is what authenticates. The preflight allows the `Authorization` request header and exposes
`WWW-Authenticate`.

<a id="authentication"></a>
**Bind address and authentication.** The service binds loopback unless `-host` says otherwise:
`-port 50051` alone, `-host ""` and `-host localhost` all serve `localhost:50051`, reachable only
from the same machine, and the health server binds the same host. An address other machines
reach (`-host 0.0.0.0`, `-host ::`, a hostname or address of the machine) is served only with
a bearer token — `-token-file <path>` (one line; the file should be readable by the service user
only), `-token <value>`, or `OPENSYSML_GRPC_TOKEN` in the environment — and every call on every
protocol must then carry it: `Authorization: Bearer <token>` on Connect, gRPC-Web and
Connect-HTTP, the `authorization` metadata on grpc-go, compared in constant time. The credential
is verified by the authenticator chain [`sysml-mcp`](sysml-mcp.md#transports) verifies through,
shared so the two commands read the same flags and refuse alike: the static token, and with
`-oidc-issuer` the access tokens of an OpenID provider as [`sysml-mcp`](sysml-mcp.md#single-sign-on)
describes, `-oidc-audience` naming what their `aud` must hold since this service has no resource
URL of its own. A call the chain admits is served knowing its principal (the subject and the
kind of authenticator that accepted it), which the access log names. The objects `Instantiate`
holds for a model are that principal's own: two principals who load the same model share its hash
and none of its objects, and the service keeps them for 64 principals a model: past that, an `Instantiate` releases a population holding nothing, else the one used longest ago, and a call that only reads releases none.
A call without a credential is
answered `unauthenticated` (HTTP 401 with `WWW-Authenticate: Bearer realm="sysml-grpc"`; the
grpc-go trailer carries the same), one whose credential lacks a scope the service requires
`permission_denied` (HTTP 403, `error="insufficient_scope"`), one whose credential cannot be
verified for now `unavailable` (HTTP 503), and the
[wire contract](wire-contract.md#connect-errors-the-code-table) says what each client raises. `GET /health` is answered without a token so that liveness
probes need no secret; it says the version, nothing about any model. Starting non-loopback
without a token fails at once naming the three ways to supply one and the one way to decline:
`-allow-unauthenticated` serves every caller that can reach the port, which is only
appropriate behind a proxy that authenticates on a network that is trusted, and is never
implied by any other flag. A token on a cleartext port is visible to the network it crosses,
so such an address carries a token only over TLS (`-tls-cert`, `-tls-key`): starting it
without the pair fails at once unless `-allow-insecure-token-transport` accepts the clear
transport, which is right only behind a proxy that terminates TLS in front of the service and
is, like the other opt-out, never implied; the service warns at startup when it is given. Every call is
logged on one line at `INFO` with the peer address, method, protocol, status code, duration and
whether it was authenticated — and, when it was, the principal's `subject` and `source`
(`token` from `static-token` for the bearer token); a refused call is logged at `WARN` with the
peer. The token itself is never logged. The private child a client starts for itself (`-port 0
-exit-with-parent`) is unaffected: it binds loopback and needs no token, and the client starts
it without `OPENSYSML_GRPC_TOKEN` in its environment, so a token set for a remote service is
never one the child demands.

**Request size.** On `-transport connect` a call is admitted or refused on its headers, before
any of its body is read, so a caller without a valid credential cannot make the service buffer
one. No request message may be larger than `-max-request-bytes` (128 MiB by default), counted
after decompression as well as on the wire: a larger one is refused `resource_exhausted`
(HTTP 429 on Connect) without being read in full. `-transport grpc` keeps grpc-go's 4 MiB
bound, and naming the flag for it or for `stdio` is refused at startup.

**Files named by path.** A request may name a file for the service to read (`file_path` on
`ParseFile`, `ParseSources`, `Convert` and `Migrate`, and `layout_path` on `Migrate`). By default
the service reads any path its own privileges reach, which is what the private child a client
starts for itself needs. `-file-root <dir>` confines those reads to a directory: a relative path
is taken from it, and a path elsewhere, a `..` out of it or a symbolic link that leads out of it,
even one that comes back in, is refused with `PERMISSION_DENIED`, as is a file that is not there, so the answer does not tell what exists outside the directory. The service does not start when the directory is missing, is not a directory or is given empty. The directory is the one the name led to at startup: if the name is later made to lead elsewhere, an absolute path by that name is refused. Set it on any service that callers on other machines reach.

**TLS.** `-tls-cert` and `-tls-key` (both or neither) serve everything above over HTTPS on the
same port, negotiating `h2` and `http/1.1`, minimum TLS 1.2. A browser on an `https://` page
cannot post to `http://`, so this is a prerequisite rather than a hardening step. Without the
flags the port is cleartext with `h2c`, which is what a gRPC client needs against a port that
offers no TLS, and which is appropriate only inside a trusted network or behind a proxy that
terminates TLS. Bidirectional streaming, if it is ever added, would additionally require
HTTP/2 end to end, which in a browser means TLS.

**The `grpc-web-text` gap.** `connect-go` v1.20 implements
`application/grpc-web` and `application/grpc-web+json` but not the base64 `grpc-web-text`
variant; posting that content type answers `415`, and a test pins that. `grpc-web-text` exists
for clients that cannot read a binary response body (the old `XMLHttpRequest` paths). Any
client using `fetch`, which is what `@connectrpc/connect-web` and `grpc-web`'s fetch transport
do, never asks for it. **This is fine for a `fetch`-based browser client and only for
one**: a client that needs `grpc-web-text` needs a proxy in front of this service.

## Health

`GET /health` answers on the main port and reports the build:

```console
$ curl -s http://localhost:50051/health
{"service":"sysml-grpc","status":"ok","version":"0.2.1"}
```

A separate HTTP health port existed because the gRPC-only server could not serve a plain GET.
It no longer has to, so `-health-port` is **deprecated**:

| | Behavior |
|---|---|
| Today, default (`-health-port 8081`) | `/health` answers on both the main port and 8081; the second listener logs a deprecation warning |
| Today, `-health-port 0` | no second listener; `/health` answers on the main port |
| A future release | the default becomes `0`; the flag stays accepted for a release after that |
| `-transport grpc` | unchanged — 8081 is the only health surface, and no warning is logged |

Poll the main port. Nothing in this repository polls 8081: the Python client's readiness probe
is its `GetServerInfo` handshake over gRPC, not an HTTP GET, so it is unaffected by every row of
that table.

[`sysml-mcp -http`](sysml-mcp.md#transports) takes the same stance on its own port: `GET /health`
answers open, naming `sysml-mcp` and the build, and `GET /ready` answers 200 once the
server is built, both outside the token and the origin check that
guard `/mcp`. [Running sysml-mcp as a service](../guide/sysml-mcp-service.md) has the details.

## `-transport stdio`, and why not to build on it

`-transport stdio` serves one client over stdin/stdout with `Content-Length` framing. It is
**not the default, and not a supported client transport**: no client this project publishes
(not the Python client, not a generated stub) speaks it, and none will. It exists because a
supervisor that already spawns the binary as a child process could reach the service without a
port, which is the question [the evaluation](../internals/design/transport-evaluation.md) asked;
its answer was to serve clients over a port. Choosing stdio also gives up everything else on this
page: no reflection, no `/health`, no CORS, no TLS, one client per process. Write a client against
the default port instead. The prototype is kept behind the flag and tested (`internal/frontend/stdiorpc`
covers the protocol and `cmd/sysml-grpc` covers the binary answering a framed call) so that it
cannot rot unnoticed while it is still in the tree.

The stdio transport this project does support is a different protocol for a different caller:
[`sysml-mcp`](sysml-mcp.md) serves the Model Context Protocol over stdin/stdout to a coding
agent's host, which starts the process itself — the one situation where a child process is the
right shape. Its `runtime` tool group is this service's RPC surface, one tool per RPC with the
RPC's request and response, so an agent gets the same contract the clients on this page do. Its
`-http` flag serves the same protocol over a port to many agents, with the stance this page
takes — loopback unless the address says otherwise, an address other machines reach served only
with a bearer token (`-token-file`, `-token`, `OPENSYSML_MCP_TOKEN` there) or a file of API keys
(`-api-keys`; this service declares the flag with the shared ones but refuses it, gating no call
by scope yet), TLS from a
certificate and key pair, an origin allow-list that is not authentication; the two commands
share one implementation of the token and of the loopback rule, and `sysml-mcp` adds API keys and
OpenID tokens on the same chain; [Running sysml-mcp as a service](../guide/sysml-mcp-service.md)
is the operator's page for it.

## Every protocol is tested, not merely served

A second protocol surface that no test exercises will rot. The conformance suite
([`conformance/`](https://github.com/Open-MBEE/OpenSysML/tree/main/conformance)) runs its whole
scenario list once per protocol — gRPC, Connect with a protobuf body, Connect with a JSON body
— against one service, asserting identical results *and* identical status codes:

```console
$ make conformance                                    # all three protocols
$ go run -C tools ./cmd/conformance -protocols connect-json    # one of them
$ go run -C tools ./cmd/conformance -transport grpc -protocols grpc
```

The JSON-specific edge cases above (`int64` as a string, the error shape) are exactly what that
parameterization covers, in the encoding a browser client will use.
