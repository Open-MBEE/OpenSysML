using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Text;
using System.Text.Json;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Extensions.Logging.Abstractions;
using OpenMBEE.OpenSysML.Internal.Transport;
using OpenMBEE.OpenSysML.Wasm;
using OpenMBEE.OpenSysML.Wasm.Internal;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>The in-process engine's transport and open, over a fake module standing where Wasmtime runs sysml-wasm.</summary>
[Trait(Category.Name, Category.Unit)]
public sealed class WasmEngineTests
{
    private static readonly WasmEngineOptions Named = new() { ModulePath = "sysml-wasm.wasm" };

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    [Fact]
    public async Task OpeningAsksTheModuleWhatItIs()
    {
        var module = new FakeModule();

        await using var connection = await OpenAsync(module);

        Assert.Equal(Protocol.Wasm, connection.Protocol);
        Assert.Equal(MessageEncoding.Json, connection.Encoding);
        Assert.Equal(new Uri(Path.GetFullPath("sysml-wasm.wasm")), connection.Address);
        Assert.Equal("v1.2.3", connection.ServerInfo.Version);
        Assert.True(connection.Capabilities.Has("parse_sources"));
        var call = Assert.Single(module.Calls);
        Assert.Equal("GetServerInfo", call.Method);
        Assert.Equal($"Content-Length: {Encoding.UTF8.GetByteCount(call.Body)}\r\n\r\n", call.Header);
        Assert.StartsWith($$"""{"jsonrpc":"2.0","id":{{call.Id}},"method":"GetServerInfo","params":""", call.Body, StringComparison.Ordinal);
    }

