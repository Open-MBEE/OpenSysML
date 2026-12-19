# OpenMBEE.OpenSysML.Service

The `sysml-grpc` service of an [OpenSysML](https://github.com/Open-MBEE/OpenSysML) release, packaged
for the [`OpenMBEE.OpenSysML`](https://www.nuget.org/packages/OpenMBEE.OpenSysML) .NET client.

An application that references `OpenMBEE.OpenSysML.Service` (every platform) or one
`OpenMBEE.OpenSysML.Service.<rid>` (`linux-x64`, `linux-arm64`, `osx-x64`, `osx-arm64`, `win-x64`)
gets the binary under `runtimes/<rid>/native/` of its output. A client of the same version starts
it as its private service instead of downloading the release, so nothing is fetched at run time.

The binary is the one the release publishes, byte for byte: its SHA-256 is the line of the
release's signed `SHA256SUMS.txt` for `sysml-grpc-<os>-<arch>`.

See the [.NET client guide](https://runtime.opensysml.org/clients/dotnet/).
