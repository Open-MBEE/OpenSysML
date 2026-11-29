package passes

import (
	"slices"
	"testing"
)

// A filter is evaluated on the memberElement of an imported membership, which
// for an alias is the element it names, not the alias membership itself
// (KerML 8.3.4.13.4 importedMemberships, 8.4.4.14).
func TestFilterIsEvaluatedOnTheAliasedElement(t *testing.T) {
	const model = `package Meta { metadata def Mark; }
package R { #Meta::Mark part def D; part def E; }
package Q { alias DD for R::D; alias EE for R::E; alias D2 for DD; }
package K1 { public import Q::DD; public import Q::EE; filter @Meta::Mark; }
package K2 { public import Q::*[@Meta::Mark]; }
package K3 { public import Q::*; filter not @Meta::Mark; }
`
	for _, tc := range []struct {
		name       string
		use        string
		unresolved []string
	}{
		{"a filter member admits an alias of a marked element", "part a : K1::DD;", nil},
		{"a filter member rejects an alias of an unmarked element", "part a : K1::EE;", []string{"K1::EE"}},
		{"a filtered import admits an alias of a marked element", "part a : K2::DD;", nil},
		{"a filtered import admits an alias of an alias of a marked element", "part a : K2::D2;", nil},
		{"a filtered import rejects an alias of an unmarked element", "part a : K2::EE;", []string{"K2::EE"}},
		{"a negated filter rejects an alias of a marked element", "part a : K3::DD;", []string{"K3::DD"}},
		{"a negated filter admits an alias of an unmarked element", "part a : K3::EE;", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, d := range only(analyzeFilterSource(t, model+"package Use { "+tc.use+" }"), "unresolved") {
				got = append(got, d.Message)
			}
			var want []string
			for _, name := range tc.unresolved {
				want = append(want, "unresolved reference: "+name)
			}
			if !slices.Equal(got, want) {
				t.Errorf("unresolved references %q, want %q", got, want)
			}
		})
	}
}

// An alias whose target does not resolve is judged as itself, so the filter
// adds nothing to the alias's own unresolved reference.
func TestFilterOverAnAliasNamingNothingReportsOnlyTheAlias(t *testing.T) {
	const src = `package Meta { metadata def Mark; }
package Q { alias Bad for Meta::Nope; }
package K { public import Q::*[@Meta::Mark]; }
`
	var got []string
	for _, d := range analyzeFilterSource(t, src) {
		got = append(got, d.Message)
	}
	if want := []string{"unresolved reference: Meta::Nope"}; !slices.Equal(got, want) {
		t.Errorf("diagnostics %q, want %q", got, want)
	}
}

// An alias whose target is reached through a filter on an `about` annotation
// is followed once that annotation is indexed, whatever the declaration order.
func TestFilterFollowsAnAliasAskedForWhileAboutAnnotationsAreIndexed(t *testing.T) {
	const src = `package R { part def D; }
package F { public import R::*[@Meta::Mark]; }
package Q { alias DD for F::D; }
package K { public import Q::*[@Meta::Mark]; }
package Z { metadata Meta::Mark about K::DD; }
package Ann { private import R::*; metadata Meta::Mark about D; }
package Use { part a : Q::DD; part b : K::DD; part c : F::D; }
package Meta { metadata def Mark; }
`
	for _, d := range only(analyzeFilterSource(t, src), "unresolved") {
		t.Errorf("unexpected diagnostic: %s", d.Message)
	}
}
