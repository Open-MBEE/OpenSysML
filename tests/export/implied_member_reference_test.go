package export_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

const impliedMemberChains = `package P {
	item def Fuel;
	part def Tank {
		out item fuelOut : Fuel;
	}
	part def Engine {
		in item fuelIn : Fuel;
	}
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		flow f of Fuel from tank.fuelOut to engine.fuelIn;
		message m of Fuel from tank to engine;
		ref p :> f.payload;
		ref q :> m.payload;
		ref s :> f.source;
		ref g :> f.target;
	}
	attribute def Go;
	state def Drive {
		state idle;
		transition t first idle accept Go then moving;
		state moving;
		ref link :> t.transitionLink;
		ref before :> t.transitionLinkSource;
	}
}
`

// A chain ending in a feature a flow's, message's or transition's notation implies (KerML 8.3.3.3.4)
// names that feature's element: the notation is rebuilt from the graph alone, to the same graph.
func TestChainThroughAnImpliedMemberReferencesItsElement(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(impliedMemberChains), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	for _, name := range []string{"payload", "source", "target", "transitionLink", "transitionLinkSource"} {
		for line := range strings.SplitSeq(string(turtle), "\n") {
			if strings.Contains(line, "sysml:chainingFeature") && strings.Contains(line, `"`+name+`"`) {
				t.Errorf("a chain names %s as a string: %s", name, strings.TrimSpace(line))
			}
		}
	}
	// Written from the graph alone, the notation still states each chain, and reads back to itself.
	structural := func(turtle []byte) []byte {
		t.Helper()
		back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
		if err != nil {
			t.Fatalf("back to notation: %v", err)
		}
		return back
	}
	back := structural(turtle)
	for _, chain := range []string{"f.payload", "m.payload", "f.source", "f.target", "t.transitionLink;", "t.transitionLinkSource;"} {
		if !strings.Contains(string(back), "subsets "+chain) {
			t.Errorf("the notation written from the graph states no chain %s:\n%s", chain, back)
		}
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle again: %v", err)
	}
	if second := structural(again); string(second) != string(back) {
		t.Errorf("a second round trip changed the notation\n--- first ---\n%s\n--- second ---\n%s", back, second)
	}
}

// The interchange form of such a chain references only elements the document holds.
func TestInterchangeChainThroughAnImpliedMemberReferencesAHeldElement(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]export.APIJSONOptions{
		"interchange": {Interchange: true},
		"element":     {},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, elements := interchangeElementsOf(t, impliedMemberChains, options)
			held := make(map[string]bool, len(elements))
			for _, element := range elements {
				var id string
				if err := json.Unmarshal(element["@id"], &id); err != nil {
					t.Fatal(err)
				}
				held[id] = true
			}
			chains := 0
			for _, element := range elements {
				raw, ok := element["chainingFeature"]
				if !ok {
					continue
				}
				for _, id := range apiJSONReferenceIDs(raw) {
					chains++
					if !held[id] {
						t.Errorf("chainingFeature references %q, which the document does not hold", id)
					}
				}
			}
			if chains == 0 {
				t.Fatal("no element states a chainingFeature")
			}
		})
	}
}

const impliedMemberSubsets = `package P {
	item def Fuel;
	part def Vehicle {
		part tank {
			out item fuelOut : Fuel;
		}
		part engine {
			in item fuelIn : Fuel;
		}
		flow f of Fuel from tank.fuelOut to engine.fuelIn {
			ref s :> source;
			ref g :> target;
			ref r :> payload;
		}
		message m of Fuel from tank to engine {
			ref q :> payload;
		}
		attribute source : ScalarValues::Integer = 1;
		flow i of Fuel from tank.fuelOut#(i::source) to engine.fuelIn;
		flow h of Fuel from tank.fuelOut to engine.fuelIn {
			action a {
				ref source;
				alias outer for h::source;
				ref viaOwner :> h::source;
				ref own :> source;
			}
		}
	}
}
`

