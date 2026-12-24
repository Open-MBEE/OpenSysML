package fmi

import (
	"strings"
	"testing"

	execfmi "github.com/Open-MBEE/OpenSysML/internal/exec/fmi"
)

// The tests of this file pin the import contract docs/reference/fmi.md
// promises: a change that fails one changes what a persisted import reads as.

// imported is the notation of a description the test wrote.
func imported(t *testing.T, d *execfmi.Description) string {
	t.Helper()
	out, err := Notation(d, Options{URI: "file:///x.fmu"})
	if err != nil {
		t.Fatalf("Notation: %v", err)
	}
	return string(out)
}

// importedXML is the notation of a model description written as XML.
func importedXML(t *testing.T, xml string) string {
	t.Helper()
	d, err := execfmi.ParseModelDescription([]byte(xml))
	if err != nil {
		t.Fatalf("ParseModelDescription: %v", err)
	}
	return imported(t, d)
}

func requireLines(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, line := range want {
		if !strings.Contains(text, line) {
			t.Errorf("notation lacks %q:\n%s", line, text)
		}
	}
}

func refuseLines(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, line := range unwanted {
		if strings.Contains(text, line) {
			t.Errorf("notation holds %q:\n%s", line, text)
		}
	}
}

// TestQuantityTypeTable: each dimension the reference lists types as its ISQ
// value type, measured in the unit expression of the documented spelling.
func TestQuantityTypeTable(t *testing.T) {
	table := []struct {
		base      execfmi.BaseUnit
		typ, expr string
	}{
		{execfmi.BaseUnit{Kg: 1}, "MassValue", "kg"},
		{execfmi.BaseUnit{M: 1}, "LengthValue", "m"},
		{execfmi.BaseUnit{S: 1}, "DurationValue", "s"},
		{execfmi.BaseUnit{A: 1}, "ElectricCurrentValue", "A"},
		{execfmi.BaseUnit{K: 1}, "ThermodynamicTemperatureValue", "K"},
		{execfmi.BaseUnit{Mol: 1}, "AmountOfSubstanceValue", "mol"},
		{execfmi.BaseUnit{Cd: 1}, "LuminousIntensityValue", "cd"},
		{execfmi.BaseUnit{M: 2}, "AreaValue", "m^2"},
		{execfmi.BaseUnit{M: 3}, "VolumeValue", "m^3"},
		{execfmi.BaseUnit{M: 1, S: -1}, "SpeedValue", "m/s"},
		{execfmi.BaseUnit{M: 1, S: -2}, "AccelerationValue", "m/s^2"},
		{execfmi.BaseUnit{S: -1}, "FrequencyValue", "1/s"},
		{execfmi.BaseUnit{Kg: 1, M: 1, S: -2}, "ForceValue", "kg*m/s^2"},
		{execfmi.BaseUnit{Kg: 1, M: -1, S: -2}, "PressureValue", "kg/m/s^2"},
		{execfmi.BaseUnit{Kg: 1, M: 2, S: -2}, "EnergyValue", "kg*m^2/s^2"},
		{execfmi.BaseUnit{Kg: 1, M: 2, S: -3}, "PowerValue", "kg*m^2/s^3"},
		{execfmi.BaseUnit{S: 1, A: 1}, "ElectricChargeValue", "s*A"},
		{execfmi.BaseUnit{Kg: 1, M: 2, S: -3, A: -1}, "ElectricPotentialValue", "kg*m^2/s^3/A"},
		{execfmi.BaseUnit{Kg: 1, M: 2, S: -3, A: -2}, "ResistanceValue", "kg*m^2/s^3/A^2"},
		{execfmi.BaseUnit{Kg: -1, M: -2, S: 4, A: 2}, "CapacitanceValue", "s^4*A^2/kg/m^2"},
		{execfmi.BaseUnit{Kg: 1, M: 2, S: -2, A: -2}, "InductanceValue", "kg*m^2/s^2/A^2"},
		{execfmi.BaseUnit{Kg: 1, M: -3}, "MassDensityValue", "kg/m^3"},
		{execfmi.BaseUnit{Rad: 1, S: -1}, "AngularVelocityValue", "rad/s"},
		{execfmi.BaseUnit{Kg: 1, S: -1}, "MassFlowRateValue", "kg/s"},
		{execfmi.BaseUnit{M: 3, S: -1}, "VolumeFlowRateValue", "m^3/s"},
	}
	if len(table) != len(isqTypes) {
		t.Errorf("the table pins %d dimensions, the importer types %d: pin and document the difference", len(table), len(isqTypes))
	}
	for _, tc := range table {
		t.Run(tc.typ, func(t *testing.T) {
			base := tc.base
			base.Factor = 1
			text := imported(t, &execfmi.Description{
				FMIVersion: execfmi.Version2, ModelName: "Q",
				Units: []execfmi.Unit{{Name: "u", Base: &base}},
				Variables: []execfmi.Variable{
					{Name: "q", Causality: execfmi.CausalityParameter, Kind: execfmi.KindReal, Unit: "u", Start: "1", HasStart: true},
				},
			})
			requireLines(t, text,
				"in q : "+tc.typ+"[1] = 1.0 ["+tc.expr+`] { @ToolVariable { name = "q"; } }`,
				"private import ISQ::*;", "private import SI::*;")
		})
	}
}

