package lsp

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// foldingModel has one of each foldable region; line numbers are zero-based in the comments.
const foldingModel = `// A header note               0
// on two lines.                1

package Vehicles {              // 3
	private import ScalarValues::*;
	public import ISQ::*;       // 5
	import SI::*;

	/* A comment                   8
	 * over lines. */
	part def Engine {           // 10
		doc /* What it         11
		     * is. */
		attribute power : Real;
	}                           // 14
	part def Car { part engine : Engine; }
	part def Bus { part engine : Engine {
			attribute cylinders = 6;
		}
	}                           // 19
	//* A block note               20
	    on two lines. */
	// A lone note.
	part '𝄞' {
		attribute mass : Real;
	}
}
`

// foldsOf requests the model's folding ranges as a client with these capabilities,
// each written `start-end kind` with characters as `line:character`.
func foldsOf(t *testing.T, src string, client *protocol.FoldingRangeClientCapabilities) []string {
	t.Helper()
	s := NewServer(model.NewWorkspace())
	caps := protocol.ClientCapabilities{TextDocument: &protocol.TextDocumentClientCapabilities{FoldingRange: client}}
	if _, err := s.Initialize(context.Background(), &protocol.InitializeParams{Capabilities: caps}); err != nil {
		t.Fatalf("Initialize: %v", err)
	}
	u := uri.File(filepath.Join(t.TempDir(), "folding.sysml"))
	openDoc(t, s, u, src)
	ranges, err := s.FoldingRanges(context.Background(), &protocol.FoldingRangeParams{TextDocument: protocol.TextDocumentIdentifier{URI: u}})
	if err != nil {
		t.Fatalf("FoldingRanges: %v", err)
	}
	var out []string
	for _, r := range ranges {
		start, end := fmt.Sprint(r.StartLine), fmt.Sprint(r.EndLine)
		if r.StartCharacter != nil {
			start += fmt.Sprintf(":%d", *r.StartCharacter)
		}
		if r.EndCharacter != nil {
			end += fmt.Sprintf(":%d", *r.EndCharacter)
		}
		out = append(out, strings.TrimSpace(start+"-"+end+" "+string(r.Kind)))
	}
	return out
}