// A feature subsetting one its owner's notation implies references that feature's element, and the
// notation written from the graph alone names it as the owner's body does.
func TestSubsettingAnImpliedMemberReadsBackFromTheGraph(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(impliedMemberSubsets), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	for _, subset := range []string{"s subsets source;", "g subsets target;", "r subsets payload;", "q subsets payload;"} {
		if !strings.Contains(string(back), subset) {
			t.Errorf("the notation written from the graph does not state %q:\n%s", subset, back)
		}
	}
	// Where a nearer namespace declares the name, the reference is written through the owner.
	for _, qualified := range []string{"alias outer for h::source;", "viaOwner subsets h::source;", "own subsets source;", "tank.fuelOut#(i::source)"} {
		if !strings.Contains(string(back), qualified) {
			t.Errorf("the notation written from the graph does not state %q:\n%s", qualified, back)
		}
	}
	interchange, err := convert.Convert("m.sysml", []byte(impliedMemberSubsets), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	fromJSON, err := convert.Convert("m.json", interchange, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("api-json back to notation: %v", err)
	}
	if strings.Contains(string(fromJSON), "@") {
		t.Errorf("the notation written from api-json names an implied feature by its position:\n%s", fromJSON)
	}
}

const impliedMemberOwnReads = `package P {
	attribute def Go;
	state def Drive {
		state idle;
		state moving;
		transition first idle accept Go if transitionLinkSource != null then moving;
		transition back first moving accept Go if transitionLinkSource != null do action {
			ref link :> transitionLink;
		} then idle;
	}
}
`

// A transition's own guard and effect read the features it implies by their names alone,
// whether or not the transition is named.
func TestATransitionReadsItsImpliedMembersBackByName(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(impliedMemberOwnReads), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to turtle: %v", err)
	}
	back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	if got := strings.Count(string(back), "if transitionLinkSource != null"); got != 2 {
		t.Errorf("%d of 2 guards read transitionLinkSource by its name alone:\n%s", got, back)
	}
	if !strings.Contains(string(back), "link subsets transitionLink;") {
		t.Errorf("the effect does not read transitionLink by its name alone:\n%s", back)
	}
	if _, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle); err != nil {
		t.Errorf("the notation written from the graph does not convert again: %v", err)
	}
}

const impliedMemberFlowReads = `package P {
	item def Fuel {
		attribute mass : ScalarValues::Integer = 1;
	}
	calc def Measure {
		in x;
		return : ScalarValues::Integer = 1;
	}
	part def Vehicle {
		part tank {
			out item fuelOut : Fuel [2];
		}
		part engine {
			in item fuelIn : Fuel [2];
		}
		attribute source : ScalarValues::Integer = 1;
		attribute payload : ScalarValues::Integer = 1;
		%s
	}
}
`

const impliedMemberTransitionReads = `package P {
	attribute def Go;
	attribute transitionLinkSource : ScalarValues::Integer = 1;
	state def Drive {
		attribute transitionLink : ScalarValues::Integer = 1;
		state idle;
		state moving;
		%s
	}
}
`

