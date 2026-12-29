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

// A message's isAbstract is its keyword's own: notation written without source text
// adds no `abstract` the keyword implies, and a second trip states what the first did.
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

// earlierMessageGraph writes the model as Turtle and removes each isAbstract a `message`
// keyword alone states, as a graph written before a message stated it; want counts them.
func earlierMessageGraph(t *testing.T, model string, want int) []byte {
	t.Helper()
	turtle, err := convert.Convert("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	const flag = "    sysml:isAbstract \"true\"^^xsd:boolean ;\n"
	if got := strings.Count(string(turtle), flag); got != want {
		t.Fatalf("the graph states isAbstract %d times, want %d:\n%s", got, want, turtle)
	}
	return []byte(strings.ReplaceAll(string(turtle), flag, ""))
}

// TestMessageReadsFromAGraphWrittenBeforeItsFlag reads graphs that keep a message's text and
// state no isAbstract for it, as one written before the flag: each stays a message as written.
func TestMessageReadsFromAGraphWrittenBeforeItsFlag(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, model string
		messages    int
	}{
		{"beside a flow", "package P {\n    item def M;\n    message bare of M;\n    flow carried of M;\n}\n", 1},
		{"tag naming abstract or variation", "package P {\n    metadata def 'a abstract b';\n    metadata def 'a variation b';\n    item def M;\n" +
			"    #'a abstract b' message m1 of M;\n    #'a variation b' message m2 of M;\n}\n", 2},
		{"unnamed", "package P {\n    message;\n    message{}\n}\n", 2},
		{"unnamed with a body", "package P {\n    item def M;\n    message{\n        doc /* a body */\n    }\n    message:M;\n}\n", 2},
		{"keyword against its punctuation", "package P {\n    item def M;\n    message<m1> of M;\n    message/*c*/of M;\n}\n", 2},
		{"name naming flow or message", "package P {\n    item def M;\n    message 'a flow b' of M;\n    message 'a message b' of M;\n" +
			"    metadata def 'a flow b tag';\n    #'a flow b tag' message tagged of M;\n}\n", 3},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			back, err := convert.Convert("m.ttl", earlierMessageGraph(t, c.model, c.messages), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatal(err)
			}
			if string(back) != c.model {
				t.Errorf("the earlier graph reads back as:\n%s\nwant:\n%s", back, c.model)
			}
		})
	}
}

// TestFlowLosingItsFlagIsNotReadAsAMessage removes isAbstract from an `abstract flow` whose
// tag names `message`: the text is stale, and the flow is written back concrete.
func TestFlowLosingItsFlagIsNotReadAsAMessage(t *testing.T) {
	t.Parallel()
	const model = "package P {\n    item def M;\n    metadata def 'a message b';\n    abstract #'a message b' flow f of M;\n}\n"
	back, err := convert.Convert("m.ttl", earlierMessageGraph(t, model, 1), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(model, "abstract ", "", 1); string(back) != want {
		t.Errorf("the flow reads back as:\n%s\nwant:\n%s", back, want)
	}
}
