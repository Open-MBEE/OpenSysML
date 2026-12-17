#!/usr/bin/env python3
"""Report oversizeTestFiles entries in tests/hygiene/size_test.go that no longer match the file."""
import pathlib, re, sys

root = pathlib.Path(__file__).resolve().parents[3]
src = (root / "tests/hygiene/size_test.go").read_text()
pattern = re.compile(r'\{"([^"]+_test\.go)",\s*(\d+),')
mismatches = 0
for path, recorded in pattern.findall(src):
    data = (root / path).read_bytes()
    actual = data.count(b"\n") + (1 if data and not data.endswith(b"\n") else 0)
    if actual != int(recorded):
        mismatches += 1
        print(f"{path}: recorded {recorded}, actual {actual} (slack {int(recorded)-actual} lines)")
print(f"{mismatches} stale allowlist entries")
sys.exit(1 if mismatches else 0)
