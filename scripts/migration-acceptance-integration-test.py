"""Check acceptance against reports produced by a real sysml binary."""

import argparse
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
CHECKER = ROOT / "scripts/migration-acceptance.py"
MINIMAL = '''<?xml version="1.0"?>
<xmi:XMI xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
 xmlns:uml="http://www.omg.org/spec/UML/20131001"
 xmlns:sysml="http://www.omg.org/spec/SysML/20150709/SysML">
 <uml:Model xmi:id="model" name="Example">
  <packagedElement xmi:type="uml:Class" xmi:id="vehicle" name="Vehicle"/>
 </uml:Model>
 <sysml:Block xmi:id="block" base_Class="vehicle"/>
</xmi:XMI>
'''
UNCLASSIFIED_INSTANCE = '''<?xml version="1.0"?>
<xmi:XMI xmlns:xmi="http://www.omg.org/spec/XMI/20131001"
 xmlns:uml="http://www.omg.org/spec/UML/20131001">
 <uml:InstanceSpecification xmi:id="instance" name="orphan"/>
</xmi:XMI>
'''


class IntegrationTest(unittest.TestCase):
    def check_report(self, path, *options):
        return subprocess.run([sys.executable, str(CHECKER), str(path), *options],
                              capture_output=True, text=True, check=False, timeout=120)

    def migrate_and_check(self, source, output, report):
        # The design note's two-command workflow, with paths passed as shell arguments.
        return subprocess.run(
            ["sh", "-c",
             '"$1" "$2" -migrate sysml -o "$3" -migration-report "$4" && '
             '"$5" "$6" "$4" --reject unmapped --reject approximated',
             "migration-acceptance-example", str(self.binary), str(source),
             str(output), str(report), sys.executable, str(CHECKER)],
            capture_output=True, text=True, check=False, timeout=120,
        )

    def fingerprints(self, directory):
        return {str(path.relative_to(directory)): hashlib.sha256(path.read_bytes()).hexdigest()
                for path in directory.rglob("*") if path.is_file()}

    def test_real_migrations_and_policies(self):
        for fixture in ("minimal", "vehicle"):
            for options in ([], ["-strict"], ["-portable"], ["-strict", "-portable"]):
                with self.subTest(fixture=fixture, options=options), tempfile.TemporaryDirectory() as tmp:
                    directory = Path(tmp)
                    source = directory / "source.xmi"
                    source.write_text(MINIMAL if fixture == "minimal" else
                                      (ROOT / "tests/migrate/testdata/xmi/vehicle.xmi").read_text())
                    output = directory / "model.sysml"
                    report = directory / "report.json"
                    migrated = subprocess.run(
                        [str(self.binary), str(source), "-migrate", "sysml", "-o", str(output),
                         "-migration-report", str(report), *options],
                        capture_output=True, text=True, check=False, timeout=120,
                    )
                    self.assertEqual(migrated.returncode, 0, migrated.stderr)
                    self.assertTrue(output.read_text().strip())
                    entries = json.loads(report.read_text())["entries"]
                    verdicts = {entry["verdict"] for entry in entries}
                    if fixture == "minimal":
                        self.assertNotIn("unmapped", verdicts)
                        self.assertNotIn("approximated", verdicts)
                    else:
                        self.assertIn("unmapped", verdicts)
                        self.assertIn("approximated", verdicts)
                    before = self.fingerprints(directory)
                    for rejected in (("unmapped",), ("unmapped", "approximated"), ("approximated",)):
                        flags = [arg for verdict in rejected for arg in ("--reject", verdict)]
                        result = self.check_report(report, *flags)
                        expected = 1 if verdicts.intersection(rejected) else 0
                        self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
                    self.assertEqual(before, self.fingerprints(directory))

    def test_unparseable_source_in_fresh_directory_leaves_no_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "invalid.xmi"
            source.write_text("not XMI")
            report = directory / "report.json"
            result = subprocess.run(
                [str(self.binary), str(source), "-migrate", "sysml", "-o",
                 str(directory / "model.sysml"), "-migration-report", str(report)],
                capture_output=True, text=True, check=False, timeout=120,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertFalse(report.exists())
            self.assertEqual(self.check_report(report).returncode, 2)

    def test_gated_workflow_propagates_acceptance_and_rejection(self):
        for fixture, expected in (("minimal", 0), ("vehicle", 1)):
            with self.subTest(fixture=fixture), tempfile.TemporaryDirectory(prefix="migration acceptance ") as tmp:
                directory = Path(tmp)
                source = directory / "source.xmi"
                source.write_text(MINIMAL if fixture == "minimal" else
                                  (ROOT / "tests/migrate/testdata/xmi/vehicle.xmi").read_text())
                output, report = directory / "model.sysml", directory / "report.json"
                result = self.migrate_and_check(source, output, report)
                self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
                self.assertTrue(output.exists())
                self.assertTrue(report.exists())
                decision = "accepted" if expected == 0 else "rejected"
                self.assertIn(f"migration acceptance: {decision}", result.stdout)

    def test_output_write_failure_leaves_no_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "source.xmi"
            source.write_text(MINIMAL)
            output = directory / "missing" / "model.sysml"
            report = directory / "report.json"
            result = self.migrate_and_check(source, output, report)
            self.assertEqual(result.returncode, 2, result.stdout + result.stderr)
            self.assertIn("cannot write", result.stderr)
            self.assertFalse(output.exists())
            self.assertFalse(report.exists())
            self.assertNotIn("migration acceptance:", result.stdout + result.stderr)
            self.assertEqual(self.check_report(report).returncode, 2)

    def test_failed_reuse_withdraws_the_earlier_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "source.xmi"
            source.write_text(MINIMAL)
            output, report = directory / "model.sysml", directory / "report.json"
            first = self.migrate_and_check(source, output, report)
            self.assertEqual(first.returncode, 0, first.stdout + first.stderr)
            original_model = output.read_bytes()
            source.write_text("")
            second = self.migrate_and_check(source, output, report)
            self.assertEqual(second.returncode, 2, second.stdout + second.stderr)
            self.assertNotIn("migration acceptance:", second.stdout + second.stderr)
            self.assertEqual(output.read_bytes(), original_model)
            self.assertFalse(report.exists())
            self.assertEqual(self.check_report(report).returncode, 2)

    def migrate(self, source, output, report, *options):
        return subprocess.run(
            [str(self.binary), str(source), "-migrate", "sysml", "-o", str(output),
             "-migration-report", str(report), *options],
            capture_output=True, text=True, check=False, timeout=120,
        )

    def test_report_is_versioned_and_bound_to_its_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "source.xmi"
            source.write_text(MINIMAL)
            output, report = directory / "model.sysml", directory / "report.json"
            self.assertEqual(self.migrate(source, output, report).returncode, 0)
            written = json.loads(report.read_text())
            self.assertEqual(written["formatVersion"], 1)
            self.assertEqual(written["output"]["sha256"], hashlib.sha256(output.read_bytes()).hexdigest())
            self.assertEqual(written["input"]["sha256"], hashlib.sha256(source.read_bytes()).hexdigest())
            bound = ("--model", str(output), "--source", str(source))
            result = self.check_report(report, *bound, "--validate-with", str(self.binary))
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn("-validate passed", result.stdout)

            # A report of another run, and a model edited after its run, are both refused.
            other_source = directory / "vehicle.xmi"
            other_source.write_text((ROOT / "tests/migrate/testdata/xmi/vehicle.xmi").read_text())
            other_output, other_report = directory / "vehicle.sysml", directory / "vehicle.json"
            self.assertEqual(self.migrate(other_source, other_output, other_report).returncode, 0)
            for mismatched in (("--model", str(other_output)), ("--source", str(other_source))):
                result = self.check_report(report, *mismatched)
                self.assertEqual(result.returncode, 2, result.stdout)
                self.assertIn("this report was written for", result.stderr)
            output.write_text(output.read_text() + "part def Added;\n")
            self.assertEqual(self.check_report(report, *bound).returncode, 2)
            self.assertEqual(self.check_report(report).returncode, 0)

            # A model the tool refuses is rejected, though its report is its own.
            broken, broken_report = directory / "broken.sysml", directory / "broken.json"
            broken.write_text("part x : Missing;\n")
            content = dict(written, output={"sha256": hashlib.sha256(broken.read_bytes()).hexdigest(),
                                            "bytes": broken.stat().st_size})
            broken_report.write_text(json.dumps(content))
            result = self.check_report(broken_report, "--model", str(broken), "--validate-with", str(self.binary))
            self.assertEqual(result.returncode, 1, result.stdout + result.stderr)
            self.assertIn("-validate exited", result.stdout)

    def test_layout_loss_of_a_real_export(self):
        fixtures = ROOT / "tests/migrate/testdata/xmi"
        for name, expected in (("control_nodes", 0), ("layout", 1)):
            with self.subTest(fixture=name), tempfile.TemporaryDirectory() as tmp:
                directory = Path(tmp)
                output, report = directory / "model.sysml", directory / "report.json"
                migrated = self.migrate(fixtures / f"{name}.xmi", output, report,
                                        "-layout", str(fixtures / f"{name}.layout.xml"))
                self.assertEqual(migrated.returncode, 0, migrated.stderr)
                self.assertIn("layout", json.loads(report.read_text()))
                flags = ("--reject", "skipped", "--model", str(output))
                self.assertEqual(self.check_report(report, *flags).returncode, 0)
                result = self.check_report(report, *flags, "--reject-layout-loss")
                self.assertEqual(result.returncode, expected, result.stdout + result.stderr)
                self.assertIn("layout loss: " + ("{" if expected else "none recorded"), result.stdout)

    def test_refused_report_path_leaves_the_earlier_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "source.xmi"
            source.write_text(MINIMAL)
            report = directory / "report.json"
            self.assertEqual(self.migrate(source, directory / "model.sysml", report).returncode, 0)
            earlier = report.read_bytes()
            source.write_text("")
            refused = self.migrate(source, report, report)
            self.assertEqual(refused.returncode, 2, refused.stderr)
            self.assertEqual(report.read_bytes(), earlier)
            # The earlier report still passes alone; bound to the input of the refused run it does not.
            self.assertEqual(self.check_report(report).returncode, 0)
            self.assertEqual(self.check_report(report, "--source", str(source)).returncode, 2)

    @unittest.skipIf(os.geteuid() == 0, "the superuser writes through a read-only directory")
    def test_failed_runs_in_a_read_only_directory_leave_a_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory, sidecars = Path(tmp), Path(tmp) / "sidecars"
            sidecars.mkdir()
            source = directory / "source.xmi"
            source.write_text(MINIMAL)
            output, report = directory / "model.sysml", sidecars / "report.json"
            self.assertEqual(self.migrate(source, output, report).returncode, 0)
            earlier = report.read_bytes()
            try:
                # The report cannot be removed, only emptied: the failed run leaves no JSON.
                sidecars.chmod(0o500)
                source.write_text("not XMI")
                self.assertEqual(self.migrate(source, output, report).returncode, 2)
                self.assertEqual(report.read_bytes(), b"")
                self.assertEqual(self.check_report(report).returncode, 2)

                # A run that fails after its report is written leaves a complete report.
                source.write_text(MINIMAL)
                failed = self.migrate(source, output, report, "-migration-results", "/dev/full")
                self.assertEqual(failed.returncode, 2, failed.stderr)
                self.assertEqual(self.check_report(report, "--model", str(output)).returncode, 0)

                # A report that can be neither removed nor emptied stays as the earlier run wrote it,
                # and is bound to that run's input, not to the failed one's.
                report.chmod(0o400)
                source.write_text("not XMI")
                self.assertEqual(self.migrate(source, output, report).returncode, 2)
                self.assertEqual(report.read_bytes(), earlier)
                self.assertEqual(self.check_report(report).returncode, 0)
                self.assertEqual(self.check_report(report, "--source", str(source)).returncode, 2)
            finally:
                sidecars.chmod(0o700)

    def test_partial_migration_leaves_a_report_that_is_refused(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "source.xmi"
            source.write_text(UNCLASSIFIED_INSTANCE)
            output, report = directory / "model.sysml", directory / "report.json"
            self.assertEqual(self.migrate(source, output, report).returncode, 3)
            verdicts = {entry["verdict"] for entry in json.loads(report.read_text())["entries"]}
            self.assertEqual(verdicts, {"unmapped"})
            result = self.check_report(report, "--model", str(output))
            self.assertEqual(result.returncode, 2)
            self.assertIn("no useful output established", result.stderr)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sysml", required=True, type=Path, help="binary built from this branch")
    args = parser.parse_args()
    IntegrationTest.binary = args.sysml.resolve()
    if not IntegrationTest.binary.is_file():
        parser.error("--sysml must name an existing binary; integration tests cannot skip")
    unittest.main(argv=[sys.argv[0]])
