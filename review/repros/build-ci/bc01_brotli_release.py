#!/usr/bin/env python3
"""Reproducer for BC-1: CircleCI release omits the Brotli wasm assets.

Run from the repository root:
    python3 review/repros/build-ci/bc01_brotli_release.py

Exits 0 when the defect is reproduced (the assets are still omitted), 1 if fixed.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def find_line(lines: list[str], needle: str) -> tuple[int, str]:
    for number, line in enumerate(lines, start=1):
        if needle in line:
            return number, line.strip()
    raise AssertionError(f"missing expected line containing {needle!r}")


def main() -> int:
    circle_lines = (ROOT / ".circleci/config.yml").read_text().splitlines()
    move_no, move = find_line(circle_lines, "mv bin/wasm/release/sysml-wasm.wasm")
    sbom_no, sbom = next(
        ((n, l.strip()) for n, l in enumerate(circle_lines, 1)
         if "release-sbom.py" in l and "wasm/sysml-wasm.wasm" in l),
        (0, ""),
    )
    assert sbom_no, "wasm SBOM line not found"
    sums_no, sums = find_line(circle_lines, "(cd wasm && sha256sum sysml-wasm.wasm")
    prov_no, prov = find_line(circle_lines, "for artifact in opensysml-linux-amd64.tar.gz")
    npm_no, npm = find_line(circle_lines, "platform-packages -- --binaries ../../dist/grpc")

    node = (ROOT / "client/node/scripts/build-platform-packages.mjs").read_text()
    block = re.search(r"function buildWasmPackage\(args\) \{(.*?)\n\}", node, re.S)
    assert block, "buildWasmPackage source not found"
    assets_block = re.search(r"const assets = \[(.*?)\];", block.group(1), re.S)
    assert assets_block, "assets list not found"
    required = re.findall(r'"([^"]+)"', assets_block.group(1))
    required_br = {"sysml-wasm.wasm.br", "sysml-prod.wasm.br"}
    assert required_br <= set(required), f"Node package no longer requires .br: {required}"

    makefile = (ROOT / "Makefile").read_text()
    make_writes_br = all(
        f"sysml-{name}.wasm.br" in makefile
        for name in ("wasm", "prod")
    )
    nightly = (ROOT / "scripts/build-release-artifacts.sh").read_text()
    nightly_includes_br = all(
        f"sysml-{name}.wasm.br" in nightly
        for name in ("wasm", "prod")
    )

    checks = {
        "move": ".br" not in move,
        "manifest": ".br" not in sums,
        "sbom": ".br" not in sbom,
        "provenance": ".br" not in prov,
    }
    reproduced = make_writes_br and nightly_includes_br and all(checks.values())
    if not reproduced:
        print("BC-1 NOT REPRODUCED (CircleCI may now include both .br assets)")
        return 1

    print("BC-1 REPRODUCED: CircleCI tag releases omit the Brotli wasm assets")
    print(f"  .circleci/config.yml:{move_no}: {move}")
    print(f"  .circleci/config.yml:{sums_no}: {sums}")
    print(f"  .circleci/config.yml:{sbom_no}: {sbom}")
    print(f"  .circleci/config.yml:{prov_no}: {prov}")
    print(f"  .circleci/config.yml:{npm_no}: {npm}")
    print(f"  Node buildWasmPackage requires all {len(required)} assets: {', '.join(required)}")
    print("  Missing from CircleCI wasm release assets: sysml-wasm.wasm.br, sysml-prod.wasm.br")
    print("  Expected publish-npm failure: buildWasmPackage calls fail() on a missing required asset")
    print("    e.g. '.../dist/wasm/sysml-wasm.wasm.br is missing; run the release build first'")
    return 0


if __name__ == "__main__":
    sys.exit(main())
