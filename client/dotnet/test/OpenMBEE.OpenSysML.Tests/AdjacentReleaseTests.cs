using System;
using System.Collections.Concurrent;
using System.Collections.Generic;
using System.Diagnostics;
using System.Linq;
using System.Threading;
using System.Threading.Tasks;
using OpenMBEE.OpenSysML.Conformance;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>This build of the client against the sysml-grpc of the releases before it, over every client wire each serves.</summary>
[Trait(Category.Name, Category.Integration)]
public sealed class AdjacentReleaseTests(AdjacentReleaseFixture releases) : IClassFixture<AdjacentReleaseFixture>
{
    private const string Notation = """
        package Demo {
          part def Vehicle {
            attribute mass default = 1500.0;
          }
          part sedan : Vehicle {
            attribute :>> mass = 1800.0;
          }
        }
        """;

    public static TheoryData<string, ClientWire> Configurations => ServiceConnectionTests.Configurations;

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    [Theory]
    [MemberData(nameof(Configurations))]
    public async Task AReleasedServiceAnswersThisClientAsTheVersionItWasReleasedAs(string transport, ClientWire wire)
    {
        foreach (var release in releases.Releases)
        {
            var service = await releases.ServiceAsync(release, transport);

            await using var connection = await Connection.OpenAsync(
                new ConnectionOptions
                {
                    Address = service.Address,
                    Protocol = wire.Protocol(),
                    Encoding = wire.Encoding(),
                    Version = release.Version,
                    RequireCapabilities = [Capabilities.Query, Capabilities.TypeFacts],
                },
                Token);
            var stale = await Assert.ThrowsAsync<StaleServiceException>(() => Connection.OpenAsync(
                new ConnectionOptions { Address = service.Address, Protocol = wire.Protocol(), Encoding = wire.Encoding(), Version = "v0.0.0-not-this-one" },
                Token));

            Assert.True(connection.ServerInfo.Answered, release.Version);
            Assert.Equal(release.Version, connection.ServerInfo.Version);
            Assert.Equal((wire.Protocol(), wire.Encoding()), (connection.Protocol, connection.Encoding));
            Assert.Equal(release.Version, stale.ServiceVersion);
            Assert.False(service.HasExited, release.Version);
        }
    }

    [Theory]
    [MemberData(nameof(Configurations))]
    public async Task AReleasedServiceParsesLooksUpAndEvaluatesTheGuidesModel(string transport, ClientWire wire)
    {
        foreach (var release in releases.Releases)
        {
            var service = await releases.ServiceAsync(release, transport);
            await using var connection = await Connection.OpenAsync(wire.To(service.Address), Token);

            var model = (await connection.LoadContentAsync(Notation, cancellationToken: Token)).RequireNoErrors();
            var sedan = await model.LookupAsync("sedan", Token);
            var mass = await model.EvalAsync("mass", new EvalOptions { SubjectSymbolId = sedan.Id }, Token);

            Assert.Equal("Demo::sedan (partUsage): mass = 1800.0", $"{sedan}: mass = {mass}");
        }
    }

    [Theory]
    [MemberData(nameof(ClientWires.All), MemberType = typeof(ClientWires))]
    public async Task AReleasedBinaryIsStartedAsAPrivateService(ClientWire wire)
    {
        foreach (var release in releases.Releases)
        {
            await using var connection = await Connection.OpenAsync(
                new ConnectionOptions { BinaryPath = release.Binary, Version = release.Version, Protocol = wire.Protocol(), Encoding = wire.Encoding() },
                Token);

            var model = (await connection.LoadContentAsync(Notation, cancellationToken: Token)).RequireNoErrors();

            Assert.Equal(release.Version, connection.ServerInfo.Version);
            Assert.True(connection.Address.IsLoopback, connection.Address.ToString());
            Assert.Equal("sedan", (await model.LookupAsync("sedan", Token)).Name);
        }
    }

    [Fact]
    public void TheReleasesAreDistinctTaggedReleases()
    {
        var versions = releases.Releases.Select(release => release.Version).ToList();

        Assert.NotEmpty(versions);
        Assert.Equal(versions.Count, versions.Distinct(StringComparer.Ordinal).Count());
        Assert.All(versions, version => Assert.Matches(@"\Av[0-9]+\.[0-9]+\.[0-9]+\z", version));
    }
}

/// <summary>A released sysml-grpc: the full path of its binary and the version it reports, as v0.14.1.</summary>
public sealed record AdjacentRelease(string Binary, string Version);

/// <summary>One sysml-grpc per adjacent release and transport, started when a test first needs it and stopped after the class.</summary>
public sealed class AdjacentReleaseFixture : IAsyncDisposable
{
    private readonly ConcurrentDictionary<(string Binary, string Transport), Lazy<Task<ServiceProcess>>> services = new();
    private readonly Lazy<IReadOnlyList<AdjacentRelease>> releases = new(
        () => [.. AdjacentReleaseGate.FromProcess.RequireBinaries().Select(binary => new AdjacentRelease(binary, ReadVersion(binary)))]);

    /// <summary>The configured releases, in the order named; skips or fails the test without them.</summary>
    internal IReadOnlyList<AdjacentRelease> Releases => releases.Value;

    /// <summary>The service of a release serving a transport, connect or grpc.</summary>
    internal Task<ServiceProcess> ServiceAsync(AdjacentRelease release, string transport) =>
        services.GetOrAdd(
            (release.Binary, transport),
            key => new Lazy<Task<ServiceProcess>>(() => ServiceProcess.StartAsync(key.Binary, key.Transport, CancellationToken.None))).Value;

    public async ValueTask DisposeAsync()
    {
        foreach (var service in services.Values.Where(service => service.IsValueCreated))
        {
            if (service.Value.IsCompletedSuccessfully)
            {
                await (await service.Value).DisposeAsync();
            }
        }
    }

    private static string ReadVersion(string binary)
    {
        var start = new ProcessStartInfo(binary, "-version") { RedirectStandardOutput = true, UseShellExecute = false };
        using var process = Process.Start(start) ?? throw new InvalidOperationException($"{binary} did not start.");
        var first = process.StandardOutput.ReadLine() ?? string.Empty;
        process.StandardOutput.ReadToEnd();
        process.WaitForExit();
        const string Prefix = "sysml-grpc version ";
        Assert.StartsWith(Prefix, first, StringComparison.Ordinal);
        return first[Prefix.Length..].Trim();
    }
}
