#!/usr/bin/env python3
"""Static probe for finding 5: TestAPIJSONWritersNeverEmitNameReferences skips refusals
without any lower-bound/ratchet assertion on the converted counts."""
import pathlib, re, sys

root = pathlib.Path(__file__).resolve().parents[3]
path = root / "tests/export/api_json_test.go"
text = path.read_text()

start = text.index("func TestAPIJSONWritersNeverEmitNameReferences(t *testing.T) {")
# function ends before the next top-level func (allow blank/comments between)
next_func = re.search(r"\nfunc ", text[start + 1:])
end = start + 1 + next_func.start() if next_func else len(text)
body = text[start:end]
line0 = text.count("\n", 0, start) + 1

skip_lines = []
for i, line in enumerate(body.splitlines(), line0):
    if "t.Skipf" in line:
        skip_lines.append((i, line.strip()))

cleanup_assertions = re.findall(r"t\.(?:Errorf|Fatal|Error|Fatalf)\([^\n]*(?:convertedFiles|convertedFixtures|convertedExamples|filesWithMappingValues)", body)
has_floor = re.search(r"if\s+(?:convertedFiles|convertedFixtures|convertedExamples|filesWithMappingValues)\s*==\s*0", body)
log_only = "t.Logf(" in body and "t.Cleanup(" in body

print("function TestAPIJSONWritersNeverEmitNameReferences starts at line", line0, "and ends at line", line0 + body.count("\n"))
for n, l in skip_lines:
    print(f"  skip at line {n}: {l}")
print("  cleanup logs counts only:", log_only)
print("  assertions on converted counts:", cleanup_assertions or "NONE")
print("  zero-conversion floor check:", "present" if has_floor else "NONE")

inverse = text.index("func TestAPIJSONInverseOverAllFixtures(t *testing.T) {")
inv_body = text[inverse:inverse + text[inverse:].index("\nfunc ", 1)]
print("contrast: TestAPIJSONInverseOverAllFixtures has refusal guard:",
      "if refused == len(apiJSONModels(t))" in inv_body)

defects = len(skip_lines) >= 4 and log_only and not cleanup_assertions and not has_floor
if not defects:
    print("DEFECT NOT OBSERVED: source changed")
    sys.exit(1)
print("DEFECT CONFIRMED: refusals/conversion failures skip subtests, counts are only logged, no floor/ratchet assertion")
print("Expected failure scenario: if every example fails conversion and every writer returns UnsupportedError,")
print("all subtests Skip and the parent test passes (ok). Reproducing that by mutation would edit tracked files;")
print("this probe verifies the exact missing assertion deterministically from source.")
