using System;
using System.Linq;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// InvokeElementOperation through the typed API: the element, the operation and each argument sent as given, every
/// fact of the result read, an element the form does not know told apart from a model with no form, and what no
/// service would accept refused before sending.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelElementOperationsTests
{
    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AnOperationIsSentWithItsArgumentsAndItsResultReadWhole(ClientWire wire)
    {
        var token = TestContext.Current.CancellationToken;
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities, Capabilities.SymbolLookupKind] }
            .On("InvokeElementOperation", Wire.InvokeElementOperationRequest.Parser, _ => CompleteWire.OperationResult);
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("h");

        var result = await model.InvokeOperationAsync(
            "Demo::Pair",
            "allSupertypes",
            [
                OperationArgument.Elements("excludedTypes", "Demo::Unit", "e-7"),
                OperationArgument.Boolean("excludeImplied", true),
                OperationArgument.Text("visibility", "public"),
                OperationArgument.Whole("upper", -1),
                OperationArgument.Real("ratio", 2.5),
            ],
            Lookup.QualifiedName,
            token);
        await model.InvokeOperationAsync("e-pair", "allSupertypes", cancellationToken: token);

        Assert.Equal(
            [
                new Wire.InvokeElementOperationRequest
                {
                    ModelHash = "h",
                    ElementId = "Demo::Pair",
                    Lookup = Wire.LookupKind.QualifiedName,
                    Operation = "allSupertypes",
                    Arguments =
                    {
                        new Wire.ElementOperationArgument { Name = "excludedTypes", Values = { new Wire.ElementPropertyValue { Element = new Wire.ElementRef { Id = "Demo::Unit" } }, new Wire.ElementPropertyValue { Element = new Wire.ElementRef { Id = "e-7" } } } },
                        new Wire.ElementOperationArgument { Name = "excludeImplied", Values = { new Wire.ElementPropertyValue { BoolValue = true } } },
                        new Wire.ElementOperationArgument { Name = "visibility", Values = { new Wire.ElementPropertyValue { StringValue = "public" } } },
                        new Wire.ElementOperationArgument { Name = "upper", Values = { new Wire.ElementPropertyValue { IntValue = -1 } } },
                        new Wire.ElementOperationArgument { Name = "ratio", Values = { new Wire.ElementPropertyValue { RealValue = 2.5 } } },
                    },
                },
                new Wire.InvokeElementOperationRequest { ModelHash = "h", ElementId = "e-pair", Operation = "allSupertypes" },
            ],
            handler.RequestsFor("InvokeElementOperation").Select(request => request.Message(Wire.InvokeElementOperationRequest.Parser)));
        Assert.Equal(
            new OperationResult(
                new ElementRef("e-pair", "Demo::Pair", "PartDefinition"),
                "allSupertypes",
                "Type",
                true,
                [new ElementPropertyValue.ElementValue(new ElementRef("e-unit", "Demo::Unit", "PartDefinition")), new ElementPropertyValue.BooleanValue(true)],
                "why",
                [new ExcludedDocument("broken.sysml", "broken.sysml:1:1: syntax error")]),
            result);
        Assert.Equal(["Demo::Unit"], result.Elements.Select(element => element.ToString()));
        Assert.Equal(new ElementPropertyValue.ElementValue(new ElementRef("e-unit", "Demo::Unit", "PartDefinition")), result.Value);
        Assert.False(result.IsSupported);
        Assert.Equal("allSupertypes: why", result.ToString());
        Assert.Equal("supertype = [Demo::Unit]", OperationArgument.Elements("supertype", "Demo::Unit").ToString());
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AnElementTheFormDoesNotKnowIsNotFoundAndAModelWithoutAFormFails(ClientWire wire)
    {
        var token = TestContext.Current.CancellationToken;
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("InvokeElementOperation", Wire.InvokeElementOperationRequest.Parser, request => request.ElementId switch
            {
                "Demo::Nope" => new Wire.InvokeElementOperationResponse { Error = "element not found: Demo::Nope" },
                "Demo::Broken" => new Wire.InvokeElementOperationResponse { Error = "a.sysml: the document has syntax errors" },
                "Demo::Answered" => new Wire.InvokeElementOperationResponse { Element = new Wire.ElementRef { Id = "x" }, Result = new Wire.ElementOperationResult { Name = "supertypes" } },
                _ => new Wire.InvokeElementOperationResponse(),
            });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("h");

        var missing = await Assert.ThrowsAsync<SymbolNotFoundException>(() => model.InvokeOperationAsync("Demo::Nope", "supertypes", cancellationToken: token));
        var broken = await Assert.ThrowsAsync<ModelException>(() => model.InvokeOperationAsync("Demo::Broken", "supertypes", cancellationToken: token));
        var malformed = await Assert.ThrowsAsync<TransportException>(() => model.InvokeOperationAsync("Demo::Empty", "supertypes", cancellationToken: token));
        var answered = await model.InvokeOperationAsync("Demo::Answered", "supertypes", cancellationToken: token);

        Assert.Equal(("Demo::Nope", "element not found: Demo::Nope", Model.InvokeElementOperationMethod), (missing.Name, missing.Message, missing.Method));
        Assert.IsNotType<SymbolNotFoundException>(broken);
        Assert.Equal("a.sysml: the document has syntax errors", broken.Message);
        Assert.Equal(StatusCode.Internal, malformed.StatusCode);
        Assert.True(answered.IsSupported);
        Assert.Null(answered.Value);
        Assert.Equal("supertypes = []", answered.ToString());
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task WhatNoServiceWouldAcceptIsRefusedBeforeSending(ClientWire wire)
    {
        var token = TestContext.Current.CancellationToken;
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities };
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("h");

        await Assert.ThrowsAsync<ArgumentException>(() => model.InvokeOperationAsync(" ", "supertypes", cancellationToken: token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.InvokeOperationAsync("Demo::Pair", " ", cancellationToken: token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.InvokeOperationAsync("Demo::Pair", "supertypes", lookup: (Lookup)3, cancellationToken: token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.InvokeOperationAsync("Demo::Pair", "supertypes", [null!], cancellationToken: token));
        Assert.Throws<ArgumentException>(() => OperationArgument.Elements(" ", "Demo::Unit"));
        Assert.Throws<ArgumentException>(() => OperationArgument.Elements("supertype", " "));
        Assert.Throws<ArgumentNullException>(() => OperationArgument.Text("visibility", null!));
        Assert.Empty(handler.RequestsFor("InvokeElementOperation"));

        using var older = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities.Where(capability => capability != Capabilities.ElementOperations).ToArray() };
        await using var olderConnection = await FakeConnection.OpenAsync(older);
        var refused = await Assert.ThrowsAsync<CapabilityException>(() => olderConnection.ModelByHash("h").InvokeOperationAsync("Demo::Pair", "supertypes", cancellationToken: token));
        Assert.Equal(Capabilities.ElementOperations, refused.Capability);
        Assert.Empty(older.RequestsFor("InvokeElementOperation"));
    }
}
