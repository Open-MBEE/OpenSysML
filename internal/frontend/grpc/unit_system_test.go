package grpc

import (
	"context"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const unitSystemModel = `package U {
	private import SI::*;
	private import USCustomaryUnits::*;
	attribute sum = 1 ['in'] + 25.4 [mm];
	attribute area = 2 ['in'] * 3 ['in'];
	calc def Reach { 1 ['in'] + 25.4 [mm] }
	action def Stretch { out total = 1 ['in'] + 25.4 [mm]; }
	part thing;
	analysis def Span { subject s; return total = 1 ['in'] + 25.4 [mm]; }
	constraint def TwoFeet { QuantityCalculations::ToInteger(1 [ft] + 1 [ft]) == 2 }
}`

func parseUnitSystemModel(t *testing.T, srv *Service) string {
	t.Helper()
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: unitSystemModel},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	return parsed.ModelHash
}

// EvaluateRequest.unit_system reports a computed quantity in the system named and the answer
// names it; unset, the result is in the unit its operation gives and the answer names none.
func TestEvaluateUnitSystem(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseUnitSystemModel(t, srv)
	for _, tc := range []struct{ expression, system, unit string }{
		{"U::sum", "", "'in'"},
		{"U::sum", "si", "SI::m"},
		{"U::sum", "us-customary", "USCustomaryUnits::ft"},
		{"U::area", "", "SI::'m²'"},
		{"U::area", "si", "SI::'m²'"},
		{"U::area", "us-customary", "USCustomaryUnits::'ft²'"},
	} {
		resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: tc.expression, UnitSystem: tc.system})
		if err != nil || resp.Error != "" {
			t.Fatalf("Evaluate(%s, %q): %v %s", tc.expression, tc.system, err, resp.GetError())
		}
		if got := resp.Result.GetQuantity().GetUnit(); got != tc.unit {
			t.Errorf("Evaluate(%s, %q) is in %s, want %s", tc.expression, tc.system, got, tc.unit)
		}
		if resp.UnitSystem != tc.system {
			t.Errorf("Evaluate(%s, %q) names the unit system %q", tc.expression, tc.system, resp.UnitSystem)
		}
	}
}

// reportedUnit is the unit of a quantity, or of the one quantity a result holds.
func reportedUnit(value *pb.Value) string {
	if elements := value.GetSequence().GetElements(); len(elements) == 1 {
		value = elements[0]
	}
	return value.GetQuantity().GetUnit()
}

// unit_system on EvaluateCalc, ExecuteAction and RunAnalysis reports what each computes as
// Evaluate does, and each answer names the system.
func TestUnitSystemOnCalcActionAndAnalysis(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseUnitSystemModel(t, srv)
	for _, tc := range []struct{ system, unit string }{
		{"", "'in'"},
		{"si", "SI::m"},
		{"us-customary", "USCustomaryUnits::ft"},
	} {
		calc, err := srv.EvaluateCalc(context.Background(), &pb.EvaluateCalcRequest{
			ModelHash: hash, SymbolId: "U::Reach", UnitSystem: tc.system,
		})
		if err != nil || calc.Error != "" {
			t.Fatalf("EvaluateCalc under %q: %v %s", tc.system, err, calc.GetError())
		}
		if got := reportedUnit(calc.Result); got != tc.unit || calc.UnitSystem != tc.system {
			t.Errorf("EvaluateCalc under %q is in %s naming %q, want %s", tc.system, got, calc.UnitSystem, tc.unit)
		}
		action, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
			ModelHash: hash, ActionSymbolId: "U::Stretch", UnitSystem: tc.system,
		})
		if err != nil || action.Error != "" {
			t.Fatalf("ExecuteAction under %q: %v %s", tc.system, err, action.GetError())
		}
		if got := reportedUnit(action.Outputs["total"]); got != tc.unit || action.UnitSystem != tc.system {
			t.Errorf("ExecuteAction under %q is in %s naming %q, want %s", tc.system, got, action.UnitSystem, tc.unit)
		}
		run, err := srv.RunAnalysis(context.Background(), &pb.RunAnalysisRequest{ModelHash: hash, SymbolId: "U::Span", SubjectSymbolId: "U::thing", UnitSystem: tc.system})
		if err != nil || run.Error != "" {
			t.Fatalf("RunAnalysis under %q: %v %s", tc.system, err, run.GetError())
		}
		if len(run.Outputs) != 1 {
			t.Fatalf("RunAnalysis under %q reports %d outputs, want 1", tc.system, len(run.Outputs))
		}
		if got := reportedUnit(run.Outputs[0].Value); got != tc.unit || run.UnitSystem != tc.system {
			t.Errorf("RunAnalysis under %q is in %s naming %q, want %s", tc.system, got, run.UnitSystem, tc.unit)
		}
	}
}

