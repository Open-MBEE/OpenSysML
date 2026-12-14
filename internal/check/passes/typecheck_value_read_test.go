package passes

import (
	"fmt"
	"strings"
	"testing"
)

// A feature's type is read from its value once, however many readers name the feature: a
// chain whose every value names the next feature twice is typed in time linear in its length.
func TestExprTypesAValueReadByManyOnce(t *testing.T) {
	const links = 60
	var features strings.Builder
	for i := range links {
		fmt.Fprintf(&features, "attribute f%d = f%d + f%d; ", i, i+1, i+1)
	}
	fmt.Fprintf(&features, "attribute f%d = 1; ", links)
	wantOneDiag(t,
		"package P { "+features.String()+"attribute z : ScalarValues::String = f0; }",
		"cannot bind Natural value to a feature typed by String")
}

// A type read while a value that names itself is being typed is provisional and is not kept:
// `a` is untyped while `b` is being typed, and typed by `b` to a reader that asks afterwards.
func TestExprTypesAValueCycleTheSameForEveryReader(t *testing.T) {
	const cycle = "attribute a = b; attribute b = (a == true); "
	for _, readers := range []string{
		"attribute y : ScalarValues::String = a; attribute z : ScalarValues::String = b;",
		"attribute z : ScalarValues::String = b; attribute y : ScalarValues::String = a;",
	} {
		wantDiags(t, "package P { "+cycle+readers+" }",
			"cannot bind Boolean value to a feature typed by String",
			"cannot bind Boolean value to a feature typed by String")
	}
}

// An action usage's call is selected among actions once its declaration is checked: a type a
// reader above the declaration read for it is not kept for a reader below.
func TestExprTypesAnActionCallAgainOnceItIsChecked(t *testing.T) {
	wantLibraryWarning(t, `
		part def A {
			private import ScalarValues::*;
			calc def tag { in x : Integer; return : Integer = x + 1; }
		}
		part def B {
			private import ScalarValues::*;
			action def tag { in x : Real; out code : Integer; }
		}
		part def test :> A, B {
			private import ScalarValues::*;
			attribute above : Integer = call;
			action call = tag(3);
			attribute below : String = call;
		}
	`, "bound-feature-types", "Bound features should have conforming types")
}

// Features that subset each other in a cycle each read their type from the cycle's other
// features first: none of them keeps a type, so `b` is not typed by what `a` read through `b`.
func TestExprTypesASubsettingCycleTheSameForEveryReader(t *testing.T) {
	const cycle = `attribute s = "x"; attribute t = 1; attribute a :> b, s; attribute b :> a, t; `
	for _, readers := range []string{
		"attribute y : ScalarValues::Natural = a; attribute z : ScalarValues::String = b;",
		"attribute z : ScalarValues::String = b; attribute y : ScalarValues::Natural = a;",
	} {
		for _, d := range exprDiags(t, "package P { "+cycle+readers+" }") {
			if d.Code == codeBindingConnectorTypeConformance {
				t.Errorf("%s: unexpected %s", readers, d.Message)
			}
		}
	}
}

// A type that is not kept does not stop the types read beside it from being kept: a chain read
// after a value cycle was met, or after an action call not yet checked, is still typed once.
func TestExprTypesAChainBesideAnUnkeptTypeOnce(t *testing.T) {
	const links = 60
	var features strings.Builder
	for i := range links {
		fmt.Fprintf(&features, "attribute f%d = f%d + f%d; ", i, i+1, i+1)
	}
	fmt.Fprintf(&features, "attribute f%d = 1; ", links)
	for _, beside := range []string{
		"attribute z : ScalarValues::String = a; attribute a = if b ? f0 else f0; attribute b = (a == true); ",
		"action def F { out r : ScalarValues::Boolean; } attribute z : ScalarValues::String = w; " +
			"attribute w = if n ? f0 else f0; action n = F(); ",
	} {
		found := false
		for _, d := range exprDiags(t, "package P { "+beside+features.String()+" }") {
			found = found || strings.Contains(d.Message, "cannot bind Natural value to a feature typed by String")
		}
		if !found {
			t.Errorf("%s: the chain was not typed", beside)
		}
	}
}
