package export

import (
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
