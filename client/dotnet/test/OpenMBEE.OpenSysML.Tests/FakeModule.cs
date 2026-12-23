using System;
using System.Collections.Concurrent;
using System.ComponentModel;
using System.Globalization;
using System.IO;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Text;
using System.Text.Json;
using System.Threading.Tasks;
using Microsoft.Win32.SafeHandles;
using OpenMBEE.OpenSysML.Wasm.Internal;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>One call the fake module read: its header block, id, method, params and whole body.</summary>
internal sealed record FakeCall(string Header, long Id, string Method, JsonElement Params, string Body);

/// <summary>
/// A stand-in for sysml-wasm behind the in-process transport: it reads frames from the pipe the transport writes,
/// on the transport's own runner thread, and writes answers through the output sink as Wasmtime would.
/// </summary>
/// <param name="handle">Answers each call; null answers GetServerInfo with <see cref="ServerInfo"/> and refuses the rest.</param>
internal sealed partial class FakeModule(Action<FakeModule, FakeCall>? handle = null)
{
    internal const string ServerInfo = """{"version":"v1.2.3","capabilities":["parse_sources","evaluate"]}""";

    private const uint DuplicateSameAccess = 2;
    private static readonly IntPtr CurrentProcess = new(-1);

    private readonly Action<FakeModule, FakeCall> handle = handle ?? Default;
    private readonly TaskCompletionSource inputClosed = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private OutputSink? output;
    private string? stop;

    /// <summary>Every call read, in order.</summary>
    internal ConcurrentQueue<FakeCall> Calls { get; } = new();

    /// <summary>The module the transport asked for.</summary>
    internal ModuleSource? Source { get; private set; }

    /// <summary>Completes when the module reads the end of its input.</summary>
    internal Task InputClosed => inputClosed.Task;

    /// <summary>Answers GetServerInfo and refuses every other method as the real module refuses a service's.</summary>
    internal static void Default(FakeModule module, FakeCall call)
    {
        if (call.Method == "GetServerInfo")
        {
            module.Answer(call.Id, ServerInfo);
        }
        else
        {
            module.Refuse(call.Id, 12, $"{call.Method} is served by sysml-grpc");
        }
    }

    /// <summary>How many times the transport launched an instance of this fake module.</summary>
    internal int Launches { get; private set; }

    /// <summary>How many times the transport interrupted an instance of this fake module.</summary>
    internal int Interrupts { get; private set; }

    /// <summary>Starts the fake by duplicating the pipe's read end so the transport can close its own handle.</summary>
    internal ModuleRun Launch(ModuleSource source, SafePipeHandle input, OutputSink sink)
    {
        Launches++;
        Source = source;
        output = sink;
        var stream = OpenInput(input);
        return new ModuleRun(
            () =>
            {
                using (stream)
                {
                    return Serve(stream);
                }
            },
            () => Interrupts++);
    }

    private static Stream OpenInput(SafePipeHandle input)
    {
        var added = false;
        input.DangerousAddRef(ref added);
        try
        {
            if (!OperatingSystem.IsWindows())
            {
                return new FileStream($"/dev/fd/{input.DangerousGetHandle().ToInt32()}", FileMode.Open, FileAccess.Read, FileShare.ReadWrite, bufferSize: 1);
            }

            if (!DuplicateHandle(CurrentProcess, input.DangerousGetHandle(), CurrentProcess, out var copy, 0, inherit: false, DuplicateSameAccess))
            {
                throw new Win32Exception(Marshal.GetLastPInvokeError());
            }

            var duplicated = new SafePipeHandle(copy, ownsHandle: true);
            try
            {
                return new AnonymousPipeClientStream(PipeDirection.In, duplicated);
            }
            catch
            {
                duplicated.Dispose();
                throw;
            }
        }
        finally
        {
            if (added)
            {
                input.DangerousRelease();
            }
        }
    }

    [LibraryImport("kernel32.dll", SetLastError = true)]
    [return: MarshalAs(UnmanagedType.Bool)]
    private static partial bool DuplicateHandle(
        IntPtr sourceProcess,
        IntPtr source,
        IntPtr targetProcess,
        out IntPtr target,
        uint access,
        [MarshalAs(UnmanagedType.Bool)] bool inherit,
        uint options);

    /// <summary>Writes a result for call <paramref name="id"/>.</summary>
    internal void Answer(long id, string result) => Write($$"""{"jsonrpc":"2.0","id":{{id}},"result":{{result}}}""");

    /// <summary>Writes an error for call <paramref name="id"/>.</summary>
    internal void Refuse(long id, int code, string message) =>
        Write($$$"""{"jsonrpc":"2.0","id":{{{id}}},"error":{"code":{{{code}}},"message":{{{JsonSerializer.Serialize(message)}}}}}""");

    /// <summary>Writes one frame holding <paramref name="body"/>, headed as the Go server heads one.</summary>
    internal void Write(string body)
    {
        var bytes = Encoding.UTF8.GetBytes(body);
        WriteRaw(Encoding.ASCII.GetBytes($"Content-Length: {bytes.Length}\r\nContent-Type: application/json\r\n\r\n"));
        WriteRaw(bytes);
    }

    /// <summary>Writes bytes as they are, in two pieces, so the transport reassembles what it reads.</summary>
    internal void WriteRaw(byte[] bytes)
    {
        var half = bytes.Length / 2;
        output!(bytes.AsSpan(0, half));
        output!(bytes.AsSpan(half));
    }

    /// <summary>Ends the module once the current call is handled, reporting <paramref name="how"/>.</summary>
    internal void Stop(string how) => stop = how;

    private string Serve(Stream input)
    {
        while (ReadFrame(input) is { } frame)
        {
            var (header, body) = frame;
            using var document = JsonDocument.Parse(body);
            var root = document.RootElement;
            var call = new FakeCall(header, root.GetProperty("id").GetInt64(), root.GetProperty("method").GetString()!, root.GetProperty("params").Clone(), body);
            Calls.Enqueue(call);
            handle(this, call);
            if (stop is not null)
            {
                return stop;
            }
        }

        inputClosed.TrySetResult();
        return "exited";
    }

    private static (string Header, string Body)? ReadFrame(Stream input)
    {
        var header = new StringBuilder();
        while (!header.ToString().EndsWith("\r\n\r\n", StringComparison.Ordinal))
        {
            var next = input.ReadByte();
            if (next < 0)
            {
                return null;
            }

            header.Append((char)next);
        }

        var text = header.ToString();
        var line = text.Split("\r\n")[0];
        var length = int.Parse(line["Content-Length: ".Length..], CultureInfo.InvariantCulture);
        var body = new byte[length];
        input.ReadExactly(body);
        return (text, Encoding.UTF8.GetString(body));
    }
}
