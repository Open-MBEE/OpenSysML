using System;
using System.Linq;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// GetInstance through the typed API, and the graph cutoffs an instantiation reports: an object fetched by id and by
/// path with its reachable objects and diagnostics read whole, the cutoff diagnostics told apart, completeness known
/// only from a service that reports cutoffs, a failure in the answer and a malformed answer refused, and what no
/// service would accept refused before sending.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelInstanceFetchTests
{
    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AnObjectIsFetchedByIdOrByPathWithWhatItReachesAndItsCutoffs(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("GetInstance", Wire.GetInstanceRequest.Parser, _ => new Wire.GetInstanceResponse
            {
                Instance = new Wire.Instance { Id = 3, TypeSymbolId = "Fuel::Wheel" },
                Instances = { new Wire.Instance { Id = 3, TypeSymbolId = "Fuel::Wheel" }, new Wire.Instance { Id = 4, TypeSymbolId = "Fuel::Hub" } },
                Diagnostics =
                {
                    FakeModels.Diagnostic("warning", "stopped at 2 objects", "graph-object-bound"),
                    FakeModels.Diagnostic("info", "unrelated", "some-other-code"),
                },
            });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("h");
        var token = TestContext.Current.CancellationToken;

        var byId = await model.GetInstanceAsync(3, token);
        var byPath = await model.GetInstanceAtAsync("Fuel::vehicle.wheels[2]", token);

        Assert.Equal(
            [
                new Wire.GetInstanceRequest { ModelHash = "h", Object = new Wire.DocumentObject { InstanceId = 3 } },
                new Wire.GetInstanceRequest { ModelHash = "h", Object = new Wire.DocumentObject { Path = "Fuel::vehicle.wheels[2]" } },
            ],
            handler.RequestsFor("GetInstance").Select(request => request.Message(Wire.GetInstanceRequest.Parser)));
        foreach (var fetched in new[] { byId, byPath })
        {
            Assert.Equal(3, fetched.Root.Id);
            Assert.Equal("Fuel::Wheel", fetched.Root.TypeSymbolId);
            Assert.Equal([3L, 4L], fetched.Reachable.Select(instance => instance.Id));
            Assert.Equal(["graph-object-bound", "some-other-code"], fetched.Diagnostics.Select(diagnostic => diagnostic.Code));
            Assert.Equal("graph-object-bound", Assert.Single(fetched.Cutoffs).Code);
            Assert.True(fetched.CutoffsReported);
            Assert.False(fetched.Complete);
        }
    }

    public static TheoryData<string> CutoffCodes => new() { "graph-object-bound", "graph-depth-bound", "graph-recursive-type" };

    [Theory]
    [MemberData(nameof(CutoffCodes))]
    public async Task EachCutoffCodeMarksAnInstantiationIncomplete(string code)
    {
        using var handler = Instantiating(FakeModels.ModelCapabilities, FakeModels.Diagnostic("warning", "cut", code));
        await using var connection = await FakeConnection.OpenAsync(handler);

        var built = await connection.ModelByHash("h").InstantiateAsync("Fuel::vehicle", TestContext.Current.CancellationToken);

        Assert.Equal(code, Assert.Single(built.Cutoffs).Code);
        Assert.False(built.Complete);
    }

    [Fact]
    public async Task CompletenessIsKnownOnlyFromAServiceThatReportsCutoffs()
    {
        using var reporting = Instantiating(FakeModels.ModelCapabilities, FakeModels.Diagnostic("warning", "unrelated", "unbound-feature"));
        await using var reportingConnection = await FakeConnection.OpenAsync(reporting);
        using var older = Instantiating([.. FakeModels.ModelCapabilities.Except([Capabilities.GraphCutoffWarnings])]);
        await using var olderConnection = await FakeConnection.OpenAsync(older);
        using var olderCut = Instantiating([.. FakeModels.ModelCapabilities.Except([Capabilities.GraphCutoffWarnings])], FakeModels.Diagnostic("warning", "cut", "graph-depth-bound"));
        await using var olderCutConnection = await FakeConnection.OpenAsync(olderCut);
        var token = TestContext.Current.CancellationToken;

        var whole = await reportingConnection.ModelByHash("h").InstantiateAsync("Fuel::vehicle", token);
        var unknown = await olderConnection.ModelByHash("h").InstantiateAsync("Fuel::vehicle", token);
        var cut = await olderCutConnection.ModelByHash("h").InstantiateAsync("Fuel::vehicle", token);

        Assert.True(whole.CutoffsReported);
        Assert.Empty(whole.Cutoffs);
        Assert.True(whole.Complete);
        Assert.False(unknown.CutoffsReported);
        Assert.Null(unknown.Complete);
        Assert.False(cut.CutoffsReported);
        Assert.False(cut.Complete);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AFailureInTheAnswerAMalformedAnswerAndARefusalAreToldApart(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("GetInstance", Wire.GetInstanceRequest.Parser, request => request.Object.InstanceId switch
            {
                1 => new Wire.GetInstanceResponse { Error = "graph unreadable", Diagnostics = { FakeModels.Diagnostic("error", "bad feature") } },
                2 => new Wire.GetInstanceResponse(),
                _ => new Wire.GetInstanceResponse(),
            });
        await using var connection = await FakeConnection.OpenAsync(handler);
        using var refusing = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities };
        refusing.Respond = (_, _) => Task.FromResult(refusing.Refuse(StatusCode.NotFound, "no object #99"));
        await using var refusingConnection = await FakeConnection.OpenAsync(refusing);
        var model = connection.ModelByHash("h");
        var token = TestContext.Current.CancellationToken;

        var failed = await Assert.ThrowsAsync<ModelException>(() => model.GetInstanceAsync(1, token));
        var empty = await Assert.ThrowsAsync<TransportException>(() => model.GetInstanceAsync(2, token));
        var notFound = await Assert.ThrowsAsync<ServiceException>(() => refusingConnection.ModelByHash("h").GetInstanceAsync(99, token));

        Assert.Contains("graph unreadable", failed.Message, StringComparison.Ordinal);
        Assert.Equal("bad feature", Assert.Single(failed.Diagnostics).Message);
        Assert.Contains("neither an instance nor a failure", empty.Message, StringComparison.Ordinal);
        Assert.Equal(StatusCode.NotFound, notFound.StatusCode);
        Assert.Equal("no object #99", notFound.ServiceMessage);
    }

    [Fact]
    public async Task WhatNoServiceWouldAnswerIsRefusedBeforeAnythingIsSent()
    {
        using var handler = new FakeServiceHandler { Capabilities = FakeModels.ModelCapabilities };
        await using var connection = await FakeConnection.OpenAsync(handler);
        using var older = new FakeServiceHandler { Capabilities = [.. FakeModels.ModelCapabilities.Except([Capabilities.InstanceFetch])] };
        await using var olderConnection = await FakeConnection.OpenAsync(older);
        var model = connection.ModelByHash("h");
        var token = TestContext.Current.CancellationToken;

        await Assert.ThrowsAsync<ArgumentOutOfRangeException>(() => model.GetInstanceAsync(0, token));
        await Assert.ThrowsAsync<ArgumentOutOfRangeException>(() => model.GetInstanceAsync(-1, token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.GetInstanceAtAsync(string.Empty, token));
        await Assert.ThrowsAsync<ArgumentNullException>(() => model.GetInstanceAtAsync(null!, token));
        var byId = await Assert.ThrowsAsync<CapabilityException>(() => olderConnection.ModelByHash("h").GetInstanceAsync(1, token));
        var byPath = await Assert.ThrowsAsync<CapabilityException>(() => olderConnection.ModelByHash("h").GetInstanceAtAsync("#1", token));

        Assert.All([byId, byPath], error => Assert.Equal(Capabilities.InstanceFetch, error.Capability));
        Assert.Equal(["GetServerInfo"], handler.Requests.Select(request => request.Method));
        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
    }

    private static FakeServiceHandler Instantiating(string[] capabilities, params Wire.Diagnostic[] diagnostics) =>
        new FakeServiceHandler { Capabilities = capabilities }
            .On("Instantiate", Wire.InstantiateRequest.Parser, _ => new Wire.InstantiateResponse
            {
                Instance = new Wire.Instance { Id = 1, TypeSymbolId = "Fuel::vehicle" },
                Instances = { new Wire.Instance { Id = 1, TypeSymbolId = "Fuel::vehicle" } },
                Diagnostics = { diagnostics },
            });
}
