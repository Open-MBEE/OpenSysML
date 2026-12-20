using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using System.Runtime.InteropServices;
using System.Text;
using System.Threading;
using System.Threading.Tasks;
using OpenMBEE.OpenSysML.Internal.Provisioning;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>
/// The binary an <c>OpenMBEE.OpenSysML.Service</c> package puts beside the application: used before the cache
/// when the client's pin vouches for it, and passed over, unexecuted, when it does not.
/// </summary>
[Trait(Category.Name, Category.Unit)]
public sealed class PackagedBinaryTests : IDisposable
{
    private static readonly byte[] Release = Encoding.UTF8.GetBytes("the release's sysml-grpc");

    private readonly string root = Path.Combine(Path.GetTempPath(), "opensysml-packaged-" + Guid.NewGuid().ToString("N"));
    private readonly string application;
    private readonly string home;

    public PackagedBinaryTests()
    {
        application = Directory.CreateDirectory(Path.Combine(root, "app")).FullName;
        home = Directory.CreateDirectory(Path.Combine(root, "home")).FullName;
    }

    private static CancellationToken Token => TestContext.Current.CancellationToken;

    private static string Name => BinaryResolver.ExecutableName;

    private static ReleaseDigests Pinned => ReleaseServer.Pinning(ReleaseRequest.BuiltAgainst, Release);

    private string Portable => Path.Combine(application, "runtimes", ReleasePlatform.HostRid!, "native", Name);

    [Theory]
    [InlineData("linux", "amd64", "linux-x64")]
    [InlineData("linux", "arm64", "linux-arm64")]
    [InlineData("darwin", "amd64", "osx-x64")]
    [InlineData("darwin", "arm64", "osx-arm64")]
    [InlineData("windows", "amd64", "win-x64")]
    [InlineData("windows", "arm64", null)]
    [InlineData("freebsd", "amd64", null)]
    public void EveryPublishedPlatformHasARuntimeIdentifierAndNoOtherDoes(string goos, string goarch, string? rid)
    {
        Assert.Equal(rid, ReleasePlatform.Rid(goos, goarch));
    }

    [Fact]
    public void EveryPublishedPlatformIsNamedByADistinctRuntimeIdentifier()
    {
        var rids = new HashSet<string>(StringComparer.Ordinal);
        foreach (var pair in ReleasePlatform.Published)
        {
            var dash = pair.IndexOf('-', StringComparison.Ordinal);
            Assert.True(rids.Add(Assert.IsType<string>(ReleasePlatform.Rid(pair[..dash], pair[(dash + 1)..]))));
        }

        Assert.Equal(ReleasePlatform.Published.Count, rids.Count);
    }

    [Theory]
    [InlineData(true)]
    [InlineData(false)]
    public async Task ThePinnedPackagedBinaryIsStartedBeforeTheCacheWithoutItsExecuteBit(bool portable)
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        var packaged = Write(portable ? Portable : Path.Combine(application, Name), Release, executable: false);
        Write(Path.Combine(home, ".opensysml", "bin", Name), "cached"u8.ToArray(), executable: true);

        var resolved = await Resolve(new ConnectionOptions(), Pinned);

