package lower

import "testing"

// A node's id and its declaration name each other, and neither names a stranger.
func TestActionGraphNodeIDAndDecl(t *testing.T) {
	graph := identityActionGraph(t, stepQuestionsSource)
	for _, id := range graph.NodeIDs() {
		decl := graph.DeclOf(id)
		if decl == nil {
			t.Fatalf("DeclOf(%d) = nil for a node of the flow", id)
		}
		if got, ok := graph.NodeIDOf(decl); !ok || got != id {
			t.Errorf("NodeIDOf(DeclOf(%d)) = %d, %t", id, got, ok)
		}
	}
	if id, ok := graph.NodeIDOf(graph.at(namedNode(graph, "grind")).edges[0].Decl); ok || id != 0 {
		t.Errorf("NodeIDOf of a succession = %d, %t; want no node", id, ok)
	}
	if decl := graph.DeclOf(0); decl != nil {
		t.Errorf("DeclOf(0) = %v; want nil", decl)
	}
}

// The tables a node is read from by id answer as they do by declaration.
func TestActionGraphNodeTablesByID(t *testing.T) {
	graph := identityActionGraph(t, stepQuestionsSource)
	for _, id := range graph.NodeIDs() {
		decl := graph.DeclOf(id)
		if got, want := graph.StatementOrderOf(id), graph.at(decl).order; got != want {
			t.Errorf("StatementOrderOf(%d) = %v; want %v", id, got, want)
		}
		_, performs := graph.PerformedOf(id)
		if _, want := graph.PerformedOf(graph.ids[decl]); performs != want {
			t.Errorf("PerformedOf(%d) = %t; want %t", id, performs, want)
		}
		_, merged := graph.MergedTypeOf(id)
		if _, want := graph.MergedTypeOf(graph.ids[decl]); merged != want {
			t.Errorf("MergedTypeOf(%d) = %t; want %t", id, merged, want)
		}
		got, want := graph.BindingFootprintOf(id), flowBindingFootprints(graph)[decl]
		if len(got.Reads) != len(want.Reads) || len(got.Writes) != len(want.Writes) {
			t.Errorf("BindingFootprintOf(%d) = %v; want %v", id, got, want)
		}
	}
}

// The node accessors answer nothing for a nil flow.
func TestActionGraphNodeAccessorsNilFlow(t *testing.T) {
	var graph *ActionGraph
	if id, ok := graph.NodeIDOf(nil); ok || id != 0 {
		t.Errorf("NodeIDOf = %d, %t", id, ok)
	}
	if graph.DeclOf(1) != nil || graph.StatementOrderOf(1) != nil {
		t.Error("DeclOf or StatementOrderOf answered for a nil flow")
	}
	if _, ok := graph.PerformedOf(1); ok {
		t.Error("PerformedOf answered for a nil flow")
	}
	if _, ok := graph.MergedTypeOf(1); ok {
		t.Error("MergedTypeOf answered for a nil flow")
	}
	if fp := graph.BindingFootprintOf(1); len(fp.Reads)+len(fp.Writes) != 0 {
		t.Errorf("BindingFootprintOf = %v", fp)
	}
}