// TestUnitsOutsideTheTable: a coherent dimension the table does not hold is a
// ScalarQuantityValue, a non-coherent unit stays a number under a comment, and
// each library is imported only by the notation that names it.
func TestUnitsOutsideTheTable(t *testing.T) {
	text := imported(t, &execfmi.Description{
		FMIVersion: execfmi.Version2, ModelName: "U",
		Units: []execfmi.Unit{
			{Name: "odd", Base: &execfmi.BaseUnit{M: 1, S: -1, Mol: -1, Factor: 1}},
			{Name: "km", Base: &execfmi.BaseUnit{M: 1, Factor: 1000}},
			{Name: "degC", Base: &execfmi.BaseUnit{K: 1, Factor: 1, Offset: 273.15}},
		},
		Variables: []execfmi.Variable{
			{Name: "o", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal, Unit: "odd"},
			{Name: "d", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal, Unit: "km", Start: "5", HasStart: true},
			{Name: "temp", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal, Unit: "degC"},
			{Name: "force", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal, Unit: "N"},
		},
	})
	requireLines(t, text,
		"private import Quantities::*;",
		`in o : ScalarQuantityValue[1] { @ToolVariable { name = "o"; } }`,
		`in d : Real[1] = 5.0 { @ToolVariable { name = "d"; } } // km`,
		`return temp : Real[1] { @ToolVariable { name = "temp"; } } // degC`,
		`out force : Real[1] { @ToolVariable { name = "force"; } } // N`)
	// Nothing is typed from the ISQ table and no start literal names a unit.
	refuseLines(t, text, "private import ISQ::*;", "private import SI::*;")

	typed := imported(t, &execfmi.Description{
		FMIVersion: execfmi.Version2, ModelName: "T",
		Variables: []execfmi.Variable{{Name: "h", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal, Unit: "m"}},
	})
	requireLines(t, typed, "private import ISQ::*;", `return h : LengthValue[1] { @ToolVariable { name = "h"; } }`)
	refuseLines(t, typed, "private import SI::*;", "private import Quantities::*;")
}

// TestScalarTypesAndStartLiterals: each scalar kind's type and literal, and a
// start value written on `in` parameters alone.
func TestScalarTypesAndStartLiterals(t *testing.T) {
	text := importedXML(t, `<fmiModelDescription fmiVersion="2.0" modelName="S"><ModelVariables>
<ScalarVariable name="r" valueReference="1" causality="parameter"><Real start="2"/></ScalarVariable>
<ScalarVariable name="i" valueReference="2" causality="input"><Integer start="-3"/></ScalarVariable>
<ScalarVariable name="e" valueReference="3" causality="input"><Enumeration declaredType="E" start="2"/></ScalarVariable>
<ScalarVariable name="b" valueReference="4" causality="input"><Boolean start="true"/></ScalarVariable>
<ScalarVariable name="s" valueReference="5" causality="parameter"><String start="a &quot;b&quot;"/></ScalarVariable>
<ScalarVariable name="bare" valueReference="6" causality="input"><Real/></ScalarVariable>
<ScalarVariable name="y" valueReference="7" causality="output"><Real start="9"/></ScalarVariable>
<ScalarVariable name="cp" valueReference="8" causality="calculatedParameter"><Integer/></ScalarVariable>
<ScalarVariable name="hidden" valueReference="9" causality="local"><Real start="1"/></ScalarVariable>
<ScalarVariable name="clock" valueReference="10" causality="independent"><Real/></ScalarVariable>
</ModelVariables></fmiModelDescription>`)
	requireLines(t, text,
		`in r : Real[1] = 2.0 { @ToolVariable { name = "r"; } }`,
		`in i : Integer[1] = -3 { @ToolVariable { name = "i"; } }`,
		`in e : Integer[1] = 2 { @ToolVariable { name = "e"; } }`,
		`in b : Boolean[1] = true { @ToolVariable { name = "b"; } }`,
		`in s : String[1] = "a \"b\"" { @ToolVariable { name = "s"; } }`,
		`in bare : Real[1] { @ToolVariable { name = "bare"; } }`,
		`return y : Real[1] { @ToolVariable { name = "y"; } }`,
		`out cp : Integer[1] { @ToolVariable { name = "cp"; } }`)
	// local and independent variables are read but bind no parameter.
	refuseLines(t, text, "hidden", "clock")
}

