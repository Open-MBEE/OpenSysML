# Review: Protocol servers (`internal/frontend/{lsp,grpc,protoconv}`, `cmd/sysml-lsp`)

Scope: LSP server, gRPC/Connect service and protobuf conversion, `cmd/sysml-lsp`,
`tests/grpc`, gRPC/LSP robustness tests. Read-only review; no tracked files were
modified. All reproducers are under `review/repros/frontend-proto/` (see its
`README.md` for the test-to-finding map and exact commands).

Every reproduction below was executed from the repository root on this tree. The
intentionally failing tests/scripts report the current wrong behavior; the baseline
frontend package tests pass.

---

### 1. High (suspected): Shared `SymbolContext` is used without its lock during metaobject conversion / element-property reads

**What:** `CachedModel.SymbolContext()` is a shared, memoizing `Resolver`/`Semantics`
context that requires callers to hold `Context.Lock()` (`internal/frontend/symbolfacts/facts.go:46-61`).
Two paths bypass that lock: `protoconv`'s `ElementIdentities` callbacks
(`ElementIdentity`/`ResolveElement`) and `elementReader.address`.
**Where:**
- `internal/frontend/grpc/element_properties.go:408` — `r.model.SymbolContext().Identity(sym)` (holds `r.mu`, not `sc.mu`).
- `internal/frontend/grpc/capability_response.go:50,64`, `service.go:1584`, `verify.go:713`, `analysis.go:417`, `check.go:95`, `runs.go:137`, `sweep.go:235`, `session.go:820` pass the shared `cached.SymbolContext()` as `protoconv.ElementIdentities` without `sc.Lock()`.
- Callback bodies with no lock: `internal/frontend/symbolfacts/element_identity.go:28-69`, `positional.go:151-178`; these call `Semantics.PositionallyNamed`/`EffectiveNamed`/`ReflectiveElements` or `Resolver.ResolveGlobal`.
- Lock contract: `internal/frontend/symbolfacts/facts.go:46-61`; correct users: `facts.go:152`, `cache.go:269-343`, `query.go:136`, `importdata.go:120`.

**Impact:** Concurrent gRPC requests share the same `CachedModel.SymbolContext`. A value carrying a `Metaobject` arm (unnamed `...@N`, or a root identity containing `_` that reaches `formElements`) invokes the shared semantic memo maps while another request holds `sc.Lock()` and mutates them (e.g. `GetSymbol`/conversion). Go's runtime treats a concurrent map read/write as a fatal error, so this can crash the service or corrupt memo state rather than merely return a wrong answer. `GetElementProperties` has the same unlocked access for elements with no ID in `r.ids`.

**Why it matters:** The multi-request gRPC service has no per-request copy of the symbol context; the lock is the only thing preventing data races on the shared resolver/semantics.

**Reproduction / Evidence:**
1. Deterministic static evidence (works without a race detector):
   ```bash
   python3 review/repros/frontend-proto/static_finding1_symbolcontext.py; echo exit=$?
   ```
   Observed (excerpt):
   ```
   == Protoconv callback implementations not taking sc.Lock ==
   internal/frontend/symbolfacts:28: func (sc *Context) ElementIdentity(sym *symbols.Symbol) string {
     has sc.Lock in following lines: False
   internal/frontend/symbolfacts:55: func (sc *Context) ResolveElement(id string, sem *semantics.Model) []*symbols.Symbol {
     has sc.Lock in following lines: False
   ...
   internal/frontend/grpc/element_properties.go:408: id = r.model.SymbolContext().Identity(sym)
   internal/frontend/grpc/capability_response.go:50: out := protoconv.ValueToProtoWith(rt, value, cached.Index, cached.SymbolContext())
   ... (10 sites)
   FAIL/FINDINGS: 10 unprotected shared SymbolContext use(s) found
   exit=1
   ```
2. Dynamic stress probe: `review/repros/frontend-proto/race_probe_test.go`
   (`TestConcurrentMetaobjectAndLookupRace`) runs `Evaluate("M::features")`
   (unnamed metaobjects) concurrently with `GetSymbol`.
   ```bash
   go test -count=1 -v ./review/repros/frontend-proto -run TestConcurrentMetaobjectAndLookupRace
   ```
   Non-race run passes; the race detector is the verifier:
   ```bash
   go test -race -pgo=off -count=1 ./review/repros/frontend-proto -run TestConcurrentMetaobjectAndLookupRace
   ```
   **Verification result:** `-race` is genuinely unavailable in this container
   (Go 1.27.5 linux/amd64, gcc 16.2.1): the link fails with
   `relocation target __tsan_malloc not defined` / `__tsan_free not defined` ...
   `too many errors`. Therefore this finding is marked **suspected**; on a
   race-capable toolchain the probe is expected to report a data race on the
   shared `Semantics` maps. Static script verified exit 1 with 10 sites.

