using System;
using System.Linq;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// The unit system of Evaluate, EvaluateCalc, ExecuteAction and RunAnalysis through the typed API, over every wire:
/// sent only when named, and refused before anything is sent by a service that would ignore it and answer in the
/// default units.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelUnitSystemTests
{
    private const string Hash = "h";
    private const string Named = "us-customary";

    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AUnitSystemIsSentOnlyWhenNamed(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities.Append(Capabilities.UnitSystem).Distinct()] }
            .On("Evaluate", Wire.EvaluateRequest.Parser, request => new Wire.EvaluateResponse { Result = new Wire.Value { IntValue = 2 }, UnitSystem = request.UnitSystem })
            .On("EvaluateCalc", Wire.EvaluateCalcRequest.Parser, request => new Wire.EvaluateCalcResponse { Result = new Wire.Value { IntValue = 2 }, UnitSystem = request.UnitSystem })
            .On("ExecuteAction", Wire.ExecuteActionRequest.Parser, request => new Wire.ExecuteActionResponse { UnitSystem = request.UnitSystem })
            .On("RunAnalysis", Wire.RunAnalysisRequest.Parser, request => new Wire.RunAnalysisResponse { UnitSystem = request.UnitSystem });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);
        var token = TestContext.Current.CancellationToken;

        string?[] reported =
        [
            (await model.EvaluateAsync("1 + 1", cancellationToken: token)).UnitSystem,
            (await model.EvaluateAsync("1 + 1", new EvalOptions { UnitSystem = Named }, token)).UnitSystem,
            (await model.CalcAsync("U::Total", cancellationToken: token)).UnitSystem,
            (await model.CalcAsync("U::Total", options: new CalcOptions { UnitSystem = Named }, cancellationToken: token)).UnitSystem,
            (await model.ExecuteActionAsync("U::Sum", cancellationToken: token)).UnitSystem,
            (await model.ExecuteActionAsync("U::Sum", options: new RunOptions { UnitSystem = Named }, cancellationToken: token)).UnitSystem,
            (await model.RunAnalysisAsync("U::Reach", cancellationToken: token)).UnitSystem,
            (await model.RunAnalysisAsync("U::Reach", new AnalysisOptions { UnitSystem = Named }, token)).UnitSystem,
        ];

        Assert.Equal([null, Named, null, Named, null, Named, null, Named], reported);
        string[] sent = [string.Empty, Named];
        Assert.Equal(sent, handler.RequestsFor("Evaluate").Select(request => request.Message(Wire.EvaluateRequest.Parser).UnitSystem));
        Assert.Equal(sent, handler.RequestsFor("EvaluateCalc").Select(request => request.Message(Wire.EvaluateCalcRequest.Parser).UnitSystem));
        Assert.Equal(sent, handler.RequestsFor("ExecuteAction").Select(request => request.Message(Wire.ExecuteActionRequest.Parser).UnitSystem));
        Assert.Equal(sent, handler.RequestsFor("RunAnalysis").Select(request => request.Message(Wire.RunAnalysisRequest.Parser).UnitSystem));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AUnitSystemIsRefusedByAServiceThatReportsInNone(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities.Except([Capabilities.UnitSystem])] };
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);
        var token = TestContext.Current.CancellationToken;
        var run = new RunOptions { UnitSystem = Named };
        var analysis = new AnalysisOptions { UnitSystem = Named };
        Func<Task>[] calls =
        [
            () => model.EvaluateAsync("1 + 1", new EvalOptions { UnitSystem = Named }, token),
            () => model.EvalAsync("1 + 1", new EvalOptions { UnitSystem = Named }, token),
            () => model.CalcAsync("U::Total", options: new CalcOptions { UnitSystem = Named }, cancellationToken: token),
            () => model.ExecuteActionAsync("U::Sum", options: run, cancellationToken: token),
            () => model.ExploreActionAsync("U::Sum", options: run, cancellationToken: token),
            () => model.RunAnalysisAsync("U::Reach", analysis, token),
            () => model.ExploreAnalysisAsync("U::Reach", analysis, token),
        ];

        foreach (var call in calls)
        {
            var refused = await Assert.ThrowsAsync<CapabilityException>(call);
            Assert.Equal(Capabilities.UnitSystem, refused.Capability);
        }

        await Assert.ThrowsAsync<ArgumentException>(() => model.CalcAsync("U::Total", options: new CalcOptions { UnitSystem = string.Empty }, cancellationToken: token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.ExecuteStateAsync("U::Machine", options: run, cancellationToken: token));
        Assert.Equal(["GetServerInfo"], handler.Requests.Select(request => request.Method));
    }
}
