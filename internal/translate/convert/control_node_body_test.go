package convert

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

const controlNodeModel = `package P {
    action def B {
        fork F {
            in a;
        }
        join J {
            attribute q;
        }
        merge M {
            doc /* m */
        }
        decide D {
            action inner {
                in z;
            }
        }
        fork G;
    }
}
`

// A control node's body members are written (SysML.xtext ControlNode ends in an ActionBody), and
// with them their implied relationships: the output with those included is not refused.
func TestControlNodeBodyMembersAreWritten(t *testing.T) {
	plain := impliedGraph(t, controlNodeModel, Options{})
	members := map[string]string{
		"P__B__F__a":        "ReferenceUsage",
		"P__B__J__q":        "AttributeUsage",
		"P__B__D__inner":    "ActionUsage",
		"P__B__D__inner__z": "ReferenceUsage",
	}
	for id, metaclass := range members {
		if got := rdf.LocalName(plain.Type(rdf.ElementIRIForID(id))); got != metaclass {
			t.Errorf("the output writes %s as %q, want a %s", id, got, metaclass)
		}
	}
	if owner, _ := plain.Object(rdf.ElementIRIForID("P__B__F__a"), rdf.SysML+"owner"); owner != rdf.ElementIRIForID("P__B__F") {
		t.Errorf("the fork's parameter is owned by %v", owner)
	}
	included, err := ModelGraph([]Input{{Name: "m.sysml", Data: []byte(controlNodeModel)}}, Options{IncludeImplied: true})
	if err != nil {
		t.Fatalf("the output with implied relationships included is refused: %v", err)
	}
	implied := false
	for _, relationship := range included.Objects(rdf.ElementIRIForID("P__B__F__a"), rdf.SysML+"ownedRelationship") {
		implied = implied || included.BoolValue(relationship, rdf.SysML+"isImplied")
	}
	if !implied {
		t.Error("the fork's parameter owns no implied relationship in the included output")
	}
}

// The bodies read back from the structure the output states, in both forms.
func TestControlNodeBodiesRoundTrip(t *testing.T) {
	back, err := FromGraph(withoutSourceText(impliedGraph(t, controlNodeModel, Options{})), FormatSysML)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"fork F {", "in a;", "join J {", "attribute q;", "merge M {", "decide D {", "action inner {", "in z;", "fork G;"} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the structure reads back without %q:\n%s", want, back)
		}
	}
	for _, form := range []Format{FormatTurtle, FormatAPIJSON} {
		first, err := ConvertWith("m.sysml", []byte(controlNodeModel), FormatSysML, form, Options{})
		if err != nil {
			t.Fatal(err)
		}
		text, err := ConvertWith("m."+form.String(), first, form, FormatSysML, Options{})
		if err != nil {
			t.Fatalf("%s: reading the output back: %v", form, err)
		}
		if string(text) != controlNodeModel {
			t.Errorf("%s: the output reads back as\n%s", form, text)
		}
		second, err := ConvertWith("m.sysml", text, FormatSysML, form, Options{})
		if err != nil {
			t.Fatal(err)
		}
		if string(second) != string(first) {
			t.Errorf("%s: the output is not stable over a round trip", form)
		}
	}
}
