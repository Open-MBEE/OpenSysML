using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.IO;
using System.IO.Pipes;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;
using Google.Protobuf;
using Microsoft.Extensions.Logging;
using OpenMBEE.OpenSysML.Internal.Transport;

namespace OpenMBEE.OpenSysML.Wasm.Internal;

/// <summary>
/// Content-Length-framed JSON-RPC 2.0 with a module this process runs: calls are written to the module's
/// standard input through a pipe, answers read from its standard output as Wasmtime hands it over, and each
/// answer finds its call by id. The module answers one call at a time, so a call is written only once the one
/// before it is answered; a queued call cancelled before then is dropped immediately, and cancelling or timing
/// out the running call interrupts the module and ends the connection so work stops promptly without silently
/// losing loaded models.
/// </summary>
internal sealed partial class WasmTransport : ITransport
{
    /// <summary>The largest frame either side may write, as the Python client bounds it.</summary>
    internal const int MaxFrameBytes = 128 << 20;

    /// <summary>The most calls allowed to wait behind the running call before new calls are refused.</summary>
    internal const int MaxQueuedCalls = 64;

    // Names the module's honoring of seed, draws and clockStep on ExecuteAction and ExecuteState, and of the lint
    // selection on GetDiagnostics: a module without it ignores them, so they are refused before they are sent.
    private const string RunLintOptions = "run_lint_options";

    // The Go runtime of the module runs on this thread's stack while it is in a host call.
    private const int RunnerStackBytes = 8 << 20;

    private readonly string label;
    private readonly ILogger logger;
    private readonly AnonymousPipeServerStream input = new(PipeDirection.Out, HandleInheritability.None);
    private readonly int maxFrameBytes;
    private readonly int maxQueuedCalls;
    private readonly Func<long, Task>? beforeWrite;
    private readonly FrameReader reader;
    private readonly Lock reading = new();
    private readonly Lock queueGate = new();
    private readonly LinkedList<QueuedCall> queue = new();
    private readonly SemaphoreSlim queueSignal = new(0);
    private readonly ConcurrentDictionary<long, Call> calls = new();
    private readonly TaskCompletionSource exited = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private ModuleRun? runHandle;
    private Task writing = Task.CompletedTask;
    private Sent? current;
    private long lastId;
    private string? ended;
    private bool garbled;
    private int interrupted;
    private int disposed;
    private int runLintOptions;

    private WasmTransport(string label, ILogger logger, int maxFrameBytes, int maxQueuedCalls, Func<long, Task>? beforeWrite)
    {
        this.beforeWrite = beforeWrite;
        this.label = label;
        this.logger = logger;
        this.maxFrameBytes = maxFrameBytes;
        this.maxQueuedCalls = maxQueuedCalls;
        reader = new FrameReader(maxFrameBytes);
    }

    /// <summary>How long disposing waits for the module to exit once interrupted and its input closed.</summary>
    internal static TimeSpan CloseWait { get; set; } = TimeSpan.FromSeconds(5);

    /// <inheritdoc/>
    public Protocol Protocol => Protocol.Wasm;

    /// <inheritdoc/>
    public MessageEncoding Encoding => MessageEncoding.Json;

    /// <summary>Whether the module has run to its end.</summary>
    internal Task Exited => exited.Task;

    /// <summary>The number of calls currently queued behind the running call.</summary>
    internal int QueuedCount
    {
        get
        {
            lock (queueGate)
            {
                return queue.Count;
            }
        }
    }

