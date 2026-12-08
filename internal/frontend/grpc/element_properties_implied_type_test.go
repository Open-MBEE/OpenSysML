package grpc

import (
	"slices"
	"testing"
)

// Feature::type unions the types of a feature's implied subsettings with its typings'
// (KerML 1.1 §8.3.3.3.4 deriveFeatureType), so a part typed by an item definition is
// also a Parts::Part and has that part definition (SysML 8.3.11.3 derivePartUsagePartDefinition).
func TestElementPropertiesFeatureTypeUnionsTheImpliedSubsettingsTypes(t *testing.T) {
	r := parseForElementProperties(t, `package P {
	item def I;
	part def PD;
	part p : I;
	part r : PD;
	part s;
}`)
	for _, tc := range []struct {
		element, property string
		want              []string
	}{
		{"P::p", "type", []string{"P::I", "Parts::Part"}},
		{"P::p", "itemDefinition", []string{"P::I", "Parts::Part"}},
		{"P::p", "partDefinition", []string{"Parts::Part"}},
		{"P::r", "type", []string{"P::PD"}},
		{"P::r", "partDefinition", []string{"P::PD"}},
		{"P::s", "type", []string{"Parts::Part"}},
	} {
		if got := elementNames(r.property(tc.element, tc.property).Values); !slices.Equal(got, tc.want) {
			t.Errorf("%s %s = %v; want %v", tc.element, tc.property, got, tc.want)
		}
	}
}

// The branches of an if action, named or not, are ActionUsages and a nested `else if` is an
// IfActionUsage, so Feature::type carries the type of the implied subsetting (SysML 8.3.17.4
// checkActionUsageSpecialization, 8.3.17.10 checkIfActionUsageSpecialization).
func TestElementPropertiesFeatureTypeOfIfActionBranches(t *testing.T) {
	r := parseForElementProperties(t, `package P {
	action def D {
		attribute x = 1;
		action q;
		if x > 1 action inc { perform q; }
		else if x > 0 action low { perform q; }
		else action dec { perform q; }
	}
	action def E {
		attribute x = 1;
		action q;
		if x > 1 { perform q; }
	}
}`)
	child := func(element string, at int) string {
		t.Helper()
		values := r.property(element, "ownedFeature").Values
		if at >= len(values) || values[at].GetElement() == nil {
			t.Fatalf("%s has no ownedFeature %d", element, at)
		}
		return values[at].GetElement().GetId()
	}
	outer := child("P::D", 2)
	nested := child(outer, 2)
	for _, tc := range []struct {
		what, element, want string
	}{
		{"named then branch", child(outer, 1), "Actions::Action"},
		{"nested else if", nested, "Actions::IfThenElseAction"},
		{"named else-if branch", child(nested, 1), "Actions::Action"},
		{"named else branch", child(nested, 2), "Actions::Action"},
		{"unnamed then branch", child(child("P::E", 2), 1), "Actions::Action"},
	} {
		if got := elementNames(r.property(tc.element, "type").Values); !slices.Equal(got, []string{tc.want}) {
			t.Errorf("%s type = %v; want [%s]", tc.what, got, tc.want)
		}
	}
}

// An interface end port that subsets Links::Link::participant (typed Base::Anything) is a
// PortUsage, so it also subsets Ports::ports (SysML 8.3.12.6 checkPortUsageSpecialization);
// Ports::Port specializes Anything, which deriveFeatureType removes as redundant.
func TestElementPropertiesFeatureTypeDropsTheRedundantSubsettedType(t *testing.T) {
	r := parseForElementProperties(t, `package P {
	interface def I specializes Interfaces::Interface {
		end port p1 subsets Links::Link::participant;
		end port p2 subsets Links::Link::participant;
		end port p3 subsets Links::Link::participant;
	}
}`)
	for _, end := range []string{"P::I::p1", "P::I::p2", "P::I::p3"} {
		for _, property := range []string{"type", "definition", "portDefinition"} {
			if got := elementNames(r.property(end, property).Values); !slices.Equal(got, []string{"Ports::Port"}) {
				t.Errorf("%s %s = %v; want [Ports::Port]", end, property, got)
			}
		}
	}
}