---

### 2. Medium (confirmed): Several gRPC RPCs ignore request cancellation, and context-free lock waits cannot be cancelled

**What:** A request whose context is already cancelled still performs work and
returns a normal success response in several handlers; other long operations check
`ctx` only after doing their main work; population/context mutex waits ignore
deadlines.
**Where:**
- `internal/frontend/grpc/service.go:1329` (`Evaluate`), `:1188` (`GetSymbol`), `:1220` (`GetDiagnostics`) — no `ctx.Err()` check at all.
- `internal/frontend/grpc/edit.go:30` (`ApplyEdits`) — no `ctx.Err()` check at all.
- `internal/frontend/grpc/engines.go:48` (`ListEngines(_ context.Context, ...)` ignores ctx; `Probed()` starts external processes without a deadline).
- `internal/frontend/grpc/selfcheck.go:19-58` — runs `selfcheck.Run` before `ctx.Err()` at `:56`.
- `internal/frontend/grpc/element_properties.go:26-55` — checks only before/after `elementReader` construction and `elementProperties`; property evaluation is not interruptible.
- `internal/frontend/grpc/export_graphs.go:18-56` — `GraphsOf` runs before `ctx.Err()` at `:36`.
- `internal/frontend/grpc/objects.go:124-127` (`heldObjects.lock` calls plain `h.mu.Lock()`) and `internal/frontend/symbolfacts/facts.go:48` (`Context.Lock` plain `sc.mu.Lock()`). Seven `held.lock(ctx)` call sites (`docquery.go:58,222`, `instancepaths.go:33`, `query.go:131`, `service.go:1470`, `verify.go:100,592`) acquire before/among cancellation checks.

