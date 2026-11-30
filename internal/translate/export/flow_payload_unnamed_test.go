package export

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// unnamedPayloadSource writes each payload that states no name: a type alone, and a typing
// declared after `:` with its multiplicity before or after it.
const unnamedPayloadSource = `package M {
    item def Fuel;
    part def P {
        action a { out o : Fuel; }
        action b { in i : Fuel; }
        flow bare of Fuel from a.o to b.i;
        flow bareMany of Fuel[1] from a.o to b.i;
        flow declared of : Fuel from a.o to b.i;
        flow declaredLeading of [1] : Fuel from a.o to b.i;
        flow declaredTrailing of : Fuel [1] from a.o to b.i;
    }
}
`

// Without source text a declared payload is written back as declared and a type alone as a type
// alone, so the graph the notation exports again is the one it was written from.
func TestUnnamedFlowPayloadKeepsItsSpellingFromTheGraphAlone(t *testing.T) {
	graph := withoutSourceLayout(normativeGraph(t, unnamedPayloadSource))
	notation, err := ToSysML(graph)
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	for _, want := range []string{
		"flow bare of Fuel from a.o to b.i;",
		"flow bareMany of Fuel[1] from a.o to b.i;",
		"flow declared of : Fuel from a.o to b.i;",
		"flow declaredLeading of [1] : Fuel from a.o to b.i;",
		"flow declaredTrailing of : Fuel[1] from a.o to b.i;",
	} {
		if !strings.Contains(string(notation), want) {
			t.Errorf("notation lacks %q:\n%s", want, notation)
		}
	}
	again, err := ToSysML(withoutSourceLayout(normativeGraph(t, string(notation))))
	if err != nil {
		t.Fatalf("ToSysML of the written notation: %v", err)
	}
	if string(again) != string(notation) {
		t.Errorf("second hop differs:\n%s\nfirst:\n%s", again, notation)
	}
}

// A graph that names its payload and does not flag it declared, as another producer writes the
// derived name of `of T`, is written by its type alone.
func TestUnnamedFlowPayloadIsDeclaredByItsFlagNotItsName(t *testing.T) {
	unflagged := rdf.NewGraph()
	for _, triple := range withoutSourceLayout(normativeGraph(t, unnamedPayloadSource)).Triples() {
		if triple.Predicate.Value != rdf.OpenSysML+xDeclaredPayload {
			unflagged.AddTriple(triple)
		}
	}
	notation, err := ToSysML(unflagged)
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	for _, want := range []string{"flow declared of Fuel from a.o to b.i;", "flow declaredLeading of Fuel[1] from a.o to b.i;"} {
		if !strings.Contains(string(notation), want) {
			t.Errorf("notation lacks %q:\n%s", want, notation)
		}
	}
}
