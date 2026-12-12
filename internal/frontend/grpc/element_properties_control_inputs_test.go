package grpc

import (
	"slices"
	"testing"
)

// A control action inherits the inputs of the library action its form subsets (SysML v2 8.3.17
// check*ActionUsageSpecialization): a while without `until` still has WhileLoopAction::untilTest.
func TestElementPropertiesReadControlActionInputs(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
    private import ScalarValues::*;
    action def A {
        attribute count : Integer;
        action plainWhile while count < 3 { action step; }
        action untilWhile while count < 3 { action step; } until count > 5;
        action untilLoop loop { action step; } until count > 5;
        action forEach for i : Integer in (1, 2, 3) { action each; }
        action ifThen if count > 0 { action whenPositive; }
        action ifThenElse if count > 0 { action whenPositive; } else { action otherwise; }
        action assignment assign count := 1;
    }
}`)
	for _, c := range []struct {
		action string
		want   int
	}{
		{"P__A__plainWhile", 3},
		{"P__A__untilWhile", 3},
		{"P__A__untilLoop", 3},
		{"P__A__forEach", 2},
		{"P__A__ifThen", 2},
		{"P__A__ifThenElse", 3},
		{"P__A__assignment", 2},
	} {
		property := r.property(c.action, "input")
		if property.Unsupported != "" {
			t.Errorf("%s: input is unsupported: %s", c.action, property.Unsupported)
			continue
		}
		if got := propertyElementIDs(property.Values); len(got) != c.want {
			t.Errorf("%s: input = %v, want %d features", c.action, got, c.want)
		}
	}
	inherited := r.property("P__A__plainWhile", "inheritedFeature")
	var until bool
	for _, id := range propertyElementIDs(inherited.Values) {
		for _, name := range r.property(id, "qualifiedName").Values {
			until = until || name.GetStringValue() == "Actions::WhileLoopAction::untilTest"
		}
	}
	if !until {
		t.Error("P__A__plainWhile does not inherit Actions::WhileLoopAction::untilTest")
	}
}

// A redefining assignment keeps its own two inputs whatever was read before it: reading a sibling
// that redefines the same assignment without a body first must not change the answer.
func TestElementPropertiesReadRedefinedAssignmentInputsInAnyOrder(t *testing.T) {
	t.Parallel()
	r := parseForElementPropertiesWithErrors(t, `package R {
		private import ScalarValues::*;
		action def Flow {
			attribute x : Integer;
			action named assign x := 2;
		}
		action def Spec :> Flow {
			action redefNamed :>> named assign x := 9;
			action plainRedef :>> named;
		}
	}`)
	r.read("R__Spec__plainRedef", "input", "output")
	properties := r.read("R__Spec__redefNamed", "input", "output").Properties
	wantInputs := []string{"R__Spec__redefNamed_ptargetParameter", "R__Spec__redefNamed_pvalueParameter"}
	if got := propertyElementIDs(properties[0].Values); !slices.Equal(got, wantInputs) {
		t.Errorf("input = %v, want %v", got, wantInputs)
	}
	if got := propertyElementIDs(properties[1].Values); len(got) != 0 {
		t.Errorf("output = %v, want none", got)
	}
}

// A feature is redefined away only by a direct redefinition of one it redefines (KerML 8.3.3.1.10
// removeRedefinedFeatures), not by sharing an indirectly redefined feature with an owned one.
func TestElementPropertiesKeepInheritedFeatureSharingAnIndirectRedefinition(t *testing.T) {
	t.Parallel()
	r := parseForElementPropertiesWithErrors(t, `package R {
		part def A { attribute a; }
		part def B :> A { attribute b :>> a; }
		part s : A { attribute sa :>> a; }
		part t :> s : B { attribute tb :>> b; }
	}`)
	got := propertyElementIDs(r.read("R__t", "inheritedFeature").Properties[0].Values)
	if !slices.Contains(got, "R__s__sa") {
		t.Errorf("inheritedFeature = %v, want R__s__sa kept", got)
	}
	for _, redefined := range []string{"R__A__a", "R__B__b"} {
		if slices.Contains(got, redefined) {
			t.Errorf("inheritedFeature = %v, want %s redefined away", got, redefined)
		}
	}
}

// Two assignments that subset each other are invalid, yet reading one still answers: deciding
// whether a stated general already specializes the form's feature must end on the cycle.
func TestElementPropertiesReadInheritedFeaturesOfMutuallySubsettingAssignments(t *testing.T) {
	t.Parallel()
	r := parseForElementPropertiesWithErrors(t, `package P {
    private import ScalarValues::*;
    action def A {
        attribute count : Integer;
        action one subsets two assign count := 1;
        action two subsets one assign count := 2;
    }
}`)
	for _, action := range []string{"P__A__one", "P__A__two"} {
		inherited := r.property(action, "inheritedFeature")
		if inherited.Unsupported != "" {
			t.Errorf("%s: inheritedFeature is unsupported: %s", action, inherited.Unsupported)
		}
		if len(inherited.Values) == 0 {
			t.Errorf("%s: inheritedFeature is empty", action)
		}
	}
}

// An assignment subsetting a chain that ends in an assignment specializes the form's feature
// through the chain's last step, so it has no implied form base and only its own two inputs.
func TestElementPropertiesReadInputsOfAssignmentSubsettingAChain(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
    private import ScalarValues::*;
    action def A {
        attribute count : Integer;
        part p { action base assign count := 1; }
        action w subsets p.base assign count := 1;
    }
}`)
	want := []string{"P::A::w::replacementValues", "P::A::w::target"}
	var got []string
	for _, id := range propertyElementIDs(r.property("P__A__w", "input").Values) {
		for _, name := range r.property(id, "qualifiedName").Values {
			got = append(got, name.GetStringValue())
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("w.input = %v, want %v", got, want)
	}
}
