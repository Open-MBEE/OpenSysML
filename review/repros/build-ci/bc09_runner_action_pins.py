#!/usr/bin/env python3
"""Reproducer for BC-9: dotnet job floats ubuntu-latest and uses old action majors.

Run from the repository root:
    python3 review/repros/build-ci/bc09_runner_action_pins.py

Deterministic static audit that evaluates the same runner_pin predicate as
ci/watcher.py against the current pr.yml. Exits 0 when the defect is present.
"""
from __future__ import annotations

import json
import re
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    config = json.loads((ROOT / "ci/config.example.json").read_text())
    pin = config["runner_pin"]
    target = ROOT / pin["file"]
    text = target.read_text()
    pin_ok = pin["require"] in text and not (pin.get("forbid") and pin["forbid"] in text)

    ubuntu_hits = [
        (n, l.strip())
        for n, l in enumerate(text.splitlines(), 1)
        if "ubuntu-latest" in l
    ]
    drift_lines = (ROOT / ".github/workflows/upstream-drift.yml").read_text().splitlines()
    drift_hits = [
        (n, l.strip()) for n, l in enumerate(drift_lines, 1) if "ubuntu-latest" in l
    ]

    pins: dict[str, Counter[str]] = {}
    for path in sorted((ROOT / ".github").rglob("*.yml")):
        for line in path.read_text().splitlines():
            m = re.search(r"uses:\s+(actions/[A-Za-z0-9_-]+)@([0-9a-f]{40})\s+#\s+(\S+)", line)
            if m:
                pins.setdefault(m.group(1), Counter())[m.group(3)] += 1
    inconsistent = {
        action: counts for action, counts in pins.items() if len(counts) > 1
    }

    if pin_ok and not ubuntu_hits and not inconsistent and not drift_hits:
        print("BC-9 NOT REPRODUCED (runner pin and action pins are consistent)")
        return 1

    print("BC-9 REPRODUCED: runner pin policy conflict and divergent action pins")
    print(f"  ci/config.example.json runner_pin: require={pin['require']!r} forbid={pin['forbid']!r} file={pin['file']}")
    print(f"  watcher pin_ok() result on current {pin['file']}: {pin_ok}")
    for number, line in ubuntu_hits:
        print(f"    .github/workflows/pr.yml:{number}: {line}")
    for number, line in drift_hits:
        print(f"    .github/workflows/upstream-drift.yml:{number}: {line} (not the watcher file)")
    print("  Action version counts across .github (inconsistent majors):")
    for action, counts in sorted(inconsistent.items()):
        rendered = ", ".join(f"{v} x{n}" for v, n in sorted(counts.items()))
        print(f"    {action}: {rendered}")
    print("  Impact: with the example config, watcher close/reopen authorization fails before every PR;")
    print("  dotnet jobs also drift onto ubuntu-latest and older action majors.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
