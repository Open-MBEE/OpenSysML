# WebAssembly language-server size

`sysml-lsp` is the largest WebAssembly module that is not the full `sysml` command. This
page records what the module measured before and after the size work, what moved, how it was
verified, and the options that remain — including the ones that trade a language-server
feature for a smaller module.

## Measurements

The numbers below are `js/wasm` modules built with `-trimpath -s -w` and the library snapshot
the wasm gate generates for its run. The `all=-l` rows compile every package without inlining;
the module-only row compiles the module's own packages. The "before" and `sysml-wasm` figures
are the gate build; the language-server rows are the Makefile build with version stamps. The
"before" figures are the same build at the commit the work started from.

| Build | Raw bytes | gzip `-9` bytes |
|---|---:|---:|
| `sysml-lsp` before | 65,181,717 | 13,982,534 |
| `sysml-lsp` full, module-only no-inline | 55,693,393 | 11,936,867 |
| `sysml-lsp` full, all=-l (`LSP_WASM_TAGS=`) | 55,290,671 | 11,313,629 (8,231,569 Brotli) |
| `sysml-lsp` lean core (what the tree builds) | 36,024,203 | 7,570,303 (5,598,699 Brotli) |
| `sysml-wasm` before | 51,974,011 | 11,981,194 |
| `sysml-wasm` after | 47,525,567 | 11,937,897 |

The module-only full build is 14.6% smaller raw and gzipped before the lean split; the current
all=-l full build is 15.2% smaller raw and 19.1% gzipped. The lean module the tree now builds
is 44.7% smaller raw and 45.9% smaller gzipped than the starting module, and its Brotli form is
5.6 MB. The data segment falls from 24.8 MB to 21.3 MB. The native `sysml` and `sysml-lsp`
binaries keep their size and startup time: the snapshot is compressed only on WebAssembly,
because compressing it for every build added about 20 ms to each native start, close to the
parse time the snapshot exists to avoid.

## What moved

- **The protocol encoder.** A WebAssembly build now writes LSP messages through
  `go.lsp.dev/protocol`'s own reflection fallback instead of its generated append encoders.
  The library uses that fallback for union arms it does not generate, and a parity test holds
  the two encoders to the same bytes over diagnostics, hover, completion, inlay hints, code
  actions, symbols, workspace edits, semantic tokens, initialize results and unions. Native
  builds keep the generated encoders.
- **The lean core.** The WebAssembly language server is built with `sysml_lsp_core`, which
  leaves out `opensysml/render`, `opensysml/renderDocument`, `opensysml/debug/*`,
  `opensysml/applyModelEdit` and `opensysml/importDiagram`. It keeps every standard LSP
  method, `opensysml/relatedElements`, and the element-id registration in the full build;
  the native binary keeps every extension.
- **Inlining.** The lean language server compiles every package without inlining and the
  browser REPL compiles the module's own packages without it: inlined copies are about 15% of
  the gzipped size for about 13% of the analysis speed.
- **Brotli.** `make build-wasm` writes `sysml-lsp.wasm.br` beside the module, and the release
  and docs targets write Brotli forms of the modules they ship. A server serving
  `Content-Encoding: br` sends 5.6 MB instead of 7.6 MB gzip.
- **Dependencies a language server cannot use.** The WebAssembly build no longer links the
  PDF backend (only its Graphviz drawer was used, and a WebAssembly host cannot start it),
  the repository-sync package (only a UUID mint was used; `identity.RandomUUID` now serves
  both callers), `net` (only `net.ErrClosed` was used over a pipe), or `os/exec` through the
  Graphviz layout.
- **The library snapshot on WebAssembly.** The generator writes `stdlib.snapshot.gz` beside
  the plain snapshot and two generated embed files: native embeds the plain form, WebAssembly
  embeds the gzip form and inflates it once before decoding. The embedded data every
  WebAssembly module carries drops from 5.5 MB to 1.2 MB; the gzipped download is unchanged
  because the outer gzip already compressed it.
- **A smaller archive cache.** A WebAssembly process caches at most 64 MiB of project
  archive members instead of the native 1 GiB.
- **Gates.** The wasm gate now bounds the language server's gzipped and raw sizes, forbids the
  PDF backend, repository sync and `os/exec` in its dependency graph, and reads the no-inline
  flags from the Makefile so the gate measures what `make build-wasm` ships.

## Verification

