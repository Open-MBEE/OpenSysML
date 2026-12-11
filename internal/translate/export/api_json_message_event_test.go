package export

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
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

// messageLookupModels state events in bodies and by `from` and `to` over chains two to four messages deep and
// over two generals, and name them by bare and by qualified names.
var messageLookupModels = map[string]string{
	"general with two generals": `package L {
	item def Sig;
	flow def F;
	part def Sys {
		part a; part b; part c;
		message base of Sig from a to b;
		message sb :> base from b to a;
		message sb2 :> sb { in event occurrence e :>> targetEvent; }
		message sb5 :> sb2 from a to b;
		message tb :> base from c to a;
		message tb2 :> tb { in event occurrence e :>> targetEvent; }
		message tb5 :> tb2 from a to c;
		message ub :> base from c to b;
		message ub2 :> ub { in event occurrence e :>> sourceEvent; }
		message ub5 :> ub2 from b to c;
		message w1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
		message w3 :> tb5, sb5 { in event occurrence g :>> targetEvent; }
		message w4 :> w1, w3 { in event occurrence h :>> targetEvent; }
		message w5 :> w3, w1 { in event occurrence h :>> targetEvent; }
		message w6 :> w4, w5 { in event occurrence i :>> targetEvent; }
		message w10 :> w4 { in event occurrence i :>> targetEvent; }
		message v4 :> sb5, ub5 { in event occurrence g :>> sourceEvent; }
		message v6 :> v4 { in event occurrence h :>> targetEvent; }
		message n4 :> sb5, ub5;
		message v9 :> n4 { in event occurrence h :>> targetEvent; }
		message d1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
		message m2 :> d1 from b to c;
		message m4 :> tb5, m2 { in event occurrence h :>> targetEvent; }
		message e1 : F :> sb5 { in event occurrence h :>> targetEvent; }
		message e2 : F :> tb5, sb5 { in event occurrence h :>> sourceEvent; }
	}
}`,
	"qualified": `package Z {
	item def Sig;
	part def Sys {
		part a; part b; part c;
		message base of Sig from a to b;
		message mb3 :> base from b to c { in event occurrence w :>> targetEvent; }
		message mb5 :> mb3 { in event occurrence q :>> sourceEvent; }
		message mb6 :> mb3 { in event occurrence q :>> mb3::sourceEvent; }
	}
}`,
	"unnamed": `package V {
	item def Sig;
	part def Sys {
		part a; part b;
		message base of Sig from a to b;
		message sb :> base from b to a;
		message sb2 :> sb { in event occurrence e :>> targetEvent; }
		message sb3 :> sb2 { in event occurrence f :>> targetEvent; }
		message sb5 :> sb3 from a to b;
		message sb6 :> sb5 { in event occurrence g :>> targetEvent; }
		message sb8 :> sb5 { in event occurrence g :>> f; }
		message sb9 :> sb5 { in event occurrence g :>> sourceEvent; }
	}
}`,
	"two generals": messageTwoGeneralsModel,
	"unnamed event redefining another": `package I {
    item def Sig;
    part def Sys {
        part a; part b; part c;
        message base of Sig from a to b;
        message sb :> base from b to a;
        message sb2 :> sb { in event occurrence e :>> targetEvent; }
        message sb5 :> sb2 from a to b;
        message x :> sb5 from b to c;
        message y :> x { in event occurrence h :>> targetEvent; }
        message tb :> base from c to a;
        message tb2 :> tb { in event occurrence e :>> targetEvent; }
        message tb5 :> tb2 from a to c;
        message w1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
        message w3 :> tb5, sb5 { in event occurrence g :>> targetEvent; }
        message w4 :> w1, w3 { in event occurrence h :>> targetEvent; }
        message d1 :> sb5 { in event occurrence d :>> targetEvent; }
        message m2 :> d1 from b to c;
        message m3 :> m2, tb5 { in event occurrence h :>> targetEvent; }
        message m4 :> tb5, m2 { in event occurrence h :>> targetEvent; }
        message w5 :> w3, w1 { in event occurrence h :>> targetEvent; }
        message y2 :> y { in event occurrence h2 :>> targetEvent; }
        message x2 :> x from a to b;
        message y3 :> x2 { in event occurrence h :>> targetEvent; }
        message y4 :> x2, w4 { in event occurrence h :>> targetEvent; }
    }
}`,
	"redefined message and later named event": `package V {
	item def Sig;
	part def Sys {
		part a; part b; part c;
		message base of Sig from a to b;
		message sb :> base from b to a;
		message sb2 :> sb { in event occurrence e :>> targetEvent; }
		message sb3 :> sb2 { in event occurrence f :>> targetEvent; }
		message sb5 :> sb3 from a to b;
		message tb :> base from c to a;
		message tb5 :> tb from a to c;
		message q :> sb5 { in event occurrence targetEvent; }
		message k8 :> sb5, q { in event occurrence g :>> targetEvent; }
		message k9 :> q, sb5 { in event occurrence g :>> targetEvent; }
	}
	part def Sys2 :> Sys {
		message r1 :>> sb5 { in event occurrence g :>> targetEvent; }
		message r2 :>> sb5 :> tb5 { in event occurrence g :>> targetEvent; }
		message r3 :> tb5 :>> sb5 { in event occurrence g :>> targetEvent; }
	}
}`,
	"table": `package T {
    item def Sig;
    part def Sys {
        part a; part b; part c;
        message r1 of Sig from a to b;
        message r2 of Sig { in event occurrence x; in event occurrence x2; }
        message a2 :> r1 { in event occurrence e :>> targetEvent; }
        message a3 :> a2 from b to c;
        message a4 :> a3 { in event occurrence g :>> sourceEvent; }
        message a4t :> a3 { in event occurrence g :>> e; }
        message b2 :> r1 from b to c { in event occurrence w :>> targetEvent; }
        message b3 :> b2;
        message b4 :> b3 { in event occurrence q :>> sourceEvent; }
        message b4q :> b3 { in event occurrence q :>> b2::sourceEvent; }
        message b4w :> b3 { in event occurrence q :>> w; }
        message c2 :> r2 from a to b;
        message c3 :> c2 { in event occurrence q :>> targetEvent; }
        message c4 :> c3 { in event occurrence p :>> x2; }
        message c4s :> c3 { in event occurrence p :>> sourceEvent; }
        message c4f :> c3 from b to c;
        message d2 :> r2 { in event occurrence y :>> sourceEvent; }
        message d3 :> d2 from a to b;
        message d4 :> d3 { in event occurrence p :>> x2; }
        message d4y :> d3 { in event occurrence p :>> y; }
        message e2 :> r2 { in event occurrence z; }
        message e3 :> e2 { in event occurrence v :>> x2; }
        message e4 :> e3 from a to b;
        message f1 :> a2, b2 { in event occurrence p :>> targetEvent; }
        message f2 :> b2, a2 { in event occurrence p :>> e; }
        message f3 :> a2, b2 from a to c;
        message f4 :> c2, d2 { in event occurrence p :>> x2; }
        message f5 :> d2, c2 { in event occurrence p :>> y; }
        message f6 :> a3, b3 { in event occurrence p :>> b2::sourceEvent; }
    }
}`,
}

