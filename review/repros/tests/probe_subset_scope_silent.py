#!/usr/bin/env python3
"""Static probe for finding 6: subset-scoped sweeps outside tests/corpus filter
OPENSYSML_CORPUS_SUBSET without announcing their scope, and TestSubsetScopedGatesAnnounce
only scans tests/corpus."""
import pathlib, re, sys

root = pathlib.Path(__file__).resolve().parents[3]
checks = [
    ("tests/model/incremental_test.go", "corpussubset.Must("),
    ("tests/model/interface_record_test.go", "corpusRoots"),
    ("tests/export/api_json_mapping_qualified_name_test.go", "corpussubset.Must("),
]
defects = True
for rel, marker in checks:
    text = (root / rel).read_text()
    uses = marker in text
    subset_log = bool(re.search(r"t\.Logf\([^\n]*(?:subset|corpussubset)", text))
    found = [m for m in ("subset.Name()", "corpussubset.EnvVar", "RATCHET INCOMPLETE", "GATE NOT RUN") if m in text]
    print(f"{rel}: uses subset marker {marker!r}={uses}, subset-related log={subset_log}, announcement markers={found}")
    if not uses or subset_log or found:
        defects = False

hyg = (root / "tests/corpus/ratchet_coverage_test.go").read_text()
only_corpus = 'filepath.Glob("*_test.go")' in hyg
print('tests/corpus/ratchet_coverage_test.go: TestSubsetScopedGatesAnnounce globs "*_test.go" in its own dir:', only_corpus)
for line in hyg.splitlines():
    if "filepath.Glob" in line:
        print("  " + line.strip())
if not only_corpus:
    defects = False

# List all tests/** files (excluding the helper package) using corpussubset.
users = []
for p in sorted((root / "tests").rglob("*_test.go")):
    rel = str(p.relative_to(root))
    if rel.startswith("tests/testutil/"):
        continue
    text = p.read_text(errors="ignore")
    if "corpussubset." in text or "corpusRoots" in text and rel == "tests/model/interface_record_test.go":
        users.append(rel)
print("tests/** files using corpussubset:", ", ".join(users))
if not defects:
    print("DEFECT NOT OBSERVED: source changed")
    sys.exit(1)
print("DEFECT CONFIRMED: no subset scope/unchecked announcement in tests/model or tests/export readers; hygiene only scans tests/corpus")
print("To observe at runtime (slow): OPENSYSML_CORPUS_SUBSET=construct-cover go test ./tests/model -run '^TestIncrementalEqualsFresh$' -v")
print("Expected wrong output: only PASS/subtest lines, no mention of OPENSYSML_CORPUS_SUBSET or omitted files.")
