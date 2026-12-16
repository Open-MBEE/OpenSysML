#!/usr/bin/env python3
"""Deterministic static evidence for finding 2's non-cancellable lock waits.

Fails (exit 1) when heldObjects.lock / symbolfacts.Context.Lock acquire a plain
mutex without selecting on ctx.Done().
"""
from pathlib import Path
import re, sys

root = Path(__file__).resolve().parents[3]
checks = [
    (root / "internal/frontend/grpc/objects.go", "func (h *heldObjects) lock(ctx context.Context) func()"),
    (root / "internal/frontend/symbolfacts/facts.go", "func (sc *Context) Lock() func()"),
]
bad = 0
for path, sig in checks:
    lines = path.read_text().splitlines()
    for i, line in enumerate(lines, 1):
        if sig in line:
            block = "\n".join(lines[i-1:i+8])
            print(f"== {path.relative_to(root)}:{i} ==")
            print(block)
            if "ctx.Done()" in block or "select {" in block:
                print("uses ctx select")
            else:
                print("WRONG: plain mutex lock; a waiting cancelled request cannot stop")
                bad += 1
            break

print("\nheld.lock(ctx) call sites in internal/frontend/grpc:")
for f in sorted((root / "internal/frontend/grpc").glob("*.go")):
    if f.name.endswith("_test.go"):
        continue
    for lineno, line in enumerate(f.read_text().splitlines(), 1):
        if "held.lock(ctx)" in line:
            print(f"{f.relative_to(root)}:{lineno}: {line.strip()}")
if bad:
    print(f"\nFAIL/FINDINGS: {bad} non-context-aware lock(s) found")
    sys.exit(1)
print("\nPASS")
