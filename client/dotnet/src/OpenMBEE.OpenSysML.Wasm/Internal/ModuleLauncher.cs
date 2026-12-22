using System;
using Microsoft.Win32.SafeHandles;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>Takes bytes the module wrote to its standard output, on the thread running it.</summary>
/// <param name="data">The bytes, valid only during the call.</param>
internal delegate void OutputSink(ReadOnlySpan<byte> data);

/// <summary>Runs a started module until it ends, then releases what it holds.</summary>
/// <returns>How it ended, as a phrase after "the sysml-wasm module ...": "exited", "trapped: ...".</returns>
internal delegate string ModuleRun();

/// <summary>Compiles and instantiates a module reading <paramref name="input"/> and writing to <paramref name="output"/>.</summary>
/// <param name="source">The module.</param>
/// <param name="input">The read end of the pipe the transport writes calls to; the transport closes its copy once this returns.</param>
/// <param name="output">Where the module's standard output goes.</param>
/// <returns>What runs it.</returns>
/// <exception cref="ServiceStartException">The module cannot be started.</exception>
/// <exception cref="UnsupportedPlatformException">This platform cannot run it.</exception>
internal delegate ModuleRun ModuleLauncher(ModuleSource source, SafePipeHandle input, OutputSink output);
