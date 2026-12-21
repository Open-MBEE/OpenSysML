package doccounts

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/fixtures"
	"github.com/Open-MBEE/OpenSysML/tools/census/doccounts/doccountstest"
)

const complianceFixture = `# Compliance

| Rule | Where | Test | Status |
|---|---|---|---|
| a | x | y | ✅ Faithful |
| b | x | y | ⚠️ Approximate |
| c | x | y | ❌ Not implemented |
| d | x | y | ⛔ Deliberate |
| e | x | y | 🧩 Extension (UML-derived) |
| notes | mentions ✅ and ❌ together | y | ⚠️ Approximate |
`

func TestCountRulesReadsTheStatusColumn(t *testing.T) {
	counts, err := CountRules(complianceFixture)
	if err != nil {
		t.Fatalf("census: %v", err)
	}
	want := RuleCounts{Total: 6, Faithful: 1, Extension: 1, Approximate: 2, NotImplemented: 1, Deliberate: 1}
	if counts != want {
		t.Fatalf("census: want %+v, got %+v", want, counts)
	}
}

// TestCountRulesAttributesARowByItsStatusCell: the Status column need not be last,
// a marker another column mentions is prose, and a pipe inside a code span does
// not move the columns.
func TestCountRulesAttributesARowByItsStatusCell(t *testing.T) {
	page := "| RPC | Implementation | Status | Tests |\n|---|---|---|---|\n" +
		"| Query | `a|b` was ❌ once | ⛔ Deliberate | ✅ when `x \\| y` holds |\n" +
		"| Parse | service.go | ✅ Faithful | t.go |\n"
	counts, err := CountRules(page)
	if err != nil {
		t.Fatalf("census: %v", err)
	}
	if want := (RuleCounts{Total: 2, Faithful: 1, Deliberate: 1}); counts != want {
		t.Fatalf("census: want %+v, got %+v", want, counts)
	}
}

// TestCountRulesTakesTheRenderersTableDelimiter: Python-Markdown's tables
// extension accepts a delimiter row of spaces alone, so the census does too.
func TestCountRulesTakesTheRenderersTableDelimiter(t *testing.T) {
	counts, err := CountRules("| Rule | Status |\n|   |   |\n| a | ✅ Faithful |\n")
	if err != nil {
		t.Fatalf("census: %v", err)
	}
	if want := (RuleCounts{Total: 1, Faithful: 1}); counts != want {
		t.Fatalf("census: want %+v, got %+v", want, counts)
	}
}

func TestCountRulesIgnoresProseAndHeaders(t *testing.T) {
	page := "✅ prose outside a table, naming ⚠️ and ❌ too\n\n| header | Status |\n|---|---|\n\n| Not implemented | Why |\n|---|---|\n| `at` | not declared |\n"
	counts, err := CountRules(page)
	if err != nil {
		t.Fatalf("census: %v", err)
	}
	if counts.Total != 0 {
		t.Fatalf("census of a table with no rule rows: want 0 rows, got %+v", counts)
	}
}

