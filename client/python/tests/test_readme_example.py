import os
import re
import subprocess
import sys
from pathlib import Path

import pytest


@pytest.mark.integration
def test_root_readme_python_quick_example(tmp_path):
    root = Path(__file__).resolve().parents[3]
    guide = (root / "docs/guide/09-clients.md").read_text(encoding="utf-8")
    model_source = re.search(r"(?s)```sysml\n// vehicle\.sysml\n(.*?)```", guide)
    assert model_source, "missing vehicle.sysml sample in the client guide"
    (tmp_path / "vehicle.sysml").write_text(model_source[1], encoding="utf-8")

    readme = (root / "README.md").read_text(encoding="utf-8")
    example = re.search(r"(?ms)^\*\*Quick example:\*\*[^\n]*\n```python\n(.*?)```", readme)
    assert example, "missing Python quick example in README.md"
    result = subprocess.run(
        [sys.executable, "-c", example[1]],
        cwd=tmp_path,
        env={**os.environ, "PYTHONPATH": str(root / "client/python")},
        capture_output=True,
        text=True,
        timeout=30,
    )
    assert result.returncode == 0, result.stderr
    assert result.stdout.splitlines() == ["4", "1800.0"]
