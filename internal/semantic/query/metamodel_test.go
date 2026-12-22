package query_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

func TestReflectiveMetaclassNames(t *testing.T) {
	file := source.New("types.sysml", []byte(`package Types {
		attribute value = 1;
		assert constraint checked { true }
		event occurrence event;
		action def Control { fork split; join reunite; decide choose; merge combined; }
	}`))
	p := parser.New(file)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := libs.NewModelIndex()
	idx.AddDocument(file.Name(), root)
	idx.ExpandWildcardImports()
	resolver := resolve.New(idx)
	model := semantics.NewModel(resolver)
	reader := query.NewPropertyReader(idx, resolver, model)
	lookup := func(name string) *symbols.Symbol {
		t.Helper()
		found := idx.LookupQualified("Types::" + name)
		if len(found) != 1 {
			t.Fatalf("%s: got %d symbols", name, len(found))
		}
		return found[0]
	}
	for _, tc := range []struct {
		sym  *symbols.Symbol
		name string
	}{
		{model.ValueExpression(lookup("value")), "LiteralInteger"},
		{lookup("checked"), "AssertConstraintUsage"},
		{lookup("event"), "EventOccurrenceUsage"},
		{lookup("Control::split"), "ForkNode"},
		{lookup("Control::reunite"), "JoinNode"},
		{lookup("Control::choose"), "DecisionNode"},
		{lookup("Control::combined"), "MergeNode"},
	} {
		meta := model.MetaclassOf(tc.sym)
		if meta == nil || meta.Name != tc.name {
			t.Fatalf("MetaclassOf(%v) = %v, want %s", tc.sym, meta, tc.name)
		}
		if got := query.MetamodelTypeNameOf(tc.sym); got != meta.Name {
			t.Errorf("MetamodelTypeNameOf = %q, want %q", got, meta.Name)
		}
		if got, ok := reader.Values(tc.sym, query.PropertyType); !ok || len(got) != 1 || got[0] != meta.Name {
			t.Errorf("@type = %v, %v; want [%s], true", got, ok, meta.Name)
		}
		if !query.IsMetamodelTypeName(meta.Name) {
			t.Errorf("%s is not recognized as a type filter", meta.Name)
		}
	}
}
