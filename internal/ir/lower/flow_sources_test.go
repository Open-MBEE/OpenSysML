package lower

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// The nodes an object flow leaves are listed once, in id order, and the questions
// asked of a flow's object flows answer from that list.
func TestFlowSourcesListTheNodesAnObjectFlowLeaves(t *testing.T) {
	src := `
		private import ScalarValues::*;
		action def G {
			first start then a;
			action a { out y : Integer; assign y := 1; }
			action c { out y : Integer; assign y := 2; }
			action b { in v : Integer; in w : Integer; }
			action idle;
			first a then c;
			first c then b;
			first b then idle;
			flow of Integer from a.y to b.v;
			flow of Integer from c.y to b.v;
		}
		action def Plain {
			first start then a;
			action a;
			action b { in v : Integer; }
			first a then b;
		}
	`
	decl, scope, _ := inheritedActionDecl(t, src, "G")
	graph, err := ToActionGraph(decl, scope)
	if err != nil {
		t.Fatalf("lower G: %v", err)
	}
	var want []program.NodeID
	for _, id := range graph.NodeIDs() {
		if len(graph.FlowsOf(id)) > 0 {
			want = append(want, id)
		}
	}
	if len(want) != 2 || !slices.Equal(graph.flowSources, want) {
		t.Fatalf("flowSources = %v, want the two nodes with a flow, %v", graph.flowSources, want)
	}
	b := graph.ids[namedNode(graph, "b")]
	for _, id := range graph.NodeIDs() {
		if got := graph.ReceivesFlow(id); got != (id == b) {
			t.Errorf("ReceivesFlow(%s) = %t", getNodeName(graph.DeclOf(id)), got)
		}
	}
	if !graph.PassesValues() {
		t.Error("PassesValues is false on a flow stating object flows")
	}
	builder := &footprintBuilder{graph: graph, node: graph.DeclOf(b)}
	if !builder.pinConnected("v") || builder.pinConnected("w") {
		t.Errorf("pinConnected: v %t, w %t; want true, false", builder.pinConnected("v"), builder.pinConnected("w"))
	}

	decl, scope, _ = inheritedActionDecl(t, src, "Plain")
	plain, err := ToActionGraph(decl, scope)
	if err != nil {
		t.Fatalf("lower Plain: %v", err)
	}
	if len(plain.flowSources) != 0 || plain.PassesValues() {
		t.Errorf("a flow stating no object flow: flowSources %v, PassesValues %t", plain.flowSources, plain.PassesValues())
	}
}
