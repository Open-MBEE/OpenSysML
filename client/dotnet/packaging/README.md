# OpenSysML for .NET

[OpenSysML](https://github.com/Open-MBEE/OpenSysML) is a SysML v2 and KerML implementation. These
packages are its .NET 10 client, released with the core at the core's version.

| Package | What it is |
|---|---|
| `OpenMBEE.OpenSysML` | The asynchronous C# client of the `sysml-grpc` service: load, read, run, verify, convert, query and edit models |
| `OpenMBEE.OpenSysML.Wasm` | The engine in process: a wasip1 `sysml-wasm` build under Wasmtime behind the same `Connection`, with no service to start |
| `OpenMBEE.OpenSysML.Metamodel` | The SysML v2 metamodel as C# types, and a reader of exported model JSON; it needs no service |
| `OpenMBEE.OpenSysML.Generate` | A .NET tool, `opensysml-generate`, that writes typed C# classes over a model's definitions |
| `OpenMBEE.OpenSysML.Service` | The `sysml-grpc` binary for every released platform; `OpenMBEE.OpenSysML.Service.<rid>` carries one |

```xml
<PropertyGroup>
  <NoWarn>$(NoWarn);OSML0001</NoWarn>
</PropertyGroup>
<ItemGroup>
  <PackageReference Include="OpenMBEE.OpenSysML" Version="X.Y.Z" />
  <PackageReference Include="OpenMBEE.OpenSysML.Service" Version="X.Y.Z" />
</ItemGroup>
```

```csharp
using OpenMBEE.OpenSysML;

await using var connection = await Connection.OpenAsync();
Console.WriteLine(connection.ServerInfo);
```

The client starts the `sysml-grpc` the Service package of its own version put beside the
application, after checking it against the digest the client pins for its release. Without a
Service package it downloads that release from GitHub, verifies it the same way and caches it
under `~/.opensysml/bin`. Solver-backed calls need `z3` on `PATH`, which no package carries:
`winget install Microsoft.Z3`, `brew install z3` or `apt install z3`.

The API is experimental until it is declared stable, and a release may change it:
`OpenMBEE.OpenSysML`, `OpenMBEE.OpenSysML.Wasm` and `OpenMBEE.OpenSysML.Metamodel` are marked `[Experimental("OSML0001")]`,
which the `NoWarn` above accepts.

- [.NET client guide](https://runtime.opensysml.org/clients/dotnet/)
- [.NET API reference](https://runtime.opensysml.org/reference/dotnet-api/)
- [Source and full README](https://github.com/Open-MBEE/OpenSysML/tree/main/client/dotnet)
