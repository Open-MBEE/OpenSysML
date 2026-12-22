using System;
using System.Linq;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// Two request options a newer service reads, over every wire: <see cref="SourcesOptions.Keep"/> sent as stated,
/// true, false or left out, and a conversion's <see cref="ConvertProjection"/> sent selector by selector, each refused
/// before sending by a service that would ignore it, and an empty projection sent to any service since it changes nothing.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelRetentionAndProjectionTests
{
    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task KeepIsSentOnlyAsStated(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("ParseSources", Wire.ParseSourcesRequest.Parser, _ => new Wire.ParseSourcesResponse { ModelHash = "m", Roots = { FakeModels.Symbol("r", string.Empty, "RootNamespace") } });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var token = TestContext.Current.CancellationToken;

        foreach (var keep in new bool?[] { true, false, null })
        {
            await connection.ParseSourcesAsync([SourceDocument.Inline("package A;", "a")], new SourcesOptions { Keep = keep }, token);
        }

        var sent = handler.RequestsFor("ParseSources").Select(request => request.Message(Wire.ParseSourcesRequest.Parser)).ToList();
        Assert.Equal([true, true, false], sent.Select(request => request.HasKeep));
        Assert.Equal([true, false, false], sent.Select(request => request.Keep));
        Assert.Null(SourcesOptions.Default.Keep);
    }

    [Theory]
    [InlineData(true)]
    [InlineData(false)]
    public async Task AStatedKeepIsRefusedByAServiceThatWouldIgnoreIt(bool keep)
    {
        using var older = new FakeServiceHandler { Capabilities = [.. FakeModels.ModelCapabilities.Except([Capabilities.ParseSourcesKeep])] };
        await using var connection = await FakeConnection.OpenAsync(older);

        var refused = await Assert.ThrowsAsync<CapabilityException>(() => connection.ParseSourcesAsync(
            [SourceDocument.Inline("package A;", "a")], new SourcesOptions { Keep = keep }, TestContext.Current.CancellationToken));

        Assert.Equal(Capabilities.ParseSourcesKeep, refused.Capability);
        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AProjectionIsSentSelectorBySelector(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("Convert", Wire.ConvertRequest.Parser, _ => CompleteConversionWire.ApiJsonConversion);
        await using var connection = await FakeConnection.OpenAsync(handler);
        var token = TestContext.Current.CancellationToken;
        string[] names = ["Demo::vehicle", "Demo::Wheel"];
        var projection = new ConvertProjection { QualifiedNames = names, Metaclasses = ["PartDefinition"], AnnotationTypes = ["Safety"] };
        names[0] = "changed";

        await connection.ConvertAsync(ConvertSource.Inline("package P;"), ConversionFormat.ApiJson, new ConvertOptions { Projection = projection }, token);
        await connection.ConvertAsync(ConvertSource.Inline("package P;"), ConversionFormat.ApiJson, new ConvertOptions { Projection = new ConvertProjection() }, token);
        await connection.ConvertAsync(ConvertSource.Inline("package P;"), ConversionFormat.ApiJson, cancellationToken: token);

        var sent = handler.RequestsFor("Convert").Select(request => request.Message(Wire.ConvertRequest.Parser)).ToList();
        Assert.Equal(
            new Wire.ConvertProjection { QualifiedNames = { "Demo::vehicle", "Demo::Wheel" }, Metaclasses = { "PartDefinition" }, AnnotationTypes = { "Safety" } },
            sent[0].Projection);
        Assert.Equal(new Wire.ConvertProjection(), sent[1].Projection);
        Assert.Null(sent[2].Projection);
        Assert.Equal(["Demo::vehicle", "Demo::Wheel"], projection.QualifiedNames);
        Assert.Empty(new ConvertProjection().Metaclasses);
    }

    [Fact]
    public async Task OnlyAProjectionThatSelectsIsRefusedByAServiceThatWouldIgnoreIt()
    {
        using var older = new FakeServiceHandler { Capabilities = [.. FakeModels.ModelCapabilities.Except([Capabilities.ConvertProjection])] }
            .On("Convert", Wire.ConvertRequest.Parser, _ => CompleteConversionWire.ApiJsonConversion);
        await using var connection = await FakeConnection.OpenAsync(older);
        var token = TestContext.Current.CancellationToken;
        ConvertProjection[] selecting =
        [
            new() { QualifiedNames = ["A"] },
            new() { Metaclasses = ["PartUsage"] },
            new() { AnnotationTypes = ["Comment"] },
        ];

        foreach (var projection in selecting)
        {
            var refused = await Assert.ThrowsAsync<CapabilityException>(() => connection.ConvertAsync(
                ConvertSource.Inline("package P;"), ConversionFormat.ApiJson, new ConvertOptions { Projection = projection }, token));
            Assert.Equal(Capabilities.ConvertProjection, refused.Capability);
        }

        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
        await connection.ConvertAsync(ConvertSource.Inline("package P;"), ConversionFormat.ApiJson, new ConvertOptions { Projection = new ConvertProjection() }, token);
        Assert.Single(older.RequestsFor("Convert"));
    }

    [Fact]
    public void AProjectionRefusesAMissingSelector()
    {
        Assert.Throws<ArgumentNullException>(() => new ConvertProjection { QualifiedNames = null! });
        Assert.Throws<ArgumentException>(() => new ConvertProjection { Metaclasses = ["PartUsage", null!] });
    }
}
