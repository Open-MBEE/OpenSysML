package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const unitSystemModel = `package U {
	private import ISQ::*;
	private import SI::*;
	private import USCustomaryUnits::*;
	attribute sum = 1 ['in'] + 25.4 [mm];
	attribute swapped = 25.4 [mm] + 1 ['in'];
	attribute difference = 5 [ft] - 12 [mm];
	attribute area = 2 ['in'] * 3 ['in'];
	attribute speed = 10 [ft] / 2 [s];
	attribute square = (3 [ft]) ** 2;
	attribute pressure = 10 [lbf] / (2 ['in'] * 1 ['in']);
	attribute force = 2 [kg] * 3 ['m/s²'];
	attribute work = 10 [lbf] * 2 [ft];
	attribute energy : EnergyValue = 10 [lbf] * 2 [ft];
	attribute moment : MomentOfForceValue = 10 [lbf] * 2 [ft];
	attribute torque : TorqueValue = 10 [lbf] * 2 [ft];
	attribute charge = 2 [A] * 3 [s];
	attribute literal : LengthValue = 5 [mm];
	attribute converted = QuantityCalculations::ConvertQuantity(1 [ft] + 1 [ft], mm);
	attribute ratio = 1 [ft] / 1 [m];
	attribute whole = QuantityCalculations::ToInteger(1 [ft] + 1 [ft]);
	attribute holds = QuantityCalculations::ToInteger(1 [ft] + 1 [ft]) == 2;
}
`

// -unit-system reports every computed quantity in one unit system and, left out, leaves each result
// as it was: a sum in its left operand's unit, a product, quotient or power in coherent SI units.
func TestUnitSystemFlag(t *testing.T) {
	binary := buildCLI(t)
	model := filepath.Join(t.TempDir(), "u.sysml")
	if err := os.WriteFile(model, []byte(unitSystemModel), 0o644); err != nil {
		t.Fatal(err)
	}
	eval := func(feature string, flags ...string) string {
		t.Helper()
		cmd := exec.Command(binary, append(flags, "-e", "U::"+feature, model)...)
		var out, errs bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errs
		if err := cmd.Run(); err != nil {
			t.Fatalf("%s %v: %v\n%s", feature, flags, err, errs.String())
		}
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		return strings.TrimPrefix(strings.TrimSpace(lines[len(lines)-1]), "= ")
	}
	for _, tc := range []struct{ feature, unset, si, us string }{
		// A sum takes the system's unit whichever operand is written first.
		{"sum", "2.0 ['in']", "0.0508 [SI::m]", "1/6 [USCustomaryUnits::ft]"},
		{"swapped", "50.8 [mm]", "0.0508 [SI::m]", "1/6 [USCustomaryUnits::ft]"},
		{"difference", "630/127 [ft]", "1.512 [SI::m]", "630/127 [ft]"},
		{"area", "0.00387096 [SI::'m²']", "0.00387096 [SI::'m²']", "1/24 [USCustomaryUnits::'ft²']"},
		{"speed", "1.524 [SI::'m/s']", "1.524 [SI::'m/s']", "5.0 [USCustomaryUnits::'ft/s']"},
		{"square", "0.83612736 [SI::'m²']", "0.83612736 [SI::'m²']", "9.0 [USCustomaryUnits::'ft²']"},
		{"pressure", "556027750/16129 [SI::'kg⋅m⁻¹⋅s⁻²']", "556027750/16129 [SI::'kg⋅m⁻¹⋅s⁻²']", "5.0 [USCustomaryUnits::'lbf/in²']"},
		{"force", "6 [SI::N]", "6 [SI::N]", "3000000/2224111 [USCustomaryUnits::lbf]"},
		// Energy and moment of force share a dimension: untyped, neither US unit is chosen and
		// the coherent SI unit stands; the declared type decides.
		{"work", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "27.116361312 [SI::'kg⋅m²⋅s⁻²']"},
		{"energy", "27.116361312 [SI::J]", "27.116361312 [SI::J]", "20.0 [USCustomaryUnits::'ft⋅lbf']"},
		{"moment", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "27.116361312 [SI::'kg⋅m²⋅s⁻²']", "20.0 [USCustomaryUnits::'lbf⋅ft']"},
		// The library declares no US customary unit of torque or of electric charge: coherent SI.
		{"torque", "27.116361312 [SI::'N⋅m']", "27.116361312 [SI::'N⋅m']", "27.116361312 [SI::'N⋅m']"},
		{"charge", "6 [SI::C]", "6 [SI::C]", "6 [SI::C]"},
		// A literal keeps the unit it is written in, and ConvertQuantity chooses one result's unit.
		{"literal", "5 [mm]", "5 [mm]", "5 [mm]"},
		{"converted", "609.6 [mm]", "609.6 [mm]", "609.6 [mm]"},
		{"ratio", "0.3048", "0.3048", "0.3048"},
		// A bare magnitude is read from the evaluated quantity, so no verdict depends on the system.
		{"whole", "2", "2", "2"},
		{"holds", "true", "true", "true"},
	} {
		for _, mode := range []struct {
			name  string
			flags []string
			want  string
		}{
			{"unset", nil, tc.unset},
			{"si", []string{"-unit-system", "si"}, tc.si},
			{"us-customary", []string{"-unit-system", "us-customary"}, tc.us},
		} {
			if got := eval(tc.feature, mode.flags...); got != mode.want {
				t.Errorf("%s under %s = %s, want %s", tc.feature, mode.name, got, mode.want)
			}
		}
	}
}

