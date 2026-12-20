package repl

import "testing"

// A feature the notation of a flow or a transition implies is read by its qualified name as the
// library feature it redefines and is named by (KerML 8.3.3.3.4): it declares no value of its own.
func TestEvalReadsAnImpliedFeatureByItsQualifiedName(t *testing.T) {
	s := NewSession()
	if errs := errorDiagnostics(s.Submit(`package P {
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; }
	part def Engine { in item fuelIn : Fuel; }
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		flow f of Fuel from tank.fuelOut to engine.fuelIn;
	}
	attribute def Go;
	state def Drive {
		state idle;
		transition t first idle accept Go then moving;
		state moving;
	}
}`).Diagnostics); len(errs) > 0 {
		t.Fatalf("model has errors: %v", errs)
	}
	for _, c := range []struct{ expr, value string }{
		{"P::Vehicle::f::source", "= Instance("},
		{"P::Vehicle::f::target", "= Instance("},
		{"P::Drive::t::transitionLinkSource", "= Instance("},
		{"P::Drive::t::transitionLink", "= []"},
	} {
		got := run(t, s, "%eval "+c.expr)
		wants(t, got, "✓ "+c.expr, c.value)
		rejects(t, got, "has no value to evaluate", "has no value in the model")
	}
}
