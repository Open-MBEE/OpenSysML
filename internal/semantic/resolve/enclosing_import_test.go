package resolve

import (
	"slices"

	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A name an enclosing namespace imports is found there before a same-named
// member owned further out (KerML 8.2.3.5.4).
func TestEnclosingImportPrecedesOuterMember(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { part def T; }
		package P {
			part def T;
			package K1 { private import Q::*; part v : T; }
			package K2 { private import Q::*; package K3 { part v : T; } }
			package K4 { public import Q::*; package K5 { part v : T; } }
			package K6 { private import Q::T; package K7 { part v : T; } }
			package K8 { private import Q::*; package K9 { package K10 { part v : T; } } }
			part def C { private import Q::*; part cInner { part v : T; } }
			part usage { private import Q::*; part uInner { part v : T; } }
			state def S { private import Q::*; state sInner { part v : T; } }
			action def A {
				action plainOuter {
					private import Q::*;
					action plainInner { part v : T; }
					action innerLoop loop { part v : T; }
				}
			}
			package Own { private import Q::*; package Mid { part def T; package In { part v : T; } } }
			package None { package NoneIn { part v : T; } }
		}
	`)
	assertNoUnresolved(t, r)

	for _, tc := range []struct{ scope, want string }{
		{"K1", "Q::T"},
		{"K3", "Q::T"},
		{"K5", "Q::T"},
		{"K7", "Q::T"},
		{"K10", "Q::T"},
		{"cInner", "Q::T"},
		{"uInner", "Q::T"},
		{"sInner", "Q::T"},
		{"plainInner", "Q::T"},
		{"innerLoop", "Q::T"},
		{"In", "P::Own::Mid::T"},
		{"NoneIn", "P::T"},
	} {
		sym, ok := r.LookupName(scopeNamed(t, r, "d.sysml", tc.scope), "T")
		if !ok {
			t.Errorf("%s: T does not resolve", tc.scope)
			continue
		}
		if got := r.registeredFQN(sym); got != tc.want {
			t.Errorf("%s: T resolves to %s, want %s", tc.scope, got, tc.want)
		}
	}
}

// A member a namespace inherits is still found before a name imported further out.
func TestInheritedMemberPrecedesOuterImport(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { part def T; }
		package P {
			private import Q::*;
			part def Base { part def T; }
			part def C :> Base { part inner { part v : T; } }
		}
	`)
	assertNoUnresolved(t, r)

	sym, ok := r.LookupName(scopeNamed(t, r, "d.sysml", "inner"), "T")
	if !ok {
		t.Fatal("T does not resolve")
	}
	if got := r.registeredFQN(sym); got != "P::Base::T" {
		t.Errorf("T resolves to %s, want P::Base::T", got)
	}
}

// The leading segment of a qualified name follows the same order: a package
// importing its own name reaches the import, not itself, and `$::` roots the name.
func TestImportedNameHidesTheImportingPackageFromItself(t *testing.T) {
	const src = `
		package U { part def V; }
		package V {
			private import U::*;
			part def G;
			part x : %s;
		}
	`
	r := resolveDoc(t, "d.sysml", fmt.Sprintf(src, "V::G"))
	if len(r.Diagnostics) != 1 || !strings.Contains(r.Diagnostics[0].Message, "V::G") {
		t.Errorf("V::G inside V: diagnostics %v, want it unresolved under U::V", r.Diagnostics)
	}

	assertNoUnresolved(t, resolveDoc(t, "d.sysml", fmt.Sprintf(src, "$::V::G")))
}

