using System;
using Microsoft.Win32.SafeHandles;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>Takes bytes the module wrote to its standard output, on the thread running it.</summary>
/// <param name="data">The bytes, valid only during the call.</param>
internal delegate void OutputSink(ReadOnlySpan<byte> data);

/// <summary>A started module: runs until it ends, and can be interrupted from another thread.</summary>
/// <param name="Run">Runs the module until it ends, then releases what it holds; returns how it ended ("exited", "trapped: ...", "interrupted").</param>
/// <param name="Interrupt">Signals the running module to stop promptly; safe to call from any thread and more than once.</param>
internal sealed record ModuleRun(Func<string> Run, Action Interrupt);

/// <summary>Compiles and instantiates a module reading <paramref name="input"/> and writing to <paramref name="output"/>.</summary>
/// <param name="source">The module.</param>
/// <param name="input">The read end of the pipe the transport writes calls to; the transport closes its copy once this returns.</param>
/// <param name="output">Where the module's standard output goes.</param>
/// <returns>What runs it.</returns>
/// <exception cref="ServiceStartException">The module cannot be started.</exception>
/// <exception cref="UnsupportedPlatformException">This platform cannot run it.</exception>
internal delegate ModuleRun ModuleLauncher(ModuleSource source, SafePipeHandle input, OutputSink output);
