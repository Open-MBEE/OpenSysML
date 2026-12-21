using System;
using System.Collections.Concurrent;
using System.IO;
using System.IO.Pipes;
using System.Text.Json;
using System.Threading;
using System.Threading.Channels;
using System.Threading.Tasks;
using Google.Protobuf;
using Microsoft.Extensions.Logging;
using OpenMBEE.OpenSysML.Internal.Transport;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>
/// Content-Length-framed JSON-RPC 2.0 with a module this process runs: calls are written to the module's
/// standard input through a pipe, answers read from its standard output as Wasmtime hands it over, and each
/// answer finds its call by id. The module answers one call at a time, so a call is written only once the one
/// before it is answered, and a call abandoned before then is never written.
/// </summary>
internal sealed partial class WasmTransport : ITransport
{
    /// <summary>The largest frame either side may write, as the Python client bounds it.</summary>
    internal const int MaxFrameBytes = 128 << 20;

    // The Go runtime of the module runs on this thread's stack while it is in a host call.
    private const int RunnerStackBytes = 8 << 20;

    private readonly string label;
    private readonly ILogger logger;
    private readonly AnonymousPipeServerStream input = new(PipeDirection.Out, HandleInheritability.None);
    private readonly Channel<Outgoing> frames = Channel.CreateUnbounded<Outgoing>(new UnboundedChannelOptions { SingleReader = true });
    private readonly ConcurrentDictionary<long, Call> calls = new();
    private readonly int maxFrameBytes;
    private readonly FrameReader reader;
    private readonly Lock reading = new();
    private readonly TaskCompletionSource exited = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private Task writing = Task.CompletedTask;
    private Sent? current;
    private long lastId;
    private string? ended;
    private bool garbled;
    private int disposed;

    private WasmTransport(string label, ILogger logger, int maxFrameBytes)
    {
        this.label = label;
        this.logger = logger;
        this.maxFrameBytes = maxFrameBytes;
        reader = new FrameReader(maxFrameBytes);
    }

    /// <summary>How long disposing waits for the module to exit once its input is closed.</summary>
    internal static TimeSpan CloseWait { get; set; } = TimeSpan.FromSeconds(5);

    /// <inheritdoc/>
    public Protocol Protocol => Protocol.Wasm;

    /// <inheritdoc/>
    public MessageEncoding Encoding => MessageEncoding.Json;

    /// <summary>Whether the module has run to its end.</summary>
    internal Task Exited => exited.Task;

    /// <summary>Starts the module on a thread of its own, reading from a pipe this transport writes.</summary>
    /// <inheritdoc cref="ModuleLauncher" path="/exception"/>
    /// <param name="source">The module.</param>
    /// <param name="launch">What starts it.</param>
    /// <param name="logger">Where the transport logs.</param>
    /// <param name="maxFrameBytes">The largest frame either side may write.</param>
    internal static WasmTransport Start(ModuleSource source, ModuleLauncher launch, ILogger logger, int maxFrameBytes = MaxFrameBytes)
    {
        var transport = new WasmTransport(source.Label, logger, maxFrameBytes);
        ModuleRun run;
        try
        {
            run = launch(source, transport.input.ClientSafePipeHandle, transport.Receive);
        }
        catch
        {
            transport.input.Dispose();
            throw;
        }

        transport.input.DisposeLocalCopyOfClientHandle();
        transport.writing = Task.Run(transport.WriteAsync);
        var thread = new Thread(() => transport.Run(run), RunnerStackBytes) { IsBackground = true, Name = "sysml-wasm" };
        thread.Start();
        LogStarted(logger, source.Label);
        return transport;
    }

