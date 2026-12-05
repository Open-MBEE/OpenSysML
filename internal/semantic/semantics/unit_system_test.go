package semantics

import "testing"

// ParseUnitSystem takes the exact names; the empty name is no system.
func TestParseUnitSystem(t *testing.T) {
	for name, want := range map[string]UnitSystem{"": UnitSystemNone, "si": UnitSystemSI, "us-customary": UnitSystemUSCustomary} {
		if got, err := ParseUnitSystem(name); err != nil || got != want {
			t.Errorf("ParseUnitSystem(%q) = %q, %v", name, got, err)
		}
	}
	for _, name := range []string{"SI", "us", "us_customary", "imperial", " si", "si "} {
		if got, err := ParseUnitSystem(name); err == nil || got != UnitSystemNone {
			t.Errorf("ParseUnitSystem(%q) = %q, %v; want it refused", name, got, err)
		}
	}
}

// With no model or no system a quantity is returned as given, unmarked.
func TestQuantityInSystemWithoutASystem(t *testing.T) {
	q := Quantity{Num: IntValue(2), Unit: Unit{Text: "ft"}}
	var none *Model
	for _, tc := range []struct {
		model  *Model
		system UnitSystem
	}{{none, UnitSystemSI}, {&Model{}, UnitSystemNone}} {
		got, err := tc.model.QuantityInSystem(q, tc.system, nil)
		if err != nil || got.Unit.Text != "ft" || got.SystemUnit {
			t.Errorf("QuantityInSystem under %q = %+v, %v", tc.system, got, err)
		}
	}
}
