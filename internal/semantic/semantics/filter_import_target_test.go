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

// A filtered import that rejects the one namespace it would bring under a name leaves
// the name to an outer namespace: a wildcard import of it re-exports the outer one's
// members by name lookup, which the index leaves the import to.
func TestWildcardImportBelowTheOnlyNameAFilteredImportRejects(t *testing.T) {
	m, root := buildModel(t, `
		package Meta { metadata def T; }
		package Q { package X { part def B; } }
		package P {
			package X { part def A; }
			package K { private import Q::*[@Meta::T]; package N { public import X::*; } }
		}
		package S { }
	`)
	m.resolver.Index().ExpandWildcardImports()
	from := sym(t, root, "S").Scope
	for member, want := range map[string]bool{"A": true, "B": false} {
		name := &ast.QualifiedName{Parts: []ast.NameSegment{{Text: "P"}, {Text: "K"}, {Text: "N"}, {Text: member}}}
		if _, ok := m.resolver.ResolveQualified(from, name); ok != want {
			t.Errorf("P::K::N::%s resolves = %v, want %v", member, ok, want)
		}
		// The index registers neither for name lookup to read, and answers a reader
		// of the index alone as name lookup does, with the model judging the filter.
		if held := len(m.resolver.Index().LookupQualifiedFrom("P::K::N::"+member, "")); held != 0 {
			t.Errorf("the index registers P::K::N::%s", member)
		}
		if held := len(m.resolver.Index().LookupQualified("P::K::N::" + member)); (held == 1) != want {
			t.Errorf("a reader of the index alone finds %d elements under P::K::N::%s, want found = %v", held, member, want)
		}
	}
}