        Assert.Equal(BinaryResolver.Canonical(packaged), resolved.Path);
        Assert.Equal(TestCache.Sha256(Release), resolved.Sha256);
        Assert.True(BinaryResolver.IsExecutable(packaged, out _));
    }

    [Fact]
    public async Task APackagedBinaryThePinDoesNotVouchForIsPassedOverAndSaysWhy()
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        var planted = Write(Portable, "planted"u8.ToArray(), executable: true);

        var error = await Assert.ThrowsAsync<BinaryNotFoundException>(() => Resolve(new ConnectionOptions(), Pinned));

        Assert.Contains(
            $"{planted}: its SHA-256 {TestCache.Sha256("planted"u8.ToArray())} is not the {TestCache.Sha256(Release)} this client pins for {ReleaseRequest.BuiltAgainst} of {ReleaseServer.Repo}",
            error.SearchedLocations);
    }

    [Fact]
    public async Task APackagedBinaryOfAReleaseThisClientDoesNotPinIsPassedOver()
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        var packaged = Write(Portable, Release, executable: true);

        var error = await Assert.ThrowsAsync<BinaryNotFoundException>(() => Resolve(new ConnectionOptions(), ReleaseServer.Pins()));

        Assert.Contains(
            $"{packaged}: this client pins no digest for {ReleaseRequest.BuiltAgainst} of {ReleaseServer.Repo}, so nothing vouches for it",
            error.SearchedLocations);
    }

    [Fact]
    public async Task AReleaseAskedForIsNeverThePackagedOne()
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        Write(Portable, Release, executable: true);
        var searched = new List<string>();
        var request = ReleaseRequest.From(new ConnectionOptions { DownloadVersion = ReleaseRequest.BuiltAgainst }, _ => null);

        var found = await BinaryResolver.FindPackagedAsync(request, ReleaseServer.Offline(Pinned), [application], null, new ConnectionOptions().Logger, searched, Token);

        Assert.Null(found);
        Assert.Empty(searched);
    }

    [Fact]
    public async Task APackagedBinaryThatIsNotTheDigestRequiredGivesWayToTheCachedOneThatIs()
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        Write(Portable, Release, executable: true);
        Write(Path.Combine(home, ".opensysml", "bin", Name), "cached"u8.ToArray(), executable: true);

        var resolved = await Resolve(new ConnectionOptions { ExpectedBinarySha256 = TestCache.Sha256("cached"u8.ToArray()) }, Pinned);

        Assert.Equal(TestCache.Sha256("cached"u8.ToArray()), resolved.Sha256);
        Assert.StartsWith(BinaryResolver.Canonical(Path.Combine(home, ".opensysml", "bin")), resolved.Path, StringComparison.Ordinal);
    }

    [Fact]
    public async Task APackagedBinaryThatIsNotTheDigestRequiredIsRefusedAsAMismatchWhenItIsTheOnlyOne()
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        var packaged = Write(Portable, Release, executable: true);
        var required = TestCache.Sha256("another"u8.ToArray());

        var error = await Assert.ThrowsAsync<ChecksumMismatchException>(() => Resolve(new ConnectionOptions { ExpectedBinarySha256 = required }, Pinned));

        Assert.Equal(BinaryResolver.Canonical(packaged), error.BinaryPath);
        Assert.Equal(required, error.ExpectedSha256);
        Assert.Equal(TestCache.Sha256(Release), error.ActualSha256);
    }

    [Theory]
    [InlineData("darwin", Architecture.Arm64, Architecture.X64, "osx-arm64,osx-x64")]
    [InlineData("darwin", Architecture.Arm64, Architecture.Arm64, "osx-arm64")]
    [InlineData("windows", Architecture.Arm64, Architecture.X64, "win-x64")]
    [InlineData("linux", Architecture.X64, Architecture.X64, "linux-x64")]
    [InlineData("freebsd", Architecture.X64, Architecture.X64, "")]
    public void AProcessCanStartTheBinaryOfItsMachineAndOfTheArchitectureItRunsAs(string goos, Architecture machine, Architecture process, string rids)
    {
        var runnable = ReleasePlatform.Runnable(goos, machine, process);

        Assert.Equal(rids, string.Join(',', runnable.Select(platform => platform.Rid)));
        Assert.All(runnable, platform => Assert.Equal(platform.Rid, ReleasePlatform.Rid(goos, platform.Asset.Split('-')[3].Replace(".exe", string.Empty, StringComparison.Ordinal))));
    }

    [Theory]
    [InlineData(true)]
    [InlineData(false)]
    public async Task AnEmulatedProcessStartsTheBinaryPublishedForTheArchitectureItRunsAs(bool portable)
    {
        var emulated = "the x64 release"u8.ToArray();
        var pins = ReleaseServer.Pins(
            (ReleaseServer.Repo, ReleaseRequest.BuiltAgainst, "sysml-grpc-darwin-arm64", TestCache.Sha256(Release)),
            (ReleaseServer.Repo, ReleaseRequest.BuiltAgainst, "sysml-grpc-darwin-amd64", TestCache.Sha256(emulated)));
        var packaged = Write(portable ? Path.Combine(application, "runtimes", "osx-x64", "native", Name) : Path.Combine(application, Name), emulated, executable: true);
        var searched = new List<string>();

        var found = await BinaryResolver.FindPackagedAsync(
            ReleaseRequest.From(new ConnectionOptions(), _ => null),
            ReleaseServer.Offline(pins),
            [application],
            null,
            new ConnectionOptions().Logger,
            searched,
            Token,
            ReleasePlatform.Runnable("darwin", Architecture.Arm64, Architecture.X64));

        Assert.Equal(BinaryResolver.Canonical(packaged), found?.Path);
        Assert.Empty(searched);
    }

    [Fact]
    public async Task ThePackagedBinaryOfTheDigestRequiredIsStartedPastAnotherThePinAlsoVouchesFor()
    {
        var emulated = "the x64 release"u8.ToArray();
        var pins = ReleaseServer.Pins(
            (ReleaseServer.Repo, ReleaseRequest.BuiltAgainst, "sysml-grpc-darwin-arm64", TestCache.Sha256(Release)),
            (ReleaseServer.Repo, ReleaseRequest.BuiltAgainst, "sysml-grpc-darwin-amd64", TestCache.Sha256(emulated)));
        var native = Write(Path.Combine(application, "runtimes", "osx-arm64", "native", Name), Release, executable: true);
        var required = Write(Path.Combine(application, "runtimes", "osx-x64", "native", Name), emulated, executable: true);
        var refused = new List<ResolvedBinary>();

        var found = await BinaryResolver.FindPackagedAsync(
            ReleaseRequest.From(new ConnectionOptions(), _ => null),
            ReleaseServer.Offline(pins),
            [application],
            TestCache.Sha256(emulated),
            new ConnectionOptions().Logger,
            [],
            Token,
            ReleasePlatform.Runnable("darwin", Architecture.Arm64, Architecture.X64),
            refused);

        Assert.Equal(BinaryResolver.Canonical(required), found?.Path);
        Assert.Equal(BinaryResolver.Canonical(native), Assert.Single(refused).Path);
    }

    [Fact]
    public async Task ABinaryNamedExplicitlyWinsOverThePackagedOne()
    {
        Assert.SkipWhen(ReleasePlatform.HostRid is null, "No release is built for this machine.");
        Write(Portable, Release, executable: true);
        var named = Write(Path.Combine(root, "named", Name), "named"u8.ToArray(), executable: true);

        var resolved = await Resolve(new ConnectionOptions { BinaryPath = named }, Pinned);

        Assert.Equal(BinaryResolver.Canonical(named), resolved.Path);
    }

    [Fact]
    public void TheApplicationDirectoriesAreTheClientAssemblysAndTheApplicationsEachOnce()
    {
        var directories = BinaryResolver.ApplicationDirectories();

        Assert.Contains(Path.GetDirectoryName(typeof(Connection).Assembly.Location), directories);
        Assert.Equal(directories.Count, new HashSet<string>(directories, StringComparer.Ordinal).Count);
        Assert.All(directories, directory => Assert.True(Path.IsPathFullyQualified(directory)));
    }

    public void Dispose()
    {
        try
        {
            Directory.Delete(root, recursive: true);
        }
        catch (IOException)
        {
        }
    }

    private static string Write(string file, byte[] contents, bool executable)
    {
        Directory.CreateDirectory(Path.GetDirectoryName(file)!);
        File.WriteAllBytes(file, contents);
        if (!OperatingSystem.IsWindows())
        {
            var mode = UnixFileMode.UserRead | UnixFileMode.UserWrite;
            File.SetUnixFileMode(file, executable ? mode | UnixFileMode.UserExecute : mode);
        }

        return file;
    }

    // Nothing here downloads: a source refusing every connection proves it.
    private Task<ResolvedBinary> Resolve(ConnectionOptions options, ReleaseDigests pins)
    {
        var variables = new Dictionary<string, string?> { ["HOME"] = home, ["USERPROFILE"] = home };
        return BinaryResolver.ResolveAsync(options, name => variables.GetValueOrDefault(name), ReleaseServer.Offline(pins), Token, [application]);
    }
}
