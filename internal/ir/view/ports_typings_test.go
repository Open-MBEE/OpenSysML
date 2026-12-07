package view

import (
	"strings"
	"testing"
)

// The pin of a port a part declares names its type wherever the rendering shows typings,
// as the port drawn as a node of its own does; the pin of a port the part has from its
// definition names its type under the full display alone.
func TestADeclaredPinNamesItsTypeWhereTypingsAreShown(t *testing.T) {
	const model = `package Demo {
	private import OpenSysMLRenderings::*;
	port def Signal;
	part def Sender { port out1 : Signal; }
	part rig {
		part sender : Sender;
		part receiver { port in1 : Signal; }
		connect sender.out1 to receiver.in1;
	}
	view wiring { expose Demo::rig::**; render Views::asInterconnectionDiagram; }
	view parts { expose Demo::**; render asMixedDiagram; }
}
`
	for _, view := range []string{"Demo::wiring", "Demo::parts"} {
		rendering := renderSource(t, view, model)
		for _, row := range []struct {
			name                string
			options             Options
			declared, inherited bool
		}{
			{"typings", Options{Show: Shown{ElementTypings: true}}, true, false},
			{"typings under full", Options{Ports: PortsFull, Show: Shown{ElementTypings: true}}, true, true},
			{"default", Options{}, false, false},
			{"full", Options{Ports: PortsFull}, false, false},
		} {
			for _, form := range []Form{FormPlantUML, FormDot, FormMermaid, FormD2, FormDrawio, FormText} {
				if form == FormD2 && rendering.Kind == KindMixed {
					continue // D2 writes no mixed rendering.
				}
				out, err := rendering.WriteWith(form, row.options)
				if err != nil {
					t.Fatalf("%s %s %s: %v", view, row.name, form, err)
				}
				if got := strings.Contains(out, "in1 : Signal"); got != row.declared {
					t.Errorf("%s, %s, %s: the declared pin in1 names its type: %t, want %t\n%s", view, row.name, form, got, row.declared, out)
				}
				if got := strings.Contains(out, "^out1 : Signal"); got != row.inherited {
					t.Errorf("%s, %s, %s: the inherited pin ^out1 names its type: %t, want %t\n%s", view, row.name, form, got, row.inherited, out)
				}
			}
		}
	}
}