// The graph of a message without its source text writes each redefinition so that the notation read back
// redefines the same parameter, whichever general states it and however it is stated.
func TestRedefinitionsOfMessageParametersReadBackWithoutSourceText(t *testing.T) {
	redefined := func(graph *rdf.Graph) map[string]string {
		out := map[string]string{}
		for _, subject := range graph.Subjects() {
			if target, ok := graph.Object(subject, rdf.SysML+"redefinedFeature"); ok {
				out[rdf.LocalName(subject.Value)] = rdf.LocalName(target.Value)
			}
		}
		return out
	}
	for name, model := range messageLookupModels {
		t.Run(name, func(t *testing.T) {
			graph := graphOfNotation(t, model)
			want := redefined(graph)
			if len(want) == 0 {
				t.Fatal("the graph states no redefinition")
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
			for id, target := range want {
				if got[id] != target {
					t.Errorf("read back, %s redefines %q, want %q", id, got[id], target)
				}
			}
			if t.Failed() {
				t.Logf("notation:\n%s", notation)
			}
		})
	}
}

// messageTwoGeneralsModel names the library event under two generals whose chains each state an unnamed event.
const messageTwoGeneralsModel = `package V {
	item def Sig;
	part def Sys {
		part a; part b; part c;
		message base of Sig from a to b;
		message sb :> base from b to a;
		message sb2 :> sb { in event occurrence e :>> targetEvent; }
		message sb3 :> sb2 { in event occurrence f :>> targetEvent; }
		message sb5 :> sb3 from a to b;
		message tb :> base from c to a;
		message tb2 :> tb { in event occurrence e :>> targetEvent; }
		message tb3 :> tb2 { in event occurrence f :>> targetEvent; }
		message tb5 :> tb3 from a to c;
		message k4 :> tb5, base { in event occurrence g :>> targetEvent; }
		message k6 :> tb5, sb { in event occurrence g :>> targetEvent; }
		message n5 :> sb5;
		message k7 :> n5, tb5 { in event occurrence g :>> targetEvent; }
		message k1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
	}
}`

// A graph without source text whose redefinition names the unnamed event of a general the library name does
// not read back to is refused: written as the library name, it would read back as another general's event.
func TestRedefinitionOfAnUnnamedMessageEventTheLibraryNameDoesNotReachIsRefused(t *testing.T) {
	for parameter, retarget := range map[string][2]string{
		"V__Sys__k1__g": {"V__Sys__sb5_pend1", "V__Sys__tb5_pend1"},
		"V__Sys__k4__g": {"V__Sys__tb5_pend1", "V__Sys__sb5_pend1"},
		"V__Sys__k7__g": {"V__Sys__sb5_pend1", "V__Sys__tb5_pend1"},
	} {
		t.Run(parameter, func(t *testing.T) {
			graph := graphOfNotation(t, messageTwoGeneralsModel)
			moved := 0
			graph.RewriteTriples(func(tr *rdf.Triple) bool {
				if tr.Predicate.Value == rdf.OpenSysML+xSourceText || tr.Predicate.Value == rdf.OpenSysML+xSourceTail {
					return false
				}
				subject := rdf.LocalName(tr.Subject.Value)
				if (subject == parameter || subject == parameter+"_rd0") && strings.Contains(tr.Object.Value, retarget[0]) {
					// The typed triple and its json: annotation alike.
					tr.Object.Value = strings.ReplaceAll(tr.Object.Value, retarget[0], retarget[1])
					moved++
				}
				return true
			})
			if moved == 0 {
				t.Fatalf("the graph states no redefinition of %s by %s", retarget[0], parameter)
			}
			notation, err := ToSysML(graph)
			var unsupported *UnsupportedError
			if !errors.As(err, &unsupported) {
				t.Fatalf("the conversion is not refused (%v):\n%s", err, notation)
			}
			if !strings.Contains(err.Error(), retarget[1]) {
				t.Errorf("the refusal does not name the event: %v", err)
			}
		})
	}
}

// The generals of a message are read in the order of its head, which its owned relationships state, whatever
// order the graph states the collapsed sysml:subsets in.
func TestRedefinitionOfAnUnnamedMessageEventReadsTheGeneralsInTheOrderOfTheHead(t *testing.T) {
	graph := graphOfNotation(t, messageTwoGeneralsModel)
	want, ok := graph.Object(rdf.IRI("urn:sysmlv2:element:V__Sys__k4__g_rd0"), rdf.SysML+"redefinedFeature")
	if !ok {
		t.Fatal("the graph states no redefinition for k4::g")
	}
	subsets := rdf.SysML + relationshipProperty[ast.RelSubsets]
	generals := graph.Objects(rdf.IRI("urn:sysmlv2:element:V__Sys__k4"), subsets)
	if len(generals) != 2 {
		t.Fatalf("k4 subsets %v, want two generals", generals)
	}
	graph.RewriteTriples(func(tr *rdf.Triple) bool {
		if tr.Predicate.Value == rdf.OpenSysML+xSourceText || tr.Predicate.Value == rdf.OpenSysML+xSourceTail {
			return false
		}
		if rdf.LocalName(tr.Subject.Value) == "V__Sys__k4" && tr.Predicate.Value == subsets {
			tr.Object = generals[len(generals)-1]
			generals = generals[:len(generals)-1]
		}
		return true
	})
	if stated := graph.Objects(rdf.IRI("urn:sysmlv2:element:V__Sys__k4"), subsets); len(stated) != 2 || rdf.LocalName(stated[0].Value) != "V__Sys__base" {
		t.Fatalf("the graph states k4's generals as %v, want base first", stated)
	}
	notation, err := ToSysML(graph)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := graphOfNotation(t, string(notation)).Object(rdf.IRI("urn:sysmlv2:element:V__Sys__k4__g_rd0"), rdf.SysML+"redefinedFeature")
	if got != want {
		t.Errorf("read back, k4::g redefines %v, want %v:\n%s", got, want, notation)
	}
}

// A general a relationship of the message states only as its sysml:subsettedFeature is read in its place in
// the head, as the head is written: the library name still reads back to its event.
func TestRedefinitionOfAnUnnamedMessageEventReadsAGeneralStatedOnlyAsSubsettedFeature(t *testing.T) {
	graph := graphOfNotation(t, messageTwoGeneralsModel)
	want, ok := graph.Object(rdf.IRI("urn:sysmlv2:element:V__Sys__k4__g_rd0"), rdf.SysML+"redefinedFeature")
	if !ok {
		t.Fatal("the graph states no redefinition for k4::g")
	}
	dropped := 0
	graph.RewriteTriples(func(tr *rdf.Triple) bool {
		if tr.Predicate.Value == rdf.OpenSysML+xSourceText || tr.Predicate.Value == rdf.OpenSysML+xSourceTail {
			return false
		}
		if rdf.LocalName(tr.Subject.Value) == "V__Sys__k4_ss0" {
			switch rdf.LocalName(tr.Predicate.Value) {
			case pGeneral, pTarget:
				dropped++
				return false
			}
		}
		return true
	})
	if dropped == 0 {
		t.Fatal("the first subsetting of k4 states no general")
	}
	notation, err := ToSysML(graph)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := graphOfNotation(t, string(notation)).Object(rdf.IRI("urn:sysmlv2:element:V__Sys__k4__g_rd0"), rdf.SysML+"redefinedFeature")
	if got != want {
		t.Errorf("read back, k4::g redefines %v, want %v:\n%s", got, want, notation)
	}
}

// Generals shared along many paths are each read once: forty levels of two messages that both subset the
// two of the level below hold a million million paths, and the graph is still written.
func TestRedefinitionOfAnUnnamedMessageEventReadsSharedGeneralsOnce(t *testing.T) {
	var model strings.Builder
	model.WriteString("package D {\n\titem def Sig;\n\tpart def Sys {\n\t\tpart a; part b; part c;\n")
	model.WriteString("\t\tmessage base of Sig from a to b;\n\t\tmessage sb :> base from b to a;\n\t\tmessage tb :> base from c to a;\n")
	model.WriteString("\t\tmessage sb2 :> sb { in event occurrence e :>> targetEvent; }\n\t\tmessage tb2 :> tb { in event occurrence e :>> targetEvent; }\n")
	model.WriteString("\t\tmessage l0a :> sb2 from a to b;\n\t\tmessage l0b :> tb2 from a to c;\n")
	const levels = 40
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&model, "\t\tmessage l%da :> l%da;\n\t\tmessage l%db :> l%db;\n", i, i-1, i, i-1)
	}
	fmt.Fprintf(&model, "\t\tmessage top :> l%da, l%db { in event occurrence g :>> targetEvent; }\n\t}\n}\n", levels, levels)
	graph := graphOfNotation(t, model.String())
	want, ok := graph.Object(rdf.IRI("urn:sysmlv2:element:D__Sys__top__g_rd0"), rdf.SysML+"redefinedFeature")
	if !ok {
		t.Fatal("the graph states no redefinition for top::g")
	}
	// The crossing generals are stated on the graph, each a copy of the subsetting its message has: read
	// from notation, the diamond is slow to derive.
	other := map[string]string{"a": "b", "b": "a"}
	var crossing []rdf.Triple
	graph.RewriteTriples(func(tr *rdf.Triple) bool {
		if tr.Predicate.Value == rdf.OpenSysML+xSourceText || tr.Predicate.Value == rdf.OpenSysML+xSourceTail {
			return false
		}
		for i := 1; i <= levels; i++ {
			for side, crossed := range other {
				message, general := fmt.Sprintf("D__Sys__l%d%s", i, side), fmt.Sprintf("D__Sys__l%d%s", i-1, side)
				first, second := message+"_ss0", message+"_ss1"
				switch rdf.LocalName(tr.Subject.Value) {
				case first:
					copied := *tr
					copied.Subject.Value = strings.ReplaceAll(copied.Subject.Value, first, second)
					copied.Object.Value = strings.ReplaceAll(copied.Object.Value, first, second)
					for _, end := range []string{`"`, ">", ""} {
						if strings.HasSuffix(copied.Object.Value, general+end) || strings.Contains(copied.Object.Value, general+`"`) {
							copied.Object.Value = strings.ReplaceAll(copied.Object.Value, general, fmt.Sprintf("D__Sys__l%d%s", i-1, crossed))
							break
						}
					}
					crossing = append(crossing, copied)
				case message:
					if strings.HasSuffix(tr.Object.Value, first) {
						copied := *tr
						copied.Object.Value = strings.ReplaceAll(copied.Object.Value, first, second)
						crossing = append(crossing, copied)
					} else if strings.Contains(tr.Object.Value, first+`"}`) {
						tr.Object.Value = strings.ReplaceAll(tr.Object.Value, first+`"}`, first+`"},{"@id":"`+second+`"}`)
					} else if tr.Predicate.Value == rdf.SysML+relationshipProperty[ast.RelSubsets] {
						copied := *tr
						copied.Object.Value = strings.ReplaceAll(copied.Object.Value, general, fmt.Sprintf("D__Sys__l%d%s", i-1, crossed))
						crossing = append(crossing, copied)
					}
				}
			}
		}
		return true
	})
	if len(crossing) < 4*levels {
		t.Fatalf("the graph states %d triples of the first generals, too few to cross them", len(crossing))
	}
	for _, tr := range crossing {
		graph.Add(tr.Subject, tr.Predicate, tr.Object)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ToSysML(graph)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("writing %v: %v", want, err)
		}
	case <-time.After(time.Minute):
		t.Fatal("the graph is not written within a minute")
	}
}

