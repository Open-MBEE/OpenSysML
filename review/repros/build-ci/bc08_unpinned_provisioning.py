#!/usr/bin/env python3
"""Reproducer for BC-8: provisioning scripts install unresolved transitive trees.

Run from the repository root:
    python3 review/repros/build-ci/bc08_unpinned_provisioning.py

Deterministic static audit. Network-dependent installs are not executed (they
would download mutable dependency trees and require Node/Python/npm); the
absence of hash-pinned/lockfile enforcement is directly checkable in the scripts.
Exits 0 when unpinned installs remain.
"""
from __future__ import annotations

import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def line_with(lines: list[str], needle: str) -> tuple[int, str]:
    for number, line in enumerate(lines, start=1):
        if needle in line:
            return number, line.strip()
    raise AssertionError(f"missing expected line containing {needle!r}")


def main() -> int:
    pdf_path = ROOT / "scripts/download-doc-pdf-toolchain.sh"
    pdf_text = pdf_path.read_text()
    pdf_lines = pdf_text.splitlines()
    weasy_no, weasy = line_with(pdf_lines, '"$venv/bin/pip" install')
    mermaid_pkg_no, mermaid_pkg = line_with(pdf_lines, '{"dependencies":{"@mermaid-js/mermaid-cli"')
    katex_pkg_no, katex_pkg = line_with(pdf_lines, '{"dependencies":{"katex"')
    npm_installs = [(n, l.strip()) for n, l in enumerate(pdf_lines, 1) if "npm install" in l]
    npm_ci = [(n, l.strip()) for n, l in enumerate(pdf_lines, 1) if "npm ci" in l]
    header_no, pdf_claim = line_with(pdf_lines, "pins each version so a PDF")

    sca_path = ROOT / "scripts/download-sca-tools.sh"
    sca_text = sca_path.read_text()
    sca_lines = sca_text.splitlines()
    sca_claim_no, sca_claim = line_with(sca_lines, "Every download is pinned")
    pip_no, pip_line = line_with(sca_lines, 'pip install --quiet --only-binary')
    fetch_lines = [(n, l.strip()) for n, l in enumerate(sca_lines, 1) if l.strip().startswith("fetch \"")]

    pr_lines = (ROOT / ".github/workflows/pr.yml").read_text().splitlines()
    cache_no, cache_key = line_with(pr_lines, "key: doc-pdf-toolchain-")
    action_lines = (ROOT / ".github/actions/pip-install/action.yml").read_text().splitlines()
    wheel_key_no, wheel_key = line_with(action_lines, "digest=$({")
    ci_pip_text = (ROOT / "scripts/ci-pip-install.sh").read_text()

    assert "weasyprint==" in weasy and "--require-hashes" not in weasy
    assert "npm install" in pdf_text and not any(
        "package-lock" in line for line in pdf_lines[mermaid_pkg_no - 1:katex_pkg_no + 3]
    )
    assert "Every download is pinned" in sca_text and "--require-hashes" not in pip_line
    assert "--require-hashes" not in ci_pip_text
    if not npm_installs:
        print("BC-8 NOT REPRODUCED (doc toolchain no longer uses npm install)")
        return 1

    print("BC-8 REPRODUCED: provisioning scripts rely on unpinned transitive resolution")
    print(f"  {pdf_path.relative_to(ROOT)}:{header_no}: {pdf_claim}")
    print(f"  {pdf_path.relative_to(ROOT)}:{weasy_no}: {weasy}  # no --require-hashes")
    print(f"  {pdf_path.relative_to(ROOT)}:{mermaid_pkg_no}: {mermaid_pkg}")
    print(f"  {pdf_path.relative_to(ROOT)}:{katex_pkg_no}: {katex_pkg}")
    for number, line in npm_installs:
        print(f"  {pdf_path.relative_to(ROOT)}:{number}: {line}  # no committed lockfile; transitive deps resolve fresh")
    print(f"  contrast asciidoctor: {pdf_path.relative_to(ROOT)}:{npm_ci[0][0]}: {npm_ci[0][1]} (package-lock.json)")
    print(f"  {sca_path.relative_to(ROOT)}:{sca_claim_no}: {sca_claim}")
    print(f"  {sca_path.relative_to(ROOT)}:{pip_no}: {pip_line}  # no --require-hashes")
    for number, line in fetch_lines:
        print(f"  {sca_path.relative_to(ROOT)}:{number}: {line}  # digest-verified executable path only")
    print(f"  .github/workflows/pr.yml:{cache_no}: {cache_key}")
    print(f"  .github/actions/pip-install/action.yml:{wheel_key_no}: {wheel_key}  # cache key, not pre-pinned wheel hashes")
    print("  scripts/ci-pip-install.sh records SHA256SUMS after downloading; it has no --require-hashes/pre-pinned set.")
    print(f"  CircleCI python-test calls scripts/download-sca-tools.sh pip-audit directly (no wheelhouse env):")
    circle_lines = (ROOT / ".circleci/config.yml").read_text().splitlines()
    for number, line in enumerate(circle_lines, 1):
        if "download-sca-tools.sh pip-audit" in line:
            print(f"    .circleci/config.yml:{number}: {line.strip()}")
    print("  Impact: same version pins can resolve different transitive trees; caches/artifacts are not reproducible.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
