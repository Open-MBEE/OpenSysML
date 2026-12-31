#!/usr/bin/env python3
"""Reproducer for BC-11: SysIDE cache fast path ignores changed pins.

Run from the repository root:
    python3 review/repros/build-ci/bc11_syside_cache.py

Creates a temporary fake repository containing a copy of scripts/download-syside.sh
with an existing build/syside/ whose syside-pin.txt names an old version, then
invokes it with a different SYSIDE_TAG/SYSIDE_SPEC. No network or repo writes.
Exits 0 when the old build is accepted as current.
"""
from __future__ import annotations

import os
import shutil
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    source = ROOT / "scripts/download-syside.sh"
    text = source.read_text()
    lines = text.splitlines()
    clone_lines = [(n, l.strip()) for n, l in enumerate(lines, 1) if "git clone" in l]
    if not clone_lines or "rev-parse" in text or "--require" in text:
        print("BC-11 NOT REPRODUCED? clone/pin assertions changed")
        return 1

    tmp_base = Path("/tmp/opencode")
    tmp_base.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=tmp_base) as tmp:
        fake_root = Path(tmp)
        (fake_root / "scripts").mkdir()
        shutil.copy2(source, fake_root / "scripts/download-syside.sh")
        target = fake_root / "build/syside"
        target.mkdir(parents=True)
        launcher = target / "validate-syside"
        launcher.write_text("#!/bin/sh\nexit 0\n")
        launcher.chmod(launcher.stat().st_mode | stat.S_IXUSR)
        (target / "syside-pin.txt").write_text(
            "SYSIDE_VERSION=0.0.0\nSYSIDE_SPEC=1999-01\n"
        )
        (target / "sysml.library").mkdir()
        env = os.environ.copy()
        env["SYSIDE_TAG"] = "9.9.9"
        env["SYSIDE_SPEC"] = "2099-01"
        proc = subprocess.run(
            ["bash", str(fake_root / "scripts/download-syside.sh")],
            cwd=fake_root,
            env=env,
            text=True,
            capture_output=True,
            timeout=10,
        )
    if proc.returncode != 0 or "already built" not in proc.stdout:
        print("BC-11 NOT REPRODUCED: script did not accept stale cache")
        print(proc.stdout + proc.stderr)
        return 1

    print("BC-11 REPRODUCED: stale SysIDE build accepted despite a different requested pin")
    print("  stale stamp: SYSIDE_VERSION=0.0.0 SYSIDE_SPEC=1999-01")
    print("  requested env: SYSIDE_TAG=9.9.9 SYSIDE_SPEC=2099-01")
    print(f"  exit status: {proc.returncode}")
    print("  stdout:", proc.stdout.strip().replace("\n", " | "))
    print("  fast path condition checks only launcher/pin/library presence (lines 48-52)")
    print("  clone lines use mutable refs with no commit assertion:")
    for number, line in clone_lines:
        print(f"    scripts/download-syside.sh:{number}: {line}")
    print("  Impact: re-pinning on a machine with build/syside keeps the old tools; retargeted tags undetected.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
