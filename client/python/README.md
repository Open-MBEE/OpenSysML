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

The [service guide](https://runtime.opensysml.org/clients/python/service/) covers the
cache, offline use, trust configuration and connecting to an external service.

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
  records.
- **Service.** By default the client starts the `sysml-grpc` of the release it
  was built against, pinned by digest, and that pairing is what every release
  is tested with. Against any other service (an older or newer release, a
  development build, a fork) compatibility is decided per operation by the
  capabilities the service reports, never by comparing version strings: an
  operation the service cannot serve raises `MissingCapabilityError` naming the
  capability, and everything else works. `connection.server_info()` lists
  what the connected service reports.
- **Older services.** An option that makes the client start its private service
  with a flag the chosen release predates (`user_library_path` before the
  `user_library` capability) stops that service from starting; the connection
  fails with `ConnectionError` carrying the service's own message rather than
  with `MissingCapabilityError`.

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
