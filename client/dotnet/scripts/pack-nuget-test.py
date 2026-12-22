#!/usr/bin/env python3
"""Tests for pack-nuget.py's checks, over stand-in binaries, manifests and packages."""

import hashlib
import importlib.util
import os
import tempfile
import unittest
import zipfile

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("pack_nuget", os.path.join(HERE, "pack-nuget.py"))
pack = importlib.util.module_from_spec(spec)
spec.loader.exec_module(pack)

VERSION = "1.2.3"
COMMIT = "0123456789abcdef0123456789abcdef01234567"


def nuspec(name, extra="", commit=COMMIT, icon=pack.ICON):
    icon_element = f"<icon>{icon}</icon>" if icon is not None else ""
    return (
        '<package xmlns="http://schemas.microsoft.com/packaging/2013/05/nuspec.xsd"><metadata>'
        f"<id>{name}</id><version>{VERSION}</version>"
        '<license type="expression">Apache-2.0</license><readme>README.md</readme>'
        f"{icon_element}"
        f'<repository type="git" url="https://github.com/Open-MBEE/OpenSysML" commit="{commit}" />'
        f"{extra}</metadata></package>"
    )


class PackTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = tmp.name
        self.release = os.path.join(self.root, "release")
        self.output = os.path.join(self.root, "out")
        os.makedirs(self.release)
        os.makedirs(self.output)
        lines = []
        for pair in pack.PLATFORMS:
            contents = f"binary for {pair}".encode()
            with open(os.path.join(self.release, pack.asset(pair)), "wb") as handle:
                handle.write(contents)
            lines.append(f"{hashlib.sha256(contents).hexdigest()}  {pack.asset(pair)}\n")
        self.manifest = os.path.join(self.release, "SHA256SUMS.txt")
        with open(self.manifest, "w", encoding="utf-8") as handle:
            handle.writelines(lines)
        self.binaries = pack.verified_binaries(self.release, self.manifest)
        with open(pack.ICON_PATH, "rb") as handle:
            self.icon = handle.read()

    def write(self, name, files, extra="", suffix="nupkg", commit=COMMIT, *, icon=pack.ICON, include_icon=True):
        path = os.path.join(self.output, f"{name}.{VERSION}.{suffix}")
        with zipfile.ZipFile(path, "w") as archive:
            archive.writestr(f"{name}.nuspec", nuspec(name, extra, commit, icon))
            archive.writestr("[Content_Types].xml", "")
            archive.writestr("_rels/.rels", "")
            if suffix == "nupkg" and include_icon and pack.ICON not in files:
                archive.writestr(pack.ICON, self.icon)
            for entry, contents in files.items():
                archive.writestr(entry, contents)
        return path

    def release_packages(self):
        """What `pack` writes for a release, as stand-ins."""
        pins = "".join(f'"{pack.asset(pair)}": "{digest}"' for pair, (_, digest) in self.binaries.items()).encode()
        for name in pack.LIBRARIES:
            dll = pins if name == pack.CLIENT else b""
            self.write(name, {"README.md": "", f"lib/net10.0/{name}.dll": dll, f"lib/net10.0/{name}.xml": ""})
        self.write(
            pack.GENERATOR,
            {"README.md": "", f"tools/net10.0/any/{pack.GENERATOR}.dll": ""},
            '<packageTypes><packageType name="DotnetTool" /></packageTypes>')
        for name in pack.PROJECTS:
            self.write(name, {}, suffix="snupkg")
        for pair, rid in pack.PLATFORMS.items():
            name = f"{pack.SERVICE}.{rid}"
            with open(self.binaries[pair][0], "rb") as handle:
                files = {"README.md": "", "LICENSE": "", f"runtimes/{rid}/native/{pack.binary_name(pair)}": handle.read()}
            if not pair.startswith("windows-"):
                files[f"buildTransitive/{name}.targets"] = pack.executable_targets(rid)
            self.write(name, files)
        dependencies = "".join(f'<dependency id="{pack.SERVICE}.{rid}" version="[{VERSION}]" />' for rid in pack.PLATFORMS.values())
        self.write(pack.SERVICE, {"README.md": ""}, f"<dependencies>{dependencies}</dependencies>")

    def refused(self, message):
        with self.assertRaises(pack.PackError) as raised:
            pack.check(self.output, VERSION, self.binaries)
        self.assertIn(message, str(raised.exception))

    def test_a_release_is_ten_packages_pushed_dependencies_first(self):
        ids = pack.package_ids()
        self.assertEqual(len(ids), 10)
        self.assertEqual(len(set(ids)), 10)
        self.assertLess(ids.index(pack.SERVICE + ".win-x64"), ids.index(pack.SERVICE))
        self.assertLess(ids.index(pack.CLIENT), ids.index(pack.WASM))
        self.assertLess(ids.index(pack.CLIENT), ids.index(pack.GENERATOR))

    def test_the_tag_must_name_the_declared_version(self):
        declared = pack.declared_version()
        self.assertEqual(pack.version_of("v" + declared), declared)
        for tag in ("v999.0.0", declared, "release-" + declared):
            with self.assertRaises(pack.PackError):
                pack.version_of(tag)

    def test_a_nights_tag_names_the_snapshot_of_the_core_it_is_given(self):
        self.assertEqual(pack.version_of("nightly-20261006-abc1234", "0.9.3"), "0.9.3-nightly.20261006.gabc1234")
        for tag, core in (
            ("nightly-20261006-abc1234", None), ("nightly-20261006-abc1234", "0.9"), ("nightly-20261006-abc1234", "0.9.3-rc.1"),
            ("nightly-20261006-abc1234", "0.9.03"), ("nightly", "0.9.3"), ("nightly-2026106-abc1234", "0.9.3"),
            ("nightly-20261006-ABC1234", "0.9.3"), ("nightly-20261006-", "0.9.3"), ("v" + pack.declared_version(), "0.9.3"),
        ):
            with self.assertRaises(pack.PackError, msg=f"{tag} {core}"):
                pack.version_of(tag, core)

    def test_a_package_version_names_the_release_its_client_starts(self):
        self.assertEqual(pack.release_of("0.9.3"), "v0.9.3")
        self.assertEqual(pack.release_of("0.9.0-rc.1"), "v0.9.0-rc.1")
        night = pack.version_of("nightly-20261006-abc1234", "0.9.3")
        self.assertEqual(pack.release_of(night), "nightly-20261006-abc1234")

    def test_a_binary_the_manifest_does_not_vouch_for_is_refused(self):
        tampered = os.path.join(self.release, pack.asset("linux-arm64"))
        with open(tampered, "ab") as handle:
            handle.write(b"!")
        with self.assertRaisesRegex(pack.PackError, "sysml-grpc-linux-arm64 has SHA-256"):
            pack.verified_binaries(self.release, self.manifest)

    def test_a_missing_or_unlisted_binary_is_refused(self):
        with open(self.manifest, "w", encoding="utf-8") as handle:
            handle.write("")
        with self.assertRaisesRegex(pack.PackError, "does not list sysml-grpc-linux-amd64"):
            pack.verified_binaries(self.release, self.manifest)
        os.remove(os.path.join(self.release, pack.asset("linux-amd64")))
        with self.assertRaisesRegex(pack.PackError, "holds no sysml-grpc-linux-amd64"):
            pack.verified_binaries(self.release, self.manifest)

    def test_a_whole_release_passes(self):
        self.release_packages()
        pack.check(self.output, VERSION, self.binaries)

    def test_a_missing_or_wrong_icon_declaration_is_refused(self):
        self.release_packages()
        for icon in (None, "", "other.png"):
            with self.subTest(icon=icon):
                self.write(pack.SERVICE, {"README.md": ""}, icon=icon)
                self.refused(f"does not declare {pack.ICON} as its icon")

    def test_a_missing_or_wrong_icon_file_is_refused(self):
        self.release_packages()
        self.write(pack.SERVICE, {"README.md": ""}, include_icon=False)
        self.refused(f"carries no {pack.ICON} at its root")
        self.write(pack.SERVICE, {"README.md": "", pack.ICON: b""})
        self.refused(f"carries {pack.ICON} that differs from the package icon source")

    def test_a_missing_or_stray_package_is_refused(self):
        self.release_packages()
        os.remove(os.path.join(self.output, f"{pack.SERVICE}.osx-arm64.{VERSION}.nupkg"))
        self.refused("not the release's")
        self.release_packages()
        self.write("OpenMBEE.OpenSysML.Tests", {"README.md": ""})
        self.refused("not the release's")

    def test_a_client_that_does_not_pin_its_own_release_is_refused(self):
        self.release_packages()
        self.write(pack.CLIENT, {"README.md": "", f"lib/net10.0/{pack.CLIENT}.dll": b"", f"lib/net10.0/{pack.CLIENT}.xml": ""})
        self.refused("does not pin sysml-grpc-linux-amd64")

    def test_a_service_package_must_carry_the_releases_bytes_and_nothing_else(self):
        self.release_packages()
        name = f"{pack.SERVICE}.linux-x64"
        files = {"README.md": "", "LICENSE": "", "runtimes/linux-x64/native/sysml-grpc": b"other", f"buildTransitive/{name}.targets": ""}
        self.write(name, files)
        self.refused("not the release's")
        files["runtimes/linux-x64/native/sysml-grpc"] = b"binary for linux-amd64"
        files["runtimes/linux-x64/native/extra"] = b""
        self.write(name, files)
        self.refused("holds")

    def test_a_unix_package_without_its_execute_target_is_refused(self):
        self.release_packages()
        self.write(f"{pack.SERVICE}.osx-x64", {"README.md": "", "LICENSE": "", "runtimes/osx-x64/native/sysml-grpc": b"binary for darwin-amd64"})
        self.refused("buildTransitive/OpenMBEE.OpenSysML.Service.osx-x64.targets")

    def test_the_aggregate_must_depend_on_exactly_the_five_at_its_own_version(self):
        self.release_packages()
        self.write(pack.SERVICE, {"README.md": ""}, f'<dependencies><dependency id="{pack.SERVICE}.linux-x64" version="{VERSION}" /></dependencies>')
        self.refused("depend on exactly")

    def test_a_library_without_a_source_link_commit_or_a_readme_is_refused(self):
        self.release_packages()
        name = pack.METAMODEL
        self.write(name, {"README.md": "", f"lib/net10.0/{name}.dll": "", f"lib/net10.0/{name}.xml": ""}, commit="")
        self.refused("records no commit")
        self.write(name, {f"lib/net10.0/{name}.dll": "", f"lib/net10.0/{name}.xml": ""})
        self.refused("carries no README.md")

    def test_each_unix_target_is_named_for_its_own_package(self):
        names = {pack.executable_targets(rid).split('Name="')[1].split('"')[0] for rid in pack.PLATFORMS.values()}
        self.assertEqual(len(names), len(pack.PLATFORMS))
        self.assertIn("runtimes/osx-arm64/native/sysml-grpc", pack.executable_targets("osx-arm64"))


if __name__ == "__main__":
    unittest.main()
