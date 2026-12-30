package export_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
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

// flowWithEndsModel is an abstract flow between two events: the FlowUsage a `message` keyword contradicts.
const flowWithEndsModel = "package P {\n    item def M;\n    part a {\n        event occurrence s;\n    }\n    part b {\n        event occurrence r;\n    }\n" +
	"    abstract flow carried of M from a.s to b.r;\n}\n"

// withoutPropertiesOf drops the properties, and their json: order annotations, from one subject's block.
func withoutPropertiesOf(t *testing.T, turtle []byte, subject string, properties ...string) []byte {
	t.Helper()
	blocks := strings.Split(string(turtle), "\n\n")
	for i, block := range blocks {
		if !strings.HasPrefix(block, subject+"\n") {
			continue
		}
		for _, property := range properties {
			for _, stated := range []string{property, "json:" + strings.TrimPrefix(property, "sysml:")} {
				block = string(withoutProperty(t, []byte(block), stated))
			}
		}
		blocks[i] = block
		return []byte(strings.Join(blocks, "\n\n"))
	}
	t.Fatalf("%s is not a subject of the graph:\n%s", subject, turtle)
	return nil
}

// A `message` keyword on a flow owning FlowEnds is refused however the graph states their ownership:
// Type::ownedFeature is derived (KerML 8.3.3.1.10), so a conforming graph may state the ends another way.
func TestMessageKeywordOnAFlowWithFlowEndsIsRefused(t *testing.T) {
	t.Parallel()
	// Marks the case that also drops the owner the ends themselves state.
	const endOwner = "the ends' sysml:owner"
	turtle, err := convert.Convert("m.sysml", []byte(flowWithEndsModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	contradicted := editTurtle(t, withoutSourceText(t, turtle), "    sysml:declaredName \"carried\" ;\n",
		"    sysml:declaredName \"carried\" ;\n    sysx:declaredKeyword \"message\" ;\n")
	for name, omitted := range map[string][]string{
		"every ownership stated": nil,
		"no ownedFeature":        {"sysml:ownedFeature"},
		"end memberships only":   {"sysml:ownedFeature", "sysml:ownedMember", "sysml:connectorEnd", "sysml:ownedEndFeature"},
		"connectorEnd only": {
			"sysml:ownedFeature", "sysml:ownedMember", "sysml:ownedEndFeature",
			"sysml:ownedFeatureMembership", "sysml:ownedMembership", "sysml:ownedRelationship",
		},
		// Only the ends and their memberships name the flow: nothing would write them in its head.
		"membership side only": {
			"sysml:ownedFeature", "sysml:ownedMember", "sysml:connectorEnd", "sysml:ownedEndFeature",
			"sysml:ownedFeatureMembership", "sysml:ownedMembership", "sysml:ownedRelationship", "sysx:endForm",
		},
		// Only the ends' memberships name the flow: the ends state no owner of their own.
		"end memberships' side only": {
			"sysml:ownedFeature", "sysml:ownedMember", "sysml:connectorEnd", "sysml:ownedEndFeature",
			"sysml:ownedFeatureMembership", "sysml:ownedMembership", "sysml:ownedRelationship", "sysx:endForm", endOwner,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			graph := contradicted
			if slices.Contains(omitted, endOwner) {
				omitted = slices.DeleteFunc(slices.Clone(omitted), func(property string) bool { return property == endOwner })
				for _, end := range []string{"expr:P__carried_pend0", "expr:P__carried_pend1"} {
					graph = withoutPropertiesOf(t, graph, end, "sysml:owner")
				}
			}
			graph = withoutPropertiesOf(t, graph, "elmt:P__carried", omitted...)
			back, err := convert.Convert("m.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
			if err == nil || !strings.Contains(err.Error(), "sysml:FlowEnd") {
				t.Fatalf("the contradicted keyword converts to:\n%s\nerror: %v\nwant a refusal naming the sysml:FlowEnd", back, err)
			}
		})
	}
}

// A FlowEnd the flow alone names is refused under each property that states one, derived ones included.
func TestMessageKeywordOnAFlowNamingAFlowEndIsRefused(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte("package P {\n    item def M;\n    abstract flow carried of M;\n}\n"), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatal(err)
	}
	for _, property := range []string{"sysml:ownedFeature", "sysml:connectorEnd", "sysml:ownedEndFeature", "sysml:ownedMember", "sysml:flowEnd"} {
		t.Run(property, func(t *testing.T) {
			t.Parallel()
			graph := editTurtle(t, withoutSourceText(t, turtle), "    sysml:declaredName \"carried\" ;\n",
				"    sysml:declaredName \"carried\" ;\n    sysx:declaredKeyword \"message\" ;\n    "+property+" <urn:opensysml:expr:P__carried_pend0> ;\n")
			graph = append(graph, "\n<urn:opensysml:expr:P__carried_pend0> a sysml:FlowEnd .\n"...)
			back, err := convert.Convert("m.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
			if err == nil || !strings.Contains(err.Error(), "sysml:FlowEnd") {
				t.Fatalf("the contradicted keyword converts to:\n%s\nerror: %v\nwant a refusal naming the sysml:FlowEnd", back, err)
			}
		})
	}
}

// The element form refuses the same contradiction without `ownedFeature`, under either id form.
func TestMessageKeywordOnAFlowWithFlowEndsIsRefusedInAPIJSON(t *testing.T) {
	t.Parallel()
	for name, form := range map[string]export.IDForm{"qualified-name ids": export.IDQualifiedName, "uuid ids": export.IDUUID} {
		for stated, omitted := range map[string]string{"with ownedFeature": "", "without ownedFeature": "ownedFeature"} {
			t.Run(name+" "+stated, func(t *testing.T) {
				t.Parallel()
				data, err := convert.ConvertWith("m.sysml", []byte(flowWithEndsModel), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{ID: form})
				if err != nil {
					t.Fatal(err)
				}
				var elements []map[string]json.RawMessage
				if err := json.Unmarshal(data, &elements); err != nil {
					t.Fatalf("parse api-json: %v", err)
				}
				marked := false
				for _, element := range elements {
					delete(element, "sysx:sourceText")
					delete(element, "sysx:sourceTail")
					if string(element["declaredName"]) == `"carried"` {
						delete(element, omitted)
						element["sysx:declaredKeyword"] = json.RawMessage(`"message"`)
						marked = true
					}
				}
				if !marked {
					t.Fatalf("the element form holds no element named carried:\n%s", data)
				}
				edited, err := json.Marshal(elements)
				if err != nil {
					t.Fatal(err)
				}
				back, err := convert.Convert("m.json", edited, convert.FormatAPIJSON, convert.FormatSysML)
				if err == nil || !strings.Contains(err.Error(), "sysml:FlowEnd") {
					t.Fatalf("the contradicted keyword converts to:\n%s\nerror: %v\nwant a refusal naming the sysml:FlowEnd", back, err)
				}
			})
		}
	}
}
