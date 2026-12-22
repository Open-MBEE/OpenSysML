using System;
using System.IO;
using System.Security.Cryptography;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>The module a connection runs: a file, or bytes the application gave.</summary>
internal sealed class ModuleSource
{
    private readonly string? path;
    private readonly ReadOnlyMemory<byte> bytes;

    private ModuleSource(string? path, ReadOnlyMemory<byte> bytes, string label, Uri address)
    {
        this.path = path;
        this.bytes = bytes;
        Label = label;
        Address = address;
    }

    /// <summary>What names the module in a message, after "the sysml-wasm module".</summary>
    internal string Label { get; }

    /// <summary>The connection's address: the module's <c>file:</c> URI, or a <c>urn:sha256:</c> URI of its bytes.</summary>
    internal Uri Address { get; }

    /// <summary>The module the options name, or <see cref="WasmEngineOptions.ModuleVariable"/> when they name none.</summary>
    /// <exception cref="ServiceStartException">Nothing names a module.</exception>
    internal static ModuleSource Resolve(WasmEngineOptions options, Func<string, string?> environment)
    {
        if (options.ModuleBytes is { } given)
        {
            var digest = Convert.ToHexStringLower(SHA256.HashData(given.Span));
            return new ModuleSource(null, given, $"of {given.Length} bytes given as WasmEngineOptions.ModuleBytes", new Uri($"urn:sha256:{digest}"));
        }

        var named = options.ModulePath ?? environment(WasmEngineOptions.ModuleVariable);
        if (string.IsNullOrWhiteSpace(named))
        {
            throw new ServiceStartException(
                $"No sysml-wasm module is named: set WasmEngineOptions.ModulePath or ModuleBytes, or ${WasmEngineOptions.ModuleVariable}, "
                + "to a wasip1 build (make build-wasm-wasip1 writes bin/wasm/wasip1/sysml-wasm.wasm).");
        }

        var full = Path.GetFullPath(named);
        return new ModuleSource(full, default, $"at {full}", new Uri(full));
    }

    /// <summary>The module's bytes.</summary>
    /// <exception cref="ServiceStartException">The file cannot be read.</exception>
    internal ReadOnlyMemory<byte> Read()
    {
        if (path is null)
        {
            return bytes;
        }

        try
        {
            return File.ReadAllBytes(path);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            throw new ServiceStartException($"No sysml-wasm module can be read at {path}: {e.Message}", e);
        }
    }
}
