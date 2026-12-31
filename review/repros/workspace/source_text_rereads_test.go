//go:build review_repro

package workspace_repro

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

type countingSource struct{ reads int }

func (c *countingSource) List() []string { return []string{"lib.sysml"} }
func (c *countingSource) Read(string) ([]byte, error) {
	c.reads++
	return []byte("package Lib {\n\tpart def Rig {\n\t\tdoc /* A Rig holds instruments. */\n\t}\n}\n"), nil
}

// Workspace.sourceText builds a new libs.Text lookup on every call. For a
// library source that is not the snapshot source (WithLibrarySource with a
// directory or other Source), libs.Text makes a fresh libraryText each time, so
// every TextAt/render/analysis re-reads the library file from the source. One
// Workspace should read each library file once.
func TestSourceTextReadsLibraryFileOnce(t *testing.T) {
	const text = "package Lib {\n\tpart def Rig {\n\t\tdoc /* A Rig holds instruments. */\n\t}\n}\n"
	src := &countingSource{}
	root := parser.New(source.New("lib.sysml", []byte(text))).ParseFile()
	idx := symbols.NewIndex()
	idx.AddDocumentWithKind("lib.sysml", root, source.KindSysML)
	idx.MarkLibraryDocument("lib.sysml", symbols.LibraryDocument{Tier: symbols.TierLibrary, Digest: symbols.TextDigest([]byte(text))})
	idx.ExpandWildcardImports()
	ws := model.NewWorkspaceWithIndex(idx, model.WithLibrarySource(src))
	ws.Open("use.sysml", []byte("package Use { part r : Lib::Rig; }"), 1)
	ws.Diagnostics("use.sysml")
	for i := 0; i < 5; i++ {
		_ = ws.Read(func(r *model.Reading) error {
			_ = r.TextAt("lib.sysml", source.Span{})
			return nil
		})
	}
	if src.reads > 1 {
		t.Fatalf("library source was read %d times for 5 reads of one document, want it read once and cached", src.reads)
	}
}
