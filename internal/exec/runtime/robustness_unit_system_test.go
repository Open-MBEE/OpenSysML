package runtime

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// unitSystemContext is a runtime over a model of mixed-unit values, run under system.
func unitSystemContext(t *testing.T, system semantics.UnitSystem) (*Context, *symbols.Scope) {
	t.Helper()
	ctx, idx := libraryModelContext(t, `package test {
		private import ISQ::*;
		private import SI::*;
		private import USCustomaryUnits::*;
		private import MeasurementReferences::*;
		private import VectorFunctions::*;
		attribute cf : CartesianSpatial3dCoordinateFrame { :>> mRefs = (mm, mm, mm); }
		attribute framed = (1.0, 2.0, 3.0) [cf];
		attribute free = VectorOf((1.0, 2.0, 3.0)) [ft];
		attribute written : LengthValue = 1 [SI::m];
		attribute joules : EnergyValue = 5 [SI::J];
		attribute doubled : LengthValue = written + written;
		attribute copied : LengthValue = doubled;
		attribute energy : EnergyValue = 10 [lbf] * 2 [ft];
		attribute moment : MomentOfForceValue = 10 [lbf] * 2 [ft];
		attribute stressRef : TensorMeasurementReference { :>> dimensions = (2, 1); :>> mRefs = ('lbf/in²', 'lbf/in²'); }
		constraint twoFeet { QuantityCalculations::ToInteger(1 [ft] + 1 [ft]) == 2 }
		attribute spent : EnergyValue = -(10 [lbf] * 2 [ft]);
	}`)
	if err := ctx.SetUnitSystem(system); err != nil {
		t.Fatal(err)
	}
	pkg, ok := idx.DocumentRoot("<test>").LookupLocal("test")
	if !ok || pkg.Scope == nil {
		t.Fatal("test package not indexed")
	}
	return ctx, pkg.Scope
}

// TestRuntimeRobustnessUnitSystem covers the unit system a run reports computed quantities in:
// what it leaves alone, what it has no unit for, and a system that is not one.
func TestRuntimeRobustnessUnitSystem(t *testing.T) {
	t.Parallel()
	t.Run("unit_system_values", testUnitSystemValues)
	t.Run("unit_system_verdicts", testUnitSystemVerdicts)
	t.Run("unit_system_unknown_name", testUnitSystemUnknownName)
	t.Run("unit_system_keeps_errors", testUnitSystemKeepsErrors)
}

