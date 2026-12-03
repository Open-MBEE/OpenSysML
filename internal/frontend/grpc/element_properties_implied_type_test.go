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
