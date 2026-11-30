package analysis

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// An enumeration literal crosses as the object naming it, and an object as its id, its
// type and its feature values; a repeat and a truncated object carry no features.
func TestToolProtocolSpellsLiteralsAndObjects(t *testing.T) {
	idle := &runtime.ToolEnumLiteral{LiteralID: "M::Mode::idle", EnumerationID: "M::Mode", Name: "idle"}
	cases := map[string]struct {
		value runtime.ToolValue
		want  string
	}{
		"literal": {runtime.ToolValue{Enum: idle}, `{"literalId":"M::Mode::idle","enumerationId":"M::Mode","name":"idle"}`},
		"object": {runtime.ToolValue{Instance: &runtime.ToolInstance{ID: 3, TypeID: "M::Car", Omitted: []string{"f"}, Features: []runtime.ToolFeature{
			{Name: "mass", Value: runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValInt, Int: 2}, Unit: "kg"}},
			{Name: "mode", Value: runtime.ToolValue{Enum: idle}},
			{Name: "hub", Value: runtime.ToolValue{Instance: &runtime.ToolInstance{ID: 3, Reference: true}}},
		}}}, `{"instanceId":"3","typeId":"M::Car","features":{"hub":{"value":{"instanceId":"3"}},"mass":{"value":2,"unit":"kg"},"mode":{"value":{"literalId":"M::Mode::idle","enumerationId":"M::Mode","name":"idle"}}},"omitted":["f"]}`},
		"featureless": {runtime.ToolValue{Instance: &runtime.ToolInstance{ID: 4, TypeID: "M::Hub"}}, `{"instanceId":"4","typeId":"M::Hub","features":{}}`},
		"truncated":   {runtime.ToolValue{Instance: &runtime.ToolInstance{ID: 9, TypeID: "M::Hub", Truncated: true}}, `{"instanceId":"9","typeId":"M::Hub","truncated":true}`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := encodeValue(tc.value)
			if err != nil || string(got) != tc.want {
				t.Fatalf("encodeValue = %s, %v; want %s", got, err, tc.want)
			}
		})
	}
}

// A tool answers a literal as the object it was sent, alone or as the elements of a list.
func TestToolReplyReadsLiterals(t *testing.T) {
	outputs, err := ToolReplyOf("MC", []byte(`{"outputs":{"m":{"value":{"literalId":"M::Mode::idle","enumerationId":"M::Mode","name":"idle"}},"ms":{"value":[{"literalId":"M::Mode::idle"},{"literalId":"M::Mode::busy"}]}}}`))
	if err != nil {
		t.Fatalf("ToolReplyOf: %v", err)
	}
	if m := outputs["m"].Enum; m == nil || m.LiteralID != "M::Mode::idle" || m.EnumerationID != "M::Mode" || m.Name != "idle" {
		t.Errorf("m = %+v, want the literal M::Mode::idle", outputs["m"])
	}
	ms := outputs["ms"].Items
	if len(ms) != 2 || ms[0].Enum == nil || ms[1].Enum == nil || ms[1].Enum.LiteralID != "M::Mode::busy" {
		t.Errorf("ms = %+v, want two literals", outputs["ms"])
	}
	if got := RenderReply(outputs); got == "" {
		t.Error("RenderReply spells nothing for a literal")
	}
}

// An argument spells a literal by its name and refuses an object, which only JSON carries.
func TestInvocationArgumentSpellsALiteralByName(t *testing.T) {
	got, err := valueText("MC", "mode", runtime.ToolValue{Enum: &runtime.ToolEnumLiteral{LiteralID: "M::Mode::idle", Name: "idle"}})
	if err != nil || got != "idle" {
		t.Fatalf("valueText = %q, %v; want idle", got, err)
	}
	_, err = valueText("MC", "car", runtime.ToolValue{Instance: &runtime.ToolInstance{ID: 1}})
	var fault *runtime.ToolError
	if !errors.As(err, &fault) || fault.Kind != runtime.ToolUnsentInput {
		t.Fatalf("valueText = %v, want a ToolUnsentInput", err)
	}
}

// A feature whose value JSON cannot spell is omitted, and the rest of the object is sent.
func TestToolProtocolOmitsAFeatureJSONCannotSpell(t *testing.T) {
	third, _ := semantics.FracValue(1, 3)
	got, err := encodeValue(runtime.ToolValue{Instance: &runtime.ToolInstance{ID: 1, TypeID: "M::P", Omitted: []string{"z"}, Features: []runtime.ToolFeature{
		{Name: "ratio", Value: runtime.ToolValue{Value: third}},
		{Name: "n", Value: runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValInt, Int: 2}}},
	}}})
	want := `{"instanceId":"1","typeId":"M::P","features":{"n":{"value":2}},"omitted":["ratio","z"]}`
	if err != nil || string(got) != want {
		t.Fatalf("encodeValue = %s, %v; want %s", got, err, want)
	}
}

// A mapped JSON reply reads a literal object, or a list of them, where a string is declared.
func TestMappedJSONReplyReadsLiterals(t *testing.T) {
	text := &ReplyOutput{Type: TypeString}
	one, err := jsonOutputValue(text, map[string]any{"literalId": "M::Mode::idle"})
	if err != nil || one.Enum == nil || one.Enum.LiteralID != "M::Mode::idle" {
		t.Fatalf("jsonOutputValue = %+v, %v; want the literal", one, err)
	}
	many, err := jsonOutputValue(text, []any{map[string]any{"literalId": "M::Mode::idle"}, map[string]any{"literalId": "M::Mode::busy"}})
	if err != nil || len(many.Items) != 2 || many.Items[1].Enum == nil {
		t.Fatalf("jsonOutputValue = %+v, %v; want two literals", many, err)
	}
	for name, tc := range map[string]struct {
		out  *ReplyOutput
		v    any
		want string
	}{
		"not a literal":   {text, map[string]any{"x": "1"}, `an object with member "x" is not an enumeration literal`},
		"where a number":  {&ReplyOutput{Type: TypeNumber}, map[string]any{"literalId": "M::Mode::idle"}, "an object is not a number, boolean or string"},
		"mixed with text": {text, []any{map[string]any{"literalId": "M::Mode::idle"}, "idle"}, "element 1 is a string after element 0 is a literal"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := jsonOutputValue(tc.out, tc.v); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("jsonOutputValue = %v, want %q", err, tc.want)
			}
		})
	}
}
