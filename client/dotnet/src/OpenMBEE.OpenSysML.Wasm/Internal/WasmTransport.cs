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
/// out the running call interrupts the module instance so work stops promptly.
/// </summary>
internal sealed partial class WasmTransport : ITransport
{
    /// <summary>The largest frame either side may write, as the Python client bounds it.</summary>
    internal const int MaxFrameBytes = 128 << 20;

    /// <summary>The most calls allowed to wait behind the running call before new calls are refused.</summary>
    internal const int MaxQueuedCalls = 64;

    // The Go runtime of the module runs on this thread's stack while it is in a host call.
    private const int RunnerStackBytes = 8 << 20;

    private readonly ModuleSource source;
    private readonly ModuleLauncher launch;
    private readonly string label;
    private readonly ILogger logger;
    private readonly int maxFrameBytes;
    private readonly int maxQueuedCalls;
    private readonly Lock queueGate = new();
    private readonly LinkedList<QueuedCall> queue = new();
    private readonly SemaphoreSlim queueSignal = new(0);
    private readonly ConcurrentDictionary<long, Call> calls = new();
    private readonly TaskCompletionSource exited = new(TaskCreationOptions.RunContinuationsAsynchronously);
    private Task writing = Task.CompletedTask;
    private Instance? activeInstance;
    private Sent? current;
    private long lastId;
    private string? ended;
    private int disposed;

    private WasmTransport(ModuleSource source, ModuleLauncher launch, ILogger logger, int maxFrameBytes, int maxQueuedCalls)
    {
        this.source = source;
        this.launch = launch;
        label = source.Label;
        this.logger = logger;
        this.maxFrameBytes = maxFrameBytes;
        this.maxQueuedCalls = maxQueuedCalls;
    }

    /// <summary>How long disposing or restarting waits for an interrupted module to exit.</summary>
    internal static TimeSpan CloseWait { get; set; } = TimeSpan.FromSeconds(5);

    /// <inheritdoc/>
    public Protocol Protocol => Protocol.Wasm;

    /// <inheritdoc/>
    public MessageEncoding Encoding => MessageEncoding.Json;

    /// <summary>Whether the module has run to its end.</summary>
    internal Task Exited => exited.Task;

    /// <summary>Whether the current module instance's runner thread has exited.</summary>
    internal Task InstanceExited => Volatile.Read(ref activeInstance)?.Exited.Task ?? Task.CompletedTask;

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
    internal static WasmTransport Start(
        ModuleSource source,
        ModuleLauncher launch,
        ILogger logger,
        int maxFrameBytes = MaxFrameBytes,
        int maxQueuedCalls = MaxQueuedCalls)
    {
        var transport = new WasmTransport(source, launch, logger, maxFrameBytes, maxQueuedCalls);
        transport.StartInstance();
        transport.writing = Task.Run(transport.WriteAsync);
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
        var remaining = deadline - DateTime.UtcNow;
        if (remaining <= TimeSpan.Zero)
        {
            throw Late(name);
        }

        cancellationToken.ThrowIfCancellationRequested();
        var id = Interlocked.Increment(ref lastId);
        var call = new Call(name, new TaskCompletionSource<JsonDocument>(TaskCreationOptions.RunContinuationsAsynchronously));
        var node = EnqueueCall(name, id, method.Untyped.Name, request, call);

        JsonDocument answer;
        try
        {
            answer = await call.Answer.Task.WaitAsync(remaining, cancellationToken).ConfigureAwait(false);
        }
        catch (TimeoutException)
        {
            Abandon(id, node);
            throw Late(name);
        }
        catch (OperationCanceledException) when (cancellationToken.IsCancellationRequested)
        {
            Abandon(id, node);
            throw;
        }

        using (answer)
        {
            return Read(method, name, answer.RootElement);
        }
    }