**Impact:** A client that cancels or times out still burns CPU/memory, may run external engine probes, and receives a result as if the call succeeded instead of `CANCELED`/`DEADLINE_EXCEEDED`. A request waiting for `heldObjects.mu` or `SymbolContext.mu` cannot stop when its deadline expires if another request holds the lock for a long run. `ListEngines(probe=true)` may block for the full external-process probe regardless of cancellation.
**Why it matters:** Cancellation/deadlines must cross every protocol boundary; the project's existing cancellation tests (`cancellation_test.go`, `cancellation_objects_test.go`, `cancellation_query_test.go`) establish that callers who go away must fail the call and not receive partial/success answers.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run 'TestCanceled|TestImportData'
```
Observed (for finding 2's success-on-cancel tests):
```
pre-canceled Evaluate returned response result:{int_value:2}, want cancellation error
pre-canceled GetSymbol returned symbol P::A, want cancellation error
pre-canceled GetDiagnostics returned 0 diagnostics, want cancellation error
pre-canceled ApplyEdits returned success, want cancellation error
pre-canceled ListEngines returned 7 engines, want cancellation error
```
Static evidence for the non-cancellable lock-wait subclaim:
```bash
python3 review/repros/frontend-proto/static_finding2_lockwaits.py; echo exit=$?
```
Observed:
```
== internal/frontend/grpc/objects.go:124 ==
func (h *heldObjects) lock(ctx context.Context) func() {
	h.mu.Lock()
...
WRONG: plain mutex lock; a waiting cancelled request cannot stop
== internal/frontend/symbolfacts/facts.go:48 ==
func (sc *Context) Lock() func() {
	sc.mu.Lock()
...
WRONG: plain mutex lock; a waiting cancelled request cannot stop
held.lock(ctx) call sites in internal/frontend/grpc: ... (7 sites)
FAIL/FINDINGS: 2 non-context-aware lock(s) found
exit=1
```
**Verification result:** All five Go cancellation probes executed and failed as expected; static lock-wait script executed and exited 1.

**Suggested fix:** Check `ctx.Err()` at handler entry and on long loops/phases, return `ctx.Err()` (Connect maps it) rather than a response; thread `ctx` into `ListEngines` probing, `SelfCheck`, `ExportGraphs`, and `GetElementProperties` evaluation; replace plain mutex waits around `heldObjects` and shared `SymbolContext` with context-aware semaphores (`select` on `ctx.Done()`) or bounded critical sections that check `ctx` before/after.

---

### 3. Medium (confirmed): Deadline-exceeded errors are mis-mapped to `CodeCanceled`

**What:** `ImportData` and `SelfCheck` convert any `ctx.Err()` into `statusError(connect.CodeCanceled, err.Error())`, losing the deadline classification and cause.
**Where:** `internal/frontend/grpc/importdata.go:48-50`; `internal/frontend/grpc/selfcheck.go:56-58`.
**Impact:** A caller whose deadline expired receives `CANCELED` instead of `DEADLINE_EXCEEDED`; `errors.Is(err, context.DeadlineExceeded)` is false, so retry/deadline policies misclassify the failure. Other paths (`session.go:104-109` `endedStatus`, and raw `ctx.Err()`) map deadline and cancellation correctly.
**Why it matters:** gRPC status codes are part of the wire contract; deadline vs cancellation is semantically different for clients.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run 'TestImportDataDeadlineMapsToCanceled|TestSelfCheckDeadlineMapsToCanceled'
```
Observed:
```
deadline error: code=canceled err=canceled: context deadline exceeded
deadline error code = canceled, want DeadlineExceeded (... errors.Is(DeadlineExceeded)=false)
SelfCheck deadline error: code=canceled err=canceled: context deadline exceeded
SelfCheck deadline error code = canceled, want DeadlineExceeded (...)
```
**Verification result:** Both reproducers executed and failed as expected.

**Suggested fix:** Return `ctx.Err()` or a shared helper that maps `context.DeadlineExceeded` → `CodeDeadlineExceeded` and `context.Canceled` → `CodeCanceled` while preserving the cause (as `Session.endedStatus` does).

---

### 4. Medium (confirmed): Coordinate-frame object IDs are not renumbered across sweep/run rows, and frame objects are omitted from `instances`

**What:** `rowIDs.value` shifts object references in `Value` arms only for `Value_InstanceId` and `Value_Function.SelfId`; `CoordinateFrame.instance_id` and `CoordinateTransformation.instance_id` (and nested source/target frames) are left unchanged, and `namedInstances` does not traverse frame values to add their runtime objects to the response's `instances`.
**Where:**
- `internal/frontend/grpc/sweep.go:330-381` (`rowIDs.row`, `rowIDs.value`; `rowIDs.value` switch at `:370-379`).
- `internal/frontend/protoconv/convert.go:821` (`NestedValues` returns child values, not frame/transformation object IDs).
- `internal/frontend/grpc/analysis.go:315-348` (`namedInstances` handles only `Object`, `Function`, `Sequence`, `Set`, `Array`).

**Impact:** Each sweep/run row executes in its own runtime whose IDs restart at 1; `rowIDs` exists so each row's references resolve to that row's objects (`sweep.go:325-329`). A row whose output contains a coordinate frame (read from a subject's feature) reports an `instance_id` that is not in `RunSweepResponse.instances`; row 1 repeats row 0's frame `instance_id`, so clients resolving IDs bind the wrong row's object. The same gap affects `RunRuns` and any `RunAnalysis`/`ValidateInstance` graph carrying frames.
**Why it matters:** `instance_id` is the reference by which clients inspect objects; a stale/duplicate ID silently points at a different object, and `coordinate_frame_values` is an advertised capability.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestRunSweepRenumbersCoordinateFrameInstanceID
```
Model: `Vehicle.body : CoordinateFrame`, `analysis def Move { subject v : Vehicle; in x : Real; return : CoordinateFrame = v.body; }`, swept over two rows. Observed:
```
row 0 frame datum instance_id=2 reported instances=[1 3 4 6]
row 0 frame instance_id=2 does not resolve in response.instances [1 3 4 6]
row 1 frame datum instance_id=2 reported instances=[1 3 4 6]
row 1 frame instance_id=2 does not resolve in response.instances [1 3 4 6]
row 1 reuses frame instance_id=2 from an earlier row's context
```
**Verification result:** Reproducer executed and failed as expected. (A temporary package-internal unit probe also confirmed `rowIDs{shift:10}.value(CoordinateFrame{InstanceId:1})` leaves `InstanceId == 1`; it was removed after checking and is not needed to reproduce via the sweep above.)

**Suggested fix:** Add one shared walker over every `Value` arm carrying an object identity (including `CoordinateFrame`, `CoordinateTransformation`, nested source/target frames, and any frame-step object IDs) and use it for both `rowIDs.value` and `namedInstances`/graph root collection; add a completeness test enumerating ID-bearing proto fields.

---

### 5. Medium (confirmed): LSP custom handlers cannot be cancelled and block the serialized queue

**What:** `$/cancelRequest` cancels the JSON-RPC request context, but custom LSP handlers do not accept or check `ctx`; `inOrder` serializes handlers and `answerCancelled` only converts a *successful* result to `RequestCancelled` after the handler has already run.
**Where:**
- `internal/frontend/lsp/server.go:181-205` (`inOrder`; `answerCancelled` at `:210-218` only rewrites `err == nil`).
- Handlers without `ctx`: `render.go:355-379,409` (`renderHandler` → `s.Render(params)`), `importdiagram.go:64-79` (`ImportDiagram`), `modeledit.go:229-250` (`ApplyModelEdit`), `debug.go:285-328,331,648,766` (`DebugStart/Step/Continue/...`), `related.go:70,86`, `document.go:50,63`, `stdlib.go:33`.
- `importdiagram.go:79-95` blocks synchronously in `os.ReadFile(params.Path)`.

**Impact:** A cancelled long render/debug/import keeps running; because `inOrder` runs one handler at a time, all later requests (including `shutdown`) wait behind it. If the cancelled handler returns an error, the client receives the handler's error (e.g. code 0, `"not a draw.io file..."`) instead of `-32800` `RequestCancelled`.
**Why it matters:** LSP clients rely on `$/cancelRequest` to stop stale work and keep the server responsive; a hung/uncancelled handler blocks the whole request queue.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestCancelRequestDoesNotStopCustomHandler
```
The test opens a document, sends `opensysml/importDiagram` with a FIFO path (blocking `os.ReadFile`), sends `$/cancelRequest` for it, then sends `opensysml/documents`. Observed:
```
a cancelled opensysml/importDiagram kept running and blocked the next request
cancelled importDiagram reply after unblock: map[error:map[code:0 message:not a draw.io file: the file is empty] id:2 jsonrpc:2.0]
cancelled request error code = 0, want -32800 RequestCancelled (reply ...)
```
**Verification result:** Reproducer executed and failed with both assertions as expected.

**Suggested fix:** Thread `ctx` into custom handler functions and check `ctx.Err()` before/after expensive phases and before blocking I/O (`os.ReadFile` on a request path should be cancellable or bounded); make `answerCancelled` report `RequestCancelled` for any call whose ctx ended unless the handler returned an explicit cancellation error, or have handlers return that error directly.

---

### 6. Medium (confirmed): LSP validation errors use JSON-RPC error code `0` and malformed `%s` wrapping

**What:** Many LSP handlers return plain `fmt.Errorf` errors for invalid client input, and `importDiagram` passes `jsonrpc2.ErrInvalidParams` through `%s` instead of `%w`. The jsonrpc2 library maps uncoded errors to `&Error{Code: 0}` (`jsonrpc2/errors.go:122-146`).
**Where:** `internal/frontend/lsp/rename.go:47-49,194-209` (`validateNewName` plain errors), `importdiagram.go:87,94` (`fmt.Errorf("%s: ...", jsonrpc2.ErrInvalidParams)` — code lost and sentinel text leaks into message), `modeledit.go:254,268,277,356`, `render.go:411-471`, `related.go:89,102`, `debug.go:875` (where not wrapped by `debugInvalid`), and any other bare `fmt.Errorf` in handlers.
**Impact:** Clients receive non-standard JSON-RPC error code `0` instead of `-32602` (InvalidParams) or `-32603` (InternalError); messages like `"JSON-RPC invalid params: path and content are alternatives; give one"` expose the sentinel's generic text. Clients branching on error codes cannot classify bad requests or display proper validation errors.
**Why it matters:** LSP/JSON-RPC defines a small set of error codes; code `0` is undefined and outside both JSON-RPC and LSP server-error ranges.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestLSPInvalidRequestErrorCode
```
Observed:
```
rename invalid newName reply: map[error:map[code:0 message:"bad name" is not a valid identifier] id:2 jsonrpc:2.0]
rename error code = 0, want -32602 InvalidParams
importDiagram invalid params reply: map[error:map[code:0 message:JSON-RPC invalid params: path and content are alternatives; give one] id:4 jsonrpc:2.0]
importDiagram error code = 0, want -32602 InvalidParams
importDiagram error message leaks sentinel text: "JSON-RPC invalid params: path and content are alternatives; give one"
```
**Verification result:** Reproducer executed and failed on both handlers as expected.

**Suggested fix:** Add typed helpers (`invalidParamsf`, `internalErrorf`) that use `jsonrpc2.Errorf`/`fmt.Errorf("%w: ...", jsonrpc2.ErrInvalidParams)` and migrate every validation error path; add a wire-level test asserting standard codes for each handler.

---

### 7. Low (confirmed): Unsupported requests on notebook cells answer `null` success

**What:** When a notebook is open, `cellHandler` intercepts any request whose `textDocument.uri` is a cell URI and routes it to `cellRequest`; unrecognized methods return `nil, nil`, producing a successful `result: null` instead of falling through to `MethodNotFound`.
**Where:** `internal/frontend/lsp/notebook_requests.go:18-41` (`cellHandler`), `:46-110` (`cellRequest`; default return `nil, nil` at `:110`).
**Impact:** Unsupported/unknown cell-targeted requests (`textDocument/foldingRange`, `documentHighlight`, `selectionRange`, `documentLink`, `typeDefinition`, `implementation`, or a typo method) silently appear successful with a null result, hiding method-not-supported errors and differing from the same request on a file URI.
**Why it matters:** A client checking `MethodNotFound` or error handling behaves differently for notebook cells versus files.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestLSPNotebookCellUnsupportedRequestAnswersNull
```
Observed:
```
foldingRange on cell reply: map[id:2 jsonrpc:2.0 result:<nil>]
unsupported request on a notebook cell answered null success instead of an error
```
**Verification result:** Reproducer executed and failed as expected.

**Suggested fix:** Have `cellRequest` return an `ok` flag for unhandled methods so `cellHandler` can fall through to `inner(ctx, req)` (yielding `MethodNotFound`) or return `protocol`/`jsonrpc2.ErrMethodNotFound`.

---

### 8. Low (confirmed): `Value.big_int_value` / `rational_value` accept non-canonical spellings contradicting the wire contract

**What:** `ProtoToBigInteger` and `ProtoToRational` delegate to `semantics.ParseInteger`, which accepts a leading `+` and leading zeros. The proto contract documents `-` only, no `+`, no leading zeros (`api/proto/sysml.proto` comments for `Value.big_int_value` and `Rational`).
**Where:** `internal/frontend/protoconv/convert.go:418-424` (`ProtoToRational`), `:1668-1675` (`ProtoToBigInteger`), `internal/semantic/semantics/integer.go:45-74` (`ParseInteger`/`isIntegerNotation`), `internal/semantic/semantics/rational.go:641-651` (`LowestTermsRational`).
**Impact:** `+7`, `007`, `00` are accepted as big Integer values (and `+1/3`, `1/03`, `01/03` as lowest-terms Rationals), so the server accepts non-canonical wire forms its contract says are invalid; two spellings of the same value yield different wire acceptance.
**Why it matters:** Canonical validation at the serialization boundary is part of the wire contract; lenient parsing can hide client bugs and defeats canonical id/value interoperability.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run 'TestBigIntAcceptsPlusAndLeadingZeros|TestRationalAcceptsPlusAndLeadingZeros'
```
Observed:
```
big_int_value "+7" accepted as ... 7 ..., want ErrBigIntegerNotDecimal
big_int_value "007" accepted as ... 7 ..., want ErrBigIntegerNotDecimal
big_int_value "00" accepted as ... 0 ..., want ErrBigIntegerNotDecimal
Rational +1/3 accepted as ..., want ErrRationalNotLowestTerms
Rational 1/03 accepted as ..., want ErrRationalNotLowestTerms
Rational 01/03 accepted as ..., want ErrRationalNotLowestTerms
```
**Verification result:** Both reproducers executed and failed as expected.

**Suggested fix:** Validate the decimal grammar in `ProtoToBigInteger`/`ProtoToRational` (optional `-`, ASCII digits, `0` allowed but no leading zeros for nonzero values; decide `-0`), or add a strict integer parser for protoconv separate from notation parsing.

---

### 9. Low (confirmed): `(*lsp.Server).Initialize(ctx, nil)` panics

**What:** `Initialize` calls `initializeFolders(params)` before its `if params != nil` guard; `initializeFolders` dereferences `params` at `params.WorkspaceFolders.Get()`.
**Where:** `internal/frontend/lsp/lifecycle.go:13-16`; `internal/frontend/lsp/files.go:79-91` (dereference at `:89`).
**Impact:** JSON-RPC wire dispatch always passes `&params` (non-nil), but `Server`/`Initialize` is an exported Go API also used directly by `internal/frontend/mcp/lsptools`; a direct nil caller crashes the process instead of returning a typed error/tolerating the zero value, contrary to the exported-API nil contract (`AGENTS.md` §11.1). The existing `if params != nil` later in `Initialize` is unreachable for nil input because of the panic.
**Why it matters:** Exported API robustness; direct embedders can trigger it.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestInitializeNilDoesNotPanic
```
Observed:
```
Initialize(ctx, nil) panicked: runtime error: invalid memory address or nil pointer dereference
```
**Verification result:** Reproducer executed and failed as expected.

**Suggested fix:** Make `initializeFolders` return nil for nil `params`, or move the `if params != nil` guard ahead of `s.setFolders(...)` in `Initialize`.

---

### 10. Info/Low (confirmed): LSP debug sessions have no cap or idle lifetime

**What:** `debugService.sessions` is an unbounded map of live sessions; `DebugStart` registers each session without a limit or idle timer. Removal happens only on `DebugStop` (`debug.go:1090-1102`), document edit/invalidation (`:1420`), a send error (`:825`), or `Shutdown` (`:1574-1586`).
**Where:** `internal/frontend/lsp/debug.go:274-282` (`debugService`), `:331-337` + `:434-440` (`DebugStart`/`debugRegister`), `:1090-1102` (`DebugStop`), `:1574-1586` (`debugSessionsEnded`).
**Impact:** A long-lived LSP server retains every started debug runtime (runtime context, executors, rendering nodes, breakpoints, notes) until explicit stop/document change/shutdown. A client that repeatedly starts sessions without stopping them grows memory without bound; no idle timeout releases abandoned sessions.
**Why it matters:** Long-lived language servers must bound caches/session lifetimes; local editor clients are trusted, so severity is Low/Info.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestDebugSessionsAccumulateWithoutBound
```
The test drives a real framed LSP session (`initialize`, `didOpen`, then 16
`opensysml/debug/start` requests without any stop) and verifies every session still
accepts a `step`. Observed:
```
16 of 16 started debug sessions are still live
server holds all 16 debug sessions live simultaneously with no cap or idle expiry
```
**Verification result:** Reproducer executed and failed as expected.

**Suggested fix:** Add a per-server/per-document session cap with eviction/refusal, and an idle timeout that releases abandoned sessions; ensure `Exit`/`Run` teardown also ends sessions.

---

### 11. Info/Low (risk): gRPC cache and held objects are not principal-keyed

**What:** `Service` keys cached models by content hash only and attaches the mutable held-object population to the cached model; request contexts carry an authenticated principal via `guard.WithPrincipal` (`cmd/sysml-grpc/access.go:30-42`), but no handler under `internal/frontend/grpc` reads `guard.PrincipalFrom` to scope state.
**Where:** `internal/frontend/grpc/service.go:530-555` (`cache` field, no principal), `internal/frontend/grpc/cache.go:347-432` (hash-keyed LRU), `internal/frontend/grpc/objects.go:257-310` (`heldObjects` attached to `CachedModel`), `internal/frontend/grpc/evidence`: all RPCs look up by `req.ModelHash` only; `cmd/sysml-grpc/access.go:30-42` sets principal in ctx; no `PrincipalFrom` occurrence under `internal/frontend/grpc`.
**Impact:** The current `sysml-grpc` binary configures a single shared bearer token, so all callers are one principal today. If the service is embedded behind a multi-principal authenticator (e.g. OIDC/API-key chain), two principals parsing identical content receive the same model hash and share the same mutable held objects: principal B can query/step/validate principal A's `Instantiate` objects (and share any future per-model state). This violates the guard layer's documented ownership keying (`guard.Principal.ID`, used by session-backed MCP tools).
**Why it matters:** Multi-tenant safety depends on keying state by principal, not by guessable/content-derived hashes; the principal is already available in ctx but unused.

**Reproduction / Evidence:**
```bash
go test -count=1 -v ./review/repros/frontend-proto -run TestPrincipalsShareCacheAndHeldObjects
```
The test creates two `guard.WithPrincipal` contexts (`alice`, `bob`), parses the same
model with each, instantiates `P::car` as Alice, then calls `InstancePaths` as Bob with
Alice's instance ID. Observed:
```
alice hash=e5427af6... bob hash=e5427af6...
bob read alice's held object #1 via shared cached model: paths=[root:{instance_id:1 symbol_id:"P::car"}]
```
**Verification result:** Reproducer executed and failed as expected under the simulated multi-principal context. (This is a forward-looking isolation risk: the CLI currently has one static-token principal.)

**Suggested fix:** Key the model cache/held-object lineage by `guard.PrincipalFrom(ctx).ID()` (or a per-principal service instance) when authentication is multi-principal, or explicitly enforce/document single-tenant use in the guard/command layer and refuse multi-principal configuration.

---

## Coverage summary

**Examined:**
- All production Go files in `internal/frontend/lsp/` (server/lifecycle/wire/uri/files/sync/diagnostics/posmap/hover/rename/completion/signaturehelp/inlayhint/codeaction/symbols/related/identity/codelens/notebook/notebook_requests/formatting/modeledit/render/debug/importdiagram/stdlib/document/etc.), `internal/frontend/grpc/` (service/session/cache/connect/objects/lineage/libindex/query/docquery/verify/analysis/sweep/runs/record/check/export/edit/importdata/migrate/render_view/export_graphs/element_properties/capability_response/engines/compare/file_root/...), `internal/frontend/protoconv/{convert.go,frame.go}`, `cmd/sysml-lsp/`.
- Relevant proto definitions in `api/proto/sysml.proto` (services, requests/responses, Value/Quantity/Rational/CoordinateFrame/DocumentValue, capabilities) and `internal/frontend/guard` principal context.
- Tests under `tests/grpc/`, gRPC robustness/cancellation/capability tests, LSP wire/notebook/lifecycle/protocol tests, and `internal/workspace/model/workspace.go` locking model.

**Commands run:**
- `go test ./internal/frontend/protoconv ./internal/frontend/grpc ./internal/frontend/lsp ./cmd/sysml-lsp` — PASS (`protoconv` has no test files; grpc ~318s, lsp ~108s, cmd ~9s).
- `go vet ./internal/frontend/lsp ./internal/frontend/grpc ./internal/frontend/protoconv ./cmd/sysml-lsp` — clean.
- `gofmt -l internal/frontend/lsp internal/frontend/grpc internal/frontend/protoconv cmd/sysml-lsp` — empty.
- `go test -count=1 ./review/repros/frontend-proto` — FAILS as intended (16 tests: 15 failing probes + 1 non-race stress probe `TestConcurrentMetaobjectAndLookupRace`, which passes without `-race`); exact assertions and outputs are in each finding and `review/repros/frontend-proto/README.md`.
- `python3 review/repros/frontend-proto/static_finding1_symbolcontext.py` — exit 1 with 10 unprotected call sites.
- `python3 review/repros/frontend-proto/static_finding2_lockwaits.py` — exit 1 with 2 non-context-aware locks and 7 `held.lock(ctx)` call sites.
- `go test -race -pgo=off ...` — could not link in this container (`undefined __tsan_*` relocations), so causing finding 1's race dynamic result is not observable here; static script + race probe provided.

**Positive observations:**
- gRPC request validation is generally thorough across typed arms (shape checks for arrays/vectors/tensors/sets, rational lowest-terms/positive denominator, unit scale/term/commutativity checks, capability gating of value arms and response filters), and most handlers use typed `connect.Code*` statuses.
- `Cache` and `lineages` are bounded LRU caches; `worker` idle pool is bounded by `GOMAXPROCS`; held objects/events have configurable bounds; cancellation is checked in parse/convert/query/eval paths and tested with `cancelAtEveryCheck` and tool-cancel tests.
- LSP lifecycle ordering (shutdown/exit status, notifications after shutdown, queue order) and `endedByExit` are well tested; UTF-16 position mapping, CRLF handling, notebook cell coordinate mapping, and formatting edit invariants have strong tests; JSON-RPC framing uses the library's bounded header reader.
- `fileRoot` confinement uses step-by-step symlink resolution plus `os.OpenRoot`, deleting no existence oracle; no confinement bypass found.
