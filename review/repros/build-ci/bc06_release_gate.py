#!/usr/bin/env python3
"""Reproducer for BC-6: release gate accepts a release with only the small bundle.

Run from the repository root:
    python3 review/repros/build-ci/bc06_release_gate.py

Two deterministic checks:
1. Static: CircleCI moves all assets into dist/release and uploads them in one
   `ghr` invocation, so the bundle is not uploaded in a separate final step.
2. Behavioral simulation: a fake `gh` presents only SHA256SUMS.txt.bundle; the
   real scripts/wait-for-release-gate.sh exits 0 as if the release were complete.
Exits 0 when both observations reproduce.
"""
from __future__ import annotations

import os
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    gate = (ROOT / "scripts/wait-for-release-gate.sh").read_text()
    assert "grep -qx 'SHA256SUMS.txt.bundle'" in gate
    assert "sha256sum" not in gate and "opensysml-" not in gate

    circle = (ROOT / ".circleci/config.yml").read_text().splitlines()
    ghr_lines = [(n, l.strip()) for n, l in enumerate(circle, 1) if re_search_ghr(l)]
    if len(ghr_lines) != 1:
        print(f"BC-6 NOT REPRODUCED? expected one ghr invocation, found {len(ghr_lines)}")
        return 1
    ghr_no, ghr_line = ghr_lines[0]
    assert "dist/release/" in circle[ghr_no] or any(
        "dist/release/" in line for line in circle[ghr_no - 1:ghr_no + 8]
    )

    tmp_base = Path("/tmp/opencode")
    tmp_base.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=tmp_base) as tmp:
        tmp_path = Path(tmp)
        sha = "a" * 40
        fake_gh = tmp_path / "gh"
        fake_gh.write_text(
            "#!/bin/sh\n"
            "case \"$1 $2\" in\n"
            "  'release view') printf 'SHA256SUMS.txt.bundle\\n'; exit 0 ;;\n"
            f"  'api repos/'*) printf '%s\\n' '{sha}'; exit 0 ;;\n"
            "  *) printf 'unexpected gh args: %s\\n' \"$*\" >&2; exit 1 ;;\n"
            "esac\n"
        )
        fake_gh.chmod(fake_gh.stat().st_mode | stat.S_IXUSR)
        env = os.environ.copy()
        env.update({
            "PATH": f"{tmp_path}:{env.get('PATH', '')}",
            "GH_REPO": "Example/Repo",
            "RELEASE_GATE_TIMEOUT": "5",
        })
        run = subprocess.run(
            ["bash", "scripts/wait-for-release-gate.sh", "v1.2.3", sha],
            cwd=ROOT,
            env=env,
            text=True,
            capture_output=True,
            timeout=10,
        )
    if run.returncode != 0:
        print("BC-6 NOT REPRODUCED: gate did not accept bundle-only release")
        print(run.stdout + run.stderr)
        return 1

    print("BC-6 REPRODUCED: release gate treats the bundle alone as a fully published release")
    print(f"  .circleci/config.yml:{ghr_no}: {ghr_line} ... dist/release/ (single ghr upload, no final bundle step)")
    print("  scripts/wait-for-release-gate.sh only checks for SHA256SUMS.txt.bundle and tag commit")
    print("  Simulated release assets: ['SHA256SUMS.txt.bundle'] (no wheel, sdist, or archives)")
    print(f"  wait-for-release-gate.sh exit status: {run.returncode}")
    print("  stdout:", run.stdout.strip())
    print("  Impact: release-pypi/release-windows can proceed before larger assets finish uploading.")
    print("  Note: upload-order race itself is inferred from ordering; not observed on live GitHub.")
    return 0


def re_search_ghr(line: str) -> bool:
    stripped = line.strip()
    return stripped.startswith("ghr -t ") and "ghr (" not in stripped


if __name__ == "__main__":
    sys.exit(main())
