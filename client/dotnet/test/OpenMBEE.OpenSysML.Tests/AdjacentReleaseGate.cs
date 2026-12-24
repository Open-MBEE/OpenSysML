using System;
using System.Collections.Generic;
using System.IO;
using System.Linq;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

/// <summary>Whether the adjacent releases' sysml-grpc binaries are there: absent, the tests needing them skip, or fail where CI promised them.</summary>
/// <param name="environment">Reads an environment variable; null when it is unset.</param>
internal sealed class AdjacentReleaseGate(Func<string, string?> environment)
{
    /// <summary>Set where the binaries are provided, so missing ones fail instead of skipping.</summary>
    internal const string RequireVariable = "OPENSYSML_REQUIRE_ADJACENT";

    /// <summary>Names the released sysml-grpc binaries, separated as PATH is: what <c>dotnet-gates.py adjacent-releases</c> prints.</summary>
    internal const string BinariesVariable = "OPENSYSML_ADJACENT_GRPC_BINARIES";

    /// <summary>The gate over this process's environment.</summary>
    internal static AdjacentReleaseGate FromProcess { get; } = new(Environment.GetEnvironmentVariable);

    /// <summary>Whether the environment promised the binaries, making their absence a failure.</summary>
    internal bool Required
    {
        get
        {
            var value = environment(RequireVariable)?.Trim();
            return !(string.IsNullOrEmpty(value)
                || value == "0"
                || string.Equals(value, "false", StringComparison.OrdinalIgnoreCase)
                || string.Equals(value, "no", StringComparison.OrdinalIgnoreCase));
        }
    }

    /// <summary>Decides, without acting on it, whether a test needing the binaries runs, skips or fails.</summary>
    internal Decision Decide()
    {
        var paths = (environment(BinariesVariable) ?? string.Empty)
            .Split(Path.PathSeparator, StringSplitOptions.RemoveEmptyEntries | StringSplitOptions.TrimEntries);
        string reason;
        if (paths.Length == 0)
        {
            reason = $"${BinariesVariable} names no released sysml-grpc binary";
        }
        else if (paths.FirstOrDefault(path => !File.Exists(path)) is { } absent)
        {
            reason = $"${BinariesVariable} names {absent}, which is not a file";
        }
        else
        {
            return new Decision([.. paths.Select(Path.GetFullPath)], null, Fails: false);
        }

        return Required
            ? new Decision([], $"${RequireVariable} is set, so this test must run against the adjacent releases, but {reason}.", Fails: true)
            : new Decision([], reason, Fails: false);
    }

    /// <summary>The full paths of the configured binaries; skips or fails the running test without them.</summary>
    internal IReadOnlyList<string> RequireBinaries()
    {
        var decision = Decide();
        if (decision.Reason is null)
        {
            return decision.Binaries;
        }

        if (decision.Fails)
        {
            Assert.Fail(decision.Reason);
        }

        Assert.Skip(decision.Reason);
        throw new InvalidOperationException("Assert.Skip returned.");
    }

    /// <summary>What the gate decided: run against the full paths in Binaries, or, for Reason, skip, or fail when Fails.</summary>
    internal sealed record Decision(IReadOnlyList<string> Binaries, string? Reason, bool Fails);
}
