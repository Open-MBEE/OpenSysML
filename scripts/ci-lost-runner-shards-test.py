#!/usr/bin/env python3
"""Tests for scripts/ci-lost-runner-shards.py. Run: python3 scripts/ci-lost-runner-shards-test.py"""

from __future__ import annotations

import contextlib
import importlib.util
import io
import pathlib
import unittest
import unittest.mock

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("ci_lost_runner_shards", HERE / "ci-lost-runner-shards.py")
lost = importlib.util.module_from_spec(spec)
assert spec.loader is not None
spec.loader.exec_module(lost)

LOST = {
    "annotation_level": "failure",
    "message": "The self-hosted runner lost communication with the server. Verify the machine is running.",
}
EXIT = {"annotation_level": "failure", "message": "Process completed with exit code 2."}


def step(name, conclusion="success", status="completed"):
    return {"name": name, "status": status, "conclusion": conclusion}


def job(name, conclusion="success", steps=None, status="completed", job_id=None):
    return {
        "id": job_id if job_id is not None else abs(hash(name)),
        "name": name,
        "status": status,
        "conclusion": conclusion,
        "runner_name": "queue_i-0",
        "steps": [step("Set up job")] if steps is None else steps,
    }


def died(name, job_id):
    """A job as GitHub reports it once its runner is gone: failed, the running step never concluded."""
    return job(name, "failure", [step("Set up job"), step("Run Go tests", None, "in_progress")], job_id=job_id)


def plan(jobs, notes):
    with contextlib.redirect_stderr(io.StringIO()):
        return lost.plan(jobs, lambda j: notes.get(j["id"], []))


class PlanTest(unittest.TestCase):
    def test_a_lost_runner_is_the_shard_to_retry(self):
        jobs = [job("Go queue tests (rest)"), died("Go queue tests (cli)", 7), job("Build")]
        self.assertEqual(plan(jobs, {7: [LOST]}), (True, ["cli"]))

    def test_a_runner_lost_before_any_step_is_reported(self):
        jobs = [job("Go queue tests (runtime-corpus)", "failure", [], job_id=7)]
        self.assertEqual(plan(jobs, {7: [LOST]}), (True, ["runtime-corpus"]))

    def test_every_lost_shard_is_named_in_job_order(self):
        jobs = [died("Go queue tests (grpc)", 1), died("Go queue tests (translate translate-structure)", 2)]
        self.assertEqual(plan(jobs, {1: [LOST], 2: [LOST]}), (True, ["grpc", "translate translate-structure"]))

    def test_all_shards_green_is_nothing_to_recover(self):
        self.assertEqual(plan([job("Go queue tests (rest)"), job("Go queue tests (cli)")], {}), (False, []))

    def test_a_failed_step_is_a_real_failure_even_with_the_annotation(self):
        failed = job("Go queue tests (cli)", "failure", [step("Run Go tests", "failure")], job_id=7)
        self.assertEqual(plan([failed], {7: [LOST, EXIT]}), (False, []))

    def test_a_real_failure_beside_a_lost_runner_retries_nothing(self):
        failed = job("Go queue tests (rest)", "failure", [step("Run Go tests", "failure")], job_id=1)
        self.assertEqual(plan([failed, died("Go queue tests (cli)", 2)], {1: [EXIT], 2: [LOST]}), (False, []))

    def test_a_failure_without_the_annotation_is_not_recovered(self):
        self.assertEqual(plan([died("Go queue tests (cli)", 7)], {7: []}), (False, []))
        self.assertEqual(plan([died("Go queue tests (cli)", 7)], {7: [EXIT]}), (False, []))
        warning = dict(LOST, annotation_level="warning")
        self.assertEqual(plan([died("Go queue tests (cli)", 7)], {7: [warning]}), (False, []))

    def test_a_cancelled_or_timed_out_shard_is_not_recovered(self):
        for conclusion in ("cancelled", "timed_out"):
            jobs = [job("Go queue tests (cli)", conclusion, [step("Run Go tests", "cancelled")], job_id=7)]
            self.assertEqual(plan(jobs, {7: [LOST]}), (False, []))

    def test_an_unfinished_shard_is_not_recovered(self):
        running = job("Go queue tests (cli)", None, status="in_progress", job_id=7)
        self.assertEqual(plan([running, died("Go queue tests (rest)", 8)], {8: [LOST]}), (False, []))

    def test_only_first_run_go_test_jobs_are_read(self):
        jobs = [
            died("Go queue tests (cli)", 1),
            job("Go queue tests (cli) retry", "failure", [step("Run Go tests", "failure")], job_id=2),
            job("Go static and integrity checks", "failure", [step("Lint", "failure")], job_id=3),
        ]
        self.assertEqual(plan(jobs, {1: [LOST]}), (True, ["cli"]))

    def test_the_other_tiers_names_are_read_too(self):
        jobs = [died("Go race tests (smt)", 1), died("Go tests (rest grpc)", 2)]
        self.assertEqual(plan(jobs, {1: [LOST], 2: [LOST]}), (True, ["smt", "rest grpc"]))

    def test_annotations_are_fetched_only_for_candidates(self):
        asked = []
        jobs = [
            job("Go queue tests (rest)", job_id=1),
            job("Go queue tests (cli)", "failure", [step("Run Go tests", "failure")], job_id=2),
        ]
        with contextlib.redirect_stderr(io.StringIO()):
            lost.plan(jobs, lambda j: asked.append(j["id"]) or [])
        self.assertEqual(asked, [])


class MainTest(unittest.TestCase):
    def run_main(self, answers):
        out = io.StringIO()
        with unittest.mock.patch.object(lost, "get_json", side_effect=lambda url: answers(url)):
            with contextlib.redirect_stdout(out), contextlib.redirect_stderr(io.StringIO()):
                code = lost.main(["--repo", "o/r", "--run-id", "5", "--attempt", "1"])
        return code, out.getvalue()

    def test_prints_the_outputs_from_the_attempts_jobs(self):
        urls = []

        def answers(url):
            urls.append(url)
            if "/check-runs/7/annotations" in url:
                return [LOST]
            return {"total_count": 2, "jobs": [job("Go queue tests (rest)", job_id=1), died("Go queue tests (cli)", 7)]}

        self.assertEqual(self.run_main(answers), (0, 'recoverable=true\nshards=["cli"]\n'))
        self.assertIn("/repos/o/r/actions/runs/5/attempts/1/jobs?", urls[0])

    def test_reads_every_page_of_jobs(self):
        def answers(url):
            if "/annotations" in url:
                return [LOST]
            if url.endswith("&page=1"):
                return {"total_count": 101, "jobs": [job(f"Build {n}", job_id=n) for n in range(100)]}
            return {"total_count": 101, "jobs": [died("Go queue tests (cli)", 200)]}

        self.assertEqual(self.run_main(answers), (0, 'recoverable=true\nshards=["cli"]\n'))

    def test_prints_not_recoverable_for_a_real_failure(self):
        failed = job("Go queue tests (cli)", "failure", [step("Run Go tests", "failure")], job_id=7)
        code, out = self.run_main(lambda url: {"total_count": 1, "jobs": [failed]})
        self.assertEqual((code, out), (0, "recoverable=false\nshards=[]\n"))

    def test_an_unreadable_answer_raises(self):
        def answers(url):
            raise OSError("rate limited")

        with self.assertRaises(OSError):
            self.run_main(answers)


if __name__ == "__main__":
    unittest.main()
