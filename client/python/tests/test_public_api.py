"""The names `import opensysml` promises: `opensysml.__all__`, pinned.

Removing or renaming a line of golden/public_api.txt is a breaking change of the
package; adding one is a feature. Either is made there on purpose.
"""

import types
from pathlib import Path

import opensysml

PINNED = Path(__file__).resolve().parent / "golden" / "public_api.txt"

# Helpers the package's own connect() and connect_wasm() call; not exported.
INTERNAL = {"named_service", "named_target", "resolve_module"}


def test_the_public_names_are_the_pinned_ones():
    pinned = PINNED.read_text(encoding="utf-8").split()
    assert pinned == sorted(set(pinned)), "golden/public_api.txt is sorted and names nothing twice"
    exported = set(opensysml.__all__)
    removed = sorted(set(pinned) - exported)
    added = sorted(exported - set(pinned))
    assert not removed, f"no longer exported, which breaks callers: {', '.join(removed)}"
    assert not added, f"exported but not pinned in golden/public_api.txt: {', '.join(added)}"


def test_every_public_name_is_importable():
    missing = sorted(name for name in opensysml.__all__ if not hasattr(opensysml, name))
    assert not missing, f"named in __all__ but not defined: {', '.join(missing)}"


def test_nothing_is_importable_from_the_package_without_being_public():
    stray = sorted(
        name
        for name, value in vars(opensysml).items()
        if not name.startswith("_") and not isinstance(value, types.ModuleType) and name not in opensysml.__all__
        and name not in INTERNAL
    )
    assert not stray, f"imported into opensysml but left out of __all__: {', '.join(stray)}"
