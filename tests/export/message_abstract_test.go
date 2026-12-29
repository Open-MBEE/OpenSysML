package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// messageAbstractModel holds a message in each of its forms beside a flow, so
// the flag the keyword alone states and the one a flow lacks sit in one graph.
const messageAbstractModel = `package P {
    item def M;
    part a {
        event occurrence s;
    }
    part b {
        event occurrence r;
    }
    message bare of M;
    message between of M from a.s to b.r;
    abstract message stated of M from a.s to b.r;
    flow carried of M from a.s to b.r;
}
`

var messageAbstractWant = map[string]bool{
	"P::bare":    true,
	"P::between": true,
	"P::stated":  true,
	"P::carried": false,
}

// wantMessageAbstractness requires the graph to state isAbstract for exactly
// the abstract usages: Turtle leaves a false flag out.
func wantMessageAbstractness(t *testing.T, g *rdf.Graph) {
	t.Helper()
	for name, want := range messageAbstractWant {
		got, _ := g.Lexical(rdf.ElementIRI(name), rdf.SysML+"isAbstract")
		if (got == "true") != want {
			t.Errorf("%s isAbstract = %q, want %t", name, got, want)
		}
	}
}

// A message is abstract whether or not its declaration says so (SysML v2 7.16.2;
// 8.2.2.16 Message, `{ isAbstract = true }`), and a flow only when it says so.
func TestMessageIsAbstractInRDF(t *testing.T) {
	t.Parallel()
	g := turtleOf(t, "message-abstract", messageAbstractModel)
	wantMessageAbstractness(t, g)
}

func TestMessageIsAbstractInAPIJSON(t *testing.T) {
	t.Parallel()
	data, err := convert.Convert("message-abstract.sysml", []byte(messageAbstractModel), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []struct {
		Type          string `json:"@type"`
		QualifiedName string `json:"qualifiedName"`
		IsAbstract    *bool  `json:"isAbstract"`
	}
	if err := json.Unmarshal(data, &elements); err != nil {
		t.Fatalf("parse api-json: %v", err)
	}
	seen := 0
	for _, element := range elements {
		want, ok := messageAbstractWant[element.QualifiedName]
		if !ok {
			continue
		}
		seen++
		if element.Type != "FlowUsage" {
			t.Errorf("%s is a %s, want FlowUsage", element.QualifiedName, element.Type)
		}
		if element.IsAbstract == nil {
			t.Errorf("%s states no isAbstract, want %t", element.QualifiedName, want)
		} else if *element.IsAbstract != want {
			t.Errorf("%s.isAbstract = %t, want %t", element.QualifiedName, *element.IsAbstract, want)
		}
	}
	if seen != len(messageAbstractWant) {
		t.Errorf("%d of the %d flow usages are in the export", seen, len(messageAbstractWant))
	}
}

// The graph's isAbstract is the keyword's own on a message, so the notation
// written from it without source text adds no `abstract` the keyword implies,
// and a second trip states what the first did.
func TestMessageAbstractnessRoundTripsWithoutSourceText(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("message-abstract.sysml", []byte(messageAbstractModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	notation, err := convert.Convert("message-abstract.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("to notation: %v", err)
	}
	text := string(notation)
	for _, want := range []string{
		"    message between of M from a.s to b.r;\n",
		"    message stated of M from a.s to b.r;\n",
		"    flow carried of M from a.s to b.r;\n",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the notation lacks %q:\n%s", want, text)
		}
	}
	g := turtleOf(t, "message-abstract-again", text)
	wantMessageAbstractness(t, g)
}

// TestMessageReadsFromAGraphWrittenBeforeItsFlag reads a graph that keeps a message's
// text and states no isAbstract for it, as one written before the flag: it stays a message.
func TestMessageReadsFromAGraphWrittenBeforeItsFlag(t *testing.T) {
	t.Parallel()
	const model = "package P {\n    item def M;\n    message bare of M;\n    flow carried of M;\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	const flag = "    sysml:isAbstract \"true\"^^xsd:boolean ;\n"
	if strings.Count(string(turtle), flag) != 1 {
		t.Fatalf("the graph does not state isAbstract once, for the message:\n%s", turtle)
	}
	earlier := strings.Replace(string(turtle), flag, "", 1)
	back, err := convert.Convert("m.ttl", []byte(earlier), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != model {
		t.Errorf("the earlier graph reads back as:\n%s\nwant:\n%s", back, model)
	}
}
