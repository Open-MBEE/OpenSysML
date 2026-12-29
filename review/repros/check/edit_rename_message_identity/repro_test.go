//go:build review_repro

package repro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func TestRenameOnModelWithNamedDiagnostic(t *testing.T) {
	src := []byte("package P {\n    part def A :> B;\n    part def B :> A;\n}\n")
	sf := source.New("p.sysml", src)
	p := parser.New(sf)
	root := p.ParseFile()
	idx := libs.NewModelIndex()
	idx.ExpandWildcardImports()
	idx.AddDocument("p.sysml", root)
	idx.ExpandWildcardImports()
	m := edit.Model{
		Source: sf, Root: root, Index: idx,
		SemDiags: passes.Analyze("p.sysml", root, parser.AsDiagnostics(p.Diagnostics, p.Warnings), idx),
		NewIndex: func() *symbols.Index {
			n := libs.NewModelIndex()
			n.ExpandWildcardImports()
			return n
		},
	}
	_, err := edit.Apply(m, []edit.Operation{edit.Rename("P::A", "C")})
	if err != nil {
		if e, ok := err.(*edit.Error); ok {
			for _, d := range e.Diagnostics {
				t.Logf("reported as introduced: %s: %s", d.Code, d.Message)
			}
		}
		t.Errorf("rename refused on an already-invalid model: %v", err)
	}
}
