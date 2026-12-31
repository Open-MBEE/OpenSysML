#!/usr/bin/env python3
"""Reproducer for BC-12: install.sh masks a failing --version pipeline.

Run from the repository root:
    python3 review/repros/build-ci/bc12_install_version_check.py

Checks the install.sh pipeline line, then replicates it under /bin/sh with a
fake binary that prints an error and exits 7. Under POSIX sh the pipeline status
is head's (0), and nightly skips the tag comparison. Exits 0 when the check
still reports success.
"""
from __future__ import annotations

import os
import re
import stat
import subprocess
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    install = (ROOT / "install.sh").read_text()
    lines = install.splitlines()
    match = re.search(
        r'reported=\$\("\$bin_dir/\$tool\$exe" --version 2>&1 \| head -n 1\) \|\|',
        install,
    )
    if not match:
        print("BC-12 NOT REPRODUCED (pipeline check pattern changed)")
        return 1
    line_no = install[:match.start()].count("\n") + 1
    check_line = lines[line_no - 1].strip()
    assert lines[0].strip() in ("#!/bin/sh", "#!/usr/bin/env sh")
    assert "pipefail" not in install

    tmp_base = Path("/tmp/opencode")
    tmp_base.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=tmp_base) as tmp:
        fake = Path(tmp) / "broken-tool"
        fake.write_text("#!/bin/sh\nprintf 'broken binary\\n' >&2\nexit 7\n")
        fake.chmod(fake.stat().st_mode | stat.S_IXUSR)
        script = r'''
set -eu
version=nightly
tag=nightly
reported=$("$1" --version 2>&1 | head -n 1) || { echo "WOULD_FAIL"; exit 9; }
if [ -n "$tag" ] && [ "$version" != nightly ]; then
  case " $reported " in
  *" $tag "*) ;;
  *) echo "WOULD_FAIL_MISMATCH"; exit 8 ;;
  esac
fi
printf 'check completed; reported=<%s>\n' "$reported"
'''
        proc = subprocess.run(
            ["/bin/sh", "-c", script, "sh", str(fake)],
            text=True,
            capture_output=True,
            env={"PATH": os.environ.get("PATH", "/usr/bin:/bin")},
        )

    if proc.returncode != 0 or "check completed; reported=<broken binary>" not in proc.stdout:
        print("BC-12 NOT REPRODUCED: replicated check failed as desired")
        print(proc.stdout + proc.stderr)
        return 1

    print("BC-12 REPRODUCED: failing binary is accepted by the post-install run check")
    print(f"  install.sh:{line_no}: {check_line}")
    print("  shebang is POSIX sh and the script does not enable pipefail")
    print("  Replicated with a fake binary that writes 'broken binary' and exits 7:")
    print(f"    shell exit status: {proc.returncode}")
    print(f"    output: {proc.stdout.strip()}")
    print("  Nightly (version=nightly) skips the tag comparison; the `|| fail` branch is unreachable.")
    print("  Impact: install succeeds with a binary that failed to execute.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
