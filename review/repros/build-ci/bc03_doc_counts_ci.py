#!/usr/bin/env python3
"""Reproducer for BC-3: committed doc-counts blocks have no CI freshness gate.

Run from the repository root:
    python3 review/repros/build-ci/bc03_doc_counts_ci.py

Deterministic static audit of CI workflow/config files. Exits 0 when no CI gate
invokes doc-counts -check.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def grep(path: Path, pattern: str) -> list[tuple[int, str]]:
    hits = []
    rx = re.compile(pattern)
    for number, line in enumerate(path.read_text().splitlines(), start=1):
        if rx.search(line):
            hits.append((number, line.strip()))
    return hits


def main() -> int:
    ci_files = sorted((ROOT / ".github/workflows").glob("*.yml"))
    ci_files += sorted((ROOT / ".github/actions").glob("*/action.yml"))
    ci_files.append(ROOT / ".circleci/config.yml")

    check_hits = []
    docs_counts_hits = []
    for path in ci_files:
        rel = path.relative_to(ROOT)
        for number, line in grep(path, r"go run .*cmd/doc-counts|doc-counts\s+-check"):
            if not line.lstrip().startswith("#"):
                check_hits.append(f"{rel}:{number}: {line}")
        for number, line in grep(path, r"make docs-counts"):
            if not line.lstrip().startswith("#"):
                docs_counts_hits.append(f"{rel}:{number}: {line}")

    pr = ROOT / ".github/workflows/pr.yml"
    pr_checks = grep(pr, r"validation-census|transformation-census|notation-census|check-doc-figures")
    figures = (ROOT / "scripts/check-doc-figures.py").read_text().splitlines()
    skip_generated = next(
        (i for i, line in enumerate(figures, 1) if "if generated:" in line and i > 60),
        None,
    )

    if check_hits:
        print("BC-3 NOT REPRODUCED (CI now invokes doc-counts -check):")
        for hit in check_hits:
            print(f"  {hit}")
        return 1

    print("BC-3 REPRODUCED: no PR or CircleCI job runs `doc-counts -check`")
    print("  matches for 'doc-counts -check' / 'cmd/doc-counts' in CI files: none")
    print("  only CI caller of `make docs-counts` (label-triggered rebaseline):")
    for hit in docs_counts_hits:
        print(f"    {hit}")
    print("  PR workflow census/doc checks (no doc-counts):")
    for number, line in pr_checks[:10]:
        print(f"    .github/workflows/pr.yml:{number}: {line}")
    print(f"  scripts/check-doc-figures.py skips doc-counts blocks at line {skip_generated}: `if generated: continue`")
    print("  Impact: a stale committed doc-counts block / analysis-libraries / census summary can merge.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
