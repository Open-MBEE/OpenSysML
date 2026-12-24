# The service

Every Python client operation is answered by `sysml-grpc`. With no service
address configured, `opensysml` starts a private child for the current
interpreter and stops it when the last connection closes or the interpreter
exits. The module-level functions share a lazy connection; explicit
`Connection` objects are caller-owned.

## Sharing a user library

A private service can load a directory of SysML and KerML definitions once.
For example, save `package PartsDemo { part def Motor; }` in `definitions/motor.sysml`.
Send only the project documents in each request.

```python
from opensysml import Connection

with Connection(user_library_path="definitions") as service:
    for finding in service.diagnostics(user_library=True):
        print(finding)
    project = service.parse_sources([
        ("project.sysml", "package Demo { part motor : PartsDemo::Motor; }")
    ])
    print(project.get("Demo::motor").id)
```

The service scans subdirectories and uses relative names such as
`drive/motor.sysml`. Keep those names distinct from project files. Library
documents must resolve on their own. A project that changes a library binding
is refused. Inherited user members appear with `children(inherited=True)`.
Set `library=True` to include standard members as well. Graph exports include
the user definitions just as a combined parse would. Configure a separate
service for each group of clients allowed to read those definitions.

The service reads the directory at startup. Call `service.restart_service()`
to reload edits. The replacement keeps the library path but not the project
models, which must be loaded again. For an existing server, the
operator sets `--user-library-path` or `OPENSYSML_USER_LIBRARY_PATH` on the
server. Connect without a path. Check `service.server_info().user_library_configured`
and use `service.diagnostics(user_library=True, strict_conformance=True)` for
a strict project's library diagnostics.

## Binary resolution

When it needs to start a service, the client resolves an executable in this
order:

1. `$OPENSYSML_BINARY`, if set. This explicit path must name an executable;
   otherwise resolution fails instead of silently using another binary.
2. The shared cache at `~/.opensysml/bin/sysml-grpc`
   (`sysml-grpc.exe` on Windows).
