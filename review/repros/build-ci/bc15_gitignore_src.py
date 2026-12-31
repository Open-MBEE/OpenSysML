#!/usr/bin/env python3
"""Reproducer for BC-15: malformed .gitignore /src/ pattern is ineffective.

Run from the repository root:
    python3 review/repros/build-ci/bc15_gitignore_src.py

Runs git check-ignore --no-index (read-only) for src/foo.py and inspects the
line containing the inline comment. Exits 0 when /src/ is not ignored.
"""
from __future__ import annotations

import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    gitignore_lines = (ROOT / ".gitignore").read_text().splitlines()
    target_no, target_line = next(
        ((n, l) for n, l in enumerate(gitignore_lines, 1) if l.startswith("/src/")),
        (0, ""),
    )
    proc = subprocess.run(
        ["git", "check-ignore", "--no-index", "-q", "src/foo.py"],
        cwd=ROOT,
        text=True,
        capture_output=True,
    )
    if proc.returncode == 0:
        print("BC-15 NOT REPRODUCED: src/foo.py is now ignored")
        return 1

    print("BC-15 REPRODUCED: .gitignore /src/ entry does not ignore src/")
    print(f"  .gitignore:{target_no}: {target_line}")
    print("  git check-ignore --no-index -q src/foo.py")
    print(f"    exit status: {proc.returncode} (1 = not ignored)")
    print("  Git treats the trailing `# ...` as part of the pattern, so the rule never matches.")
    print("  Impact: a legacy /src/ directory would be untracked but not ignored.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
