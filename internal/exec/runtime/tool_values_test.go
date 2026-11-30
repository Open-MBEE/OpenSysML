package runtime

import (
	"errors"
	"strings"
	"testing"
)

const toolValuesModel = `package test {
	private import ScalarValues::*;
	private import ISQ::*;
	private import AnalysisTooling::*;

	enum def Mode { enum idle; enum busy; }
	enum def Other { enum idle; }

	part def Hub { attribute serial : String = "h1"; }
	part def Wheel { attribute radius : LengthValue = 30 [SI::cm]; ref part hub : Hub; }
	part def Car {
		attribute mass : MassValue = 1200 [SI::kg];
		attribute mode : Mode = Mode::busy;
		attribute tags : String[*] = ("a", "b");
		attribute unset : Real;
		part hub : Hub;
		part wheels : Wheel[2] { :>> hub = Car::hub; }
	}
	part def Link { ref part next : Link; }
	part chain : Link { :>> next = chain; }
	part car : Car;

	calc def Next {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in m : Mode { @ToolVariable { name = "m"; } }
		return : Mode[1];
	}
	calc def Inspect {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in ref c : Car { @ToolVariable { name = "c"; } }
		return : String[1];
	}
	calc def Follow {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in ref l : Link { @ToolVariable { name = "l"; } }
		return : String[1];
	}
}`

func toolFeature(t *testing.T, inst *ToolInstance, name string) ToolValue {
	t.Helper()
	for _, f := range inst.Features {
		if f.Name == name {
			return f.Value
		}
	}
	t.Fatalf("object of %s carries no feature %s: %+v", inst.TypeID, name, inst.Features)
	return ToolValue{}
}

// An enumeration literal is sent as the object naming it, and answered as that object or
// as the bare name of a literal of the output's enumeration.
func TestToolCalcCarriesEnumerationLiterals(t *testing.T) {
	answers := map[string]ToolValue{
		"typed":   {Enum: &ToolEnumLiteral{LiteralID: "test::Mode::idle", EnumerationID: "test::Mode", Name: "idle"}},
		"id only": {Enum: &ToolEnumLiteral{LiteralID: "test::Mode::idle"}},
		"bare":    {Text: "idle"},
	}
	for name, answer := range answers {
		t.Run(name, func(t *testing.T) {
			ctx, scope := analysisFixture(t, toolValuesModel)
			runner := &recordingRunner{answer: map[string]ToolValue{"result": answer}}
			ctx.SetToolRunner(runner)
			result, err := ctx.InvokeCalc(calcNamed(t, scope, "Next"), []Value{evalText(t, ctx, scope, "Mode::busy")}, scope)
			if err != nil {
				t.Fatalf("InvokeCalc: %v", err)
			}
			if got := FormatValue(result); got != "Mode::idle" {
				t.Fatalf("result = %s, want Mode::idle", got)
			}
			sent := runner.calls[0].Inputs[0].Value.Enum
			if sent == nil || sent.LiteralID != "test::Mode::busy" || sent.EnumerationID != "test::Mode" || sent.Name != "busy" {
				t.Fatalf("sent %+v, want the literal test::Mode::busy", runner.calls[0].Inputs[0].Value)
			}
		})
	}
}

// An object is sent with the values of the features its model declares, the objects it
// holds nested, and one it holds twice by reference the second time.
func TestToolCalcSendsAnObjectWithItsFeatureValues(t *testing.T) {
	ctx, scope := analysisFixture(t, toolValuesModel)
	runner := &recordingRunner{answer: map[string]ToolValue{"result": {Text: "ok"}}}
	ctx.SetToolRunner(runner)
	if _, err := ctx.InvokeCalc(calcNamed(t, scope, "Inspect"), []Value{evalText(t, ctx, scope, "car")}, scope); err != nil {
		t.Fatalf("InvokeCalc: %v", err)
	}
	car := runner.calls[0].Inputs[0].Value.Instance
	if car == nil || car.TypeID != "test::car" || car.Reference || car.Truncated {
		t.Fatalf("sent %+v, want the object of test::car in full", runner.calls[0].Inputs[0].Value)
	}
	if mass := toolFeature(t, car, "mass"); mass.Unit != "kg" || !nearly(mass.Value, toolReal(1200)) {
		t.Errorf("mass = %+v, want 1200 kg", mass)
	}
	if mode := toolFeature(t, car, "mode"); mode.Enum == nil || mode.Enum.LiteralID != "test::Mode::busy" {
		t.Errorf("mode = %+v, want test::Mode::busy", mode)
	}
	if tags := toolFeature(t, car, "tags"); len(tags.Items) != 2 || tags.Items[1].Text != "b" {
		t.Errorf("tags = %+v, want a and b", tags)
	}
	hub := toolFeature(t, car, "hub").Instance
	if hub == nil || hub.Reference || toolFeature(t, hub, "serial").Text != "h1" {
		t.Fatalf("hub = %+v, want the hub in full", hub)
	}
	wheels := toolFeature(t, car, "wheels").Items
	if len(wheels) != 2 {
		t.Fatalf("wheels = %+v, want two", wheels)
	}
	for _, wheel := range wheels {
		held := toolFeature(t, wheel.Instance, "hub").Instance
		if held == nil || !held.Reference || held.ID != hub.ID || len(held.Features) != 0 {
			t.Errorf("a wheel's hub = %+v, want a reference to object %d", held, hub.ID)
		}
	}
	for _, f := range car.Features {
		if f.Name == "unset" {
			t.Errorf("unset = %+v, want a feature with no value left out", f.Value)
		}
		if ctx.libraryDeclared(ctx.instances[car.ID].FeatureValues[f.Name].Feature.Symbol) {
			t.Errorf("feature %s is the library's, not the model's", f.Name)
		}
	}
}

