#!/usr/bin/env python3
"""Packs the .NET client's NuGet packages for one release, and checks what it packed.

    python3 client/dotnet/scripts/pack-nuget.py pack --tag TAG [--core X.Y.Z] --binaries DIR --manifest SHA256SUMS.txt \
        --output DIR [--dotnet DOTNET]
    python3 client/dotnet/scripts/pack-nuget.py version --tag TAG [--core X.Y.Z]
    python3 client/dotnet/scripts/pack-nuget.py smoke --packages DIR --version X.Y.Z [--dotnet DOTNET]

TAG is a release's `vX.Y.Z`, whose packages take the declared Version, or a nightly snapshot's
`nightly-<yyyymmdd>-<commit>` with --core, the release the snapshot leads to: its packages are the
pre-release `<core>-nightly.<yyyymmdd>.g<commit>`, the version its npm packages carry.

`pack` writes ten packages of one version, the core's, to --output:

    OpenMBEE.OpenSysML                  the client library (with its .snupkg)
    OpenMBEE.OpenSysML.Wasm             the in-process engine over Wasmtime (with its .snupkg)
    OpenMBEE.OpenSysML.Metamodel        the metamodel library (with its .snupkg)
    OpenMBEE.OpenSysML.Generate         the typed-code generator, a .NET tool (with its .snupkg)
    OpenMBEE.OpenSysML.Service.<rid>    the release's sysml-grpc for one of the five platforms
    OpenMBEE.OpenSysML.Service          depends on all five

--binaries holds the release's five `sysml-grpc-<goos>-<goarch>[.exe]` assets and --manifest is
the release's checksum manifest, whose signature the caller has verified: a binary whose digest
is not the manifest's line for it is refused, so a package carries the release's bytes.

The client's copy of the release-digest table is stamped from the manifest first, in the working
copy only (pin_release_checksums.py --table, as every other packaged client is), so the packed
client pins its own release: that pin is what lets it start the binary a Service package put
beside the application. The script fails unless the packed assembly carries all five pins and
every package holds exactly the files it should, at the version the tag names.

`smoke` builds an application that references the packed client and Service packages and opens
a connection from it with nothing else to start: the release's version on its output proves the
client started the packaged binary. Neither command publishes anything; .github/workflows/release-nuget.yml pushes what it wrote.
"""

import argparse
import hashlib
import json
import os
import re
import subprocess
import sys
import tempfile
import xml.etree.ElementTree as ET
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
DOTNET_DIR = os.path.dirname(HERE)
REPO_ROOT = os.path.dirname(os.path.dirname(DOTNET_DIR))
PROPS = os.path.join(DOTNET_DIR, "Directory.Build.props")
TABLE = os.path.join(DOTNET_DIR, "src", "OpenMBEE.OpenSysML", "release-digests.json")
SERVICE_PROJECT = os.path.join(DOTNET_DIR, "packaging", "Service", "Service.csproj")
PIN_SCRIPT = os.path.join(REPO_ROOT, "client", "python", "scripts", "pin_release_checksums.py")
CHECK_VERSION = os.path.join(REPO_ROOT, "client", "python", "scripts", "check_version.py")
LICENSE = os.path.join(REPO_ROOT, "LICENSE")
REPOSITORY = "Open-MBEE/OpenSysML"
ICON = "icon.png"
ICON_PATH = os.path.join(DOTNET_DIR, "packaging", ICON)

CLIENT = "OpenMBEE.OpenSysML"
METAMODEL = "OpenMBEE.OpenSysML.Metamodel"
WASM = "OpenMBEE.OpenSysML.Wasm"
GENERATOR = "OpenMBEE.OpenSysML.Generate"
SERVICE = "OpenMBEE.OpenSysML.Service"
LIBRARIES = (CLIENT, METAMODEL, WASM)
PROJECTS = (CLIENT, METAMODEL, WASM, GENERATOR)

# Go's platform pair of each release asset, and the .NET runtime identifier its package is named for;
# ReleasePlatform.Rid in the client maps the same five.
PLATFORMS = {
    "linux-amd64": "linux-x64",
    "linux-arm64": "linux-arm64",
    "darwin-amd64": "osx-x64",
    "darwin-arm64": "osx-arm64",
    "windows-amd64": "win-x64",
}


class PackError(Exception):
    """What was asked for cannot be packed, or what was packed is not what a release publishes."""


def package_ids():
    """Every package a release publishes, in the order they are pushed: dependencies first."""
    return [f"{SERVICE}.{rid}" for rid in PLATFORMS.values()] + [SERVICE, METAMODEL, CLIENT, WASM, GENERATOR]


