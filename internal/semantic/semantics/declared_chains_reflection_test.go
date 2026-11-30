package semantics

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A feature's `chains` clauses reflect as the features validation resolves them to (KerML 8.2.3.5.2):
// named or nameless, a link qualified at any position; a later clause's leading name is a member only.
func TestDeclaredChainsReflectTheirLinks(t *testing.T) {
	const src = `package K {
	classifier G { feature z; }
	classifier F { feature a : G; }
	classifier B { feature f : F; }
	feature b : B;
	package P { feature x : F; }
	classifier C {
		feature x;
		feature one chains b;
		feature two chains b.f;
		feature three chains b.f.a;
		feature qualifiedFirst chains P::x.a;
		feature qualifiedMiddle chains b.B::f.a;
		feature qualifiedLast chains b.f.F::a;
		feature qualifiedAll chains K::b.B::f.F::a;
		feature laterClause chains b chains f.a;
		feature laterQualified chains b chains f.F::a;
		feature laterQualifiedFirst chains b chains B::f.a;
		feature laterQualifiedMiddle chains b chains f.F::a.z;
		feature laterSingleQualified chains b.f chains F::a;
		feature threeClauses chains b chains f chains a;
		feature chains b.f;
	}
}
`
	bf := []string{"K::b", "K::B::f"}
	bfa := append(append([]string(nil), bf...), "K::F::a")
	rows := []struct {
		name string
		want []string
		// written is the number of features the clauses are written as, resolved or not.
		written int
	}{
		{"one", []string{"K::b"}, 1},
		{"two", bf, 2},
		{"three", bfa, 3},
		{"qualifiedFirst", []string{"K::P::x", "K::F::a"}, 2},
		{"qualifiedMiddle", bfa, 3},
		{"qualifiedLast", bfa, 3},
		{"qualifiedAll", bfa, 3},
		{"laterClause", bfa, 3},
		{"laterQualified", bfa, 3},
		{"laterQualifiedFirst", []string{"K::b"}, 3},
		{"laterQualifiedMiddle", append(append([]string(nil), bfa...), "K::G::z"), 4},
		{"laterSingleQualified", bf, 3},
		{"threeClauses", bfa, 3},
		{"", bf, 2},
	}
	// The source model and its record agree: a record carries each clause's features by position.
	for i, fixture := range reflectiveFixtures(t, "chains.kerml", source.KindKerML, src) {
		form := []string{"source", "record"}[i]
		owner := nestedSym(t, fixture.root, "K::C")
		for _, row := range rows {
			var sym *symbols.Symbol
			if row.name != "" {
				sym = nestedSym(t, fixture.root, "K::C::"+row.name)
			} else {
				for _, member := range owner.Scope.AnonymousMembers() {
					if len(reflectiveElementsOf(t, fixture.model, member, "ownedFeatureChaining")) > 0 {
						sym = member
					}
				}
				if sym == nil {
					t.Fatalf("%s: the nameless chains declaration has no symbol", form)
				}
			}
			if got := fqns(reflectiveElementsOf(t, fixture.model, sym, "chainingFeature")); !slices.Equal(got, row.want) {
				t.Errorf("%s: %q chains %v, want %v", form, row.name, got, row.want)
			}
			if got := len(reflectiveElementsOf(t, fixture.model, sym, "ownedFeatureChaining")); got != row.written {
				t.Errorf("%s: %q owns %d FeatureChainings, want %d", form, row.name, got, row.written)
			}
		}
	}
}