// An unknown or empty unit system is refused at startup, naming the systems there are.
func TestUnitSystemFlagRefusesAnUnknownSystem(t *testing.T) {
	binary := buildCLI(t)
	for _, name := range []string{"imperial", ""} {
		cmd := exec.Command(binary, "-unit-system", name, "-e", "1 + 1")
		var errs bytes.Buffer
		cmd.Stderr = &errs
		if err := cmd.Run(); err == nil {
			t.Errorf("-unit-system %q was accepted", name)
		}
		if !strings.Contains(errs.String(), "si or us-customary") {
			t.Errorf("-unit-system %q says %q, want the systems named", name, errs.String())
		}
	}
}

// -schedule explore tables each outcome's computed quantities in the unit system, as one run reports them.
func TestUnitSystemFlagReportsExploredOutcomes(t *testing.T) {
	binary := buildCLI(t)
	model := filepath.Join(t.TempDir(), "a.sysml")
	if err := os.WriteFile(model, []byte(`package P {
	private import ISQ::*;
	private import USCustomaryUnits::*;
	action def A {
		out total : LengthValue = 1 [ft] + 1 [ft];
		out written : LengthValue = 3 [ft];
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []struct {
		flags []string
		want  string
	}{
		{nil, "total = [2 [ft]]; written = [3 [ft]]"},
		{[]string{"-unit-system", "si"}, "total = [0.6096 [SI::m]]; written = [3 [ft]]"},
		{[]string{"-unit-system", "us-customary"}, "total = [2 [ft]]; written = [3 [ft]]"},
	} {
		for _, form := range [][]string{nil, {"-json"}} {
			args := append(append(append([]string{}, mode.flags...), form...), "-schedule", "explore", "-action", "P::A", model)
			out, err := exec.Command(binary, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
			if !strings.Contains(string(out), mode.want) {
				t.Errorf("%v reports\n%s\nwant %s", args, out, mode.want)
			}
			if form != nil && len(mode.flags) > 0 && mode.flags[1] == "si" && !strings.Contains(string(out), `"value": "[0.6096 [SI::m]]"`) {
				t.Errorf("%v lists no value in the system's unit:\n%s", args, out)
			}
		}
	}
}

// An action output a quantity value type declares is reported in the unit the system has
// for that type, by one run and by -schedule explore alike.
func TestUnitSystemFlagReportsDeclaredActionOutputs(t *testing.T) {
	binary := buildCLI(t)
	model := filepath.Join(t.TempDir(), "w.sysml")
	if err := os.WriteFile(model, []byte(`package W {
	private import ISQ::*;
	private import USCustomaryUnits::*;
	action def Stretch {
		out e : EnergyValue = 10 [lbf] * 2 [ft];
		out m : MomentOfForceValue = 10 [lbf] * 2 [ft];
	}
}
`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []struct {
		flags []string
		e, m  string
	}{
		{nil, "e = [27.116361312 [SI::'kg⋅m²⋅s⁻²']]", "m = [27.116361312 [SI::'kg⋅m²⋅s⁻²']]"},
		{[]string{"-unit-system", "si"}, "e = [27.116361312 [SI::J]]", "m = [27.116361312 [SI::'kg⋅m²⋅s⁻²']]"},
		{[]string{"-unit-system", "us-customary"}, "e = [20.0 [USCustomaryUnits::'ft⋅lbf']]", "m = [20.0 [USCustomaryUnits::'lbf⋅ft']]"},
	} {
		for _, schedule := range [][]string{nil, {"-schedule", "explore"}} {
			args := append(append(append([]string{}, mode.flags...), schedule...), "-action", "W::Stretch", model)
			out, err := exec.Command(binary, args...).CombinedOutput()
			if err != nil {
				t.Fatalf("%v: %v\n%s", args, err, out)
			}
			for _, want := range []string{mode.e, mode.m} {
				if !strings.Contains(string(out), want) {
					t.Errorf("%v reports\n%s\nwant %s", args, out, want)
				}
			}
		}
	}
}
