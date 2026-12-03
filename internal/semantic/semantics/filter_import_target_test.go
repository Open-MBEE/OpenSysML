package semantics

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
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

// A recursive import of a name a filter leaves to an outer namespace brings that
// namespace's members whatever import its own namespace states first: the alias a
// filter's own names read the name through is not kept for the import's target.
// A reader of the index alone finds what either import brings, as name lookup does.
func TestRecursiveImportBelowAnAliasAFilterRejects(t *testing.T) {
	for _, imports := range []string{
		"public import U::*; public import X::**[@Meta::Mark];",
		"public import X::**[@Meta::Mark]; public import U::*;",
		"public import U::*; public import X::*[@Meta::Mark];",
	} {
		m, root := buildModel(t, `
			package Meta { metadata def Mark; }
			package R { package X { part def B; #Meta::Mark part def M; } }
			package U { part def UA; }
			package Q { alias X for R::X; }
			package P {
				package X { part def A; #Meta::Mark part def AM; }
				package K { private import Q::X; filter @Meta::Mark; package N { `+imports+` } }
			}
			package S { }
		`)
		m.resolver.Index().ExpandWildcardImports()
		from := sym(t, root, "S").Scope
		for member, want := range map[string]bool{"AM": true, "UA": true, "A": false, "B": false, "M": false} {
			name := &ast.QualifiedName{Parts: []ast.NameSegment{{Text: "P"}, {Text: "K"}, {Text: "N"}, {Text: member}}}
			if _, ok := m.resolver.ResolveQualified(from, name); ok != want {
				t.Errorf("%s: P::K::N::%s resolves = %v, want %v", imports, member, ok, want)
			}
			if held := len(m.resolver.Index().LookupQualified("P::K::N::" + member)); (held == 1) != want {
				t.Errorf("%s: a reader of the index alone finds %d elements under P::K::N::%s, want found = %v", imports, held, member, want)
			}
		}
	}
}

// A reader of the index alone finds what a filtered wildcard import admits and not
// what it rejects: the index asks name lookup, which evaluates the filter.
func TestIndexReaderDoesNotReadPastAFilteredWildcardImport(t *testing.T) {
	m, _ := buildModel(t, `
		package Meta { metadata def Safety; }
		package Lib { part def Radio; #Meta::Safety part def Brake; }
		package App { public import Lib::*[@Meta::Safety]; }
		package Gated { public import Lib::*; filter @Meta::Safety; }
		package Open { public import Lib::*[@Meta::Safety]; public import Lib::*; }
	`)
	idx := m.resolver.Index()
	idx.ExpandWildcardImports()
	for fqn, want := range map[string]bool{
		"App::Brake":   true,
		"App::Radio":   false,
		"Gated::Brake": true,
		"Gated::Radio": false,
		"Open::Brake":  true,
		"Open::Radio":  true,
	} {
		if held := len(idx.LookupQualified(fqn)); (held == 1) != want {
			t.Errorf("a reader of the index alone finds %d elements under %s, want found = %v", held, fqn, want)
		}
	}
}

// A reader of the index alone finds nothing under a name that an import the index
// registers and one it left to name lookup both bring, each a different element:
// name lookup hides both, whichever import comes first and however deep the second reads.
func TestIndexReaderAsksNameLookupForANameAnotherImportAlsoRegisters(t *testing.T) {
	for _, imports := range []string{
		"public import A::*; public import X::*;",
		"public import X::*; public import A::*;",
		"public import A::*; public import X::**;",
		"public import X::**; public import A::*;",
	} {
		m, root := buildModel(t, `
			package Meta { metadata def Mark; }
			package A { part def Radio; part def Only; }
			package R { #Meta::Mark package X { part def Radio; part def Else; } }
			package P {
				package K { private import R::X; filter @Meta::Mark; package N { `+imports+` } }
			}
			package S { }
		`)
		m.resolver.Index().ExpandWildcardImports()
		from := sym(t, root, "S").Scope
		for member, want := range map[string]bool{"Radio": false, "Only": true, "Else": true} {
			name := &ast.QualifiedName{Parts: []ast.NameSegment{{Text: "P"}, {Text: "K"}, {Text: "N"}, {Text: member}}}
			if _, ok := m.resolver.ResolveQualified(from, name); ok != want {
				t.Errorf("%s: P::K::N::%s resolves = %v, want %v", imports, member, ok, want)
			}
			if held := len(m.resolver.Index().LookupQualified("P::K::N::" + member)); (held == 1) != want {
				t.Errorf("%s: a reader of the index alone finds %d elements under P::K::N::%s, want found = %v", imports, held, member, want)
			}
		}
	}
}