- `make wasm-check` passes, including the language-server session and the size budgets.
- `go build ./...`, `go vet ./...` and `GOOS=js GOARCH=wasm go vet ./...` pass.
- The language-server, workspace-library, project, layout, identity, snapshot-generator and
  hygiene suites pass.
- The full suite's remaining failures are environmental: `internal/ir/view` rejects a
  Graphviz 16.1.0 warning about non-ASCII character widths, and `tests/corpus` reports the
  existing zero-model api-json sweep. Both reproduce on the base commit.

## Remaining options

### Preserve the language-server features

| Option | Saving | Cost |
|---|---:|---|
| Trim the protocol decoders | about 0.8–1 MB gzip | Vendor or fork `go.lsp.dev/protocol`, or upstream a generated-subset mode; the package's union registry currently pins every decoder. Not applied: it needs a maintained subset, not a build flag. |
| Disable the record cache on WebAssembly | measured about 1 KB gzip | The cache's `gob` and ELF code stays reachable through the loader's nil-checked calls, so the code saving does not materialize; disabling it would also remove the WASI cache. Not applied. |
| Omit element IDs in rendered documents | about 0.1 MB gzip | Excluded: the full build keeps them. The lean core removes the document/query renderer that uses them, so its element-id registration is full-only. |
| Proxy render, document and debug to `sysml-wasm` | the lean module with the features still available | The lean core is this split in practice: a client loads `sysml-wasm` when it needs the extensions. |

### Reduce the language-server features

The lean core is what the tree builds: it omits `opensysml/render`,
`opensysml/renderDocument`, `opensysml/debug/*`, `opensysml/applyModelEdit` and
`opensysml/importDiagram`, keeps `opensysml/relatedElements`, and keeps diagnostics,
completion, hover, navigation, symbols, formatting, code actions, inlay hints, semantic tokens
and notebook sync. Build the full module with `make build-wasm-js LSP_WASM_TAGS=`.

Further feature-reducing options:

| Option | Saving | What is lost |
|---|---:|---|
| Syntax and name resolution only | estimated 25–30 MB raw, 5–6 MB gzip | Semantic diagnostics, hover typing, completion detail, execution and document rendering |
| No embedded standard library | estimated 1.5–2.5 MB gzip and its memory | References into the standard library resolve only when the host supplies a library path; diagnostics and navigation degrade |
| Drop code actions and workspace edits | about 0.7 MB of code | Quick fixes and refactorings |
| Strip the module's name section | raw size only | Function names in WebAssembly stack traces |

## Dependency review

The modules the language server links were read for build tags, subset modes and documented
optional work:

- `go.lsp.dev/protocol` documents its generated byte codec as the hot path and offers no
  build tag, subset mode or reflection-only switch. Its generator (`internal/genlsp`) is
  internal to that module, takes a full LSP meta-model and emits the types and codecs only;
  the hand-written RPC layer (`server.go`, `handler.go`, `codec.go`) would also have to be
  carried. A trimmed local package is therefore the decoder option listed above, not a
  configuration change.
- `go.lsp.dev/jsonrpc2` has several runtime modes; the language server already uses the
  smallest one it needs (`NewConn`/`NewStream`/`WithCodec`), and the client, batch and
  listener modes are dead-code eliminated. Its only build tag is a test poison mode.
- `github.com/yuin/goldmark` is used with the core parser and HTML renderer; no extension
  package is imported, so there is no optional extension to remove.
- `golang.org/x/net/html` is required by the Markdown path's inert-content and SVG checks;
  removing it would remove a safety check, not an unused dependency.
- `github.com/go-json-experiment/json` supplies the reflection encoder and the protocol
  library's wire options; it has no size-relevant option.
- `github.com/tetratelabs/wazero` is native-only: the route and layout packages exclude it
  from WebAssembly, so it does not enter this module.

The protocol decoder's ownership note also matters for memory: decoded strings may alias one
owned copy of the message. The language server copies the text it retains (`[]byte(text)` for
open documents and cells, and a fresh buffer for every applied change), so a retained document
does not keep a whole notification alive.

## Recommendation

The tree now builds the lean core for WebAssembly and keeps the full feature set native; the
full WebAssembly module remains one empty tag override away. A client that sometimes needs
diagrams loads `sysml-wasm` for them and the lean language server for editing, instead of
paying for the execution and rendering stack in the language server on every page.

The protocol-decoder trim is the largest remaining feature-preserving win, but it needs a
maintained subset of `go.lsp.dev/protocol` or an upstream change; it should not be attempted
as a build-time overlay.