// An action output a quantity value type declares reports as a calculation's return of that
// type does: the type says which of two units of one dimension the unit system means.
func TestUnitSystemReportsDeclaredActionOutputs(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: `package W {
	private import ISQ::*;
	private import USCustomaryUnits::*;
	calc def Work { return : EnergyValue = 10 [lbf] * 2 [ft]; }
	calc def Turn { return : MomentOfForceValue = 10 [lbf] * 2 [ft]; }
	action def Stretch {
		out e : EnergyValue = 10 [lbf] * 2 [ft];
		out m : MomentOfForceValue = 10 [lbf] * 2 [ft];
		out bare = 10 [lbf] * 2 [ft];
		out written : EnergyValue = 5 [SI::J];
	}
}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, system := range []string{"si", "us-customary"} {
		action, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
			ModelHash: parsed.ModelHash, ActionSymbolId: "W::Stretch", UnitSystem: system,
		})
		if err != nil || action.Error != "" {
			t.Fatalf("ExecuteAction under %q: %v %s", system, err, action.GetError())
		}
		for output, calc := range map[string]string{"e": "W::Work", "m": "W::Turn"} {
			returned, err := srv.EvaluateCalc(context.Background(), &pb.EvaluateCalcRequest{
				ModelHash: parsed.ModelHash, SymbolId: calc, UnitSystem: system,
			})
			if err != nil || returned.Error != "" {
				t.Fatalf("EvaluateCalc %s under %q: %v %s", calc, system, err, returned.GetError())
			}
			if got, want := reportedUnit(action.Outputs[output]), reportedUnit(returned.Result); got != want {
				t.Errorf("output %s under %q is in %s, want %s as %s returns", output, system, got, want, calc)
			}
		}
		if got := reportedUnit(action.Outputs["bare"]); got != "SI::'kg⋅m²⋅s⁻²'" {
			t.Errorf("an output of no declared type under %q is in %s, want SI::'kg⋅m²⋅s⁻²'", system, got)
		}
		if got := reportedUnit(action.Outputs["written"]); got != "SI::J" {
			t.Errorf("a written output under %q is in %s, want SI::J", system, got)
		}
	}
	usc, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
		ModelHash: parsed.ModelHash, ActionSymbolId: "W::Stretch", UnitSystem: "us-customary",
	})
	if err != nil {
		t.Fatal(err)
	}
	for output, want := range map[string]string{"e": "USCustomaryUnits::'ft⋅lbf'", "m": "USCustomaryUnits::'lbf⋅ft'"} {
		if got := reportedUnit(usc.Outputs[output]); got != want {
			t.Errorf("output %s under us-customary is in %s, want %s", output, got, want)
		}
	}
	unset, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{ModelHash: parsed.ModelHash, ActionSymbolId: "W::Stretch"})
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{"e", "m"} {
		if got := reportedUnit(unset.Outputs[output]); got != "SI::'kg⋅m²⋅s⁻²'" {
			t.Errorf("output %s with no unit system is in %s, want it as evaluated, SI::'kg⋅m²⋅s⁻²'", output, got)
		}
		if got := unset.Outputs[output].GetQuantity().GetValueType(); got != usc.Outputs[output].GetQuantity().GetValueType() {
			t.Errorf("output %s is of %q with no unit system and %q under one", output, got, usc.Outputs[output].GetQuantity().GetValueType())
		}
	}
}

// A declared type that restricts its unit to no kind leaves the kind to the unit the result
// is in: a joule sum held as a quantity of any unit is still reported as energy.
func TestUnitSystemKeepsTheUnitsKindUnderAnUnrestrictedType(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: `package G {
	private import SI::*;
	private import Quantities::*;
	attribute def Reading :> ScalarQuantityValue;
	calc def Sum { return : Reading = 1 [J] + 1 [J]; }
	action def Read {
		out held : Reading = 1 [J] + 1 [J];
		out any : ScalarQuantityValue = 1 [J] + 1 [J];
		out bare = 1 [J] + 1 [J];
	}
}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	const want = "USCustomaryUnits::'ft⋅lbf'"
	returned, err := srv.EvaluateCalc(context.Background(), &pb.EvaluateCalcRequest{ModelHash: parsed.ModelHash, SymbolId: "G::Sum", UnitSystem: "us-customary"})
	if err != nil || returned.Error != "" {
		t.Fatalf("EvaluateCalc: %v %s", err, returned.GetError())
	}
	if got := reportedUnit(returned.Result); got != want {
		t.Errorf("a joule sum returned as a Reading is in %s, want %s", got, want)
	}
	action, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{ModelHash: parsed.ModelHash, ActionSymbolId: "G::Read", UnitSystem: "us-customary"})
	if err != nil || action.Error != "" {
		t.Fatalf("ExecuteAction: %v %s", err, action.GetError())
	}
	for _, output := range []string{"held", "any", "bare"} {
		if got := reportedUnit(action.Outputs[output]); got != want {
			t.Errorf("output %s is in %s, want %s", output, got, want)
		}
	}
}

