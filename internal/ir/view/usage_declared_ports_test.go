package view

import (
	"strings"
	"testing"
)

// A port a part usage declares itself is a pin on the part's border, as a port the part has
// from its definition is (§8.2.3.11): no node nested in the part, the connector ending at the
// pin, and every form drawing it as it draws the inherited one.
func TestAUsageDeclaredPortIsAPinOnItsPartsBorder(t *testing.T) {
	rendering := render(t, "usage-declared-ports.sysml", "PrototypeStructuralViewPkg::productStructuralView")
	if names := nodeNames(rendering.Roots); names["PowerOut"] || names["powerOut"] {
		t.Fatalf("a port is drawn as a node: %v", names)
	}
	declared, inherited := findNode(t, rendering.Roots, "battery2"), findNode(t, rendering.Roots, "battery1")
	if len(declared.Children) != 0 || len(declared.Ports) != 1 || declared.Ports[0].Name != "PowerOut" || declared.Ports[0].Inherited {
		t.Fatalf("battery2: children %v, ports %+v, want the declared PowerOut pinned alone", nodeNames(declared.Children), declared.Ports)
	}
	if len(inherited.Ports) != 1 || !inherited.Ports[0].Inherited {
		t.Fatalf("battery1: ports %+v, want the inherited powerOut pinned", inherited.Ports)
	}
	pin := declared.Ports[0].ID
	ends := 0
	for _, edge := range rendering.Edges {
		if edge.From == declared.ID && edge.FromPort == pin || edge.To == declared.ID && edge.ToPort == pin {
			ends++
		}
	}
	if ends != 1 || len(rendering.Edges) != 2 {
		t.Fatalf("edges = %+v, want two, one ending at battery2's pin %s", rendering.Edges, pin)
	}
	for form, want := range map[Form][2]string{
		FormPlantUML: {`port "PowerOut" as ` + pin, `port "^powerOut" as ` + inherited.Ports[0].ID},
		FormDot:      {`<td port="` + pin + `" border="1"`, `<td port="` + inherited.Ports[0].ID + `" border="1"`},
		FormMermaid:  {pin + `["PowerOut"]`, inherited.Ports[0].ID + `["^powerOut"]`},
		FormD2:       {"PowerOut", "^powerOut"},
		FormText:     {"PowerOut", "^powerOut"},
	} {
		out, err := rendering.Write(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		for _, port := range want {
			if !strings.Contains(out, port) {
				t.Errorf("%s lacks %q:\n%s", form, port, out)
			}
		}
		if strings.Contains(out, "«port»") {
			t.Errorf("%s draws a port as a node of its own:\n%s", form, out)
		}
	}
}
