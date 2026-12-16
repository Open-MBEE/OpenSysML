#!/usr/bin/env python3
"""Reproducer for BC-7: Dockerfile base images are mutable tags.

Run from the repository root:
    python3 review/repros/build-ci/bc07_docker_tags.py

Deterministic static check of Dockerfile FROM lines and the hygiene test.
Exits 0 when neither base image is digest-pinned and the test only checks the tag.
"""
from __future__ import annotations

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]


def main() -> int:
    docker = (ROOT / "Dockerfile").read_text().splitlines()
    froms = [(n, l.strip()) for n, l in enumerate(docker, 1) if l.strip().startswith("FROM ")]
    assert froms, "no FROM lines in Dockerfile"
    unpinned = [(n, l) for n, l in froms if "@sha256:" not in l]
    test_text = (ROOT / "tests/hygiene/container_image_test.go").read_text()
    checks_digest = any(token in test_text for token in ("@sha256:", "sha256:", "Digest"))

    if not unpinned or checks_digest:
        print("BC-7 NOT REPRODUCED (base images are digest-pinned or hygiene checks digests)")
        return 1

    print("BC-7 REPRODUCED: Dockerfile base images use mutable tags without digests")
    for number, line in unpinned:
        print(f"  Dockerfile:{number}: {line}")
    print("  tests/hygiene/container_image_test.go compares the golang tag with go.mod only; no digest assertion")
    print("  publish-docker builds from these tags (grep .circleci/config.yml publish-docker -> docker buildx build)")
    print("  Impact: a registry tag can be retargeted, changing compiler/runtime inputs without a repo change.")
    return 0


if __name__ == "__main__":
    sys.exit(main())
