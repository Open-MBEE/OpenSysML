package convert

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A transition's guard subsets TransitionPerformance::guard, a `bool` feature: the guard is typed by
// BooleanEvaluation beside the function it invokes, which stays its function (KerML 8.3.3.3.4
// deriveFeatureType, 8.3.4.7.3 deriveExpressionFunction).
func TestTransitionGuardKeepsItsFunctionWithImpliedIncluded(t *testing.T) {
	const model = `package G {
    private import ScalarValues::*;
    calc def Ready { return : Boolean; }
    state def M {
        attribute ok : Boolean;
        state a; state b;
        transition t1 first a if ok then b;
        transition t2 first b if true then a;
        transition t3 first a if Ready() then b;
        transition t4 first b if not ok then a;
    }
}
`
	graph := impliedGraph(t, model, Options{IncludeImplied: true})
	data, err := export.WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	type ref struct {
		ID string `json:"@id"`
	}
	var elements []struct {
		ID            string          `json:"@id"`
		QualifiedName string          `json:"qualifiedName"`
		Type          json.RawMessage `json:"type"`
		Function      *ref            `json:"function"`
		Owner         *ref            `json:"owner"`
		Metaclass     string          `json:"@type"`
	}
	if err := json.Unmarshal(data, &elements); err != nil {
		t.Fatal(err)
	}
	qualified := map[string]string{}
	for _, element := range elements {
		qualified[element.ID] = element.QualifiedName
	}
	name := func(id string) string {
		if library, ok := export.LibraryElementName(id); ok {
			return library
		}
		return qualified[id]
	}
	const boolean = "Performances::BooleanEvaluation"
	want := map[string]struct {
		types    []string
		function string
	}{
		"G::M::t1": {[]string{boolean}, boolean},
		"G::M::t2": {[]string{"Performances::LiteralBooleanEvaluation"}, "Performances::LiteralBooleanEvaluation"},
		"G::M::t3": {[]string{"G::Ready", boolean}, "G::Ready"},
		"G::M::t4": {[]string{"DataFunctions::not", boolean}, "DataFunctions::not"},
	}
	seen := 0
	for _, element := range elements {
		if element.Owner == nil || !slices.Contains([]string{"FeatureReferenceExpression", "LiteralBoolean", "InvocationExpression", "OperatorExpression"}, element.Metaclass) {
			continue
		}
		expected, guard := want[name(element.Owner.ID)]
		if !guard {
			continue
		}
		seen++
		// A FeatureTyping's type is one reference; a feature's is a list.
		var typed []ref
		if err := json.Unmarshal(element.Type, &typed); err != nil {
			t.Fatal(err)
		}
		var types []string
		for _, typ := range typed {
			types = append(types, name(typ.ID))
		}
		function := ""
		if element.Function != nil {
			function = name(element.Function.ID)
		}
		if !slices.Equal(types, expected.types) || function != expected.function {
			t.Errorf("the guard of %s has types %v and function %q, want %v and %q",
				name(element.Owner.ID), types, function, expected.types, expected.function)
		}
	}
	if seen != len(want) {
		t.Errorf("found %d guards, want %d", seen, len(want))
	}
}
