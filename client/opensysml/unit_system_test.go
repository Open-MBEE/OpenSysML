package opensysml_test

import (
	"context"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

const unitSystemSource = `package U {
	private import SI::*;
	private import USCustomaryUnits::*;
	attribute sum = 1 ['in'] + 25.4 [mm];
	calc def Reach { 1 ['in'] + 25.4 [mm] }
	action def Stretch { out total = 1 ['in'] + 25.4 [mm]; }
	part thing;
	analysis def Span { subject s; return total = 1 ['in'] + 25.4 [mm]; }
}`

// unitOf is the unit of a quantity, or of the one quantity a result holds.
func unitOf(t *testing.T, value opensysml.Value) string {
	t.Helper()
	if sequence, ok := value.(opensysml.Sequence); ok && len(sequence) == 1 {
		value = sequence[0]
	}
	quantity, ok := value.(opensysml.Quantity)
	if !ok {
		t.Fatalf("%#v is not a quantity", value)
	}
	return quantity.Unit
}

// Each call that computes a result reports it in the unit system its option names, and
// in the unit the operation gives it when the option is left out.
func TestUnitSystemOptions(t *testing.T) {
	client := newClient(t)
	model := parse(t, client, unitSystemSource)
	ctx := context.Background()
	for _, tc := range []struct{ system, unit string }{
		{"", "'in'"},
		{"si", "SI::m"},
		{"us-customary", "USCustomaryUnits::ft"},
	} {
		value, err := client.Evaluate(ctx, model, "U::sum", opensysml.WithUnitSystem(tc.system))
		if err != nil {
			t.Fatalf("Evaluate under %q: %v", tc.system, err)
		}
		if got := unitOf(t, value); got != tc.unit {
			t.Errorf("Evaluate under %q is in %s, want %s", tc.system, got, tc.unit)
		}
		calc, err := client.Calculate(ctx, model, "U::Reach", opensysml.CalcUnitSystem(tc.system))
		if err != nil {
			t.Fatalf("Calculate under %q: %v", tc.system, err)
		}
		if got := unitOf(t, calc.Result); got != tc.unit {
			t.Errorf("Calculate under %q is in %s, want %s", tc.system, got, tc.unit)
		}
		run, err := client.ExecuteAction(ctx, model, "U::Stretch", nil, opensysml.InUnitSystem(tc.system))
		if err != nil {
			t.Fatalf("ExecuteAction under %q: %v", tc.system, err)
		}
		if got := unitOf(t, run.Outputs["total"]); got != tc.unit {
			t.Errorf("ExecuteAction under %q is in %s, want %s", tc.system, got, tc.unit)
		}
		analysis, err := client.RunAnalysis(ctx, model, "U::Span", opensysml.Subject("U::thing"), opensysml.UnitSystem(tc.system))
		if err != nil {
			t.Fatalf("RunAnalysis under %q: %v", tc.system, err)
		}
		if len(analysis.Outputs) != 1 {
			t.Fatalf("RunAnalysis under %q reports %d outputs, want 1", tc.system, len(analysis.Outputs))
		}
		if got := unitOf(t, analysis.Outputs[0].Value); got != tc.unit {
			t.Errorf("RunAnalysis under %q is in %s, want %s", tc.system, got, tc.unit)
		}
	}
	if _, err := client.Evaluate(ctx, model, "U::sum", opensysml.WithUnitSystem("imperial")); !hasCode(err, opensysml.CodeInvalidArgument) {
		t.Errorf("Evaluate under an unknown system = %v, want CodeInvalidArgument", err)
	}
}

// A session reports in the unit system it was given until it is given another, and
// Evaluate takes none of its own.
func TestSessionUnitSystem(t *testing.T) {
	client := newClient(t)
	session, err := opensysml.OpenSession(client, parse(t, client, unitSystemSource))
	if err != nil {
		t.Fatalf("OpenSession: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	for _, tc := range []struct{ system, unit string }{
		{"si", "SI::m"},
		{"us-customary", "USCustomaryUnits::ft"},
		{"", "'in'"},
	} {
		if err := session.SetUnitSystem(tc.system); err != nil {
			t.Fatalf("SetUnitSystem(%q): %v", tc.system, err)
		}
		value, err := session.Evaluate("U::sum")
		if err != nil {
			t.Fatalf("Evaluate under %q: %v", tc.system, err)
		}
		if got := unitOf(t, value); got != tc.unit {
			t.Errorf("the session under %q evaluates in %s, want %s", tc.system, got, tc.unit)
		}
	}
	if err := session.SetUnitSystem("imperial"); !hasCode(err, opensysml.CodeInvalidArgument) {
		t.Errorf("SetUnitSystem(imperial) = %v, want CodeInvalidArgument", err)
	}
	if _, err := session.Evaluate("U::sum", opensysml.WithUnitSystem("si")); !hasCode(err, opensysml.CodeInvalidArgument) {
		t.Errorf("Session.Evaluate with a unit system = %v, want CodeInvalidArgument", err)
	}
}