const messageDeclaredEventModel = `package X {
	item def Sig;
	part def Sys {
		part a; part b; part c;
		message base of Sig from a to b;
		message sb :> base from b to a;
		message sb2 :> sb { in event occurrence e :>> targetEvent; }
		message sb5 :> sb2 from a to b;
		message q1 :> sb5 { event occurrence targetEvent; }
		message p1 :> q1 { in event occurrence h :>> targetEvent; }
		message p9 :> sb5, q1 { in event occurrence h :>> targetEvent; }
		message q3 :> sb5 { private event occurrence targetEvent; }
		message p10 :> q3 { in event occurrence h :>> targetEvent; }
	}
}`

// A member a general declares under the library name is what that name reads back to, so a graph without
// source text naming the unnamed event behind it is refused, and one naming the member is written.
func TestRedefinitionOfAnUnnamedMessageEventBehindADeclaredMemberOfTheNameIsRefused(t *testing.T) {
	graph := graphOfNotation(t, messageDeclaredEventModel)
	redefinition := rdf.IRI("urn:sysmlv2:element:X__Sys__p1__h_rd0")
	want, ok := graph.Object(redefinition, rdf.SysML+"redefinedFeature")
	if !ok || rdf.LocalName(want.Value) != "X__Sys__q1__targetEvent" {
		t.Fatalf("p1::h redefines %v, want the member q1 declares", want)
	}
	bare := func(retarget string) *rdf.Graph {
		graph := graphOfNotation(t, messageDeclaredEventModel)
		graph.RewriteTriples(func(tr *rdf.Triple) bool {
			if tr.Predicate.Value == rdf.OpenSysML+xSourceText || tr.Predicate.Value == rdf.OpenSysML+xSourceTail {
				return false
			}
			subject := rdf.LocalName(tr.Subject.Value)
			if retarget != "" && (subject == "X__Sys__p1__h" || subject == "X__Sys__p1__h_rd0") {
				tr.Object.Value = strings.ReplaceAll(tr.Object.Value, "X__Sys__q1__targetEvent", retarget)
			}
			return true
		})
		return graph
	}
	notation, err := ToSysML(bare(""))
	if err != nil {
		t.Fatal(err)
	}
	read := graphOfNotation(t, string(notation))
	for _, id := range []string{"X__Sys__p1__h_rd0", "X__Sys__p9__h_rd0", "X__Sys__p10__h_rd0"} {
		before, _ := graph.Object(rdf.IRI("urn:sysmlv2:element:"+id), rdf.SysML+"redefinedFeature")
		after, _ := read.Object(rdf.IRI("urn:sysmlv2:element:"+id), rdf.SysML+"redefinedFeature")
		if before != after {
			t.Errorf("read back, %s redefines %v, want %v:\n%s", id, after, before, notation)
		}
	}
	notation, err = ToSysML(bare("X__Sys__sb5_pend1"))
	var unsupported *UnsupportedError
	if !errors.As(err, &unsupported) {
		t.Fatalf("the conversion is not refused (%v):\n%s", err, notation)
	}
}

