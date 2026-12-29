#!/usr/bin/env python3
"""Reproducer for BC-5: proto-only changes skip non-Go stub-freshness checks.

Run from the repository root:
    python3 review/repros/build-ci/bc05_proto_changed_areas.py

Runs the real scripts/ci-changed-areas.sh for a synthetic api/proto/sysml.proto
change in quick, queue, and full tiers, without modifying the tree. Exits 0 when
quick and queue skip the client stub checks.
"""
from __future__ import annotations

import os
import re
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def areas(tier: str) -> dict[str, str]:
    env = os.environ.copy()
    env["CI_TIER"] = tier
    env.pop("CI_EVENT", None)
    env.pop("CI_FULL_LABEL", None)
    proc = subprocess.run(
        ["bash", "scripts/ci-changed-areas.sh", "HEAD", "HEAD"],
        cwd=ROOT,
        input="api/proto/sysml.proto\n",
        text=True,
        capture_output=True,
        env=env,
        check=True,
    )
    out = {}
    for line in proc.stdout.splitlines():
        if "=" in line:
            key, value = line.split("=", 1)
            out[key.strip()] = value.strip()
    return out


def main() -> int:
    quick = areas("quick")
    queue = areas("queue")
    full = areas("full")
    clients = ("node", "python", "rust", "dotnet")
    if any(quick[c] == "true" or queue[c] == "true" for c in clients):
        print("BC-5 NOT REPRODUCED (quick/queue now enable a client area for proto-only changes)")
        return 1

    pr_lines = (ROOT / ".github/workflows/pr.yml").read_text().splitlines()
    stubs = []
    for number, line in enumerate(pr_lines, start=1):
        if any(cmd in line for cmd in (
            "make proto-buf", "make proto-ts", "make python-proto",
            "proto-rust", "make proto-csharp",
        )):
            stubs.append((number, line.strip()))

    print("BC-5 REPRODUCED: api/proto/sysml.proto alone skips client stub checks in quick/queue")
    for name, result in (("quick", quick), ("queue", queue), ("full", full)):
        print(f"  {name:5}: go={result.get('go')} docs={result.get('docs')} node={result.get('node')} "
              f"python={result.get('python')} rust={result.get('rust')} dotnet={result.get('dotnet')}")
    print("  Stub regeneration checks in .github/workflows/pr.yml:")
    for number, line in stubs:
        print(f"    line {number}: {line}")
    print("  Expected: quick has go only; queue has go+docs only; client stub diffs are skipped.")
    print("  Impact: stale TS/Python/Rust/C# stubs can land through the queue; only full tier catches them.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
