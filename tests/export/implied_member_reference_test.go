package export_test

import (
	"encoding/json"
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
	for _, qualified := range []string{"alias outer for h::source;", "viaOwner subsets h::source;", "own subsets source;"} {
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