func TestRuntimeRobustnessToolValues(t *testing.T) {
	refused := map[string]struct {
		answer ToolValue
		detail string
	}{
		"unknown_literal":     {ToolValue{Enum: &ToolEnumLiteral{LiteralID: "test::Mode::off"}}, "test::Mode::off is not an enumeration literal of this model"},
		"not_a_literal":       {ToolValue{Enum: &ToolEnumLiteral{LiteralID: "test::Hub"}}, "test::Hub is not an enumeration literal of this model"},
		"no_literal_id":       {ToolValue{Enum: &ToolEnumLiteral{Name: "idle"}}, "names no literalId"},
		"wrong_enumeration":   {ToolValue{Enum: &ToolEnumLiteral{LiteralID: "test::Mode::idle", EnumerationID: "test::Other"}}, "is a literal of test::Mode, not of test::Other"},
		"literal_of_another":  {ToolValue{Enum: &ToolEnumLiteral{LiteralID: "test::Other::idle"}}, "type mismatch"},
		"measured_literal":    {ToolValue{Enum: &ToolEnumLiteral{LiteralID: "test::Mode::idle"}, Unit: "m"}, "is measured in m"},
		"unknown_bare_name":   {ToolValue{Text: "off"}, "type mismatch"},
		"qualified_bare_name": {ToolValue{Text: "Mode::idle"}, "type mismatch"},
	}
	for name, tc := range refused {
		t.Run(name, func(t *testing.T) {
			ctx, scope := analysisFixture(t, toolValuesModel)
			ctx.SetToolRunner(&recordingRunner{answer: map[string]ToolValue{"result": tc.answer}})
			_, err := ctx.InvokeCalc(calcNamed(t, scope, "Next"), []Value{evalText(t, ctx, scope, "Mode::busy")}, scope)
			var fault *ToolError
			if !errors.As(err, &fault) || fault.Kind != ToolMalformed || !strings.Contains(err.Error(), tc.detail) {
				t.Fatalf("InvokeCalc = %v, want a malformed output carrying %q", err, tc.detail)
			}
		})
	}
	t.Run("cyclic_object", func(t *testing.T) {
		ctx, scope := analysisFixture(t, toolValuesModel)
		runner := &recordingRunner{answer: map[string]ToolValue{"result": {Text: "ok"}}}
		ctx.SetToolRunner(runner)
		if _, err := ctx.InvokeCalc(calcNamed(t, scope, "Follow"), []Value{evalText(t, ctx, scope, "chain")}, scope); err != nil {
			t.Fatalf("InvokeCalc: %v", err)
		}
		link := runner.calls[0].Inputs[0].Value.Instance
		if next := toolFeature(t, link, "next").Instance; next == nil || !next.Reference || next.ID != link.ID {
			t.Fatalf("next = %+v, want a reference to object %d", next, link.ID)
		}
	})
	t.Run("past_the_depth_bound", func(t *testing.T) {
		ctx, scope := analysisFixture(t, toolValuesModel)
		link, ok := evalText(t, ctx, scope, "chain").Object()
		if !ok {
			t.Fatal("chain is no object")
		}
		v, err := (&toolSnapshot{ctx: ctx, sent: map[int64]bool{}, depth: ToolInstanceDepth}).instance(link)
		if err != nil || v.Instance == nil || !v.Instance.Truncated || v.Instance.TypeID == "" || len(v.Instance.Features) != 0 {
			t.Fatalf("instance = %+v, %v; want the object truncated", v.Instance, err)
		}
	})
}