    /// <summary>Starts the module on a thread of its own, reading from a pipe this transport writes.</summary>
    /// <inheritdoc cref="ModuleLauncher" path="/exception"/>
    /// <param name="source">The module.</param>
    /// <param name="launch">What starts it.</param>
    /// <param name="logger">Where the transport logs.</param>
    /// <param name="maxFrameBytes">The largest frame either side may write.</param>
    /// <param name="maxQueuedCalls">The most calls allowed to wait behind the running call.</param>
    /// <param name="beforeWrite">Awaited with a call's id after it leaves the queue and before its frame is written.</param>
    internal static WasmTransport Start(
        ModuleSource source,
        ModuleLauncher launch,
        ILogger logger,
        int maxFrameBytes = MaxFrameBytes,
        int maxQueuedCalls = MaxQueuedCalls,
        Func<long, Task>? beforeWrite = null)
    {
        var transport = new WasmTransport(source.Label, logger, maxFrameBytes, maxQueuedCalls, beforeWrite);
        ModuleRun run;
        try
        {
            run = launch(source, transport.input.ClientSafePipeHandle, transport.Receive);
        }
        catch
        {
            transport.input.DisposeLocalCopyOfClientHandle();
            transport.input.Dispose();
            transport.queueSignal.Dispose();
            throw;
        }

        transport.runHandle = run;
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
        if (deadline <= DateTime.UtcNow)
        {
            throw Late(name);
        }

        if (Volatile.Read(ref runLintOptions) == 0 && RunLintOption(request) is { } option)
        {
            if (Volatile.Read(ref ended) is { } closed)
            {
                throw Ended(name, closed);
            }

            throw new ServiceException(
                StatusCode.Unimplemented, $"{method.Untyped.Name}: sysml-wasm does not support {option}; use a newer module or sysml-grpc", name);
        }

        cancellationToken.ThrowIfCancellationRequested();
        var id = Interlocked.Increment(ref lastId);
        var call = new Call(name, new TaskCompletionSource<JsonDocument>(TaskCreationOptions.RunContinuationsAsynchronously));
        var (node, remaining) = EnqueueCall(name, id, method.Untyped.Name, request, call, deadline, cancellationToken);

        JsonDocument answer;
        try
        {
            answer = await call.Answer.Task.WaitAsync(remaining, cancellationToken).ConfigureAwait(false);
        }
        catch (TimeoutException)
        {
            Abandon(id, node, "was interrupted after a call timed out");
            throw Late(name);
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            Abandon(id, node, "was interrupted after a call was cancelled");
            throw;
        }

        TResponse response;
        using (answer)
        {
            response = Read(method, name, answer.RootElement);
        }

        if (response is Wire.ServerInfoResponse info)
        {
            Volatile.Write(ref runLintOptions, info.Capabilities.Contains(RunLintOptions) ? 1 : 0);
        }

        return response;
    }

    /// <summary>Interrupts the running module, closes its input, and waits for it to exit.</summary>
    public async ValueTask DisposeAsync()
    {
        if (Interlocked.Exchange(ref disposed, 1) != 0)
        {
            return;
        }

        End("was closed");
        var moduleExited = await WaitForModuleExitAsync(CloseWait).ConfigureAwait(false);
        try
        {
            await writing.WaitAsync(CloseWait).ConfigureAwait(false);
        }
        catch (TimeoutException)
        {
            moduleExited = false;
        }

        if (moduleExited)
        {
            queueSignal.Dispose();
        }
        else
        {
            LogStillRunning(logger, label, CloseWait);
        }
    }

    // The option of a request that a module without run_lint_options would silently ignore, if it sets one.
    private static string? RunLintOption(IMessage request) => request switch
    {
        Wire.ExecuteActionRequest action => RunOption(action.HasSeed, action.Draws, action.ClockStep),
        Wire.ExecuteStateRequest state => RunOption(state.HasSeed, state.Draws, state.ClockStep),
        Wire.DiagnosticsRequest diagnostics when diagnostics.DisableLint.Count != 0 => "disableLint",
        Wire.DiagnosticsRequest diagnostics when diagnostics.EnableLint.Count != 0 => "enableLint",
        _ => null,
    };

    private static string? RunOption(bool hasSeed, string draws, double clockStep) =>
        hasSeed ? "seed" : draws.Length != 0 ? "draws" : clockStep != 0 ? "clockStep" : null;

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

    private async Task<bool> WaitForModuleExitAsync(TimeSpan timeout)
    {
        var stopwatch = Stopwatch.StartNew();
        while (!exited.Task.IsCompleted)
        {
            runHandle?.Interrupt();
            var remaining = timeout - stopwatch.Elapsed;
            if (remaining <= TimeSpan.Zero)
            {
                return false;
            }

            var slice = remaining < TimeSpan.FromMilliseconds(10) ? remaining : TimeSpan.FromMilliseconds(10);
            await Task.WhenAny(exited.Task, Task.Delay(slice)).ConfigureAwait(false);
        }

        return true;
    }

    private (LinkedListNode<QueuedCall> Node, TimeSpan Remaining) EnqueueCall<TRequest>(
        string name,
        long id,
        string method,
        TRequest request,
        Call call,
        DateTime deadline,
        CancellationToken cancellationToken)
        where TRequest : class, IMessage<TRequest>
    {
        lock (queueGate)
        {
            if (Volatile.Read(ref ended) is { } closed)
            {
                throw Ended(name, closed);
            }

            if (queue.Count >= maxQueuedCalls)
            {
                throw QueueFull(name);
            }
        }

        var frame = Frame(name, id, method, JsonBodies.Serialize(request));
        cancellationToken.ThrowIfCancellationRequested();
        var remaining = deadline - DateTime.UtcNow;
        if (remaining <= TimeSpan.Zero)
        {
            throw Late(name);
        }

        lock (queueGate)
        {
            if (Volatile.Read(ref ended) is { } closed)
            {
                throw Ended(name, closed);
            }

            if (queue.Count >= maxQueuedCalls)
            {
                throw QueueFull(name);
            }

            calls[id] = call;
            var node = queue.AddLast(new QueuedCall(id, frame));
            queueSignal.Release();
            return (node, remaining);
        }
    }