// TestCountRulesRefusesAnAmbiguousRow is the gate: a row the census cannot
// attribute is an error naming its line, never a row silently left out.
func TestCountRulesRefusesAnAmbiguousRow(t *testing.T) {
	table := "| Rule | Where | Test | Status |\n|---|---|---|---|\n| a | x | y | ✅ Faithful |\n"
	for name, tc := range map[string]struct{ page, want string }{
		"two statuses in the status cell": {table + "| b | x | y | ✅ Faithful; compiled ⚠️ Approximate |\n",
			"docs/project/spec-compliance.md:4: 2 status markers in the Status column (✅, ⚠); state one"},
		"the same status twice in the status cell": {table + "| b | x | y | ✅ Faithful; was ✅ before |\n",
			"docs/project/spec-compliance.md:4: 2 status markers in the Status column (✅, ✅); state one"},
		"no status in the status cell": {table + "| b | x | y | pending |\n",
			"docs/project/spec-compliance.md:4: no status marker in the Status column"},
		"a row wrapped over two lines": {table + "| b | x | y\n  z | ✅ Faithful |\n",
			"docs/project/spec-compliance.md:4: no status marker in the Status column"},
		"a row a blank line separates from its table": {table + "\n| b | x | y | ✅ Faithful |\n",
			"docs/project/spec-compliance.md:5: a row with a status marker outside a table"},
		"a row in a table without a status column": {"| Rule | Where | Test | Verdict |\n|---|---|---|---|\n| a | x | y | ✅ Faithful |\n",
			"docs/project/spec-compliance.md:3: a row with a status marker in a table without a Status column"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := CountRules(tc.page)
			if err == nil || err.Error() != tc.want {
				t.Fatalf("want error %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSplitCellsSplitsAsTheSiteRendererDoes(t *testing.T) {
	for _, tc := range []struct {
		row  string
		want []string
	}{
		{"| a | b |", []string{"a", "b"}},
		{"| a | `x|y` | b |", []string{"a", "`x|y`", "b"}},
		{"| a \\| b | c |", []string{"a \\| b", "c"}},
		{"| a | b \\|", []string{"a", "b \\|"}},
		{"| ``a `b` c | d`` | e |", []string{"``a `b` c | d``", "e"}},
		{"| `a \\`b\\` c | d` | e |", []string{"`a \\`b\\` c", "d`", "e"}},
		{"no pipes at all", []string{"no pipes at all"}},
	} {
		if got := splitCells(tc.row); strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
			t.Errorf("splitCells(%q): want %q, got %q", tc.row, tc.want, got)
		}
	}
}

func TestReadRefereedCountsDerivesAllBaselineFigures(t *testing.T) {
	root := t.TempDir()
	writeDoccountsFixture(t, root)
	counts, err := ReadRefereedCounts(root)
	if err != nil {
		t.Fatalf("read baselines: %v", err)
	}
	if counts.Files != 2 || counts.FilesAgreeing != 1 || counts.OursOnly != 3 || counts.PilotOnly != 4 {
		t.Fatalf("differential counts: %+v", counts)
	}
	if counts.DeclaredErrors != 11 || counts.Silent != 1 || counts.DeclaredAgree != 6 ||
		counts.WordingOnly != 2 || counts.LocationOnly != 1 || counts.SeverityDiffers != 0 ||
		counts.Elsewhere != 0 || counts.ScopeExact != 7 || counts.ScopeTotal != 8 {
		t.Fatalf("Xpect counts: %+v", counts)
	}
	if counts.RejectCases != 12 || counts.RejectBoth != 11 || counts.RejectPilotOnly != 1 ||
		counts.RejectDefaultBoth != 9 || counts.RejectDefaultPilotOnly != 3 || counts.RejectStrictOnly != 2 {
		t.Fatalf("rejection counts: %+v", counts)
	}
	if counts.PilotTag != "2026-05" || counts.PilotArtifact != "0.60.1" {
		t.Fatalf("derived metadata: %+v", counts)
	}
	want := ErrataCounts{Registry: 2, Corrections: 1, Documented: 1,
		Files: 2, FilesAgreeing: 2, OursOnly: 2, PilotOnly: 4, Silent: 0, RejectCases: 12, RejectPilotOnly: 1}
	if counts.Errata != want {
		t.Fatalf("errata counts: %+v, want %+v", counts.Errata, want)
	}
}

// TestReadRefereedCountsRejectsABaselineWithoutErrata keeps the second figure a
// measurement: a baseline predating the overlay is stale, not zero.
func TestReadRefereedCountsRejectsABaselineWithoutErrata(t *testing.T) {
	for _, path := range []string{
		"docs/project/pilot-differential-baseline.json",
		"docs/project/pilot-xpect-baseline.json",
		"docs/project/pilot-rejection-baseline.json",
	} {
		t.Run(path, func(t *testing.T) {
			root := t.TempDir()
			writeDoccountsFixture(t, root)
			content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path)))
			if err != nil {
				t.Fatalf("read fixture: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(content, &decoded); err != nil {
				t.Fatalf("parse fixture: %v", err)
			}
			delete(decoded, "errata")
			stripped, err := json.Marshal(decoded)
			if err != nil {
				t.Fatalf("encode fixture: %v", err)
			}
			writeAt(t, root, path, string(stripped))
			if _, err := ReadRefereedCounts(root); err == nil {
				t.Fatalf("%s without an errata section: want an error", path)
			}
		})
	}
}

func TestRewriteBlockUsesConsumerRelativeLinksAndIsIdempotent(t *testing.T) {
	root := t.TempDir()
	writeDoccountsFixture(t, root)
	figures, err := ReadFigures(root)
	if err != nil {
		t.Fatalf("read figures: %v", err)
	}
	spec := Block{Path: "README.md", Name: "refereed-figures", LinkPrefix: "docs/project/"}
	content := "before\n<!-- doc-counts:begin refereed-figures -->\nstale\n<!-- doc-counts:end refereed-figures -->\nafter\n"
	got, err := RewriteBlock(content, spec, figures)
	if err != nil {
		t.Fatalf("rewrite block: %v", err)
	}
	for _, want := range []string{
		"`PILOT_TAG=2026-05`", "artifact `0.60.1`", "1 of 2 files",
		"6 we report word-for-word", "9 both reject",
		"[differential](docs/project/pilot-differential.md)",
		"[spec compliance](https://runtime.opensysml.org/project/spec-compliance/)",
		"must be read by root",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("generated block lacks %q:\n%s", want, got)
		}
	}
	again, err := RewriteBlock(got, spec, figures)
	if err != nil {
		t.Fatalf("second block rewrite: %v", err)
	}
	if again != got {
		t.Fatal("block rewrite is not idempotent")
	}
}

