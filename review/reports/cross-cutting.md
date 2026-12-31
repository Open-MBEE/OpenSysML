# Cross-cutting review: safety, security, determinism, resource management

Scope: production Go under `internal/**`, `cmd/**`, `tools/**` (language bindings and tests
excluded unless needed as evidence). Read `AGENTS.md` §11, `REVIEW.md`, `SECURITY.md` and
`docs/internals/architecture.md`. Focus: serialization boundaries, unbounded external input,
path trust, multi-tenant isolation, cache/goroutine/process/temp resource bounds, determinism,
and nil/zero-value behavior in exported APIs.

## Findings

### 1. Critical/High — Confirmed: default `sysml-grpc` Connect transport reads and decompresses an unbounded request body before authentication

**Locations:**
- `cmd/sysml-grpc/connect.go:35-44` (`connectHandler` installs no `connect.WithReadMaxBytes`; default Connect handler allows any message size; `WithRequestGate` is also unused)
- `cmd/sysml-grpc/connect.go:63-69` (`http.Server` has only `ReadHeaderTimeout`; no request-body deadline/limit)
- `cmd/sysml-grpc/access.go:113-125` (authentication runs as a Connect unary interceptor, i.e. after the request is decoded — connect-go's `receiveUnaryRequest` runs before the interceptor chain)
- `cmd/sysml-grpc/usage.go:69-70` (Connect is the default transport)

**Description.** The default `-transport connect` handler accepts an arbitrarily large HTTP
body. connect-go's handler reads and unmarshals the request message before invoking any
unary interceptor (`handler.go` `NewUnaryHandler` → `receiveUnaryRequest` → `untyped`), so an
unauthenticated client can force the server to buffer and parse arbitrarily large (or highly
compressible) input. Connect's default `ReadMaxBytes` is 0 = unbounded; its gzip decompressor
also skips its limit when `readMaxBytes == 0` (`connect/compression.go`). The same path is
reachable for all unary RPCs. By contrast `-transport grpc` (grpc-go default 4 MiB), the MCP
HTTP transport (`-max-body-bytes`, default 4 MiB) and stdio RPC (`maxBodyBytes = 128 MiB`) all
have explicit bounds.

**Reproduction/Evidence.** `review/repros/cross-cutting/repro_grpc_unbounded_body.sh` starts
the binary built from this tree with `-token sekrit`, then POSTs 64 MiB of JSON whitespace
followed by `{}` with no `Authorization` header to `/sysml.SysMLService/ParseFile`.

**Verification result: confirmed (runnable script exits 1).** Exact run:
`review/repros/cross-cutting/repro_grpc_unbounded_body.sh`:

```
refused as expected (no token): HTTP Error 401: Unauthorized
server RSS before: 99232 kB; after 64 MiB unauthenticated body: 365556 kB (delta 266324 kB)
BUG: server read/decoded the unauthenticated 64 MiB body before auth (unbounded request body)
```

The response is 401 as expected, but only after the body was read and decoded. A
larger/compressed body grows further; the request is refused *after* the work rather than
before it. The log line's `duration_ms=0` is because the timing starts in the interceptor after
decoding.

**Suggested fix direction.** Put `connect.WithRequestGate` on the generated handler to verify
the bearer credential from request headers before decoding (the interceptor can stay for the
principal context/logging), and set both `connect.WithReadMaxBytes(...)` and an outer
`http.MaxBytesHandler` (or `http.MaxBytesReader`) at a configured bound, passing the same
bound to compressed input. Consider a per-request read deadline for unary RPCs (Connect's
`Connect-Timeout-Ms` is optional from the client). Add a server-level test that an oversized
unauthenticated request is rejected without allocating proportionally to its body.

---

### 2. High — Confirmed: unbounded recursive-descent depth in the parser lets a small crafted model abort the process with fatal OOM/stack exhaustion

**Locations:**
- `internal/syntax/parser/expr.go:417-418` (`parseBase` → `parseParenOrSequence`)
- `internal/syntax/parser/expr.go:482-505` (`parseParenOrSequence` → `parseSequenceElements`)
- `internal/syntax/parser/expr.go:539-546` (`parseSequenceElements` → `ParseExpression`, recursive)
- Same shape for nested declarations (`internal/syntax/parser/namespace.go`/`defusage.go` parse entry points)
- `internal/syntax/parser/parser.go:1-120` (no depth/recursion budget exists anywhere in `Parser`; `calcBodyDepth`/`effectDepth` are semantic counters, not limits)
- Reachable from every model surface: `sysml` CLI, `sysml-lsp` document sync/scan, `sysml-grpc` `ParseFile`/`ParseSources`/`Migrate` (via layout), `sysml-mcp` parse/runtime/session tools, `sysml-engine`/`core` RPCs.

**Description.** The hand-written parser has no nesting-depth limit. Deeply nested parentheses,
and equivalently nested declaration/body forms, recurse through several Go frames per token
without reserving stack or a model-level budget. Go grows stacks until the process dies with
`fatal error: out of memory` / `runtime: goroutine stack exceeds 1000000000-byte limit`; this
is not recoverable with `recover` and kills a long-lived server process. The input is ~400 KB
at the repro depth, well under any request-size bound.

**Reproduction/Evidence.** Runnable script:
`review/repros/cross-cutting/repro_parser_depth.sh` (builds
`review/repros/cross-cutting/probe_parser` to a temp dir and runs it under
`ulimit -v 2000000`). Direct form:

```sh
go build -o /tmp/opencode/probe-parser ./review/repros/cross-cutting/probe_parser
( ulimit -v 2000000; /tmp/opencode/probe-parser 200000 paren )
```

**Verification result: confirmed (runnable script exits 1; parser process exits 2).** Output:

```
runtime: out of memory: cannot allocate 536870912-byte block (276463616 in use)
fatal error: out of memory
...
BUG: parser exhausted the process with fatal OOM/stack failure instead of reporting a diagnostic
```

The stack repeats `parseParenOrSequence → parseBase → parsePrimary → parseUnary →
parseBinary → parseConditional → ParseExpression → parseSequenceElements →
parseParenOrSequence` (1.3M elided frames). `package`/`block` modes recurse through nested
package/definition bodies similarly. (Go's `encoding/xml` decoder used by MTIP/XMI is protected
by its own max-depth check, so this is specific to the custom parser.)

**Suggested fix direction.** Add an explicit recursion-depth counter (e.g. `p.exprDepth`/
`p.memberDepth` with `const maxParseDepth = ...`) checked at recursive entry points, emitting a
bounded diagnostic and returning an `ErrorNode`/stopping descent once exceeded, with the same
for parser body/statement recursion. Add negative tests asserting deep input yields a normal
diagnostic and bounded stack/memory; fuzz/guard test at the RPC boundary.

---

### 3. High — Confirmed: MCP serves a single shared runtime service to all principals, leaking Instantiate-held objects (and mutable model runtime state) across tenants

**Locations:**
- `internal/frontend/mcp/server.go:160-178` (one `sysmlgrpc.Service` is built for the whole server, `s.runtime`)
- `internal/frontend/mcp/server.go:218-233` (`build` registers the runtime group over the same `s.runtime` for every tenant's protocol server; `s.sessions` is already keyed by owner, `t.lsp` is per tenant)
- `internal/frontend/mcp/server.go:262-319` (per-principal tenant only isolates the LSP workspace `t.lsp`)
- `internal/frontend/grpc/objects.go:66-119` (`heldObjects` is stored on `CachedModel.objects`, keyed only by model identity)
- `internal/frontend/grpc/service.go:1447-1509` (`Instantiate` puts objects into `held`, the held population; `RunDocumentQuery`, `Query`, `InstancePaths`, `Verify*` bind/read them)
- `internal/frontend/grpc/cache.go:348-430` / `service.go:1071-1187` (model cache is content-addressed only; no principal dimension)
- `internal/frontend/mcp/runtimetools/runtime.go:95-98, 337-338` ("The service keeps the object for the model"; `instantiate` is the tool that writes it)

**Description.** In HTTP mode with multiple authenticated principals (OIDC/API keys), each
principal gets an isolated LSP workspace and session namespace, but all of them use the single
`*sysmlgrpc.Service` created at server startup. Its cache is keyed only by document content and
name, and each cached model has a single mutable `CachedModel.objects` (`heldObjects`) with the
objects created by `Instantiate`, plus event records (`maxHeldEvents`) and the runtime context.
The same tree content (e.g. a workspace file under the shared `-root`) yields the same model hash
for every principal, so principal B can call runtime tools (`instance_paths`, `run_document_query`,
`verify_*`, etc.) with that hash/path and observe or bind the objects principal A instantiated;
B's own `Instantiate` of the same symbol can also displace A's named object in the shared
population. This violates the multi-tenant isolation rule (mutable session-like state keyed by
model content rather than principal) and the existing `TestTwoPrincipalsDoNotShareOpenBuffers`
only covers the LSP workspace buffers.

**Reproduction/Evidence.** Runnable program:
`go run ./review/repros/cross-cutting/repro_mcp_runtime_isolation` (source in that directory).
It builds a fresh temp workspace, starts MCP HTTP with two authenticated API-key principals
(`alice`, `bob`, both read+execute), has Alice call `instantiate` on `Demo::sedan`, then has
Bob (who never instantiated anything) call `instance_paths` with
`object: {"path":"Demo::sedan"}`.

**Verification result: confirmed (runnable program exits 1).** Output:

```
alice instantiate: model 546de7766c0a547d46ecdfd8345df233b257b2fb119a2c67a21a6f6e295b5e4b
bob instance_paths (never instantiated) saw:
model 546de7766c0a547d46ecdfd8345df233b257b2fb119a2c67a21a6f6e295b5e4b
Demo::sedan

BUG: two authenticated MCP principals share the runtime Service's held objects (cross-tenant state leak)
```

Bob was answered with Alice's held object. By code inspection the same shared cache also makes
a model's `modelHash` usable by any principal holding it, and one principal's `maxHeldObjects`
usage can exhaust/restrain another's operations on the same cached model.

**Suggested fix direction.** Make runtime state principal-scoped too: either construct a
`*sysmlgrpc.Service` per tenant (like `t.lsp`), or key the cache/lineage/held-object tables by
`guard.Principal.ID` (for the operator/local principal, one shared scope as today). At minimum,
held objects, event history, and cache lookups must not cross principal IDs. Add a
two-principal runtime isolation test (instantiate as A, then `instance_paths`/`run_document_query`
as B must not see A's object; B's instantiate must not displace A's).

---

### 4. Medium — Confirmed: MCP session manager and per-principal workspace map are unbounded by lifetime/eviction, allowing memory exhaustion and permanent lockout

**Locations:**
- `internal/frontend/mcp/sessiontools/manager.go:26-30, 69-99, 119-140` (`sessions` is a plain unbounded map; `OpenIn` only rejects a duplicate name, no total/per-owner cap, no idle timeout)
- `internal/frontend/mcp/sessiontools/sessiontools.go:209-240` (`session_open` exposes `OpenIn` to any caller with the `sysml:session` scope; names are arbitrary)
- `internal/frontend/mcp/server.go:128-130, 270-284` (`MaxPrincipalWorkspaces = 32`; a tenant is never removed or evicted except on `Close`/failed build; the comment says "refused until the server restarts")
- `internal/frontend/mcp/service.go:128-146`/`http.go:43-45` (idle timeout applies to MCP protocol sessions, not to REPL sessions in `Manager` or tenant workspaces)
- `internal/frontend/mcp/server.go:356-359` only `Close` clears tenants

**Description.** An authenticated client can call `session_open` with fresh names indefinitely;
each session holds a REPL session (workspace, runtime context, possibly loaded model/instances)
until explicitly closed or the server exits. There is no count bound, no idle-expiry/reaper, and
no memory budget. Separately, the 32-principal workspace map never releases a principal after
its sessions end, so 32 distinct authenticated principals (or a client that causes 32 tenant
builds) permanently exhausts capacity for every later principal until a restart. Both are
server-side resource-bound gaps under AGENTS §11.2/§11.3 ("Bound ... sessions"; "caches in
long-lived processes need eviction").

**Reproduction/Evidence.** Runnable program:
`go run ./review/repros/cross-cutting/repro_mcp_limits` (source in that directory). It opens
128 named REPL sessions for one owner through `sessiontools.Manager.OpenIn` (the path
`session_open` uses), then starts MCP HTTP with principals `user0`..`user32`, connects and
closes 32 of them, and attempts a fresh 33rd principal.

**Verification result: confirmed (runnable program exits 1).** Output:

```
opened 128 named REPL sessions for one owner with no refusal (no count or idle bound)
33rd principal after all 32 closed: calling "initialize": sending "initialize": Bad Request
BUG: session manager has no bound, and the 32-principal workspace map is never released/evicted
```

No refusal/cap occurred for the 128 sessions; after every earlier client closed, the 33rd
principal was still refused because the tenant workspace map is never evicted until process
exit. Existing tests exercise the 32 bound refusal (`workspace_isolation_test.go:178-185`) but
no eviction/reuse path and no session-count bound.

**Suggested fix direction.** Add per-owner and/or global session caps with typed
`RESOURCE_EXHAUSTED` refusal, an idle TTL/reaper for REPL sessions (closing sessions through
`Close` to release runtime/model state), and either an LRU eviction or close-driven release for
tenant workspaces (or document the bound as a strict fixed-size service if intended). Keep the
session manager's owner keying.

---

### 5. Medium — Confirmed: external-tool invocations have unbounded output capture and/or no cancellation/deadline on server-reachable rendering paths

**Locations:**
- `internal/doc/docpdf/converter.go:224-235` (`toolRun.run`: `context.WithTimeout(context.Background(), 5m)` ignores caller cancellation; `var stderr strings.Builder` unbounded; no `cmd.WaitDelay`/process group)
- `internal/doc/docpdf/plantuml.go:39-55` (`run.stdout = &svg` captures unbounded PlantUML SVG in a `bytes.Buffer`; the process gets the same background context)
- `internal/ir/view/layout/locate.go:35-45` (`exec.Command(path, "-V").CombinedOutput()` with no context/timeout and unbounded combined output)
- `internal/ir/view/layout/place_native.go:13-22` (`layout.Place`: `exec.Command` with no context or timeout; unbounded `stdout`/`stderr` `bytes.Buffer`); called from `internal/ir/view/dot_ortho.go:84-100` during view rendering (`RenderView`, document rendering, LSP/MCP view tools)
- `internal/translate/codegen/build.go:106-136` (`exec.Command` with no timeout/context; unbounded `stderr` `bytes.Buffer`; CLI `-compile`)

**Description.** Several external-process boundaries still copy all stderr/stdout into an
unbounded in-memory buffer or block without a caller context/deadline. A tool that emits large
diagnostics or a model-driven diagram whose renderer loops/slowly emits output can exhaust the
server process or hold an HTTP/LSP request past cancellation; `layout.Place` is reached on
request paths that otherwise propagate context. `internal/exec/analysis` and FMI already use
`BoundedBuffer`; these paths do not.

**Reproduction/Evidence.** Runnable program for the `layout.Place` path:
`go run ./review/repros/cross-cutting/repro_layout_tool` (source in that directory). It creates
fake `dot` executables: one writes 32 MiB to stderr and exits 1; another sleeps 1.5 s. It calls
`layout.Place` on each.

**Verification result: confirmed for `layout.Place` (runnable program exits 1).** Output:

```
layout.Place captured stderr bytes with no bound: 33554432 (expected <= a bounded tail)
layout.Place blocked 1.5s on slow tool; API takes no context and cannot cancel it
BUG: layout.Place has unbounded stderr capture and no cancellation/deadline
```

The sibling `docpdf` and `codegen` locations cannot be invoked in a standalone program without
constructing an evaluated `docir.Document` / a compiled codegen `Program`; they are verified by
exact deterministic source evidence (run these commands from the repo root):

```sh
nl -ba internal/doc/docpdf/converter.go | sed -n '224,236p'
# 225: ctx, cancel := context.WithTimeout(context.Background(), toolTimeout)
# 233: var stderr strings.Builder
# 235: cmd.Run()  (no WaitDelay/process group)
nl -ba internal/doc/docpdf/plantuml.go | sed -n '39,55p'
# 40: var svg bytes.Buffer  (unbounded stdout capture)
nl -ba internal/translate/codegen/build.go | sed -n '106,136p'
# 106/129: exec.Command(...) with no context/timeout; 132: var stderr bytes.Buffer
```

**Suggested fix direction.** Thread the caller's `context.Context` into `docpdf`/layout/codegen
APIs (or add configurable deadlines), cap captured stdout/stderr with a bounded/rotating buffer
(like `analysis.BoundedBuffer`) and set `cmd.WaitDelay` + process group cleanup; for `layout.Place`
and `Version` use `exec.CommandContext` with a bound. Apply the same bound to the PlantUML
stdout buffer.

---

### 6. Low/Medium — Confirmed: analysis tool and FMI subprocesses are not put in their own process group, unlike the external-engine session path

**Locations:**
- `internal/exec/analysis/tool.go:283-293` (`toolEngine.invoke`: `exec.CommandContext` + `cmd.WaitDelay` but no `ownProcessGroup`/`killProcessGroup`)
- `internal/exec/fmi/engine.go:386-405` (`engine.invoke`: same)
- Contrast `internal/exec/analysis/session_unix.go:12-24` + `internal/exec/analysis/session.go:345-348, 876-890` (`startSession` calls `ownProcessGroup(s.cmd)` and `kill` calls `killProcessGroup(s.cmd)`, killing the whole group)
- `internal/doc/docpdf/converter.go:227-235` and `internal/ir/view/layout/place_native.go:15` also lack process-group handling

**Description.** `exec.CommandContext` kills only the direct child on cancellation/timeout.
A manifest tool or FMI runner that spawns grandchildren (common for interpreter/VM launchers,
shells, or helper daemons) can leave those descendants running after the call returns or is
timed out, still holding inherited resources/files or continuing CPU work. The engine-session
path already solved this with `Setpgid` and `Kill(-pgid)`; the one-shot tool/FMI/docpdf paths
do not. `cmd.WaitDelay` bounds wait-for-pipes but does not terminate surviving descendants.

**Reproduction/Evidence.** Runnable program:
`go run ./review/repros/cross-cutting/repro_process_group` (source in that directory). It
registers a manifest tool through `analysis.NewTool` whose script spawns `sleep 30 &`, records
the child PID, then waits; it sets `OPENSYSML_TOOL_TIMEOUT=500ms` and calls `Engine.Run`.

**Verification result: confirmed (runnable program exits 1).** Output:

```
Run returned after 1.5s with error: tool 'Forker': timeout: /tmp/.../forker did not answer within 500ms (OPENSYSML_TOOL_TIMEOUT)
child pid <pid> still alive after tool timeout/cancel: true
BUG: one-shot tool timeout killed only the direct child; grandchild survived in the shared process group
```

`session.go` has `ownProcessGroup`/`killProcessGroup` helpers available in the same package as
`tool.go`, while `tool.go` and `fmi/engine.go` do not use them. (The repro program kills the
orphan it found before exiting.)

**Suggested fix direction.** Share the process-group helper across `analysis/tool.go`,
`fmi/engine.go` and the docpdf/layout tool runner: set `Setpgid` on start (Unix) and kill the
group on timeout/cancel/cleanup, with platform fallbacks matching `session_nogroup.go`.

---

### 7. Low — Confirmed: public workspace name accessors return map order, making LSP/MCP serialized outputs nondeterministic

**Locations:**
- `internal/workspace/model/workspace.go:459-468` (`OpenNames`: range over `w.open` map, unsorted)
- `internal/workspace/model/workspace.go:913-922` (`DocumentNames`: range over `w.docs` map, unsorted; `names_test.go` itself sorts the result before asserting)
- `internal/frontend/lsp/symbols.go:74-91` (`workspace/symbol` appends symbols in `DocumentNames()` order; returned to client as serialized `SymbolInformation` list)
- `internal/frontend/mcp/lsptools/lsptools.go:367-376` (`WorkspaceInfo.Documents` is sorted, but `info.Open = h.Workspace.OpenNames()` is serialized unsorted)
- Also `internal/frontend/repl/session.go:822-826, 1500-1502` removes documents in map order (less observable, but order-dependent side effects are not guaranteed)

**Description.** The two exported accessors do not document or provide ordering, and callers
in LSP/MCP serialize their raw slice. Map iteration order is randomized per call, so the same
workspace can produce `workspace/symbol` results (and `workspace_info.open`) in different orders
across identical requests/runs, violating the determinism rule for ordered diagnostic/query
output (most sibling accessors in the same package explicitly sort, e.g.
`sortedDocNamesLocked` and `otherDocumentNamesLocked`).

**Reproduction/Evidence.** Runnable program:
`go run ./review/repros/cross-cutting/repro_workspace_names` (source in that directory). It
opens five documents and compares repeated `DocumentNames()` and `OpenNames()` calls for
identical workspace state.

**Verification result: confirmed (runnable program exits 1; exact orders vary per run).**
Output:

```
DocumentNames order changed between identical calls:
  a.sysml,b.sysml,c.sysml,d.sysml,e.sysml
  e.sysml,a.sysml,b.sysml,c.sysml,d.sysml
OpenNames order changed between identical calls:
  ...
BUG: Workspace.DocumentNames/OpenNames return randomized map order (public API used directly in LSP/MCP responses)
```

`internal/workspace/model/names_test.go:13-17` calls `sort.Strings(got)` to get the expected
order, corroborating the unordered contract.

**Suggested fix direction.** Sort names in both accessors (or add sorted variants) and/or sort
at response construction (`lsp.Symbols`, MCP `WorkspaceInfo`), and lock order with a test that
calls each accessor repeatedly without sorting.

---

## Coverage summary

Reviewed production Go across:
- `internal/syntax/{parser,lexer,ast,pack,format,source,diag}`
- `internal/semantic/{symbols,resolve,semantics,identity,naming}`
- `internal/ir/{lower,queryplan,docplan,docplan/markup,view,view/layout,view/route}`
- `internal/check/{passes,edit,workspace}`
- `internal/exec/{runtime,analysis,fmi,solve,smt,engines,sweep,objref}`
- `internal/translate/{rdf,export,xmi,sysmlv1,migrate,convert,codegen,interop,fmi,mtip,deferred}`
- `internal/doc/{queryexec,docir,docrender,docset,docpdf}`
- `internal/workspace/{model,libs,project,envvar}`
- `internal/frontend/{grpc,mcp,lsp,repl,jupyter,guard,jsonrpc,stdiorpc,report,usage,engine,core,symbolfacts,protoconv}`
- `cmd/*` (sysml, sysml-grpc, sysml-mcp, LSP/engine/core/syntax/jupyter wrappers), `tools/` subprocess/census wrappers

Searched patterns included: `exec.Command`/`exec.CommandContext` and process-group usage;
`io.ReadAll`/`LimitReader`/buffers; HTTP server/body/header/timeouts and auth ordering; `os.OpenFile`/temp
creation/cleanup/`EvalSymlinks`/`os.Root`; map iteration/sorts (`slices.Sorted`, `sort.Slice` tie
comparators); context cancellation (`context.Background`, `WithoutCancel`); decompression/XML depth;
the `imagefile` SVG sanitizer and document HTML/Markdown/AsciiDoc inert checks; Turtle/XML/JSON
escaping and path derivation; cache/session/tenant lifetime and eviction; token comparisons and
OIDC/introspection limits; symlink/path confinement in `toolkit.Root` and `grpc.fileRoot`.

Commands run (all verified during this follow-up; each exits non-zero on the defect as shown
in its finding):
- `review/repros/cross-cutting/repro_grpc_unbounded_body.sh`
- `review/repros/cross-cutting/repro_parser_depth.sh` (and direct `probe_parser` runs with
  `paren`/`package`/`block` modes)
- `go run ./review/repros/cross-cutting/repro_mcp_runtime_isolation`
- `go run ./review/repros/cross-cutting/repro_mcp_limits`
- `go run ./review/repros/cross-cutting/repro_layout_tool`
- `go run ./review/repros/cross-cutting/repro_process_group`
- `go run ./review/repros/cross-cutting/repro_workspace_names`
- `go build -o /tmp/opencode/sysml-grpc ./cmd/sysml-grpc`
- temporary `go test` probe for Turtle prefix injection (see overlap note); `go run` MTIP
  depth probe (Go's XML decoder rejected the nesting with `exceeded max depth`; not a finding).

All temporary test/helper files were removed; only the files under
`review/repros/cross-cutting/` remain.

## Positive observations

- `toolkit.Root` and `grpc.fileRoot` do careful spelling + symlink + root-handle confinement
  (`os.OpenRoot`, atomic temp+rename, link-hop caps), and `project` archive reads bound entry
  count/size/cumulative bytes with `normalizeMemberPath` rejecting absolute/`..`/drive paths.
- MCP HTTP has bearer/origin/TLS/loopback guards, `-max-body-bytes` (4 MiB default), idle
  session timeout, stdout/stderr caps in runtime tools/analysis/FMI, and context-disconnect
  binding for POSTs. LSP workspace scans cap file size (8 MiB) and follow only in-root symlinks.
  stdio/jsonrpc framing caps header/body bytes and in-flight calls.
- Guard token checks use `subtle.ConstantTimeCompare`; API-key records store only SHA-256 hashes
  and are re-read with locking/atomic replace; OIDC pins asymmetric signing algorithms and
  requires non-empty subject/expiry/audience; sysmlapi redirects constrain bearer tokens to the
  configured https host.
- `imagefile.CheckStaticSVG` and `docrender`'s inert-markup check cover script/foreignObject/
  external href/CSS escape/CSS url/event-handler cases; `docrender` escapes prose/attributes and
  validates stylesheets/math/diagram markup. RDF `escapeIRI`/`escapeShort` correctly escape
  term IRIs/literals (except the prefix namespace path noted in overlap).
- Most caches have explicit bounds/eviction (`libs.Cache` age/size prune, gRPC model LRU,
  lineage LRU, per-model held objects/events, MCP principal workspace bound) and analysis workers
  are bounded by `Jobs`.

## Overlap with other reviewers (not duplicated as findings here)

- `internal/translate/rdf/turtle_write.go:24-32` writes prefix labels/namespaces raw, letting
  `\u003E`/`\u000A` escapes decoded by `ParseTurtle` inject Turtle statements; I independently
  reproduced this, and the translate reviewer already owns it
  (`review/repros/translate/turtle_prefix_escape_test.go`, `turtle_lang_injection_test.go`).
- `internal/frontend/mcp/sessiontools/manager.go` Close/Use race, non-cancelable `Use`, replay
  path confinement, and cwd-relative `repl_command` paths are owned by the frontend-cli
  reviewer; finding 4 above is only the unbounded session/tenant-lifetime resource gap.
- `sysml-engine`/`core` context cancellation (`internal/frontend/engine`, `core`) is also
  covered by frontend-cli; gRPC service cancellation gaps are in frontend-proto probes.
