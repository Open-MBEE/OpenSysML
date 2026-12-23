"""The maturity the distribution declares to PyPI."""

import os
import re

PYPROJECT = os.path.join(os.path.dirname(os.path.dirname(os.path.abspath(__file__))), "pyproject.toml")


def test_the_distribution_declares_itself_stable():
    with open(PYPROJECT, encoding="utf-8") as f:
        statuses = re.findall(r'"(Development Status :: [^"]+)"', f.read())
    assert statuses == ["Development Status :: 5 - Production/Stable"]
