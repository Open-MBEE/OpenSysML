package export

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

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
	notation, err := ToSysML(withoutPayloadFlag(withoutSourceLayout(normativeGraph(t, unnamedPayloadSource))))
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	for _, want := range []string{"flow declared of Fuel from a.o to b.i;", "flow declaredLeading of Fuel[1] from a.o to b.i;"} {
		if !strings.Contains(string(notation), want) {
			t.Errorf("notation lacks %q:\n%s", want, notation)
		}
	}
}

// withoutPayloadFlag drops the flag of a declared payload, as a graph written before it lacks it.
func withoutPayloadFlag(graph *rdf.Graph) *rdf.Graph {
	out := rdf.NewGraph()
	for _, triple := range graph.Triples() {
		if triple.Predicate.Value != rdf.OpenSysML+xDeclaredPayload {
			out.AddTriple(triple)
		}
	}
	return out
}

// A graph that keeps its source text and lacks the flag is written from that text: the flag a
// re-encoding of the text adds is no disagreement with a graph that never stated it.
func TestUnflaggedFlowPayloadKeepsItsSourceText(t *testing.T) {
	const src = `package M {
    item def Fuel;
    part def P {
        action a { out o : Fuel; }
        action b { in i : Fuel; }
        flow redefining of :>> payload : Fuel from a.o to b.i;
        flow declared of : Fuel from a.o to b.i;
        flow empty of '' : Fuel from a.o to b.i;
    }
}
`
	notation, err := ToSysML(withoutPayloadFlag(normativeGraph(t, src)))
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	if string(notation) != src {
		t.Errorf("notation differs from the source text the graph keeps:\n%s", notation)
	}
}

// A flag stated for a payload whose name is declared, the empty name included, adds nothing to
// the name: the graph keeps its source text.
func TestFlagOnANamedFlowPayloadKeepsItsSourceText(t *testing.T) {
	const src = `package M {
    item def Fuel;
    part def P {
        action a { out o : Fuel; }
        action b { in i : Fuel; }
        flow empty of '' :>> payload : Fuel from a.o to b.i;
        flow named of p :>> payload : Fuel from a.o to b.i;
    }
}
`
	graph := normativeGraph(t, src)
	flagged := 0
	for _, triple := range graph.Triples() {
		if triple.Predicate.Value == rdf.SysML+pDeclaredName && graph.Type(triple.Subject) == rdf.SysML+mPayloadFeature {
			graph.Add(triple.Subject, rdf.OpenSysMLTerm(xDeclaredPayload), rdf.Bool(true))
			flagged++
		}
	}
	if flagged != 2 {
		t.Fatalf("flagged %d payloads, want the two the fixture names", flagged)
	}
	notation, err := ToSysML(graph)
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	if string(notation) != src {
		t.Errorf("notation differs from the source text the graph keeps:\n%s", notation)
	}
}

// A payload a graph gives a value and bounds and no specialization has no notation (`of p [1] = v`
// is no PayloadFeature), so it is refused and no document is written.
func TestFlowPayloadWithAValueAndBoundsAndNoSpecializationIsRefused(t *testing.T) {
	const src = `package M {
    item def Fuel;
    part def P {
        item base : Fuel;
        action a { out o : Fuel; }
        action b { in i : Fuel; }
        flow f of p : Fuel [1] = base from a.o to b.i;
    }
}
`
	graph := withoutSourceLayout(normativeGraph(t, src))
	out, typings := rdf.NewGraph(), 0
	for _, triple := range graph.Triples() {
		if graph.Type(triple.Subject) == rdf.SysML+mPayloadFeature &&
			triple.Predicate.Value == rdf.SysML+relationshipProperty[ast.RelTyping] {
			typings++
			continue
		}
		out.AddTriple(triple)
	}
	if typings != 1 {
		t.Fatalf("dropped %d payload typings, want the one the fixture states", typings)
	}
	notation, err := ToSysML(out)
	if err == nil || len(notation) != 0 {
		t.Fatalf("ToSysML wrote %q with error %v, want a refusal and no document", notation, err)
	}
}