3. A download of the requested release, or the release this client was built
   against when no version is configured — for a [nightly
   snapshot](../../project/nightly.md#the-client-packages) of the client, the
   `nightly-<yyyymmdd>-<commit>` release it pins.
4. The first executable `sysml-grpc` on `$PATH`.

`OPENSYSML_GRPC_VERSION` requests another release. An explicit `version=`
argument to `ensure_binary` does the same. The service binary is shared across
client languages; the cache's metadata records its release and repository so a
stale cache is not mistaken for the requested release. A hand-installed
executable cache without release metadata is preserved.

The digest pinned in the Python package is authoritative when one is
available; a signed checksum manifest that disagrees with that pin is an
integrity failure. A release of `opensysml` pins its own core release: the
release pipeline builds the five `sysml-grpc-*` binaries first, hashes them and
stamps their digests under the release tag into the `release-digests.json` the
wheel and sdist package, before building them (`pin_release_checksums.py
--from-binaries`; the job fails if the built wheel lacks any of the five). So
`pip install opensysml==X.Y.Z` followed by `opensysml.connect()` verifies the
service it downloads against a digest inside the wheel, with no environment
variable and no `sigstore` at run time. For another release, or one newer than
the package's digest table, the client verifies the release manifest's
signature with `sigstore` and uses its digest. If `sigstore` (or a package it
depends on) is not installed, the download is refused rather than taken
unverified, and the `SigstoreUnavailableError` names the missing package and
its install, `python -m pip install 'sigstore>=4.5.0,<5'`. A server-provided
`.sha256` sidecar alone is not a trust anchor. If the release
or platform asset is unavailable, a working cache remains in use; otherwise
an executable on `$PATH` may be used with a warning. If none is available,
`ConnectionError` names the release tags tried and suggests building the
service, selecting another release, installing it on `$PATH`, or connecting
to a caller-managed service.

A checksum mismatch or invalid manifest signature is an integrity failure and
is never bypassed by the cache or `$PATH` fallback. Without a package pin or
a digest from a verifiable signed manifest, the download is refused by
default. `OPENSYSML_ALLOW_UNPINNED_DOWNLOAD=<owner/repo>` (or `=1` for any
repository) opts into trusting a same-origin checksum in that case, with a
warning.

The digest table is embedded in the Python package as
`opensysml/release-digests.json`, a synced copy of `client/release-digests.json`.
A pin in the checkout alone would not protect an installed wheel. Cache
metadata records the repository, tag and digest alongside the executable so a
same-tag binary from a different repository or release cannot be mistaken for
the requested one. The cache decision and replacement use a shared file lock;
the executable is started through a digest-named link created while that lock
is held, so another client cannot replace it between resolution and startup.

After a release, the same pinning script (`--write`) downloads the published
service assets, hashes them, checks that any release `.sha256` sidecar agrees
and back-fills the committed table, so later releases pin that one too. The
signed checksum manifest is verified independently. `--check` re-hashes each
pinned release so a republished asset that differs from its pin is detected.

A binary supplied through `$OPENSYSML_BINARY` or `$PATH` is started as found:
it is not copied into the shared cache and is not checked against pinned
release digests. Naming it or installing it on `$PATH` is the operator's
trust decision. `OPENSYSML_GITHUB_REPO` changes the release repository from
the default `Open-MBEE/OpenSysML`.

## Service ownership

A connection without a service address starts a private child. The child asks
the kernel for a free port and reports its bound address on stdout; the client
does not choose, probe or retry a port. Connections in one interpreter that
need the same service release share one child and its model-parse cache.

Connecting to a service the client did not start is explicit: pass a host and
port, set `$OPENSYSML_SERVICE=host:port`, or pass `auto_start=False` to require
a caller-managed service. A service other machines reach requires a bearer
token: pass `token=` (or set `$OPENSYSML_GRPC_TOKEN`) and every call carries it
as `authorization: Bearer` metadata; a wrong or missing one raises
`AuthenticationError`, a `ConnectionError`. The client never stops such a service. A private
child with a user library gets a fresh bearer token at startup. Connections
sharing the child use that token automatically. A child without a user library
starts without a token. Neither child inherits a remote service's token.
A managed service is checked with `GetServerInfo` against any requested release and
capabilities, but is neither replaced nor stopped to satisfy the check.

### TLS and the Connect protocol

An address written as `host:port` or `http://host:port` is cleartext; one written as
`https://host:port` speaks TLS and verifies the service's certificate against the system's
roots. A service whose certificate a private authority issued is trusted by naming that
authority's PEM certificates, as bytes or as a file:

```python
conn = opensysml.connect("https://sysml.example.com:8443", token=token,
                         root_certificates="/etc/opensysml/ca.pem")
```

A bearer token sent over cleartext `http` to another machine crosses the network
unencrypted, so the connection warns with `opensysml.InsecureTokenWarning`; a loopback
address is not warned of.

The connection speaks gRPC by default. `protocol="connect"` speaks the Connect protocol
instead, one HTTP/1.1 `POST` per call, which an HTTP proxy or load balancer that does not
carry gRPC forwards like any other request; `encoding="json"` sends JSON bodies over it in
place of protobuf, at several times the service's CPU on large answers. `sysml-grpc` serves
both protocols on one port, private children included. A Connect failure raises the same
typed errors a gRPC one does, and a connection never retries a failed call over the other
protocol.

### No orphans

The client holds the write end of the child's stdin pipe and never writes to
it. The child reads stdin and exits at end-of-file, so the operating system
closes the pipe when its owner exits, including on `SIGKILL`, `os._exit`, a
fatal interpreter error or a crash during shutdown. On orderly close, the
client closes stdin and signals only the child it started through its
`Popen` object.

On Linux and macOS, the child has its own process session, so a signal to the
client's process group does not reach it. On Windows, process exit closes the
same anonymous pipe. After `fork()`, an `os.register_at_fork` hook closes the
forked process's inherited pipe and disowns the parent's child; the forked
process starts its own service if needed.

### Cost of a private child

Measured on Linux with `client/python/scripts/measure_private_service.py`
(\(n=20\)):

| Operation | p50 | p95 |
| --- | ---: | ---: |
| First connection: spawn, bind, report and handshake | 7.0 ms | 9.1 ms |
| Later connection joining the interpreter's child | 0.6 ms | 1.0 ms |
| Child per connection, rather than one shared | 29.6 ms | 54.6 ms |
| Parsing a model already in the shared child's cache | 0.3 ms | 1.2 ms |
| Same parse in a new child for that connection | 139.8 ms | 269.6 ms |

The shared child avoids repeated startup and parsing. Model instances also
carry their model hash, so calls on a loaded `Model` do not need to reload the
source merely to address that model.

## Call deadlines

Every call carries a deadline: ten minutes (`opensysml.connection.DEFAULT_CALL_TIMEOUT`)
unless the connection names another, and the handshake a `Connection` makes when it
is built is bound by the same one. A call the service has not answered by then is
cancelled, which the service is told, and raises `ServiceTimeoutError`.

```python
connection = opensysml.Connection(timeout=120)   # seconds; None sets no deadline

with connection.call_timeout(3600):              # a sweep that runs long on purpose
    table = connection.run_sweep(...)
```

`call_timeout` applies to every call the calling thread makes on that connection
inside the block, whether through the connection or through a model or symbol
it loaded, and other threads keep the connection's own deadline.

## A private service that is lost or stuck

When the private child a connection holds has exited, the connection's next call
goes to its replacement: the service a new `Connection` would join, started if
there is none yet. The replacement has loaded none of the old service's models,
so a call on one of them raises `ModelNotFoundError`; load the model again. Its
objects are gone with it: the replacement numbers the objects it instantiates
anew, so an `Instance` taken from the old service is refused with `ValueError`
wherever it would name an object (`get_instance`, `instance_paths`,
`Instance.paths()`, an argument of a call), even once the same model is loaded
again; instantiate again. An object named by number or by path (`2`, `"#2"`,
an `InstanceRef`) is looked up in what the service holds now. A call that was
in flight when the child exited raises `ConnectionError`. A call made while
another thread is still moving the connection to the replacement waits for it
no longer than its own deadline, and then raises `ServiceTimeoutError`.

A child that is alive but does not answer is not replaced on its own, since a
slow call and a stuck service look alike. After a `ServiceTimeoutError`,
`Connection.restart_service()` stops the child and starts a new one. The child
is shared, so this fails the calls other connections of the process have in
flight on it, and each of them moves to the new service at its next call.

## Without a service: the in-process engine

`opensysml.connect_wasm()` runs the engine in this process rather than reaching a
service: the `wasip1` build of the combined
[`sysml-wasm` module](../../reference/wasm.md#the-combined-module) runs under
[Wasmtime](https://wasmtime.dev/), which the `wasm` extra installs.

```bash
pip install 'opensysml[wasm]'
make build-wasm-wasip1   # writes bin/wasm/wasip1/sysml-wasm.wasm
```

```python
import opensysml

with opensysml.connect_wasm("bin/wasm/wasip1/sysml-wasm.wasm") as conn:
    model = conn.load_from_content("part def Vehicle { attribute mass = 3 * 4; }")
    print(model.eval("Vehicle::mass"))
```

The module is the `wasm=` argument, a path or the module's bytes, or the file
`$OPENSYSML_WASM_WASIP1` names. A module file over 256 MiB (`opensysml.wasm.MAX_MODULE_BYTES`)
is refused with `ConnectionError` before it is read in full. The connection is a `Connection` like any other: its
typed calls, errors, deadlines, `call_timeout()` and capability checks work unchanged,
and `version=` and `require_capabilities=` are checked against what the module reports.
It serves parsing, diagnostics, symbol lookup, evaluation, instantiation, action and
state execution, and view and document rendering. A call only `sysml-grpc` serves
raises `MissingCapabilityError` when a capability tells it apart, and
`UnsupportedOperationError` naming `sysml-grpc` otherwise. An execution `seed`, `draws`
or `clock_step`, or a lint selection (`disable_lint`, `enable_lint`), raises
`UnsupportedOperationError` before it reaches a module that does not report
`run_lint_options`, since an older module ignores them: use a newer module or the service.
A call setting none of them needs no capability. None of the service's
environment applies to it: `$OPENSYSML_SERVICE`, `$OPENSYSML_GRPC_VERSION`,
`$OPENSYSML_GRPC_TOKEN` and `$OPENSYSML_USER_LIBRARY_PATH` are ignored.

The module reads files with this process's access, and resolves a relative path
against the directory the process was in when it connected, as a private service does.
It answers one call at a time, so calls from several threads wait their turn, and a
call's deadline counts that wait. At most 1,024 calls, of 256 MiB together, wait; one
past that raises `ServiceError` with `RESOURCE_EXHAUSTED`. A call that times out or is
interrupted while it waits is dropped and never reaches the module. One the module is
running stops the module, since nothing else stops its work, even when its answer comes
in after its deadline but before the caller wakes: the call raises
`ServiceTimeoutError`, and the calls waiting behind it and every later call raise
`ConnectionError`, so connect again. Closing the connection stops the module too, in
the middle of a call, and so does a failure of one of the connection's own threads, out
of memory say, which fails its calls with `ConnectionError`.

The first `connect_wasm()` of a module in a process compiles it, and no `timeout` covers it:
on 8-core x86-64 Linux machines a first connect took about 5 to 15 s, with or without the cache.
Keeping the compiled module adds about 0.35 s to it, to hash, serialize and write the module,
less than a first connect varies from run to run; later connects then took 0.3 to 4 s where
compiling again took 5 to 15 s.
The compiled module is kept, serialized to an unlinked, read-only
temporary file, keyed by a SHA-256 digest of the module's bytes; a file module is read and
hashed again only when its path, size, mtime or ctime changes, or when its ctime is under 2 s
old, since a write in the same timestamp tick may not move it. Later connections to the same
bytes load the kept module into an engine of their own, so stopping one connection's module
stops no other: 0.3 to 4 s, nearly all of it the module starting. Only the module compiled last
is kept; a full disk or an unwritable temporary directory keeps none, and every connection then
compiles. The first connection in a process adds about 800 to 950 MiB of resident memory with or
without the cache, most of it the compiler's working memory, and each later one about 100 to
240 MiB, where one that compiles again adds about 150 to 430 MiB. A process forked before its parent loads Wasmtime, as its first `connect_wasm()`
does, compiles as fast as the parent. One forked after that loads a module its parent kept, in
0.3 to 7 s, but compiles any other on one thread, which takes about 34 to 39 s.
A process forked after a `connect_wasm()` in it began starting a module, even a
connect that then failed, cannot run one, since Wasmtime's threads stay in the parent: `connect_wasm()` there raises `ConnectionError`,
so fork before the first `connect_wasm()`, or start workers with the `spawn` or
`forkserver` multiprocessing method. It needs Linux or macOS: Wasmtime is handed
the module's input and output as `/dev/fd` paths.

## Latency and real-time behavior

The repository benchmark uses an 8-core x86-64 Linux machine, loopback gRPC,
20 part definitions (808 bytes) and 200 iterations with a warm `Connection`:

| Operation | p50 | p95 | p99 |
| --- | ---: | ---: | ---: |
| `load` / `load_from_content`, cache miss | 35 ms | 56 ms | 60 ms |
| `load` / `load_from_content`, cache hit | 0.5 ms | 1.0 ms | 1.0 ms |
| `eval("2 + 2")` on a cached model | 0.4 ms | 1.0 ms | 1.2 ms |
| `convert` SysML to SysML | 0.7 ms | 1.2 ms | 2.0 ms |
| `convert` SysML to Turtle | 1.1 ms | 1.4 ms | 1.5 ms |
| `convert` Turtle to SysML | 1.2 ms | 1.5 ms | 2.7 ms |

Reproduce the measurements with:

```bash
make build-grpc
bin/sysml-grpc
python client/python/scripts/bench_latency.py --iterations 200
```

Parsing costs more than querying a parsed result because parsing loads the
standard library into a fresh symbol index and runs semantic passes. Reuse a
`Connection`, parse once, query through the returned model, and batch related
requests: one [document query](queries.md#reading-many-values-in-one-call)
reads many values in a single request, where `eval` takes one request per
value. The service cache holds 100 models and evicts the least-recently
used; converting reparses its input rather than using the `load` cache.

Each cached model holds memory until it is evicted, so a long-running process
that parses many distinct models bounds the cache of its private service with
`OPENSYSML_GRPC_CACHE_SIZE`, set before its first connection: the child reads it
when it starts, as a service started by hand reads `-cache-size`. A call on a
model that has left the cache raises `ModelNotFoundError`.

This is a request/response service, not a hard real-time engine. Runtime step
and time budgets cap execution duration but do not promise a deadline. Latency
tails depend on garbage collection, scheduling, TCP and model size. Treat the
reported p99 as a soft budget, measure the workload's own model sizes and
concurrency, and keep per-sample filtering or windowing in the calling
process rather than making one RPC per sample.
