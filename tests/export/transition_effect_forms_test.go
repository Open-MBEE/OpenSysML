package export_test

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// effectFormsModel writes each effect SysML.xtext EffectBehaviorUsage states with
// no keyword of its own: empty, a referenced action and an accept.
const effectFormsModel = `package M {
    attribute def Sig;
    action def Notify;
    state def S {
        action notify : Notify;
        entry; then a;
        state a;
        state b;
        state c;
        transition first a do then b;
        transition first b do notify then c;
        transition first c do accept Sig then a;
    }
}
`

// The graph alone writes each effect back as it was written: an empty effect
// keeps its `do`, and a performed action gains no `perform` the grammar lacks.
func TestTransitionEffectFormsRoundTrip(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(effectFormsModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	notation := string(structuralRoundTrip(t, "m", turtle))
	for _, want := range []string{
		"transition first a do then b;",
		"transition first b do notify then c;",
		"transition first c do accept",
	} {
		if !strings.Contains(notation, want) {
			t.Errorf("the notation from the graph alone lacks %q:\n%s", want, notation)
		}
	}
}

// A bare `do` performs an empty action (SysML.xtext EmptyActionUsage): the interchange
// form states it as an ActionUsage under a TransitionFeatureMembership of kind effect.
func TestEmptyTransitionEffectIsAnElementOfInterchange(t *testing.T) {
	t.Parallel()
	document, err := convert.ConvertWith("m.sysml", []byte(effectFormsModel), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true})
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	byID := map[string]map[string]any{}
	for _, element := range elements {
		byID[element["@id"].(string)] = element
	}
	effects := map[string]int{}
	for _, element := range elements {
		if element["@type"] != "TransitionFeatureMembership" || element["kind"] != "effect" {
			continue
		}
		for _, owned := range element["ownedRelatedElement"].([]any) {
			effects[byID[owned.(map[string]any)["@id"].(string)]["@type"].(string)]++
		}
	}
	want := map[string]int{"ActionUsage": 1, "PerformActionUsage": 1, "AcceptActionUsage": 1}
	if !maps.Equal(effects, want) {
		t.Errorf("the transitions' effects are %v, want %v", effects, want)
	}
}
