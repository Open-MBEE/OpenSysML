package export

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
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
