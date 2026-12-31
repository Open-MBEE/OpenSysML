"""Exercise policy evaluation and the command process interface."""

import copy
import hashlib
import io
from contextlib import redirect_stderr, redirect_stdout
import runpy
import signal
import json
import os
import subprocess
import sys
import tempfile
import time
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

    def test_report_format_versions(self):
        for version, expected in ((None, 0), (1, 0), (2, 2), (0, 2), ("1", 2), (1.0, 2), (True, 2)):
            with self.subTest(version=version):
                report = self.report("mapped")
                if version is not None:
                    report["formatVersion"] = version
                result = self.run_report(report)
                self.assertEqual(result.returncode, expected, result.stderr)
                if expected:
                    self.assertIn("migration acceptance: report format version", result.stderr)
                    self.assertIn("is not supported", result.stderr)
        explicit_null = self.report("mapped")
        explicit_null["formatVersion"] = None
        self.assertEqual(self.run_report(explicit_null).returncode, 2)

    def bound(self, directory, model=b"part def A;\n", source=b"<xmi/>", files=None):
        """Write a model, its source and its files, and the versioned report bound to them."""
        def fingerprint(data):
            return {"sha256": hashlib.sha256(data).hexdigest(), "bytes": len(data)}
        (directory / "model.sysml").write_bytes(model)
        (directory / "source.xmi").write_bytes(source)
        report = self.report("mapped")
        report.update(formatVersion=1, input=fingerprint(source), output=fingerprint(model))
        if files:
            report["files"] = {}
            for name, data in files.items():
                (directory / name).parent.mkdir(parents=True, exist_ok=True)
                (directory / name).write_bytes(data)
                report["files"][name] = fingerprint(data)
        (directory / "report.json").write_text(json.dumps(report))
        return report

    def check(self, directory, *options):
        return subprocess.run([sys.executable, str(SCRIPT), str(directory / "report.json"), *options],
                              capture_output=True, text=True, check=False)

    def test_bound_report_accepts_only_its_own_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            model, source = str(directory / "model.sysml"), str(directory / "source.xmi")
            self.bound(directory, files={"images/a.png": b"png"})
            result = self.check(directory, "--model", model, "--source", source)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertIn("output: " + model, result.stdout)
            self.assertIn("input: " + source, result.stdout)
            for path, option, changed in (
                    (directory / "model.sysml", "--model", "is not the output this report was written for"),
                    (directory / "source.xmi", "--source", "is not the input this report was written for"),
                    (directory / "images/a.png", "--model", "is not the file this report was written for")):
                with self.subTest(path=path.name):
                    original = path.read_bytes()
                    path.write_bytes(original + b" ")
                    result = self.check(directory, "--model", model, "--source", source)
                    self.assertEqual(result.returncode, 2)
                    self.assertIn(changed, result.stderr)
                    self.assertEqual(result.stdout, "")
                    path.write_bytes(original)
            (directory / "images/a.png").unlink()
            self.assertEqual(self.check(directory, "--model", model).returncode, 2)
            # Without --model the files beside it are not read.
            self.assertEqual(self.check(directory, "--source", source).returncode, 0)

    def test_binding_follows_a_linked_model_and_refuses_a_pipe(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp) / "run"
            directory.mkdir()
            self.bound(directory, files={"images/a.png": b"png"})
            link = Path(tmp) / "linked.sysml"
            link.symlink_to(directory / "model.sysml")
            self.assertEqual(self.check(directory, "--model", str(link)).returncode, 0)
            pipe = Path(tmp) / "pipe"
            os.mkfifo(pipe)
            result = subprocess.run([sys.executable, str(SCRIPT), str(directory / "report.json"),
                                     "--model", str(pipe)], capture_output=True, text=True, check=False, timeout=30)
            self.assertEqual(result.returncode, 2)
            self.assertIn("is not a regular file", result.stderr)

    def test_binding_without_a_non_blocking_open(self):
        # Python on Windows has no os.O_NONBLOCK; the checker must not need it, nor wait on a pipe.
        without = ("import os, runpy, sys; del os.O_NONBLOCK; sys.argv = sys.argv[1:]; "
                   "runpy.run_path(sys.argv[0], run_name='__main__')")
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            self.bound(directory, files={"images/a.png": b"png"})
            pipe = directory / "pipe"
            os.mkfifo(pipe)

            def run(*args):
                return subprocess.run([sys.executable, "-c", without, str(SCRIPT), str(directory / "report.json"), *args],
                                      capture_output=True, text=True, check=False, timeout=30)
            accepted = run("--model", str(directory / "model.sysml"), "--source", str(directory / "source.xmi"))
            self.assertEqual(accepted.returncode, 0, accepted.stdout + accepted.stderr)
            (directory / "images" / "a.png").write_bytes(b"gif")
            self.assertEqual(run("--model", str(directory / "model.sysml")).returncode, 2)
            for option in ("--model", "--source"):
                for name in (str(pipe), "\\\\.\\pipe\\report", "\\\\?\\C:\\model.sysml", "NUL", "dir/com1.sysml"):
                    with self.subTest(option=option, name=name):
                        refused = run(option, name)
                        self.assertEqual(refused.returncode, 2, refused.stdout + refused.stderr)
                        self.assertIn("is not a regular file", refused.stderr)

    def test_unbound_report_cannot_be_bound(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            report = self.bound(directory)
            for field, option, name in (("output", "--model", "model.sysml"), ("input", "--source", "source.xmi")):
                with self.subTest(field=field):
                    unbound = {key: value for key, value in report.items() if key != field}
                    (directory / "report.json").write_text(json.dumps(unbound))
                    result = self.check(directory, option, str(directory / name))
                    self.assertEqual(result.returncode, 2)
                    self.assertIn(f"report records no {field} digest", result.stderr)
                    self.assertEqual(self.check(directory).returncode, 0)
            (directory / "report.json").write_text(json.dumps(report))
            self.assertEqual(self.check(directory, "--model", str(directory)).returncode, 2)
            self.assertEqual(self.check(directory, "--model", str(directory / "absent")).returncode, 2)

    def test_invalid_binding_fields_fail_closed(self):
        digest = {"sha256": "0" * 64, "bytes": 0}
        for field, value in (("output", "0" * 64), ("output", {"sha256": "0" * 64}),
                             ("input", {"sha256": "A" * 64, "bytes": 0}), ("input", {"sha256": "0" * 63, "bytes": 0}),
                             ("output", {"sha256": "0" * 64, "bytes": -1}), ("files", []),
                             ("files", {"../a.png": digest}), ("files", {"/a.png": digest}),
                             ("files", {"D:a.png": digest}), ("files", {"images/D:a.png": digest}),
                             ("files", {"C:/Windows/win.ini": digest}),
                             ("files", {"a\\b.png": digest}), ("files", {"": digest}), ("files", {"a.png": None})):
            with self.subTest(field=field, value=value):
                report = self.report("mapped")
                report[field] = value
                result = self.run_report(report)
                self.assertEqual(result.returncode, 2)
                self.assertNotIn("Traceback", result.stderr)

    def test_layout_loss_is_rejected_only_when_asked(self):
        report = self.report("mapped")
        self.assertIn("layout loss: the report has no layout summary",
                      self.run_report(report, "--reject-layout-loss").stdout)
        report["layout"] = {"diagrams": 2, "diagramsJoined": 2, "diagramsUnmatched": 0, "notesFreed": 3,
                            "viewsWithoutLayout": 1, "unsupported": {}}
        result = self.run_report(report, "--reject-layout-loss")
        self.assertEqual(result.returncode, 0, result.stderr)
        self.assertIn("layout loss: none recorded", result.stdout)
        report["layout"].update(diagramsUnmatched=1, routesDangling=2, unsupported={"fillColor": 1, "font": 2},
                                dropped={"TextBox": 1})
        self.assertEqual(self.run_report(report).returncode, 0)
        result = self.run_report(report, "--reject-layout-loss")
        self.assertEqual(result.returncode, 1)
        self.assertIn("migration acceptance: rejected", result.stdout)
        self.assertIn('layout loss: {"diagramsUnmatched": 1, "dropped": 1, "routesDangling": 2, "unsupported": 3}',
                      result.stdout)
        for layout in (None, [], {"malformed": "1"}, {"malformed": -1}, {"malformed": True},
                       {"unsupported": 1}, {"dropped": {"a": "1"}}):
            with self.subTest(layout=layout):
                report["layout"] = layout
                self.assertEqual(self.run_report(report).returncode, 2)

    @unittest.skipIf(not hasattr(os, "O_PATH") or os.geteuid() == 0, "needs a directory that can be searched but not read")
    def test_image_file_in_a_directory_that_can_only_be_searched_is_read(self):
        for searched in ("images", "."):
            with self.subTest(searched=searched), tempfile.TemporaryDirectory() as tmp:
                directory = Path(tmp) / "run"
                directory.mkdir()
                self.bound(directory, files={"images/a.png": b"png"})
                (directory / searched).chmod(0o111)
                try:
                    result = self.check(directory, "--model", str(directory / "model.sysml"))
                finally:
                    (directory / searched).chmod(0o755)
                self.assertEqual(result.returncode, 0, result.stderr)

    def test_file_where_an_image_directory_is_due_is_not_called_a_link(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp) / "run"
            directory.mkdir()
            self.bound(directory, files={"images/a.png": b"png"})
            (directory / "images/a.png").unlink()
            (directory / "images").rmdir()
            (directory / "images").write_bytes(b"png")
            result = self.check(directory, "--model", str(directory / "model.sysml"))
            self.assertEqual(result.returncode, 2)
            self.assertIn("Not a directory", result.stderr)
            self.assertNotIn("link", result.stderr)

    def test_image_file_reached_through_a_link_is_refused(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp) / "run"
            directory.mkdir()
            self.bound(directory, files={"images/a.png": b"png"})
            model = str(directory / "model.sysml")
            image = directory / "images/a.png"
            (Path(tmp) / "elsewhere").mkdir()
            (Path(tmp) / "elsewhere/a.png").write_bytes(b"png")
            (directory / "kept.png").write_bytes(b"png")
            (directory / "kept").mkdir()
            (directory / "kept/a.png").write_bytes(b"png")

            def linked_file(target):
                image.unlink()
                image.symlink_to(target)

            def linked_directory(target):
                images = directory / "images"
                if images.is_symlink():
                    images.unlink()
                else:
                    image.unlink()
                    images.rmdir()
                images.symlink_to(target)

            # Python on Windows opens nothing relative to a directory: the checker asks about each step instead.
            without = ("import os, runpy, sys; del os.O_NOFOLLOW; sys.argv = sys.argv[1:]; "
                       "runpy.run_path(sys.argv[0], run_name='__main__')")

            def check_without(*options):
                return subprocess.run([sys.executable, "-c", without, str(SCRIPT), str(directory / "report.json"),
                                       *options], capture_output=True, text=True, check=False, timeout=30)

            # Where the link leads does not matter: no link is followed, in the tree or out of it.
            for name, link, target in (
                    ("file outside", linked_file, Path(tmp) / "elsewhere/a.png"),
                    ("file inside", linked_file, directory / "kept.png"),
                    ("directory outside", linked_directory, Path(tmp) / "elsewhere"),
                    ("directory inside", linked_directory, directory / "kept")):
                link(target)
                for check in (self.check, lambda _, *options: check_without(*options)):
                    with self.subTest(link=name, relative=check == self.check):
                        result = check(directory, "--model", model)
                        self.assertEqual(result.returncode, 2)
                        named = directory / ("images/a.png" if name.startswith("file") else "images")
                        self.assertIn(f"is reached through a link, {named};", result.stderr)
                        self.assertEqual(result.stdout, "")
            # The model's own directory may be reached through a link: the files are read beside the model itself.
            (directory / "images").unlink()
            (directory / "images").mkdir()
            image.write_bytes(b"png")
            (Path(tmp) / "alias").symlink_to(directory)
            aliased = str(Path(tmp) / "alias/model.sysml")
            self.assertEqual(self.check(directory, "--model", aliased).returncode, 0)
            self.assertEqual(check_without("--model", aliased).returncode, 0)

    def test_step_that_becomes_a_link_after_it_is_asked_about_is_not_followed(self):
        open_beside = runpy.run_path(str(SCRIPT))["open_beside"]
        is_link, asked = open_beside.__globals__["is_link"], []

        # The first question about the link is answered as it was before the step was swapped for it.
        def before_the_swap(status):
            if is_link(status) and not asked:
                asked.append(status)
                return False
            return is_link(status)

        open_beside.__globals__["is_link"] = before_the_swap
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp) / "run"
            (directory / "images").mkdir(parents=True)
            (Path(tmp) / "elsewhere").mkdir()
            (Path(tmp) / "elsewhere/a.png").write_bytes(b"png")
            (directory / "images/a.png").symlink_to(Path(tmp) / "elsewhere/a.png")
            (directory / "linked").symlink_to(Path(tmp) / "elsewhere")
            for parts in (["images", "a.png"], ["linked", "a.png"]):
                asked.clear()
                beside = str(directory)
                with self.subTest(parts=parts), self.assertRaisesRegex(ValueError, "is reached through a link"):
                    open_beside(beside, parts)
                self.assertEqual(len(asked), 1)

    def test_validation_tool_is_stopped_with_an_interrupted_checker(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            self.bound(directory)
            tool = directory / "tool"
            tool.write_text(f'#!/bin/sh\necho $$ > "{directory}/pid"\nsleep 60\n')
            tool.chmod(0o755)
            checker = subprocess.Popen([sys.executable, str(SCRIPT), str(directory / "report.json"), "--model",
                                        str(directory / "model.sysml"), "--validate-with", str(tool)],
                                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            deadline = time.monotonic() + 20
            while not (directory / "pid").exists() or not (directory / "pid").read_text().strip():
                self.assertLess(time.monotonic(), deadline)
                time.sleep(0.05)
            pid = int((directory / "pid").read_text())
            checker.send_signal(signal.SIGINT)
            self.assertNotEqual(checker.wait(timeout=20), 0)
            # The tool is gone once the checker is: signal 0 only asks whether the process exists.
            with self.assertRaises(ProcessLookupError):
                os.kill(pid, 0)

    def test_validation_tool_that_stalls_is_stopped(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            self.bound(directory)
            model = str(directory / "model.sysml")
            tool = directory / "tool"
            # The tool's child outlives a kill of the tool alone.
            tool.write_text(f'#!/bin/sh\nsh -c \'sleep 5; touch "{directory}/survived"\' &\nsleep 60\n')
            tool.chmod(0o755)
            started = time.monotonic()
            result = subprocess.run([sys.executable, str(SCRIPT), str(directory / "report.json"), "--model", model,
                                     "--validate-with", str(tool), "--validate-timeout", "0.5"],
                                    capture_output=True, text=True, check=False, timeout=30)
            self.assertLess(time.monotonic() - started, 10)
            self.assertEqual(result.returncode, 2)
            self.assertIn("did not finish within 0.5 seconds", result.stderr)
            self.assertEqual(result.stdout, "")
            time.sleep(6)
            self.assertFalse((directory / "survived").exists())
            for bad in ("0", "-1", "nan", "inf", "soon"):
                with self.subTest(timeout=bad):
                    result = self.check(directory, "--model", model, "--validate-with", str(tool),
                                        f"--validate-timeout={bad}")
                    self.assertEqual(result.returncode, 2)
                    self.assertIn("--validate-timeout", result.stderr)

    def test_validation_tool_decides_and_must_run(self):
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            self.bound(directory)
            model = str(directory / "model.sysml")
            tool = directory / "tool"
            for status, expected, line in ((0, 0, "-validate passed"), (2, 1, "-validate exited 2")):
                with self.subTest(status=status):
                    tool.write_text(f'#!/bin/sh\n[ "$1" = -validate ] && [ "$2" = "{model}" ] || exit 9\nexit {status}\n')
                    tool.chmod(0o755)
                    result = self.check(directory, "--model", model, "--validate-with", str(tool))
                    self.assertEqual(result.returncode, expected, result.stderr)
                    self.assertIn(line, result.stdout)
            # A model named like an option is still passed as a file.
            (directory / "-help").write_bytes((directory / "model.sysml").read_bytes())
            tool.write_text('#!/bin/sh\ncase "$2" in /*-help) exit 0;; esac\nexit 9\n')
            dashed = subprocess.run([sys.executable, str(SCRIPT), "report.json", "--model=-help",
                                     "--validate-with", str(tool)], cwd=directory,
                                    capture_output=True, text=True, check=False)
            self.assertEqual(dashed.returncode, 0, dashed.stdout + dashed.stderr)
            result = self.check(directory, "--model", model, "--validate-with", str(directory / "absent"))
            self.assertEqual(result.returncode, 2)
            self.assertIn("migration acceptance:", result.stderr)
            # The tool is not run on a model the report does not account for.
            tool.write_text(f'#!/bin/sh\ntouch "{directory}/ran"\n')
            (directory / "model.sysml").write_bytes(b"other")
            self.assertEqual(self.check(directory, "--model", model, "--validate-with", str(tool)).returncode, 2)
            self.assertFalse((directory / "ran").exists())
            result = self.check(directory, "--validate-with", str(tool))
            self.assertEqual(result.returncode, 2)
            self.assertIn("--validate-with needs --model", result.stderr)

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
