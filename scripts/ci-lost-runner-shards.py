#!/usr/bin/env python3
"""Name the Go shards of a workflow run that failed only because their runner was lost.

A runner that dies under a job (a reclaimed spot instance, a dropped network) fails the job with no failed
step and the annotation "The self-hosted runner lost communication with the server". That says nothing about
the commit, so .github/workflows/pr.yml runs such shards once more (go-tests-retry) before `Build and test`
decides. This script reads the run's Go test jobs and answers on stdout, in $GITHUB_OUTPUT form:

    recoverable=true|false
    shards=<JSON array of matrix shard names>

recoverable is true only when at least one Go test job failed and every one that did not succeed is such a
loss; shards is then their matrix values. One job that failed a step, was cancelled, timed out or carries no
such annotation makes the answer false with no shards: the build is red whatever a retry would say. A failure
to read the evidence exits non-zero, which the workflow treats as not recoverable.

    python3 scripts/ci-lost-runner-shards.py --repo <owner/name> --run-id <id> --attempt <n>

Environment:
    GH_TOKEN/GITHUB_TOKEN   needs actions: read and checks: read on the repository.
"""

from __future__ import annotations

import argparse
import json
import os
import re
import sys
import urllib.parse
import urllib.request

GITHUB_API = "https://api.github.com"
# The Go test job's name per tier (.github/workflows/pr.yml, go-tests); the retry job's name does not match.
GO_JOB = re.compile(r"Go (?:race |queue )?tests \((.+)\)")
LOST_RUNNER = re.compile(r"runner lost communication with the server")
PASSED = ("success", "skipped")


def log(message: str) -> None:
    print(message, file=sys.stderr, flush=True)


def get_json(url: str):
    headers = {"Accept": "application/vnd.github+json", "User-Agent": "ci-lost-runner-shards"}
    token = os.environ.get("GH_TOKEN") or os.environ.get("GITHUB_TOKEN")
    if token:
        headers["Authorization"] = f"Bearer {token}"
    request = urllib.request.Request(url, headers=headers)
    with urllib.request.urlopen(request, timeout=30) as response:
        return json.load(response)


def run_jobs(repo: str, run_id: str, attempt: str) -> list[dict]:
    jobs: list[dict] = []
    for page in range(1, 11):
        query = urllib.parse.urlencode({"per_page": "100", "page": str(page)})
        answer = get_json(f"{GITHUB_API}/repos/{repo}/actions/runs/{run_id}/attempts/{attempt}/jobs?{query}")
        batch = answer["jobs"]
        jobs.extend(batch)
        if len(jobs) >= answer["total_count"] or not batch:
            break
    return jobs


def job_annotations(repo: str, job_id: int) -> list[dict]:
    return get_json(f"{GITHUB_API}/repos/{repo}/check-runs/{job_id}/annotations?per_page=100")


def lost_runner(job: dict, annotations) -> bool:
    """Whether the job failed for a lost runner; annotations(job) is fetched only when its steps allow that."""
    if job.get("conclusion") != "failure":
        return False
    if any(step.get("conclusion") not in (None, *PASSED) for step in job.get("steps") or []):
        return False
    return any(
        note.get("annotation_level") == "failure" and LOST_RUNNER.search(note.get("message") or "")
        for note in annotations(job)
    )


def plan(jobs: list[dict], annotations) -> tuple[bool, list[str]]:
    """Whether the Go test jobs failed only on lost runners, and the shards to run again."""
    shards: list[str] = []
    recoverable = True
    for job in jobs:
        match = GO_JOB.fullmatch(str(job.get("name", "")))
        if not match:
            continue
        if job.get("status") == "completed" and job.get("conclusion") in PASSED:
            continue
        if job.get("status") == "completed" and lost_runner(job, annotations):
            log(f"lost runner: {job['name']} on {job.get('runner_name')}")
            shards.append(match.group(1))
        else:
            log(f"not a lost runner: {job['name']} is {job.get('status')}/{job.get('conclusion')}")
            recoverable = False
    if not recoverable or not shards:
        return False, []
    return True, shards


def main(argv: list[str]) -> int:
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--repo", required=True)
    parser.add_argument("--run-id", required=True)
    parser.add_argument("--attempt", required=True)
    args = parser.parse_args(argv)
    jobs = run_jobs(args.repo, args.run_id, args.attempt)
    recoverable, shards = plan(jobs, lambda job: job_annotations(args.repo, job["id"]))
    print(f"recoverable={'true' if recoverable else 'false'}")
    print(f"shards={json.dumps(shards, separators=(',', ':'))}")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
