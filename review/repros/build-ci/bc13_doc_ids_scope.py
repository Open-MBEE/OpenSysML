#!/usr/bin/env python3
"""Reproducer for BC-13: check-doc-ids.py omits published docs trees.

Run from the repository root:
    python3 review/repros/build-ci/bc13_doc_ids_scope.py

Copies scripts/check-doc-ids.py into a temporary fixture tree, places an
internal work-item label in docs/clients/example.md (published but omitted from
READER_FACING), and runs the real checker. Then places the same text in
docs/guide/example.md to show the pattern itself works. Exits 0 when the first
file is silently accepted.
"""
from __future__ import annotations

import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    checker = ROOT / "scripts/check-doc-ids.py"
    text = checker.read_text()
    expected_omitted = [
        "docs/clients",
        "docs/cli.md",
        "docs/clients.md",
        "docs/community.md",
        "docs/documentation.md",
        "docs/downloads.md",
        "docs/manual",
    ]
    missing = [p for p in expected_omitted if f'"{p}"' not in text]
    if not missing:
        print("BC-13 NOT REPRODUCED (all published docs paths now listed in READER_FACING)")
        return 1

    tmp_base = Path("/tmp/opencode")
    tmp_base.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=tmp_base) as tmp:
        root = Path(tmp)
        (root / "scripts").mkdir()
        shutil.copy2(checker, root / "scripts/check-doc-ids.py")
        (root / "README.md").write_text("# clean README\n")
        bad_text = "This page mentions wave 12A, an internal label.\n"
        client_page = root / "docs/clients/example.md"
        client_page.parent.mkdir(parents=True)
        client_page.write_text(bad_text)

        first = subprocess.run(
            [sys.executable, "scripts/check-doc-ids.py"],
            cwd=root,
            text=True,
            capture_output=True,
        )
        guide_page = root / "docs/guide/example.md"
        guide_page.parent.mkdir(parents=True)
        guide_page.write_text(bad_text)
        second = subprocess.run(
            [sys.executable, "scripts/check-doc-ids.py"],
            cwd=root,
            text=True,
            capture_output=True,
        )

    if first.returncode != 0 or "wave 12A" in first.stdout:
        print("BC-13 NOT REPRODUCED: checker scanned docs/clients in fixture")
        print(first.stdout + first.stderr)
        return 1
    if second.returncode == 0:
        print("BC-13 fixture setup failed: checker did not catch docs/guide label")
        print(second.stdout + second.stderr)
        return 2

    print("BC-13 REPRODUCED: internal label in docs/clients/ is silently accepted")
    print(f"  scripts/check-doc-ids.py READER_FACING omits: {', '.join(missing)}")
    print("  Fixture run 1 (docs/clients/example.md contains 'wave 12A'):")
    print(f"    exit status: {first.returncode}")
    print(f"    output: {first.stdout.strip()}")
    print("  Fixture run 2 (same text moved to docs/guide/example.md):")
    print(f"    exit status: {second.returncode}")
    print(f"    output: {second.stdout.strip().splitlines()[0]}")
    print("  Impact: internal labels can be published in unchecked reader-facing pages.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