// The index registers nothing a recursive or a named import brings, in the namespace
// stating it or in one importing that namespace's members, so a reader of the index
// alone is answered by name lookup there: it finds what such an import brings, and
// not a name another import brings a different element under.
func TestIndexReaderAsksNameLookupBelowAnImportOfARecursiveImporter(t *testing.T) {
	m, root := buildModel(t, `
		package X { part def Top; part def Twice; package Inner { part def Nested; } }
		package A { part def Twice; part def Only; }
		package M { public import X::**; }
		package Hidden { private import X::**; }
		package App { public import M::*; public import A::*; }
		package Far { public import App::*; }
		package Past { public import Hidden::*; }
		package Named { public import M::Nested; }
		package Beside { public import M::Nested; public import A::*; }
		package B { part def Only; }
		package Pair { public import B::Only; public import A::*; }
		package S { }
	`)
	idx := m.resolver.Index()
	idx.ExpandWildcardImports()
	from := sym(t, root, "S").Scope
	for fqn, want := range map[string]bool{
		"M::Nested":   true,
		"App::Top":    true,
		"App::Nested": true,
		"App::Only":   true,
		"App::Twice":  false,
		"Far::Nested": true,
		"Far::Twice":  false,
		"Past::Top":   false,
		// A named import, which the index does not follow either.
		"Named::Nested":  true,
		"Beside::Nested": true,
		"Beside::Only":   true,
		"Pair::Only":     false,
		"Pair::Twice":    true,
	} {
		name := &ast.QualifiedName{}
		for part := range strings.SplitSeq(fqn, "::") {
			name.Parts = append(name.Parts, ast.NameSegment{Text: part})
		}
		if _, ok := m.resolver.ResolveQualified(from, name); ok != want {
			t.Errorf("%s resolves = %v, want %v", fqn, ok, want)
		}
		if held := len(idx.LookupQualified(fqn)); (held == 1) != want {
			t.Errorf("a reader of the index alone finds %d elements under %s, want found = %v", held, fqn, want)
		}
	}
}

// A wildcard import carries onward what a named import of its target brings, which the index does not
// register: a reader of the index alone is answered by name lookup there, by each import's visibility.
func TestIndexReaderAsksNameLookupBelowAWildcardImportOfANamedImporter(t *testing.T) {
	m, root := buildModel(t, `
		package X { part def Top; package Inner { part def Nested; } }
		package M { public import X::**; }
		package A { part def Only; part def Plain; part def Twice; }
		package B { part def Twice; }
		package Both { public import M::Nested; public import A::*; }
		package Far { public import Both::*; }
		package Farther { public import Far::*; }
		package Named { public import A::Plain; }
		package Past { public import Named::*; }
		package Hidden { private import M::Nested; private import A::Plain; }
		package Out { public import Hidden::*; }
		package All { public import all Hidden::*; }
		package Hides { public import B::Twice; }
		package Clash { public import Hides::*; public import A::*; }
		package S { }
	`)
	idx := m.resolver.Index()
	idx.ExpandWildcardImports()
	from := sym(t, root, "S").Scope
	for fqn, want := range map[string]string{
		"Both::Nested":    "X::Inner::Nested",
		"Far::Only":       "A::Only",
		"Far::Nested":     "X::Inner::Nested",
		"Far::Top":        "",
		"Farther::Nested": "X::Inner::Nested",
		"Past::Plain":     "A::Plain",
		"Out::Nested":     "",
		"Out::Plain":      "",
		"All::Nested":     "X::Inner::Nested",
		"All::Plain":      "A::Plain",
		// Two imports bring different elements under the name, so neither is read.
		"Clash::Twice": "",
		"Clash::Only":  "A::Only",
	} {
		name := &ast.QualifiedName{}
		for part := range strings.SplitSeq(fqn, "::") {
			name.Parts = append(name.Parts, ast.NameSegment{Text: part})
		}
		if _, ok := m.resolver.ResolveQualified(from, name); ok != (want != "") {
			t.Errorf("%s resolves = %v, want %v", fqn, ok, want != "")
		}
		held := idx.LookupQualified(fqn)
		if want == "" {
			if len(held) == 1 {
				t.Errorf("a reader of the index alone finds %s under %s, want none", idx.GetFQN(held[0]), fqn)
			}
			continue
		}
		if len(held) != 1 || idx.GetFQN(held[0]) != want {
			t.Errorf("a reader of the index alone finds %d elements under %s, want %s", len(held), fqn, want)
		}
	}
}