    /// <inheritdoc/>
    public async Task<TResponse> UnaryAsync<TRequest, TResponse>(
        RpcMethod<TRequest, TResponse> method,
        TRequest request,
        DateTime deadline,
        CancellationToken cancellationToken)
        where TRequest : class, IMessage<TRequest>
        where TResponse : class, IMessage<TResponse>
    {
        var name = method.Untyped.QualifiedName;
        var id = Interlocked.Increment(ref lastId);
        var frame = Frame(name, id, method.Untyped.Name, JsonBodies.Serialize(request));
        var remaining = deadline - DateTime.UtcNow;
        if (remaining <= TimeSpan.Zero)
        {
            throw Late(name);
        }

        var call = new Call(name, new TaskCompletionSource<JsonDocument>(TaskCreationOptions.RunContinuationsAsynchronously));
        calls[id] = call;
        if ((Volatile.Read(ref ended) is not null || !frames.Writer.TryWrite(new Outgoing(id, frame))) && calls.TryRemove(id, out _))
        {
            throw Ended(name, Volatile.Read(ref ended) ?? "was closed");
        }

        JsonDocument answer;
        try
        {
            answer = await call.Answer.Task.WaitAsync(remaining, cancellationToken).ConfigureAwait(false);
        }
        catch (TimeoutException)
        {
            calls.TryRemove(id, out _);
            throw Late(name);
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            calls.TryRemove(id, out _);
            throw;
        }

        using (answer)
        {
            return Read(method, name, answer.RootElement);
        }
    }

    /// <summary>Closes the module's input, so it exits once it has answered, and waits a while for it to.</summary>
    public async ValueTask DisposeAsync()
    {
        if (Interlocked.Exchange(ref disposed, 1) != 0)
        {
            return;
        }

        End("was closed");
        try
        {
            await Task.WhenAll(writing, exited.Task).WaitAsync(CloseWait).ConfigureAwait(false);
        }
        catch (TimeoutException)
        {
            LogStillRunning(logger, label, CloseWait);
        }
    }

    private static TResponse Read<TRequest, TResponse>(RpcMethod<TRequest, TResponse> method, string name, JsonElement root)
        where TRequest : class, IMessage<TRequest>
        where TResponse : class, IMessage<TResponse>
    {
        if (root.TryGetProperty("error", out var error) && error.ValueKind != JsonValueKind.Null)
        {
            var (status, message) = Refusal(error);
            throw ServiceErrors.FromService(status, message, name, CredentialSource.None);
        }

        if (!root.TryGetProperty("result", out var result) || result.ValueKind != JsonValueKind.Object)
        {
            throw TransportException.Malformed(name, "a JSON-RPC answer with neither a result object nor an error");
        }

        try
        {
            return (TResponse)JsonBodies.Parse(System.Text.Encoding.UTF8.GetBytes(result.GetRawText()), method.Untyped.Descriptor.OutputType);
        }
        catch (InvalidProtocolBufferException e)
        {
            throw TransportException.Malformed(name, $"a {method.Untyped.Descriptor.OutputType.Name} this client cannot read: {e.Message}", e);
        }
    }

    private static (StatusCode Status, string Message) Refusal(JsonElement error)
    {
        if (error.ValueKind != JsonValueKind.Object)
        {
            return (StatusCode.Unknown, error.GetRawText());
        }

        var status = error.TryGetProperty("code", out var code) && code.TryGetInt32(out var number) && number > 0 && Enum.IsDefined((StatusCode)number)
            ? (StatusCode)number
            : StatusCode.Unknown;
        var message = error.TryGetProperty("message", out var text) && text.ValueKind == JsonValueKind.String ? text.GetString()! : string.Empty;
        return (status, message);
    }

    private byte[] Frame(string name, long id, string method, byte[] parameters)
    {
        var prefix = System.Text.Encoding.UTF8.GetBytes($"{{\"jsonrpc\":\"2.0\",\"id\":{id},\"method\":\"{method}\",\"params\":");
        var length = (long)prefix.Length + parameters.Length + 1;
        if (length > maxFrameBytes)
        {
            throw new TransportException(
                StatusCode.ResourceExhausted,
                $"{name} is a call of {length} bytes, more than the {maxFrameBytes} a frame to the sysml-wasm module may hold; it was not sent.",
                name);
        }

        var header = System.Text.Encoding.ASCII.GetBytes($"Content-Length: {length}\r\n\r\n");
        var frame = new byte[header.Length + length];
        header.CopyTo(frame, 0);
        prefix.CopyTo(frame, header.Length);
        parameters.CopyTo(frame, header.Length + prefix.Length);
        frame[^1] = (byte)'}';
        return frame;
    }

    private TransportException Late(string name) =>
        new(StatusCode.DeadlineExceeded, $"{name} did not complete before its deadline; the sysml-wasm module {label} runs one call at a time "
            + "and may still be running it, holding back the calls after it.", name);

    private TransportException Ended(string name, string how) =>
        new(StatusCode.Unavailable, $"{name} failed: the sysml-wasm module {label} {how}; open another connection to run it again.", name);

