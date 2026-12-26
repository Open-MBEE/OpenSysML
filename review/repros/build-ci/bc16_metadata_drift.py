#!/usr/bin/env python3
"""Reproducer for BC-16: packaging/editor/service metadata drift.

Run from the repository root:
    python3 review/repros/build-ci/bc16_metadata_drift.py

Checks elkjs notices vs manifests, old docs URLs vs mkdocs site_url, and MSI
feature ids vs README. Exits 0 when any drift remains.
"""
from __future__ import annotations

import json
import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    notice = (ROOT / "editors/vscode/THIRD_PARTY_NOTICES.md").read_text()
    notice_match = re.search(r"\*\*elkjs\*\*\s+([0-9.]+)", notice)
    package = json.loads((ROOT / "editors/vscode/package.json").read_text())
    lock = json.loads((ROOT / "editors/vscode/package-lock.json").read_text())
    declared = package["dependencies"]["elkjs"]
    locked = lock["packages"]["node_modules/elkjs"]["version"]

    mkdocs = (ROOT / "mkdocs.yml").read_text()
    site_url = re.search(r"^site_url:\s*(\S+)\s*$", mkdocs, re.M)
    assert site_url
    cname = (ROOT / "docs/CNAME").read_text().strip()
    old_host = "https://open-mbee.github.io/OpenSysML/"
    old_hits = []
    for rel in (
        "packaging/msi/opensysml.wxs",
        "packaging/winget/OpenMBEE.OpenSysML/OpenMBEE.OpenSysML.locale.en-US.yaml",
        "deploy/sysml-mcp/systemd/sysml-mcp.service",
    ):
        for number, line in enumerate((ROOT / rel).read_text().splitlines(), 1):
            if old_host.rstrip("/") in line:
                old_hits.append((rel, number, line.strip()))

    wxs = (ROOT / "packaging/msi/opensysml.wxs").read_text()
    feature_ids = re.findall(r'<Feature Id="([^"]+)"', wxs)
    readme = (ROOT / "packaging/msi/README.md").read_text()
    readme_ids_line = next(
        ((n, l.strip()) for n, l in enumerate(readme.splitlines(), 1) if l.startswith("Feature ids:")),
        (0, ""),
    )
    readme_ids = re.findall(r"`([^`]+)`", readme_ids_line[1])
    missing_features = [f for f in feature_ids if f not in readme_ids]

    issues = []
    if notice_match and notice_match.group(1) != declared:
        issues.append("elkjs")
    if old_hits:
        issues.append("old-urls")
    if missing_features:
        issues.append("msi-feature-ids")
    if not issues:
        print("BC-16 NOT REPRODUCED (metadata matches current sources)")
        return 1

    print("BC-16 REPRODUCED: packaging/editor/service metadata drift")
    if "elkjs" in issues:
        print(f"  editors/vscode/THIRD_PARTY_NOTICES.md:{notice[:notice.find('elkjs')].count(chr(10)) + 1}: notice elkjs {notice_match.group(1)}")
        print(f"  editors/vscode/package.json: dependencies.elkjs = {declared}; package-lock = {locked}")
    if old_hits:
        print(f"  canonical site: mkdocs.yml site_url={site_url.group(1)} docs/CNAME={cname}")
        for rel, number, line in old_hits:
            print(f"  {rel}:{number}: {line}")
    if missing_features:
        print(f"  packaging/msi/opensysml.wxs Feature Ids: {', '.join(feature_ids)}")
        print(f"  packaging/msi/README.md:{readme_ids_line[0]}: {readme_ids_line[1]}")
        print(f"  missing from README: {', '.join(missing_features)}")
    print("  Impact: stale license/version disclosure, non-canonical help links, and misleading MSI docs.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