// testUnitSystemValues: a unit system reports a computed magnitude in its unit and evaluates
// nothing differently. A literal, a point on a scale, a cyclic value, a framed vector, a
// referenced tensor, a number and an explicit conversion are reported as evaluated.
func testUnitSystemValues(t *testing.T) {
	for _, tc := range []struct{ src, unset, si, us string }{
		{"1 ['in'] + 25.4 [mm]", "2.0 ['in']", "0.0508 [SI::m]", "1/6 [USCustomaryUnits::ft]"},
		{"25.4 [mm] + 1 ['in']", "50.8 [mm]", "0.0508 [SI::m]", "1/6 [USCustomaryUnits::ft]"},
		{"-(1 [ft] + 1 [ft])", "-2 [ft]", "-0.6096 [SI::m]", "-2 [ft]"},
		{"(3 [ft]) ** 2", "0.83612736 [SI::'m²']", "0.83612736 [SI::'m²']", "9.0 [USCustomaryUnits::'ft²']"},
		{"(1 [ft] + 1 ['in'], 2 [m] * 1 [m])", "[13/12 [ft], 2 [SI::'m²']]", "[0.3302 [SI::m], 2 [SI::'m²']]", "[13/12 [ft], 3125000/145161 [USCustomaryUnits::'ft²']]"},
		// The tensor overloads of a scalar sum report as the operator does.
		{"TensorCalculations::'+'(1 ['in'], 25.4 [mm])", "2.0 ['in']", "0.0508 [SI::m]", "1/6 [USCustomaryUnits::ft]"},
		{"TensorCalculations::'-'(25.4 [mm], 1 ['in'])", "0.0 [mm]", "0.0 [SI::m]", "0.0 [USCustomaryUnits::ft]"},
		// A tensor scaled by a number keeps its measurement reference, and so the units it states.
		{"TensorCalculations::scalarTensorMult(2, TensorCalculations::'['((1.0, 2.0), stressRef))#(2, 1)", "4.0 ['lbf/in²']", "4.0 ['lbf/in²']", "4.0 ['lbf/in²']"},
		// A sum of one named unit keeps that unit where it is the system's, and its kind where it is not.
		{"1 ['ft⋅lbf'] + 1 ['ft⋅lbf']", "2 ['ft⋅lbf']", "2.7116361312 [SI::J]", "2 ['ft⋅lbf']"},
		{"1 [J] + 1 [J]", "2 [J]", "2 [J]", "1250000000/847386291 [USCustomaryUnits::'ft⋅lbf']"},
		{"1 [Hz] + 1 [Hz]", "2 [Hz]", "2 [Hz]", "2 [Hz]"},
		// Negation reports as what it negates does: a literal as written, a sum in the system's unit.
		{"-(3 [ft])", "-3 [ft]", "-3 [ft]", "-3 [ft]"},
		{"3 [ft]", "3 [ft]", "3 [ft]", "3 [ft]"},
		// A negated product is still the computed energy its declaration names.
		{"spent", "-27.116361312 [SI::J]", "-27.116361312 [SI::J]", "-20.0 [USCustomaryUnits::'ft⋅lbf']"},
		// A sum of temperature differences is a magnitude; a point on a scale stays on its scale.
		{"20 ['°C'] + 5 [K]", "25 ['°C']", "25 ['°C']", "45.0 [USCustomaryUnits::'°R']"},
		{"20 ['°C_abs'] + 9 ['°R']", "25.0 ['°C_abs']", "25.0 ['°C_abs']", "25.0 ['°C_abs']"},
		{"9 ['°R'] + 20 ['°C_abs']", "25.0 ['°C_abs']", "25.0 ['°C_abs']", "25.0 ['°C_abs']"},
		{"30 ['°C_abs'] - 20 ['°C_abs']", "10 ['°C']", "10 ['°C']", "18.0 [USCustomaryUnits::'°R']"},
		// Dimension one, a cancelled unit and a dimension with no unit in the system: as computed.
		{"350 ['°'] + 20 ['°']", "370 ['°']", "370 ['°']", "370 ['°']"},
		{"1 [ft] / 1 [m]", "0.3048", "0.3048", "0.3048"},
		{"2 [A] * 3 [s]", "6 [SI::C]", "6 [SI::C]", "6 [SI::C]"},
		{"10 [lbf] * 2 [ft]", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "27.116361312 [SI::'kg⋅m²⋅s⁻²']"},
		{"1 [ft] > 300 [mm]", "true", "true", "true"},
		// A bare magnitude is read from the evaluated quantity, whatever the system reports it in.
		{"QuantityCalculations::ToInteger(1 [ft] + 1 [ft])", "2", "2", "2"},
		{"(1 [ft] + 1 [ft]).num", "2", "2", "2"},
		{"QuantityCalculations::ToInteger(1 [ft] + 1 [ft]) == 2", "true", "true", "true"},
		// Written values and an asked-for unit are not computed results.
		{"written", "1 [SI::m]", "1 [SI::m]", "1 [SI::m]"},
		{"joules", "5 [SI::J]", "5 [SI::J]", "5 [SI::J]"},
		{"QuantityCalculations::ConvertQuantity(1 [ft] + 1 [ft], mm)", "609.6 [mm]", "609.6 [mm]", "609.6 [mm]"},
		{"ScalarFunctions::max(1 [ft], 400 [mm])", "400 [mm]", "400 [mm]", "400 [mm]"},
		// A result held under a declared type is reported in the system's unit for that type.
		{"doubled", "2 [SI::m]", "2 [SI::m]", "2500/381 [USCustomaryUnits::ft]"},
		{"copied", "2 [SI::m]", "2 [SI::m]", "2500/381 [USCustomaryUnits::ft]"},
		{"energy", "27.116361312 [SI::J]", "27.116361312 [SI::J]", "20.0 [USCustomaryUnits::'ft⋅lbf']"},
		{"moment", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "20.0 [USCustomaryUnits::'lbf⋅ft']"},
		// A free vector takes the system's unit; one in a coordinate frame keeps the frame's.
		{"free + free", "⟨2.0, 4.0, 6.0⟩ [ft]", "⟨0.6096, 1.2192, 1.8288⟩ [SI::m]", "⟨2.0, 4.0, 6.0⟩ [ft]"},
		{"free / (2 [s])", "⟨0.1524, 0.3048, 0.4572⟩ [SI::'m/s']", "⟨0.1524, 0.3048, 0.4572⟩ [SI::'m/s']", "⟨0.5, 1.0, 1.5⟩ [USCustomaryUnits::'ft/s']"},
		{"framed + framed", "⟨2.0, 4.0, 6.0⟩ [cf]", "⟨2.0, 4.0, 6.0⟩ [cf]", "⟨2.0, 4.0, 6.0⟩ [cf]"},
		{"VectorFunctions::inner(free, free)", "14.0", "14.0", "14.0"},
		// One axis of a computed vector reports as the vector does.
		{"(free + free)#(1)", "2.0 [ft]", "0.6096 [SI::m]", "2.0 [ft]"},
		{"(free / (2 [s]))#(2)", "0.3048 [SI::'m/s']", "0.3048 [SI::'m/s']", "1.0 [USCustomaryUnits::'ft/s']"},
		{"(framed + framed)#(1)", "2.0 [mm]", "2.0 [mm]", "2.0 [mm]"},
		{"free#(1)", "1.0 [ft]", "1.0 [ft]", "1.0 [ft]"},
	} {
		for _, mode := range []struct {
			system semantics.UnitSystem
			want   string
		}{{semantics.UnitSystemNone, tc.unset}, {semantics.UnitSystemSI, tc.si}, {semantics.UnitSystemUSCustomary, tc.us}} {
			ctx, scope := unitSystemContext(t, mode.system)
			val, err := evalIn(t, ctx, scope, tc.src)
			if err != nil {
				t.Errorf("%s under %q: %v", tc.src, mode.system, err)
				continue
			}
			if got := FormatValue(val); got != tc.unset {
				t.Errorf("%s under %q evaluates to %s, want %s as with no system", tc.src, mode.system, got, tc.unset)
			}
			if got := reportedText(t, ctx, val); got != mode.want {
				t.Errorf("%s under %q is reported as %s, want %s", tc.src, mode.system, got, mode.want)
			}
		}
	}
}