func TestFoldingRangesCoverBodiesCommentsNotesAndImports(t *testing.T) {
	t.Parallel()
	got := foldsOf(t, foldingModel, nil)
	want := []string{
		"0:0-1:33 comment",
		"3:18-26:0",
		"4:9-6:14 imports",
		"8:1-9:18 comment",
		"10:18-14:1",
		"11:6-12:15 comment",
		"16:15-19:1",
		"20:1-21:21 comment",
		// The name is two UTF-16 code units, so the brace is at character 11.
		"23:12-25:1",
	}
	if !slices.Equal(got, want) {
		t.Errorf("folding ranges =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFoldingRangesForALineFoldingClientKeepTheClosingBraceVisible(t *testing.T) {
	t.Parallel()
	got := foldsOf(t, foldingModel, &protocol.FoldingRangeClientCapabilities{LineFoldingOnly: new(true)})
	want := []string{
		"0-1 comment",
		"3-25",
		"4-6 imports",
		"8-9 comment",
		"10-13",
		"11-12 comment",
		"16-18",
		"20-21 comment",
		"23-24",
	}
	if !slices.Equal(got, want) {
		t.Errorf("folding ranges =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestFoldingRangesOverTheClientLimitKeepTheOutermost(t *testing.T) {
	t.Parallel()
	got := foldsOf(t, foldingModel, &protocol.FoldingRangeClientCapabilities{LineFoldingOnly: new(true), RangeLimit: new(uint32(5))})
	want := []string{"0-1 comment", "3-25", "4-6 imports", "8-9 comment", "10-13"}
	if !slices.Equal(got, want) {
		t.Errorf("folding ranges = %v, want %v", got, want)
	}
}

func TestFoldingRangesOfMalformedTextNeitherFailNorCrossAnUnopenedBrace(t *testing.T) {
	t.Parallel()
	for src, want := range map[string][]string{
		"":                                      nil,
		"}\n}\npackage P {\n\tpart p;\n}\n":     {"2-3"},
		"package P {\n\tpart p {\n":             nil,
		"/* never\nclosed\n":                    {"0-2 comment"},
		"import A::*;\npart p;\nimport B::*;\n": nil,
		"import A::*; // why\nimport B::*;\n":   {"0-1 imports"},
		"part p; // a\n// b\n// c\n":            {"1-2 comment"},
		"// a\n\n// b\n":                        nil,
		"import A::* {\n\tdoc /* d */\n}\nimport B::*;\npart p;\n":          {"0-3 imports"},
		"import A::* {\n\tdoc /* d */\n}\npart p;\n":                        {"0-1"},
		"package P {\n\timport A::*\n}\nimport B::*;\nimport C::*;\n":       {"0-1", "3-4 imports"},
		"doc /* d */ import A::*;\nprivate import B::*;\nprivate part p;\n": {"0-1 imports"},
	} {
		got := foldsOf(t, src, &protocol.FoldingRangeClientCapabilities{LineFoldingOnly: new(true)})
		if !slices.Equal(got, want) {
			t.Errorf("%q: folding ranges = %v, want %v", src, got, want)
		}
	}
}

// A cell's folds are the ones lying in it, in its own lines; a body another cell
// closes cannot fold in either.
func TestNotebookFoldingRangesStayInTheCell(t *testing.T) {
	nb := openCells(t, []cellSpec{
		{"sysml", "package P {\n"},
		{"sysml", "\tpart def A {\n\t\tattribute x;\n\t}\n}\n"},
	})
	nb.awaitDiagnostics(nb.cells[0])
	nb.awaitDiagnostics(nb.cells[1])
	first := asJSON(nb.call("textDocument/foldingRange", fmt.Sprintf(`{"textDocument":{"uri":%q}}`, nb.cells[0])))
	if first != "[]" {
		t.Errorf("folds of the cell opening the package: %s", first)
	}
	second := asJSON(nb.call("textDocument/foldingRange", fmt.Sprintf(`{"textDocument":{"uri":%q}}`, nb.cells[1])))
	if want := `[{"endCharacter":1,"endLine":2,"startCharacter":13,"startLine":0}]`; second != want {
		t.Errorf("folds of the cell declaring the member: %s, want %s", second, want)
	}
}

func TestInitializeAdvertisesFoldingRanges(t *testing.T) {
	w := newWireSession(t)
	result := asJSON(w.call("initialize", `{"capabilities":{}}`))
	if !strings.Contains(result, `"foldingRangeProvider":true`) {
		t.Errorf("initialize result does not advertise folding ranges: %s", result)
	}
}

func TestFoldingRangeLimitCountsOnlyTheRangesAnswered(t *testing.T) {
	t.Parallel()
	src := "part def A { part x; }\npart def B { part y; }\npackage P {\n\tpart def C {\n\t\tpart z;\n\t}\n}\n"
	client := &protocol.FoldingRangeClientCapabilities{LineFoldingOnly: new(true), RangeLimit: new(uint32(2))}
	if got, want := foldsOf(t, src, client), []string{"2-5", "3-4"}; !slices.Equal(got, want) {
		t.Errorf("folding ranges = %v, want %v", got, want)
	}
}

// A window is a notebook cell's lines: a fold another cell closes is not in it, and
// the limit is spent on the cell's own folds.
func TestFoldingRangesInAWindowAreTheOnesWhollyInside(t *testing.T) {
	t.Parallel()
	src := "package P {\n\tpart a;\n}\npart def B {\n\tpart b;\n}\n"
	pos := positionsFor([]byte(src))
	lineOnly := foldingClient{lineOnly: true, limit: 1}
	if got := foldingRanges(pos, lineOnly, lineWindow{0, 2}); len(got) != 0 {
		t.Errorf("folds of the lines before the closing brace = %v, want none", got)
	}
	got := foldingRanges(pos, lineOnly, lineWindow{3, 6})
	if len(got) != 1 || got[0].StartLine != 3 || got[0].EndLine != 4 {
		t.Errorf("folds of the second declaration's lines = %v, want 3-4", got)
	}
}
