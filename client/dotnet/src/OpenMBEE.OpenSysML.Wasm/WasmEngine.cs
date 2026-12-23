using System;
using System.Threading;
using System.Threading.Tasks;
using OpenMBEE.OpenSysML.Wasm.Internal;

namespace OpenMBEE.OpenSysML.Wasm;

/// <summary>
/// Opens connections to the in-process engine: a wasip1 build of <c>sysml-wasm</c> that this process runs
/// under Wasmtime, with no service to start or reach.
/// </summary>
/// <remarks>
/// <para>
/// The connection is the client's own <see cref="Connection"/>, speaking <see cref="Protocol.Wasm"/>: its typed
/// calls, errors, deadlines, version and capability checks are those of a service connection. The module serves
/// what <see cref="Connection.ServerInfo"/> lists, which is parsing, symbol facts, evaluation, execution and
/// rendering; a call it does not serve fails with <see cref="CapabilityException"/> before it is sent, or with
/// <see cref="ServiceException"/> of <see cref="StatusCode.Unimplemented"/> naming <c>sysml-grpc</c>. A module
/// that does not advertise <c>run_lint_options</c> would ignore a run's seed, draw policy or clock step and a
/// lint selection, so a call setting one fails the same way before it is sent.
/// </para>
/// <para>
/// Each connection runs its own instance of the module, on a thread of its own, one call at a time; a compiled
/// module is shared by every connection to the same bytes. The module reads the host's files, so paths in calls
/// are the host's, a relative one resolved against the current directory. Wasmtime is handed the module's input
/// as a <c>/dev/fd</c> path, which Linux and macOS have: elsewhere the open fails with
/// <see cref="UnsupportedPlatformException"/>.
/// </para>
/// </remarks>
public static class WasmEngine
{
    /// <summary>Starts the module and opens a connection to it.</summary>
    /// <param name="options">Which module to run and what it must be; null for the defaults.</param>
    /// <param name="cancellationToken">Cancels the open, though not a compile under way.</param>
    /// <returns>The open connection, which stops the module when disposed.</returns>
    /// <exception cref="ArgumentException">An option is invalid.</exception>
    /// <exception cref="ServiceStartException">
    /// No module is named, it cannot be read, or it is not a wasip1 <c>sysml-wasm</c> Wasmtime can run.
    /// </exception>
    /// <exception cref="UnsupportedPlatformException">Wasmtime cannot run the module on this platform.</exception>
    /// <exception cref="StaleServiceException">The module is not <see cref="WasmEngineOptions.Version"/>.</exception>
    /// <exception cref="CapabilityException">The module lacks a <see cref="WasmEngineOptions.RequireCapabilities"/>.</exception>
    public static Task<Connection> OpenAsync(WasmEngineOptions? options = null, CancellationToken cancellationToken = default) =>
        OpenAsync(options, Environment.GetEnvironmentVariable, WasmtimeHost.Launch, cancellationToken);

    internal static async Task<Connection> OpenAsync(
        WasmEngineOptions? options,
        Func<string, string?> environment,
        ModuleLauncher launch,
        CancellationToken cancellationToken)
    {
        options ??= new WasmEngineOptions();
        var connectionOptions = options.ToConnectionOptions();
        var source = ModuleSource.Resolve(options, environment);
        cancellationToken.ThrowIfCancellationRequested();
        var transport = await Task.Run(() => WasmTransport.Start(source, launch, options.Logger), CancellationToken.None).ConfigureAwait(false);
        if (cancellationToken.IsCancellationRequested)
        {
            await transport.DisposeAsync().ConfigureAwait(false);
            cancellationToken.ThrowIfCancellationRequested();
        }

        return await Connection.OpenInProcessAsync(transport, source.Address, connectionOptions, cancellationToken).ConfigureAwait(false);
    }
}
