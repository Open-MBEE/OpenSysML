#!/usr/bin/env python3
"""Reproducer for BC-4: metamodel generation checks are not run on PRs.

Run from the repository root:
    python3 review/repros/build-ci/bc04_metamodel_ci.py

Deterministic static audit of PR workflow vs CircleCI. Exits 0 when the three
checks exist only outside the PR workflow.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
CHECKS = ("ontology-table-check", "python-metamodel-check", "dotnet-metamodel-check")


def main() -> int:
    pr_text = (ROOT / ".github/workflows/pr.yml").read_text()
    circle_lines = (ROOT / ".circleci/config.yml").read_text().splitlines()
    test_text = (ROOT / "tests/ontology/ontology_test.go").read_text()

    pr_hits = [name for name in CHECKS if re.search(rf"\b{re.escape(name)}\b", pr_text)]
    circle_hits = [
        (number, line.strip())
        for number, line in enumerate(circle_lines, start=1)
        if any(re.search(rf"\b{re.escape(name)}\b", line) for name in CHECKS)
    ]
    generates_python = any(token in test_text for token in ("_generated.py", "Generated.cs"))
    checks_pin = all(token in test_text for token in ("SourceTag", "SourceCommit", "pilot-pin.sh"))

    if pr_hits:
        print(f"BC-4 NOT REPRODUCED (PR workflow now mentions: {', '.join(pr_hits)})")
        return 1
    if not circle_hits:
        print("BC-4 NOT REPRODUCED (CircleCI no longer runs the checks either)")
        return 1

    print("BC-4 REPRODUCED: metamodel generation checks run only post-merge in CircleCI")
    print("  .github/workflows/pr.yml matches for checks: none")
    print("  CircleCI matches (go-gates):")
    for number, line in circle_hits:
        print(f"    .circleci/config.yml:{number}: {line}")
    print(f"  tests/ontology/ontology_test.go checks SourceTag/SourceCommit against pilot-pin.sh: {checks_pin}")
    print(f"  tests/ontology/ontology_test.go checks generated Python/.NET files: {generates_python}")
    print("  Impact: stale ontology table or generated Python/.NET metamodel can merge via PR/queue.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