// TestRewriteLibraryBlockRendersTheCensus pins the table to the census file: a
// count, a refusal and a mismatch each appear where the file states them.
func TestRewriteLibraryBlockRendersTheCensus(t *testing.T) {
	root := t.TempDir()
	writeDoccountsFixture(t, root)
	figures, err := ReadFigures(root)
	if err != nil {
		t.Fatalf("read figures: %v", err)
	}
	spec := Block{Path: SpecCompliancePath, Name: "analysis-libraries"}
	content := "before\n<!-- doc-counts:begin analysis-libraries -->\nstale\n<!-- doc-counts:end analysis-libraries -->\nafter\n"
	got, err := RewriteBlock(content, spec, figures)
	if err != nil {
		t.Fatalf("rewrite block: %v", err)
	}
	for _, want := range []string{
		"**Measured by `go test -run TestFixtureCensus ./x`,**",
		"[`analysis-library-census.json`](analysis-library-census.json)",
		"| `Alpha` | 3 | 1 | 1 | 1 |",
		"| `Empty` | 0 | 0 | 0 | 0 |",
		"| **Total** | **3** | **1** | **1** | **1** |",
		"- `Alpha::b` — `ErrNotAFunction`: not a function: b",
		"- `Alpha::c` — value = 2, want 3",
		"before\n<!-- doc-counts:begin analysis-libraries -->",
		"<!-- doc-counts:end analysis-libraries -->\nafter\n",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("generated block lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "stale") {
		t.Fatalf("generated block kept the stale body:\n%s", got)
	}
	again, err := RewriteBlock(got, spec, figures)
	if err != nil {
		t.Fatalf("second block rewrite: %v", err)
	}
	if again != got {
		t.Fatal("library block rewrite is not idempotent")
	}
}

// TestLibraryTableOmitsEmptyNameLists keeps a clean census from listing nothing
// under a heading: the by-name lists appear only when there is a name to list.
func TestLibraryTableOmitsEmptyNameLists(t *testing.T) {
	census := fixtures.LibraryCensus{Command: "c", Packages: []fixtures.LibraryPackage{{Name: "P", Declarations: []string{"P::f"}, Evaluated: []string{"P::f"}}}}
	got := libraryTable(census)
	if strings.Contains(got, "Refused, by name") || strings.Contains(got, "Wrong, by name") {
		t.Fatalf("table lists names it has none of:\n%s", got)
	}
	if !strings.Contains(got, "| `P` | 1 | 1 | 0 | 0 |") {
		t.Fatalf("table row:\n%s", got)
	}
}

func TestReadFiguresRejectsAnInvalidCensusFile(t *testing.T) {
	root := t.TempDir()
	writeDoccountsFixture(t, root)
	writeAt(t, root, fixtures.LibraryCensusPath, `{"command":"c","packages":[{"name":"P","declarations":["P::a"],"evaluated":[]}]}`)
	if _, err := ReadFigures(root); err == nil {
		t.Fatal("want an error for a census leaving a declaration unverdicted")
	}
}

// TestRewriteBlockRejectsABlockWithNoTemplate keeps a new consumer from silently
// emptying a block: a name no template renders is an error, not empty markup.
func TestRewriteBlockRejectsABlockWithNoTemplate(t *testing.T) {
	content := "<!-- doc-counts:begin invented -->\nkept\n<!-- doc-counts:end invented -->\n"
	if _, err := RewriteBlock(content, Block{Path: ReadmePath, Name: "invented"}, Figures{}); err == nil {
		t.Fatal("want an error for a block name no template renders")
	}
}

func TestRewriteBlockRejectsMalformedMarkers(t *testing.T) {
	spec := Block{Path: "README.md", Name: "refereed-figures"}
	figures := Figures{}
	for name, content := range map[string]string{
		"missing begin":          "<!-- doc-counts:end refereed-figures -->\n",
		"missing end":            "<!-- doc-counts:begin refereed-figures -->\n",
		"reversed":               "<!-- doc-counts:end refereed-figures -->\n<!-- doc-counts:begin refereed-figures -->\n",
		"duplicate":              "<!-- doc-counts:begin refereed-figures -->\n<!-- doc-counts:begin refereed-figures -->\n<!-- doc-counts:end refereed-figures -->\n",
		"inline unterminated":    "x <!-- doc-counts:begin refereed-figures --> stale\n",
		"inline reversed":        "x <!-- doc-counts:end refereed-figures --> stale <!-- doc-counts:begin refereed-figures -->\n",
		"inline and block mixed": "x <!-- doc-counts:begin refereed-figures --> stale <!-- doc-counts:end refereed-figures -->\n<!-- doc-counts:end refereed-figures -->\n",
		"inline twice":           "x <!-- doc-counts:begin refereed-figures --> a <!-- doc-counts:end refereed-figures --> <!-- doc-counts:begin refereed-figures --> b <!-- doc-counts:end refereed-figures -->\n",
		"multi-line inline":      "x <!-- doc-counts:begin refereed-figures --> stale <!-- doc-counts:end refereed-figures -->\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := RewriteBlock(content, spec, figures); err == nil {
				t.Fatal("want malformed marker error")
			}
		})
	}
}

