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

// A declared port with a port of its own keeps a node, which holds that port: a pin shows
// nothing nested in it, so `connect hub.bus.lane to sink.a` would end on `bus`.
func TestADeclaredPortWithNestedPortsStaysANode(t *testing.T) {
	rendering := render(t, "usage-declared-ports.sysml", "NestedPorts::wiring")
	for _, owner := range []string{"hub", "tap"} {
		part := findNode(t, rendering.Roots, owner)
		if len(part.Ports) != 0 || len(part.Children) != 1 || part.Children[0].Name != "bus" {
			t.Fatalf("%s: ports %+v, children %v, want the bus node alone", owner, part.Ports, nodeNames(part.Children))
		}
	}
	bus := findNode(t, rendering.Roots, "hub").Children[0]
	if len(bus.Children) != 1 || bus.Children[0].Name != "lane" {
		t.Fatalf("hub.bus: children %v, want lane", nodeNames(bus.Children))
	}
	typed := findNode(t, rendering.Roots, "tap").Children[0]
	if len(typed.Ports) != 1 || typed.Ports[0].Name != "lane" || !typed.Ports[0].Inherited {
		t.Fatalf("tap.bus: ports %+v, want the inherited lane pinned", typed.Ports)
	}
	sink := findNode(t, rendering.Roots, "sink")
	if len(sink.Ports) != 2 || len(sink.Children) != 0 {
		t.Fatalf("sink: ports %+v, children %v, want its two plain ports pinned", sink.Ports, nodeNames(sink.Children))
	}
	if len(rendering.Edges) != 2 {
		t.Fatalf("edges = %+v, want two", rendering.Edges)
	}
	lane := bus.Children[0].ID
	if edge := rendering.Edges[0]; edge.From != lane || edge.FromPort != "" || edge.To != sink.ID || edge.ToPort != sink.Ports[0].ID {
		t.Errorf("first edge = %+v, want from the lane node %s to sink's pin %s", edge, lane, sink.Ports[0].ID)
	}
	if edge := rendering.Edges[1]; edge.From != typed.ID || edge.FromPort != typed.Ports[0].ID || edge.ToPort != sink.Ports[1].ID {
		t.Errorf("second edge = %+v, want from tap.bus's pin %s to sink's pin %s", edge, typed.Ports[0].ID, sink.Ports[1].ID)
	}
}

// A declared port is drawn with no connector ending at it, where the minimal display leaves
// out such a port had from a type, and the text keeps the keyword it is declared by.
func TestAnUnconnectedDeclaredPortIsDrawn(t *testing.T) {
	rendering := render(t, "usage-declared-ports.sysml", "Unconnected::parts")
	for _, form := range []Form{FormText, FormPlantUML, FormDot, FormMermaid, FormD2} {
		out, err := rendering.Write(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		for _, port := range []string{"q", "ap"} {
			if pin := findNode(t, rendering.Roots, map[string]string{"q": "lone", "ap": "base"}[port]).Ports[0]; !strings.Contains(out, pin.ID) && !strings.Contains(out, " "+port) {
				t.Errorf("%s does not draw the port %s:\n%s", form, port, out)
			}
		}
	}
	if text := rendering.Text(); !strings.Contains(text, "abstract port ap") || !strings.Contains(text, "    port q") {
		t.Errorf("text = %s, want `port q` and `abstract port ap`", text)
	}
}
