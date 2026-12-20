using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// ImportDiagram through the typed API, over every wire: every option sent as the schema writes it, every field of the
/// answer read, the imported model told from the one imported into and from a dry run that made none, a refusal kept
/// with its diagnostics, the gate and option shapes judged before anything is sent, statuses mapped as the service
/// means them, and a malformed answer refused rather than read.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelDiagramImportTests
{
    private const string Hash = "diagram-hash";
    private const string Drawio = "<mxfile/>";

    public static TheoryData<ClientWire> Wires => ClientWires.All;

    /// <summary>Each malformed answer, by the view its request is routed on.</summary>
    public static TheoryData<string> MalformedImports() => new(Malformed.Keys);

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    private static Wire.ImportDiagramResponse Imported => new()
    {
        View = "V::loop",
        Edits =
        {
            new Wire.DiagramEdit { Kind = "Layout", Target = "V::pump", Label = "pump", Cell = "c1" },
            new Wire.DiagramEdit { Kind = "Rename", Target = "V::tank", NewName = "vessel", Cell = "c2" },
        },
        Unmatched = { "V::valve" },
        Unknown = { "c9" },
        Deleted = { "V::drain" },
        Notices = { "V::pump is not renamed to \"tank\"" },
        Documents = { new Wire.EditedDocument { Name = "v.sysml", Content = "package V;\n" } },
        Content = "package V;\n",
        ModelHash = "made",
    };

    // Answers malformed in one way each, whether the import that reads them is a dry run, and what the refusal names.
    private static Dictionary<string, (Wire.ImportDiagramResponse Answer, bool DryRun, string Says)> Malformed => new(StringComparer.Ordinal)
    {
        ["refusal beside a model"] = (new() { Error = "no", ModelHash = "x" }, false, "a refused import beside the notation or the model it made"),
        ["refusal beside notation"] = (new() { Error = "no", Content = "x" }, false, "a refused import beside the notation or the model it made"),
        ["refusal beside documents"] = (new() { Error = "no", Documents = { new Wire.EditedDocument { Name = "a" } } }, false, "a refused import beside the notation or the model it made"),
        ["no view"] = (new() { ModelHash = "x" }, false, "does not name the view it imported"),
        ["no model"] = (new() { View = "V::loop" }, false, "neither the imported model's hash nor a refusal"),
        ["a dry run's model"] = (new() { View = "V::loop", ModelHash = "x" }, true, "a model for a dry run"),
        ["an edit of no kind"] = (new() { View = "V::loop", ModelHash = "x", Edits = { new Wire.DiagramEdit { Target = "V::pump" } } }, false, "edits[0] without its kind"),
        ["an unnamed document"] = (new() { View = "V::loop", ModelHash = "x", Documents = { new Wire.EditedDocument { Content = "x" } } }, false, "documents[0]"),
    };

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AnImportSendsEveryOptionAndReadsEveryField(ClientWire wire)
    {
        using var handler = Serving(wire).On("ImportDiagram", Wire.ImportDiagramRequest.Parser, _ => Imported);
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);

        var result = await model.ImportDiagramAsync(Drawio, new DiagramImportOptions { View = "V::loop", Inline = true, AcceptDocuments = false, Structure = true }, Token);
        await model.ImportDiagramAsync(Drawio, cancellationToken: Token);

        var sent = handler.RequestsFor("ImportDiagram").Select(request => request.Message(Wire.ImportDiagramRequest.Parser)).ToList();
        Assert.Equal(new Wire.ImportDiagramRequest { ModelHash = Hash, Content = Drawio, View = "V::loop", Inline = true, Structure = true }, sent[0]);
        Assert.Equal(new Wire.ImportDiagramRequest { ModelHash = Hash, Content = Drawio, AcceptDocuments = true }, sent[1]);
        Assert.Equal("V::loop", result.View);
        Assert.Equal(
            [new DiagramEdit("Layout", "V::pump", null, "pump", "c1"), new DiagramEdit("Rename", "V::tank", "vessel", null, "c2")],
            result.Edits);
        Assert.Equal(["V::valve"], result.Unmatched);
        Assert.Equal(["c9"], result.Unknown);
        Assert.Equal(["V::drain"], result.Deleted);
        Assert.Equal(["V::pump is not renamed to \"tank\""], result.Notices);
        Assert.Equal("package V;\n", result.Content);
        Assert.Equal([("v.sysml", "package V;\n")], result.Documents.Select(document => (document.Name, document.Content)));
        Assert.False(result.IsDryRun);
        Assert.Equal("made", result.Model!.Hash);
        Assert.NotSame(model, result.Model);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ADryRunMakesNoModelAndAnImportOfNothingAnswersTheModelImportedInto(ClientWire wire)
    {
        using var handler = Serving(wire).On(
            "ImportDiagram",
            Wire.ImportDiagramRequest.Parser,
            request => request.DryRun
                ? new Wire.ImportDiagramResponse { View = "V::loop", Edits = { Imported.Edits }, Content = "package V;\n" }
                : new Wire.ImportDiagramResponse { View = "V::loop", ModelHash = Hash });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);

        var dry = await model.ImportDiagramAsync(Drawio, new DiagramImportOptions { DryRun = true }, Token);
        var nothing = await model.ImportDiagramAsync(Drawio, cancellationToken: Token);

        Assert.True(dry.IsDryRun);
        Assert.Null(dry.Model);
        Assert.Equal(2, dry.Edits.Count);
        Assert.Equal("package V;\n", dry.Content);
        Assert.True(handler.RequestsFor("ImportDiagram")[0].Message(Wire.ImportDiagramRequest.Parser).DryRun);
        Assert.Same(model, nothing.Model);
        Assert.Null(nothing.Content);
        Assert.Empty(nothing.Edits);
        Assert.Empty(nothing.Documents);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ARefusedImportIsAModelExceptionKeepingItsDiagnostics(ClientWire wire)
    {
        var refusal = new Wire.ImportDiagramResponse { Error = "the imported edits make the model invalid", Diagnostics = { CompleteWire.Diagnostic } };
        using var handler = Serving(wire).On("ImportDiagram", Wire.ImportDiagramRequest.Parser, _ => refusal);
        await using var connection = await FakeConnection.OpenAsync(handler);

        var refused = await Assert.ThrowsAsync<ModelException>(() => connection.ModelByHash(Hash).ImportDiagramAsync(Drawio, cancellationToken: Token));

        Assert.Equal(typeof(ModelException), refused.GetType());
        Assert.Equal(refusal.Error, refused.Message);
        Assert.Equal(Model.ImportDiagramMethod, refused.Method);
        Assert.Equal([CompleteWire.Diagnostic.Code], refused.Diagnostics.Select(diagnostic => diagnostic.Code));
    }

    [Theory]
    [MemberData(nameof(MalformedImports))]
    public async Task AMalformedAnswerIsRefusedRatherThanRead(string name)
    {
        var (answer, dryRun, says) = Malformed[name];
        using var handler = Serving(ClientWire.Grpc).On("ImportDiagram", Wire.ImportDiagramRequest.Parser, _ => answer);
        await using var connection = await FakeConnection.OpenAsync(handler);

        var error = await Assert.ThrowsAsync<TransportException>(
            () => connection.ModelByHash(Hash).ImportDiagramAsync(Drawio, new DiagramImportOptions { DryRun = dryRun }, Token));

        Assert.Equal(StatusCode.Internal, error.StatusCode);
        Assert.Contains(says, error.Message, StringComparison.Ordinal);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task StatusesAreMappedAsTheServiceMeansThemAndAnEmptyFileIsSent(ClientWire wire)
    {
        using var handler = Serving(wire);
        var previous = handler.Respond;
        handler.Respond = (sent, token) => sent.Method != "ImportDiagram" ? previous(sent, token) : Task.FromResult(sent.Message(Wire.ImportDiagramRequest.Parser) switch
        {
            { ModelHash: "gone" } => handler.Refuse(StatusCode.NotFound, "model gone is no longer cached: parse it again before importing into it"),
            { Content: "" } => handler.Refuse(StatusCode.InvalidArgument, "content is required: the text of a draw.io file"),
            _ => handler.Refuse(StatusCode.FailedPrecondition, "the model has 2 documents, and the client accepts one alone"),
        });
        await using var connection = await FakeConnection.OpenAsync(handler);

        var gone = await Assert.ThrowsAsync<ModelNotFoundException>(() => connection.ModelByHash("gone").ImportDiagramAsync(Drawio, cancellationToken: Token));
        var empty = await Assert.ThrowsAsync<ServiceException>(() => connection.ModelByHash(Hash).ImportDiagramAsync(string.Empty, cancellationToken: Token));
        var several = await Assert.ThrowsAsync<ServiceException>(() => connection.ModelByHash(Hash).ImportDiagramAsync(Drawio, new DiagramImportOptions { AcceptDocuments = false }, Token));

        Assert.Contains("no longer cached", gone.ServiceMessage, StringComparison.Ordinal);
        Assert.Equal((typeof(ServiceException), StatusCode.InvalidArgument), (empty.GetType(), empty.StatusCode));
        Assert.Equal((typeof(ServiceException), StatusCode.FailedPrecondition), (several.GetType(), several.StatusCode));
    }

    [Fact]
    public async Task TheGateAndTheOptionShapesAreJudgedBeforeAnythingIsSent()
    {
        using var handler = new FakeServiceHandler(ClientWire.Grpc) { Capabilities = [.. FakeModels.ModelCapabilities.Where(capability => capability != Capabilities.ImportDiagram)] }
            .Parsing(Hash, FakeModels.Symbol("V", "V", "package"));
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);

        await Assert.ThrowsAsync<ArgumentNullException>(() => model.ImportDiagramAsync(null!, cancellationToken: Token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.ImportDiagramAsync(Drawio, new DiagramImportOptions { View = string.Empty }, Token));
        var withheld = await Assert.ThrowsAsync<CapabilityException>(() => model.ImportDiagramAsync(Drawio, cancellationToken: Token));

        Assert.Equal(Capabilities.ImportDiagram, withheld.Capability);
        Assert.Empty(handler.RequestsFor("ImportDiagram"));
    }

    [Fact]
    public async Task StructureIsRefusedBeforeAskingAServiceThatWouldImportTheLayoutAlone()
    {
        using var handler = new FakeServiceHandler(ClientWire.Grpc) { Capabilities = [.. FakeModels.ModelCapabilities.Where(capability => capability != Capabilities.ImportDiagramStructure)] }
            .Parsing(Hash, FakeModels.Symbol("V", "V", "package"))
            .On("ImportDiagram", Wire.ImportDiagramRequest.Parser, _ => new Wire.ImportDiagramResponse { View = "V::loop", ModelHash = Hash });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);

        var withheld = await Assert.ThrowsAsync<CapabilityException>(() => model.ImportDiagramAsync(Drawio, new DiagramImportOptions { Structure = true }, Token));
        Assert.Equal(Capabilities.ImportDiagramStructure, withheld.Capability);
        Assert.Empty(handler.RequestsFor("ImportDiagram"));

        await model.ImportDiagramAsync(Drawio, cancellationToken: Token);
        Assert.False(Assert.Single(handler.RequestsFor("ImportDiagram")).Message(Wire.ImportDiagramRequest.Parser).Structure);
    }

    [Fact]
    public void AnEditAndTheOptionsRefuseEmptyTextWhereNullAnswersNone()
    {
        Assert.Throws<ArgumentException>(() => new DiagramEdit(string.Empty, "V::pump", null, null, "c"));
        Assert.Throws<ArgumentNullException>(() => new DiagramEdit("Layout", null!, null, null, "c"));
        Assert.Equal(string.Empty, new DiagramEdit("Canvas", string.Empty, null, null, "c").Target);
        Assert.Throws<ArgumentException>(() => new DiagramEdit("Rename", "V::pump", string.Empty, null, "c"));
        Assert.Throws<ArgumentException>(() => new DiagramEdit("Layout", "V::pump", null, string.Empty, "c"));
        Assert.Throws<ArgumentNullException>(() => new DiagramEdit("Layout", "V::pump", null, null, null!));
        Assert.True(DiagramImportOptions.Default is { View: null, Inline: false, DryRun: false, AcceptDocuments: true });
    }

    private static FakeServiceHandler Serving(ClientWire wire) =>
        new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }.Parsing(Hash, FakeModels.Symbol("V", "V", "package"));
}
