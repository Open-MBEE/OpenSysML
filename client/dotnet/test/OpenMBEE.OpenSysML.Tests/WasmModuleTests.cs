using System;
using System.Diagnostics;
using System.IO;
using System.Linq;
using System.Text;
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

    [Fact]
    public void AnOversizedModuleFileIsRefusedBeforeBuffering()
    {
        var directory = Directory.CreateTempSubdirectory("wasm-limit-");
        try
        {
            var path = Path.Combine(directory.FullName, "large.wasm");
            File.WriteAllBytes(path, new byte[65]);
            var source = ModuleSource.Resolve(new WasmEngineOptions { ModulePath = path }, _ => null);

            var refused = Assert.Throws<ServiceStartException>(() => source.Read(maxBytes: 64));

            Assert.Contains("exceeds the 64-byte limit", refused.Message, StringComparison.Ordinal);
            Assert.Equal(65, source.Read(maxBytes: 65).Length);
        }
        finally
        {
            directory.Delete(recursive: true);
        }
    }

    [Fact]
    public void OversizedModuleBytesAreRefused()
    {
        var source = ModuleSource.Resolve(new WasmEngineOptions { ModuleBytes = new byte[65] }, _ => null);

        var refused = Assert.Throws<ServiceStartException>(() => source.Read(maxBytes: 64));

        Assert.Contains("exceeds the 64-byte limit", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public void ModuleCacheEvictsOldestAndDisposesOnceReleased()
    {
        var cache = new ModuleCache<TrackingModule>(maxEntries: 2);
        var compilations = 0;

        TrackingModule Compile() => new(++compilations);

        var a = cache.Acquire("a", Compile);
        var b = cache.Acquire("b", Compile);
        var aModule = a.Module;
        var bModule = b.Module;
        Assert.Equal(2, cache.Count);

        using (var aHit = cache.Acquire("a", Compile))
        {
            Assert.Same(aModule, aHit.Module);
            Assert.Equal(2, compilations);
        }

        // b is now least recently used; c evicts b, but b stays alive until its lease is disposed.
        using (var c = cache.Acquire("c", Compile))
        {
            Assert.Equal(2, cache.Count);
            Assert.False(bModule.Disposed);
            Assert.False(aModule.Disposed);
        }

        b.Dispose();
        Assert.True(bModule.Disposed);
        Assert.False(aModule.Disposed);

        a.Dispose();
        Assert.False(aModule.Disposed);

        // Idle eviction disposes immediately.
        using (var d = cache.Acquire("d", Compile))
        {
            Assert.Equal(2, cache.Count);
            Assert.True(aModule.Disposed);
        }

        // Failed compilation is not cached and does not leak.
        Assert.Throws<InvalidOperationException>(() => cache.Acquire("bad", () => throw new InvalidOperationException("boom")));
        Assert.Equal(2, cache.Count);
    }

    [Fact]
    public async Task AnInfiniteLoopModuleIsStoppedByEpochInterruption()
    {
        Assert.SkipWhen(OperatingSystem.IsWindows(), "Windows is refused before a module runs.");
        var options = Wat("""
            (module
              (import "wasi_snapshot_preview1" "proc_exit" (func $exit (param i32)))
              (memory (export "memory") 1)
              (func (export "_start") (loop $forever (br $forever))))
            """);
        var source = ModuleSource.Resolve(options, _ => null);
        var transport = WasmTransport.Start(source, WasmtimeHost.Launch, NullLogger.Instance);
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        cancel.CancelAfter(TimeSpan.FromMilliseconds(100));

        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), cancel.Token));

        var disposeWatch = Stopwatch.StartNew();
        await transport.DisposeAsync();
        disposeWatch.Stop();

        Assert.True(transport.Exited.IsCompleted);
        Assert.True(disposeWatch.Elapsed < TimeSpan.FromSeconds(2), $"DisposeAsync took {disposeWatch.Elapsed}; epoch interruption did not stop the loop.");
    }

    private sealed class TrackingModule(int id) : IDisposable
    {
        internal int Id { get; } = id;

        internal bool Disposed { get; private set; }

        public void Dispose() => Disposed = true;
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
    public async Task ItAdvertisesRunLintOptionsAndHonorsTheLintSelection()
    {
        var connection = await engine.ConnectionAsync();
        var model = await connection.LoadContentAsync(
            await File.ReadAllTextAsync(Repository.PathOf("conformance", "fixtures", "lints.sysml"), Token), cancellationToken: Token);

        var enabled = await model.GetDiagnosticsAsync(new DiagnosticsOptions { EnableLint = ["rounded-real-literal"] }, Token);
        var disabled = await model.GetDiagnosticsAsync(new DiagnosticsOptions { DisableLint = ["undeclared-signal"] }, Token);

        Assert.True(connection.Capabilities.Has("run_lint_options"));
        Assert.Equal(["rounded-real-literal", "undeclared-signal"], enabled.Select(diagnostic => diagnostic.Code).Order(StringComparer.Ordinal));
        Assert.Empty(disabled);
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

    [Fact]
    public async Task CancellingARunningCallStopsGuestWorkAndEndsTheConnection()
    {
        var path = WasmGate.RequireModule();
        var source = ModuleSource.Resolve(new WasmEngineOptions { ModulePath = path }, _ => null);
        var transport = WasmTransport.Start(source, WasmtimeHost.Launch, NullLogger.Instance);
        await using var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);
        var loadedBeforeCancel = await connection.LoadContentAsync(Vehicle, cancellationToken: Token);
        var heavy = HeavyModel(15000);
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        cancel.CancelAfter(TimeSpan.FromMilliseconds(200));

        var cancelWatch = Stopwatch.StartNew();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => connection.LoadContentAsync(heavy, cancellationToken: cancel.Token));
        cancelWatch.Stop();
        Assert.True(cancelWatch.Elapsed < TimeSpan.FromSeconds(2), $"Cancel took {cancelWatch.Elapsed}.");

        // The interrupted Wasmtime instance must actually unwind and exit, not keep burning CPU for the full heavy call.
        await transport.Exited.WaitAsync(TimeSpan.FromSeconds(2), Token);

        // Existing model handles fail promptly with Unavailable (not a misleading NotFound from a silently wiped guest).
        var staleHandleWatch = Stopwatch.StartNew();
        var unavailable = await Assert.ThrowsAsync<TransportException>(() => loadedBeforeCancel.LookupAsync("P::car", Token));
        staleHandleWatch.Stop();
        Assert.Equal(StatusCode.Unavailable, unavailable.StatusCode);
        Assert.Contains("interrupted", unavailable.Message, StringComparison.Ordinal);
        Assert.True(staleHandleWatch.Elapsed < TimeSpan.FromSeconds(1), $"Follow-up call on ended connection took {staleHandleWatch.Elapsed}.");

        // Reopening uses the cached compiled module and answers promptly.
        var reopenWatch = Stopwatch.StartNew();
        await using var fresh = await WasmEngine.OpenAsync(new WasmEngineOptions { ModulePath = path }, Token);
        var model = await fresh.LoadContentAsync(Vehicle, cancellationToken: Token);
        reopenWatch.Stop();
        Assert.Equal("12", await MassAsync(model));
        Assert.True(reopenWatch.Elapsed < TimeSpan.FromSeconds(3), $"Reopen + next call after cancel took {reopenWatch.Elapsed}.");
    }

    [Fact]
    public async Task TimingOutARunningCallStopsGuestWorkAndEndsTheConnection()
    {
        var path = WasmGate.RequireModule();
        var source = ModuleSource.Resolve(new WasmEngineOptions { ModulePath = path }, _ => null);
        var transport = WasmTransport.Start(source, WasmtimeHost.Launch, NullLogger.Instance);
        await using var connection = await Connection.OpenInProcessAsync(
            transport, source.Address, new ConnectionOptions { RequestTimeout = TimeSpan.FromMilliseconds(1500) }, Token);
        var heavy = HeavyModel(15000);

        var timeoutWatch = Stopwatch.StartNew();
        var late = await Assert.ThrowsAsync<TransportException>(() => connection.LoadContentAsync(heavy, cancellationToken: Token));
        timeoutWatch.Stop();
        Assert.Equal(StatusCode.DeadlineExceeded, late.StatusCode);
        Assert.True(timeoutWatch.Elapsed < TimeSpan.FromSeconds(4), $"Timeout took {timeoutWatch.Elapsed}.");

        await transport.Exited.WaitAsync(TimeSpan.FromSeconds(2), Token);

        var unavailable = await Assert.ThrowsAsync<TransportException>(() => connection.LoadContentAsync(Vehicle, cancellationToken: Token));
        Assert.Equal(StatusCode.Unavailable, unavailable.StatusCode);
        Assert.Contains("interrupted", unavailable.Message, StringComparison.Ordinal);

        var reopenWatch = Stopwatch.StartNew();
        await using var fresh = await WasmEngine.OpenAsync(new WasmEngineOptions { ModulePath = path }, Token);
        var model = await fresh.LoadContentAsync(Vehicle, cancellationToken: Token);
        reopenWatch.Stop();
        Assert.Equal("12", await MassAsync(model));
        Assert.True(reopenWatch.Elapsed < TimeSpan.FromSeconds(3), $"Reopen + next call after timeout took {reopenWatch.Elapsed}.");
    }

    [Fact]
    public async Task DisposingWhileACallRunsStopsGuestWorkPromptly()
    {
        var source = ModuleSource.Resolve(new WasmEngineOptions { ModulePath = WasmGate.RequireModule() }, _ => null);
        var transport = WasmTransport.Start(source, WasmtimeHost.Launch, NullLogger.Instance);
        var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);
        var heavy = HeavyModel(15000);

        var running = connection.LoadContentAsync(heavy, cancellationToken: Token);
        await Task.Delay(TimeSpan.FromMilliseconds(200), Token);

        var disposeWatch = Stopwatch.StartNew();
        await connection.DisposeAsync();
        disposeWatch.Stop();

        Assert.True(transport.Exited.IsCompleted);
        Assert.True(disposeWatch.Elapsed < TimeSpan.FromSeconds(2), $"DisposeAsync during running call took {disposeWatch.Elapsed}.");
        await Assert.ThrowsAnyAsync<Exception>(() => running);
    }

    [Fact]
    public async Task CancellingOneConnectionDoesNotInterruptAnother()
    {
        var path = WasmGate.RequireModule();
        await using var first = await WasmEngine.OpenAsync(new WasmEngineOptions { ModulePath = path }, Token);
        await using var second = await WasmEngine.OpenAsync(new WasmEngineOptions { ModulePath = path }, Token);
        var heavy = HeavyModel(15000);
        var medium = HeavyModel(400);
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        cancel.CancelAfter(TimeSpan.FromMilliseconds(200));

        var firstCall = first.LoadContentAsync(heavy, cancellationToken: cancel.Token);
        var secondCall = second.LoadContentAsync(medium, cancellationToken: Token);

        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => firstCall);
        var secondModel = await secondCall;
        Assert.False(secondModel.HasErrors, string.Join("\n", secondModel.Errors));
    }

    [Fact]
    public async Task AConcurrentFailedCompileDoesNotEvictValidCachedModules()
    {
        var cache = new ModuleCache<TrackedModule>(maxEntries: 2);
        var moduleA = new TrackedModule();
        var moduleB = new TrackedModule();
        using (var first = cache.Acquire("a", () => moduleA))
        {
            Assert.Same(moduleA, first.Module);
        }

        using (var second = cache.Acquire("b", () => moduleB))
        {
            Assert.Same(moduleB, second.Module);
        }

        Assert.Equal(2, cache.Count);

        using var compiling = new ManualResetEventSlim();
        using var finishFailure = new ManualResetEventSlim();
        var failing = Task.Run(() => cache.Acquire("bad", () =>
        {
            compiling.Set();
            finishFailure.Wait(TimeSpan.FromSeconds(5));
            throw new InvalidOperationException("bad module");
        }));

        Assert.True(compiling.Wait(TimeSpan.FromSeconds(5), Token));

        // A concurrent cache hit while the failing compile is in flight must not evict "a".
        using (var hit = cache.Acquire("b", () => throw new InvalidOperationException("should hit cache")))
        {
            Assert.Same(moduleB, hit.Module);
        }

        finishFailure.Set();
        await Assert.ThrowsAsync<InvalidOperationException>(() => failing);

        Assert.Equal(2, cache.Count);
        Assert.False(moduleA.Disposed);
        Assert.False(moduleB.Disposed);
    }

    private sealed class TrackedModule : IDisposable
    {
        internal bool Disposed { get; private set; }

        public void Dispose() => Disposed = true;
    }

    private static string HeavyModel(int packages)
    {
        var builder = new StringBuilder(packages * 48);
        for (var i = 0; i < packages; i++)
        {
            builder.Append("package P").Append(i).Append(" { part def A").Append(i).Append(" { attribute x = 1 + 2; } }\n");
        }

        return builder.ToString();
    }

    private static async Task<string> MassAsync(Model model)
    {
        var car = await model.LookupAsync("P::car", Token);
        return (await model.EvalAsync("mass", new EvalOptions { SubjectSymbolId = car.Id }, Token)).ToString();
    }
}
