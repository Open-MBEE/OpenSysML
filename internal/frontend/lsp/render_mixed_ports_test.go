//go:build !sysml_lsp_core

package lsp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

func TestRenderMixedCarriesConnectorPortData(t *testing.T) {
	t.Parallel()
	const mixed = `package Demo {
    private import OpenSysMLRenderings::*;
    port def Signal;
    part def Sender { port out1 : Signal; }
    part def Receiver { port in1 : Signal; port spare : Signal; }
    part def Plant {
        part sender : Sender;
        part receiver : Receiver;
        connection wire : Connection connect sender.out1 to receiver.in1;
    }
    connection def Connection {
        end part a;
        end part b;
    }
    part def Person;
    use case def Review {
        actor reviewer : Person;
        objective { doc /* Review the plant. */ }
    }
    view link { expose Demo::Plant; render asMixedDiagram; }
    view caseView { expose Demo::Review; render asCaseDiagram; }
}
`
	s, docURI := renderServer(t, "mixed-ports.sysml", mixed)
	renderWithPorts := func(t *testing.T, ports string) *RenderResult {
		t.Helper()
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "Demo::link", Ports: ports,
		})
		if err != nil {
			t.Fatalf("render mixed view with ports=%q: %v", ports, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode mixed render result: %v", err)
		}
		return &out
	}
	for _, display := range []struct {
		name string
		want int
	}{
		{name: "", want: 2},
		{name: "full", want: 3},
	} {
		t.Run(map[string]string{"": "minimal", "full": "full"}[display.name], func(t *testing.T) {
			out := renderWithPorts(t, display.name)
			portsByNode := map[string]map[string]string{}
			portNames := map[string]string{}
			for _, node := range out.Nodes {
				for _, port := range node.Ports {
					if portsByNode[node.ID] == nil {
						portsByNode[node.ID] = map[string]string{}
					}
					portsByNode[node.ID][port.ID] = port.Name
					portNames[port.Name] = port.ID
				}
			}
			if len(portNames) != display.want {
				t.Fatalf("mixed node ports = %v, want %d pins", portNames, display.want)
			}
			if display.name == "" && portNames["spare"] != "" {
				t.Errorf("minimal mixed ports include unconnected spare pin: %v", portNames)
			}
			// The connector, beside the membership edge the mixed rendering
			// draws from Plant to each of its parts.
			var connectors []RenderEdge
			for _, edge := range out.Edges {
				if edge.Kind == "connection" {
					connectors = append(connectors, edge)
				}
			}
			if len(connectors) != 1 || len(out.Edges) != 3 {
				t.Fatalf("mixed edges = %+v, want one connector and two part memberships", out.Edges)
			}
			edge := connectors[0]
			if edge.FromPort == "" || portsByNode[edge.From][edge.FromPort] != "out1" ||
				edge.ToPort == "" || portsByNode[edge.To][edge.ToPort] != "in1" {
				t.Errorf("mixed edge ports do not resolve in endpoint node arrays: edge=%+v ports=%v", edge, portsByNode)
			}
			if !strings.Contains(out.Artifact, edge.FromPort) || !strings.Contains(out.Artifact, edge.ToPort) {
				t.Errorf("mixed artifact does not draw connector pins %s and %s:\n%s", edge.FromPort, edge.ToPort, out.Artifact)
			}
			assertEngineRenderMatchesLSP(t, mixed, out, display.name, nil)
		})
	}

	caseView := render(t, s, docURI, "Demo::caseView")
	for _, node := range caseView.Nodes {
		if len(node.Ports) != 0 {
			t.Errorf("case node %s unexpectedly has ports: %+v", node.ID, node.Ports)
		}
	}
	for _, edge := range caseView.Edges {
		if edge.FromPort != "" || edge.ToPort != "" {
			t.Errorf("case edge unexpectedly refers to ports: %+v", edge)
		}
	}
}

// A mixed rendering draws each member's membership as an edge from its owner. A port a part
// declares is a pin in the rendering and a port node in the panel's result, so the result
// carries the port's membership edge to that node, as it does for every other member.
func TestRenderMixedKeepsTheMembershipEdgeOfADeclaredPort(t *testing.T) {
	t.Parallel()
	const mixed = `package Demo {
    private import OpenSysMLRenderings::*;
    part rig {
        part sn { port shortNamed; }
    }
    view parts { expose Demo::rig::**; render asMixedDiagram; }
    view wiring { expose Demo::rig::**; render Views::asInterconnectionDiagram; }
}
`
	s, docURI := renderServer(t, "mixed-membership.sysml", mixed)
	membership := func(view string) (edges []RenderEdge) {
		res := render(t, s, docURI, view)
		ids := map[string]string{}
		for _, node := range res.Nodes {
			ids[node.Name] = node.ID
		}
		if ids["sn"] == "" || ids["shortNamed"] == "" {
			t.Fatalf("render(%s) nodes = %v, want sn and its port shortNamed", view, ids)
		}
		for _, edge := range res.Edges {
			if edge.From == ids["sn"] && edge.To == ids["shortNamed"] {
				edges = append(edges, edge)
			}
		}
		return edges
	}
	edges := membership("Demo::parts")
	if len(edges) != 1 {
		t.Fatalf("mixed: %d edges from sn to its port, want its one membership edge", len(edges))
	}
	if edge := edges[0]; edge.Kind != "reference" || edge.FQN != "Demo::rig::sn::shortNamed" || edge.ElementID != "Demo__rig__sn__shortNamed" || edge.FromPort != "" || edge.ToPort != "" {
		t.Errorf("mixed: membership edge = %+v, want a reference to Demo::rig::sn::shortNamed, ending at the two nodes", edge)
	}
	if edges := membership("Demo::wiring"); len(edges) != 0 {
		t.Errorf("interconnection: edges from sn to its port = %+v, want none: nesting shows the membership", edges)
	}
}

