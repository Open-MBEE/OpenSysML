using System;
using System.Collections.Frozen;
using System.Collections.Generic;
using System.Linq;
using System.Runtime.InteropServices;

namespace OpenMBEE.OpenSysML.Internal.Provisioning;

/// <summary>
/// The release asset of <c>sysml-grpc</c> built for a platform, named as the release pipeline names it, by Go's
/// <c>GOOS</c> and <c>GOARCH</c>: <c>sysml-grpc-linux-amd64</c>, <c>sysml-grpc-windows-amd64.exe</c>. A pair no
/// release publishes a binary for is refused by name rather than fetched as a 404.
/// </summary>
internal static class ReleasePlatform
{
    /// <summary>Every <c>goos-goarch</c> a release publishes a <c>sysml-grpc</c> binary for.</summary>
    internal static readonly FrozenSet<string> Published =
        FrozenSet.Create(StringComparer.Ordinal, "linux-amd64", "linux-arm64", "darwin-amd64", "darwin-arm64", "windows-amd64");

    /// <summary>Go's name for this operating system.</summary>
    internal static string HostGoos =>
        OperatingSystem.IsLinux() ? "linux"
        : OperatingSystem.IsMacOS() ? "darwin"
        : OperatingSystem.IsWindows() ? "windows"
        : OperatingSystem.IsFreeBSD() ? "freebsd"
        : OperatingSystem.IsAndroid() ? "android"
        : OperatingSystem.IsIOS() ? "ios"
        : OperatingSystem.IsBrowser() ? "js"
        : OperatingSystem.IsWasi() ? "wasip1"
        : "unknown";

    /// <summary>Go's name for this machine's architecture.</summary>
    internal static string HostGoarch => Goarch(RuntimeInformation.OSArchitecture);

    /// <summary>The asset a release publishes the binary for this machine under.</summary>
    /// <returns>The asset name.</returns>
    /// <exception cref="UnsupportedPlatformException">No release is built for this machine.</exception>
    internal static string HostAsset() => Asset(HostGoos, HostGoarch);

    /// <summary>The asset a release publishes the binary for a platform under.</summary>
    /// <param name="goos">Go's name for the operating system.</param>
    /// <param name="goarch">Go's name for the architecture.</param>
    /// <returns>The asset name, with <c>.exe</c> for Windows.</returns>
    /// <exception cref="UnsupportedPlatformException">No release is built for that pair.</exception>
    internal static string Asset(string goos, string goarch)
    {
        var pair = $"{goos}-{goarch}";
        if (!Published.Contains(pair))
        {
            throw new UnsupportedPlatformException(
                pair,
                $"No sysml-grpc release is published for {pair}; releases are built for {string.Join(", ", Published.Order(StringComparer.Ordinal))}.\n"
                + $"  fix: build one (make build-grpc) and name it with ConnectionOptions.BinaryPath or ${ConnectionOptions.BinaryVariable}, "
                + $"or name a running service with ConnectionOptions.Address or ${ConnectionOptions.ServiceVariable}.");
        }

        return goos == "windows" ? $"sysml-grpc-{pair}.exe" : $"sysml-grpc-{pair}";
    }

    /// <summary>
    /// The .NET runtime identifier the <c>OpenMBEE.OpenSysML.Service</c> package of this machine's binary is
    /// named for, <c>linux-x64</c> for <c>linux-amd64</c>; null when no release is built for this machine.
    /// </summary>
    internal static string? HostRid => Rid(HostGoos, HostGoarch);

    /// <summary>
    /// The platforms whose published binary this process can start, the machine's own first: an x64 process
    /// under emulation on an arm64 machine is published with the x64 binary beside it, and the machine runs both.
    /// </summary>
    /// <param name="goos">Go's name for the operating system.</param>
    /// <param name="machine">The machine's architecture.</param>
    /// <param name="process">The architecture this process runs as.</param>
    /// <returns>Each platform's runtime identifier and release asset; empty when no release is built for either.</returns>
    internal static IReadOnlyList<(string Rid, string Asset)> Runnable(string goos, Architecture machine, Architecture process)
    {
        var platforms = new List<(string Rid, string Asset)>();
        foreach (var goarch in machine == process ? (string[])[Goarch(machine)] : [Goarch(machine), Goarch(process)])
        {
            if (Rid(goos, goarch) is { } rid)
            {
                platforms.Add((rid, Asset(goos, goarch)));
            }
        }

        return platforms;
    }

    /// <summary>The .NET runtime identifier of a platform a release publishes a binary for.</summary>
    /// <param name="goos">Go's name for the operating system.</param>
    /// <param name="goarch">Go's name for the architecture.</param>
    /// <returns>The identifier, or null when no release is built for that pair.</returns>
    internal static string? Rid(string goos, string goarch)
    {
        if (!Published.Contains($"{goos}-{goarch}"))
        {
            return null;
        }

        var os = goos switch { "darwin" => "osx", "windows" => "win", _ => goos };
        return $"{os}-{(goarch == "amd64" ? "x64" : goarch)}";
    }

    /// <summary>Go's name for an architecture.</summary>
    /// <param name="architecture">The architecture.</param>
    /// <returns>Its <c>GOARCH</c>.</returns>
    internal static string Goarch(Architecture architecture) => architecture switch
    {
        Architecture.X64 => "amd64",
        Architecture.Arm64 => "arm64",
        Architecture.X86 => "386",
        Architecture.Arm or Architecture.Armv6 => "arm",
        Architecture.Wasm => "wasm",
        Architecture.S390x => "s390x",
        Architecture.LoongArch64 => "loong64",
        Architecture.Ppc64le => "ppc64le",
        Architecture.RiscV64 => "riscv64",
        _ => architecture.ToString().ToLowerInvariant(),
    };
}
