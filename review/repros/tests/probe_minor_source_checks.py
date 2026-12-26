#!/usr/bin/env python3
"""Static probes for the remaining finding 9 minor observations:
- duplicate expectation keys silently overwritten in corpusGate.readExpected;
- parser negative test only asserts len(Diagnostics) > 0 (no error severity);
- parser golden test has no fixture-count guard;
- diagnostics registered-code evidence is an unrestricted string-literal scan;
- TestSyntheticModelValidates checks 3 blocks while benchmarks use 1000.
"""
import pathlib, re, sys

root = pathlib.Path(__file__).resolve().parents[3]
ok = True

def check(label, condition, detail):
    global ok
    print(f"[{'OK' if condition else 'CHANGED'}] {label}")
    for line in detail:
        print("    " + line)
    if not condition:
        ok = False

# 1. duplicate expectation keys
corpus = (root / "tests/corpus/corpus_gate_test.go").read_text()
start = corpus.index("func (g corpusGate) readExpected(")
end = start + corpus.index("\n}\n", start) + 3
cbody = corpus[start:end]
rl = (root / "tests/corpus/roundtrip_test.go").read_text()
rstart = rl.index("func (g roundTripGate) readExpected(")
rend = rstart + rl.index("\n}\n", rstart) + 3
rbody = rl[rstart:rend]
corpus_store = [l.strip() for l in cbody.splitlines() if "want[path] = n" in l or "dup" in l]
roundtrip_dup = [l.strip() for l in rbody.splitlines() if "dup" in l or "recorded twice" in l]
check(
    "corpusGate.readExpected overwrites duplicate paths",
    any("want[path] = n" in l for l in corpus_store) and not any("dup" in l for l in corpus_store)
    and any("dup" in l for l in roundtrip_dup),
    [f"corpus_gate_test.go: {corpus_store}", f"roundtrip_test.go: {roundtrip_dup}"],
)

# 2. parser negative test only len > 0
neg = (root / "tests/parser/negative_test.go").read_text()
nstart = neg.index("for _, tt := range tests {")
nbody = neg[nstart:]
sev_check = "SeverityError" in nbody or "diag.Severity" in nbody
lines = [l.strip() for l in nbody.splitlines() if "len(p.Diagnostics)" in l or "t.Errorf(\"Expected parse errors" in l]
check(
    "TestNegative asserts only len(p.Diagnostics) != 0",
    "len(p.Diagnostics) == 0" in nbody and not sev_check,
    lines,
)

# 3. parser golden no fixture count guard
gold = (root / "tests/parser/golden_test.go").read_text()
gstart = gold.index("func TestGolden(")
gbody = gold[gstart:]
counted = []
for l in gbody.splitlines():
    if "len(entries)" in l or "checked" in l or "fixtures" in l and "==" in l:
        counted.append(l.strip())
check(
    "TestGolden has no fixture-count/non-vacuity guard",
    "os.ReadDir(fixtures)" in gbody and not any("len(entries)" in l for l in counted) and "== 0" not in gbody,
    counted or ["no guard over entries; loop only skips non-model entries"],
)

# 4. diagnostics production literal scan
diag = (root / "tests/diagnostics/codes_test.go").read_text()
dstart = diag.index("func productionLiterals(")
dbody = diag[dstart:]
regex_line = [l.strip() for l in dbody.splitlines() if "regexp.MustCompile" in l]
collects = [l.strip() for l in dbody.splitlines() if "FindAllSubmatch" in l or "found[string(" in l]
check(
    "productionLiterals matches any production string literal",
    bool(regex_line) and any("FindAllSubmatch" in l for l in collects) and "codes/registry" not in dbody,
    regex_line + collects,
)

# 5. synthetic model validation uses 3 blocks, benchmarks use 1000
work = (root / "tests/perf/workload_test.go").read_text()
m_blocks = re.search(r"syntheticBlocks\s*=\s*(\d+)", work)
m_call = re.search(r"syntheticModel\((\d+)\)", work[work.index("func TestSyntheticModelValidates"):])
blocks = int(m_blocks.group(1)) if m_blocks else None
validated = int(m_call.group(1)) if m_call else None
check(
    "TestSyntheticModelValidates validates fewer blocks than benchmarks use",
    blocks == 1000 and validated == 3,
    [f"syntheticBlocks = {blocks}", f"TestSyntheticModelValidates calls syntheticModel({validated})"],
)

if not ok:
    print("ONE OR MORE MINOR OBSERVATIONS CHANGED")
    sys.exit(1)
print("ALL MINOR DEFECT OBSERVATIONS CONFIRMED FROM SOURCE")
