using System;
using System.Collections.Generic;
using System.Linq;
using System.Threading.Tasks;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// GetSymbol through the typed API, and name lookup over it and Query: every field of a symbol read,
/// a symbol the model lacks told apart from a model the service lacks, the outermost of several
/// homonyms chosen, a model without Query walked, and typos answered with the closest declared names.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelSymbolTests
{
    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task SymbolAsyncReadsEveryFieldOfTheSymbol(ClientWire wire)
    {
        var info = FakeModels.Symbol("Demo::Vehicle", "Vehicle", "partDef", "Demo::Vehicle::mass", "Demo::Vehicle::engine");
        info.Metadata["type"] = "Base";
        info.Metadata["specializes"] = "Base";
        info.Attributes.Add(new Wire.AttributeInfo { Name = "mass", Type = "Real", Value = new Wire.Value { RealValue = 1500.0 }, Unit = "kg" });
        info.Attributes.Add(new Wire.AttributeInfo { Name = "label" });
        info.TypeInfo = new Wire.TypeInfo
        {
            Declared = "Base",
            ResolvedId = "Demo::Base",
            ResolvedKind = "partDef",
            Primitive = "Real",
            PrimitiveSource = "value",
            Quantity = true,
            Unit = "kg",
            Types_ = { new Wire.TypeRef { Id = "Demo::Base", Kind = "partDef" }, new Wire.TypeRef { Id = "Demo::Heavy" } },
        };
        info.Multiplicity = new Wire.MultiplicityInfo { Lower = "0", Upper = "*" };
        info.Specializations.Add(new Wire.Specialization { Kind = "specializes", Declared = "Base", TargetId = "Demo::Base", TargetKind = "partDef" });
        info.Specializations.Add(new Wire.Specialization { Kind = "subsets", Declared = "nowhere" });
        info.WithheldLibraryAttributes = 4;
        info.Members.Add(new Wire.MemberInfo { Id = "Demo::Vehicle::mass", Name = "mass", Kind = "attributeUsage" });
        info.Members.Add(new Wire.MemberInfo { Id = "Demo::Base::wheel", Name = "wheel", Kind = "partUsage", Inherited = true, InheritedFrom = "Demo::Base" });
        info.Members.Add(new Wire.MemberInfo { Id = "Demo::Vehicle::@2", Kind = "bindingUsage" });
        info.WithheldLibraryMembers = 9;
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .Parsing("h", FakeModels.Symbol("r", string.Empty, "RootNamespace"))
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, _ => new Wire.SymbolResponse { Symbol = info });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var symbol = await model.SymbolAsync("Demo::Vehicle", cancellationToken: TestContext.Current.CancellationToken);

        Assert.Equal(new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::Vehicle" }, Assert.Single(handler.RequestsFor("GetSymbol")).Message(Wire.GetSymbolRequest.Parser));
        Assert.Equal(
            new Symbol(
                "Demo::Vehicle",
                "Vehicle",
                "partDef",
                new Dictionary<string, string> { ["specializes"] = "Base", ["type"] = "Base" },
                ["Demo::Vehicle::mass", "Demo::Vehicle::engine"],
                [new AttributeInfo("mass", "Real", new Value.RealValue(1500.0), "kg"), new AttributeInfo("label", string.Empty, null, string.Empty)],
                new TypeFacts("Base", "Demo::Base", "partDef", "Real", "value", true, "kg", [new TypeRef("Demo::Base", "partDef"), new TypeRef("Demo::Heavy", string.Empty)]),
                new Multiplicity("0", "*"),
                [new Specialization("specializes", "Base", "Demo::Base", "partDef"), new Specialization("subsets", "nowhere", string.Empty, string.Empty)],
                4,
                [
                    new SymbolMember("Demo::Vehicle::mass", "mass", "attributeUsage", false, string.Empty, false),
                    new SymbolMember("Demo::Base::wheel", "wheel", "partUsage", true, "Demo::Base", false),
                    new SymbolMember("Demo::Vehicle::@2", string.Empty, "bindingUsage", false, string.Empty, false),
                ],
                9),
            symbol);
        Assert.Equal(["Demo::Vehicle::mass", "Demo::Vehicle::@2"], symbol.OwnMembers.Select(member => member.Id));
        Assert.Equal([new SymbolMember("Demo::Base::wheel", "wheel", "partUsage", true, "Demo::Base", false)], symbol.InheritedMembers);
        Assert.Equal("Demo::Base::wheel (partUsage)", symbol.InheritedMembers[0].ToString());
        Assert.Equal("Demo::Heavy", symbol.TypeFacts!.Types[1].ToString());
        Assert.NotEqual(symbol, new Symbol(symbol.Id, symbol.Name, symbol.Kind, symbol.Metadata, symbol.ChildIds, symbol.Attributes, symbol.TypeFacts, symbol.Multiplicity, symbol.Specializations, 4));
        Assert.Equal("Demo::Vehicle (partDef)", symbol.ToString());
        Assert.Equal("[0..*]", symbol.Multiplicity!.ToString());
        Assert.Equal("[?..1]", new Multiplicity(string.Empty, "1").ToString());
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ASymbolTheModelLacksIsNotFoundInBandAndAnAnswerOfNeitherIsMalformed(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .Parsing("h", FakeModels.Symbol("r", string.Empty, "RootNamespace"))
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, request => request.SymbolId == "Demo::Nope"
                ? new Wire.SymbolResponse { Error = "symbol not found: Demo::Nope" }
                : new Wire.SymbolResponse());
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var missing = await Assert.ThrowsAsync<SymbolNotFoundException>(() => model.SymbolAsync("Demo::Nope", cancellationToken: TestContext.Current.CancellationToken));
        var found = await model.FindSymbolAsync("Demo::Nope", cancellationToken: TestContext.Current.CancellationToken);
        var malformed = await Assert.ThrowsAsync<TransportException>(() => model.FindSymbolAsync("Demo::Empty", cancellationToken: TestContext.Current.CancellationToken));

        Assert.Equal("Demo::Nope", missing.Name);
        Assert.True(missing.Suggestions.IsEmpty);
        Assert.Equal(Model.GetSymbolMethod, missing.Method);
        Assert.Equal("symbol not found: Demo::Nope", missing.Message);
        Assert.Null(found);
        Assert.Equal(StatusCode.Internal, malformed.StatusCode);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ALookupIsStatedOnlyToAServiceThatReadsItAndInTheLegacyFormToOneThatDoesNot(ClientWire wire)
    {
        var token = TestContext.Current.CancellationToken;
        SymbolOptions[] asked =
        [
            new() { Lookup = Lookup.QualifiedName },
            new() { Lookup = Lookup.ElementId },
            new() { ResolveName = true },
            SymbolOptions.Default,
        ];
        async Task<List<Wire.GetSymbolRequest>> SentAsync(params string[] capabilities)
        {
            using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities, .. capabilities] }
                .On("GetSymbol", Wire.GetSymbolRequest.Parser, _ => new Wire.SymbolResponse { Symbol = FakeModels.Symbol("Demo::m", "m", "partUsage") });
            await using var connection = await FakeConnection.OpenAsync(handler);
            foreach (var options in asked)
            {
                await connection.ModelByHash("h").SymbolAsync("Demo::m", options, token);
            }

            return handler.RequestsFor("GetSymbol").Select(request => request.Message(Wire.GetSymbolRequest.Parser)).ToList();
        }

        static Wire.GetSymbolRequest Sent(bool resolveName, Wire.LookupKind lookup = Wire.LookupKind.Unspecified) =>
            new() { ModelHash = "h", SymbolId = "Demo::m", ResolveName = resolveName, Lookup = lookup };

        Assert.Equal(
            [Sent(true, Wire.LookupKind.QualifiedName), Sent(false, Wire.LookupKind.ElementId), Sent(true), Sent(false)],
            await SentAsync(Capabilities.SymbolLookupKind, Capabilities.SymbolNameResolution));
        Assert.Equal([Sent(true), Sent(false), Sent(true), Sent(false)], await SentAsync(Capabilities.SymbolNameResolution));
        Assert.Equal([Sent(false), Sent(false), Sent(false), Sent(false)], await SentAsync());

        using var refusing = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities };
        await using var refusingConnection = await FakeConnection.OpenAsync(refusing);
        await Assert.ThrowsAsync<ArgumentException>(() => refusingConnection.ModelByHash("h").SymbolAsync("Demo::m", new SymbolOptions { Lookup = (Lookup)3 }, token));
        Assert.Empty(refusing.RequestsFor("GetSymbol"));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ASymbolsOwnIdIsLookedUpAsAnElementIdNeverShadowedByADeclaredName(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities, Capabilities.SymbolLookupKind, Capabilities.SymbolNameResolution] }
            .Parsing("h", FakeModels.Symbol("r", string.Empty, "RootNamespace"))
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, _ => new Wire.SymbolResponse { Symbol = FakeModels.Symbol("Demo::Col__V__c_pend0", "Col__V__c_pend0", "partDef") });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var found = await model.FindAsync("Demo::Col__V__c_pend0", TestContext.Current.CancellationToken);

        Assert.Equal("Demo::Col__V__c_pend0", found?.Id);
        Assert.Equal(
            new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::Col__V__c_pend0", Lookup = Wire.LookupKind.ElementId },
            handler.RequestsFor("GetSymbol")[0].Message(Wire.GetSymbolRequest.Parser));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AnnotatingMetadataAndTheQualifiedNamesBesideTheLookupIdsAreRead(ClientWire wire)
    {
        var info = FakeModels.Symbol("Demo::pump", "pump", "partUsage");
        info.AnnotatingMetadataIds.Add(["Demo::pump::@0", "Demo::pump_fm"]);
        info.TypeInfo = new Wire.TypeInfo { Declared = "Pump", ResolvedId = "Demo::Pump", ResolvedQualifiedName = "Demo::Pump", ResolvedKind = "partDef" };
        info.Specializations.Add(new Wire.Specialization { Kind = "references", Declared = "x.p", TargetId = "Demo::X::@1", TargetQualifiedName = "Demo::X::p", TargetKind = "partUsage" });
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, _ => new Wire.SymbolResponse { Symbol = info });
        await using var connection = await FakeConnection.OpenAsync(handler);

        var symbol = await connection.ModelByHash("h").SymbolAsync("Demo::pump", cancellationToken: TestContext.Current.CancellationToken);

        Assert.Equal(["Demo::pump::@0", "Demo::pump_fm"], symbol.AnnotatingMetadataIds);
        Assert.Equal(("Demo::Pump", "Demo::Pump"), (symbol.TypeFacts!.ResolvedId, symbol.TypeFacts.ResolvedQualifiedName));
        Assert.Equal(("Demo::X::@1", "Demo::X::p"), (symbol.Specializations[0].TargetId, symbol.Specializations[0].TargetQualifiedName));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task LibraryMembersAreAskedForOnlyOfAServiceThatListsMembers(ClientWire wire)
    {
        var info = FakeModels.Symbol("Demo::m", "m", "partUsage");
        info.Members.Add(new Wire.MemberInfo { Id = "Parts::Part::ownedPorts", Name = "ownedPorts", Kind = "portUsage", Inherited = true, InheritedFrom = "Parts::Part", Library = true });
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .Parsing("h", FakeModels.Symbol("r", string.Empty, "RootNamespace"))
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, _ => new Wire.SymbolResponse { Symbol = info });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();
        using var older = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities.Where(name => name != Capabilities.SymbolMembers)] };
        await using var olderConnection = await FakeConnection.OpenAsync(older);

        var listed = await model.SymbolAsync("Demo::m", new SymbolOptions { IncludeLibraryMembers = true }, TestContext.Current.CancellationToken);
        var found = await model.FindSymbolAsync("Demo::m", new SymbolOptions { IncludeLibraryMembers = true }, TestContext.Current.CancellationToken);
        var refused = await Assert.ThrowsAsync<CapabilityException>(() => olderConnection.ModelByHash("h").SymbolAsync("Demo::m", new SymbolOptions { IncludeLibraryMembers = true }, TestContext.Current.CancellationToken));
        var refusedFind = await Assert.ThrowsAsync<CapabilityException>(() => olderConnection.ModelByHash("h").FindSymbolAsync("Demo::m", new SymbolOptions { IncludeLibraryMembers = true }, TestContext.Current.CancellationToken));

        Assert.Equal(
            [
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::m", IncludeLibraryMembers = true },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::m", IncludeLibraryMembers = true },
            ],
            handler.RequestsFor("GetSymbol").Select(request => request.Message(Wire.GetSymbolRequest.Parser)));
        Assert.True(Assert.Single(listed.Members).IsLibrary);
        Assert.Equal(listed, found);
        Assert.False(SymbolOptions.Default.IncludeLibraryMembers);
        Assert.All([refused, refusedFind], error => Assert.Equal(Capabilities.SymbolMembers, error.Capability));
        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AMemberDirectionIsAskedForOnlyOfAServiceThatReportsIt(ClientWire wire)
    {
        var port = FakeModels.Symbol("P::Device::pIn", "pIn", "portUsage", "P::Device::pIn::own");
        port.Members.Add(new Wire.MemberInfo { Id = "P::Device::pIn::own", Name = "own", Kind = "attributeUsage" });
        port.Members.Add(new Wire.MemberInfo { Id = "P::CmdPort::cmd", Name = "cmd", Kind = "attributeUsage", Inherited = true, InheritedFrom = "P::CmdPort" });
        Wire.SymbolResponse Answer(Wire.GetSymbolRequest request) => new()
        {
            Symbol = request.SymbolId == port.Id ? port : FakeModels.Symbol(request.SymbolId, "cmd", "attributeUsage"),
        };
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities, Capabilities.SymbolLookupKind, Capabilities.SymbolMemberDirection] }
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, Answer);
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("h");
        using var older = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, Answer);
        await using var olderConnection = await FakeConnection.OpenAsync(older);
        var olderModel = olderConnection.ModelByHash("h");
        using var unlisted = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities.Where(name => name != Capabilities.SymbolMembers), Capabilities.SymbolLookupKind, Capabilities.SymbolMemberDirection] }
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, Answer);
        await using var unlistedConnection = await FakeConnection.OpenAsync(unlisted);
        var relative = new SymbolOptions { MemberOf = "P::Device::pOut" };
        var token = TestContext.Current.CancellationToken;

        var members = await model.MembersAsync(await model.SymbolAsync(port.Id, cancellationToken: token), token);
        await model.SymbolAsync("P::CmdPort::cmd", relative, token);
        await model.FindSymbolAsync("P::CmdPort::cmd", relative, token);
        var refused = await Assert.ThrowsAsync<CapabilityException>(() => olderModel.SymbolAsync("P::CmdPort::cmd", relative, token));
        var refusedFind = await Assert.ThrowsAsync<CapabilityException>(() => olderModel.FindSymbolAsync("P::CmdPort::cmd", relative, token));
        var declared = await olderModel.MembersAsync(await olderModel.SymbolAsync(port.Id, cancellationToken: token), token);
        var unlistedModel = unlistedConnection.ModelByHash("h");
        var owned = await unlistedModel.MembersAsync(await unlistedModel.SymbolAsync(port.Id, cancellationToken: token), token);

        Assert.Equal(
            [
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = port.Id },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "P::Device::pIn::own", Lookup = Wire.LookupKind.ElementId, MemberOf = port.Id },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "P::CmdPort::cmd", Lookup = Wire.LookupKind.ElementId, MemberOf = port.Id },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "P::CmdPort::cmd", MemberOf = "P::Device::pOut" },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "P::CmdPort::cmd", MemberOf = "P::Device::pOut" },
            ],
            handler.RequestsFor("GetSymbol").Select(request => request.Message(Wire.GetSymbolRequest.Parser)));
        Assert.Equal(["P::Device::pIn::own", "P::CmdPort::cmd"], members.Select(member => member.Id));
        Assert.All([refused, refusedFind], error => Assert.Equal(Capabilities.SymbolMemberDirection, error.Capability));
        // A listing still works without the capability, stating the declared direction: nothing names the symbol.
        Assert.Equal(2, declared.Count);
        Assert.All(older.RequestsFor("GetSymbol"), request => Assert.Empty(request.Message(Wire.GetSymbolRequest.Parser).MemberOf));
        Assert.Equal(3, older.RequestsFor("GetSymbol").Count);
        // A service that lists no members is walked through the owned ones.
        Assert.Equal("P::Device::pIn::own", Assert.Single(owned).Id);
        Assert.Equal(
            [
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = port.Id },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "P::Device::pIn::own", Lookup = Wire.LookupKind.ElementId, MemberOf = port.Id },
            ],
            unlisted.RequestsFor("GetSymbol").Select(request => request.Message(Wire.GetSymbolRequest.Parser)));
        Assert.Empty(SymbolOptions.Default.MemberOf);
        await Assert.ThrowsAsync<ArgumentNullException>(() => model.MembersAsync(null!, token));
        await Assert.ThrowsAsync<ArgumentNullException>(() => model.SymbolAsync("P::CmdPort::cmd", new SymbolOptions { MemberOf = null! }, token));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task WrittenFactsAreReadAndPropertiesAreDerivedOnlyWhenNamed(ClientWire wire)
    {
        var info = FakeModels.Symbol("Demo::m", "m", "partUsage");
        info.ShortName = "M";
        info.OwnerId = "Demo";
        info.Metaclass = "PartUsage";
        info.IsComposite = true;
        info.IsEnd = false;
        info.Value = new Wire.FeatureValueInfo { IsDefault = true, ExpressionId = "Demo::m::@0" };
        info.Documentation.Add(new Wire.AnnotationInfo { Id = "Demo::m::@1", Body = "A part.", Locale = "en_US" });
        info.TextualRepresentations.Add(new Wire.AnnotationInfo { Id = "Demo::m::@2", Body = "m", Language = "ocl" });
        var derived = info.Clone();
        derived.Properties.Add(new Wire.ElementProperty { Name = "owner", DefiningClass = "Element", Derived = true, Values = { new Wire.ElementPropertyValue { Element = new Wire.ElementRef { Id = "Demo", QualifiedName = "Demo", Metaclass = "Package" } } } });
        derived.AllSupertypes.Add(new Wire.TypeRef { Id = "Parts::Part", Kind = "partDef" });
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities, Capabilities.SymbolWrittenFacts, Capabilities.SymbolDerivedReads, Capabilities.ElementPropertiesImplied] }
            .Parsing("h", FakeModels.Symbol("r", string.Empty, "RootNamespace"))
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, request => request.Properties.Count == 0
                ? new Wire.SymbolResponse { Symbol = info }
                : new Wire.SymbolResponse { Symbol = derived, ExcludedDocuments = { new Wire.ExcludedDocument { Document = "bad.sysml", Error = "does not parse" } } });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();
        using var older = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities };
        await using var olderConnection = await FakeConnection.OpenAsync(older);
        var asking = new SymbolOptions { Properties = ["owner"], IncludeImplied = true, AllSupertypes = true };

        var plain = await model.SymbolAsync("Demo::m", cancellationToken: TestContext.Current.CancellationToken);
        var asked = await model.SymbolAsync("Demo::m", asking, TestContext.Current.CancellationToken);
        var refusals = new List<CapabilityException>();
        foreach (var options in new[] { new SymbolOptions { Properties = ["owner"] }, new SymbolOptions { IncludeImplied = true }, new SymbolOptions { AllSupertypes = true } })
        {
            refusals.Add(await Assert.ThrowsAsync<CapabilityException>(() => olderConnection.ModelByHash("h").SymbolAsync("Demo::m", options, TestContext.Current.CancellationToken)));
        }

        Assert.Equal(
            [
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::m" },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::m", Properties = { "owner" }, IncludeImplied = true, AllSupertypes = true },
            ],
            handler.RequestsFor("GetSymbol").Select(request => request.Message(Wire.GetSymbolRequest.Parser)));
        var facts = plain.WrittenFacts;
        Assert.Equal(("M", "Demo", "PartUsage"), (facts.ShortName, facts.OwnerId, facts.Metaclass));
        Assert.Equal((null, true, null, false), (facts.IsIndividual, facts.IsComposite, facts.IsReference, facts.IsEnd));
        Assert.Equal(new DeclaredValue(true, false, "Demo::m::@0"), facts.Value);
        Assert.Equal(new Annotation("Demo::m::@1", "A part.", "en_US", string.Empty), Assert.Single(facts.Documentation));
        Assert.Equal("ocl", Assert.Single(facts.TextualRepresentations).Language);
        Assert.Empty(facts.Comments);
        Assert.Empty(plain.Properties);
        Assert.Empty(plain.AllSupertypes);
        Assert.Empty(plain.ExcludedDocuments);
        Assert.Equal(facts, asked.WrittenFacts);
        var owner = Assert.Single(asked.Properties);
        Assert.Equal(("owner", "Element", true), (owner.Name, owner.DefiningClass, owner.IsDerived));
        Assert.Equal(new ElementPropertyValue.ElementValue(new ElementRef("Demo", "Demo", "Package")), Assert.Single(owner.Values));
        Assert.Equal("Parts::Part", Assert.Single(asked.AllSupertypes).Id);
        Assert.Equal("bad.sysml", Assert.Single(asked.ExcludedDocuments).Document);
        Assert.Empty(SymbolOptions.Default.Properties);
        Assert.All(refusals, error => Assert.Equal(Capabilities.SymbolDerivedReads, error.Capability));
        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ImpliedPropertiesOnASymbolAreRefusedWithoutTheImpliedCapability(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities, Capabilities.SymbolDerivedReads] }
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, _ => new Wire.SymbolResponse { Symbol = FakeModels.Symbol("Demo::m", "m", "part") });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("h");

        var refusal = await Assert.ThrowsAsync<CapabilityException>(() => model.SymbolAsync("Demo::m", new SymbolOptions { Properties = ["owner"], IncludeImplied = true }, TestContext.Current.CancellationToken));
        await model.SymbolAsync("Demo::m", new SymbolOptions { Properties = ["owner"] }, TestContext.Current.CancellationToken);
        await model.SymbolAsync("Demo::m", new SymbolOptions { IncludeImplied = true, AllSupertypes = true }, TestContext.Current.CancellationToken);

        Assert.Equal(Capabilities.ElementPropertiesImplied, refusal.Capability);
        Assert.Equal(
            [
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::m", Properties = { "owner" } },
                new Wire.GetSymbolRequest { ModelHash = "h", SymbolId = "Demo::m", IncludeImplied = true, AllSupertypes = true },
            ],
            handler.RequestsFor("GetSymbol").Select(request => request.Message(Wire.GetSymbolRequest.Parser)));
    }

    public static TheoryData<ClientWire, string> UnheldModelCalls()
    {
        var data = new TheoryData<ClientWire, string>();
        foreach (var wire in new[] { ClientWire.Grpc, ClientWire.ConnectProto, ClientWire.ConnectJson })
        {
            foreach (var method in new[] { "GetSymbol", "GetDiagnostics", "Evaluate", "Instantiate", "Query", "GetElementProperties", "InstancePaths" })
            {
                data.Add(wire, method);
            }
        }

        return data;
    }

    [Theory]
    [MemberData(nameof(UnheldModelCalls))]
    public async Task AModelTheServiceDoesNotHoldIsModelNotFound(ClientWire wire, string method)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }.Refusing(method, StatusCode.NotFound, "model not found: gone");
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash("gone");
        Func<Task> call = method switch
        {
            "GetSymbol" => () => model.SymbolAsync("A", cancellationToken: TestContext.Current.CancellationToken),
            "GetDiagnostics" => () => model.GetDiagnosticsAsync(cancellationToken: TestContext.Current.CancellationToken),
            "Evaluate" => () => model.EvalAsync("1", cancellationToken: TestContext.Current.CancellationToken),
            "Instantiate" => () => model.InstantiateAsync("A", TestContext.Current.CancellationToken),
            "GetElementProperties" => () => model.ElementPropertiesAsync("A", cancellationToken: TestContext.Current.CancellationToken),
            "InstancePaths" => () => model.InstancePathsAsync(1, TestContext.Current.CancellationToken),
            _ => () => model.FindAsync("A", TestContext.Current.CancellationToken),
        };

        var error = await Assert.ThrowsAsync<ModelNotFoundException>(call);

        Assert.Equal(StatusCode.NotFound, error.StatusCode);
        Assert.Equal("model not found: gone", error.ServiceMessage);
        Assert.Equal($"sysml.SysMLService/{method}", error.Method);
    }

    [Fact]
    public async Task ModelByHashSendsNothingUntilItsFirstCall()
    {
        using var handler = new FakeServiceHandler() { Capabilities = FakeModels.ModelCapabilities };
        await using var connection = await FakeConnection.OpenAsync(handler);

        var model = connection.ModelByHash("kept");

        Assert.Equal("kept", model.Hash);
        Assert.True(model.Roots.IsEmpty);
        Assert.Null(model.Root);
        Assert.True(model.ParseDiagnostics.IsEmpty);
        Assert.True(model.Documents.IsEmpty);
        Assert.Same(model, model.RequireNoErrors());
        Assert.Throws<ArgumentException>(() => connection.ModelByHash(" "));
        Assert.Throws<ArgumentNullException>(() => connection.ModelByHash(null!));
        Assert.Equal(["GetServerInfo"], handler.Requests.Select(request => request.Method));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task FindAsyncAcceptsARootAnIdOrAShortNameAndPrefersTheOutermost(ClientWire wire)
    {
        var tree = new FakeModelTree().WithRoot("doc")
            .With("doc", "Outer", "Outer", "package")
            .With("Outer", "Outer::Inner", "Inner", "package")
            .With("Outer::Inner", "Outer::Inner::Wheel", "Wheel")
            .With("Outer", "Outer::Wheel", "Wheel")
            .WithAlias("Elsewhere::Wheel", "Outer::Wheel");
        using var handler = tree.Serve(new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }, "h");
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        Assert.Equal("doc", (await model.FindAsync("doc", TestContext.Current.CancellationToken))!.Id);
        Assert.Equal("Outer::Wheel", (await model.FindAsync("Wheel", TestContext.Current.CancellationToken))!.Id);
        Assert.Equal("Outer::Inner::Wheel", (await model.FindAsync("Outer::Inner::Wheel", TestContext.Current.CancellationToken))!.Id);
        Assert.Null(await model.FindAsync("Elsewhere::Wheel", TestContext.Current.CancellationToken));
        Assert.Null(await model.FindAsync("Nothing", TestContext.Current.CancellationToken));
        await Assert.ThrowsAsync<ArgumentException>(() => model.FindAsync(string.Empty, TestContext.Current.CancellationToken));

        // Two homonyms, so their owners not yet known were asked for together, by id, in ordinal order.
        var asked = handler.RequestsFor("Query").Select(sent => sent.Message(Wire.QueryRequest.Parser).Query).ToList();
        Assert.Contains(asked, query => query.Where.Primitive.Property == "name" && query.Where.Primitive.Value.SequenceEqual(["Wheel"]) && query.Select.SequenceEqual(["owner"]));
        Assert.Contains(asked, query => query.Where.Primitive.Property == "@id" && query.Where.Primitive.Value.SequenceEqual(["Outer", "Outer::Inner"]));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task WithoutQueryTheModelIsWalkedFromItsRoots(ClientWire wire)
    {
        var tree = new FakeModelTree().WithRoot("doc")
            .With("doc", "Outer", "Outer", "package")
            .With("Outer", "Outer::Inner", "Inner", "package")
            .With("Outer::Inner", "Outer::Inner::Wheel", "Wheel")
            .With("Outer", "Outer::Wheel", "Wheel");
        using var handler = tree.Serve(new FakeServiceHandler(wire) { Capabilities = [.. FakeModels.ModelCapabilities.Except([Capabilities.Query])] }, "h");
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var wheel = await model.FindAsync("Wheel", TestContext.Current.CancellationToken);
        var typo = await Assert.ThrowsAsync<SymbolNotFoundException>(() => model.LookupAsync("Wheal", TestContext.Current.CancellationToken));
        var byHash = await Assert.ThrowsAsync<CapabilityException>(() => connection.ModelByHash("h").FindAsync("Wheel", TestContext.Current.CancellationToken));

        Assert.Equal("Outer::Wheel", wheel!.Id);
        Assert.Equal(["Wheel"], typo.Suggestions);
        Assert.Equal(Capabilities.Query, byHash.Capability);
        Assert.Empty(handler.RequestsFor("Query"));
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task LookupAsyncNamesTheClosestDeclaredNames(ClientWire wire)
    {
        var tree = new FakeModelTree().WithRoot("doc")
            .With("doc", "Demo", "Demo", "package")
            .With("Demo", "Demo::Vehicle", "Vehicle")
            .With("Demo", "Demo::Engine", "Engine")
            .With("Demo::Vehicle", "Demo::Vehicle::mass", "mass", "attributeUsage");
        using var handler = tree.Serve(new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }, "h");
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var found = await model.LookupAsync("Vehicle", TestContext.Current.CancellationToken);
        var typo = await Assert.ThrowsAsync<SymbolNotFoundException>(() => model.LookupAsync("Vehicel", TestContext.Current.CancellationToken));
        var qualified = await Assert.ThrowsAsync<SymbolNotFoundException>(() => model.LookupAsync("Demo::Vehicl", TestContext.Current.CancellationToken));
        var nothing = await Assert.ThrowsAsync<SymbolNotFoundException>(() => model.LookupAsync("zzz", TestContext.Current.CancellationToken));

        Assert.Equal("Demo::Vehicle", found.Id);
        Assert.Equal(["Vehicle", "Demo::Vehicle"], typo.Suggestions);
        Assert.Equal("No symbol named 'Vehicel' in this model; did you mean 'Vehicle', 'Demo::Vehicle'?", typo.Message);
        Assert.Equal(["Demo::Vehicle", "Demo::Vehicle::mass", "Vehicle"], qualified.Suggestions);
        Assert.True(nothing.Suggestions.IsEmpty);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AModelWithErrorsIsWalkedAsDeepAsTheQuerysBestAnswer(ClientWire wire)
    {
        // The query sees only the deep Wheel; the shallow one, which a model with errors may hold, is found by the walk.
        var tree = new FakeModelTree().WithRoot("doc")
            .With("doc", "A", "A", "package")
            .With("A", "A::B", "B", "package")
            .With("A::B", "A::B::Wheel", "Wheel")
            .With("A", "A::hidden", "Wheel", "partUsage", queryable: false);
        using var handler = tree.Serve(new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }, "h");
        handler.Parsing("h", tree.Root.Clone(), FakeModels.Diagnostic("error", "unresolved"));
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var wheel = await model.FindAsync("Wheel", TestContext.Current.CancellationToken);

        Assert.True(model.HasErrors);
        Assert.Equal("A::hidden", wheel!.Id);
    }

    [Fact]
    public async Task OwnersThatFormACycleAreAMalformedAnswer()
    {
        static Wire.QueryResultElement Owned(string id, string owner) => new() { Id = id, Type = "PartUsage", Properties = { ["owner"] = owner } };
        using var handler = new FakeServiceHandler { Capabilities = FakeModels.ModelCapabilities }
            .Parsing("h", FakeModels.Symbol("doc", string.Empty, "RootNamespace"))
            .On("Query", Wire.QueryRequest.Parser, request => request.Query.Where.Primitive.Property == "name"
                ? new Wire.QueryResponse { Elements = { Owned("A::x", "A"), Owned("B::x", "B") } }
                : new Wire.QueryResponse { Elements = { Owned("A", "B"), Owned("B", "A") } });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();

        var error = await Assert.ThrowsAsync<TransportException>(() => model.FindAsync("x", TestContext.Current.CancellationToken));

        Assert.Equal(StatusCode.Internal, error.StatusCode);
        Assert.Equal(Model.QueryMethod, error.Method);
        Assert.Contains("cycle", error.Message, StringComparison.Ordinal);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ConcurrentReadsOfOneModelEachGetTheirOwnAnswer(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .Parsing("h", FakeModels.Symbol("r", string.Empty, "RootNamespace"))
            .On("GetSymbol", Wire.GetSymbolRequest.Parser, request => new Wire.SymbolResponse { Symbol = FakeModels.Symbol(request.SymbolId, request.SymbolId, "partDef") })
            .On("Evaluate", Wire.EvaluateRequest.Parser, request => new Wire.EvaluateResponse { Result = new Wire.Value { StringValue = request.Expression } });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = await connection.LoadAsync();
        var hash = model.Hash;

        var symbols = await Task.WhenAll(Enumerable.Range(0, 32).Select(i => model.SymbolAsync($"S{i}", cancellationToken: TestContext.Current.CancellationToken)));
        var values = await Task.WhenAll(Enumerable.Range(0, 32).Select(i => model.EvalAsync($"e{i}", cancellationToken: TestContext.Current.CancellationToken)));

        Assert.Equal(Enumerable.Range(0, 32).Select(i => $"S{i}"), symbols.Select(symbol => symbol.Id));
        Assert.Equal(Enumerable.Range(0, 32).Select(i => new Value.TextValue($"e{i}")), values);
        Assert.All(handler.RequestsFor("GetSymbol"), sent => Assert.Equal(hash, sent.Message(Wire.GetSymbolRequest.Parser).ModelHash));
        Assert.Equal(hash, model.Hash);
    }
}
