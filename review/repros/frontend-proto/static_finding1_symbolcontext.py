#!/usr/bin/env python3
"""Deterministic static evidence for finding 1 (shared SymbolContext unlocked).

Fails (exit 1) when use of the shared SymbolContext's resolver/semantics is not
protected by Context.Lock. Run from anywhere: python3 review/repros/frontend-proto/static_finding1_symbolcontext.py
"""
from pathlib import Path
import re, sys

root = Path(__file__).resolve().parents[3]
grpc = root / "internal/frontend/grpc"
facts = root / "internal/frontend/symbolfacts"

print("== Lock contract (internal/frontend/symbolfacts/facts.go) ==")
text = (facts / "facts.go").read_text()
m = re.search(r"// Lock takes exclusive use.*?func \(sc \*Context\) Lock\(\) func\(\) \{.*?\n\}", text, re.S)
print(m.group(0) if m else "lock contract not found")

unsafe = []
for path in sorted(grpc.glob("*.go")):
    if path.name.endswith("_test.go"):
        continue
    for lineno, line in enumerate(path.read_text().splitlines(), 1):
        if re.search(r"\.SymbolContext\(\)\.Identity\(", line):
            unsafe.append((path.relative_to(root), lineno, line.strip()))
        if re.search(r"(ProtoToRuntimeValueWith|ValueToProtoWith|InstanceGraphToProtoWithin)\([^\n]*cached\.SymbolContext\(\)", line):
            unsafe.append((path.relative_to(root), lineno, line.strip()))

print("\n== Protoconv callback implementations not taking sc.Lock ==")
ei = (facts / "element_identity.go").read_text().splitlines()
for i, line in enumerate(ei, 1):
    if "func (sc *Context) ElementIdentity(" in line or "func (sc *Context) ResolveElement(" in line:
        print(f"{facts.relative_to(root)}:{i}: {line.strip()}")
        body = "\n".join(ei[i-1:min(len(ei), i+40)])
        print("  has sc.Lock in following lines:", "sc.Lock" in body)

print("\n== Unprotected shared-context call sites ==")
for path, lineno, line in unsafe:
    print(f"{path}:{lineno}: {line}")

if unsafe:
    print(f"\nFAIL/FINDINGS: {len(unsafe)} unprotected shared SymbolContext use(s) found")
    sys.exit(1)
print("\nPASS: every direct shared-context use acquires the lock")
