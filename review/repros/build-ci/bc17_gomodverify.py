#!/usr/bin/env python3
"""Reproducer for BC-17: no CI gate runs `go mod verify`.

Run from the repository root:
    python3 review/repros/build-ci/bc17_gomodverify.py

Scans CI definitions and build files for `go mod verify` vs `go mod download`.
Deterministic static coverage-gap check; exits 0 when verify is absent.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    files = sorted((ROOT / ".github/workflows").glob("*.yml"))
    files += sorted((ROOT / ".github/actions").glob("*/action.yml"))
    files += [
        ROOT / ".circleci/config.yml",
        ROOT / "Makefile",
        ROOT / "Dockerfile",
    ]
    verify_hits = []
    download_hits = []
    rx_verify = re.compile(r"\bgo\s+(?:-C\s+\S+\s+)?mod\s+verify\b")
    rx_download = re.compile(r"\bgo\s+mod\s+download\b")
    for path in files:
        rel = path.relative_to(ROOT)
        for number, line in enumerate(path.read_text().splitlines(), 1):
            if rx_verify.search(line):
                verify_hits.append(f"{rel}:{number}: {line.strip()}")
            if rx_download.search(line):
                download_hits.append(f"{rel}:{number}: {line.strip()}")
    if verify_hits:
        print("BC-17 NOT REPRODUCED (CI now invokes go mod verify):")
        for hit in verify_hits:
            print(f"  {hit}")
        return 1

    print("BC-17 REPRODUCED: no CI or build file invokes `go mod verify`")
    print("  matches in .github/workflows, .github/actions, .circleci/config.yml, Makefile, Dockerfile: none")
    print("  matching `go mod download` commands instead:")
    for hit in download_hits:
        print(f"    {hit}")
    print("  Impact: module cache integrity is not explicitly verified as a static gate.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
