using System;
using System.IO;
using System.Linq;
using System.Text.Json;
using System.Threading.Tasks;
using Google.Protobuf;
using Google.Protobuf.WellKnownTypes;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// Queries answered as a <c>QVTSView::QueryResult</c> view, over every wire: each form asks for the view and reads it,
/// a failed query keeps the view its refusal carries in the gRPC status details or the Connect error details, a detail
/// that does not read is left out, and a service without the capability is not asked.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class ModelQueryViewTests
{
    private const string Hash = "h";

    private const string View = "| name |\n| wheels |\n";

    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task EveryQueryFormAsksForTheViewAndReadsIt(ClientWire wire)
    {
        using var handler = Serving(wire)
            .On("Query", Wire.QueryRequest.Parser, _ => new Wire.QueryResponse { Elements = { new Wire.QueryResultElement { Id = "Demo::wheels", Type = "PartUsage" } }, ResultView = View })
            .On("RunDocumentQuery", Wire.RunDocumentQueryRequest.Parser, _ => new Wire.RunDocumentQueryResponse { Columns = { new Wire.DocumentQueryColumn { Name = "name" } }, ResultView = View });
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);
        var token = TestContext.Current.CancellationToken;

        var structured = await model.QueryAsViewAsync(Query.All, token);
        var oslc = await model.QueryOslcAsViewAsync("oslc.select=sysml:name", token);
        var named = await model.RunDocumentQueryAsViewAsync("Demo::names", cancellationToken: token);
        var inline = await model.RunInlineDocumentQueryAsViewAsync("PartUsage.name", cancellationToken: token);
        var plain = await model.QueryAsync(Query.All, token);

        Assert.Equal(
            [true, true, false],
            handler.RequestsFor("Query").Select(request => request.Message(Wire.QueryRequest.Parser).AsView));
        Assert.Equal(
            [
                new Wire.RunDocumentQueryRequest { ModelHash = Hash, QueryId = "Demo::names", AsView = true },
                new Wire.RunDocumentQueryRequest { ModelHash = Hash, InlineQuery = "PartUsage.name", AsView = true },
            ],
            handler.RequestsFor("RunDocumentQuery").Select(request => request.Message(Wire.RunDocumentQueryRequest.Parser)));
        Assert.Equal("oslc.select=sysml:name", handler.RequestsFor("Query")[1].Message(Wire.QueryRequest.Parser).OslcQuery);
        Assert.All([structured, oslc], result => Assert.Equal(View, result.ResultView));
        Assert.Equal("Demo::wheels", Assert.Single(structured.Elements).Id);
        Assert.All([named, inline], result => Assert.Equal(View, result.ResultView));
        Assert.Equal(["name"], named.Columns);
        Assert.Equal(View, plain.ResultView);
        Assert.Equal(string.Empty, new Wire.QueryResponse().ResultView);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task AFailedQueryKeepsTheViewItsRefusalCarries(ClientWire wire)
    {
        using var handler = Serving(wire);
        handler.Respond = (sent, _) => Task.FromResult(
            sent.Method == "Query"
                ? Refusal(wire, StatusCode.InvalidArgument, "no such property", View)
                : Refusal(wire, StatusCode.FailedPrecondition, "query plan failed", View));
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);
        var token = TestContext.Current.CancellationToken;

        var query = await Assert.ThrowsAsync<ServiceException>(() => model.QueryAsViewAsync(Query.All, token));
        var document = await Assert.ThrowsAsync<QueryException>(() => model.RunDocumentQueryAsViewAsync("Demo::names", cancellationToken: token));

        Assert.Equal(StatusCode.InvalidArgument, query.StatusCode);
        Assert.Equal("no such property", query.ServiceMessage);
        Assert.Equal(View, query.ResultView);
        Assert.Equal(StatusCode.FailedPrecondition, document.StatusCode);
        Assert.Equal(View, document.ResultView);
    }

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task ARefusalWithoutAReadableViewKeepsItsStatusAndNoView(ClientWire wire)
    {
        using var handler = Serving(wire);
        handler.Respond = (_, _) => Task.FromResult(
            wire == ClientWire.Grpc
                ? GrpcRefusal(StatusCode.InvalidArgument, "bad", [0xff, 0xff, 0xff])
                : ConnectResponses.Error(
                    System.Net.HttpStatusCode.BadRequest,
                    """{"code":"invalid_argument","message":"bad","details":[{"type":"sysml.QueryResultView","value":"!!"},{"type":"google.rpc.ErrorInfo","value":"AA"},7]}"""));
        await using var connection = await FakeConnection.OpenAsync(handler);

        var refused = await Assert.ThrowsAsync<ServiceException>(() => connection.ModelByHash(Hash).QueryAsViewAsync(Query.All, TestContext.Current.CancellationToken));

        Assert.Equal(StatusCode.InvalidArgument, refused.StatusCode);
        Assert.Equal("bad", refused.ServiceMessage);
        Assert.Equal(string.Empty, refused.ResultView);
    }

    [Theory]
    [MemberData(nameof(UnreadableConnectDetails))]
    public async Task AConnectRefusalKeepsItsStatusWhateverItsDetailsHold(ClientWire wire, string details)
    {
        using var handler = Serving(wire);
        handler.Respond = (_, _) => Task.FromResult(ConnectResponses.Error(
            System.Net.HttpStatusCode.BadRequest,
            $$"""{"code":"invalid_argument","message":"bad","details":{{details}}}"""));
        await using var connection = await FakeConnection.OpenAsync(handler);
        var model = connection.ModelByHash(Hash);
        var token = TestContext.Current.CancellationToken;

        ServiceException[] refused =
        [
            await Assert.ThrowsAsync<ServiceException>(() => model.QueryOslcAsync("oslc.select=*", token)),
            await Assert.ThrowsAsync<ServiceException>(() => model.QueryAsViewAsync(Query.All, token)),
        ];

        Assert.All(refused, error =>
        {
            Assert.Equal(StatusCode.InvalidArgument, error.StatusCode);
            Assert.Equal("bad", error.ServiceMessage);
            Assert.Equal(string.Empty, error.ResultView);
        });
    }

    public static MatrixTheoryData<ClientWire, string> UnreadableConnectDetails => new(
        [ClientWire.ConnectProto, ClientWire.ConnectJson],
        [
            """[{"type":"sysml.QueryResultView","value":"\ud800"}]""",
            """[{"type":"\ud800","value":"AA"}]""",
            """[{"type":"sysml.QueryResultView","value":"CgH/"}]""",
            """[{"type":"sysml.QueryResultView","value":"Q"}]""",
            """[{"type":"sysml.QueryResultView","value":5},{"type":"sysml.QueryResultView"},null,[]]""",
        ]);

    [Fact]
    public async Task AServiceThatCannotWriteTheViewIsNotAsked()
    {
        using var older = new FakeServiceHandler { Capabilities = [.. FakeModels.ModelCapabilities.Except([Capabilities.QueryResultView])] };
        await using var connection = await FakeConnection.OpenAsync(older);
        var model = connection.ModelByHash(Hash);
        var token = TestContext.Current.CancellationToken;

        CapabilityException[] refused =
        [
            await Assert.ThrowsAsync<CapabilityException>(() => model.QueryAsViewAsync(Query.All, token)),
            await Assert.ThrowsAsync<CapabilityException>(() => model.QueryOslcAsViewAsync("oslc.select=*", token)),
            await Assert.ThrowsAsync<CapabilityException>(() => model.RunDocumentQueryAsViewAsync("Demo::names", cancellationToken: token)),
            await Assert.ThrowsAsync<CapabilityException>(() => model.RunInlineDocumentQueryAsViewAsync("PartUsage.name", cancellationToken: token)),
            await Assert.ThrowsAsync<CapabilityException>(() => model.RenderViewAsync("V", new RenderViewOptions { Form = "html" }, token)),
            await Assert.ThrowsAsync<CapabilityException>(() => model.RenderViewAsync("V", new RenderViewOptions { Form = "asciidoc" }, token)),
        ];

        Assert.All(refused, error => Assert.Equal(Capabilities.QueryResultView, error.Capability));
        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
        await Assert.ThrowsAsync<ArgumentNullException>(() => model.QueryAsViewAsync(null!, token));
        await Assert.ThrowsAsync<ArgumentException>(() => model.QueryOslcAsViewAsync(string.Empty, token));
    }

    private static FakeServiceHandler Serving(ClientWire wire) => new(wire) { Capabilities = FakeModels.ModelCapabilities };

    // A refusal carrying a QueryResultView among its details, as the service sends one on each wire.
    private static System.Net.Http.HttpResponseMessage Refusal(ClientWire wire, StatusCode status, string message, string view)
    {
        var detail = new Wire.QueryResultView { Text = view };
        if (wire == ClientWire.Grpc)
        {
            return GrpcRefusal(status, message, Status(status, message, Any.Pack(new Empty()), Any.Pack(detail)));
        }

        var value = Convert.ToBase64String(detail.ToByteArray()).TrimEnd('=');
        var json = $$"""{"code":"{{ConnectResponses.Codes[status].Code}}","message":{{JsonSerializer.Serialize(message)}},"details":[{"type":"google.rpc.ErrorInfo","value":""},{"type":"{{Wire.QueryResultView.Descriptor.FullName}}","value":"{{value}}"}]}""";
        return ConnectResponses.Error(ConnectResponses.Codes[status].Http, json);
    }

    private static System.Net.Http.HttpResponseMessage GrpcRefusal(StatusCode status, string message, byte[] details)
    {
        var response = GrpcResponses.TrailersOnly((int)status, message);
        response.Headers.Add("grpc-status-details-bin", Convert.ToBase64String(details));
        return response;
    }

    // A google.rpc.Status: code 1, message 2, details 3.
    private static byte[] Status(StatusCode status, string message, params Any[] details)
    {
        using var buffer = new MemoryStream();
        var output = new CodedOutputStream(buffer);
        output.WriteTag(1, WireFormat.WireType.Varint);
        output.WriteInt32((int)status);
        output.WriteTag(2, WireFormat.WireType.LengthDelimited);
        output.WriteString(message);
        foreach (var detail in details)
        {
            output.WriteTag(3, WireFormat.WireType.LengthDelimited);
            output.WriteBytes(detail.ToByteString());
        }

        output.Flush();
        return buffer.ToArray();
    }
}
