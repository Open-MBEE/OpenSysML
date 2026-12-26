#!/usr/bin/env python3
"""Reproducer for BC-10: native builds omit -trimpath and embed builder paths.

Run from the repository root:
    python3 review/repros/build-ci/bc10_trimpath.py

Builds ./cmd/sysml-lsp into a temporary directory (cleaned up), checks the
binary for the absolute checkout path, and inspects Makefile GO_BUILD and the
performance note. Exits 0 when builder paths are present.
"""
from __future__ import annotations

import os
import re
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    makefile = (ROOT / "Makefile").read_text().splitlines()
    go_build = next((l.strip() for l in makefile if l.startswith("GO_BUILD :=")), "")
    go_install = next((l.strip() for l in makefile if l.startswith("GO_INSTALL :=")), "")
    assert go_build and go_install
    if "-trimpath" in go_build or "-trimpath" in go_install:
        print("BC-10 NOT REPRODUCED (GO_BUILD/GO_INSTALL now use -trimpath)")
        return 1

    tmp_base = Path("/tmp/opencode")
    tmp_base.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=tmp_base) as tmp:
        binary = Path(tmp) / "sysml-lsp"
        env = os.environ.copy()
        env["CGO_ENABLED"] = "0"
        proc = subprocess.run(
            ["go", "build", "-o", str(binary), "./cmd/sysml-lsp"],
            cwd=ROOT,
            env=env,
            text=True,
            capture_output=True,
        )
        if proc.returncode != 0:
            print("BC-10 build failed:", proc.stderr, file=sys.stderr)
            return 2
        data = binary.read_bytes()

    root_bytes = str(ROOT).encode()
    count = data.count(root_bytes)
    if count == 0:
        print("BC-10 NOT REPRODUCED: built binary contains no absolute checkout path")
        return 1
    sample = re.findall(re.escape(root_bytes) + rb"/[A-Za-z0-9_./-]+", data)[:3]

    perf = ROOT / "docs/project/performance-release-0.10.1-vs-0.10.0.md"
    perf_lines = perf.read_text().splitlines()
    perf_no, perf_line = next(
        ((n, l.strip()) for n, l in enumerate(perf_lines, 1) if "-trimpath" in l),
        (0, ""),
    )

    print("BC-10 REPRODUCED: native build embeds absolute builder paths")
    print(f"  Makefile GO_BUILD: {go_build}  # no -trimpath")
    print(f"  Makefile GO_INSTALL: {go_install}  # no -trimpath")
    print(f"  Fresh binary contains the checkout path {ROOT} {count} time(s):")
    for item in sample:
        print(f"    {item.decode(errors='replace')}")
    if perf_no:
        print(f"  {perf.relative_to(ROOT)}:{perf_no}: {perf_line}")
    print("  Impact: release/Docker binaries are non-reproducible and disclose the build checkout path.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