// A member a general declares under the name and a later message redefines under another is hidden there:
// below it the name reaches the unnamed event again, and the redefinition of that event is written.
func TestRedefinitionOfAnUnnamedMessageEventReadsPastADeclaredMemberAGeneralRedefines(t *testing.T) {
	const model = `package R {
	item def Sig;
	part def Sys {
	part a; part b; part c;
	message base of Sig from a to b;
	message sb :> base from b to a;
	message sb2 :> sb { in event occurrence e :>> targetEvent; }
	message sb5 :> sb2 from a to b;
	message q1 :> sb5 { event occurrence targetEvent; }
	message q2 :> q1 { event occurrence te2 :>> q1::targetEvent; }
	message p11 :> q2 { in event occurrence h :>> targetEvent; }
	message q4 :> q1 { event occurrence te4 :>> targetEvent; }
	message p12 :> q4 { in event occurrence h :>> targetEvent; }
	message p13 :> q4, q1 { in event occurrence h :>> targetEvent; }
	message p14 :> q1, q4 { in event occurrence h :>> targetEvent; }
	}
}`
	graph := graphOfNotation(t, model)
	bare := graphOfNotation(t, model)
	bare.RewriteTriples(func(tr *rdf.Triple) bool {
		return tr.Predicate.Value != rdf.OpenSysML+xSourceText && tr.Predicate.Value != rdf.OpenSysML+xSourceTail
	})
	notation, err := ToSysML(bare)
	if err != nil {
		t.Fatal(err)
	}
	read := graphOfNotation(t, string(notation))
	for id, want := range map[string]string{
		"R__Sys__p11__h_rd0": "R__Sys__sb5_pend1",
		"R__Sys__p12__h_rd0": "R__Sys__sb5_pend1",
		"R__Sys__p13__h_rd0": "R__Sys__sb5_pend1",
		"R__Sys__p14__h_rd0": "R__Sys__q1__targetEvent",
	} {
		before, _ := graph.Object(rdf.IRI("urn:sysmlv2:element:"+id), rdf.SysML+"redefinedFeature")
		after, _ := read.Object(rdf.IRI("urn:sysmlv2:element:"+id), rdf.SysML+"redefinedFeature")
		if rdf.LocalName(before.Value) != want || before != after {
			t.Errorf("%s redefines %v and, read back, %v, want %s both times:\n%s", id, before, after, want, notation)
		}
	}
}

