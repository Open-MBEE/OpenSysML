package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// messageKeywordModel holds each message that relates no events in its head beside the flows the
// same FlowUsage could be written as; messageKeywordBack is its canonical notation.
const messageKeywordModel = `package P {
    item def M;
    part a {
        event occurrence s;
    }
    part b {
        event occurrence r;
    }
    part def A {
        message bare of M;
        message m1 of M; then message m2 of M;
        message ended of M { end x; end y; }
        message;
        abstract message stated of M;
        variation message varied of M;
        private message hidden : M;
        abstract flow af of M;
        flow pf of M;
        message between of M from a.s to b.r;
        flow carried of M from a.s to b.r;
    }
}
`

const messageKeywordBack = `package P {
    item def M;
    part a {
        event occurrence s;
    }
    part b {
        event occurrence r;
    }
    part def A {
        message bare of M;
        message m1 of M;
        then message m2 of M;
        message ended of M {
            end x;
            end y;
        }
        message;
        message stated of M;
        variation message varied of M;
        private message hidden : M;
        abstract flow af of M;
        flow pf of M;
        message between of M from a.s to b.r;
        flow carried of M from a.s to b.r;
    }
}
`

// A message and an abstract flow that relate nothing are one FlowUsage (SysML v2 8.2.2.16 Message,
// `{ isAbstract = true }`), so the graph records which keyword wrote it and Turtle reads it back.
func TestMessageKeywordRoundTripsThroughTurtleWithoutSourceText(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(messageKeywordModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("m.ttl", withoutSourceText(t, turtle), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("to notation: %v", err)
	}
	if string(back) != messageKeywordBack {
		t.Fatalf("the graph reads back as:\n%s\nwant:\n%s", back, messageKeywordBack)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle again: %v", err)
	}
	second, err := convert.Convert("m.ttl", withoutSourceText(t, again), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("to notation again: %v", err)
	}
	if string(second) != messageKeywordBack {
		t.Errorf("the second trip reads back as:\n%s\nwant:\n%s", second, messageKeywordBack)
	}
}

func TestMessageKeywordRoundTripsThroughAPIJSONWithoutSourceText(t *testing.T) {
	t.Parallel()
	data, err := convert.Convert("m.sysml", []byte(messageKeywordModel), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]json.RawMessage
	if err := json.Unmarshal(data, &elements); err != nil {
		t.Fatalf("parse api-json: %v", err)
	}
	for _, element := range elements {
		for _, property := range []string{"sysx:sourceText", "sysx:sourceTail"} {
			delete(element, property)
		}
	}
	stripped, err := json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	back, err := convert.Convert("m.json", stripped, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("to notation: %v", err)
	}
	if string(back) != messageKeywordBack {
		t.Errorf("the element form reads back as:\n%s\nwant:\n%s", back, messageKeywordBack)
	}
}

// A graph that records no keyword for an abstract FlowUsage relating nothing reads back as the
// `abstract flow` that states the same element, and one written before the keyword keeps its text.
func TestMessageKeywordAbsentFromTheGraph(t *testing.T) {
	t.Parallel()
	const model = "package P {\n    item def M;\n    message bare of M;\n    message;\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	const keyword = "sysx:declaredKeyword \"message\""
	if got := strings.Count(string(turtle), keyword); got != 2 {
		t.Fatalf("the graph records the keyword %d times, want 2:\n%s", got, turtle)
	}
	earlier := withoutTriples(t, turtle, "sysx:declaredKeyword")
	back, err := convert.Convert("m.ttl", earlier, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != model {
		t.Errorf("the earlier graph reads back as:\n%s\nwant:\n%s", back, model)
	}
	back, err = convert.Convert("m.ttl", withoutSourceText(t, earlier), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	if want := "package P {\n    item def M;\n    abstract flow bare of M;\n    abstract flow;\n}\n"; string(back) != want {
		t.Errorf("the graph without the keyword reads back as:\n%s\nwant:\n%s", back, want)
	}
}

// A `message` keyword on a flow owning FlowEnds is refused: `message` would write its ends as events.
func TestMessageKeywordOnAFlowWithFlowEndsIsRefused(t *testing.T) {
	t.Parallel()
	const model = "package P {\n    item def M;\n    part a {\n        event occurrence s;\n    }\n    part b {\n        event occurrence r;\n    }\n" +
		"    abstract flow carried of M from a.s to b.r;\n}\n"
	turtle, err := convert.Convert("m.sysml", []byte(model), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	edited := editTurtle(t, withoutSourceText(t, turtle), "    sysml:declaredName \"carried\" ;\n",
		"    sysml:declaredName \"carried\" ;\n    sysx:declaredKeyword \"message\" ;\n")
	back, err := convert.Convert("m.ttl", edited, convert.FormatTurtle, convert.FormatSysML)
	if err == nil || !strings.Contains(err.Error(), "sysml:FlowEnd") {
		t.Fatalf("the contradicted keyword converts to:\n%s\nerror: %v\nwant a refusal naming the sysml:FlowEnd", back, err)
	}
}
