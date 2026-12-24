"""The maturity the built wheel declares to PyPI."""

import os
import shutil
import subprocess
import sys
import zipfile

import pytest

from opensysml._version import VERSION

SOURCE = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))

pytest.importorskip("build", reason="the wheel is built as the release builds it, with python -m build")


def test_the_built_wheel_declares_itself_stable(tmp_path):
    tree = tmp_path / "src"
    shutil.copytree(
        SOURCE,
        tree,
        ignore=shutil.ignore_patterns("build", "dist", "*.egg-info", "__pycache__", ".*_cache", "tests"),
    )
    result = subprocess.run(
        [sys.executable, "-m", "build", "--wheel", "--outdir", "dist", "."],
        cwd=tree,
        capture_output=True,
        text=True,
        check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr
    with zipfile.ZipFile(tree / "dist" / f"opensysml-{VERSION}-py3-none-any.whl") as wheel:
        metadata = wheel.read(f"opensysml-{VERSION}.dist-info/METADATA").decode()
    statuses = [line for line in metadata.splitlines() if line.startswith("Classifier: Development Status ::")]
    assert statuses == ["Classifier: Development Status :: 5 - Production/Stable"]
