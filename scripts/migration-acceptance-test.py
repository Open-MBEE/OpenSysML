"""Exercise policy evaluation and the command process interface."""

import copy
import io
from contextlib import redirect_stderr, redirect_stdout
import runpy
import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

SCRIPT = Path(__file__).with_name("migration-acceptance.py")


class AcceptanceTest(unittest.TestCase):
    def run_report(self, report, *options):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "report.json"
            content = json.dumps(report)
            path.write_text(content)
            result = subprocess.run(
                [sys.executable, str(SCRIPT), str(path), *options],
                capture_output=True, text=True, check=False,
            )
            self.assertEqual(path.read_text(), content)
            return result

    def report(self, *verdicts):
        return {"entries": [
            {"id": str(index), "kind": "Class", "name": "Model::A", "verdict": verdict}
            for index, verdict in enumerate(verdicts)
        ]}

    def test_default_accepts_approximations_and_skips(self):
        result = self.run_report(self.report("mapped", "approximated", "skipped"))
        self.assertEqual(result.returncode, 0, result.stderr)

    def test_default_rejects_unmapped_and_identifies_entry(self):
        result = self.run_report(self.report("mapped", "unmapped"))
        self.assertEqual(result.returncode, 1)
        self.assertIn('"id": "1"', result.stdout)

    def test_team_selects_multiple_verdicts(self):
        result = self.run_report(self.report("approximated", "unmapped"),
                                 "--reject", "approximated", "--reject", "unmapped")
        self.assertEqual(result.returncode, 1)
        self.assertEqual(result.stdout.count('"id":'), 2)

    def test_selection_replaces_default(self):
        result = self.run_report(self.report("mapped", "unmapped"), "--reject", "skipped")
        self.assertEqual(result.returncode, 0)

    def test_no_useful_output_is_invalid(self):
        for verdicts in (("skipped",), ("unmapped",), ("unmapped", "skipped")):
            with self.subTest(verdicts=verdicts):
                result = self.run_report(self.report(*verdicts))
                self.assertEqual(result.returncode, 2)
                self.assertIn("no useful output", result.stderr)

    def test_evaluator_preserves_evidence_and_returns_policy(self):
        evaluate = runpy.run_path(str(SCRIPT))["evaluate"]
        report = self.report("mapped", "approximated", "unmapped")
        original = copy.deepcopy(report)
        permissive = evaluate(report, ["skipped"])
        strict = evaluate(report, ["approximated", "unmapped", "unmapped"])
        self.assertTrue(permissive["accepted"])
        self.assertFalse(strict["accepted"])
        self.assertEqual(strict["rejected"], ["approximated", "unmapped"])
        self.assertEqual(len(strict["violations"]), 2)
        self.assertEqual(report, original)
        strict["violations"][0]["verdict"] = "mapped"
        self.assertEqual(report, original)
        for policy in ([], ["mapped"], ["unknown"]):
            with self.subTest(policy=policy), self.assertRaises(ValueError):
                evaluate(report, policy)

    def test_command_entrypoint_reports_decisions(self):
        main = runpy.run_path(str(SCRIPT))["main"]
        cases = ((self.report("mapped"), 0),
                 (self.report("mapped", "unmapped"), 1), ({"entries": []}, 2))
        for report, expected in cases:
            with self.subTest(expected=expected), tempfile.TemporaryDirectory() as directory:
                path = Path(directory) / "report.json"
                path.write_text(json.dumps(report))
                stdout, stderr = io.StringIO(), io.StringIO()
                with redirect_stdout(stdout), redirect_stderr(stderr):
                    status = main([str(path), "--reject", "unmapped"])
                self.assertEqual(status, expected)
                if expected == 2:
                    self.assertIn("no entries", stderr.getvalue())
                else:
                    self.assertIn("reject verdicts: unmapped", stdout.getvalue())
                    self.assertEqual(stderr.getvalue(), "")

    def test_invalid_reports_fail_closed(self):
        evaluate = runpy.run_path(str(SCRIPT))["evaluate"]
        for report in ([], {}, {"entries": []}, {"entries": [None]},
                       self.report("future-verdict"), {"entries": [{"verdict": "mapped"}]}):
            with self.subTest(report=report):
                self.assertEqual(self.run_report(report).returncode, 2)
                with self.assertRaises(ValueError):
                    evaluate(report, ["unmapped"])

    def test_fields_outside_the_contract_are_ignored_and_kept(self):
        report = self.report("mapped", "unmapped")
        report.update(source="Model.xmi", layout={"diagrams": 1}, later={"added": True})
        report["entries"][1].update(target="Model::A", note="no counterpart", later=[1])
        result = self.run_report(report)
        self.assertEqual(result.returncode, 1)
        self.assertEqual(result.stderr, "")
        self.assertEqual(json.loads(result.stdout.splitlines()[-1]), report["entries"][1])
        for entry in report["entries"]:
            entry["verdict"] = "mapped"
        self.assertEqual(self.run_report(report).returncode, 0)

    def test_malformed_and_missing_report_files(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "report.json"
            for content in (None, '{"entries":', 'null', '\ufeff{}'):
                if content is not None:
                    path.write_text(content)
                result = subprocess.run([sys.executable, str(SCRIPT), str(path)],
                                        capture_output=True, text=True, check=False)
                self.assertEqual(result.returncode, 2)
                self.assertNotIn("Traceback", result.stderr)

    def test_only_a_regular_file_or_a_pipe_is_read(self):
        with tempfile.TemporaryDirectory() as directory:
            report = Path(directory) / "report.json"
            report.write_text(json.dumps(self.report("mapped")))
            link = Path(directory) / "link.json"
            link.symlink_to(report)
            accepted = subprocess.run([sys.executable, str(SCRIPT), str(link)],
                                      capture_output=True, text=True, check=False)
            self.assertEqual(accepted.returncode, 0, accepted.stderr)
            loop = Path(directory) / "loop.json"
            loop.symlink_to(loop)
            looped = subprocess.run([sys.executable, str(SCRIPT), str(loop)],
                                    capture_output=True, text=True, check=False)
            self.assertEqual(looped.returncode, 2)
            self.assertNotIn("Traceback", looped.stderr)
            for name in (directory, os.devnull):
                with self.subTest(name=name):
                    result = subprocess.run([sys.executable, str(SCRIPT), name],
                                            capture_output=True, text=True, check=False, timeout=30)
                    self.assertEqual(result.returncode, 2)
                    self.assertNotIn("Traceback", result.stderr)
            self.assertIn("is neither a regular file nor a pipe", result.stderr)
            piped = subprocess.run([sys.executable, str(SCRIPT), "/dev/stdin"], input=report.read_text(),
                                   capture_output=True, text=True, check=False, timeout=30)
            self.assertEqual(piped.returncode, 0, piped.stderr)
            fifo = Path(directory) / "fifo.json"
            os.mkfifo(fifo)
            reader = subprocess.Popen([sys.executable, str(SCRIPT), str(fifo)],
                                      stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
            fifo.write_text(report.read_text())
            _, errors = reader.communicate(timeout=30)
            self.assertEqual(reader.returncode, 0, errors)

    def test_each_policy_verdict_and_repeated_flags(self):
        for verdict in ("approximated", "unmapped", "skipped"):
            with self.subTest(verdict=verdict):
                result = self.run_report(self.report("mapped", verdict),
                                         "--reject", verdict, "--reject", verdict)
                self.assertEqual(result.returncode, 1)
                self.assertEqual(result.stdout.count('"id":'), 1)

    def test_invalid_option_is_an_error(self):
        self.assertEqual(self.run_report(self.report("mapped"), "--reject", "unknown").returncode, 2)


if __name__ == "__main__":
    unittest.main()