// An unnamed event whose owner the graph states only on its owning membership is still read as its
// message's `to` event, and the redefinition of it is written.
func TestRedefinitionOfAnUnnamedMessageEventReadsAnOwnerStatedOnlyOnTheMembership(t *testing.T) {
	graph := graphOfNotation(t, messageTwoGeneralsModel)
	redefinition := rdf.IRI("urn:sysmlv2:element:V__Sys__k4__g_rd0")
	want, ok := graph.Object(redefinition, rdf.SysML+"redefinedFeature")
	if !ok {
		t.Fatal("the graph states no redefinition for k4::g")
	}
	dropped := 0
	graph.RewriteTriples(func(tr *rdf.Triple) bool {
		if tr.Predicate.Value == rdf.OpenSysML+xSourceText || tr.Predicate.Value == rdf.OpenSysML+xSourceTail {
			return false
		}
		if tr.Subject == want && tr.Predicate.Value == rdf.SysML+pOwner {
			dropped++
			return false
		}
		return true
	})
	if dropped == 0 {
		t.Fatalf("the graph states no owner on %v", want)
	}
	notation, err := ToSysML(graph)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := graphOfNotation(t, string(notation)).Object(redefinition, rdf.SysML+"redefinedFeature")
	if got != want {
		t.Errorf("read back, k4::g redefines %v, want %v:\n%s", got, want, notation)
	}
}

