# .NET

`OpenMBEE.OpenSysML` is the C# client for the service. Choose it when a .NET 10 application
needs typed, asynchronous access to models, symbols and their metamodel
properties, instantiated objects and every path to them, execution and behavior checks,
verification and analysis, conversion and migration, queries and documents, source edits, data
import and result comparison. `Model.GetInstanceAsync` and `GetInstanceAtAsync` fetch a held
object by id or path.

## Install

The client is on NuGet at the core's version, and targets `net10.0` only:

```xml
<ItemGroup>
  <PackageReference Include="OpenMBEE.OpenSysML" Version="X.Y.Z" />
  <PackageReference Include="OpenMBEE.OpenSysML.Service" Version="X.Y.Z" />
</ItemGroup>
```

`OpenMBEE.OpenSysML.Service` is optional: it copies the release's `sysml-grpc` beside the
application, for every platform a release is built for, and the client starts it after checking
its digest. `OpenMBEE.OpenSysML.Service.<rid>` (`linux-x64`, `linux-arm64`, `osx-x64`, `osx-arm64`,
`win-x64`) carries one platform. Without either, the client downloads and verifies the release on
first use. `OpenMBEE.OpenSysML.Metamodel` is the standalone metamodel, and
`dotnet tool install OpenMBEE.OpenSysML.Generate` installs the generator as `opensysml-generate`.

No package carries an SMT solver: calls that solve need `z3` on `PATH`
(`winget install Microsoft.Z3`, `brew install z3`, `apt install z3`).

From a checkout, reference
`client/dotnet/src/OpenMBEE.OpenSysML/OpenMBEE.OpenSysML.csproj` with a `ProjectReference`
instead, built with the .NET SDK the repository-root `global.json` pins or a later patch in the
same feature band; run `dotnet` from the repository root so that pin applies.

### Stability

`OpenMBEE.OpenSysML` and the standalone `OpenMBEE.OpenSysML.Metamodel` need no opt-in, and their
public API is supported:

- **What is promised.** Every type and member a release shipped, which is the two packages'
  `PublicAPI.Shipped.txt`. A release adds to it freely. The project commits to removing or changing
  a shipped member only as a breaking change its changelog names under *Changed* or *Removed*, in a
  release whose version says so: a MINOR release while the version is `0.MINOR.PATCH`, never a
  PATCH, and a MAJOR release from 1.0 on. That is a commitment the maintainers keep at review and
  release, not something a check enforces. What is checked is the package: each pack fails when a
  member of the release named as its baseline is gone or incompatibly changed. The baseline is
  set by hand after each release, so the check compares with the last release only once that is done.
