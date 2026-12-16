#!/usr/bin/env python3
"""Reproducer for BC-18: two fetch scripts allow HTTP redirects.

Run from the repository root:
    python3 review/repros/build-ci/bc18_curl_redirects.py

Deterministic static inspection of curl invocations vs scripts/fetch-https.sh.
No network access is needed because the missing flags are in the source.
Exits 0 when the two scripts lack --proto/--proto-redir constraints.
"""
from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def curl_lines(path: Path) -> list[tuple[int, str]]:
    out = []
    lines = path.read_text().splitlines()
    for number, line in enumerate(lines, 1):
        if "curl " in line and not line.lstrip().startswith("#"):
            out.append((number, line.strip()))
    return out


def main() -> int:
    targets = [
        ROOT / "scripts/download-omg-json-schema.sh",
        ROOT / "scripts/check-upstream-drift.sh",
    ]
    vulnerable = []
    for path in targets:
        for number, line in curl_lines(path):
            if "--proto '=https'" not in line or "--proto-redir '=https'" not in line:
                vulnerable.append((path.relative_to(ROOT), number, line))
    if not vulnerable:
        print("BC-18 NOT REPRODUCED (both fetch scripts now enforce HTTPS-only redirects)")
        return 1

    helper = curl_lines(ROOT / "scripts/fetch-https.sh")
    msi = curl_lines(ROOT / "scripts/build-msi.sh")
    print("BC-18 REPRODUCED: fetch scripts omit HTTPS-only redirect constraints")
    for rel, number, line in vulnerable:
        print(f"  {rel}:{number}: {line}")
        print("    missing: --proto '=https' --proto-redir '=https'")
    print("  contrast scripts/fetch-https.sh:")
    for number, line in helper:
        print(f"    scripts/fetch-https.sh:{number}: {line}")
    for number, line in msi:
        if "curl" in line:
            print(f"    scripts/build-msi.sh:{number}: {line}")
    print("  Impact: a remote redirect could downgrade to plain HTTP; schema is digest-checked,")
    print("  but the upstream-drift comparison is not integrity-checked.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
