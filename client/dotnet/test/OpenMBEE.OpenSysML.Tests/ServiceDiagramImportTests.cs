using System;
using System.IO;
using System.Threading;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// Importing a draw.io file against a real sysml-grpc over every client wire: a view the service drew imported back
/// with nothing to change; a retyped label renaming the element and its references into a new model while the old one
/// stays as it was; a dry run that reports the same edits and makes no model; a rename the model refuses kept as a
/// notice; and the service's refusals as statuses.
/// </summary>
[Trait(Category.Name, Category.Integration)]
public sealed class ServiceDiagramImportTests(ServiceFixture services) : IClassFixture<ServiceFixture>
{
    private const string View = "PlantViews::loopView";
    private const string PumpLabel = "label=\"«part»&#xA;pump\"";

    public static TheoryData<ClientWire> Wires => ClientWires.All;

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AViewTheServiceDrewImportsBackWithNothingToChange(ClientWire wire)
    {
        await using var connection = await OpenAsync(wire, graphvizDot: "no-such-dot");
        var model = await PlantAsync(connection);
        var drawn = await DrawAsync(model);

        var result = await model.ImportDiagramAsync(drawn, cancellationToken: Token);

        Assert.Equal(await File.ReadAllTextAsync(Fixture("import_diagram.drawio"), Token), drawn);
        Assert.Equal(View, result.View);
        Assert.Empty(result.Edits);
        Assert.Empty(result.Notices);
        Assert.Null(result.Content);
        Assert.Empty(result.Documents);
        Assert.Same(model, result.Model);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ARetypedLabelRenamesTheElementAndADryRunMakesNoModel(ClientWire wire)
    {
        await using var connection = await OpenAsync(wire);
        var model = await PlantAsync(connection);
        var drawn = await DrawAsync(model);
        Assert.Contains(PumpLabel, drawn, StringComparison.Ordinal);
        var renamed = drawn.Replace(PumpLabel, "label=\"«part»&#xA;feedPump\"", StringComparison.Ordinal);

        var dry = await model.ImportDiagramAsync(renamed, new DiagramImportOptions { View = View, DryRun = true }, Token);
        var made = await model.ImportDiagramAsync(renamed, cancellationToken: Token);

        var edit = Assert.Single(dry.Edits);
        Assert.Equal(("Rename", "Plant::Loop::pump", "feedPump", "«part»\nfeedPump"), (edit.Kind, edit.Target, edit.NewName, edit.Label));
        Assert.NotEmpty(edit.Cell);
        Assert.True(dry.IsDryRun);
        Assert.Contains("part feedPump : Pump;", dry.Content, StringComparison.Ordinal);
        Assert.Equal(dry.Edits, made.Edits);
        Assert.Equal(dry.Content, made.Content);
        Assert.Single(made.Documents);
        Assert.NotEqual(model.Hash, made.Model!.Hash);
        Assert.Empty((await made.Model.ImportDiagramAsync(await DrawAsync(made.Model), cancellationToken: Token)).Edits);
        Assert.Contains(PumpLabel, await DrawAsync(model), StringComparison.Ordinal);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ARenameTheModelRefusesIsANoticeAndRefusalsAreStatuses(ClientWire wire)
    {
        await using var connection = await OpenAsync(wire);
        var model = await PlantAsync(connection);
        var drawn = await DrawAsync(model);

        var taken = await model.ImportDiagramAsync(drawn.Replace(PumpLabel, "label=\"«part»&#xA;tank\"", StringComparison.Ordinal), new DiagramImportOptions { Inline = true }, Token);
        var other = await Assert.ThrowsAsync<ServiceException>(() => model.ImportDiagramAsync(drawn, new DiagramImportOptions { View = "PlantViews::other" }, Token));
        var empty = await Assert.ThrowsAsync<ServiceException>(() => model.ImportDiagramAsync(string.Empty, cancellationToken: Token));
        var gone = await Assert.ThrowsAsync<ModelNotFoundException>(() => connection.ModelByHash("gone").ImportDiagramAsync(drawn, cancellationToken: Token));

        Assert.Empty(taken.Edits);
        Assert.Contains("not renamed to \"tank\"", Assert.Single(taken.Notices), StringComparison.Ordinal);
        Assert.Same(model, taken.Model);
        Assert.Equal(StatusCode.InvalidArgument, other.StatusCode);
        Assert.Contains("PlantViews::other", other.ServiceMessage, StringComparison.Ordinal);
        Assert.Equal(StatusCode.InvalidArgument, empty.StatusCode);
        Assert.NotNull(gone.ServiceMessage);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ADrawnShapeIsDeclaredOnlyWithStructure(ClientWire wire)
    {
        await using var connection = await OpenAsync(wire);
        var model = await PlantAsync(connection);
        var export = await DrawAsync(model);
        Assert.Contains("<object id=\"n0\" label=\"«part def»&#xA;Loop\"", export, StringComparison.Ordinal);
        var drawn = export.Replace(
            "</root>",
            "<mxCell id=\"u1\" value=\"«part» valve\" style=\"rounded=1;html=1;\" vertex=\"1\" parent=\"n0\"><mxGeometry x=\"300\" y=\"90\" width=\"80\" height=\"40\" as=\"geometry\"/></mxCell></root>",
            StringComparison.Ordinal);

        var plain = await model.ImportDiagramAsync(drawn, cancellationToken: Token);
        var made = await model.ImportDiagramAsync(drawn, new DiagramImportOptions { Structure = true }, Token);

        Assert.Empty(plain.Edits);
        Assert.Equal(["u1"], plain.Unknown);
        Assert.Equal(("add", "add part valve to Plant::Loop", "u1"), (made.Edits[0].Kind, made.Edits[0].Target, made.Edits[0].Cell));
        Assert.Empty(made.Unknown);
        Assert.Contains("part valve;", made.Content!, StringComparison.Ordinal);
        Assert.NotSame(model, made.Model);
    }

    [Fact]
    public async Task AServiceWithoutTheStructureCapabilityStillImportsTheLayout()
    {
        var service = await services.ServiceAsync("connect", "import_diagram_structure");
        await using var connection = await Connection.OpenAsync(ClientWire.Grpc.To(service.Address), Token);
        var model = await PlantAsync(connection);
        var drawn = await DrawAsync(model);

        var withheld = await Assert.ThrowsAsync<CapabilityException>(() => model.ImportDiagramAsync(drawn, new DiagramImportOptions { Structure = true }, Token));
        var plain = await model.ImportDiagramAsync(drawn, cancellationToken: Token);

        Assert.Equal(Capabilities.ImportDiagramStructure, withheld.Capability);
        Assert.Same(model, plain.Model);
    }

    [Fact]
    public async Task AServiceWithoutTheCapabilityIsAskedNothing()
    {
        var service = await services.ServiceAsync("connect", "import_diagram");
        await using var connection = await Connection.OpenAsync(ClientWire.Grpc.To(service.Address), Token);
        var model = await PlantAsync(connection);

        var withheld = await Assert.ThrowsAsync<CapabilityException>(() => model.ImportDiagramAsync("<mxfile/>", cancellationToken: Token));

        Assert.Equal(Capabilities.ImportDiagram, withheld.Capability);
    }

    private static async Task<Model> PlantAsync(Connection connection) =>
        (await connection.LoadContentAsync(await File.ReadAllTextAsync(Fixture("import_diagram.sysml"), Token), cancellationToken: Token)).RequireNoErrors();

    private static async Task<string> DrawAsync(Model model) =>
        (await model.RenderViewAsync(View, new RenderViewOptions { Form = "drawio" }, Token)).Text;

    private static string Fixture(string name) => Repository.PathOf("conformance", "fixtures", name);

    private async Task<Connection> OpenAsync(ClientWire wire, string? graphvizDot = null)
    {
        var service = await services.ServiceAsync("connect", graphvizDot: graphvizDot);
        return await Connection.OpenAsync(wire.To(service.Address), Token);
    }
}