// TestArrayElementTypesAndStarts: a fixed one-dimensional array takes its
// variable's scalar type, a real one keeps its unit as a comment, and a
// String array's <Start> children are not read.
func TestArrayElementTypesAndStarts(t *testing.T) {
	text := importedXML(t, `<fmiModelDescription fmiVersion="3.0" modelName="A" instantiationToken="t"><ModelVariables>
<Float64 name="f" valueReference="1" causality="input" unit="m" start="1 2.5"><Dimension start="2"/></Float64>
<Int32 name="i" valueReference="2" causality="input" start="1 2"><Dimension start="2"/></Int32>
<Boolean name="b" valueReference="3" causality="input" start="true false"><Dimension start="2"/></Boolean>
<Enumeration name="e" valueReference="4" causality="input" start="1 2"><Dimension start="2"/></Enumeration>
<String name="s" valueReference="5" causality="input"><Dimension start="2"/><Start value="x"/><Start value="y"/></String>
<String name="one" valueReference="6" causality="parameter"><Start value="x"/></String>
<Float64 name="bare" valueReference="7" causality="input"><Dimension start="3"/></Float64>
<Float64 name="y" valueReference="8" causality="output" start="0 0"><Dimension start="2"/></Float64>
</ModelVariables></fmiModelDescription>`)
	requireLines(t, text,
		`in f : Real[2] nonunique = (1.0, 2.5) { @ToolVariable { name = "f"; } } // m`,
		`in i : Integer[2] nonunique = (1, 2) { @ToolVariable { name = "i"; } }`,
		`in b : Boolean[2] nonunique = (true, false) { @ToolVariable { name = "b"; } }`,
		`in e : Integer[2] nonunique = (1, 2) { @ToolVariable { name = "e"; } }`,
		`in s : String[2] nonunique { @ToolVariable { name = "s"; } }`,
		`in one : String[1] { @ToolVariable { name = "one"; } }`,
		`in bare : Real[3] nonunique { @ToolVariable { name = "bare"; } }`,
		`return y : Real[2] nonunique { @ToolVariable { name = "y"; } }`)
	refuseLines(t, text, "private import ISQ::*;", "private import SI::*;")
}

// TestOnlySkippedOutputsReturnTime: outputs that are all skipped leave their
// comments and the calc still returns fmi:time.
func TestOnlySkippedOutputsReturnTime(t *testing.T) {
	text := imported(t, &execfmi.Description{
		FMIVersion: execfmi.Version3, ModelName: "B",
		Variables: []execfmi.Variable{
			{Name: "blob", Causality: execfmi.CausalityOutput, Kind: execfmi.KindBinary, FMIType: "Binary"},
			{Name: "tick", Causality: execfmi.CausalityOutput, Kind: execfmi.KindClock, FMIType: "Clock"},
			{Name: "m", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal,
				Dimensions: []execfmi.Dimension{{Start: 2, HasStart: true}, {Start: 2, HasStart: true}}},
		},
	})
	requireLines(t, text,
		"// blob Binary not imported: Binary is not an imported type",
		"// tick Clock not imported: Clock is not an imported type",
		"// multi-dimensional array m not imported",
		`return time : Real[1] { @ToolVariable { name = "fmi:time"; } }`)
}

