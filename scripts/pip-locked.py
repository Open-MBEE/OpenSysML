#!/usr/bin/env python3
"""Print the scripts/pip-lock.txt entries of the requirements asked for and all they depend on.

    pip-locked.py [--requirements <file>]... [--project <dir>]... [<requirement>...]

The output is a requirements file for pip's --require-hashes, which refuses a dependency it does
not pin and a file whose digest it does not list. A requirement the lock does not answer is
refused here: run `make pip-lock` after changing a pin.
"""

import argparse
import pathlib
import re
import sys

try:
    from packaging.requirements import Requirement
    from packaging.utils import canonicalize_name
except ImportError:  # a bare virtual environment carries only the copy pip ships
    from pip._vendor.packaging.requirements import Requirement
    from pip._vendor.packaging.utils import canonicalize_name

LOCK = pathlib.Path(__file__).resolve().with_name("pip-lock.txt")


class Lock:
    """The lock's pins with their digests by canonical name, one per marker, and who needs whom."""

    def __init__(self, path: pathlib.Path) -> None:
        self.name = path.name
        self.pins: dict[str, list[tuple[Requirement, list[str]]]] = {}
        self.needs: dict[str, set[str]] = {}
        name = ""
        for line in path.read_text(encoding="utf-8").splitlines():
            text = line.strip().removesuffix("\\").strip()
            if not line.startswith((" ", "#")) and text:
                pin = Requirement(text)
                name = canonicalize_name(pin.name)
                self.pins.setdefault(name, []).append((pin, []))
            elif text.startswith("--hash="):
                self.pins[name][-1][1].append(text)
            elif name and text.startswith("#"):
                # "# via a", or "# via" over one "#   a" per package that needs this one.
                needer = text.removeprefix("#").strip().removeprefix("via").strip()
                if re.fullmatch(r"[A-Za-z0-9._-]+", needer):
                    self.needs.setdefault(canonicalize_name(needer), set()).add(name)
        for entries in self.pins.values():
            for pin, hashes in entries:
                if not hashes:
                    sys.exit(f"error: {self.name} pins {pin} without a digest")

    def closure(self, names: set[str]) -> list[str]:
        reached, pending = set(), list(names)
        while pending:
            name = pending.pop()
            if name not in reached:
                reached.add(name)
                pending += self.needs.get(name, ())
        return sorted(reached)


def project_requirements(directory: str) -> list[str]:
    """What building and running the project in directory needs."""
    import tomllib

    with open(pathlib.Path(directory, "pyproject.toml"), "rb") as source:
        project = tomllib.load(source)
    needs = project.get("build-system", {}).get("requires", []) + project.get("project", {}).get("dependencies", [])
    if not needs:
        sys.exit(f"error: {directory} declares no build requirement and no dependency")
    return needs


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--lock", type=pathlib.Path, default=LOCK)
    parser.add_argument("--requirements", action="append", default=[], metavar="FILE")
    parser.add_argument("--project", action="append", default=[], metavar="DIR")
    parser.add_argument("requirement", nargs="*")
    options = parser.parse_args()

    asked = list(options.requirement)
    for file in options.requirements:
        for line in pathlib.Path(file).read_text(encoding="utf-8").splitlines():
            if spec := re.sub(r"(^|\s)#.*", "", line).strip():
                asked.append(spec)
    for directory in options.project:
        asked += project_requirements(directory)

    lock = Lock(options.lock)
    extras: dict[str, set[str]] = {}
    for spec in asked:
        requirement = Requirement(spec)
        name = canonicalize_name(requirement.name)
        versions = [next(iter(pin.specifier)).version for pin, _ in lock.pins.get(name, [])]
        if not versions or not all(requirement.specifier.contains(version, prereleases=True) for version in versions):
            held = f"holds {', '.join(versions)}" if versions else "does not hold it"
            sys.exit(f"error: {lock.name} does not answer {spec} ({held}); run `make pip-lock`")
        extras.setdefault(name, set()).update(requirement.extras)
    for name in lock.closure(set(extras)):
        for pin, hashes in lock.pins[name]:
            pin.extras = extras.get(name, set())
            print(pin, *hashes)


if __name__ == "__main__":
    main()
