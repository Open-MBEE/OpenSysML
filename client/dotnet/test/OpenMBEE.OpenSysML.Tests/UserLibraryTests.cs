using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using Microsoft.Extensions.Logging.Abstractions;
using OpenMBEE.OpenSysML.Internal.Lifecycle;
using OpenMBEE.OpenSysML.Internal.Provisioning;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// A user library loaded beside the standard one: its diagnostics asked for under a lint selection and strict
/// conformance, whether the service has one read from GetServerInfo, a private service started with it under a token
/// of its own and shared only with connections naming the same library, and a service that cannot load one, or one
/// named by address, refused.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class UserLibraryTests
{
    private static CancellationToken Token => TestContext.Current.CancellationToken;

    public static TheoryData<ClientWire> Wires => ClientWires.All;

    [Theory]
    [MemberData(nameof(Wires))]
    public async Task TheLibrarysDiagnosticsAreAskedForUnderALintSelection(ClientWire wire)
    {
        using var handler = new FakeServiceHandler(wire) { Capabilities = FakeModels.ModelCapabilities }
            .On("GetDiagnostics", Wire.DiagnosticsRequest.Parser, request => request.StrictConformance
                ? new Wire.DiagnosticsResponse { Error = "library unreadable", Diagnostics = { FakeModels.Diagnostic("error", "bad file") } }
                : new Wire.DiagnosticsResponse { Diagnostics = { FakeModels.Diagnostic("warning", "unused import", "unused-import") } });
        await using var connection = await FakeConnection.OpenAsync(handler);

        var diagnostics = await connection.GetUserLibraryDiagnosticsAsync(new DiagnosticsOptions { DisableLint = ["a"], EnableLint = ["b"] }, cancellationToken: Token);
        var failed = await Assert.ThrowsAsync<ModelException>(() => connection.GetUserLibraryDiagnosticsAsync(strictConformance: true, cancellationToken: Token));

        Assert.Equal(
            [
                new Wire.DiagnosticsRequest { UserLibrary = true, DisableLint = { "a" }, EnableLint = { "b" } },
                new Wire.DiagnosticsRequest { UserLibrary = true, StrictConformance = true },
            ],
            handler.RequestsFor("GetDiagnostics").Select(request => request.Message(Wire.DiagnosticsRequest.Parser)));
        Assert.Equal("unused-import", Assert.Single(diagnostics).Code);
        Assert.Contains("library unreadable", failed.Message, StringComparison.Ordinal);
        Assert.Equal("bad file", Assert.Single(failed.Diagnostics).Message);
    }

    [Theory]
    [InlineData(new[] { Capabilities.UserLibrary, Capabilities.StrictConformance }, true, Capabilities.UserLibrary)]
    [InlineData(new[] { Capabilities.UserLibrary }, false, Capabilities.UserLibrary)]
    [InlineData(new[] { Capabilities.StrictConformance }, true, Capabilities.StrictConformance)]
    public async Task TheGatesAreCheckedInOrderAndNothingIsSent(string[] withheld, bool strict, string refused)
    {
        using var older = new FakeServiceHandler { Capabilities = [.. FakeModels.ModelCapabilities.Except(withheld)] };
        await using var connection = await FakeConnection.OpenAsync(older);

        var error = await Assert.ThrowsAsync<CapabilityException>(() => connection.GetUserLibraryDiagnosticsAsync(strictConformance: strict, cancellationToken: Token));

        Assert.Equal(refused, error.Capability);
        Assert.Equal(["GetServerInfo"], older.Requests.Select(request => request.Method));
    }

    [Theory]
    [InlineData(true)]
    [InlineData(false)]
    public async Task WhetherTheServiceHasALibraryIsReadFromItsInfo(bool configured)
    {
        using var handler = new FakeServiceHandler
        {
            ServerInfo = (_, _) => Task.FromResult(FakeServiceHandler.AnswerOn(ClientWire.Grpc, new Wire.ServerInfoResponse
            {
                Version = "v9",
                Capabilities = { Capabilities.UserLibrary },
                UserLibraryConfigured = configured,
            })),
        };
        await using var connection = await FakeConnection.OpenAsync(handler);

        Assert.Equal(configured, connection.ServerInfo.UserLibraryConfigured);
        Assert.NotEqual(connection.ServerInfo, new ServerInfo("v9", connection.ServerInfo.Capabilities, answered: true, !configured));
    }

    [Fact]
    public async Task AServiceNamedByTheEnvironmentCannotBeGivenALibrary()
    {
        using var handler = new FakeServiceHandler();
        var options = new ConnectionOptions { HttpMessageHandler = handler, UserLibraryPath = "/libraries/a" };

        var error = await Assert.ThrowsAsync<ArgumentException>(() =>
            Connection.OpenAsync(options, name => name == ConnectionOptions.ServiceVariable ? FakeServiceHandler.Address : null, Token));

        Assert.Contains("UserLibraryPath describes a private service", error.Message, StringComparison.Ordinal);
        Assert.Empty(handler.Requests);
    }

    [Fact]
    public void TheLibraryIsPartOfAServicesIdentityByItsAbsolutePath()
    {
        var binary = new ResolvedBinary("/bin/sysml-grpc", "aa");

        var none = ServiceIdentity.Of(binary, new ConnectionOptions());
        var relative = ServiceIdentity.Of(binary, new ConnectionOptions(), "libraries/a");

        Assert.Null(none.UserLibraryPath);
        Assert.Equal(Path.GetFullPath("libraries/a"), relative.UserLibraryPath);
        Assert.NotEqual(none, relative);
    }

    [Fact]
    public void AServiceWithALibraryIsStartedWithItAndATokenOfItsOwn()
    {
        var identity = FakeLauncher.Identity() with { UserLibraryPath = "/libraries/a" };

        var start = PrivateService.StartInfo(identity, "secret-token");
        var plain = PrivateService.StartInfo(FakeLauncher.Identity(), null);

        Assert.Equal([.. PrivateService.Arguments, "-user-library-path", "/libraries/a"], start.ArgumentList);
        Assert.Equal("secret-token", start.Environment[ConnectionOptions.TokenVariable]);
        Assert.False(start.Environment.ContainsKey(ConnectionOptions.UserLibraryVariable));
        Assert.Equal(PrivateService.Arguments, plain.ArgumentList);
        Assert.False(plain.Environment.ContainsKey(ConnectionOptions.TokenVariable));
        Assert.False(plain.Environment.ContainsKey(ConnectionOptions.UserLibraryVariable));
    }

    [Fact]
    public async Task APrivateServiceWithALibraryIsCalledWithItsOwnToken()
    {
        using var child = FakeChild.Serving();
        using var handler = new FakeServiceHandler { Capabilities = [Capabilities.UserLibrary] };
        var registry = new ServiceRegistry(PrivateService.StartAsync);
        var library = Path.Combine(Path.GetTempPath(), "user-library");

        await using (var connection = await Connection.OpenAsync(Options(child, handler, library), _ => null, registry, Token))
        {
            var arguments = await File.ReadAllLinesAsync(child.ArgumentsFile, Token);
            Assert.Equal([.. PrivateService.Arguments, "-user-library-path", library], arguments);
        }

        var authorization = handler.Requests.Select(request => request.Headers.GetValueOrDefault("authorization")).Distinct().ToList();
        Assert.Matches("^Bearer [0-9a-f]{64}$", Assert.Single(authorization));
    }

    [Fact]
    public async Task APrivateServiceLoadsTheLibraryTheEnvironmentNamesUnlessTheOptionsNameOne()
    {
        using var child = FakeChild.Serving();
        using var handler = new FakeServiceHandler { Capabilities = [Capabilities.UserLibrary] };
        var registry = new ServiceRegistry(PrivateService.StartAsync);
        var fromEnvironment = Path.Combine(Path.GetTempPath(), "environment-library");
        var fromOptions = Path.Combine(Path.GetTempPath(), "options-library");
        string? Environment(string name) => name == ConnectionOptions.UserLibraryVariable ? fromEnvironment : null;

        await using (var connection = await Connection.OpenAsync(Options(child, handler, null), Environment, registry, Token))
        {
            var arguments = await File.ReadAllLinesAsync(child.ArgumentsFile, Token);
            Assert.Equal([.. PrivateService.Arguments, "-user-library-path", fromEnvironment], arguments);
        }

        await using (var connection = await Connection.OpenAsync(Options(child, handler, fromOptions), Environment, registry, Token))
        {
            var arguments = await File.ReadAllLinesAsync(child.ArgumentsFile, Token);
            Assert.Equal([.. PrivateService.Arguments, "-user-library-path", fromOptions], arguments);
        }
    }

    [Fact]
    public async Task TheEnvironmentsLibraryIsNotAskedOfANamedService()
    {
        using var handler = new FakeServiceHandler { Capabilities = [] };
        var options = new ConnectionOptions { HttpMessageHandler = handler };

        await using var connection = await Connection.OpenAsync(
            options,
            name => name switch
            {
                ConnectionOptions.ServiceVariable => FakeServiceHandler.Address,
                ConnectionOptions.UserLibraryVariable => "/libraries/a",
                _ => null,
            },
            Token);

        Assert.False(connection.ServerInfo.Capabilities.Has(Capabilities.UserLibrary));
    }

    [Fact]
    public async Task AServiceThatCannotLoadALibraryIsRefusedWhenOpened()
    {
        using var child = FakeChild.Serving();
        using var handler = new FakeServiceHandler { Capabilities = [] };
        var registry = new ServiceRegistry(PrivateService.StartAsync);

        var error = await Assert.ThrowsAsync<CapabilityException>(() =>
            Connection.OpenAsync(Options(child, handler, "/libraries/a"), _ => null, registry, Token));

        Assert.Equal(Capabilities.UserLibrary, error.Capability);
        Assert.Empty(registry.Entries());
    }

    private static ConnectionOptions Options(FakeChild child, FakeServiceHandler handler, string? library) => new()
    {
        BinaryPath = child.Path,
        HttpMessageHandler = handler,
        Protocol = handler.Wire.Protocol(),
        Encoding = handler.Wire.Encoding(),
        ShutdownTimeout = TimeSpan.FromSeconds(10),
        UserLibraryPath = library,
        Logger = NullLogger.Instance,
    };
}