// A call reaches what its name resolves to: the calculation an enclosing
// namespace imports, not a same-named one owned further out.
func TestEnclosingImportPrecedesOuterMemberForInvocation(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { calc def f { return : ScalarValues::Integer = 2; } }
		package P {
			calc def f { return : ScalarValues::Integer = 1; }
			package K1 { private import Q::*; package In1 { attribute x = f(); } }
			package K2 { private import Q::f; package In2 { attribute x = f(); } }
			package Own { private import Q::*; package Mid { calc def f; package In3 { attribute x = f(); } } }
			package None { package In4 { attribute x = f(); } }
		}
	`)

	for _, tc := range []struct{ scope, want string }{
		{"In1", "Q::f"},
		{"In2", "Q::f"},
		{"In3", "P::Own::Mid::f"},
		{"In4", "P::f"},
	} {
		cands := r.InvocationCandidates(scopeNamed(t, r, "d.sysml", tc.scope), qn(false, "f"))
		if len(cands) != 1 {
			t.Errorf("%s: f has %d candidates, want 1", tc.scope, len(cands))
			continue
		}
		if got := r.registeredFQN(cands[0]); got != tc.want {
			t.Errorf("%s: f calls %s, want %s", tc.scope, got, tc.want)
		}
	}
}

// Imports of distinct namespaces under one name hide each other (KerML 7.2.5.4):
// a wildcard import of that name below them reads the namespace owned further out.
func TestWildcardImportBelowMutuallyHidingImports(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { package X { part def B; } }
		package R { package X { part def C; } }
		package P {
			package X { part def A; }
			package K { private import Q::X; private import R::X; package N { public import X::*; } }
			part a : K::N::A;
			part b : K::N::B;
			part c : K::N::C;
		}
	`)

	if len(r.Diagnostics) != 2 || !strings.Contains(r.Diagnostics[0].Message, "K::N::B") ||
		!strings.Contains(r.Diagnostics[1].Message, "K::N::C") {
		t.Errorf("diagnostics %v, want K::N::B and K::N::C unresolved", r.Diagnostics)
	}

	scope := scopeNamed(t, r, "d.sysml", "P")
	sym, ok := r.ResolveQualified(scope, qn(false, "K", "N", "A"))
	if !ok {
		t.Error("K::N::A does not resolve")
	} else if got := r.registeredFQN(sym); got != "P::X::A" {
		t.Errorf("K::N::A resolves to %s, want P::X::A", got)
	}
	for _, name := range []string{"B", "C"} {
		if sym, ok := r.ResolveQualified(scope, qn(false, "K", "N", name)); ok {
			t.Errorf("K::N::%s resolves to %s, want it unresolved", name, r.registeredFQN(sym))
		}
	}
}