    private void Run(ModuleRun run)
    {
        string how;
        try
        {
            how = run();
        }
        catch (Exception e) when (e is not OutOfMemoryException)
        {
            how = $"failed: {e.Message}";
        }

        LogEnded(logger, label, how);
        End(how);
        exited.TrySetResult();
    }

    private async Task WriteAsync()
    {
        try
        {
            await foreach (var (id, frame) in frames.Reader.ReadAllAsync().ConfigureAwait(false))
            {
                if (!calls.ContainsKey(id))
                {
                    continue;
                }

                var sent = new Sent(id, new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously));
                Interlocked.Exchange(ref current, sent);
                if (Volatile.Read(ref ended) is not null)
                {
                    return;
                }

                await input.WriteAsync(frame).ConfigureAwait(false);
                await input.FlushAsync().ConfigureAwait(false);
                await sent.Answered.Task.ConfigureAwait(false);
            }
        }
        catch (Exception e) when (e is IOException or ObjectDisposedException)
        {
            End("stopped reading its input");
        }
    }

    private void Receive(ReadOnlySpan<byte> data)
    {
        lock (reading)
        {
            if (garbled)
            {
                return;
            }

            try
            {
                reader.Append(data);
                while (reader.Next() is { } body)
                {
                    Answer(body);
                }
            }
            catch (InvalidDataException e)
            {
                garbled = true;
                End($"wrote {e.Message}");
            }
        }
    }

    private void Answer(byte[] body)
    {
        JsonDocument document;
        try
        {
            document = JsonDocument.Parse(body);
        }
        catch (JsonException e)
        {
            throw new InvalidDataException($"a frame that is not JSON: {e.Message}", e);
        }

        var root = document.RootElement;
        if (root.ValueKind != JsonValueKind.Object || !root.TryGetProperty("id", out var id))
        {
            document.Dispose();
            throw new InvalidDataException("a frame that is not a JSON-RPC answer");
        }

        if (id.ValueKind == JsonValueKind.Null && root.TryGetProperty("error", out var error))
        {
            var message = Refusal(error).Message;
            document.Dispose();
            throw new InvalidDataException($"a refusal of a call it could not read: {message}");
        }

        if (id.ValueKind != JsonValueKind.Number || !id.TryGetInt64(out var number))
        {
            var named = id.GetRawText();
            document.Dispose();
            throw new InvalidDataException($"an answer with the id {named}, which names no call");
        }

        if (Volatile.Read(ref current) is not { } sent || sent.Id != number)
        {
            document.Dispose();
            throw new InvalidDataException($"an answer with the id {number}, which names no call");
        }

        sent.Answered.TrySetResult();
        if (calls.TryRemove(number, out var call))
        {
            call.Answer.TrySetResult(document);
        }
        else
        {
            LogUnawaited(logger, label, number);
            document.Dispose();
        }
    }

    private void End(string how)
    {
        if (Interlocked.CompareExchange(ref ended, how, null) is not null)
        {
            return;
        }

        frames.Writer.TryComplete();
        Volatile.Read(ref current)?.Answered.TrySetResult();
        input.Dispose();
        foreach (var id in calls.Keys)
        {
            if (calls.TryRemove(id, out var call))
            {
                call.Answer.TrySetException(Ended(call.Method, how));
            }
        }
    }

    [LoggerMessage(Level = LogLevel.Debug, Message = "Started the sysml-wasm module {Module}")]
    private static partial void LogStarted(ILogger logger, string module);

    [LoggerMessage(Level = LogLevel.Debug, Message = "The sysml-wasm module {Module} {How}")]
    private static partial void LogEnded(ILogger logger, string module, string how);

    [LoggerMessage(Level = LogLevel.Debug, Message = "The sysml-wasm module {Module} answered call {Id}, which no longer waits for it")]
    private static partial void LogUnawaited(ILogger logger, string module, long id);

    [LoggerMessage(Level = LogLevel.Warning, Message = "The sysml-wasm module {Module} was still running {Wait} after its input closed; it ends with this process")]
    private static partial void LogStillRunning(ILogger logger, string module, TimeSpan wait);

    private sealed record Call(string Method, TaskCompletionSource<JsonDocument> Answer);

    private readonly record struct Outgoing(long Id, byte[] Frame);

    private sealed record Sent(long Id, TaskCompletionSource Answered);
}
