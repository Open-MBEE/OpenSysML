# opensysml

`opensysml` is the Python client for the OpenSysML SysML v2 parser, model
analysis and execution service. Load SysML models, inspect symbols and
diagnostics, evaluate values, verify constraints, run behaviors, edit source,
and query model documents from Python.

## Install

Python 3.10 or later is required. Install the published package from PyPI:

```bash
pip install opensysml
```

The runtime dependencies are `grpcio>=1.83.0`, `protobuf>=7.35.1` and
`sigstore>=4.5.0,<5`.

A development snapshot of the client is published every night as
`opensysml==<next release>.dev<yyyymmdd>`, which `pip install opensysml` never
picks up; install one by exact version. It starts the `sysml-grpc` of the same
night's snapshot, whose digests it pins. See [Nightly
snapshots](https://runtime.opensysml.org/project/nightly/).

## Quickstart

```python
import opensysml

source = """\
package Demo {
    part def Vehicle {
        attribute mass default = 1500.0;
    }
    part sedan : Vehicle {
        attribute :>> mass = 1800.0;
    }
}
"""

model = opensysml.loads(source)
if not model.ok:
    for diagnostic in model.diagnostics:
        print(diagnostic)
    raise SystemExit("The model has errors.")

print(model.eval("mass", subject="Demo::sedan"))
```

```text
1800.0
```

## The service

The client talks to a `sysml-grpc` service. You do not have to install or
start one: the first connection starts a private service for the current
interpreter and stops it when the interpreter exits.

To find the service binary, the client checks, in order:

1. `$OPENSYSML_BINARY`, if set.
2. The shared cache at `~/.opensysml/bin/sysml-grpc`.
3. A download of the OpenSysML release this package was built against.
4. A `sysml-grpc` on `$PATH`.

A downloaded binary is verified against a SHA-256 digest shipped inside the
package, so a normal `pip install opensysml` followed by `opensysml.connect()`
needs no environment variables and no extra setup. Downloading another release
is also verified, through its signed checksum manifest; an unverifiable download
is refused rather than trusted.

To use a service you run yourself, pass its address:

```python
model = opensysml.connect("localhost:50051").load("model.sysml")
```

To run the engine in this process instead, without a service, install the `wasm`
extra and pass `connect_wasm()` a `wasip1` build of `sysml-wasm`
(`make build-wasm-wasip1` writes `bin/wasm/wasip1/sysml-wasm.wasm`); Linux and macOS:

```python
model = opensysml.connect_wasm("bin/wasm/wasip1/sysml-wasm.wasm").load("model.sysml")
```

The module runs one call at a time. At most 1,024 calls, of 256 MiB together, wait for
it; one more raises `ServiceError` with `RESOURCE_EXHAUSTED`. A call that times out or is
interrupted while it waits never reaches the module. One the module is running stops
the module, and every later call on that connection raises `ConnectionError`: connect
again. `close()` stops the module, in the middle of a call too. A process forked after
a `connect_wasm()` in it began starting a module, even one that failed, cannot run one, and `connect_wasm()` there raises `ConnectionError`:
fork before the first `connect_wasm()`, or start workers with the `spawn` or
`forkserver` multiprocessing method.
The first `connect_wasm()` of a module in a process compiles it and keeps the compiled module in
an unlinked, read-only temporary file: keeping it adds about 0.35 s to a first connect of about 5 to
15 s and 800 to 950 MiB of resident memory. Later connections to the same module bytes load it from
that file, in 0.3 to 4 s instead of compiling again in 5 to 15 s, nearly all of it the module
starting, and add about 100 to 240 MiB each. A process forked after its parent loaded Wasmtime
loads a module its parent kept, in 0.3 to 7 s, but compiles one on one thread, in about 34 to 39 s.
These were measured on 8-core x86-64 Linux machines.

The [service guide](https://runtime.opensysml.org/clients/python/service/) covers the
cache, offline use, trust configuration, connecting to an external service and the
in-process engine.

## Support and compatibility

`opensysml` is published as `Development Status :: 5 - Production/Stable`. What
that covers:

- **Python.** 3.10 and later, on Linux, macOS and Windows.
- **Public API.** The names `import opensysml` exports, which are
  `opensysml.__all__` and the entries of the [API
  reference](https://runtime.opensysml.org/reference/python-api/). The
  submodules (`opensysml.connection`, `opensysml.proto`, ...) and names with a
  leading underscore are implementation and may change in any release. The
  exported names are pinned by a test, so removing or renaming one is a
  deliberate change that the
  [changelog](https://github.com/Open-MBEE/OpenSysML/blob/main/CHANGELOG.md)
  records. The pin covers the names, not their signatures or behaviour.
- **Service.** By default the client starts the `sysml-grpc` of the release it
  was built against, pinned by digest, and that pairing is what every release
  is tested with.
- **Other services.** Once connected to another service (an older or newer
  release, a development build, a fork), an operation that needs a capability
  the service does not report raises `MissingCapabilityError` naming the
  capability; whether an operation is offered is decided by those
  capabilities, not by the service's version. `connection.server_info()`
  lists what the connected service reports. Selecting a release is a separate
  check: asking for one release while a service of another is already
  listening raises `StaleServiceError`.
- **Shared user libraries.** A shared user library needs a service that
  reports the `user_library` capability, so not 0.14.0 or 0.14.1. The two
  failures differ. On a connected service without it, an operation that asks
  for the library (`diagnostics(user_library=True)`) raises
  `MissingCapabilityError`. `Connection(user_library_path=...)` starts a
  private service with a flag those releases do not know, so the service
  exits before serving and the connection fails with `ConnectionError`,
  carrying the last lines the service printed.

Report a problem at
[Open-MBEE/OpenSysML issues](https://github.com/Open-MBEE/OpenSysML/issues).

## Documentation

- [Python client guide](https://runtime.opensysml.org/clients/python/)
- [Models and symbols](https://runtime.opensysml.org/clients/python/models/)
- [Instances and values](https://runtime.opensysml.org/clients/python/instances/)
- [Verification and analysis](https://runtime.opensysml.org/clients/python/verification/)
- [Editing and saving](https://runtime.opensysml.org/clients/python/editing-and-saving/)
- [Queries and documents](https://runtime.opensysml.org/clients/python/queries/)
- [Errors](https://runtime.opensysml.org/clients/python/errors/)
- [The service](https://runtime.opensysml.org/clients/python/service/)
- [Typed classes](https://runtime.opensysml.org/clients/python/typed-classes/)
- [API reference](https://runtime.opensysml.org/reference/python-api/)

To install from a checkout, run tests, regenerate protobufs or pin release
digests, see
[DEVELOPING.md](https://github.com/Open-MBEE/OpenSysML/blob/develop/client/python/DEVELOPING.md).