// An alias an enclosing namespace declares or imports names the wildcard
// import's target like an import of it: the aliased namespace's members only.
func TestWildcardImportBelowAnAlias(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { package X { part def B; } }
		package M { alias X for Q::X; alias W for Q::X; }
		package P {
			package X { part def A; }
			package W { part def A; }
			package Declared { private alias X for Q::X; package N { public import X::*; } }
			package Imported { private import M::X; package N { public import X::*; } }
			package Renamed { private import M::W; package N { public import W::*; } }
		}
	`)
	assertNoUnresolved(t, r)
	r.idx.ExpandWildcardImports()

	scope := scopeNamed(t, r, "d.sysml", "P")
	for _, importer := range []string{"Declared", "Imported", "Renamed"} {
		sym, ok := r.ResolveQualified(scope, qn(false, importer, "N", "B"))
		if !ok {
			t.Errorf("%s::N::B does not resolve", importer)
		} else if got := r.registeredFQN(sym); got != "Q::X::B" {
			t.Errorf("%s::N::B resolves to %s, want Q::X::B", importer, got)
		}
		if sym, ok := r.ResolveQualified(scope, qn(false, importer, "N", "A")); ok {
			t.Errorf("%s::N::A resolves to %s, want it unresolved", importer, r.registeredFQN(sym))
		}
		for _, sym := range r.idx.LookupQualified("P::" + importer + "::N::A") {
			t.Errorf("the index holds %s under P::%s::N::A", symbols.FQNOf(sym), importer)
		}
	}
}

// A named import past a `filter` member of its namespace binds a wildcard target's
// first segment only when the filter admits what it names: the segment is otherwise
// the one found further out. Name lookup reads the one the filter decides for, and
// answers a reader of the index alone with it.
func TestWildcardImportBelowANamedImportPastAFilter(t *testing.T) {
	const src = `
		package Meta { metadata def Mark; }
		package R { package X { part def E; } }
		package Marked { package X { part def I; } }
		package P {
			package X { part def A; }
			package Rejected { private import R::X; filter @Meta::Mark; package N { public import X::*; } }
			package Admitted { private import Marked::X; filter @Meta::Mark; package N { public import X::*; } }
		}`
	p := parser.New(source.New("d.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	leaveNamesToAModel(t, markedJudge{})
	idx := symbols.NewIndexFromDoc("d.sysml", root)
	idx.ExpandWildcardImports()
	r := New(idx)
	r.SetModel(markedJudge{})
	r.ResolveDocument("d.sysml", root)
	scope := scopeNamed(t, r, "d.sysml", "P")
	for _, c := range []struct{ importer, member, want string }{
		{"Rejected", "A", "P::X::A"},
		{"Rejected", "E", ""},
		{"Admitted", "I", "Marked::X::I"},
		{"Admitted", "A", ""},
	} {
		got := ""
		if sym, ok := r.ResolveQualified(scope, qn(false, c.importer, "N", c.member)); ok {
			got = symbols.FQNOf(sym)
		}
		if got != c.want {
			t.Errorf("%s::N::%s reads %q, want %q", c.importer, c.member, got, c.want)
		}
		// The index registers neither candidate for name lookup to read, and a reader
		// of the index alone is answered as name lookup is.
		fqn := "P::" + c.importer + "::N::" + c.member
		if registered := idx.LookupQualifiedFrom(fqn, ""); len(registered) != 0 {
			t.Errorf("the index registers %s under %s", symbols.FQNOf(registered[0]), fqn)
		}
		held := ""
		for _, sym := range idx.LookupQualified(fqn) {
			held += symbols.FQNOf(sym)
		}
		if held != c.want {
			t.Errorf("a reader of the index alone finds %q under %s, want %q", held, fqn, c.want)
		}
	}
}

// A wildcard import exposes the members of the namespace name lookup finds for its
// target and no others, however an enclosing namespace binds the first segment.
func TestWildcardImportExposesWhatItsTargetNames(t *testing.T) {
	const libs = `
		package Q { package X { part def B; package Y { part def C; } private package Z { part def D; } } }
		package R { package X { part def E; package Y { part def F; } } }
		package Named { public import Q::X; }
		package Chained { public import Named::X; }
		package Mixed { private import Q::X; public import R::X; }
		package Both { private import Q::X; public import Q::X; }
		package Kept { private import Q::*; }
		package Wild { public import Q::*; }
		package WildNamed { public import Q::*; public import R::X; }
		package Aliased { alias X for Q::X; }
		package KeptWild { private import Q::*; public import R::*; }`
	for name, c := range map[string]struct {
		k, target string
		want      []string
	}{
		"named import":                  {"private import Q::X;", "X", []string{"Q::X::B", "Q::X::Y"}},
		"named import, deeper target":   {"private import Q::X;", "X::Y", []string{"Q::X::Y::C"}},
		"named import, private segment": {"private import Q::X;", "X::Z", nil},
		"wildcard import":               {"private import Q::*;", "X", []string{"Q::X::B", "Q::X::Y"}},
		"wildcard, deeper target":       {"private import Q::*;", "X::Y", []string{"Q::X::Y::C"}},
		"wildcard, private segment":     {"private import Q::*;", "X::Z", nil},
		"named below a wildcard":        {"private import Named::*;", "X", []string{"Q::X::B", "Q::X::Y"}},
		"chained below a wildcard":      {"private import Chained::*;", "X::Y", []string{"Q::X::Y::C"}},
		"chained path":                  {"", "Chained::X", []string{"Q::X::B", "Q::X::Y"}},
		"private segment on a path":     {"", "Named::X::Z", nil},
		"hiding named imports":          {"private import Q::X; private import R::X;", "X", []string{"P::X::A", "P::X::Y"}},
		"hiding pair on a path":         {"", "Mixed::X", nil},
		"hiding pair below a wildcard":  {"private import Mixed::*;", "X", []string{"P::X::A", "P::X::Y"}},
		"wildcard hiding a named":       {"private import Q::*; private import R::X;", "X", []string{"P::X::A", "P::X::Y"}},
		"wildcard and named re-export":  {"private import WildNamed::*;", "X::Y", []string{"P::X::Y::G"}},
		"one namespace twice":           {"", "Both::X", []string{"Q::X::B", "Q::X::Y"}},
		"private and public wildcards":  {"private import KeptWild::*;", "X::Y", []string{"P::X::Y::G"}},
		"private wildcard from inside":  {"private import Kept::*;", "X", []string{"P::X::A", "P::X::Y"}},
		"alias":                         {"private alias X for Q::X;", "X::Y", []string{"Q::X::Y::C"}},
		"alias below a wildcard":        {"private import Aliased::*;", "X::Y", []string{"Q::X::Y::C"}},
		"no import":                     {"", "X::Y", []string{"P::X::Y::G"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := parser.New(source.New("d.sysml", []byte(libs+`
				package P {
					package X { part def A; package Y { part def G; } }
					package K { `+c.k+` package N { public import `+c.target+`::*; } package S { } }
				}`)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := symbols.NewIndexFromDoc("d.sysml", root)
			idx.ExpandWildcardImports()
			r := New(idx)
			r.ResolveDocument("d.sysml", root)

			scope := scopeNamed(t, r, "d.sysml", "S")
			var got []string
			for _, member := range []string{"A", "B", "C", "D", "E", "F", "G", "Y", "Z"} {
				sym, ok := r.ResolveQualified(scope, qn(false, "N", member))
				if ok {
					got = append(got, symbols.FQNOf(sym))
				}
				if !ok && len(idx.LookupQualified("P::K::N::"+member)) != 0 {
					t.Errorf("the index exposes N::%s, which does not resolve", member)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("N exposes %v, want %v", got, c.want)
			}
		})
	}
}

// A wildcard import reads the namespace another import of its own namespace binds
// its target to, whichever of the two is resolved first.
func TestWildcardImportReadsASiblingImport(t *testing.T) {
	for name, n := range map[string]string{
		"named":         "private import R::X; public import X::*;",
		"named after":   "public import X::*; private import R::X;",
		"wildcard":      "private import R::*; public import X::*;",
		"deeper target": "private import R::X; public import X::Y::*;",
	} {
		t.Run(name, func(t *testing.T) {
			r := resolveDoc(t, "d.sysml", `
				package Q { package X { part def B; package Y { part def B; } } }
				package R { package X { part def E; package Y { part def E; } } }
				package P {
					package X { part def A; package Y { part def A; } }
					package K { private import Q::X; package N { `+n+` } package S { } }
				}`)
			scope := scopeNamed(t, r, "d.sysml", "S")
			if sym, ok := r.ResolveQualified(scope, qn(false, "N", "E")); !ok || !strings.HasPrefix(symbols.FQNOf(sym), "R::X::") {
				t.Errorf("N::E = %v, %t; want the member of R::X", sym, ok)
			}
			for _, other := range []string{"A", "B"} {
				if sym, ok := r.ResolveQualified(scope, qn(false, "N", other)); ok {
					t.Errorf("N::%s resolves to %s, want unresolved", other, symbols.FQNOf(sym))
				}
			}
		})
	}
}

// An enclosing namespace's import, suspended while it asks the nested namespace
// for its own first segment, still binds the nested wildcard import's target.
func TestWildcardImportReadsASuspendedEnclosingImport(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package R { package X { part def E; } }
		package P {
			package X { part def A; }
			package K {
				private import R::X; public import N::*;
				package N { public import X::*; }
			}
			package S { }
		}`)
	scope := scopeNamed(t, r, "d.sysml", "S")
	for _, path := range [][]string{{"K", "N", "E"}, {"K", "E"}} {
		if sym, ok := r.ResolveQualified(scope, qn(false, path...)); !ok || symbols.FQNOf(sym) != "R::X::E" {
			t.Errorf("%s = %v, %t; want R::X::E", strings.Join(path, "::"), sym, ok)
		}
	}
	for _, path := range [][]string{{"K", "N", "A"}, {"K", "A"}} {
		if sym, ok := r.ResolveQualified(scope, qn(false, path...)); ok {
			t.Errorf("%s resolves to %s, want unresolved", strings.Join(path, "::"), symbols.FQNOf(sym))
		}
	}
}