func TestRewriteBaselineLineRestatesOnlyCapturedValues(t *testing.T) {
	spec := BaselineLines()[0]
	content := "before\n**Reference differential:** 99 files compared diagnostic-by-diagnostic against the pinned OMG pilot implementation (`old`), 99 in full agreement;\nafter\n"
	counts := RefereedCounts{Files: 2, PilotTag: "2026-05", FilesAgreeing: 1}
	got, err := RewriteBaselineLine(content, spec, counts)
	if err != nil {
		t.Fatalf("rewrite baseline line: %v", err)
	}
	want := "before\n**Reference differential:** 2 files compared diagnostic-by-diagnostic against the pinned OMG pilot implementation (`2026-05`), 1 in full agreement;\nafter\n"
	if got != want {
		t.Fatalf("rewritten baseline line:\n%s", got)
	}
}

func writeDoccountsFixture(t *testing.T, root string) {
	t.Helper()
	writeAt(t, root, "docs/project/constraint-manifest.json", fixtureManifest)
	writeAt(t, root, SpecComplianceDir+"/00-compliance.md", `# Compliance

**No external referee:** self-assessed.

| Rule | Status |
|---|---|
| a | ✅ Faithful |
`)
	writeAt(t, root, "docs/project/pilot-differential-baseline.json", `{"pilotRelease":"2026-05 (jupyter-sysml-kernel 0.60.1)","totals":{"files":2,"filesFullyAgreeing":1,"openSysMLOnly":3,"pilotOnly":4},`+
		`"errata":{"registryEntries":2,"corrections":1,"documentedWithoutCorrection":1,"totals":{"files":2,"filesFullyAgreeing":2,"openSysMLOnly":2,"pilotOnly":4}}}`)
	writeAt(t, root, "docs/project/pilot-xpect-baseline.json", `{"kinds":[{"kind":"errors","rows":11,"agree":8,"wordingOnly":2,"sameLocation":1,"sameLine":1,"severityDiffers":0,"elsewhereInFile":0},{"kind":"scope","assertions":8,"agree":7}],`+
		`"errata":{"kinds":[{"kind":"errors","rows":11,"agree":9,"wordingOnly":2,"sameLocation":1,"sameLine":1}]}}`)
	writeAt(t, root, "docs/project/pilot-rejection-baseline.json", `{"totals":{"cases":12,"bothReject":11,"pilotOnlyRejects":1},"strictOnlyAgreements":["a","b"],`+
		`"errata":{"totals":{"cases":12,"bothReject":11,"pilotOnlyRejects":1}}}`)
	writeAt(t, root, fixtures.LibraryCensusPath, libraryCensusFixture)
	doccountstest.WriteSuiteFixture(t, root)
}

// libraryCensusFixture is a census of one package with a verdict of each kind
// and one package making no callable declaration.
const libraryCensusFixture = `{"command":"go test -run TestFixtureCensus ./x","packages":[` +
	`{"name":"Alpha","path":"a.sysml","declarations":["Alpha::a","Alpha::b","Alpha::c"],"evaluated":["Alpha::a"],` +
	`"refused":[{"declaration":"Alpha::b","error":"ErrNotAFunction","message":"not a function: b"}],` +
	`"wrong":[{"declaration":"Alpha::c","mismatch":"value = 2, want 3"}]},` +
	`{"name":"Empty","path":"e.sysml","declarations":[],"evaluated":[],"refused":[],"wrong":[]}]}`

func writeAt(t *testing.T, root, path, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