const messageTypedByFlowDefinitionModel = `package P {
	item def Sig;
	flow def FE :> Flows::Message { in event occurrence s :>> sourceEvent; }
	flow def FN :> Flows::Message;
	flow def FQ :> Flows::Message { in event occurrence s :>> sourceEvent; in event occurrence targetEvent :>> Flows::Message::targetEvent; }
	part def Sys {
	part a; part b; part c;
	message base of Sig from a to b;
	message sb :> base from b to a;
	message sb2 :> sb { in event occurrence e :>> targetEvent; }
	message sb5 :> sb2 from a to b;
	message ub :> base from c to b;
	message ub2 :> ub { in event occurrence e :>> sourceEvent; }
	message ub5 :> ub2 from b to c;
	message n4 :> sb5, ub5;
	message g1 : FN;
	message n6 :> g1, sb5;
	message e1 : FE :> n4 { in event occurrence i :>> targetEvent; }
	message e2 : FE :> sb5 { in event occurrence i :>> targetEvent; }
	message e3 : FN :> n4 { in event occurrence i :>> targetEvent; }
	message e4 : FE :> sb5, ub5 { in event occurrence i :>> targetEvent; }
	message e7 : FN :> ub5, sb5 { in event occurrence i :>> targetEvent; }
	message f1 : FQ :> sb5 { in event occurrence i :>> targetEvent; }
	message f3 :> g1, sb5 { in event occurrence i :>> targetEvent; }
	message h1 :> n6 { in event occurrence i :>> targetEvent; }
	message h9 : FN { in event occurrence i :>> targetEvent; }
}
}`

