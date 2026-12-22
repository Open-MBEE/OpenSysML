using System;
using System.IO;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Extensions.Logging.Abstractions;
using OpenMBEE.OpenSysML.Wasm;
using OpenMBEE.OpenSysML.Wasm.Internal;
using Wasmtime;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>Modules Wasmtime is handed: small ones written here for each way a module can be wrong, and nothing else.</summary>
[Trait(Category.Name, Category.Unit)]
public sealed class WasmHostTests
{
    private static CancellationToken Token => TestContext.Current.CancellationToken;

    [Fact]
    public async Task WindowsIsRefusedForWantOfDevFd()
    {
        Assert.SkipUnless(OperatingSystem.IsWindows(), "Linux and macOS run the module.");

        var refused = await Assert.ThrowsAsync<UnsupportedPlatformException>(() => WasmEngine.OpenAsync(new WasmEngineOptions { ModuleBytes = new byte[] { 0 } }, Token));

        Assert.Contains("Connection.OpenAsync", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task BytesThatAreNotWebAssemblyAreRefused()
    {
        var refused = await RefusedAsync(new WasmEngineOptions { ModuleBytes = "not a module"u8.ToArray() });

        Assert.Contains("is not a WebAssembly module Wasmtime can compile", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task AMissingModuleIsNamed()
    {
        var path = Path.Combine(Path.GetTempPath(), $"absent-{Guid.NewGuid():N}.wasm");

        var refused = await RefusedAsync(new WasmEngineOptions { ModulePath = path });

        Assert.Contains($"No sysml-wasm module can be read at {path}", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task AJsBuildIsToldApartFromAWasip1One()
    {
        var refused = await RefusedAsync(Wat("""(module (import "gojs" "runtime.wasmExit" (func (param i32))) (func (export "run")))"""));

        Assert.Contains("is not a wasip1 build: it imports gojs, where a wasip1 build imports wasi_snapshot_preview1 alone", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task AModuleWithoutAStartIsRefused()
    {
        var refused = await RefusedAsync(Wat("""(module (import "wasi_snapshot_preview1" "proc_exit" (func (param i32))))"""));

        Assert.Contains("has no _start", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task AModuleThatExitsBeforeAnsweringFailsTheOpenWithItsStatus()
    {
        Assert.SkipWhen(OperatingSystem.IsWindows(), "Windows is refused before a module runs.");
        var options = Wat("""
            (module
              (import "wasi_snapshot_preview1" "proc_exit" (func $exit (param i32)))
              (memory (export "memory") 1)
              (func (export "_start") (call $exit (i32.const 3))))
            """);

        var failed = await Assert.ThrowsAnyAsync<OpenSysMLException>(() => WasmEngine.OpenAsync(options, Token));

        Assert.Contains("exited with status 3", failed.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task AModuleThatTrapsFailsTheOpenSayingSo()
    {
        Assert.SkipWhen(OperatingSystem.IsWindows(), "Windows is refused before a module runs.");
        var options = Wat("""
            (module
              (import "wasi_snapshot_preview1" "proc_exit" (func (param i32)))
              (memory (export "memory") 1)
              (func (export "_start") unreachable))
            """);

        var failed = await Assert.ThrowsAnyAsync<OpenSysMLException>(() => WasmEngine.OpenAsync(options, Token));

        Assert.Contains("trapped", failed.Message, StringComparison.Ordinal);
    }

    private static WasmEngineOptions Wat(string text) => new() { ModuleBytes = Module.ConvertText(text) };

    private static async Task<ServiceStartException> RefusedAsync(WasmEngineOptions options)
    {
        Assert.SkipWhen(OperatingSystem.IsWindows(), "Windows is refused before a module is read.");
        return await Assert.ThrowsAsync<ServiceStartException>(() => WasmEngine.OpenAsync(options, Token));
    }
}

/// <summary>One in-process engine, on the wasip1 sysml-wasm build <see cref="WasmGate"/> finds, shared by a class's tests.</summary>
public sealed class WasmEngineFixture : IAsyncDisposable
{
    private readonly Lazy<Task<Connection>> connection = new(() => WasmEngine.OpenAsync(new WasmEngineOptions { ModulePath = WasmGate.RequireModule() }));

    /// <summary>The engine's connection; skips or fails the test without a module.</summary>
    internal Task<Connection> ConnectionAsync()
    {
        WasmGate.RequireModule();
        return connection.Value;
    }

    public async ValueTask DisposeAsync()
    {
        if (connection.IsValueCreated && connection.Value.IsCompletedSuccessfully)
        {
            await (await connection.Value).DisposeAsync();
        }
    }
}

/// <summary>The in-process engine against the real sysml-wasm.</summary>
[Trait(Category.Name, Category.Integration)]
public sealed class WasmModuleTests(WasmEngineFixture engine) : IClassFixture<WasmEngineFixture>
{
    private const string Vehicle = """
        package P {
            part def Vehicle { attribute mass = 3 * 4; }
            part car : Vehicle;
        }
        """;

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    [Fact]
    public async Task ItReportsItsReleaseAndTheCapabilitiesItServes()
    {
        var connection = await engine.ConnectionAsync();

        Assert.False(string.IsNullOrEmpty(connection.ServerInfo.Version));
        Assert.All(["parse_sources", "render_view", "state_trace"], capability => Assert.True(connection.Capabilities.Has(capability), capability));
        Assert.Equal(Protocol.Wasm, connection.Protocol);
    }

    [Fact]
    public async Task AModelLoadsAndEvaluates()
    {
        var model = await (await engine.ConnectionAsync()).LoadContentAsync(Vehicle, cancellationToken: Token);

        Assert.False(model.HasErrors, string.Join("\n", model.Errors));
        Assert.Equal("12", await MassAsync(model));
        Assert.Equal("Vehicle", (await model.LookupAsync("P::Vehicle", Token)).Name);
    }

    [Fact]
    public async Task DiagnosticsAreTyped()
    {
        var model = await (await engine.ConnectionAsync()).LoadContentAsync("package P { part def A { }", cancellationToken: Token);

        Assert.True(model.HasErrors);
        Assert.All(model.Errors, diagnostic => Assert.Equal(DiagnosticSeverity.Error, diagnostic.Severity));
    }

    [Fact]
    public async Task AFileLoadsByAbsoluteAndRelativePath()
    {
        var connection = await engine.ConnectionAsync();
        var directory = Directory.CreateTempSubdirectory("wasm-");
        try
        {
            var source = Path.Combine(directory.FullName, "vehicle.sysml");
            await File.WriteAllTextAsync(source, Vehicle, Token);

            var byAbsolute = await connection.LoadAsync(source, cancellationToken: Token);
            var byRelative = await connection.LoadAsync(Path.GetRelativePath(Environment.CurrentDirectory, source), cancellationToken: Token);

            Assert.Equal("12", await MassAsync(byAbsolute));
            Assert.Equal("12", await MassAsync(byRelative));
        }
        finally
        {
            directory.Delete(recursive: true);
        }
    }

    [Fact]
    public async Task AMissingFileRaisesModelFileNotFound()
    {
        var connection = await engine.ConnectionAsync();

        await Assert.ThrowsAsync<ModelFileNotFoundException>(() => connection.LoadAsync(Path.Combine(Path.GetTempPath(), $"absent-{Guid.NewGuid():N}.sysml"), cancellationToken: Token));
    }

    [Fact]
    public async Task AFailedEvaluationRaisesAndTheModuleServesOn()
    {
        var model = await (await engine.ConnectionAsync()).LoadContentAsync(Vehicle, cancellationToken: Token);

        await Assert.ThrowsAnyAsync<OpenSysMLException>(() => model.EvalAsync("P::nothing", cancellationToken: Token));

        Assert.Equal("12", await MassAsync(model));
    }

    [Fact]
    public async Task AMethodOnlyTheServiceServesIsRefusedNamingIt()
    {
        var connection = await engine.ConnectionAsync();

        var refused = await Assert.ThrowsAsync<ServiceException>(() => connection.CallAsync<Wire.ListEnginesRequest, Wire.ListEnginesResponse>(
            "ListEngines", new Wire.ListEnginesRequest(), Token));

        Assert.Equal(StatusCode.Unimplemented, refused.StatusCode);
        Assert.Contains("sysml-grpc", refused.ServiceMessage, StringComparison.Ordinal);
    }

    [Fact]
    public async Task ItParsesAsTheNativeServiceDoes()
    {
        var wasm = await engine.ConnectionAsync();
        var binary = ServiceGate.FromProcess.RequireBinary();
        await using var native = await Connection.OpenAsync(new ConnectionOptions { BinaryPath = binary, IsolatedService = true }, Token);

        var expected = await native.LoadContentAsync(Vehicle, cancellationToken: Token);
        var actual = await wasm.LoadContentAsync(Vehicle, cancellationToken: Token);

        Assert.Equal(expected.Hash, actual.Hash);
    }

    [Fact]
    public async Task TheModuleRunsFromItsBytes()
    {
        var path = WasmGate.RequireModule();

        await using var connection = await WasmEngine.OpenAsync(new WasmEngineOptions { ModuleBytes = await File.ReadAllBytesAsync(path, Token) }, Token);

        Assert.Equal((await engine.ConnectionAsync()).ServerInfo, connection.ServerInfo);
        Assert.StartsWith("urn:sha256:", connection.Address.ToString(), StringComparison.Ordinal);
    }

    [Fact]
    public async Task ClosingStopsTheModule()
    {
        var source = ModuleSource.Resolve(new WasmEngineOptions { ModulePath = WasmGate.RequireModule() }, _ => null);
        var transport = WasmTransport.Start(source, WasmtimeHost.Launch, NullLogger.Instance);
        var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);
        Assert.Equal("12", await MassAsync(await connection.LoadContentAsync(Vehicle, cancellationToken: Token)));

        await connection.DisposeAsync();

        Assert.True(transport.Exited.IsCompleted);
        await Assert.ThrowsAsync<ObjectDisposedException>(() => connection.LoadContentAsync(Vehicle, cancellationToken: Token));
    }

    private static async Task<string> MassAsync(Model model)
    {
        var car = await model.LookupAsync("P::car", Token);
        return (await model.EvalAsync("mass", new EvalOptions { SubjectSymbolId = car.Id }, Token)).ToString();
    }
}
