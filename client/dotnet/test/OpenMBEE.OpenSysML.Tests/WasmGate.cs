using System;
using System.ComponentModel;
using System.Diagnostics;
using System.IO;
using OpenMBEE.OpenSysML.Wasm;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// The wasip1 sysml-wasm build the in-process engine tests run, and what its absence means: the one
/// $OPENSYSML_WASM_WASIP1 names, or one built once with Go into client/dotnet/build/wasm. A developer without
/// either skips those tests; where OPENSYSML_REQUIRE_WASM promised the engine, as CI does, the skip fails instead.
/// </summary>
internal static class WasmGate
{
    /// <summary>Set where the module is provided, so its absence fails instead of skipping.</summary>
    internal const string RequireVariable = "OPENSYSML_REQUIRE_WASM";

    private static readonly Lazy<(string? Module, string? Reason)> Located = new(Locate);

    /// <summary>The full path of the module; skips or fails the running test without one.</summary>
    internal static string RequireModule()
    {
        Assert.SkipWhen(OperatingSystem.IsWindows(), "Wasmtime runs the module on Linux and macOS alone; Windows is refused, which a unit test checks.");
        var (module, reason) = Located.Value;
        if (module is not null)
        {
            return module;
        }

        var value = Environment.GetEnvironmentVariable(RequireVariable)?.Trim();
        if (!(string.IsNullOrEmpty(value) || value == "0" || string.Equals(value, "false", StringComparison.OrdinalIgnoreCase)
            || string.Equals(value, "no", StringComparison.OrdinalIgnoreCase)))
        {
            Assert.Fail($"${RequireVariable} is set, so the in-process engine must run, but {reason}.");
        }

        Assert.Skip(reason!);
        throw new InvalidOperationException("Assert.Skip returned.");
    }

    private static (string? Module, string? Reason) Locate()
    {
        var named = Environment.GetEnvironmentVariable(WasmEngineOptions.ModuleVariable);
        if (!string.IsNullOrWhiteSpace(named))
        {
            return File.Exists(named) ? (Path.GetFullPath(named), null) : (null, $"${WasmEngineOptions.ModuleVariable} names {named}, which is not a file");
        }

        var root = RepositoryRoot();
        if (root is null)
        {
            return (null, $"${WasmEngineOptions.ModuleVariable} names no build, and no checkout holds this test to build one in");
        }

        var output = Path.Combine(root, "client", "dotnet", "build", "wasm", "sysml-wasm.wasm");
        if (File.Exists(output))
        {
            return (output, null);
        }

        Directory.CreateDirectory(Path.GetDirectoryName(output)!);
        var staged = $"{output}.{Environment.ProcessId}.stage";
        var start = new ProcessStartInfo("go") { WorkingDirectory = root, UseShellExecute = false, RedirectStandardError = true };
        foreach (var argument in new[] { "build", "-trimpath", "-ldflags=-s -w", "-o", staged, "./cmd/sysml-wasm" })
        {
            start.ArgumentList.Add(argument);
        }

        start.Environment["GOOS"] = "wasip1";
        start.Environment["GOARCH"] = "wasm";
        try
        {
            using var build = Process.Start(start) ?? throw new InvalidOperationException("go did not start.");
            var errors = build.StandardError.ReadToEnd();
            build.WaitForExit();
            if (build.ExitCode != 0)
            {
                throw new InvalidOperationException($"go build of sysml-wasm for wasip1 exited with {build.ExitCode}: {errors}");
            }

            File.Move(staged, output, overwrite: true);
            return (output, null);
        }
        catch (Win32Exception)
        {
            return (null, $"Go is unavailable to build sysml-wasm, and ${WasmEngineOptions.ModuleVariable} names no build");
        }
        finally
        {
            File.Delete(staged);
        }
    }

    private static string? RepositoryRoot()
    {
        for (var directory = new DirectoryInfo(AppContext.BaseDirectory); directory is not null; directory = directory.Parent)
        {
            if (File.Exists(Path.Combine(directory.FullName, "go.mod")) && Directory.Exists(Path.Combine(directory.FullName, "cmd", "sysml-wasm")))
            {
                return directory.FullName;
            }
        }

        return null;
    }
}
