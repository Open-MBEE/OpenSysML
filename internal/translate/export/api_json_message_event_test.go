package export

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// A message's event is a referential usage owned by the message, an occurrence, so it varies in time
// (SysML v2 §8.3.6.4 deriveUsageMayTimeVary); it is a parameter, so its direction is in.
func TestAPIJSONMessageEventVariesInTime(t *testing.T) {
	file := source.New("m.sysml", []byte(`package P {
	item def Sig;
	part def Vehicle {
		part tank;
		part engine;
		message msg of Sig from tank to engine;
	}
}`))
	graph, err := ToRDF(file, parser.New(file).ParseFile())
	if err != nil {
		t.Fatal(err)
	}
	document, err := WriteAPIJSON(graph)
	if err != nil {
		t.Fatal(err)
	}
	elements := booleansElements(t, document)
	for _, id := range []string{"P__Vehicle__msg_pend0", "P__Vehicle__msg_pend1"} {
		element, ok := elements[id]
		if !ok {
			t.Fatalf("no element %s", id)
		}
		for key, want := range map[string]any{"isVariable": true, "mayTimeVary": true, "direction": "in", "isEnd": false} {
			if got := element[key]; got != want {
				t.Errorf("%s.%s = %v, want %v", id, key, got, want)
			}
		}
	}
}

// The implied redefinition of a message's event is required by checkFeatureParameterRedefinition, so the
// conversion that includes implied relationships states it rather than refusing the document.
func TestImpliedIncludedMessageEventRedefinitionNamesItsConstraint(t *testing.T) {
	file := source.New("m.sysml", []byte(`package P {
    item def Sig;
    part def Vehicle {
        part tank;
        part engine;
        message msg of Sig from tank to engine;
    }
}`))
	_, records, err := ToRDFIncludingImplied(file, parser.New(file).ParseFile(), IDQualifiedName)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, record := range records {
		event := strings.HasSuffix(record.Element, "msg_pend0_impliedredefinition0") || strings.HasSuffix(record.Element, "msg_pend1_impliedredefinition0")
		if record.Metaclass != "Redefinition" || !event {
			continue
		}
		found++
		if record.Constraint.Name != "checkFeatureParameterRedefinition" {
			t.Errorf("%s: constraint %q, want checkFeatureParameterRedefinition", record.Element, record.Constraint.Name)
		}
	}
	if found != 2 {
		t.Errorf("%d implied event redefinitions recorded, want 2", found)
	}
}

// A redefinition written of a general message's event links to the event that message states, as the
// semantic model reads it, and the graph without its source text writes the clause back to the same event.
func TestRedefinitionOfAGeneralMessagesEventLinksTheStatedEvent(t *testing.T) {
	graph := graphOfNotation(t, `package K {
	item def Sig;
	part def Sys {
		part a; part b;
		message base of Sig from a to b;
		message rQ :> base { in event occurrence se :>> base::sourceEvent; }
		message rU :> base { in event occurrence se :>> sourceEvent; }
		message rL :> base { in event occurrence se :>> Flows::Message::sourceEvent; }
	}
}`)
	redefined := func(graph *rdf.Graph, id string) string {
		t.Helper()
		for _, subject := range graph.Subjects() {
			if rdf.LocalName(subject.Value) == id {
				if target, ok := graph.Object(subject, rdf.SysML+"redefinedFeature"); ok {
					return rdf.LocalName(target.Value)
				}
			}
		}
		t.Fatalf("no redefinition %s", id)
		return ""
	}
	for _, id := range []string{"K__Sys__rQ__se_rd0", "K__Sys__rU__se_rd0"} {
		if got, want := redefined(graph, id), "K__Sys__base_pend0"; got != want {
			t.Errorf("%s redefines %s, want %s", id, got, want)
		}
	}
	if got := redefined(graph, "K__Sys__rL__se_rd0"); got == "K__Sys__base_pend0" {
		t.Errorf("the redefinition naming the library parameter links %s", got)
	}
	bare := rdf.NewGraphOf(append([]rdf.Triple(nil), graph.Triples()...), graph.Prefixes)
	bare.RewriteTriples(func(tr *rdf.Triple) bool {
		return tr.Predicate.Value != rdf.OpenSysML+xSourceText && tr.Predicate.Value != rdf.OpenSysML+xSourceTail
	})
	notation, err := ToSysML(bare)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(notation), "redefines base::sourceEvent"); got != 2 {
		t.Fatalf("the notation states `redefines base::sourceEvent` %d times, want 2:\n%s", got, notation)
	}
	again := graphOfNotation(t, string(notation))
	for _, id := range []string{"K__Sys__rQ__se_rd0", "K__Sys__rU__se_rd0"} {
		if got, want := redefined(again, id), "K__Sys__base_pend0"; got != want {
			t.Errorf("read back, %s redefines %s, want %s", id, got, want)
		}
	}
}

