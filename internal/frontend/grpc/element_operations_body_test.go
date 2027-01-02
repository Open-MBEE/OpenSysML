package grpc

import (
	"slices"
	"testing"
)

// The three tests below pin answers that are the specification's operation bodies evaluated as
// written and differ from the rest of the product: changing one is a deliberate departure from the body.

// Namespace::membershipsOfVisibility takes each import's memberships, not the Package's filtered ones.
func TestElementOperationsMembershipsOfVisibilityIgnoresThePackageFilter(t *testing.T) {
	r := parseForElementProperties(t, `
package Src { metadata def Keep; part def Kept { @Keep; } part def Dropped; }
package Pkg { public import Src::*; filter @Src::Keep; }
`)
	visible := r.memberNames(r.result("Pkg", "membershipsOfVisibility", operationArg("visibility", "public")))
	if !slices.Contains(visible, "Src::Dropped") {
		t.Errorf("Pkg.membershipsOfVisibility(public) = %v, want the filtered-out Src::Dropped as the body answers", visible)
	}
	resolved := r.memberNames(r.result("Pkg", "resolveVisible", operationArg("name", "Dropped")))
	if !slices.Equal(resolved, []string{"Src::Dropped"}) {
		t.Errorf("Pkg.resolveVisible(Dropped) = %v, want Src::Dropped as the body answers", resolved)
	}
	imported := r.memberNames(r.result("Pkg", "importedMemberships"))
	if slices.Contains(imported, "Src::Dropped") || !slices.Contains(imported, "Src::Kept") {
		t.Errorf("Pkg.importedMemberships() = %v, want the filter applied", imported)
	}
	derived := r.memberNames(r.property("Pkg", "importedMembership").Values)
	if slices.Contains(derived, "Src::Dropped") {
		t.Errorf("Pkg importedMembership = %v, want the filter applied", derived)
	}
}

// Type::removeRedefinedFeatures drops a membership whose member another membership also names.
func TestElementOperationsInheritedMembershipsDropAliasedFeatures(t *testing.T) {
	r := parseForElementProperties(t, `
package Al { part def Base { attribute x; alias a1 for x; alias a2 for x; } part def Sub :> Base; }
`)
	inherited := r.result("Al::Sub", "inheritedMemberships", operationArg("excludeImplied", true))
	if len(inherited) != 0 {
		t.Errorf("Sub.inheritedMemberships(excludeImplied) = %v, want none as the body answers", r.memberNames(inherited))
	}
	var derived int
	for _, name := range r.memberNames(r.property("Al::Sub", "inheritedMembership").Values) {
		if name == "Al::Base::x" {
			derived++
		}
	}
	if derived != 3 {
		t.Errorf("Sub inheritedMembership names x %d times, want its own membership and its two aliases", derived)
	}
}

// Namespace::visibilityOf answers the visibility of the first owned import that imports the membership.
func TestElementOperationsVisibilityOfAnswersTheFirstImport(t *testing.T) {
	for _, tc := range []struct{ name, imports, want string }{
		{"private first", "private import Src::X; public import Src::X;", "private"},
		{"public first", "public import Src::X; private import Src::X;", "public"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := parseForElementProperties(t, "package Src { part def X; }\npackage Use { "+tc.imports+" }")
			membership := r.result("Use", "resolveVisible", operationArg("name", "X"))
			if len(membership) != 1 {
				t.Fatalf("Use.resolveVisible(X) = %v, want the public import's membership", membership)
			}
			got := r.result("Use", "visibilityOf", operationArg("mem", membership[0].GetElement()))
			if len(got) != 1 || got[0].GetStringValue() != tc.want {
				t.Errorf("Use.visibilityOf(X) = %v, want %s", got, tc.want)
			}
		})
	}
}
