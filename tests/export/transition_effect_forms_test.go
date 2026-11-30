package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// effectFormsModel writes each effect SysML.xtext EffectBehaviorUsage states
// with no keyword of its own: EmptyActionUsage, PerformActionUsageDeclaration's
// reference and an accept.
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
