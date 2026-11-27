package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A filtered import that rejects a namespace does not hide the one a named import
// brings under the same name: a wildcard import of that name re-exports the named
// import's members, and neither the rejected namespace's nor an outer one's.
func TestWildcardImportBelowANameAFilteredImportRejects(t *testing.T) {
	m, root := buildModel(t, `
		package Meta { metadata def T; }
		package Q { package X { part def B; } }
		package R { package X { part def E; } }
		package P {
			package X { part def A; }
			package K { private import Q::*[@Meta::T]; private import R::X; package N { public import X::*; } }
		}
		package S { }
	`)
	m.resolver.Index().ExpandWildcardImports()
	from := sym(t, root, "S").Scope
	for member, want := range map[string]bool{"A": false, "B": false, "E": true} {
		name := &ast.QualifiedName{Parts: []ast.NameSegment{{Text: "P"}, {Text: "K"}, {Text: "N"}, {Text: member}}}
		if _, ok := m.resolver.ResolveQualified(from, name); ok != want {
			t.Errorf("P::K::N::%s resolves = %v, want %v", member, ok, want)
		}
	}
}
