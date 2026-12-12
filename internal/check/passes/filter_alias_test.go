package passes

import (
	"slices"
	"strings"
	"testing"
)

// A filter is judged on the memberElement of an imported membership, which for
// an alias is the element it names (KerML 8.3.4.13.4, 8.4.4.14).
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

// An alias whose target lies behind a filter is followed while `about` annotations
// naming it are indexed, whatever the declaration order.
func TestFilterFollowsAnAliasAskedForWhileAboutAnnotationsAreIndexed(t *testing.T) {
	const src = `package R { #Meta::Mark part def D; }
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

// An alias named by an `about` annotation is asked for while the filter its target
// lies behind is judged on the metadata the target owns; it is followed either way.
func TestAliasAskedForWhileAboutAnnotationsAreIndexedIsFollowedAfterwards(t *testing.T) {
	for _, tc := range []struct {
		name     string
		packages []string
	}{
		{"the alias a filter is following", []string{
			`package K { public import Q::*[@Meta::Mark]; }`,
			`package Meta { metadata def Mark; }`,
			`package Q { alias DD for F::D; }`,
			`package Z { metadata Meta::Mark about Q::DD; }`,
			`package Ann { private import R::*; metadata Meta::Mark about D; }`,
			`package F { public import R::*[@Meta::Mark]; }`,
			`package R { #Meta::Mark part def D; }`,
			`package Use { part a : Q::DD; part b : K::DD; part c : F::D; }`,
		}},
		{"an alias of a filtered alias", []string{
			`package Q { alias DD for F::D; alias EE for K::DD; }`,
			`package K { public import Q::*[@Meta::Mark]; }`,
			`package R { #Meta::Mark part def D; }`,
			`package Z { metadata Meta::Mark about Q::EE; }`,
			`package Ann { private import R::*; metadata Meta::Mark about D; }`,
			`package Meta { metadata def Mark; }`,
			`package Use { part a : Q::DD; part b : K::DD; part c : F::D; part d : Q::EE; part e : K::EE; }`,
			`package F { public import R::*[@Meta::Mark]; }`,
		}},
		{"a chain of annotated aliases that re-enters the one being followed", []string{
			`package Meta { metadata def Mark; }`,
			`package R { #Meta::Mark part def D; }`,
			`package F { public import R::*[@Meta::Mark]; }`,
			`package Q { alias DD for F::D; alias EE for K::DD; alias GG for K2::EE; }`,
			`package K { public import Q::*[@Meta::Mark]; }`,
			`package K2 { public import K::*; filter @Meta::Mark; }`,
			`package Z1 { metadata Meta::Mark about Q::EE; }`,
			`package Z2 { metadata Meta::Mark about K::DD; }`,
			`package Z3 { metadata Meta::Mark about K2::GG, Q::DD; }`,
			`package Ann { private import R::*; metadata Meta::Mark about D; }`,
			`package Use { part a : Q::DD; part b : K::DD; part c : F::D; part d : Q::EE; part e : K::EE; part f : Q::GG; part g : K2::GG; part h : K2::DD; }`,
		}},
		{"with no filter over the alias", []string{
			`package Z { metadata Meta::Mark about Q::DD; }`,
			`package Q { alias DD for F::D; }`,
			`package F { public import R::*[@Meta::Mark]; }`,
			`package Ann { private import R::*; metadata Meta::Mark about D; }`,
			`package R { #Meta::Mark part def D; }`,
			`package Meta { metadata def Mark; }`,
			`package Use { part a : Q::DD; part c : F::D; }`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for first := range tc.packages {
				packages := append(slices.Clone(tc.packages[first:]), tc.packages[:first]...)
				src := strings.Join(packages, "\n") + "\n"
				for _, d := range except(analyzeFilterSource(t, src), "sysml-notation") {
					t.Errorf("unexpected diagnostic: %s: %s, in\n%s", d.Code, d.Message, src)
				}
			}
		})
	}
}

// A negated filter over an alias naming nothing leaves every reference to that
// alias unresolved, whichever of the packages is declared first.
func TestFilterOverAnAliasNamingNothingIsIndependentOfDeclarationOrder(t *testing.T) {
	meta := `package Meta { metadata def M; }`
	bad := `package Bad { alias Broken for Missing; }`
	user := `package U { part c : C5e::a; part d : Bad::Broken; }`
	want := []string{"Bad::Broken", "Bad::Broken", "Broken", "Missing"}
	for _, tc := range []struct {
		name     string
		packages []string
	}{
		{"a filtered import", []string{
			meta,
			`package C5e { private import Bad::*[not @Meta::M]; part a : Broken; part b : Bad::Broken; }`,
			bad,
			user,
		}},
		{"a filter member", []string{
			meta,
			`package C5e { private import Bad::*; filter not @Meta::M; part a : Broken; part b : Bad::Broken; }`,
			bad,
			user,
		}},
		{"both", []string{
			meta,
			`package C5e { private import Bad::*[not @Meta::M]; part a : Broken; part b : Bad::Broken; }`,
			bad,
			user,
			`package W { private import Bad::*; filter not @Meta::M; part e : C5e::b; }`,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eachOrder(tc.packages, func(packages []string) {
				src := strings.Join(packages, "\n") + "\n"
				var got []string
				for _, d := range only(analyzeFilterSource(t, src), "unresolved") {
					message, _, _ := strings.Cut(strings.TrimPrefix(d.Message, "unresolved reference: "), " — ")
					got = append(got, message)
				}
				slices.Sort(got)
				if !slices.Equal(got, want) {
					t.Errorf("unresolved references %q, want %q, in\n%s", got, want, src)
				}
			})
		})
	}
}

// eachOrder calls visit with every ordering of items.
func eachOrder(items []string, visit func([]string)) {
	var permute func(k int)
	permute = func(k int) {
		if k == len(items) {
			visit(items)
			return
		}
		for i := k; i < len(items); i++ {
			items[k], items[i] = items[i], items[k]
			permute(k + 1)
			items[k], items[i] = items[i], items[k]
		}
	}
	permute(0)
}
