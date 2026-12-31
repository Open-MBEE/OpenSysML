#!/usr/bin/env python3
"""Reproducer for BC-14: wasm help/docs say seven commands while nine are built.

Run from the repository root:
    python3 review/repros/build-ci/bc14_wasm_command_count.py

Deterministic static parse of Makefile COMMANDS/WASM_COMMANDS and the wasm
reference page. Exits 0 when the documented list omits built commands.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    makefile = (ROOT / "Makefile").read_text()
    commands_match = re.search(r"^COMMANDS\s*:=\s*(.+)$", makefile, re.M)
    wasm_match = re.search(r"^WASM_COMMANDS\s*:=\s*\$\(COMMANDS\)\s*(.+)$", makefile, re.M)
    assert commands_match and wasm_match, "Makefile command variables not found"
    commands = commands_match.group(1).split()
    wasm_commands = commands + wasm_match.group(1).split()
    help_line = next(
        (l.strip() for l in makefile.splitlines() if l.strip().startswith("build-wasm:")),
        "",
    )

    docs = (ROOT / "docs/reference/wasm.md").read_text().splitlines()
    documented: list[str] = []
    for line in docs:
        m = re.search(r"bin/wasm/(?:wasip1|js)/\{([^}]+)\}\.wasm", line)
        if m:
            documented = [part.strip() for part in m.group(1).split(",")]
            break
    doc_seven = [l.strip() for l in docs if "seven commands" in l]
    missing = [cmd for cmd in wasm_commands if cmd not in documented]

    if not missing:
        print("BC-14 NOT REPRODUCED (documented wasm command list matches WASM_COMMANDS)")
        return 1

    print("BC-14 REPRODUCED: WASM help/docs list fewer commands than the build produces")
    print(f"  Makefile COMMANDS ({len(commands)}): {' '.join(commands)}")
    print(f"  Makefile WASM_COMMANDS expands to {len(wasm_commands)}: {' '.join(wasm_commands)}")
    if help_line:
        print(f"  Makefile help: {help_line}")
    print(f"  docs/reference/wasm.md documents {len(documented)}: {' '.join(documented)}")
    for line in doc_seven:
        print(f"  docs/reference/wasm.md: {line}")
    print(f"  Missing from docs: {', '.join(missing)}")
    print("  Impact: help/reference omit two commands that `make build-wasm` actually builds.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