- **What is not.** The in-process engine, below. The behavior of a member, which follows the
  service's and the core's [versioning](https://github.com/Open-MBEE/OpenSysML/blob/develop/CONTRIBUTING.md#versioning).
  Anything not public, and the `OpenMBEE.OpenSysML.Generate` tool's command line and output.
- **Which service.** A client is released with the service of the same version and starts or
  downloads that one by default. On Linux, each pull request that touches the client also tests
  it, over gRPC and Connect, against the services of the two newest releases; macOS and Windows
  are not tested against earlier services.
- **Where.** `net10.0`, built with the .NET 10 SDK, on Linux, macOS and Windows, x64 and arm64
  where a `sysml-grpc` is released for it. Linux x64 is tested on every pull request that touches
  the client. macOS arm64 and Windows x64 are tested on the full CI tier only, without the solver
  tests, and Windows without the in-process engine. Native AOT, trimming, browsers and Blazor are
  not supported.

### Experimental

[The engine in process](#the-engine-in-process), `OpenMBEE.OpenSysML.Wasm`, is experimental until
it is declared stable, and a release may change or remove any of its API. It is marked
`[Experimental("OSML0001")]`, so every use of it is error OSML0001 until the project that uses it
opts in:

```xml
<PropertyGroup>
  <NoWarn>$(NoWarn);OSML0001</NoWarn>
</PropertyGroup>
```

## First model

This program is the checkout's
[`samples/Vehicle`](../../client/dotnet/samples/Vehicle/)
consumer, which the client's test target runs against a real service. It parses inline notation,
checks the parse diagnostics, looks the sedan up and evaluates its redefined mass:

```csharp
using System;
using OpenMBEE.OpenSysML;

const string Source = """
    package Demo {
      part def Vehicle {
        attribute mass default = 1500.0;
      }
      part sedan : Vehicle {
        attribute :>> mass = 1800.0;
      }
    }
    """;

try
{
    await using var connection = await Connection.OpenAsync();
    Console.WriteLine(connection.ServerInfo);

    var model = await connection.LoadContentAsync(Source);
    if (model.HasErrors)
    {
        foreach (var diagnostic in model.Errors)
        {
            Console.Error.WriteLine(diagnostic);
        }
        return 1;
    }

    var sedan = await model.LookupAsync("sedan");
    var mass = await model.EvalAsync("mass", new EvalOptions { SubjectSymbolId = sedan.Id });
    Console.WriteLine($"{sedan}: mass = {mass}");
    return 0;
}
catch (OpenSysMLException error)
{
    Console.Error.WriteLine(error.Message);
    return 1;
}
```

Build the service and run the sample from the repository root:

```bash
make build-grpc
OPENSYSML_GRPC_BINARY="$PWD/bin/sysml-grpc" dotnet run --project client/dotnet/samples/Vehicle -c Release
```

Keep the binary setting when running the sample: with neither `OPENSYSML_SERVICE` nor
`OPENSYSML_GRPC_BINARY` set, the client looks for a `sysml-grpc` in the shared cache and on `PATH`,
as [Connections and protocols](#connections-and-protocols) describes, and a checkout may have none.

```text
sysml-grpc <version>, <count> capabilities
Demo::sedan (partUsage): mass = 1800.0
```

The first line is the version and capability count the service reports. With nothing named,
`Connection.OpenAsync` starts a private `sysml-grpc` as a child of the program and stops it when
the connection is disposed. A source with errors still parses into a `Model`, whose `Errors`
say what is wrong; `RequireNoErrors` turns them into an exception instead. Every failure the
client reports derives from `OpenSysMLException`, except an argument or option it refuses before
sending anything, which is an `ArgumentException`; a false verdict is an answer, not an
exception.

## Connections and protocols

`ConnectionOptions.Address`, or else `OPENSYSML_SERVICE`, names a service that is already
running; the client never starts, stops or downloads a service named that way. Without one, it
starts a private child, shared by the connections of one copy of the client (one assembly load
context) that agree on its binary and timeouts; `IsolatedService` gives a connection its own.
The child exits when its input closes, so it ends with the process however the process ends.

A service that serves an address other machines reach requires a bearer token. Give it as
`ConnectionOptions.Token`, or set `OPENSYSML_GRPC_TOKEN`, which the client reads when `Token` is
null; every call then carries `authorization: Bearer <token>`. A missing or wrong token is an
`AuthenticationException` saying which. The private child is started without the variable, so it
never demands the token meant for a remote service. See
[Service transports](../reference/service-transports.md#authentication).

A connection speaks the one protocol it is given, never retries a call and never falls back to
another protocol:

| `Protocol` | `Encoding` | On the wire |
| --- | --- | --- |
| `Grpc` (default) | `Protobuf` (default) | gRPC over HTTP/2 |
| `Connect` | `Protobuf` | one HTTP/1.1 `POST` per call, `application/proto` |
| `Connect` | `Json` | the same, `application/json`, for reading the traffic |

### The engine in process

The `OpenMBEE.OpenSysML.Wasm` package runs the engine inside the application, with no service to
start or reach: a wasip1 build of `sysml-wasm` (`make build-wasm-wasip1`) under Wasmtime, behind the
same `Connection` and typed API. It needs the [OSML0001 opt-in](#experimental).

```csharp
using OpenMBEE.OpenSysML.Wasm;

await using var engine = await WasmEngine.OpenAsync(new WasmEngineOptions { ModulePath = "bin/wasm/wasip1/sysml-wasm.wasm" });
var model = await engine.LoadContentAsync("package P { part def Vehicle { attribute mass = 3 * 4; } part car : Vehicle; }");
```

Without `ModulePath` or `ModuleBytes` it runs the module `OPENSYSML_WASM_WASIP1` names. The
connection's `Protocol` is `Wasm`, and its `ServerInfo` lists what the module serves: parsing,
symbol facts, evaluation, execution and rendering. A call it does not serve fails with
`CapabilityException` before it is sent, or with a `ServiceException` of `Unimplemented` naming
`sysml-grpc`. A module whose `ServerInfo` does not list `run_lint_options` would ignore a seed, draw
policy, clock step or lint selection, so a call setting one fails with a `ServiceException` of
`Unimplemented` before it is sent. Each connection runs its own instance, one call at a time, queuing at most 64 waiting calls before
refusing further calls with `ResourceExhausted`; module reads are capped at 256 MiB and up to 4
compiled modules are cached by SHA-256 digest (LRU). Cancelling or timing out the running call
interrupts the guest and ends the connection, so later calls — including existing model handles —
fail with `Unavailable` until a new connection is opened and reloaded; disposing interrupts the
guest and closes its input. Files are read from the host, a relative path against the current
directory. It runs on Linux and macOS; Windows reports `UnsupportedPlatformException`.

## Service source

The private service's binary is `ConnectionOptions.BinaryPath`, else `OPENSYSML_GRPC_BINARY`,
else the release asked for in the shared cache `~/.opensysml/bin`, downloaded there when the
cache does not hold it. Only when the release the client was built with cannot be had does it
fall back to `sysml-grpc` on `PATH`. The cache, its record and its lock are the ones every
OpenSysML client shares.

A release is downloaded only when the checkout pins the SHA-256 digest of its asset. The client
does not verify the Sigstore signature of a release's checksum manifest, so a release it pins no
digest for is refused with `UnpinnedReleaseException` unless `OPENSYSML_ALLOW_UNPINNED_DOWNLOAD`
grants same-origin trust. A checkout whose own version is not yet released pins nothing for it,
so from a development checkout set `OPENSYSML_GRPC_BINARY` to a `make build-grpc` binary, as
above. See the
[service-binary reference](../reference/clients.md#providing-the-service-binary).

## Typed model classes

The checkout's generator writes typed C# interfaces and classes over your model's definitions,
which you commit and read instances through. Run it from the repository root against a service
that reports static type facts (the same default service as any connection, or `--address`):

```bash
dotnet run --project client/dotnet/src/OpenMBEE.OpenSysML.Generate -- model.sysml -o ModelTypes.cs --namespace Acme.Model
```

Each definition gets an interface, `IVehicle`, with a read-only property per feature, typed from the
model (`double`, `BigInteger`, `Rational`, `Quantity`, a generated interface, or `Value` where no C#
type is sound), and a class implementing it. Packages become namespaces under `--namespace`.

```csharp
using Acme.Model.Demo;

var vehicle = Vehicle.FromInstance(await model.InstantiateAsync("Demo::Vehicle"));
Console.WriteLine(vehicle.Engine.Power);
```

`FromInstance` returns the most specific generated class for the instance, so an instantiated
`car : Car` is an `ICar`. Generation refuses, naming the SysML elements, any model it cannot type
soundly: two unrelated features meeting under one property name, a redefinition the redefined
property cannot read, two elements generating one C# name, a reference outside the documents.
Commit the file and gate it with `--check`, which exits 1 when the model has changed. The
[.NET API reference](../reference/dotnet-api.md#typed-model-classes) lists every rule.

## Reading exported JSON

The checkout's `OpenMBEE.OpenSysML.Metamodel` project holds the SysML metamodel as C# types, one
interface per metaclass, and reads an exported model into them without a service. Reference it alone:

```xml
<ProjectReference Include="path/to/OpenSysML/client/dotnet/src/OpenMBEE.OpenSysML.Metamodel/OpenMBEE.OpenSysML.Metamodel.csproj" />
```

```csharp
using OpenMBEE.OpenSysML.Metamodel;

var graph = MetamodelGraph.ReadJson("vehicle.json");   // what ToApiJsonAsync wrote, or sysml-toolkit JSON
foreach (var part in graph.All<IPartUsage>())          // every element whose metaclass specializes PartUsage
{
    Console.WriteLine($"{part.DeclaredName}: {string.Join(", ", part.Type.Select(type => type.DeclaredName))}");
}
```

An export need not carry every property. One it omits throws `NotSuppliedException`, never a default;
OpenSysML's export omits derived properties such as `feature` and `definition`. A reference to an
element it does not include, such as a standard-library type, throws `UnresolvedReferenceException`,
and a value that does not fit its property `MalformedValueException`, when that property is read; the
rest of the graph reads. A document that is not an element graph fails `ReadJson` itself with
`MalformedDocumentException`. [`samples/MetamodelReader`](../../client/dotnet/samples/MetamodelReader/)
is a complete program, and the
[.NET API reference](../reference/dotnet-api.md#reading-exported-json) lists the rules.

## Limitations

- The NuGet packages carry `sysml-grpc` only: not `sysml`, `sysml-lsp`, `sysml-mcp`, Z3 or the
  wasip1 `sysml-wasm` the in-process engine runs.
- The in-process engine runs on Linux and macOS only, and serves what the module serves: no
  conversion, verification, analysis or editing.
- `net10.0` only. Native AOT and trimming are not supported, and nothing is claimed for
  browsers or Blazor: a platform that cannot start a process fails a private start with
  `UnsupportedPlatformException`.
- Asynchronous only, with no synchronous mirrors, notebook display or DataFrame integration.
- Typed model classes come from a checkout console, not a Roslyn source generator, MSBuild task
  or packaged `dotnet` tool, and no build starts a service.
- The metamodel reader computes no derived property an export omits and does not read the compact
  `api-json` form; it implements no metamodel operation and loads nothing into a service.

## Next steps

- [.NET API reference](../reference/dotnet-api.md)
- [Client README](../../client/dotnet/README.md)
- [Building, testing and the conformance runner](../../client/dotnet/DEVELOPING.md)
- [Shared SysML model examples](../../examples/)
