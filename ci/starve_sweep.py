#!/usr/bin/env python3
"""While a merge-queue run waits for runners, cancel ordinary pull_request runs that would delay it and queue them for re-run.

Runs only while starve_cancel.json exists: that file is the maintainer's standing authorization for these cancels.
"""
import argparse
import datetime
import os
import sys
import time

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from throttle_common import GH, Config, heavy_job_started, priority, protected_run, utc_stamp  # noqa: E402

WAITING = ("queued", "waiting")
ACTIVE = ("queued", "in_progress", "waiting", "pending", "requested")
AUTH_RERUN = "auth_rerun.json"


class Sweeper:
    def __init__(self, cfg):
        self.cfg = cfg
        self.gh = GH(cfg, self.log)

    def log(self, msg):
        with open(self.cfg.file("watch.log"), "a") as f:
            f.write(f"{utc_stamp()} STARVE-SWEEP {msg}\n")

    def api(self, path):
        return self.gh.json(["api", path])

    def rank(self, e):
        """tiers.json order with stacks.json, then every other PR by age (PR number), as the watcher ranks them.
        A run with no PR ranks last."""
        return (float("inf"),) if e["pr"] is None else priority(self.cfg, e["pr"])

    @staticmethod
    def pr_of(r):
        return r["pull_requests"][0]["number"] if r.get("pull_requests") else None

    def label(self, r):
        n = self.pr_of(r)
        return f"#{n}" if n is not None else f"{r.get('event')} on {r.get('head_branch')}, no PR"

    def merge_group_runs(self):
        runs = {}
        for st in ACTIVE:
            for r in self.api(f"repos/{self.cfg.repo}/actions/runs?event=merge_group&status={st}&per_page=50")["workflow_runs"]:
                runs[r["id"]] = r
        return list(runs.values())

    def jobs(self, rid):
        return self.api(f"repos/{self.cfg.repo}/actions/runs/{rid}/jobs?per_page=100")["jobs"]

    def queue_state(self):
        """(waiting, starved, failing): a merge-group job is queued or waiting; such a job's run was created longer than
        the grace period ago (a job's own created_at is not used: downstream jobs are created late); the merge-group runs
        with a job concluded "failure" in one of its steps. A failing run's waiting jobs count for neither. A job that
        failed with no step concluded (its runner was lost) is not such a job: pr.yml runs that shard again."""
        waiting = starved = False
        failing = []
        now = datetime.datetime.now(datetime.timezone.utc)
        for r in self.merge_group_runs():
            jobs = self.jobs(r["id"])
            created = r.get("created_at")
            old = bool(created) and (now - datetime.datetime.fromisoformat(created.replace("Z", "+00:00"))).total_seconds() \
                >= self.cfg["starve_grace_seconds"]
            bad = [j for j in jobs if j.get("conclusion") == "failure"
                   and any(st.get("conclusion") not in (None, "success", "skipped") for st in j.get("steps") or [])]
            if bad:
                failing.append((r, bad[0].get("name")))
                continue
            own = self.cfg["own_runner_label_prefix"]
            held = [j for j in jobs if j["status"] in WAITING]
            shared = [j for j in held if not (own and any(label.startswith(own) for label in j.get("labels") or []))]
            # A queued run counts unless every job it has waiting is for the project's own runners.
            waiting = waiting or (r["status"] == "queued" and (bool(shared) or not held))
            # A run with no jobs at all has nothing waiting for a runner, so it is never starved.
            if shared:
                waiting = True
                starved = starved or old
        return waiting, starved, failing

    def cancel_failing_group(self, r, job):
        """The one exception to "a merge-group run is never cancelled": one of its jobs failed a step, so the group
        cannot merge and its remaining jobs only hold runners. The merge queue re-builds it; it is not queued for re-run."""
        done = self.gh(["run", "cancel", str(r["id"]), "-R", self.cfg.repo], ok_fail=True) is not None
        self.log(f"merge-group run {r['id']}: job {job!r} concluded failure; {'cancelled' if done else 'not cancelled'}")

    def closeness(self, jobs):
        """(no completed non-preflight, non-skipped job, unfinished jobs): lower is closer to finishing. Until a
        non-preflight job completes, the matrix may not have expanded, so the unfinished count understates the work left."""
        unexpanded = not any(j.get("name") not in self.cfg["preflight_jobs"] and j["status"] == "completed"
                             and j.get("conclusion") != "skipped" for j in jobs)
        return unexpanded, sum(1 for j in jobs if j["status"] != "completed")

    def cancel_and_queue(self, r, why):
        pr, repo = self.pr_of(r), self.cfg.repo
        done = self.gh(["run", "cancel", str(r["id"]), "-R", repo], ok_fail=True) is not None
        if pr is None:
            self.log(f"run {r['id']} ({self.label(r)}, {r['head_sha'][:10]}, {why}) "
                     f"{'cancelled; not queued for re-run (no PR)' if done else 'not cancelled'}")
            return
        if done:
            with self.cfg.locked(AUTH_RERUN):
                # One entry per PR and workflow: a PR's runs of other workflows keep theirs.
                key, head = (pr, r.get("name")), r["head_sha"][:10]
                old = self.cfg.read(AUTH_RERUN, [])
                todo = [e for e in old if (e["pr"], e.get("workflow")) != key]
                entry = {"pr": pr, "run": r["id"], "head": head, "workflow": r.get("name")}
                # A re-cancel of the same run and head keeps a full re-run full.
                if any(e.get("full") and (e["pr"], e.get("workflow"), e["run"], e["head"]) == (*key, r["id"], head) for e in old):
                    entry["full"] = True
                todo.append(entry)
                self.cfg.write(AUTH_RERUN, sorted(todo, key=self.rank))
        self.log(f"#{pr}: run {r['id']} ({r['head_sha'][:10]}, {why}) {'cancelled; queued for re-run under the cap' if done else 'not cancelled'}")

    def ordinary_runs(self):
        """(started, unstarted, cancelling) active ordinary runs, each started or unstarted one as (closeness, rank, run).
        Every workflow and event is a candidate except protected runs (protected_run). A run with no jobs uses no runner
        and GitHub refuses to retry it once cancelled; a run with a job concluded "cancelled" is already being cancelled.
        Neither is kept or cancelled."""
        repo = self.cfg.repo
        cand = {}
        for st in ACTIVE:
            for r in self.api(f"repos/{repo}/actions/runs?status={st}&per_page=100")["workflow_runs"]:
                cand[r["id"]] = r
        started, unstarted, cancelling = [], [], 0
        for r in cand.values():
            if protected_run(self.cfg, r.get("event"), r.get("head_branch")):
                continue
            jobs = self.jobs(r["id"])
            if not jobs or all(j["status"] == "completed" for j in jobs):
                continue
            if any(j.get("conclusion") == "cancelled" for j in jobs):
                cancelling += 1
                continue
            e = (self.closeness(jobs), self.rank({"pr": self.pr_of(r)}), r)
            (started if heavy_job_started(self.cfg, jobs) else unstarted).append(e)
        return started, unstarted, cancelling

    def idle_cap(self):
        """The configured cap, or the higher cap of wide_cap.json while the watcher keeps that file."""
        w = self.cfg.read("wide_cap.json")
        return max(self.cfg["cap"], int(w["cap"])) if w else self.cfg["cap"]

    def sweep(self):
        """One pass; any API error raises before anything more is cancelled."""
        waiting, starved, failing = self.queue_state()
        started, unstarted, cancelling = self.ordinary_runs()
        fails = "yes (%s)" % ", ".join(str(r["id"]) for r, _ in failing) if failing else "no"
        self.log(f"heartbeat: mq waiting={'yes' if waiting else 'no'} starved={'yes' if starved else 'no'} failing={fails}; "
                 f"ordinary runs: {len(started)} started, {len(unstarted)} unstarted, {cancelling} being cancelled")
        for r, job in failing:
            self.cancel_failing_group(r, job)
        if waiting:
            for _, _, r in unstarted:
                self.cancel_and_queue(r, "no job started")
            if starved and len(started) > 1:
                started.sort(key=lambda e: (e[0], e[1]))
                (_, unfinished), _, keep = started[0]
                self.log(f"merge group starved: keeping run {keep['id']} ({self.label(keep)}, {unfinished} job(s) unfinished)")
                for (_, unfinished), _, r in started[1:]:
                    self.cancel_and_queue(r, f"started, {unfinished} job(s) unfinished, merge group starved")
            return
        cap, active = self.idle_cap(), started + unstarted
        if len(active) <= cap:
            return
        # Tier, then started before unstarted (an unstarted run has not created its downstream jobs, so its unfinished
        # count is falsely low), then closest to finishing: the lowest tier goes first, then the run furthest from finishing.
        unstarted_ids = {r["id"] for _, _, r in unstarted}
        active.sort(key=lambda e: (e[1][0], e[2]["id"] in unstarted_ids, e[0], e[1]))
        kept = ", ".join(f"run {r['id']} ({self.label(r)})" for _, _, r in active[:cap]) or "none"
        self.log(f"over the cap with the merge queue idle: {len(active)} ordinary runs active, keeping {kept} (cap {cap})")
        for (_, unfinished), _, r in reversed(active[cap:]):
            self.cancel_and_queue(r, f"{unfinished} job(s) unfinished, over the cap of {cap} with the merge queue idle")


def main(argv=None):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("--config")
    ap.add_argument("--dry-run", action="store_true", help="log the cancels instead of sending them")
    ap.add_argument("--once", action="store_true", help="run one pass and exit")
    args = ap.parse_args(argv)
    cfg = Config(args.config, dry_run=args.dry_run)
    s = Sweeper(cfg)
    while cfg.exists("starve_cancel.json"):
        try:
            s.sweep()
        except Exception as ex:
            s.log(f"error, nothing more cancelled this pass: {ex}")
        if args.once:
            break
        time.sleep(60)
    else:
        s.log("starve_cancel.json absent; sweeper exiting")
    return 0


if __name__ == "__main__":
    sys.exit(main())