def asset(pair):
    return f"sysml-grpc-{pair}.exe" if pair.startswith("windows-") else f"sysml-grpc-{pair}"


def binary_name(pair):
    return "sysml-grpc.exe" if pair.startswith("windows-") else "sysml-grpc"


def declared_version(props=PROPS):
    found = ET.parse(props).getroot().findall("./PropertyGroup/Version")
    if len(found) != 1 or not (found[0].text or "").strip():
        raise PackError(f"{props} must declare exactly one Version")
    return found[0].text.strip()


SNAPSHOT_TAG = re.compile(r"nightly-(?P<date>[0-9]{8})-(?P<commit>[0-9a-f]+)")
SNAPSHOT_VERSION = re.compile(r"[0-9]+\.[0-9]+\.[0-9]+-nightly\.(?P<date>[0-9]{8})\.g(?P<commit>[0-9a-f]+)")
CORE = re.compile(r"(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)")


def release_of(version):
    """The release tag the client of a package version starts: ReleaseRequest.ReleaseOf in the client."""
    night = SNAPSHOT_VERSION.fullmatch(version)
    return f"nightly-{night['date']}-{night['commit']}" if night else "v" + version


def version_of(tag, core=None, props=PROPS):
    """The package version a tag names: for a release the declared Version, which the tag must name.

    check_version.py decides whether it does, since a pre-release tag spells the version another
    way (`v0.9.0-rc1` for `0.9.0-rc.1`); such a version is a NuGet pre-release as it stands.
    A night's tag names no version, so the caller gives the core its other packages were built at.
    """
    night = SNAPSHOT_TAG.fullmatch(tag)
    if night:
        if core is None or not CORE.fullmatch(core):
            raise PackError(f"snapshot {tag} needs --core, the <major>.<minor>.<patch> release it leads to, not {core!r}")
        return f"{core}-nightly.{night['date']}.g{night['commit']}"
    if core is not None:
        raise PackError(f"--core is a snapshot's; tag {tag} names its own version")
    checked = subprocess.run(
        [sys.executable, CHECK_VERSION, "--dotnet", "--tag", tag], cwd=REPO_ROOT, capture_output=True, text=True, check=False)
    if checked.returncode != 0:
        raise PackError(checked.stderr.strip() or f"tag {tag} does not name the declared version")
    return declared_version(props)


def read_manifest(path):
    digests = {}
    with open(path, encoding="utf-8") as handle:
        for line in handle:
            match = re.fullmatch(r"([0-9a-f]{64}) [ *](\S+)\n?", line)
            if match:
                digests[match.group(2)] = match.group(1)
    return digests


def sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as handle:
        for block in iter(lambda: handle.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def verified_binaries(directory, manifest):
    """The five release binaries by platform pair, each with the digest the manifest lists for it."""
    listed = read_manifest(manifest)
    binaries = {}
    for pair in PLATFORMS:
        name = asset(pair)
        path = os.path.join(directory, name)
        if not os.path.isfile(path):
            raise PackError(f"{directory} holds no {name}")
        if name not in listed:
            raise PackError(f"{manifest} does not list {name}; not packing a binary the release did not sign for")
        actual = sha256(path)
        if actual != listed[name]:
            raise PackError(f"{path} has SHA-256 {actual}, but {manifest} lists {listed[name]}")
        binaries[pair] = (path, actual)
    return binaries


def run(argv):
    print("+ " + " ".join(argv), flush=True)
    code = subprocess.run(argv, check=False, cwd=REPO_ROOT).returncode
    if code != 0:
        raise PackError(f"{os.path.basename(argv[0])} {argv[1]} exited with status {code}")


def stamp(tag, manifest, table=TABLE):
    run([sys.executable, PIN_SCRIPT, "--version", tag, "--from-manifest", manifest, "--table", table])


def executable_targets(rid):
    """The build target a Unix package carries: NuGet extracts its files without the execute bit."""
    name = "MarkOpenSysMLServiceExecutable_" + rid.replace("-", "_")
    return (
        "<Project>\n"
        f'  <Target Name="{name}" BeforeTargets="PrepareForBuild;PrepareForPublish" Condition="\'$(OS)\' != \'Windows_NT\'">\n'
        f'    <Exec Command="chmod +x &quot;$(MSBuildThisFileDirectory)../runtimes/{rid}/native/sysml-grpc&quot;" ContinueOnError="true" />\n'
        "  </Target>\n"
        "</Project>\n"
    )


def pack(dotnet, version, binaries, output):
    # A snapshot's version is no file's; a release's is stated too, so both are packed one way.
    stated = f"-p:Version={version}"
    for project in PROJECTS:
        run([dotnet, "pack", os.path.join(DOTNET_DIR, "src", project), "-c", "Release", "-warnaserror", "-o", output, "-p:ContinuousIntegrationBuild=true", stated])
    with tempfile.TemporaryDirectory() as scratch:
        for pair, rid in PLATFORMS.items():
            properties = [f"-p:ServiceRid={rid}", f"-p:ServiceBinary={binaries[pair][0]}", f"-p:ServiceName={binary_name(pair)}", f"-p:ServiceLicense={LICENSE}"]
            if not pair.startswith("windows-"):
                targets = os.path.join(scratch, f"{rid}.targets")
                with open(targets, "w", encoding="utf-8", newline="\n") as handle:
                    handle.write(executable_targets(rid))
                properties.append(f"-p:ServiceTargets={targets}")
            run([dotnet, "pack", SERVICE_PROJECT, "-c", "Release", "-o", output, f"-p:BaseIntermediateOutputPath={os.path.join(scratch, rid)}{os.sep}", stated, *properties])
        run([dotnet, "pack", SERVICE_PROJECT, "-c", "Release", "-o", output, f"-p:BaseIntermediateOutputPath={os.path.join(scratch, 'all')}{os.sep}", stated])


def _nuspec(archive, package):
    names = [name for name in archive.namelist() if name.endswith(".nuspec") and "/" not in name]
    if len(names) != 1:
        raise PackError(f"{package} holds {len(names)} nuspec files at its root")
    root = ET.fromstring(archive.read(names[0]))
    # The SDK and a hand-written nuspec name different schema versions; the elements are the same.
    for element in root.iter():
        element.tag = element.tag.rpartition("}")[2]
    metadata = root.find("metadata")
    if metadata is None:
        raise PackError(f"{package} has a nuspec without metadata")
    return metadata


def _payload(archive):
    """The files a package installs: everything but the container's own bookkeeping."""
    return sorted(
        name for name in archive.namelist()
        if not (name.startswith(("_rels/", "package/")) or name == "[Content_Types].xml" or (name.endswith(".nuspec") and "/" not in name))
    )


def _dependencies(metadata):
    return {(d.get("id"), d.get("version")) for d in metadata.iter("dependency")}


def check(output, version, binaries):
    """Fails unless --output holds exactly a release's packages, each with what it must carry."""
    expected = {f"{name}.{version}.nupkg" for name in package_ids()} | {f"{name}.{version}.snupkg" for name in PROJECTS}
    found = {name for name in os.listdir(output) if name.endswith(("nupkg",))}
    if found != expected:
        raise PackError(f"{output} holds {sorted(found)}, not the release's {sorted(expected)}")

    with open(ICON_PATH, "rb") as handle:
        icon = handle.read()
    for name in package_ids():
        package = os.path.join(output, f"{name}.{version}.nupkg")
        with zipfile.ZipFile(package) as archive:
            metadata = _nuspec(archive, package)
            declared = tuple((metadata.findtext(tag) or "").strip() for tag in ("id", "version"))
            if declared != (name, version):
                raise PackError(f"{package} declares {' '.join(declared)}, not {name} {version}")
            license_ = metadata.find("license")
            if license_ is None or license_.get("type") != "expression" or license_.text != "Apache-2.0":
                raise PackError(f"{package} does not declare the Apache-2.0 license expression")
            repository = metadata.find("repository")
            if repository is None or repository.get("url") != f"https://github.com/{REPOSITORY}":
                raise PackError(f"{package} does not name the repository")
            payload = _payload(archive)
            if metadata.findtext("readme") != "README.md" or "README.md" not in payload:
                raise PackError(f"{package} carries no README.md")
            if metadata.findtext("icon") != ICON:
                raise PackError(f"{package} does not declare {ICON} as its icon")
            if ICON not in payload:
                raise PackError(f"{package} carries no {ICON} at its root")
            if archive.read(ICON) != icon:
                raise PackError(f"{package} carries {ICON} that differs from the package icon source")
            _check_payload(archive, package, name, version, payload, metadata, binaries)

    with zipfile.ZipFile(os.path.join(output, f"{CLIENT}.{version}.nupkg")) as archive:
        assembly = archive.read(f"lib/net10.0/{CLIENT}.dll")
    for pair, (_, digest) in binaries.items():
        # The table is an embedded resource, so its JSON is in the assembly as it was written.
        if json.dumps(asset(pair)).encode() + b': "' + digest.encode() + b'"' not in assembly:
            raise PackError(f"the packed {CLIENT}.dll does not pin {asset(pair)} at {digest} for {release_of(version)}")


def _check_payload(archive, package, name, version, payload, metadata, binaries):
    if name in LIBRARIES:
        want = ["README.md", ICON, f"lib/net10.0/{name}.dll", f"lib/net10.0/{name}.xml"]
        if payload != want:
            raise PackError(f"{package} holds {payload}, not {want}")
        if repository_commit(metadata) is None:
            raise PackError(f"{package} records no commit for Source Link")
        return
    if name == GENERATOR:
        if not any(entry.endswith(f"/{GENERATOR}.dll") and entry.startswith("tools/net10.0/any/") for entry in payload):
            raise PackError(f"{package} is not a .NET tool: no tools/net10.0/any/{GENERATOR}.dll")
        types = [t.get("name") for t in metadata.iter("packageType")]
        if types != ["DotnetTool"]:
            raise PackError(f"{package} has package types {types}, not DotnetTool")
        return
    if name == SERVICE:
        want_dependencies = {(f"{SERVICE}.{rid}", f"[{version}]") for rid in PLATFORMS.values()}
        if payload != ["README.md", ICON] or _dependencies(metadata) != want_dependencies:
            raise PackError(f"{package} must hold only its README and icon and depend on exactly {sorted(want_dependencies)}")
        return
    pair = next(pair for pair, rid in PLATFORMS.items() if name == f"{SERVICE}.{rid}")
    rid = PLATFORMS[pair]
    entry = f"runtimes/{rid}/native/{binary_name(pair)}"
    want = ["LICENSE", "README.md", ICON, entry]
    if not pair.startswith("windows-"):
        want.insert(2, f"buildTransitive/{name}.targets")
    if payload != sorted(want):
        raise PackError(f"{package} holds {payload}, not {sorted(want)}")
    actual = hashlib.sha256(archive.read(entry)).hexdigest()
    if actual != binaries[pair][1]:
        raise PackError(f"{package} carries a {entry} with SHA-256 {actual}, not the release's {binaries[pair][1]}")
    if _dependencies(metadata):
        raise PackError(f"{package} declares dependencies")


def repository_commit(metadata):
    repository = metadata.find("repository")
    commit = None if repository is None else repository.get("commit")
    return commit if commit and re.fullmatch(r"[0-9a-f]{40}", commit) else None


CONSUMER_PROJECT = """<Project Sdk="Microsoft.NET.Sdk">
  <PropertyGroup>
    <OutputType>Exe</OutputType>
    <TargetFramework>net10.0</TargetFramework>
    <NoWarn>OSML0001</NoWarn>
  </PropertyGroup>
  <ItemGroup>
    <PackageReference Include="{client}" Version="[{version}]" />
    <PackageReference Include="{service}" Version="[{version}]" />
  </ItemGroup>
</Project>
"""

CONSUMER_PROGRAM = """using System;
using OpenMBEE.OpenSysML;

await using var connection = await Connection.OpenAsync();
Console.WriteLine(connection.ServerInfo.Version);
"""

CONSUMER_SOURCES = """<configuration>
  <packageSources>
    <clear />
    <add key="packed" value="{packages}" />
    <add key="nuget.org" value="https://api.nuget.org/v3/index.json" />
  </packageSources>
  <packageSourceMapping>
    <packageSource key="packed"><package pattern="OpenMBEE.*" /></packageSource>
    <packageSource key="nuget.org"><package pattern="*" /></packageSource>
  </packageSourceMapping>
</configuration>
"""


def smoke(dotnet, packages, version):
    """Builds an application on the packed client and service packages and opens a connection from it.

    With an empty home, no sysml-grpc on PATH, no binary or release named and every proxy pointed at a
    closed port, the only service the client can start is the one the Service package put beside the
    application, so the release's version on standard output proves the packages work together as
    installed. The generator is installed as a tool from its package and asked for its usage.
    """
    host = os.path.abspath(dotnet) if os.sep in dotnet else dotnet
    with tempfile.TemporaryDirectory() as scratch:
        project = os.path.join(scratch, "consumer")
        home = os.path.join(scratch, "home")
        os.makedirs(project)
        os.makedirs(home)
        for name, text in (
            ("consumer.csproj", CONSUMER_PROJECT.format(client=CLIENT, service=SERVICE, version=version)),
            ("Program.cs", CONSUMER_PROGRAM),
            ("nuget.config", CONSUMER_SOURCES.format(packages=packages)),
        ):
            with open(os.path.join(project, name), "w", encoding="utf-8") as handle:
                handle.write(text)
        environ = dict(os.environ, NUGET_PACKAGES=os.path.join(scratch, "packages"))
        _run_in(project, [host, "build", "-c", "Release", "-o", os.path.join(scratch, "out")], environ)

        isolated = {k: v for k, v in environ.items() if not k.startswith("OPENSYSML_")}
        isolated.update(HOME=home, USERPROFILE=home, HTTPS_PROXY="http://127.0.0.1:9", HTTP_PROXY="http://127.0.0.1:9", NO_PROXY="")
        ran = subprocess.run(
            [host, os.path.join(scratch, "out", "consumer.dll")], cwd=home, env=isolated, capture_output=True, text=True, timeout=300, check=False)
        if ran.returncode != 0 or ran.stdout.strip() != release_of(version):
            raise PackError(
                f"the packed client did not start the packaged sysml-grpc {release_of(version)}: exit {ran.returncode}, "
                f"stdout {ran.stdout.strip()!r}, stderr {ran.stderr.strip()!r}")
        if os.path.exists(os.path.join(home, ".opensysml")):
            raise PackError("the packed client installed into ~/.opensysml instead of starting the packaged binary")
        print(f"the packed client started the packaged sysml-grpc {ran.stdout.strip()}")

        tools = os.path.join(scratch, "tools")
        _run_in(project, [host, "tool", "install", GENERATOR, "--version", version, "--tool-path", tools, "--configfile", os.path.join(project, "nuget.config")], environ)
        _run_in(project, [os.path.join(tools, "opensysml-generate"), "--help"], environ)


def _run_in(directory, argv, environ):
    print("+ " + " ".join(argv), flush=True)
    code = subprocess.run(argv, check=False, cwd=directory, env=environ).returncode
    if code != 0:
        raise PackError(f"{os.path.basename(argv[0])} {argv[1]} exited with status {code}")


def main(argv=None):
    parser = argparse.ArgumentParser(description="Pack and check the .NET client's NuGet packages for a release.")
    commands = parser.add_subparsers(dest="command", required=True)
    pck = commands.add_parser("pack", help="stamp the pins, pack the ten packages and check them")
    pck.add_argument("--tag", required=True, help="the release tag, vX.Y.Z or a night's nightly-<yyyymmdd>-<commit>")
    pck.add_argument("--core", help="for a night's tag, the X.Y.Z release the snapshot leads to")
    pck.add_argument("--binaries", required=True, help="directory of the release's sysml-grpc-* assets")
    pck.add_argument("--manifest", required=True, help="the release's verified SHA256SUMS.txt")
    pck.add_argument("--output", required=True, help="empty directory the packages are written to")
    pck.add_argument("--dotnet", default="dotnet")
    ver = commands.add_parser("version", help="print the package version a release tag names")
    ver.add_argument("--tag", required=True)
    ver.add_argument("--core", help="for a night's tag, the X.Y.Z release the snapshot leads to")
    smk = commands.add_parser("smoke", help="run an application built on the packed packages")
    smk.add_argument("--packages", required=True, help="directory pack wrote")
    smk.add_argument("--version", required=True, help="the version packed")
    smk.add_argument("--dotnet", default="dotnet")
    args = parser.parse_args(argv)
    try:
        if args.command == "version":
            print(version_of(args.tag, args.core))
            return 0
        if args.command == "smoke":
            smoke(args.dotnet, os.path.abspath(args.packages), args.version)
            return 0
        output = os.path.abspath(args.output)
        version = version_of(args.tag, args.core)
        if release_of(version) != args.tag and SNAPSHOT_TAG.fullmatch(args.tag):
            raise PackError(f"the client of {version} would start {release_of(version)}, not the {args.tag} it is packed with")
        binaries = verified_binaries(os.path.abspath(args.binaries), os.path.abspath(args.manifest))
        os.makedirs(output, exist_ok=True)
        if os.listdir(output):
            raise PackError(f"{output} is not empty")
        stamp(args.tag, os.path.abspath(args.manifest))
        pack(args.dotnet, version, binaries, output)
        check(output, version, binaries)
    except PackError as error:
        print(f"pack-nuget: {error}", file=sys.stderr)
        return 1
    for name in sorted(os.listdir(output)):
        print(f"{sha256(os.path.join(output, name))}  {name}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
