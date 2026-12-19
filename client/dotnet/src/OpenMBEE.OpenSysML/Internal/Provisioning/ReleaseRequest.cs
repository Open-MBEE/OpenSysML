using System;
using System.Reflection;
using System.Text.RegularExpressions;

namespace OpenMBEE.OpenSysML.Internal.Provisioning;

/// <summary>
/// The release of <c>sysml-grpc</c> a private service is provided from when no binary is named: its repository,
/// from <see cref="ConnectionOptions.GithubRepo"/>, else <see cref="ConnectionOptions.GithubRepoVariable"/>, else
/// <see cref="ConnectionOptions.DefaultGithubRepo"/>; and its tag, from <see cref="ConnectionOptions.DownloadVersion"/>,
/// else <see cref="ConnectionOptions.VersionVariable"/>, else the release this client was built with, which alone is
/// not <see cref="Explicit"/>.
/// </summary>
/// <param name="Repo">The repository, <c>owner/repo</c>.</param>
/// <param name="Version">The release tag, or <see cref="Latest"/>.</param>
/// <param name="Explicit">Whether the tag was asked for, rather than being the release this client was built with.</param>
/// <param name="UnpinnedAllowed">Whether <see cref="ConnectionOptions.AllowUnpinnedDownloadVariable"/> grants same-origin trust to <paramref name="Repo"/>.</param>
internal sealed partial record ReleaseRequest(string Repo, string Version, bool Explicit, bool UnpinnedAllowed)
{
    /// <summary>The tag that asks for the repository's latest published release.</summary>
    internal const string Latest = "latest";

    /// <summary>This client's version, without build metadata.</summary>
    internal static string ClientVersion { get; } = ReadClientVersion();

    /// <summary>The release this client was built with, which its version names.</summary>
    internal static string BuiltAgainst { get; } = ReleaseOf(ClientVersion);

    /// <summary>Whether the tag asks for the latest release, which the releases API resolves.</summary>
    internal bool IsLatest => Version == Latest;

    /// <summary>
    /// The release a client version was built with: <c>v</c> and the version, or for a nightly snapshot
    /// <c>X.Y.Z-nightly.&lt;yyyymmdd&gt;.g&lt;commit&gt;</c> the per-night release <c>nightly-&lt;yyyymmdd&gt;-&lt;commit&gt;</c>.
    /// </summary>
    /// <param name="version">The client's version, without build metadata.</param>
    /// <returns>The release tag.</returns>
    internal static string ReleaseOf(string version) =>
        SnapshotPattern().Match(version) is { Success: true } night
            ? $"nightly-{night.Groups["date"].Value}-{night.Groups["commit"].Value}"
            : "v" + version;

    /// <summary>The release options and the environment ask for.</summary>
    /// <param name="options">The connection's options, already validated.</param>
    /// <param name="environment">Reads an environment variable; null when it is unset.</param>
    /// <returns>The request.</returns>
    /// <exception cref="ArgumentException">A variable names no repository or tag.</exception>
    internal static ReleaseRequest From(ConnectionOptions options, Func<string, string?> environment)
    {
        var repo = RepoOf(options, environment);
        var version = options.DownloadVersion ?? Named(environment);
        return new ReleaseRequest(repo, version ?? BuiltAgainst, version is not null, AllowsUnpinned(environment(ConnectionOptions.AllowUnpinnedDownloadVariable), repo));
    }

    /// <summary>The release <see cref="ConnectionOptions.VersionVariable"/> names, or null when it is unset or blank.</summary>
    /// <param name="environment">Reads an environment variable; null when it is unset.</param>
    /// <returns>The tag, or <see cref="Latest"/>.</returns>
    /// <exception cref="ArgumentException">The variable names no tag.</exception>
    internal static string? Named(Func<string, string?> environment)
    {
        var version = Variable(environment, ConnectionOptions.VersionVariable);
        if (version is not null && !IsVersion(version))
        {
            throw new ArgumentException(
                $"${ConnectionOptions.VersionVariable} is \"{version}\", which is neither \"{Latest}\" nor a release tag of letters, digits, '.', '-', '_' and '+'.");
        }

        return version;
    }

