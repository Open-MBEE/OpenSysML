#!/usr/bin/env python3
"""Reproducer for BC-2: privileged pull_request_target runs PR-head code.

Run from the repository root:
    python3 review/repros/build-ci/bc02_rebaseline_privileged.py

This is a deterministic static audit of the workflow; it never triggers Actions
or uses credentials. Exits 0 when the privilege hazard is present.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    path = ROOT / ".github/workflows/rebaseline.yml"
    text = path.read_text()
    lines = text.splitlines()

    assert "pull_request_target:" in text and "types: [labeled]" in text
    assert all(perm in text for perm in (
        "contents: write", "pull-requests: write", "statuses: write"
    ))
    assert "ref: ${{ github.event.pull_request.head.sha }}" in text
    assert "token: ${{ secrets.REBASELINE_TOKEN || github.token }}" in text
    assert "persist-credentials: false" not in text
    assert "github.event.pull_request.head.repo.full_name == github.repository" in text

    local_actions = sorted(set(re.findall(r"uses:\s*\./\.github/actions/([A-Za-z0-9_-]+)", text)))
    scripts = []
    for number, line in enumerate(lines, start=1):
        if "run:" in line:
            for match in re.finditer(r"(?:\./)?(scripts/[A-Za-z0-9_.-]+\.sh)", line):
                scripts.append((number, match.group(1)))
    script_names = {name for _, name in scripts}
    for expected in (
        "scripts/ci-install-buf.sh",
        "scripts/download-pilot-json-exporter.sh",
        "scripts/download-pssm-suite.sh",
    ):
        assert expected in script_names, f"expected PR-tree script execution missing: {expected}"

    repo_guard_line = next(i for i, l in enumerate(lines, 1) if "head.repo.full_name" in l)
    checkout_line = next(i for i, l in enumerate(lines, 1) if "uses: actions/checkout@" in l)
    token_line = next(i for i, l in enumerate(lines, 1) if "secrets.REBASELINE_TOKEN" in l)
    perm_start = next(i for i, l in enumerate(lines, 1) if "permissions:" in l and i > 50)

    print("BC-2 REPRODUCED: rebaseline workflow executes PR-head code with write credentials")
    print(f"  .github/workflows/rebaseline.yml:7: pull_request_target types: [labeled]")
    print(f"  .github/workflows/rebaseline.yml:{perm_start}-{perm_start + 3}: job permissions contents/PR/statuses: write")
    print(f"  .github/workflows/rebaseline.yml:{checkout_line}: checkout of github.event.pull_request.head.sha")
    print(f"  .github/workflows/rebaseline.yml:{token_line}: token = secrets.REBASELINE_TOKEN || github.token (persisted)")
    print(f"  .github/workflows/rebaseline.yml:{repo_guard_line}: only guard is same-repository head")
    print(f"  PR-tree composite actions executed: {', '.join(local_actions)}")
    print("  PR-tree scripts executed after checkout:")
    for number, name in scripts:
        print(f"    line {number}: {name}")
    print("  Impact: a same-repository branch author can alter these files; applying the label")
    print("  runs their code with write scopes and the persisted checkout token/secret.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
