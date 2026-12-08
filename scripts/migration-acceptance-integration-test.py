"""Check acceptance against reports produced by a real sysml binary."""

import argparse
import hashlib
import json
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

    def test_output_write_failure_can_leave_an_acceptable_report(self):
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
            self.assertTrue(report.exists())
            self.assertNotIn("migration acceptance:", result.stdout + result.stderr)
            self.assertEqual(self.check_report(report).returncode, 0)

    def test_failed_reuse_can_leave_an_acceptable_stale_report(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            source = directory / "source.xmi"
            source.write_text(MINIMAL)
            output, report = directory / "model.sysml", directory / "report.json"
            first = self.migrate_and_check(source, output, report)
            self.assertEqual(first.returncode, 0, first.stdout + first.stderr)
            original_model, original_report = output.read_bytes(), report.read_bytes()
            source.write_text("")
            second = self.migrate_and_check(source, output, report)
            self.assertEqual(second.returncode, 2, second.stdout + second.stderr)
            self.assertNotIn("migration acceptance:", second.stdout + second.stderr)
            self.assertEqual(output.read_bytes(), original_model)
            self.assertEqual(report.read_bytes(), original_report)
            self.assertEqual(self.check_report(report).returncode, 0)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sysml", required=True, type=Path, help="binary built from this branch")
    args = parser.parse_args()
    IntegrationTest.binary = args.sysml.resolve()
    if not IntegrationTest.binary.is_file():
        parser.error("--sysml must name an existing binary; integration tests cannot skip")
    unittest.main(argv=[sys.argv[0]])
