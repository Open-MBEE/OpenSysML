using System;
using System.Collections.Generic;
using System.Linq;
using Microsoft.Extensions.Logging;
using Microsoft.Extensions.Logging.Abstractions;

namespace OpenMBEE.OpenSysML.Wasm;

/// <summary>Which module <see cref="WasmEngine.OpenAsync(WasmEngineOptions?, System.Threading.CancellationToken)"/> runs and what it must be.</summary>
/// <remarks>
/// None of the service's options or environment apply: there is no address, token, protocol, private service
/// or user library, and <see cref="ConnectionOptions.VersionVariable"/> is not read.
/// </remarks>
public sealed class WasmEngineOptions
{
    /// <summary>
    /// The environment variable naming the module when neither <see cref="ModulePath"/> nor <see cref="ModuleBytes"/>
    /// is set: the path of a wasip1 build of <c>sysml-wasm</c>, which <c>make build-wasm-wasip1</c> writes to
    /// <c>bin/wasm/wasip1/sysml-wasm.wasm</c>.
    /// </summary>
    public const string ModuleVariable = "OPENSYSML_WASM_WASIP1";

    private IReadOnlyList<string> requireCapabilities = [];
    private ILogger logger = NullLogger.Instance;

    /// <summary>
    /// The path of the module, relative to the current directory or absolute, or null for <see cref="ModuleBytes"/>
    /// or else the path <see cref="ModuleVariable"/> names.
    /// </summary>
    public string? ModulePath { get; init; }

    /// <summary>The module itself, or null for <see cref="ModulePath"/>. Setting both fails the open.</summary>
    public ReadOnlyMemory<byte>? ModuleBytes { get; init; }

    /// <summary>
    /// The exact build version the module must report, or null for any. A module that reports another fails the
    /// open with <see cref="StaleServiceException"/>.
    /// </summary>
    public string? Version { get; init; }

    /// <summary>
    /// Capabilities the module must advertise; a missing one fails the open with <see cref="CapabilityException"/>.
    /// A repeated name counts once.
    /// </summary>
    public IReadOnlyList<string> RequireCapabilities
    {
        get => requireCapabilities;
        init
        {
            ArgumentNullException.ThrowIfNull(value);
            if (value.Contains(null!))
            {
                throw new ArgumentException("A required capability is null.", nameof(value));
            }

            requireCapabilities = [.. value.Distinct(StringComparer.Ordinal).Order(StringComparer.Ordinal)];
        }
    }

    /// <summary>
    /// How long a call may take, <see cref="ConnectionOptions.DefaultRequestTimeout"/> by default. The module runs
    /// one call at a time, so a call also waits for the ones sent before it.
    /// </summary>
    public TimeSpan RequestTimeout { get; init; } = ConnectionOptions.DefaultRequestTimeout;

    /// <summary>Where the connection logs; <see cref="NullLogger.Instance"/> by default.</summary>
    public ILogger Logger
    {
        get => logger;
        init => logger = value ?? throw new ArgumentNullException(nameof(value));
    }

    /// <summary>Refuses options no engine can use and gives the connection the ones it reads.</summary>
    /// <exception cref="ArgumentException">An option is invalid.</exception>
    internal ConnectionOptions ToConnectionOptions()
    {
        if (ModulePath is not null && ModuleBytes is not null)
        {
            throw new ArgumentException("WasmEngineOptions names the module twice: set ModulePath or ModuleBytes, not both.");
        }

        if (ModulePath is not null && string.IsNullOrWhiteSpace(ModulePath))
        {
            throw new ArgumentException("WasmEngineOptions.ModulePath is blank; leave it null to use ModuleBytes or $" + ModuleVariable + ".");
        }

        if (RequestTimeout <= TimeSpan.Zero || RequestTimeout > ConnectionOptions.MaxRequestTimeout)
        {
            throw new ArgumentException(
                $"WasmEngineOptions.RequestTimeout is {RequestTimeout}; it must be positive and at most {ConnectionOptions.MaxRequestTimeout}.");
        }

        var options = new ConnectionOptions
        {
            Version = Version,
            RequireCapabilities = RequireCapabilities,
            RequestTimeout = RequestTimeout,
            Logger = Logger,
        };
        options.Validate();
        return options;
    }
}