// Two imports of one namespace that each lead with a name the other could bind
// read it as though neither stood there, in either order.
func TestImportsLeadingWithOneNameBindItOutsideBoth(t *testing.T) {
	for _, imports := range []string{
		"private import Lib; private import Lib::*;",
		"private import Lib::*; private import Lib;",
	} {
		r := resolveDoc(t, "d.sysml", `
			package Lib { part def A; package Lib { part def A2; } }
			package P { `+imports+` }`)
		scope := scopeNamed(t, r, "d.sysml", "P")
		if sym, ok := r.LookupName(scope, "A"); !ok || symbols.FQNOf(sym) != "Lib::A" {
			t.Errorf("%s: A = %v, %t; want Lib::A", imports, sym, ok)
		}
		if sym, ok := r.LookupName(scope, "A2"); ok {
			t.Errorf("%s: A2 resolves to %s, want unresolved", imports, symbols.FQNOf(sym))
		}
	}
}

// An import that cannot bring a name does not stand between it and the sibling
// import that binds it, in either order.
func TestImportLedByANameItCannotBringReadsTheSiblingImport(t *testing.T) {
	for _, imports := range []string{
		"private import X::Z; private import X::X;",
		"private import X::X; private import X::Z;",
	} {
		r := resolveDoc(t, "d.sysml", `
			package X { part def Z; package X { part def Z; } }
			package P { `+imports+` }`)
		scope := scopeNamed(t, r, "d.sysml", "P")
		for name, want := range map[string]string{"Z": "X::X::Z", "X": "X::X"} {
			if sym, ok := r.LookupName(scope, name); !ok || symbols.FQNOf(sym) != want {
				t.Errorf("%s: %s = %v, %t; want %s", imports, name, sym, ok, want)
			}
		}
	}
}

