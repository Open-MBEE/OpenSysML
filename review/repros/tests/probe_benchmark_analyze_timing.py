#!/usr/bin/env python3
"""Static probe for finding 7: BenchmarkAnalyze times index construction/expansion inside
the benchmark loop and contains a dead StopTimer/StartTimer pair."""
import pathlib, re, sys

root = pathlib.Path(__file__).resolve().parents[3]
path = root / "tests/perf/perf_test.go"
text = path.read_text()
start = text.index("func BenchmarkAnalyze(b *testing.B) {")
end = start + text[start:].index("\n}\n") + 3
body = text[start:end]
line0 = text.count("\n", 0, start) + 1

print("BenchmarkAnalyze source:")
for i, line in enumerate(body.splitlines(), line0):
    print(f"  {i}: {line}")

loop = body[body.index("for i := 0; i < b.N; i++ {"):]
index_before_analyze = (
    "libs.NewModelIndex()" in loop
    and loop.index("libs.NewModelIndex()") < loop.index("passes.AnalyzeWithOptions(")
)
dead_pair = re.search(r"b\.StopTimer\(\)\s*b\.StartTimer\(\)", body) is not None
print("index construction precedes AnalyzeWithOptions inside timed loop:", index_before_analyze)
print("dead StopTimer(); StartTimer() pair with no work between:", dead_pair)
if not (index_before_analyze and dead_pair):
    print("DEFECT NOT OBSERVED: source changed")
    sys.exit(1)
print("DEFECT CONFIRMED: BenchmarkAnalyze measures index add/expand + analysis, not analysis alone")
print("Optional runtime check: go test ./tests/perf -run '^$' -bench '^BenchmarkAnalyze/synthetic$' -benchtime=1x")