// A message also typed by a flow definition that does not restate the library event reads `targetEvent` as
// its general's unnamed event, and the notation written without source text reads back to that event.
func TestRedefinitionOfAnUnnamedMessageEventReadsPastTheLibraryEventOfAFlowDefinition(t *testing.T) {
	graph := graphOfNotation(t, messageTypedByFlowDefinitionModel)
	targets := func(graph *rdf.Graph, id string) []string {
		var out []string
		for _, target := range graph.Objects(rdf.IRI("urn:sysmlv2:element:"+id), rdf.SysML+"redefines") {
			out = append(out, rdf.LocalName(target.Value))
		}
		slices.Sort(out)
		return out
	}
	for _, id := range []string{"P__Sys__e1__i", "P__Sys__e2__i", "P__Sys__e3__i", "P__Sys__e4__i", "P__Sys__f3__i", "P__Sys__h1__i"} {
		if got := targets(graph, id); !slices.Contains(got, "P__Sys__sb5_pend1") {
			t.Errorf("%s redefines %v, want the unnamed `to` event of sb5 among them", id, got)
		}
	}
	bare := graphOfNotation(t, messageTypedByFlowDefinitionModel)
	bare.RewriteTriples(func(tr *rdf.Triple) bool {
		return tr.Predicate.Value != rdf.OpenSysML+xSourceText && tr.Predicate.Value != rdf.OpenSysML+xSourceTail
	})
	notation, err := ToSysML(bare)
	if err != nil {
		t.Fatal(err)
	}
	read := graphOfNotation(t, string(notation))
	for _, id := range []string{"P__Sys__e1__i", "P__Sys__e2__i", "P__Sys__e3__i", "P__Sys__e4__i", "P__Sys__e7__i", "P__Sys__f1__i", "P__Sys__f3__i", "P__Sys__h1__i", "P__Sys__h9__i"} {
		if before, after := targets(graph, id), targets(read, id); !slices.Equal(before, after) {
			t.Errorf("read back, %s redefines %v, want %v:\n%s", id, after, before, notation)
		}
	}
}