    private void Abandon(long id, LinkedListNode<QueuedCall> node, string reason)
    {
        calls.TryRemove(id, out _);
        Sent? toInterrupt = null;
        var won = false;
        lock (queueGate)
        {
            if (node.List is not null)
            {
                node.Value.Frame = null;
                queue.Remove(node);
                return;
            }

            if (current is { } sent && sent.Id == id && Volatile.Read(ref ended) is null && !sent.TryWithdraw())
            {
                won = true;
                toInterrupt = MarkEndedLocked(reason);
            }
        }

        if (won)
        {
            FinishEnd(reason, toInterrupt);
        }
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
            + "and was interrupted.", name);

    private TransportException QueueFull(string name) =>
        new(StatusCode.ResourceExhausted, $"{name} was not queued: the sysml-wasm module {label} already has {maxQueuedCalls} calls waiting.", name);

    private TransportException Ended(string name, string how) =>
        new(StatusCode.Unavailable, $"{name} failed: the sysml-wasm module {label} {how}; open another connection to run it again.", name);

    private void Run(ModuleRun run)
    {
        string how;
        try
        {
            how = run.Run();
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
            while (true)
            {
                await queueSignal.WaitAsync().ConfigureAwait(false);
                Sent? sent;
                byte[]? frame;
                lock (queueGate)
                {
                    if (Volatile.Read(ref ended) is not null)
                    {
                        return;
                    }

                    if (queue.First is not { } first)
                    {
                        continue;
                    }

                    var next = first.Value;
                    frame = next.Frame;
                    next.Frame = null;
                    queue.RemoveFirst();
                    if (frame is null || !calls.ContainsKey(next.Id))
                    {
                        continue;
                    }

                    sent = new Sent(next.Id);
                    current = sent;
                }

                if (beforeWrite is not null)
                {
                    await beforeWrite(sent.Id).ConfigureAwait(false);
                }

                if (!sent.TryStartWriting())
                {
                    lock (queueGate)
                    {
                        if (ReferenceEquals(current, sent))
                        {
                            current = null;
                        }
                    }

                    continue;
                }

                await input.WriteAsync(frame).ConfigureAwait(false);
                frame = null;
                await input.FlushAsync().ConfigureAwait(false);
                await sent.Answered.Task.ConfigureAwait(false);
                lock (queueGate)
                {
                    if (ReferenceEquals(current, sent))
                    {
                        current = null;
                    }
                }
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
            if (garbled || Volatile.Read(ref interrupted) != 0)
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

        Sent? sent;
        lock (queueGate)
        {
            if (Volatile.Read(ref ended) is not null)
            {
                document.Dispose();
                return;
            }

            sent = current;
            if (sent is null || sent.Id != number)
            {
                document.Dispose();
                throw new InvalidDataException($"an answer with the id {number}, which names no call");
            }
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
        Sent? sent;
        bool won;
        lock (queueGate)
        {
            won = Volatile.Read(ref ended) is null;
            sent = won ? MarkEndedLocked(how) : null;
        }

        if (won)
        {
            FinishEnd(how, sent);
        }
    }

    private Sent? MarkEndedLocked(string how)
    {
        if (Interlocked.CompareExchange(ref ended, how, null) is not null)
        {
            return null;
        }

        Volatile.Write(ref interrupted, 1);
        foreach (var queued in queue)
        {
            queued.Frame = null;
        }

        queue.Clear();
        queueSignal.Release();
        return current;
    }

    private void FinishEnd(string how, Sent? sent)
    {
        runHandle?.Interrupt();
        sent?.Answered.TrySetResult();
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

    private sealed class QueuedCall(long id, byte[] frame)
    {
        internal long Id { get; } = id;

        internal byte[]? Frame { get; set; } = frame;
    }

    /// <summary>The call the writer took off the queue: abandoning it before its frame is started withdraws it unwritten.</summary>
    private sealed class Sent(long id)
    {
        private const int Taken = 0;
        private const int Writing = 1;
        private const int Withdrawn = 2;
        private int state;

        internal long Id { get; } = id;

        internal TaskCompletionSource Answered { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);

        /// <summary>Commits the call to the module unless it was withdrawn first.</summary>
        internal bool TryStartWriting() => Interlocked.CompareExchange(ref state, Writing, Taken) == Taken;

        /// <summary>Withdraws the call unless its frame was already started.</summary>
        internal bool TryWithdraw() => Interlocked.CompareExchange(ref state, Withdrawn, Taken) == Taken;
    }
}
