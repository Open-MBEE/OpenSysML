package grpc

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// A qualified name of 5,000 segments is walked one segment at a time, so it answers.
func TestElementOperationsResolveALongQualifiedName(t *testing.T) {
	r := parseForElementProperties(t, "package P { part def A; }")
	name := strings.Repeat("A::", 4999) + "A"
	if got := r.result("P", "resolve", operationArg("qualifiedName", name)); len(got) != 0 {
		t.Errorf("P.resolve(A::…::A) = %v, want no membership", got)
	}
}

// Every path through a stack of inheritance diamonds reaches the same supertypes, which are
// evaluated once, so the memberships of 24 levels answer.
func TestElementOperationsInheritThroughStackedDiamonds(t *testing.T) {
	const levels = 24
	var model strings.Builder
	model.WriteString("package D { part def T0 { attribute x; }\n")
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&model, "part def L%d :> T%d; part def R%d :> T%d; part def T%d :> L%d, R%d;\n", i, i-1, i, i-1, i, i, i)
	}
	model.WriteString("}")
	r := parseForElementProperties(t, model.String())
	top := fmt.Sprintf("D::T%d", levels)
	for _, operation := range []string{"inheritableMemberships", "inheritedMemberships"} {
		explicit := r.memberNames(r.result(top, operation, operationArg("excludeImplied", true)))
		if !slices.Equal(explicit, []string{"D::T0::x"}) {
			t.Errorf("%s.%s(excludeImplied) = %v, want D::T0::x", top, operation, explicit)
		}
	}
	implied := r.memberNames(r.result(top, "inheritedMemberships", operationArg("excludeImplied", false)))
	if !slices.Contains(implied, "D::T0::x") {
		t.Errorf("%s.inheritedMemberships() = %v, want D::T0::x among them", top, implied)
	}
}