// A wildcard import whose target is an alias its own namespace declares reads
// the aliased namespace's members, as one declared further out does.
func TestWildcardImportBelowAnAliasOfItsOwnNamespace(t *testing.T) {
	for _, target := range []string{"X::*", "Z::*", "X::Y::*"} {
		r := resolveDoc(t, "d.sysml", `
			package R { package X { part def E; package Y { part def E; } } }
			package P {
				package X { part def A; package Y { part def A; } }
				package N { private alias X for R::X; private alias Z for R::X; public import `+target+`; }
				package S { }
			}`)
		want := "R::" + strings.TrimSuffix(strings.Replace(target, "Z", "X", 1), "*") + "E"
		for _, scope := range []string{"N", "S"} {
			path := []string{"E"}
			if scope == "S" {
				path = []string{"N", "E"}
			}
			if sym, ok := r.ResolveQualified(scopeNamed(t, r, "d.sysml", scope), qn(false, path...)); !ok || symbols.FQNOf(sym) != want {
				t.Errorf("%s: %s from %s = %v, %t; want %s", target, strings.Join(path, "::"), scope, sym, ok, want)
			}
		}
		if sym, ok := r.ResolveQualified(scopeNamed(t, r, "d.sysml", "S"), qn(false, "N", "A")); ok {
			t.Errorf("%s: N::A = %v; want it unresolved", target, sym)
		}
	}
}

// A wildcard import left to name lookup may bring any name, so the index binds no
// segment past it: N exposes its own `import Q::*`'s X, not an enclosing namespace's.
func TestWildcardImportBesideOneLeftToNameLookup(t *testing.T) {
	for _, inK := range []string{
		"private import Q;",
		"public import R::*; private import Q;",
		"private import Q; public import R::*;",
		"private import Q::*; private import Q;",
	} {
		r := resolveDoc(t, "d.sysml", `
			package Q { package X { part def B; } }
			package R { package X { part def E; } }
			package P {
				package X { part def A; }
				package K { `+inK+` package N { private import Q::*; public import X::*; } }
				package S { }
			}`)
		r.idx.ExpandWildcardImports()
		outside := scopeNamed(t, r, "d.sysml", "S")
		for member, want := range map[string]string{"A": "", "B": "Q::X::B", "E": ""} {
			got := ""
			if sym, ok := r.ResolveQualified(outside, qn(false, "K", "N", member)); ok {
				got = symbols.FQNOf(sym)
			}
			if got != want {
				t.Errorf("K { %s }: K::N::%s = %q, want %q", inK, member, got, want)
			}
			for _, sym := range r.idx.LookupQualified("P::K::N::" + member) {
				if symbols.FQNOf(sym) != want {
					t.Errorf("K { %s }: the index holds %s under P::K::N::%s", inK, symbols.FQNOf(sym), member)
				}
			}
		}
	}
}