// A flow definition restating nothing passes on the library event, which a later definition's member of the
// name does not displace and a later general's unnamed event does: the writer reads the head as the reader does.
func TestRedefinitionOfAnUnnamedMessageEventReadsTheLibraryEventAFlowDefinitionPassesOn(t *testing.T) {
	const model = `package N {
	item def Sig;
	flow def FN :> Flows::Message;
	flow def FT :> Flows::Message { event occurrence targetEvent; }
	part def Sys {
		part a; part b;
		message base of Sig from a to b;
		message sb :> base from b to a;
		message sb2 :> sb { in event occurrence e :>> targetEvent; }
		message sb5 :> sb2 from a to b;
		message n1 : FN, FT from a to b { in event occurrence i :>> targetEvent; }
		message n13 : FN, FT :> sb5 { in event occurrence i :>> targetEvent; }
		message n14 : FT, FN :> sb5 { in event occurrence i :>> targetEvent; }
	}
}`
	targets := func(graph *rdf.Graph, id string) []string {
		var out []string
		for _, target := range graph.Objects(rdf.IRI("urn:sysmlv2:element:"+id), rdf.SysML+"redefines") {
			out = append(out, rdf.LocalName(target.Value))
		}
		slices.Sort(out)
		return out
	}
	graph := graphOfNotation(t, model)
	if got := targets(graph, "N__Sys__n13__i"); !slices.Contains(got, "N__Sys__sb5_pend1") {
		t.Fatalf("n13::i redefines %v, want the unnamed `to` event of sb5 among them", got)
	}
	bare := graphOfNotation(t, model)
	bare.RewriteTriples(func(tr *rdf.Triple) bool {
		return tr.Predicate.Value != rdf.OpenSysML+xSourceText && tr.Predicate.Value != rdf.OpenSysML+xSourceTail
	})
	notation, err := ToSysML(bare)
	if err != nil {
		t.Fatal(err)
	}
	read := graphOfNotation(t, string(notation))
	for _, id := range []string{"N__Sys__n1__i", "N__Sys__n13__i", "N__Sys__n14__i"} {
		if before, after := targets(graph, id), targets(read, id); !slices.Equal(before, after) {
			t.Errorf("read back, %s redefines %v, want %v:\n%s", id, after, before, notation)
		}
	}
}