// The nodes and the membership edges of a mixed rendering come in the order the members are
// declared, owner by owner, the edges after the connectors. A port a part declares is a pin
// in the rendering, so neither its node nor its membership edge is among the rendering's own;
// the result places both where the port is declared: before the part's first other member,
// between two, or after the last, and not the node before every other member and the edge
// after every other edge.
func TestRenderMixedKeepsMembershipEdgesInDeclarationOrder(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, members string
		want, nodes   []string
	}{
		{"ports around a child", `
        part a { port lead; part inner; port last; }
        part b { part deep; port tail; }`,
			[]string{"Demo::rig > a", "a > lead", "a > inner", "a > last", "Demo::rig > b", "b > deep", "b > tail"},
			[]string{"Demo::rig", "a", "lead", "inner", "last", "b", "deep", "tail"}},
		{"a port first, after a connector", `
        port lead;
        part a { port out1; }
        part b { port in1; part deep; }
        connect a.out1 to b.in1;
        port trail;`,
			[]string{"out1 > in1", "Demo::rig > lead", "Demo::rig > a", "a > out1", "Demo::rig > b", "b > in1", "b > deep", "Demo::rig > trail"},
			[]string{"Demo::rig", "lead", "a", "out1", "b", "in1", "deep", "trail"}},
		{"ports around attributes", `
        attribute top;
        port lead;
        part a { attribute mass; port p; part inner; attribute size; port last; }
        port trail;
        attribute bottom;`,
			[]string{"Demo::rig > Demo::rig::top", "Demo::rig > lead", "Demo::rig > a", "a > Demo::rig::a::mass", "a > p", "a > inner",
				"a > Demo::rig::a::size", "a > last", "Demo::rig > trail", "Demo::rig > Demo::rig::bottom"},
			[]string{"Demo::rig", "Demo::rig::top", "lead", "a", "Demo::rig::a::mass", "p", "inner", "Demo::rig::a::size", "last", "trail",
				"Demo::rig::bottom"}},
	} {
		t.Run(row.name, func(t *testing.T) {
			s, docURI := renderServer(t, "mixed-membership-order.sysml", `package Demo {
    private import OpenSysMLRenderings::*;
    part rig {`+row.members+`
    }
    view parts { expose Demo::rig::**; render asMixedDiagram; }
}
`)
			res := render(t, s, docURI, "Demo::parts")
			names := map[string]string{}
			for _, node := range res.Nodes {
				names[node.ID] = node.Name
			}
			var got, nodes []string
			for _, edge := range res.Edges {
				got = append(got, names[edge.From]+" > "+names[edge.To])
			}
			if !slices.Equal(got, row.want) {
				t.Errorf("mixed: edges in order\n got %q\nwant %q", got, row.want)
			}
			for _, node := range res.Nodes {
				nodes = append(nodes, node.Name)
			}
			if !slices.Equal(nodes, row.nodes) {
				t.Errorf("mixed: nodes in order\n got %q\nwant %q", nodes, row.nodes)
			}
		})
	}
}

// A mixed rendering joins a typed usage to its definition, when it draws both, by a typing
// edge. A port a part declares is a pin in the rendering, which names its type beside it, so
// the rendering's own edges have none for it; the result, where the port is a node, keeps
// the edge, in its place among the typing edges of the other members.
func TestRenderMixedKeepsTheTypingEdgeOfADeclaredPort(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "mixed-port-typing.sysml", `package Demo {
    private import OpenSysMLRenderings::*;
    port def Signal;
    part def Box;
    part rig {
        port lead : Signal;
        part inner : Box { port deep : Signal; }
        port last : Signal;
    }
    view parts { expose Demo::**; render asMixedDiagram; }
}
`)
	res := render(t, s, docURI, "Demo::parts")
	names := map[string]string{}
	for _, node := range res.Nodes {
		names[node.ID] = node.Name
	}
	var got []string
	for _, edge := range res.Edges {
		if edge.Kind == "typing" {
			got = append(got, names[edge.From]+" > "+names[edge.To])
		}
	}
	want := []string{"lead > Demo::Signal", "inner > Demo::Box", "deep > Demo::Signal", "last > Demo::Signal"}
	if !slices.Equal(got, want) {
		t.Errorf("mixed: typing edges in order\n got %q\nwant %q", got, want)
	}
}