// Wherever a model reads a feature a flow, message or transition implies — from the owner's body,
// a body nested in it, its ends, its guard or effect, or outside it, beside another feature of the
// same name — the notation written from the graph alone reads back to the same graph.
func TestEveryReadOfAnImpliedMemberReadsBackToTheSameGraph(t *testing.T) {
	t.Parallel()
	const ends = "from tank.fuelOut to engine.fuelIn"
	cases := []struct{ name, model, members string }{
		{"flow body", impliedMemberFlowReads, "flow f of Fuel " + ends + " { ref s :> source; ref g :> target; ref r :> payload; ref q :> f::source; }"},
		{"unnamed flow body", impliedMemberFlowReads, "flow of Fuel " + ends + " { ref s :> source; ref g :> target; ref r :> payload; }"},
		{"flow body without a payload", impliedMemberFlowReads, "flow f " + ends + " { ref s :> source; ref r :> payload; }"},
		{"flow body reading the enclosing names", impliedMemberFlowReads, "flow f of Fuel " + ends + " { ref s :> Vehicle::source; ref r :> Vehicle::payload; }"},
		{"flow body values", impliedMemberFlowReads, "flow f of Fuel " + ends + " { ref x = source; ref y = payload; attribute n = Vehicle::source + 1; }"},
		{"succession flow body", impliedMemberFlowReads, "succession flow sf of Fuel " + ends + " { ref s :> source; ref r :> payload; }"},
		{"message body", impliedMemberFlowReads, "message m of Fuel from tank to engine { ref q :> payload; }"},
		{"unnamed message body", impliedMemberFlowReads, "message of Fuel from tank to engine { ref q :> payload; }"},
		{"flow end index through the flow", impliedMemberFlowReads, "flow f of Fuel from tank.fuelOut#(f::source) to engine.fuelIn#(f::target);"},
		{"flow end index by the enclosing name", impliedMemberFlowReads, "flow f of Fuel from tank.fuelOut#(source) to engine.fuelIn;"},
		{"nested body", impliedMemberFlowReads, "flow h of Fuel " + ends + " { action a { action b { ref v :> source; ref p :> payload; } } }"},
		{"nested body declaring the name", impliedMemberFlowReads, "flow h of Fuel " + ends + " { action a { ref source; alias outer for h::source; ref v :> h::source; ref own :> source; ref t :> target; } }"},
		{"body nested under one declaring the name", impliedMemberFlowReads, "flow h of Fuel " + ends + " { action a { ref source; action b { ref v :> h::source; ref w :> source; } } }"},
		{"nested body values", impliedMemberFlowReads, "flow f of Fuel " + ends + " { action a { attribute source : ScalarValues::Integer = 2; attribute n = source + 1; ref o = f::source; } }"},
		{"unnamed flow nested body", impliedMemberFlowReads, "flow of Fuel " + ends + " { action a { ref target; ref v :> source; } }"},
		{"sibling flows", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g of Fuel " + ends + " { ref o = f.source; ref mine = source; ref own :> source; }"},
		{"chain outside the flow", impliedMemberFlowReads, "flow f of Fuel " + ends + "; ref x = f.source; ref y = f.payload; ref z = f.target;"},
		{"longer chain outside the flow", impliedMemberFlowReads, "flow f of Fuel " + ends + "; attribute n = f.payload.mass; attribute k = f.payload.mass + 1;"},
		{"chain as an argument", impliedMemberFlowReads, "flow f of Fuel " + ends + "; attribute n = Measure(f.payload); constraint { f.source != null }"},
		{"chain in a body declaring the name", impliedMemberFlowReads, "flow f of Fuel " + ends + "; action a { ref source; ref o = f.source; ref p = f.payload; }"},
		{"chain outside the message", impliedMemberFlowReads, "message m of Fuel from tank to engine; ref y = m.payload;"},
		{"chain outside the succession flow", impliedMemberFlowReads, "succession flow sf of Fuel " + ends + "; ref y = sf.payload; ref x = sf.source;"},
		{"chain to the end of the flow another specializes", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f of Fuel " + ends + "; ref x = g.f::source; ref y = g.source; ref z = g.f::target; ref s :> g.f::source;"},
		{"chain to the end a flow inherits", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f { ref P; ref f; ref Vehicle; } ref x = g.source; ref y :> g.target; ref z = g.payload;"},
		{"chain to the end a usage of a flow inherits", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f of Fuel " + ends + " { ref P; ref f; } part w { ref h :> g; ref k = h.source; ref l :> h.target; }"},
		{"chain to the end a flow declaring enclosing names inherits", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f { attribute P : ScalarValues::Integer = 1; attribute f : ScalarValues::Integer = 1; } ref x = g.source; ref y :> g.target; ref z = g.payload.mass;"},
		{"chain through a specialized flow declaring enclosing names", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f of Fuel " + ends + " { attribute P : ScalarValues::Integer = 1; ref Vehicle; } ref x = g.f::source; ref y :> g.f::target;"},
		{"chain to the end inherited through two flows", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f of Fuel " + ends + "; flow h :> g { ref f; ref g; } ref x = h.source; ref y = h.g::source; ref z = h.f::source;"},
		{"longer chains through the ends of a flow specialized with other ends", impliedMemberFlowReads, "part intake { out item airOut : Fuel; } part cyl { in item airIn : Fuel; } flow f of Fuel " + ends + "; flow g :> f from intake.airOut to cyl.airIn; ref x :> g.f::source.fuelOut.mass; ref y :> g.source.airOut.mass; ref z = g.f::target.fuelIn.mass; part w { ref h :> g; } ref v :> w.h.f::source.fuelOut.mass;"},
		{"chain to the payload of the flow another specializes", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f of Fuel " + ends + "; ref x = g.f::payload; ref y = g.payload; ref s :> g.f::payload; ref t :> g.payload;"},
		{"chain to the payload of the message another specializes", impliedMemberFlowReads, "message m of Fuel from tank to engine; message n :> m of Fuel from tank to engine; ref x = n.m::payload; ref y = n.payload; ref s :> n.m::payload;"},
		{"chains through a specialized flow in a body declaring the name", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow g :> f of Fuel " + ends + "; action a { ref source; ref u = g.f::target; ref v = f.target; ref w = g.f::source; }"},
		{"body of a flow specializing another", impliedMemberFlowReads, "flow f of Fuel " + ends + "; flow h :> f of Fuel " + ends + " { ref a :> f::source; ref c :> source; ref d = g.f::source; } flow g :> f of Fuel " + ends + ";"},
		{"chain rooted at a qualified end beside a feature of its name", impliedMemberFlowReads, "ref source; flow f of Fuel " + ends + "; ref s :> f::source.fuelOut; ref p :> f::target.fuelIn; ref q :> f.source.fuelOut; ref r = f.target.fuelIn;"},
		{"chains rooted at an end in the flow body and a body declaring the name", impliedMemberFlowReads, "flow f of Fuel " + ends + " { ref a = source.fuelOut; ref b :> target.fuelIn; action n { ref source; ref c :> f::source.fuelOut; ref d :> f::target.fuelIn; } }"},
		{"alias outside the flow", impliedMemberFlowReads, "flow f of Fuel " + ends + "; alias fs for f::source;"},
		{"unnamed transition guard", impliedMemberTransitionReads, "transition first idle accept Go if transitionLinkSource != null then moving;"},
		{"transition guard", impliedMemberTransitionReads, "transition t first idle accept Go if transitionLinkSource != null and transitionLink != null then moving;"},
		{"transition guard reading the enclosing names", impliedMemberTransitionReads, "transition t first idle accept Go if Drive::transitionLink == 1 and P::transitionLinkSource == 1 then moving;"},
		{"two transition guards", impliedMemberTransitionReads, "transition t first idle accept Go if transitionLinkSource != null then moving; transition u first moving accept Go if transitionLinkSource != null then idle;"},
		{"transition effect", impliedMemberTransitionReads, "transition t first idle accept Go do action { ref l :> transitionLink; ref s :> transitionLinkSource; attribute n = transitionLinkSource; } then moving;"},
		{"unnamed transition effect", impliedMemberTransitionReads, "transition first idle accept Go do action { ref l :> transitionLink; ref v = transitionLink; } then moving;"},
		{"transition effect declaring the name", impliedMemberTransitionReads, "transition t first idle accept Go do action { action b { ref transitionLink; ref l :> t::transitionLink; ref m :> transitionLink; } } then moving;"},
		{"transition effect reading the enclosing names", impliedMemberTransitionReads, "transition t first idle accept Go do action { attribute n = Drive::transitionLink + P::transitionLinkSource; } then moving;"},
		{"chain outside the transition", impliedMemberTransitionReads, "transition t first idle accept Go then moving; ref x = t.transitionLinkSource; ref y = t.transitionLink;"},
		{"chain in another transition's guard", impliedMemberTransitionReads, "transition t first idle accept Go then moving; transition u first moving accept Go if t.transitionLink != null then idle;"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			model := fmt.Sprintf(tc.model, strings.ReplaceAll(tc.members, "; ", ";\n\t\t"))
			structural := func(name string, text []byte) []byte {
				t.Helper()
				turtle, err := convert.Convert(name, text, convert.FormatSysML, convert.FormatTurtle)
				if err != nil {
					t.Fatalf("%s to turtle: %v", name, err)
				}
				// What follows a declaration on its line is layout, as its text is.
				return withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
			}
			graph := structural("m.sysml", []byte(model))
			back, err := convert.Convert("m.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if again := structural("back.sysml", back); string(again) != string(graph) {
				t.Errorf("the notation written from the graph reads back to another graph:\n%s", back)
			}
			interchange, err := convert.Convert("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON)
			if err != nil {
				t.Fatalf("to api-json: %v", err)
			}
			fromJSON, err := convert.Convert("m.json", interchange, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatalf("api-json back to notation: %v", err)
			}
			again, err := convert.Convert("back.sysml", fromJSON, convert.FormatSysML, convert.FormatAPIJSON)
			if err != nil {
				t.Fatalf("to api-json again: %v", err)
			}
			if string(again) != string(interchange) {
				t.Errorf("the notation written from api-json reads back to another document:\n%s", fromJSON)
			}
		})
	}
}

// TestAChainAfterASegmentWrittenAlikeForTwoElementsKeepsItsSpelling: `p` after `b` names the
// redefining feature and, qualified, the one it redefines; what follows each reads from its own.
func TestAChainAfterASegmentWrittenAlikeForTwoElementsKeepsItsSpelling(t *testing.T) {
	t.Parallel()
	const model = `package P {
	part def A { part p { attribute a : ScalarValues::Integer = 1; } }
	part def B :> A {
		part p :>> A::p {
			attribute only : ScalarValues::Integer = 2;
			attribute B : ScalarValues::Integer = 3;
			attribute P : ScalarValues::Integer = 3;
		}
	}
	part b : B;
	%s
}
`
	for _, chains := range []string{
		"attribute v = b.A::p.a + b.p.only;",
		"attribute v = b.p.only + b.A::p.a;",
		"attribute v = b.p.only + b.A::p.a + b.p.a;",
	} {
		t.Run(chains, func(t *testing.T) {
			t.Parallel()
			turtle, err := convert.Convert("m.sysml", fmt.Appendf(nil, model, chains), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			graph := withoutTriples(t, withoutTriples(t, turtle, "sysx:sourceText"), "sysx:sourceTail")
			back, err := convert.Convert("m.ttl", graph, convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			if !strings.Contains(string(back), chains) {
				t.Errorf("want %q written back, got:\n%s", chains, back)
			}
		})
	}
}