    /// <summary>The repository releases come from: <see cref="ConnectionOptions.GithubRepo"/>, else the variable, else the default.</summary>
    /// <param name="options">The connection's options, already validated.</param>
    /// <param name="environment">Reads an environment variable; null when it is unset.</param>
    /// <returns>The repository, <c>owner/repo</c>.</returns>
    /// <exception cref="ArgumentException">The variable names no repository.</exception>
    internal static string RepoOf(ConnectionOptions options, Func<string, string?> environment)
    {
        var repo = options.GithubRepo ?? Variable(environment, ConnectionOptions.GithubRepoVariable) ?? ConnectionOptions.DefaultGithubRepo;
        if (!IsRepo(repo))
        {
            throw new ArgumentException($"${ConnectionOptions.GithubRepoVariable} is \"{repo}\", which is not an owner/repo of letters, digits, '.', '-' and '_'.");
        }

        return repo;
    }

    /// <summary>Whether a setting of <see cref="ConnectionOptions.AllowUnpinnedDownloadVariable"/> grants same-origin trust to a repository.</summary>
    /// <param name="setting">The variable's value; null when it is unset.</param>
    /// <param name="repo">The repository, <c>owner/repo</c>.</param>
    /// <returns>
    /// True for <c>1</c>, <c>true</c> or <c>yes</c>, or a comma-separated list naming the repository exactly; false
    /// when unset, empty, <c>0</c>, <c>false</c> or <c>no</c>, as every client reads it.
    /// </returns>
    internal static bool AllowsUnpinned(string? setting, string repo)
    {
        var value = setting?.Trim() ?? string.Empty;
        if (value.Length == 0 || value is "0" || value.Equals("false", StringComparison.OrdinalIgnoreCase) || value.Equals("no", StringComparison.OrdinalIgnoreCase))
        {
            return false;
        }

        if (value is "1" || value.Equals("true", StringComparison.OrdinalIgnoreCase) || value.Equals("yes", StringComparison.OrdinalIgnoreCase))
        {
            return true;
        }

        foreach (var named in value.Split(',', StringSplitOptions.TrimEntries))
        {
            if (named == repo)
            {
                return true;
            }
        }

        return false;
    }

    /// <summary>Whether text is an <c>owner/repo</c> whose names stay one URL path segment each.</summary>
    /// <param name="text">The text.</param>
    /// <returns>Whether it is.</returns>
    internal static bool IsRepo(string text)
    {
        var slash = text.IndexOf('/', StringComparison.Ordinal);
        return slash > 0 && IsRepoName(text[..slash]) && IsRepoName(text[(slash + 1)..]);
    }

    /// <summary>Whether text is <see cref="Latest"/> or a release tag that stays one URL path segment.</summary>
    /// <param name="text">The text.</param>
    /// <returns>Whether it is.</returns>
    internal static bool IsVersion(string text) => text == Latest || IsTag(text);

    /// <summary>Whether text is a release tag that stays one URL path segment: no delimiter, and nothing to climb with.</summary>
    /// <param name="text">The text.</param>
    /// <returns>Whether it is.</returns>
    internal static bool IsTag(string text) => TagPattern().IsMatch(text) && !text.Contains("..", StringComparison.Ordinal);

    private static bool IsRepoName(string name) => RepoNamePattern().IsMatch(name) && name.Trim('.').Length != 0;

    private static string? Variable(Func<string, string?> environment, string name) =>
        environment(name) is { } value && !string.IsNullOrWhiteSpace(value) ? value.Trim() : null;

    private static string ReadClientVersion()
    {
        var version = typeof(ReleaseRequest).Assembly.GetCustomAttribute<AssemblyInformationalVersionAttribute>()?.InformationalVersion
            ?? throw new InvalidOperationException("The client assembly declares no informational version.");

        // SemVer build metadata names no release.
        var plus = version.IndexOf('+', StringComparison.Ordinal);
        return plus < 0 ? version : version[..plus];
    }

    [GeneratedRegex(@"^[A-Za-z0-9_+][A-Za-z0-9._+-]{0,127}\z", RegexOptions.CultureInvariant)]
    private static partial Regex TagPattern();

    [GeneratedRegex(@"^[0-9]+\.[0-9]+\.[0-9]+-nightly\.(?<date>[0-9]{8})\.g(?<commit>[0-9a-f]+)\z", RegexOptions.CultureInvariant | RegexOptions.ExplicitCapture)]
    private static partial Regex SnapshotPattern();

    [GeneratedRegex(@"^[A-Za-z0-9._-]{1,128}\z", RegexOptions.CultureInvariant)]
    private static partial Regex RepoNamePattern();
}