// A namespace's own member is what its name reads, whatever the namespace imports:
// a reader of the index alone finds it, private or not, beside a recursive import, a
// named import and an import a filter decides.
func TestIndexReaderFindsANamespacesOwnMemberBesideAnImportLeftToNameLookup(t *testing.T) {
	m, _ := buildModel(t, `
        package Meta { metadata def Mark; }
        package Lib { part def Top; part def Shared; package Inner { part def Deep; } }
        package R { #Meta::Mark package X { part def Shared; } }
        package Rec { private part def Hidden; part def Shared; public import Lib::**; }
        package Far { private part def Hidden; public import Rec::*; }
        package Named { private part def Hidden; part def Shared; public import Lib::Shared; }
        package K { private import R::X; filter @Meta::Mark;
            package N { private part def Hidden; part def Shared; public import X::*; } }
    `)
	idx := m.resolver.Index()
	idx.ExpandWildcardImports()
	for _, fqn := range []string{
		"Rec::Hidden", "Rec::Shared", "Far::Hidden", "Named::Hidden", "Named::Shared", "K::N::Hidden", "K::N::Shared",
	} {
		if held := idx.LookupQualified(fqn); len(held) != 1 || idx.GetFQN(held[0]) != fqn {
			t.Errorf("a reader of the index alone finds %d elements under %s, want the namespace's own", len(held), fqn)
		}
	}
}

// What name lookup reads a name as is kept for the index as it stands: reading the
// name again asks nothing of name lookup, and a change to the index drops the answer.
func TestIndexReaderKeepsWhatNameLookupReadsUntilTheIndexChanges(t *testing.T) {
	m, _ := buildModel(t, `
		package Lib { part def Top; package Inner { part def Deep; } }
		package Rec { public import Lib::**; }
	`)
	idx := m.resolver.Index()
	idx.ExpandWildcardImports()
	asked := 0
	over := symbols.RegisterNameLookup(nil)
	symbols.RegisterNameLookup(func(view *symbols.Index) symbols.NameLookup {
		lookup := over(view)
		return func(ns *symbols.Symbol, name string) []*symbols.Symbol {
			asked++
			return lookup(ns, name)
		}
	})
	t.Cleanup(func() { symbols.RegisterNameLookup(over) })
	for range 3 {
		if held := idx.LookupQualified("Rec::Deep"); len(held) != 1 || idx.GetFQN(held[0]) != "Lib::Inner::Deep" {
			t.Fatalf("a reader of the index alone finds %d elements under Rec::Deep, want Lib::Inner::Deep", len(held))
		}
	}
	if asked != 1 {
		t.Errorf("three reads of Rec::Deep ask name lookup %d times, want once", asked)
	}
	if allocs := testing.AllocsPerRun(100, func() { idx.LookupQualified("Rec::Deep") }); allocs != 0 {
		t.Errorf("a repeated read of Rec::Deep allocates %.2f objects, want none", allocs)
	}
	addTestDoc(t, idx, "more.sysml", "package More { part def Extra; }")
	idx.ExpandWildcardImports()
	if idx.LookupQualified("Rec::Deep"); asked != 2 {
		t.Errorf("a read of Rec::Deep after the index changed asks name lookup %d times in all, want twice", asked)
	}
}

// A named import is read below a wildcard import by each route that reaches its namespace: an
// `import all` after a plain import of the same namespace, and a target a filter decides.
func TestIndexReaderAsksNameLookupForANamedImportByEachRouteThatReachesIt(t *testing.T) {
	m, root := buildModel(t, `
		package Meta { metadata def Mark; }
		package A { part def Plain; part def Other; package In { part def Deep; } }
		package Hidden { private import A::Plain; }
		package Rec { private import A::**; }
		package Both { public import Rec::*; public import all Rec::*; }
		package Out { public import Hidden::*; }
		package Twice { public import Out::*; public import all Hidden::*; }
		package Same { public import Hidden::*; public import all Hidden::*; }
		package R { #Meta::Mark package X { public import A::Plain; private import A::Other; } }
		package K { private import R::X; filter @Meta::Mark; package N { public import X::*; } }
		package Past { public import K::N::*; }
		package S { }
	`)
	idx := m.resolver.Index()
	idx.ExpandWildcardImports()
	from := sym(t, root, "S").Scope
	for fqn, want := range map[string]string{
		"Out::Plain":   "",
		"Twice::Plain": "A::Plain",
		"Same::Plain":  "A::Plain",
		"K::N::Plain":  "A::Plain",
		"K::N::Other":  "",
		"Past::Plain":  "A::Plain",
		"Past::Other":  "",
	} {
		name := &ast.QualifiedName{}
		for part := range strings.SplitSeq(fqn, "::") {
			name.Parts = append(name.Parts, ast.NameSegment{Text: part})
		}
		if _, ok := m.resolver.ResolveQualified(from, name); ok != (want != "") {
			t.Errorf("%s resolves = %v, want %v", fqn, ok, want != "")
		}
		held := idx.LookupQualified(fqn)
		if want == "" {
			if len(held) != 0 {
				t.Errorf("a reader of the index alone finds %s under %s, want none", idx.GetFQN(held[0]), fqn)
			}
			continue
		}
		if len(held) != 1 || idx.GetFQN(held[0]) != want {
			t.Errorf("a reader of the index alone finds %d elements under %s, want %s", len(held), fqn, want)
		}
	}
}
