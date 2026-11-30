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
	}{
		{"one", []string{"K::b"}},
		{"two", bf},
		{"three", bfa},
		{"qualifiedFirst", []string{"K::P::x", "K::F::a"}},
		{"qualifiedMiddle", bfa},
		{"qualifiedLast", bfa},
		{"qualifiedAll", bfa},
		{"laterClause", bfa},
		{"laterQualified", bfa},
		{"laterQualifiedFirst", []string{"K::b"}},
		{"laterQualifiedMiddle", append(append([]string(nil), bfa...), "K::G::z")},
		{"laterSingleQualified", bf},
		{"threeClauses", bfa},
		{"", bf},
	}
	// The source model only: a record carries no later-clause chain, so declaredChain reads none from it.
	fixture := reflectiveFixtures(t, "chains.kerml", source.KindKerML, src)[0]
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
				t.Fatal("the nameless chains declaration has no symbol")
			}
		}
		if got := fqns(reflectiveElementsOf(t, fixture.model, sym, "chainingFeature")); !slices.Equal(got, row.want) {
			t.Errorf("%q chains %v, want %v", row.name, got, row.want)
		}
	}
}
