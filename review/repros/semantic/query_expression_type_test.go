//go:build review_repro

package semanticrepro_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestQueryMetamodelTypeOfExpressionElement(t *testing.T) {
	idx := symbols.NewIndex()
	lib := filepath.Join("..", "..", "..", "internal", "workspace", "libs", "stdlib")
	if err := filepath.WalkDir(lib, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if ext := filepath.Ext(path); ext != ".sysml" && ext != ".kerml" {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		idx.AddDocument(path, parser.New(source.New(path, data)).ParseFile())
		return nil
	}); err != nil {
		t.Fatalf("load stdlib: %v", err)
	}
	const src = `package P { attribute a = 1; }`
	p := parser.New(source.New("e.sysml", []byte(src)))
	root := p.ParseFile()
	idx.AddDocument("e.sysml", root)
	idx.ExpandWildcardImports()
	r := resolve.New(idx)
	m := semantics.NewModel(r)
	r.SetModel(m)
	a, ok := idx.LookupQualified("P::a")[0], true
	if !ok {
		t.Fatal("a not found")
	}
	expr := m.ValueExpression(a)
	if expr == nil {
		t.Fatal("no value expression")
	}
	want := ""
	if meta := m.MetaclassOf(expr); meta != nil {
		want = meta.Name
	}
	if got := query.MetamodelTypeNameOf(expr); got != want {
		t.Errorf("@type of LiteralInteger expression = %q; Model.MetaclassOf says %q", got, want)
	}
}
