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

    def test_failed_migration_does_not_produce_acceptable_report(self):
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


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--sysml", required=True, type=Path, help="binary built from this branch")
    args = parser.parse_args()
    IntegrationTest.binary = args.sysml.resolve()
    if not IntegrationTest.binary.is_file():
        parser.error("--sysml must name an existing binary; integration tests cannot skip")
    unittest.main(argv=[sys.argv[0]])
