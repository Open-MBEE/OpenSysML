using System;
using System.Collections.Generic;
using System.IO;
using Xunit;

namespace OpenMBEE.OpenSysML.Tests;

[Trait(Category.Name, Category.Unit)]
public sealed class AdjacentReleaseGateTests : IDisposable
{
    private readonly string directory = Directory.CreateTempSubdirectory("opensysml-adjacent-").FullName;

    public void Dispose() => Directory.Delete(directory, recursive: true);

    [Theory]
    [InlineData(null, false)]
    [InlineData("", false)]
    [InlineData("0", false)]
    [InlineData("FALSE", false)]
    [InlineData("no", false)]
    [InlineData("1", true)]
    [InlineData(" yes ", true)]
    public void TheBinariesAreRequiredOnlyWherePromised(string? value, bool required)
    {
        Assert.Equal(required, Gate((AdjacentReleaseGate.RequireVariable, value)).Required);
    }

    [Theory]
    [InlineData(null)]
    [InlineData("")]
    [InlineData(" ")]
    public void NoBinarySkipsUnpromisedAndFailsPromised(string? value)
    {
        var skipped = Gate((AdjacentReleaseGate.BinariesVariable, value)).Decide();
        var failed = Gate((AdjacentReleaseGate.BinariesVariable, value), (AdjacentReleaseGate.RequireVariable, "1")).Decide();

        Assert.Empty(skipped.Binaries);
        Assert.False(skipped.Fails);
        Assert.Equal($"${AdjacentReleaseGate.BinariesVariable} names no released sysml-grpc binary", skipped.Reason);
        Assert.Empty(failed.Binaries);
        Assert.True(failed.Fails);
        Assert.Contains(AdjacentReleaseGate.RequireVariable, failed.Reason, StringComparison.Ordinal);
        Assert.Contains(skipped.Reason!, failed.Reason, StringComparison.Ordinal);
    }

    [Fact]
    public void OneAbsentBinaryWithholdsThemAll()
    {
        var present = Binary("v2");
        var absent = Path.Combine(directory, "v1", "sysml-grpc");
        var named = string.Join(Path.PathSeparator, present, absent);

        var skipped = Gate((AdjacentReleaseGate.BinariesVariable, named)).Decide();
        var failed = Gate((AdjacentReleaseGate.BinariesVariable, named), (AdjacentReleaseGate.RequireVariable, "1")).Decide();

        Assert.Empty(skipped.Binaries);
        Assert.False(skipped.Fails);
        Assert.Equal($"${AdjacentReleaseGate.BinariesVariable} names {absent}, which is not a file", skipped.Reason);
        Assert.Empty(failed.Binaries);
        Assert.True(failed.Fails);
    }

    [Fact]
    public void ConfiguredBinariesAreReturnedInOrderAsFullPaths()
    {
        var newest = Binary("v2");
        var older = Binary("v1");
        var named = string.Join(Path.PathSeparator, Path.GetRelativePath(Environment.CurrentDirectory, newest), string.Empty, $" {older} ");
        var gate = Gate((AdjacentReleaseGate.BinariesVariable, named), (AdjacentReleaseGate.RequireVariable, "1"));

        var decision = gate.Decide();

        Assert.Equal([newest, older], decision.Binaries);
        Assert.Null(decision.Reason);
        Assert.False(decision.Fails);
        Assert.Equal([newest, older], gate.RequireBinaries());
    }

    private string Binary(string release)
    {
        var path = Path.Combine(Directory.CreateDirectory(Path.Combine(directory, release)).FullName, "sysml-grpc");
        File.WriteAllBytes(path, []);
        return path;
    }

    private static AdjacentReleaseGate Gate(params (string Name, string? Value)[] variables)
    {
        var environment = new Dictionary<string, string?>(StringComparer.Ordinal);
        foreach (var (name, value) in variables)
        {
            environment[name] = value;
        }

        return new AdjacentReleaseGate(name => environment.GetValueOrDefault(name));
    }
}