// reportedText spells a value as the context reports it, element by element.
func reportedText(t *testing.T, ctx *Context, val Value) string {
	t.Helper()
	if val.Kind != ValSequence {
		return FormatValue(ctx.Reported(val))
	}
	elements, err := ctx.HeldElements(val)
	if err != nil {
		t.Fatal(err)
	}
	parts := make([]string, len(elements))
	for i, element := range elements {
		parts[i] = reportedText(t, ctx, element)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// testUnitSystemVerdicts: a constraint reading a sum's bare magnitude holds under every system.
func testUnitSystemVerdicts(t *testing.T) {
	for _, system := range []semantics.UnitSystem{semantics.UnitSystemNone, semantics.UnitSystemSI, semantics.UnitSystemUSCustomary} {
		ctx, scope := unitSystemContext(t, system)
		sym, ok := scope.LookupLocal("twoFeet")
		if !ok {
			t.Fatal("constraint twoFeet not indexed")
		}
		if holds, err := ctx.EvaluateConstraint(sym, scope); err != nil || !holds {
			t.Errorf("twoFeet under %q: %v, %v, want it to hold", system, holds, err)
		}
	}
}

// testUnitSystemUnknownName: a context refuses a system that is not one and keeps the one it had.
func testUnitSystemUnknownName(t *testing.T) {
	ctx, scope := unitSystemContext(t, semantics.UnitSystemSI)
	for _, name := range []semantics.UnitSystem{"imperial", "SI", " si"} {
		if err := ctx.SetUnitSystem(name); err == nil || !strings.Contains(err.Error(), "si or us-customary") {
			t.Errorf("unit system %q: %v, want it refused naming the systems", name, err)
		}
	}
	if got := ctx.UnitSystem(); got != semantics.UnitSystemSI {
		t.Errorf("after a refused system the context runs under %q", got)
	}
	val, err := evalIn(t, ctx, scope, "1 ['in'] + 25.4 [mm]")
	if err != nil || FormatValue(ctx.Reported(val)) != "0.0508 [SI::m]" {
		t.Errorf("after a refused system: %s, %v", FormatValue(ctx.Reported(val)), err)
	}
}

// testUnitSystemKeepsErrors: what a run refuses unset it refuses under a system, by the same error.
func testUnitSystemKeepsErrors(t *testing.T) {
	for _, tc := range []struct {
		src  string
		want error
	}{
		{"1 [ft] + 1 [s]", ErrIncommensurableUnits},
		{"20 ['°C_abs'] + 20 ['°C_abs']", errScalePoint},
		{"1 [ft] / (0 [s])", nil},
	} {
		_, unset := func() (Value, error) {
			ctx, scope := unitSystemContext(t, semantics.UnitSystemNone)
			return evalIn(t, ctx, scope, tc.src)
		}()
		if unset == nil || tc.want != nil && !errors.Is(unset, tc.want) {
			t.Fatalf("%s unset: %v", tc.src, unset)
		}
		for _, system := range semantics.UnitSystems() {
			ctx, scope := unitSystemContext(t, system)
			if _, err := evalIn(t, ctx, scope, tc.src); err == nil || err.Error() != unset.Error() {
				t.Errorf("%s under %q: %v, want %v", tc.src, system, err, unset)
			}
		}
	}
}
