using System;
using System.Linq;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Threading;
using Microsoft.Win32.SafeHandles;
using Wasmtime;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>Starts modules under Wasmtime: one engine per process, a bounded LRU cache of compiled modules, one store per connection.</summary>
internal static class WasmtimeHost
{
    /// <summary>The one import module a wasip1 build may name.</summary>
    internal const string WasiImports = "wasi_snapshot_preview1";

    /// <summary>The most compiled modules kept in memory at once.</summary>
    internal const int MaxCachedModules = 4;

    private static readonly Lazy<Engine> SharedEngine = new(() =>
    {
        using var config = new Config().WithEpochInterruption(true);
        return new Engine(config);
    });

    private static readonly ModuleCache<Module> Modules = new(MaxCachedModules);

    /// <inheritdoc cref="ModuleLauncher"/>
    internal static ModuleRun Launch(ModuleSource source, SafePipeHandle input, OutputSink output)
    {
        if (!OperatingSystem.IsLinux() && !OperatingSystem.IsMacOS())
        {
            throw new UnsupportedPlatformException(
                RuntimeInformation.RuntimeIdentifier,
                $"The in-process engine runs on Linux and macOS, where Wasmtime reads the module's input from /dev/fd; {RuntimeInformation.RuntimeIdentifier} "
                + "has none, so connect to a sysml-grpc service with Connection.OpenAsync instead.");
        }

        var engine = Engine();
        var lease = Compile(engine, source);
        Linker? linker = null;
        Store? store = null;
        var started = false;
        try
        {
            var interrupted = new InterruptFlag();
            linker = new Linker(engine);
            store = new Store(engine);
            store.SetEpochDeadline(1);
            store.SetEpochDeadlineCallback(_ => Volatile.Read(ref interrupted.Requested) != 0 ? throw new OperationCanceledException() : 1ul);
            linker.DefineWasi();
            store.SetWasiConfiguration(new WasiConfiguration()
                .WithArg("sysml-wasm")
                .WithEnvironmentVariable("PWD", Environment.CurrentDirectory)
                .WithPreopenedDirectory("/", "/", true)
                .WithStandardInput($"/dev/fd/{input.DangerousGetHandle().ToInt32()}")
                .WithStandardOutputCallback(data => output(data))
                .WithInheritedStandardError());
            var instance = linker.Instantiate(store, lease.Module);
            var start = instance.GetAction("_start") ?? throw new ServiceStartException(
                $"The sysml-wasm module {source.Label} has no _start: it is not a wasip1 command module; build one with make build-wasm-wasip1.");
            started = true;
            return new ModuleRun(
                () => Run(start, store, linker, lease, interrupted),
                () =>
                {
                    Volatile.Write(ref interrupted.Requested, 1);
                    engine.IncrementEpoch();
                });
        }
        catch (WasmtimeException e)
        {
            throw new ServiceStartException($"The sysml-wasm module {source.Label} could not be started: {e.Message}", e);
        }
        finally
        {
            if (!started)
            {
                store?.Dispose();
                linker?.Dispose();
                lease.Dispose();
            }
        }
    }

    private static Engine Engine()
    {
        try
        {
            return SharedEngine.Value;
        }
        catch (Exception e) when (e is DllNotFoundException or TypeInitializationException or BadImageFormatException or EntryPointNotFoundException)
        {
            throw new UnsupportedPlatformException(
                RuntimeInformation.RuntimeIdentifier,
                $"Wasmtime has no native library this process can load on {RuntimeInformation.RuntimeIdentifier}: {e.Message}");
        }
    }

    private static ModuleCache<Module>.Lease Compile(Engine engine, ModuleSource source)
    {
        var bytes = source.Read();
        var key = Convert.ToHexStringLower(SHA256.HashData(bytes.Span));
        return Modules.Acquire(key, () => CompileNew(engine, source, bytes));
    }

    private static Module CompileNew(Engine engine, ModuleSource source, ReadOnlyMemory<byte> bytes)
    {
        Module module;
        try
        {
            module = Module.FromBytes(engine, "sysml-wasm", bytes.Span);
        }
        catch (WasmtimeException e)
        {
            throw new ServiceStartException($"The sysml-wasm module {source.Label} is not a WebAssembly module Wasmtime can compile: {e.Message}", e);
        }

        var foreign = module.Imports.Select(i => i.ModuleName).Where(name => name != WasiImports).Distinct().Order(StringComparer.Ordinal).ToList();
        if (foreign.Count > 0)
        {
            module.Dispose();
            throw new ServiceStartException(
                $"The sysml-wasm module {source.Label} is not a wasip1 build: it imports {string.Join(", ", foreign)}, where a wasip1 build imports "
                + $"{WasiImports} alone; build one with make build-wasm-wasip1.");
        }

        return module;
    }

    private static string Run(Action start, Store store, Linker linker, ModuleCache<Module>.Lease lease, InterruptFlag interrupted)
    {
        try
        {
            if (Volatile.Read(ref interrupted.Requested) != 0)
            {
                return "interrupted";
            }

            start();
            return "exited";
        }
        catch (WasmtimeException e) when (Volatile.Read(ref interrupted.Requested) != 0 || e.InnerException is OperationCanceledException)
        {
            return "interrupted";
        }
        catch (WasmtimeException e) when (e.ExitCode is { } code)
        {
            return code == 0 ? "exited" : $"exited with status {code}";
        }
        catch (WasmtimeException e)
        {
            return $"trapped: {e.Message}";
        }
        finally
        {
            store.Dispose();
            linker.Dispose();
            lease.Dispose();
        }
    }

    private sealed class InterruptFlag
    {
        internal int Requested;
    }
}
