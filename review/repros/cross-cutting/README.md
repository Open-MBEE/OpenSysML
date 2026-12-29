# Cross-cutting reproducers

Every command runs from the repository root. Each program/script uses only
temporary directories outside the tree (`os.MkdirTemp`/`mktemp`) and cleans up
after itself. The expected outcome is a `BUG:` line and non-zero exit while the
defect is present. All were run against this tree during the review and
produced the outputs shown below.

## Finding 1 — `sysml-grpc` Connect reads/decodes unbounded body before auth

**Run:**
```sh
review/repros/cross-cutting/repro_grpc_unbounded_body.sh
```
Builds a temporary `sysml-grpc`, starts it on loopback with `-token sekrit`,
and POSTs a 64 MiB valid JSON body with **no Authorization header** to
`/sysml.SysMLService/ParseFile`.

**Expected failing output (exit status 1):**
```
refused as expected (no token): HTTP Error 401: Unauthorized
server RSS before: 99232 kB; after 64 MiB unauthenticated body: 365556 kB (delta 266324 kB)
BUG: server read/decoded the unauthenticated 64 MiB body before auth (unbounded request body)
```

## Finding 2 — unbounded recursive-descent parser depth

**Run:**
```sh
review/repros/cross-cutting/repro_parser_depth.sh
# or directly:
go build -o /tmp/opencode/probe-parser ./review/repros/cross-cutting/probe_parser
( ulimit -v 2000000; /tmp/opencode/probe-parser 200000 paren )
```
Input is ~400 KB: `package P { calc def f { return ((((...1...)))); } }`
with 200,000 nested parentheses.

**Expected failing output (exit status 1 wrapper / exit status 2 process):**
```
runtime: out of memory: cannot allocate 536870912-byte block (276463616 in use)
fatal error: out of memory
...
BUG: parser exhausted the process with fatal OOM/stack failure instead of reporting a diagnostic
```
(`probe-parser 50000 paren` also approaches the runtime stack limit; `package`
and `block` modes recurse through nested declaration bodies similarly.)

## Finding 3 — MCP principals share runtime held objects

**Run:**
```sh
go run ./review/repros/cross-cutting/repro_mcp_runtime_isolation
```
Starts an MCP HTTP server over a fresh temp workspace with two authenticated
API-key principals (`alice`, `bob`, each `read`+`execute`). Alice calls
`instantiate` on `Demo::sedan`; Bob, who never instantiated anything, calls
`instance_paths` with `object: {"path":"Demo::sedan"}`.

**Expected failing output (exit status 1):**
```
alice instantiate: model <hash>
bob instance_paths (never instantiated) saw:
model <hash>
Demo::sedan

BUG: two authenticated MCP principals share the runtime Service's held objects (cross-tenant state leak)
```

## Finding 4 — unbounded MCP sessions / never-released tenant workspaces

**Run:**
```sh
go run ./review/repros/cross-cutting/repro_mcp_limits
```
Part 1 opens 128 named REPL sessions for one owner through the same
`sessiontools.Manager.OpenIn` path `session_open` uses and checks for any
refusal/cap. Part 2 connects 32 distinct principals over HTTP, closes all their
sessions, then attempts a 33rd principal.

**Expected failing output (exit status 1):**
```
opened 128 named REPL sessions for one owner with no refusal (no count or idle bound)
33rd principal after all 32 closed: calling "initialize": sending "initialize": Bad Request
BUG: session manager has no bound, and the 32-principal workspace map is never released/evicted
```

## Finding 5 — external-tool unbounded capture and missing cancellation

**Run:**
```sh
go run ./review/repros/cross-cutting/repro_layout_tool
```
The program creates two fake `dot` executables: one writes 32 MiB to stderr and
exits 1; another sleeps 1.5 s. It calls `layout.Place` (whose `dot` invocation
has no context or timeout and whose stderr is an unbounded `bytes.Buffer`).

**Expected failing output (exit status 1):**
```
layout.Place captured stderr bytes with no bound: 33554432 (expected <= a bounded tail)
layout.Place blocked 1.5s on slow tool; API takes no context and cannot cancel it
BUG: layout.Place has unbounded stderr capture and no cancellation/deadline
```

The same pattern in the other locations (not separately executable without a
rendered document / compiled `Program` fixture; verified statically):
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

## Finding 6 — one-shot tool/FMI subprocesses not in a process group

**Run:**
```sh
go run ./review/repros/cross-cutting/repro_process_group
```
Registers a manifest tool through `analysis.NewTool` whose script spawns
`sleep 30 &`, records the child PID, and waits; sets
`OPENSYSML_TOOL_TIMEOUT=500ms`; calls `Engine.Run`. `exec.CommandContext` kills
only the shell on timeout; the grandchild survives.

**Expected failing output (exit status 1):**
```
Run returned after 1.5s with error: tool 'Forker': timeout: /tmp/.../forker did not answer within 500ms (OPENSYSML_TOOL_TIMEOUT)
child pid <pid> still alive after tool timeout/cancel: true
BUG: one-shot tool timeout killed only the direct child; grandchild survived in the shared process group
```
(The program kills the orphan it found before exiting.)

## Finding 7 — public Workspace name accessors return randomized map order

**Run:**
```sh
go run ./review/repros/cross-cutting/repro_workspace_names
```
Opens five documents and compares repeated `DocumentNames()` and `OpenNames()`
calls for identical workspace state.

**Expected failing output (exit status 1; exact order pair varies by run):**
```
DocumentNames order changed between identical calls:
  a.sysml,b.sysml,c.sysml,d.sysml,e.sysml
  e.sysml,a.sysml,b.sysml,c.sysml,d.sysml
OpenNames order changed between identical calls:
  ...
BUG: Workspace.DocumentNames/OpenNames return randomized map order (public API used directly in LSP/MCP responses)
```