    [Fact]
    public async Task ACallIsFramedJsonRpcInTheProtojsonFieldNamesAndItsAnswerIgnoresFieldsItDoesNotKnow()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                module.Answer(call.Id, """{"comingInALaterRelease":true}""");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);

        var answer = await connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "2 + 2", SubjectSymbolId = "P::car" }, Token);

        Assert.Equal(new Wire.EvaluateResponse(), answer);
        var call = module.Calls.Last();
        Assert.Equal("Evaluate", call.Method);
        Assert.Equal(
            [("expression", "2 + 2"), ("modelHash", "h"), ("subjectSymbolId", "P::car")],
            call.Params.EnumerateObject().Select(p => (p.Name, p.Value.GetString()!)).OrderBy(p => p.Name, StringComparer.Ordinal));
    }

    [Theory]
    [InlineData(3, StatusCode.InvalidArgument)]
    [InlineData(12, StatusCode.Unimplemented)]
    [InlineData(99, StatusCode.Unknown)]
    [InlineData(0, StatusCode.Unknown)]
    public async Task AnErrorCarriesTheModulesCodeAndMessage(int code, StatusCode status)
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "GetSymbol")
            {
                module.Refuse(call.Id, code, "no symbol P::nothing");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);

        var refused = await Assert.ThrowsAsync<ServiceException>(() => connection.CallAsync<Wire.GetSymbolRequest, Wire.SymbolResponse>(
            "GetSymbol", new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "P::nothing" }, Token));

        Assert.Equal(status, refused.StatusCode);
        Assert.Equal("no symbol P::nothing", refused.ServiceMessage);
        Assert.Equal("sysml.SysMLService/GetSymbol", refused.Method);
    }

    [Fact]
    public async Task ErrorsTranslateAsAServicesDo()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "ParseFile")
            {
                module.Refuse(call.Id, 5, "open /absent.sysml: no such file or directory");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);

        var missing = await Assert.ThrowsAsync<ModelFileNotFoundException>(() => connection.LoadAsync("/absent.sysml", cancellationToken: Token));

        Assert.Contains("no such file", missing.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task ConcurrentCallsGetTheirOwnAnswers()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method != "GetSymbol")
            {
                FakeModule.Default(module, call);
                return;
            }

            Thread.Sleep(TimeSpan.FromMilliseconds(50));
            module.Answer(call.Id, $$"""{"error":"{{call.Params.GetProperty("symbolId").GetString()}}"}""");
        });
        await using var connection = await OpenAsync(module);

        var asked = new[] { "P::a", "P::b", "P::c" };
        var answers = await Task.WhenAll(asked.Select(symbol => connection.CallAsync<Wire.GetSymbolRequest, Wire.SymbolResponse>(
            "GetSymbol", new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = symbol }, Token)));

        Assert.Equal(asked, answers.Select(answer => answer.Error));
    }

    [Fact]
    public async Task ACallPastItsDeadlineTimesOutAndEndsTheConnection()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                Thread.Sleep(TimeSpan.FromMilliseconds(600));
                module.Answer(call.Id, "{}");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module, new WasmEngineOptions { ModulePath = "m.wasm", RequestTimeout = TimeSpan.FromMilliseconds(200) });

        var late = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token));
        Assert.Equal(StatusCode.DeadlineExceeded, late.StatusCode);
        Assert.Contains("one call at a time", late.Message, StringComparison.Ordinal);

        var unavailable = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>(
            "GetServerInfo", new Wire.ServerInfoRequest(), Token));
        Assert.Equal(StatusCode.Unavailable, unavailable.StatusCode);
        Assert.Contains("interrupted", unavailable.Message, StringComparison.Ordinal);
        await module.InputClosed.WaitAsync(TimeSpan.FromSeconds(10), Token);
    }

    [Fact]
    public async Task ACancelledCallIsCancelled()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method != "Evaluate")
            {
                FakeModule.Default(module, call);
            }
        });
        await using var connection = await OpenAsync(module);
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        cancel.CancelAfter(TimeSpan.FromMilliseconds(100));

        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, cancel.Token));
    }

    [Fact]
    public async Task ACallAbandonedWhileAnotherRunsIsNeverWritten()
    {
        using var release = new ManualResetEventSlim();
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                release.Wait(TimeSpan.FromSeconds(30));
                module.Answer(call.Id, "{}");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);
        var running = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>("Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token);
        await WaitForAsync(() => module.Calls.Any(call => call.Method == "Evaluate"));
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        cancel.CancelAfter(TimeSpan.FromMilliseconds(100));

        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "2" }, cancel.Token));
        release.Set();
        await running;
        var info = await connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>("GetServerInfo", new Wire.ServerInfoRequest(), Token);

        Assert.Equal("v1.2.3", info.Version);
        Assert.Equal(["GetServerInfo", "Evaluate", "GetServerInfo"], module.Calls.Select(call => call.Method));
    }

    [Fact]
    public async Task ACallCancelledAfterItLeavesTheQueueButBeforeItIsWrittenIsNeverWrittenAndKeepsTheConnection()
    {
        using var release = new ManualResetEventSlim();
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                release.Wait(TimeSpan.FromSeconds(30));
                module.Answer(call.Id, "{}");
                return;
            }

            FakeModule.Default(module, call);
        });
        var taken = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var resume = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
        var armed = 0;
        var source = ModuleSource.Resolve(Named, _ => null);
        var transport = WasmTransport.Start(source, module.Launch, NullLogger.Instance, beforeWrite: async _ =>
        {
            if (Interlocked.Exchange(ref armed, 0) == 1)
            {
                taken.TrySetResult();
                await resume.Task;
            }
        });
        await using var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);
        var running = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>("Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token);
        await WaitForAsync(() => module.Calls.Any(call => call.Method == "Evaluate"));
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        var waiting = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>("Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "2" }, cancel.Token);
        await WaitForAsync(() => transport.QueuedCount == 1);
        Volatile.Write(ref armed, 1);

        release.Set();
        await running;
        await taken.Task.WaitAsync(TimeSpan.FromSeconds(10), Token);
        await cancel.CancelAsync();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => waiting);
        resume.SetResult();
        var info = await connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>("GetServerInfo", new Wire.ServerInfoRequest(), Token);

        Assert.Equal("v1.2.3", info.Version);
        Assert.Equal(["GetServerInfo", "Evaluate", "GetServerInfo"], module.Calls.Select(call => call.Method));
    }

    [Fact]
    public async Task DisposingWhileACallRunsNeverWritesTheCallsQueuedBehindIt()
    {
        using var release = new ManualResetEventSlim();
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                release.Wait(TimeSpan.FromSeconds(30));
                module.Answer(call.Id, "{}");
                return;
            }

            FakeModule.Default(module, call);
        });
        var connection = await OpenAsync(module);
        var running = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>("Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token);
        await WaitForAsync(() => module.Calls.Any(call => call.Method == "Evaluate"));
        var queued = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = new string('1', 1 << 20) }, Token);

        var disposing = connection.DisposeAsync().AsTask();
        await Task.Delay(TimeSpan.FromMilliseconds(200), Token);
        release.Set();
        await disposing.WaitAsync(TimeSpan.FromSeconds(10), Token);

        await Assert.ThrowsAsync<ObjectDisposedException>(() => running);
        await Assert.ThrowsAsync<ObjectDisposedException>(() => queued);
        await module.InputClosed.WaitAsync(TimeSpan.FromSeconds(10), Token);
        Assert.Equal(["GetServerInfo", "Evaluate"], module.Calls.Select(call => call.Method));
    }

    [Fact]
    public async Task AModuleThatExitsFailsTheCallWaitingAndEveryLaterOne()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                module.Stop("exited with status 2");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);

        foreach (var _ in Enumerable.Range(0, 2))
        {
            var ended = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
                "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token));
            Assert.Equal(StatusCode.Unavailable, ended.StatusCode);
            Assert.Contains($"the sysml-wasm module at {Path.GetFullPath("sysml-wasm.wasm")} exited with status 2", ended.Message, StringComparison.Ordinal);
        }

        Assert.Single(module.Calls, call => call.Method == "Evaluate");
    }

    public static TheoryData<string, string> NotFrames => new()
    {
        { "Content-Type: application/json\r\n\r\n{}", "a frame header with no Content-Length" },
        { "Content-Length: many\r\n\r\n", "a Content-Length of \"many\"" },
        { "Content-Length: -2\r\n\r\n{}", "a Content-Length of \"-2\"" },
        { "Content-Length: 99999999999\r\n\r\n", "a Content-Length of \"99999999999\"" },
        { "Content-Length: 2\r\nContent-Length: 2\r\n\r\n{}", "two Content-Length fields" },
        { "no colon\r\n\r\n", "a frame header line \"no colon\" with no field name" },
        { "Content-Length: 5\r\n\r\nhello", "a frame that is not JSON" },
        { "Content-Length: 2\r\n\r\n[]", "a frame that is not a JSON-RPC answer" },
        { Framed("""{"jsonrpc":"2.0","id":"x","result":1}"""), "the id \"x\", which names no call" },
        { Framed("""{"jsonrpc":"2.0","id":999,"result":{}}"""), "the id 999, which names no call" },
        { Framed("""{"jsonrpc":"2.0","id":null,"error":{"code":3,"message":"unreadable"}}"""), "a refusal of a call it could not read: unreadable" },
        { Framed("""{"jsonrpc":"2.0","result":{}}"""), "a frame that is not a JSON-RPC answer" },
        { "X-Pad: " + new string('a', FrameReader.MaxHeaderBytes + 8), "a frame header of more than 65536 bytes" },
    };

    [Theory]
    [MemberData(nameof(NotFrames))]
    public async Task OutputThatIsNotAFrameEndsTheModule(string written, string reason)
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                module.WriteRaw(Encoding.UTF8.GetBytes(written));
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);

        var garbled = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token));

        Assert.Equal(StatusCode.Unavailable, garbled.StatusCode);
        Assert.Contains(" wrote ", garbled.Message, StringComparison.Ordinal);
        Assert.Contains(reason, garbled.Message, StringComparison.Ordinal);
        await module.InputClosed.WaitAsync(TimeSpan.FromSeconds(10), Token);
    }

    [Fact]
    public async Task AnAnswerThatIsNotItsMethodsResponseIsMalformed()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                module.Write($$"""{"jsonrpc":"2.0","id":{{call.Id}}}""");
            }
            else if (call.Method == "GetSymbol")
            {
                module.Answer(call.Id, """{"symbol":"not a message"}""");
            }
            else
            {
                FakeModule.Default(module, call);
            }
        });
        await using var connection = await OpenAsync(module);

        var empty = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest(), Token));
        var mistyped = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.GetSymbolRequest, Wire.SymbolResponse>(
            "GetSymbol", new Wire.GetSymbolRequest(), Token));

        Assert.Contains("neither a result object nor an error", empty.Message, StringComparison.Ordinal);
        Assert.Contains("a SymbolResponse this client cannot read", mistyped.Message, StringComparison.Ordinal);
        Assert.Equal("v1.2.3", (await connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>(
            "GetServerInfo", new Wire.ServerInfoRequest(), Token)).Version);
    }

    [Fact]
    public async Task DisposingClosesTheModulesInputFailsTheCallWaitingAndRefusesLaterCalls()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method != "Evaluate")
            {
                FakeModule.Default(module, call);
            }
        });
        var connection = await OpenAsync(module);
        var waiting = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>("Evaluate", new Wire.EvaluateRequest(), Token);
        await WaitForAsync(() => module.Calls.Any(call => call.Method == "Evaluate"));

        await connection.DisposeAsync();

        await Assert.ThrowsAsync<ObjectDisposedException>(() => waiting);
        await module.InputClosed.WaitAsync(TimeSpan.FromSeconds(10), Token);
        await Assert.ThrowsAsync<ObjectDisposedException>(() => connection.LoadContentAsync("part p;", cancellationToken: Token));
    }

    [Fact]
    public async Task ACallLargerThanTheModuleReadsIsRefusedBeforeItIsSent()
    {
        var module = new FakeModule();
        var source = ModuleSource.Resolve(Named, _ => null);
        var transport = WasmTransport.Start(source, module.Launch, NullLogger.Instance, maxFrameBytes: 512);
        await using var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);

        var refused = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { Expression = new string('1', 600) }, Token));

        Assert.Equal(StatusCode.ResourceExhausted, refused.StatusCode);
        Assert.Contains("more than the 512 a frame", refused.Message, StringComparison.Ordinal);
        Assert.DoesNotContain(module.Calls, call => call.Method == "Evaluate");
    }

    [Fact]
    public async Task AnAnswerLargerThanTheClientReadsEndsTheModule()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                module.Answer(call.Id, $$"""{"padding":"{{new string('a', 600)}}"}""");
                return;
            }

            FakeModule.Default(module, call);
        });
        var source = ModuleSource.Resolve(Named, _ => null);
        var transport = WasmTransport.Start(source, module.Launch, NullLogger.Instance, maxFrameBytes: 512);
        await using var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);

        var refused = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest(), Token));

        Assert.Contains("more than the 512 this client reads", refused.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task TheReleaseAndCapabilitiesAskedForAreCheckedAgainstTheModuleWhichAFailedOpenStops()
    {
        var stale = new FakeModule();
        var lacking = new FakeModule();

        var version = await Assert.ThrowsAsync<StaleServiceException>(() => OpenAsync(stale, new WasmEngineOptions { ModulePath = "m.wasm", Version = "v9.9.9" }));
        var capability = await Assert.ThrowsAsync<CapabilityException>(() => OpenAsync(lacking, new WasmEngineOptions { ModulePath = "m.wasm", RequireCapabilities = ["render_view"] }));

        Assert.Contains("run a sysml-wasm module built at v9.9.9", version.Message, StringComparison.Ordinal);
        Assert.Contains("render_view", capability.Message, StringComparison.Ordinal);
        await stale.InputClosed.WaitAsync(TimeSpan.FromSeconds(10), Token);
        await lacking.InputClosed.WaitAsync(TimeSpan.FromSeconds(10), Token);
    }

    [Fact]
    public async Task OnlyTheModuleVariableIsReadFromTheEnvironment()
    {
        var asked = new List<string>();
        var module = new FakeModule();

        await using (await OpenAsync(module, new WasmEngineOptions(), name =>
        {
            asked.Add(name);
            return name == WasmEngineOptions.ModuleVariable ? "from-the-environment.wasm" : "v0.0.1";
        }))
        {
            Assert.Equal(new Uri(Path.GetFullPath("from-the-environment.wasm")), module.Source!.Address);
        }

        Assert.Equal([WasmEngineOptions.ModuleVariable], asked);
        await using (await OpenAsync(new FakeModule(), Named, name => throw new InvalidOperationException($"{name} was read.")))
        {
        }
    }

    [Fact]
    public async Task ModuleBytesAreNamedByTheirDigest()
    {
        var module = new FakeModule();

        await using var connection = await OpenAsync(module, new WasmEngineOptions { ModuleBytes = new byte[] { 1, 2, 3 } });

        Assert.Equal(new Uri("urn:sha256:039058c6f2c0cb492c533b0a4d14ef77cc0f78abccced5287d84a1a2011cfb81"), connection.Address);
        Assert.Equal(new byte[] { 1, 2, 3 }, module.Source!.Read().ToArray());
    }

    [Fact]
    public async Task WithNoModuleNamedTheErrorSaysHowToNameOne()
    {
        var module = new FakeModule();

        var unnamed = await Assert.ThrowsAsync<ServiceStartException>(() => OpenAsync(module, new WasmEngineOptions(), _ => " "));

        Assert.Contains(WasmEngineOptions.ModuleVariable, unnamed.Message, StringComparison.Ordinal);
        Assert.Contains("make build-wasm-wasip1", unnamed.Message, StringComparison.Ordinal);
        Assert.Null(module.Source);
    }

    [Fact]
    public async Task AFailedLaunchIsReported()
    {
        var failure = new ServiceStartException("no module here");

        var thrown = await Assert.ThrowsAsync<ServiceStartException>(() => WasmEngine.OpenAsync(Named, _ => null, (_, _, _) => throw failure, Token));

        Assert.Same(failure, thrown);
    }

    [Fact]
    public async Task OptionsNoEngineCanUseAreRefusedBeforeAnythingStarts()
    {
        var module = new FakeModule();

        await Assert.ThrowsAsync<ArgumentException>(() => OpenAsync(module, new WasmEngineOptions { ModulePath = "m.wasm", ModuleBytes = new byte[] { 0 } }));
        await Assert.ThrowsAsync<ArgumentException>(() => OpenAsync(module, new WasmEngineOptions { ModulePath = " " }));
        await Assert.ThrowsAsync<ArgumentException>(() => OpenAsync(module, new WasmEngineOptions { ModulePath = "m.wasm", RequestTimeout = TimeSpan.Zero }));
        Assert.Throws<ArgumentException>(() => new WasmEngineOptions { RequireCapabilities = [null!] });
        Assert.Throws<ArgumentNullException>(() => new WasmEngineOptions { Logger = null! });
        Assert.Null(module.Source);

        var wasm = await Assert.ThrowsAsync<ArgumentException>(() => Connection.OpenAsync(new ConnectionOptions { Protocol = Protocol.Wasm }, Token));
        Assert.Contains("WasmEngine.OpenAsync", wasm.Message, StringComparison.Ordinal);
    }

    [Fact]
    public async Task ACancelledOpenStartsNothing()
    {
        var module = new FakeModule();

        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => WasmEngine.OpenAsync(Named, _ => null, module.Launch, new CancellationToken(canceled: true)));

        Assert.Null(module.Source);
    }

    [Fact]
    public async Task TheQueueIsBoundedAndCancelledQueuedCallsReleaseTheirMemory()
    {
        using var release = new ManualResetEventSlim();
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                release.Wait(TimeSpan.FromSeconds(30));
                module.Answer(call.Id, "{}");
                return;
            }

            FakeModule.Default(module, call);
        });
        var source = ModuleSource.Resolve(Named, _ => null);
        const int limit = 32;
        var transport = WasmTransport.Start(source, module.Launch, NullLogger.Instance, maxQueuedCalls: limit);
        await using var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);

        var running = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token);
        await WaitForAsync(() => module.Calls.Any(call => call.Method == "Evaluate"));

        var baseline = MeasureHeapBytes();
        var (peakQueued, heapWhileQueued) = await QueueOverflowAndCancelAsync(connection, transport, limit);

        Assert.Equal(limit, peakQueued);
        Assert.Equal(0, transport.QueuedCount);
        Assert.True(heapWhileQueued >= baseline + (48L << 20), $"Expected queued frames to hold >= 48 MiB above baseline ({baseline}), got {heapWhileQueued}.");

        var heapAfterCancel = MeasureHeapBytes();
        Assert.True(
            heapAfterCancel < heapWhileQueued - (40L << 20),
            $"Expected cancelled queued frames to be released while running call is still active (queued: {heapWhileQueued}, after cancel: {heapAfterCancel}).");

        release.Set();
        await running;
        var info = await connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>("GetServerInfo", new Wire.ServerInfoRequest(), Token);
        Assert.Equal("v1.2.3", info.Version);
        Assert.Equal(["GetServerInfo", "Evaluate", "GetServerInfo"], module.Calls.Select(call => call.Method));
    }

    [Fact]
    public async Task LateAnswerRacingAbandonNeverLeavesAQueuedCallHanging()
    {
        for (var iteration = 0; iteration < 200; iteration++)
        {
            using var release = new ManualResetEventSlim();
            var module = new FakeModule((module, call) =>
            {
                if (call.Method == "Evaluate")
                {
                    release.Wait(TimeSpan.FromSeconds(5));
                    module.Answer(call.Id, "{}");
                    return;
                }

                FakeModule.Default(module, call);
            });
            await using var connection = await OpenAsync(module, new WasmEngineOptions { ModulePath = "m.wasm", RequestTimeout = TimeSpan.FromSeconds(2) });
            using var cancelA = CancellationTokenSource.CreateLinkedTokenSource(Token);

            var callA = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
                "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "a" }, cancelA.Token);
            await WaitForAsync(() => module.Calls.Any(call => call.Method == "Evaluate"));
            var callB = connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>("GetServerInfo", new Wire.ServerInfoRequest(), Token);

            // Race A's answer against A's cancellation: B must either succeed or fail Unavailable immediately, never time out.
            release.Set();
            await cancelA.CancelAsync();

            try
            {
                await callA;
            }
            catch (OperationCanceledException)
            {
            }
            catch (TransportException e) when (e.StatusCode == StatusCode.Unavailable)
            {
            }

            try
            {
                var info = await callB;
                Assert.Equal("v1.2.3", info.Version);
            }
            catch (TransportException e)
            {
                Assert.Equal(StatusCode.Unavailable, e.StatusCode);
            }
        }
    }

    [Fact]
    public async Task ClosingAfterCancelNeverLaunchesASecondInstanceOrLeaks()
    {
        using var started = new ManualResetEventSlim();
        using var release = new ManualResetEventSlim();
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                started.Set();
                release.Wait(TimeSpan.FromSeconds(5));
                return;
            }

            FakeModule.Default(module, call);
        });
        var source = ModuleSource.Resolve(Named, _ => null);
        var transport = WasmTransport.Start(source, module.Launch, NullLogger.Instance);
        var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);

        var running = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, cancel.Token);
        Assert.True(started.Wait(TimeSpan.FromSeconds(5), Token));

        await cancel.CancelAsync();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => running);
        release.Set();

        var followup = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>(
            "GetServerInfo", new Wire.ServerInfoRequest(), Token));
        Assert.Equal(StatusCode.Unavailable, followup.StatusCode);

        await connection.DisposeAsync();
        Assert.Equal(1, module.Launches);
        Assert.True(transport.Exited.IsCompleted);
    }

    [Fact]
    public async Task EncodingPastTheDeadlineRefusesBeforeSending()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "GetServerInfo")
            {
                Thread.Sleep(TimeSpan.FromMilliseconds(100));
            }

            FakeModule.Default(module, call);
        });
        var source = ModuleSource.Resolve(Named, _ => null);
        var transport = WasmTransport.Start(source, module.Launch, NullLogger.Instance);
        await using var connection = await Connection.OpenInProcessAsync(transport, source.Address, new ConnectionOptions(), Token);
        Assert.True(RpcMethods.TryResolve<Wire.EvaluateRequest, Wire.EvaluateResponse>("Evaluate", out var evaluate, out _));
        var huge = new string('x', 30 << 20);

        var late = await Assert.ThrowsAsync<TransportException>(() => transport.UnaryAsync(
            evaluate, new Wire.EvaluateRequest { ModelHash = "h", Expression = huge }, DateTime.UtcNow + TimeSpan.FromMilliseconds(20), Token));

        Assert.Equal(StatusCode.DeadlineExceeded, late.StatusCode);
        Assert.DoesNotContain(module.Calls, call => call.Method == "Evaluate");
    }

    private static async Task<(int PeakQueued, long HeapWhileQueued)> QueueOverflowAndCancelAsync(Connection connection, WasmTransport transport, int limit)
    {
        using var cancel = CancellationTokenSource.CreateLinkedTokenSource(Token);
        var queued = new Task[limit];
        for (var i = 0; i < limit; i++)
        {
            var payload = new string((char)('a' + (i % 26)), 2 << 20);
            queued[i] = connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
                "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = payload }, cancel.Token);
        }

        var peakQueued = transport.QueuedCount;
        var overflow = await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "overflow" }, Token));
        Assert.Equal(StatusCode.ResourceExhausted, overflow.StatusCode);

        var heapWhileQueued = MeasureHeapBytes();
        await cancel.CancelAsync();
        foreach (var task in queued)
        {
            await Assert.ThrowsAnyAsync<OperationCanceledException>(() => task);
        }

        return (peakQueued, heapWhileQueued);
    }

    [Fact]
    public void AFailingLauncherDisposesTheTransportsClientPipeHandle()
    {
        Microsoft.Win32.SafeHandles.SafePipeHandle? captured = null;

        Assert.Throws<InvalidOperationException>(() =>
            WasmTransport.Start(
                ModuleSource.Resolve(Named, _ => null),
                (_, input, _) =>
                {
                    captured = input;
                    throw new InvalidOperationException("boom");
                },
                Microsoft.Extensions.Logging.Abstractions.NullLogger.Instance));

        Assert.NotNull(captured);
        Assert.True(captured!.IsClosed);
    }

    [Theory]
    [InlineData("ExecuteAction", "seed")]
    [InlineData("ExecuteAction", "draws")]
    [InlineData("ExecuteAction", "clockStep")]
    [InlineData("ExecuteState", "seed")]
    [InlineData("ExecuteState", "draws")]
    [InlineData("ExecuteState", "clockStep")]
    [InlineData("GetDiagnostics", "disableLint")]
    [InlineData("GetDiagnostics", "enableLint")]
    public async Task AnOptionAModuleWithoutRunLintOptionsWouldIgnoreIsRefusedBeforeItIsSent(string method, string option)
    {
        var module = new FakeModule(AnswerEveryCall(FakeModule.ServerInfo));
        await using var connection = await OpenAsync(module);

        var refused = await Assert.ThrowsAsync<ServiceException>(() => CallWithAsync(connection, method, option));

        Assert.Equal(StatusCode.Unimplemented, refused.StatusCode);
        Assert.Equal($"sysml.SysMLService/{method}", refused.Method);
        Assert.Equal($"{method}: sysml-wasm does not support {option}; use a newer module or sysml-grpc", refused.ServiceMessage);
        Assert.Equal(["GetServerInfo"], module.Calls.Select(call => call.Method));
        Assert.Equal("v1.2.3", (await connection.CallAsync<Wire.ServerInfoRequest, Wire.ServerInfoResponse>("GetServerInfo", new Wire.ServerInfoRequest(), Token)).Version);
    }

    [Fact]
    public async Task AnOptionAnEndedModuleWithoutRunLintOptionsWouldIgnoreFailsAsTheEndedConnectionDoes()
    {
        var module = new FakeModule((module, call) =>
        {
            if (call.Method == "Evaluate")
            {
                module.Stop("exited with status 2");
                return;
            }

            FakeModule.Default(module, call);
        });
        await using var connection = await OpenAsync(module);
        await Assert.ThrowsAsync<TransportException>(() => connection.CallAsync<Wire.EvaluateRequest, Wire.EvaluateResponse>(
            "Evaluate", new Wire.EvaluateRequest { ModelHash = "h", Expression = "1" }, Token));

        var ended = await Assert.ThrowsAsync<TransportException>(() => CallWithAsync(connection, "ExecuteAction", "seed"));

        Assert.Equal(StatusCode.Unavailable, ended.StatusCode);
        Assert.Contains("exited with status 2; open another connection", ended.Message, StringComparison.Ordinal);
    }

    [Theory]
    [InlineData("ExecuteAction")]
    [InlineData("ExecuteState")]
    [InlineData("GetDiagnostics")]
    public async Task ACallWithoutThoseOptionsIsSentToAModuleWithoutRunLintOptions(string method)
    {
        var module = new FakeModule(AnswerEveryCall(FakeModule.ServerInfo));
        await using var connection = await OpenAsync(module);

        await CallWithAsync(connection, method, option: null);

        Assert.Equal(["GetServerInfo", method], module.Calls.Select(call => call.Method));
    }

    [Theory]
    [InlineData("ExecuteAction", "seed", "\"42\"")]
    [InlineData("ExecuteAction", "draws", "\"average\"")]
    [InlineData("ExecuteAction", "clockStep", "0.5")]
    [InlineData("ExecuteState", "seed", "\"42\"")]
    [InlineData("ExecuteState", "draws", "\"average\"")]
    [InlineData("ExecuteState", "clockStep", "0.5")]
    [InlineData("GetDiagnostics", "disableLint", "[\"undeclared-signal\"]")]
    [InlineData("GetDiagnostics", "enableLint", "[\"rounded-real-literal\"]")]
    public async Task AModuleAdvertisingRunLintOptionsIsSentThem(string method, string option, string sent)
    {
        var module = new FakeModule(AnswerEveryCall("""{"version":"v1.2.3","capabilities":["parse_sources","run_lint_options"]}"""));
        await using var connection = await OpenAsync(module);

        await CallWithAsync(connection, method, option);

        var call = module.Calls.Last();
        Assert.Equal(method, call.Method);
        Assert.Equal(sent, JsonSerializer.Serialize(call.Params.GetProperty(option)));
    }

    private static Action<FakeModule, FakeCall> AnswerEveryCall(string serverInfo) =>
        (module, call) => module.Answer(call.Id, call.Method == "GetServerInfo" ? serverInfo : "{}");

    // Calls the method with the one option set, or with none.
    private static Task CallWithAsync(Connection connection, string method, string? option)
    {
        if (method == "GetDiagnostics")
        {
            var diagnostics = new Wire.DiagnosticsRequest { ModelHash = "h" };
            if (option == "disableLint")
            {
                diagnostics.DisableLint.Add("undeclared-signal");
            }
            else if (option == "enableLint")
            {
                diagnostics.EnableLint.Add("rounded-real-literal");
            }

            return connection.CallAsync<Wire.DiagnosticsRequest, Wire.DiagnosticsResponse>(method, diagnostics, Token);
        }

        if (method == "ExecuteState")
        {
            var state = new Wire.ExecuteStateRequest { ModelHash = "h", StateMachineSymbolId = "P::s" };
            if (option == "seed")
            {
                state.Seed = 42;
            }
            else if (option == "draws")
            {
                state.Draws = "average";
            }
            else if (option == "clockStep")
            {
                state.ClockStep = 0.5;
            }

            return connection.CallAsync<Wire.ExecuteStateRequest, Wire.ExecuteStateResponse>(method, state, Token);
        }

        var action = new Wire.ExecuteActionRequest { ModelHash = "h", ActionSymbolId = "P::a" };
        if (option == "seed")
        {
            action.Seed = 42;
        }
        else if (option == "draws")
        {
            action.Draws = "average";
        }
        else if (option == "clockStep")
        {
            action.ClockStep = 0.5;
        }

        return connection.CallAsync<Wire.ExecuteActionRequest, Wire.ExecuteActionResponse>(method, action, Token);
    }

    private static long MeasureHeapBytes()
    {
        GC.Collect(GC.MaxGeneration, GCCollectionMode.Forced, blocking: true, compacting: true);
        GC.WaitForPendingFinalizers();
        GC.Collect(GC.MaxGeneration, GCCollectionMode.Forced, blocking: true, compacting: true);
        return GC.GetTotalMemory(forceFullCollection: true);
    }

    private static string Framed(string body) => $"Content-Length: {Encoding.UTF8.GetByteCount(body)}\r\n\r\n{body}";

    private static Task<Connection> OpenAsync(FakeModule module, WasmEngineOptions? options = null, Func<string, string?>? environment = null) =>
        WasmEngine.OpenAsync(options ?? Named, environment ?? (_ => null), module.Launch, Token);

    private static async Task WaitForAsync(Func<bool> condition)
    {
        while (!condition())
        {
            await Task.Delay(10, Token);
        }
    }
}