// A redefinition naming the event of an outer message is written past a nearer message of the same name, so
// the notation read back still reaches the outer message's event.
func TestRedefinitionOfAShadowedMessagesEventIsWrittenPastTheNearerMessage(t *testing.T) {
	const redefinition, want = "K__Sys__Inner__r__se_rd0", "K__Sys__base_pend0"
	redefined := func(graph *rdf.Graph) string {
		t.Helper()
		for _, subject := range graph.Subjects() {
			if rdf.LocalName(subject.Value) == redefinition {
				if target, ok := graph.Object(subject, rdf.SysML+"redefinedFeature"); ok {
					return rdf.LocalName(target.Value)
				}
			}
		}
		t.Fatalf("no redefinition %s", redefinition)
		return ""
	}
	graph := graphOfNotation(t, `package K {
	item def Sig;
	part def Sys {
		part a; part b;
		message base of Sig from a to b;
		part def Inner {
			part c; part d;
			message base of Sig from c to d;
			message r :> Sys::base { in event occurrence se :>> Sys::base::sourceEvent; }
		}
	}
}`)
	if got := redefined(graph); got != want {
		t.Fatalf("%s redefines %s, want %s", redefinition, got, want)
	}
	bare := rdf.NewGraphOf(append([]rdf.Triple(nil), graph.Triples()...), graph.Prefixes)
	bare.RewriteTriples(func(tr *rdf.Triple) bool {
		return tr.Predicate.Value != rdf.OpenSysML+xSourceText && tr.Predicate.Value != rdf.OpenSysML+xSourceTail
	})
	notation, err := ToSysML(bare)
	if err != nil {
		t.Fatal(err)
	}
	if got := redefined(graphOfNotation(t, string(notation))); got != want {
		t.Errorf("read back, %s redefines %s, want %s:\n%s", redefinition, got, want, notation)
	}
}

// A redefinition naming the library's parameter, in full or through an alias, is written so that it reads back
// to that parameter and not to the event the general message states, which the bare name now reaches.
func TestRedefinitionOfTheLibraryParameterUnderAGeneralMessageReadsBackAsWritten(t *testing.T) {
	redefinitions := []string{"R__Sys__rL__se_rd0", "R__Sys__rA__se_rd0", "R__Sys__rT__se_rd0"}
	redefined := func(graph *rdf.Graph) map[string]string {
		t.Helper()
		out := map[string]string{}
		for _, subject := range graph.Subjects() {
			if target, ok := graph.Object(subject, rdf.SysML+"redefinedFeature"); ok {
				out[rdf.LocalName(subject.Value)] = rdf.LocalName(target.Value)
			}
		}
		return out
	}
	graph := graphOfNotation(t, `package R {
	item def Sig;
	alias srcAlias for Flows::Message::sourceEvent;
	part def Sys {
		part a; part b; part c;
		message base of Sig from a to b;
		message rL :> base { in event occurrence se :>> Flows::Message::sourceEvent; }
		message rA :> base { in event occurrence se :>> srcAlias; }
		message rT :> base { in event occurrence x; in event occurrence se :>> Flows::Message::sourceEvent; }
	}
}`)
	want := redefined(graph)
	library := want[redefinitions[0]]
	for _, id := range redefinitions {
		if want[id] == "" || want[id] != library || strings.HasPrefix(want[id], "R__") {
			t.Fatalf("%s redefines %q, want the library parameter %q", id, want[id], library)
		}
	}
	bare := rdf.NewGraphOf(append([]rdf.Triple(nil), graph.Triples()...), graph.Prefixes)
	bare.RewriteTriples(func(tr *rdf.Triple) bool {
		return tr.Predicate.Value != rdf.OpenSysML+xSourceText && tr.Predicate.Value != rdf.OpenSysML+xSourceTail
	})
	notation, err := ToSysML(bare)
	if err != nil {
		t.Fatal(err)
	}
	got := redefined(graphOfNotation(t, string(notation)))
	for _, id := range redefinitions {
		if got[id] != library {
			t.Errorf("read back, %s redefines %s, want the library parameter %s:\n%s", id, got[id], library, notation)
		}
	}
}