// TestExperimentParameters: startTime and stopTime are always written, with
// the defaults 0 and 1 when the description declares no experiment; stepSize
// and tolerance only where it declares them.
func TestExperimentParameters(t *testing.T) {
	bare := imported(t, &execfmi.Description{FMIVersion: execfmi.Version2, ModelName: "E"})
	requireLines(t, bare,
		`in startTime : Real[1] = 0.0 { @ToolVariable { name = "fmi:startTime"; } }`,
		`in stopTime : Real[1] = 1.0 { @ToolVariable { name = "fmi:stopTime"; } }`)
	refuseLines(t, bare, "fmi:stepSize", "fmi:tolerance")

	full := imported(t, &execfmi.Description{FMIVersion: execfmi.Version2, ModelName: "E",
		DefaultExperiment: &execfmi.Experiment{StartTime: 1, HasStart: true, StopTime: 4, HasStop: true,
			StepSize: 0.5, HasStepSize: true, Tolerance: 1e-6, HasTolerance: true}})
	requireLines(t, full,
		`in startTime : Real[1] = 1.0 { @ToolVariable { name = "fmi:startTime"; } }`,
		`in stopTime : Real[1] = 4.0 { @ToolVariable { name = "fmi:stopTime"; } }`,
		`in stepSize : Real[1] = 0.5 { @ToolVariable { name = "fmi:stepSize"; } }`,
		`in tolerance : Real[1] = 1e-06 { @ToolVariable { name = "fmi:tolerance"; } }`)
}

// TestNameClaimOrder: the calc claims its name, then the reserved names,
// then inputs, then outputs, so an output declared first yields to an input.
func TestNameClaimOrder(t *testing.T) {
	real := func(name string, c execfmi.Causality) execfmi.Variable {
		return execfmi.Variable{Name: name, Causality: c, Kind: execfmi.KindReal}
	}
	text := imported(t, &execfmi.Description{
		FMIVersion: execfmi.Version2, ModelName: "M",
		Variables: []execfmi.Variable{
			real("a.b", execfmi.CausalityOutput),
			real("a_b", execfmi.CausalityInput),
			real("a b", execfmi.CausalityParameter),
			real("M", execfmi.CausalityInput),
			real("a-b", execfmi.CausalityOutput),
		},
	})
	requireLines(t, text,
		"calc def M {",
		`in a_b : Real[1] { @ToolVariable { name = "a_b"; } }`,
		`in a_b_2 : Real[1] { @ToolVariable { name = "a b"; } }`,
		`in M_2 : Real[1] { @ToolVariable { name = "M"; } }`,
		`return a_b_3 : Real[1] { @ToolVariable { name = "a.b"; } }`,
		`out a_b_4 : Real[1] { @ToolVariable { name = "a-b"; } }`)
}

// TestReservedNames: startTime, stopTime and time are reserved in every
// import; stepSize and tolerance only where the experiment declares them.
func TestReservedNames(t *testing.T) {
	variables := []execfmi.Variable{
		{Name: "startTime", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
		{Name: "stopTime", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
		{Name: "stepSize", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
		{Name: "tolerance", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
		{Name: "time", Causality: execfmi.CausalityInput, Kind: execfmi.KindReal},
	}
	bare := imported(t, &execfmi.Description{FMIVersion: execfmi.Version2, ModelName: "R", Variables: variables})
	requireLines(t, bare,
		`in startTime_2 : Real[1] { @ToolVariable { name = "startTime"; } }`,
		`in stopTime_2 : Real[1] { @ToolVariable { name = "stopTime"; } }`,
		`in stepSize : Real[1] { @ToolVariable { name = "stepSize"; } }`,
		`in tolerance : Real[1] { @ToolVariable { name = "tolerance"; } }`,
		`in time_2 : Real[1] { @ToolVariable { name = "time"; } }`,
		`return time : Real[1] { @ToolVariable { name = "fmi:time"; } }`)

	// time stays reserved where an output takes the return.
	full := imported(t, &execfmi.Description{FMIVersion: execfmi.Version2, ModelName: "R",
		DefaultExperiment: &execfmi.Experiment{StepSize: 0.5, HasStepSize: true, Tolerance: 0.1, HasTolerance: true},
		Variables:         append(variables[2:], execfmi.Variable{Name: "y", Causality: execfmi.CausalityOutput, Kind: execfmi.KindReal})})
	requireLines(t, full,
		`in stepSize_2 : Real[1] { @ToolVariable { name = "stepSize"; } }`,
		`in tolerance_2 : Real[1] { @ToolVariable { name = "tolerance"; } }`,
		`in time_2 : Real[1] { @ToolVariable { name = "time"; } }`,
		`in stepSize : Real[1] = 0.5 { @ToolVariable { name = "fmi:stepSize"; } }`,
		`in tolerance : Real[1] = 0.1 { @ToolVariable { name = "fmi:tolerance"; } }`,
		`return y : Real[1] { @ToolVariable { name = "y"; } }`)
}