// A unit system is how a result is reported, so no value read bare and no verdict depends on it.
func TestUnitSystemChangesNoVerdict(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseUnitSystemModel(t, srv)
	for _, system := range []string{"", "si", "us-customary"} {
		resp, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{
			ModelHash: hash, Expression: "QuantityCalculations::ToInteger(1 [ft] + 1 [ft])", ContextSymbolId: "U", UnitSystem: system,
		})
		if err != nil || resp.Error != "" || resp.Result.GetIntValue() != 2 {
			t.Errorf("ToInteger of a two-foot sum under %q: %v %s %v, want 2", system, err, resp.GetError(), resp.GetResult())
		}
		verdict, err := srv.VerifyConstraint(context.Background(), &pb.VerifyConstraintRequest{ModelHash: hash, SymbolId: "U::TwoFeet"})
		if err != nil || !verdict.GetVerdict().GetHolds() {
			t.Errorf("TwoFeet under %q: %v %v, want it satisfied", system, err, verdict)
		}
	}
}

// TestGRPCRobustnessUnitSystem: a unit system the service does not know is an invalid
// argument, and a service without the capability refuses the field rather than ignoring it.
func TestGRPCRobustnessUnitSystem(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := parseUnitSystemModel(t, srv)
	for _, name := range []string{"imperial", " ", "SI "} {
		_, err := srv.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: hash, Expression: "U::sum", UnitSystem: name})
		if connect.CodeOf(err) != connect.CodeInvalidArgument {
			t.Errorf("unit_system %q: %v, want INVALID_ARGUMENT", name, err)
		}
	}
	old := mustNewServiceWithout(t, CapabilityUnitSystem)
	oldHash := parseUnitSystemModel(t, old)
	if _, err := old.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: oldHash, Expression: "U::sum", UnitSystem: "si"}); connect.CodeOf(err) != connect.CodeUnimplemented {
		t.Errorf("without the capability: %v, want UNIMPLEMENTED", err)
	}
	if resp, err := old.Evaluate(context.Background(), &pb.EvaluateRequest{ModelHash: oldHash, Expression: "U::sum"}); err != nil || resp.Error != "" {
		t.Errorf("without the capability, no unit system asked: %v %s", err, resp.GetError())
	}
	// The other three RPCs refuse the field the same two ways, before they look the model up.
	for _, srv := range []*Service{srv, old} {
		name, want := "imperial", connect.CodeInvalidArgument
		if srv == old {
			name, want = "si", connect.CodeUnimplemented
		}
		if _, err := srv.EvaluateCalc(context.Background(), &pb.EvaluateCalcRequest{SymbolId: "U::Reach", UnitSystem: name}); connect.CodeOf(err) != want {
			t.Errorf("EvaluateCalc unit_system %q: %v, want %v", name, err, want)
		}
		if _, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{ActionSymbolId: "U::Stretch", UnitSystem: name}); connect.CodeOf(err) != want {
			t.Errorf("ExecuteAction unit_system %q: %v, want %v", name, err, want)
		}
		if _, err := srv.RunAnalysis(context.Background(), &pb.RunAnalysisRequest{SymbolId: "U::Span", UnitSystem: name}); connect.CodeOf(err) != want {
			t.Errorf("RunAnalysis unit_system %q: %v, want %v", name, err, want)
		}
	}
}

// A unit typed by a specialization of a unit definition, or subsetting another unit, is of that
// definition's kind: a sum in a model's own length unit reports in the system's length unit.
func TestUnitSystemReportsAUnitOfASpecializedUnitDefinition(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: `package G {
    private import SI::*;
    private import ISQ::*;
    private import Quantities::*;
    private import MeasurementReferences::*;
    attribute def SurveyUnit :> LengthUnit;
    attribute <ch> chain : SurveyUnit { :>> unitConversion: ConversionByConvention { :>> referenceUnit = m; :>> conversionFactor = 20.1168; } }
    attribute <rd> rod : LengthUnit { :>> unitConversion: ConversionByConvention { :>> referenceUnit = m; :>> conversionFactor = 5.0292; } }
    attribute <sch> surveyChain :> ch;
    attribute <srd> surveyRod :> rd;
    action def Survey {
        out specialized = 1 [ch] + 1 [ch];
        out generic : ScalarQuantityValue = 1 [ch] + 1 [ch];
        out length : LengthValue = 1 [ch] + 1 [ch];
        out direct = 1 [rd] + 1 [rd];
        out subsetting = 1 [sch] + 1 [sch];
        out subsettingDirect = 1 [srd] + 1 [srd];
    }
}`},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	for _, tc := range []struct{ system, unit string }{
		{"us-customary", "USCustomaryUnits::ft"},
		{"si", "SI::m"},
	} {
		action, err := srv.ExecuteAction(context.Background(), &pb.ExecuteActionRequest{
			ModelHash: parsed.ModelHash, ActionSymbolId: "G::Survey", UnitSystem: tc.system,
		})
		if err != nil || action.Error != "" {
			t.Fatalf("ExecuteAction under %s: %v %s", tc.system, err, action.GetError())
		}
		for _, output := range []string{"specialized", "generic", "length", "direct", "subsetting", "subsettingDirect"} {
			if got := reportedUnit(action.Outputs[output]); got != tc.unit {
				t.Errorf("under %s output %s is in %s, want %s", tc.system, output, got, tc.unit)
			}
		}
	}
}