// Beside a wildcard import whose target only name lookup follows, the index holds
// under N what name lookup reads there for N's `public import Q::*`.
func TestIndexHoldsWhatNameLookupReadsBesideAnImportOnlyItFollows(t *testing.T) {
	const libs = `
		package Q { part def B; }
		package R { package Has { package Q { part def Z; } } }
		package Names { public import R::Has; }
		package Carry { public import R::Has::*; }`
	const outer, brought = "Q::B", "R::Has::Q::Z"
	for _, c := range []struct{ inK, inN, want string }{
		// Name lookup reads no Q through a Has that only an import or an alias beside it binds.
		{"", "private import R::Has; public import Has::*;", outer},
		{"", "private import R::Has; private import Has::*;", outer},
		{"", "private alias Has for R::Has; public import Has::*;", outer},
		{"", "private alias A for R::Has; public import A::*;", outer},
		{"", "private import Names::Has; public import Has::*;", outer},
		{"", "private import Names::*; public import Has::*;", outer},
		{"private import R::Has;", "public import Has::*;", outer},
		{"private import R::Has;", "private import Has::*;", outer},
		{"private import Names::*;", "public import Has::*;", outer},
		{"private import R::Has; private import Has::*;", "", outer},
		{"private import R::Has; public import Has::*;", "", outer},
		// It reads the Q brought through a first segment declared further out.
		{"private import R;", "private import R::Has::*;", brought},
		{"private import R;", "public import R::Has::*;", brought},
		{"private alias A for R::Has;", "public import A::*;", brought},
		{"private import R; private import R::Has::*;", "", brought},
		{"private import R::Has; private alias A for Has;", "public import A::*;", brought},
		{"", "private import $::Carry; public import Carry::*;", brought},
		{"", "public import R::Has::*;", brought},
		{"", "private import Carry::*;", brought},
	} {
		p := parser.New(source.New("d.sysml", []byte(libs+`
			package P { package K { `+c.inK+` package N { `+c.inN+` public import Q::*; } package S { } } }`)))
		root := p.ParseFile()
		if len(p.Diagnostics) != 0 {
			t.Fatalf("parse diagnostics: %v", p.Diagnostics)
		}
		idx := symbols.NewIndexFromDoc("d.sysml", root)
		idx.ExpandWildcardImports()
		r := New(idx)
		r.ResolveDocument("d.sysml", root)
		outside := scopeNamed(t, r, "d.sysml", "S")
		for _, member := range []string{"B", "Z"} {
			want := ""
			if strings.HasSuffix(c.want, "::"+member) {
				want = c.want
			}
			read := ""
			if sym, ok := r.ResolveQualified(outside, qn(false, "N", member)); ok {
				read = symbols.FQNOf(sym)
			}
			var held []string
			for _, sym := range idx.LookupQualified("P::K::N::" + member) {
				held = append(held, symbols.FQNOf(sym))
			}
			if read != want || strings.Join(held, ",") != want {
				t.Errorf("K { %s } N { %s }: N::%s reads %q and the index holds %q, want %q", c.inK, c.inN, member, read, held, want)
			}
		}
	}
}

// A name an action definition imports is read in its own body's loop guards, branch
// bodies and nested bodies before a same-named member owned further out (issue 2666).
func TestActionBodyImportPrecedesOuterMemberInGuardsAndBranches(t *testing.T) {
	const model = `
		package Q { part def T { attribute q; } part k : T; }
		package P {
			part def U { attribute p; }
			part k : U;
			action def A {
				private import Q::*;
				%s
			}
		}
	`
	for _, line := range []string{
		"attribute a = k.q;",
		"while k.q < 3 { }",
		"loop { } until k.q > 3;",
		"if true { attribute b = k.q; }",
		"if k.q < 3 { }",
		"action n { attribute b = k.q; }",
		"loop { attribute b = k.q; }",
		"while true { attribute b = k.q; }",
	} {
		assertNoUnresolved(t, resolveDoc(t, "d.sysml", fmt.Sprintf(model, line)))
		outer := strings.Replace(line, "k.q", "k.p", 1)
		if r := resolveDoc(t, "d.sysml", fmt.Sprintf(model, outer)); len(r.Diagnostics) != 1 {
			t.Errorf("%s: want one diagnostic for the outer member's feature, got %v", outer, r.Diagnostics)
		}
	}
}

