package runtime

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const toolValuesModel = `package test {
	private import ScalarValues::*;
	private import ISQ::*;
	private import AnalysisTooling::*;

	enum def Mode { enum idle; enum busy; }
	enum def Other { enum idle; }
	enum def Code :> String { enum a = "b"; enum b = "x"; }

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
	part def Odd {
		attribute ratio = 1/3;
		ref mixed = (zhub, 1/3);
		ref mixedToo = (zhub, 1/3);
		part zhub : Hub;
	}
	part odd : Odd;
	calc def Weigh {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in ref o : Odd { @ToolVariable { name = "o"; } }
		return : String[1];
	}
	part def Fleet { part cars : Hub[5000]; }
	part fleet : Fleet;
	part car : Car;

	calc def Next {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in m : Mode { @ToolVariable { name = "m"; } }
		return : Mode[1];
	}
	calc def Coded {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in m : Mode { @ToolVariable { name = "m"; } }
		return : Code[1];
	}
	calc def Inspect {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in ref c : Car { @ToolVariable { name = "c"; } }
		return : String[1];
	}
	calc def Survey {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in ref f : Hub[*] { @ToolVariable { name = "f"; } }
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
	t.Parallel()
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
	t.Run("string_that_is_one_literals_value_and_anothers_name", func(t *testing.T) {
		ctx, scope := analysisFixture(t, toolValuesModel)
		ctx.SetToolRunner(&recordingRunner{answer: map[string]ToolValue{"result": {Text: "b"}}})
		result, err := ctx.InvokeCalc(calcNamed(t, scope, "Coded"), []Value{evalText(t, ctx, scope, "Mode::busy")}, scope)
		if err != nil {
			t.Fatalf("InvokeCalc: %v", err)
		}
		if result.Kind != ValString || result.Str() != "b" {
			t.Fatalf("result = %s, want the string \"b\" that is the literal a's value, not the literal named b", FormatValue(result))
		}
	})
	t.Run("more_objects_than_the_limit", func(t *testing.T) {
		ctx, scope := analysisFixture(t, toolValuesModel)
		link, _ := evalText(t, ctx, scope, "chain").Object()
		ctx.maxElements = 2
		_, err := (&toolSnapshot{ctx: ctx, sent: map[int64]bool{-1: true, -2: true}}).instance(link)
		if !errors.Is(err, ErrElementLimitExceeded) {
			t.Fatalf("instance = %v, want ErrElementLimitExceeded", err)
		}
	})
	t.Run("lazy_collection_over_the_element_budget", func(t *testing.T) {
		ctx, scope := analysisFixture(t, toolValuesModel)
		id, _ := evalText(t, ctx, scope, "fleet").Object()
		fleet, _ := ctx.getInstance(id)
		fv, err := fleet.GetFeatureValue(ctx, "cars")
		if err != nil {
			t.Fatalf("reading cars: %v", err)
		}
		cars := fv.HeldValue()
		if requiredTail(cars) == nil {
			t.Fatal("fleet.cars is not held lazily")
		}
		ctx.maxElements = 10
		_, err = ctx.InvokeCalc(calcNamed(t, scope, "Survey"), []Value{cars}, scope)
		if err == nil || !strings.Contains(err.Error(), "listing all 5000 values") || !strings.Contains(err.Error(), ErrElementLimitExceeded.Error()) {
			t.Fatalf("InvokeCalc = %v, want the element budget's refusal", err)
		}
	})
	t.Run("feature_json_cannot_spell", func(t *testing.T) {
		ctx, scope := analysisFixture(t, toolValuesModel)
		runner := &recordingRunner{answer: map[string]ToolValue{"result": {Text: "ok"}}}
		ctx.SetToolRunner(runner)
		if _, err := ctx.InvokeCalc(calcNamed(t, scope, "Weigh"), []Value{evalText(t, ctx, scope, "odd")}, scope); err != nil {
			t.Fatalf("InvokeCalc: %v", err)
		}
		sent := runner.calls[0].Inputs[0].Value.Instance
		if got := strings.Join(sent.Omitted, ","); got != "mixed,mixedToo,ratio" {
			t.Fatalf("omitted = %q, want mixed,mixedToo,ratio", got)
		}
		// mixed reaches the hub first and is omitted, so zhub sends it in full, not by reference.
		if len(sent.Features) != 1 || sent.Features[0].Name != "zhub" {
			t.Fatalf("features = %+v, want zhub alone", sent.Features)
		}
		if hub := sent.Features[0].Value.Instance; hub == nil || hub.Reference || len(hub.Features) != 1 {
			t.Errorf("zhub = %+v, want the hub in full", hub)
		}
		// An omitted feature reads none of its objects: the budget of two covers odd and its hub.
		ctx.maxElements = 2
		if _, err := ctx.InvokeCalc(calcNamed(t, scope, "Weigh"), []Value{evalText(t, ctx, scope, "odd")}, scope); err != nil {
			t.Fatalf("InvokeCalc within the budget: %v", err)
		}
	})
	t.Run("omitted_features_over_a_chain", func(t *testing.T) {
		// Every level holds the next under eight features JSON cannot spell and once as a
		// part: reading the objects of an omitted feature would walk 9^7 of them.
		var model strings.Builder
		model.WriteString("package test {\n\tprivate import AnalysisTooling::*;\n\tpart def N0 { attribute leaf = 1; }\n")
		for level := 1; level <= 7; level++ {
			fmt.Fprintf(&model, "\tpart def N%d {\n", level)
			for _, name := range "abcdefgh" {
				fmt.Fprintf(&model, "\t\tref %c = (z, 1/3);\n", name)
			}
			fmt.Fprintf(&model, "\t\tpart z : N%d;\n\t}\n", level-1)
		}
		model.WriteString(`	part top : N7;
	calc def Walk {
		metadata ToolExecution { toolName = "T"; uri = "u"; }
		in ref o : N7 { @ToolVariable { name = "o"; } }
		return : String[1];
	}
}`)
		ctx, scope := analysisFixture(t, model.String())
		runner := &recordingRunner{answer: map[string]ToolValue{"result": {Text: "ok"}}}
		ctx.SetToolRunner(runner)
		top := evalText(t, ctx, scope, "top")
		done := make(chan error, 1)
		go func() {
			_, err := ctx.InvokeCalc(calcNamed(t, scope, "Walk"), []Value{top}, scope)
			done <- err
		}()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("InvokeCalc: %v", err)
			}
		case <-time.After(20 * time.Second):
			t.Fatal("the call did not finish: the objects of omitted features are read again at every level")
		}
		objects := 0
		for at := runner.calls[0].Inputs[0].Value.Instance; at != nil; objects++ {
			if at.Reference || at.Truncated {
				t.Fatalf("object %d = %+v, want it in full", objects, at)
			}
			if len(at.Features) != 1 {
				break
			}
			at = at.Features[0].Value.Instance
		}
		if objects != 8 {
			t.Errorf("sent %d objects, want the chain's 8", objects)
		}
	})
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