    /// <summary>Interrupts the running module, closes its input, and waits for it to exit.</summary>
    public async ValueTask DisposeAsync()
    {
        if (Interlocked.Exchange(ref disposed, 1) != 0)
        {
            return;
        }

        End("was closed");
        var active = Volatile.Read(ref activeInstance);
        var instanceExited = active is null || await WaitForInterruptedExitAsync(active, CloseWait).ConfigureAwait(false);
        try
        {
            await writing.WaitAsync(CloseWait).ConfigureAwait(false);
        }
        catch (TimeoutException)
        {
            instanceExited = false;
        }

        if (instanceExited)
        {
            exited.TrySetResult();
            queueSignal.Dispose();
        }
        else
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

    private static async Task<bool> WaitForInterruptedExitAsync(Instance instance, TimeSpan timeout)
    {
        var stopwatch = Stopwatch.StartNew();
        while (!instance.Exited.Task.IsCompleted)
        {
            instance.NudgeInterrupt();
            var remaining = timeout - stopwatch.Elapsed;
            if (remaining <= TimeSpan.Zero)
            {
                return false;
            }

            var slice = remaining < TimeSpan.FromMilliseconds(10) ? remaining : TimeSpan.FromMilliseconds(10);
            await Task.WhenAny(instance.Exited.Task, Task.Delay(slice)).ConfigureAwait(false);
        }

        return true;
    }

    private LinkedListNode<QueuedCall> EnqueueCall<TRequest>(string name, long id, string method, TRequest request, Call call)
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
            return node;
        }
    }

    private void Abandon(long id, LinkedListNode<QueuedCall> node)
    {
        calls.TryRemove(id, out _);
        Sent? toInterrupt = null;
        lock (queueGate)
        {
            if (node.List is not null)
            {
                node.Value.Frame = null;
                queue.Remove(node);
            }
            else if (current is { } sent && sent.Id == id)
            {
                toInterrupt = sent;
            }
        }

        if (toInterrupt is not null)
        {
            toInterrupt.Instance.Interrupt();
            toInterrupt.Answered.TrySetResult();
        }
    }

    private Instance? StartInstance()
    {
        var input = new AnonymousPipeServerStream(PipeDirection.Out, HandleInheritability.None);
        Instance? instance = null;
        try
        {
            var runHandle = launch(source, input.ClientSafePipeHandle, data =>
            {
                if (instance is not null)
                {
                    Receive(instance, data);
                }
            });
            input.DisposeLocalCopyOfClientHandle();
            instance = new Instance(input, maxFrameBytes, runHandle);
        }
        catch
        {
            input.Dispose();
            throw;
        }

        lock (queueGate)
        {
            if (Volatile.Read(ref ended) is not null)
            {
                instance.Interrupt();
                return null;
            }

            activeInstance = instance;
        }

        var thread = new Thread(() => Run(instance), RunnerStackBytes) { IsBackground = true, Name = "sysml-wasm" };
        thread.Start();
        return instance;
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

    private void Run(Instance instance)
    {
        string how;
        try
        {
            how = instance.RunHandle.Run();
        }
        catch (Exception e) when (e is not OutOfMemoryException)
        {
            how = $"failed: {e.Message}";
        }

        if (instance.IsInterrupted)
        {
            instance.Input.Dispose();
            instance.Exited.TrySetResult();
            LogEnded(logger, label, how);
            return;
        }

        LogEnded(logger, label, how);
        End(how);
        instance.Input.Dispose();
        instance.Exited.TrySetResult();
        exited.TrySetResult();
    }

    private async Task WriteAsync()
    {
        while (true)
        {
            await queueSignal.WaitAsync().ConfigureAwait(false);
            if (Volatile.Read(ref ended) is not null)
            {
                return;
            }

            bool hasWork;
            Instance? instance;
            lock (queueGate)
            {
                hasWork = queue.Count > 0;
                instance = activeInstance;
            }

            if (!hasWork)
            {
                continue;
            }

            if (instance is null || instance.IsInterrupted)
            {
                if (instance is not null)
                {
                    await WaitForInterruptedExitAsync(instance, CloseWait).ConfigureAwait(false);
                }

                if (Volatile.Read(ref ended) is not null)
                {
                    return;
                }

                try
                {
                    instance = StartInstance();
                }
                catch (Exception e) when (e is not OutOfMemoryException)
                {
                    End($"could not restart: {e.Message}");
                    return;
                }

                if (instance is null)
                {
                    return;
                }
            }

            Sent? sent = null;
            byte[]? frame = null;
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

                sent = new Sent(next.Id, instance, new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously));
                current = sent;
            }

            try
            {
                await sent.Instance.Input.WriteAsync(frame).ConfigureAwait(false);
                frame = null;
                await sent.Instance.Input.FlushAsync().ConfigureAwait(false);
                await sent.Answered.Task.ConfigureAwait(false);
            }
            catch (Exception e) when (e is IOException or ObjectDisposedException)
            {
                if (!sent.Instance.IsInterrupted)
                {
                    End("stopped reading its input");
                    return;
                }
            }
            finally
            {
                lock (queueGate)
                {
                    if (ReferenceEquals(current, sent))
                    {
                        current = null;
                    }
                }
            }
        }
    }

    private void Receive(Instance instance, ReadOnlySpan<byte> data)
    {
        lock (instance.Reading)
        {
            if (instance.Garbled || instance.IsInterrupted)
            {
                return;
            }

            try
            {
                instance.Reader.Append(data);
                while (instance.Reader.Next() is { } body)
                {
                    Answer(instance, body);
                }
            }
            catch (InvalidDataException e)
            {
                instance.Garbled = true;
                End($"wrote {e.Message}");
            }
        }
    }

    private void Answer(Instance instance, byte[] body)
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
            sent = current;
        }

        if (sent is null || !ReferenceEquals(sent.Instance, instance) || sent.Id != number)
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

        Instance? active;
        Sent? sent;
        lock (queueGate)
        {
            foreach (var queued in queue)
            {
                queued.Frame = null;
            }

            queue.Clear();
            active = activeInstance;
            sent = current;
            queueSignal.Release();
        }

        active?.Interrupt();
        sent?.Answered.TrySetResult();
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

    private sealed record Sent(long Id, Instance Instance, TaskCompletionSource Answered);

    private sealed class Instance(AnonymousPipeServerStream input, int maxFrameBytes, ModuleRun runHandle)
    {
        private int interrupted;

        internal AnonymousPipeServerStream Input { get; } = input;

        internal FrameReader Reader { get; } = new(maxFrameBytes);

        internal Lock Reading { get; } = new();

        internal ModuleRun RunHandle { get; } = runHandle;

        internal TaskCompletionSource Exited { get; } = new(TaskCreationOptions.RunContinuationsAsynchronously);

        internal bool Garbled { get; set; }

        internal bool IsInterrupted => Volatile.Read(ref interrupted) != 0;

        internal void Interrupt()
        {
            Volatile.Write(ref interrupted, 1);
            RunHandle.Interrupt();
            Input.Dispose();
        }

        internal void NudgeInterrupt() => RunHandle.Interrupt();
    }
}