// leaveNamesToAModel registers for the test a name lookup judging filters with model,
// as the semantic model registers itself.
func leaveNamesToAModel(t *testing.T, model MemberLookup) {
	t.Helper()
	replaced := symbols.RegisterNameLookup(func(idx *symbols.Index) symbols.NameLookup {
		r := New(idx)
		r.SetModel(model)
		return r.LeftToLookup
	})
	t.Cleanup(func() { symbols.RegisterNameLookup(replaced) })
}

// A member an enclosing type inherits is found there before a same-named member
// owned further out: each namespace answers with its inherited memberships
// (KerML 8.2.3.5.3) before the one around it is asked (8.2.3.5.4).
func TestEnclosingInheritedMemberPrecedesOuterMember(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { part def T; }
		package P {
			part def T;
			part def Base { part def T; }
			part def D :> Base { part dInner { part v : T; } }
			part def D2 :> Base { part d2 { part d3 { part v : T; } } }
			part def D4 :> Base { part def N { part v : T; } }
			part def D5 :> Base { package K { part v : T; } }
			package Imp { private import Q::*; part def E :> Base { part eInner { part v : T; } } }
			part def F :> Base { private import Q::*; part fInner { part v : T; } }
			part def G { part def T; part gMid :> gBase { part gInner { part v : T; } } part gBase { part def T; } }
			part def Plain { part pInner { part v : T; } }
		}
	`)
	assertNoUnresolved(t, r)

	for _, tc := range []struct{ scope, want string }{
		{"dInner", "P::Base::T"},
		{"d3", "P::Base::T"},
		{"N", "P::Base::T"},
		{"K", "P::Base::T"},
		{"eInner", "P::Base::T"},
		{"fInner", "P::Base::T"},
		{"gInner", "P::G::gBase::T"},
		{"pInner", "P::T"},
	} {
		sym, ok := r.LookupName(scopeNamed(t, r, "d.sysml", tc.scope), "T")
		if !ok {
			t.Errorf("%s: T does not resolve", tc.scope)
			continue
		}
		if got := r.Index().GetFQN(sym); got != tc.want {
			t.Errorf("%s: T resolves to %s, want %s", tc.scope, got, tc.want)
		}
	}
}

// A call reaches what its name resolves to: the calculation an enclosing type
// inherits, not a same-named one owned further out.
func TestEnclosingInheritedMemberPrecedesOuterMemberForInvocation(t *testing.T) {
	r := resolveDoc(t, "d.sysml", `
		package Q { calc def f { return : ScalarValues::Integer = 3; } }
		package P {
			calc def f { return : ScalarValues::Integer = 1; }
			part def Base { calc f { return : ScalarValues::Integer = 2; } }
			part def D :> Base { part dInner { attribute x = f(); } }
			part def D2 :> Base { part d2 { part d3 { attribute x = f(); } } }
			package Imp { private import Q::*; part def E :> Base { part eInner { attribute x = f(); } } }
			part def F :> Base { private import Q::*; part fInner { attribute x = f(); } }
			part def G { private import Q::*; part gMid { part gInner { attribute x = f(); } } }
			part def Plain { part pInner { attribute x = f(); } }
		}
	`)

	for _, tc := range []struct{ scope, want string }{
		{"dInner", "P::Base::f"},
		{"d3", "P::Base::f"},
		{"eInner", "P::Base::f"},
		{"fInner", "P::Base::f"},
		{"gInner", "Q::f"},
		{"pInner", "P::f"},
	} {
		scope := scopeNamed(t, r, "d.sysml", tc.scope)
		cands := r.InvocationCandidates(scope, qn(false, "f"))
		if len(cands) != 1 {
			t.Errorf("%s: f has %d candidates, want 1", tc.scope, len(cands))
			continue
		}
		if got := r.Index().GetFQN(cands[0]); got != tc.want {
			t.Errorf("%s: f calls %s, want %s", tc.scope, got, tc.want)
		}
		if sym, ok := r.LookupName(scope, "f"); !ok || sym != cands[0] {
			t.Errorf("%s: f calls %s, which is not what the name resolves to", tc.scope, r.Index().GetFQN(cands[0]))
		}
	}
}
