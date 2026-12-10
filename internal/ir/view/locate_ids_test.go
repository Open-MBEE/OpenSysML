package view

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// The state locator answers for every state, start marker and transition of the
// graph by id, and nothing for an id the graph does not hold.
func TestLocateStatesByID(t *testing.T) {
	rendering, sym := locatorModel(t, "state.sysml", "", "MachineViews::vehicleStates", "Machines::VehicleStates")
	graph, err := lower.ToStateGraph(sym.Decl, declScope(sym))
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	loc, err := LocateStates(rendering, sym, sym, graph)
	if err != nil {
		t.Fatalf("LocateStates: %v", err)
	}
	located, transitions, entries := 0, 0, 0
	for _, id := range graph.StateIDs() {
		name := graph.Origins[id].Name
		got, ok := loc.Vertex(program.StateVertex(id))
		if !ok || nodeName(t, rendering, got) != name {
			t.Errorf("Vertex(%s) = %q, %v; want the node drawing it", name, got, ok)
		}
		if ok {
			located++
		}
		start, started := loc.StateStart(id)
		for _, tr := range graph.TransitionsOf(program.StateVertex(id)) {
			got, ok := loc.TransitionEdge(tr)
			if !ok || rendering.Data().Edges[got].From != mustVertex(t, loc, tr.SourceRef) || rendering.Data().Edges[got].To != mustVertex(t, loc, tr.TargetRef) {
				t.Errorf("TransitionEdge(out of %s) = %d, %v; want the edge joining its ends", name, got, ok)
			}
			transitions++
		}
		for _, entry := range graph.StartOfState(id) {
			got, ok := loc.EntryEdge(entry, start)
			if !started || !ok || rendering.Data().Edges[got].From != start {
				t.Errorf("EntryEdge(%s) = %d, %v; want an edge leaving its start marker", name, got, ok)
			}
			entries++
		}
	}
	if located != 4 || transitions != 4 || entries != 1 {
		t.Errorf("located %d states, %d transitions, %d entry transitions; want 4, 4, 1", located, transitions, entries)
	}

	start, ok := loc.StateStart(0)
	if !ok {
		t.Errorf("StateStart(0) = %q, %v; want the machine's start marker", start, ok)
	}
	machine := graph.StartOfState(0)
	if len(machine) != 1 {
		t.Fatalf("the machine has %d entry transitions, want 1", len(machine))
	}
	index, ok := loc.EntryEdge(machine[0], start)
	if !ok {
		t.Fatalf("EntryEdge(machine) = %d, %v; want it located", index, ok)
	}
	if edge := rendering.Data().Edges[index]; edge.From != start || nodeName(t, rendering, edge.To) != "off" {
		t.Errorf("EntryEdge(machine) draws %s -> %s, want the machine's start -> off", edge.From, edge.To)
	}

	unknown := program.StateID(len(graph.StateIDs()) + 100)
	if id, ok := loc.Vertex(program.StateVertex(unknown)); ok {
		t.Errorf("Vertex of an id the graph does not hold located at %q", id)
	}
	if id, ok := loc.StateStart(unknown); ok {
		t.Errorf("StateStart of an id the graph does not hold located at %q", id)
	}
	if id, ok := loc.Region(1); ok {
		t.Errorf("Region(1) located at %q in a machine with no regions", id)
	}
	if id, ok := loc.RegionStart(1); ok {
		t.Errorf("RegionStart(1) located at %q in a machine with no regions", id)
	}
	if id, ok := loc.RegionStart(0); ok {
		t.Errorf("RegionStart of no region located at %q, the machine's own start", id)
	}
}

// The action locator answers for every node and succession by id, in the
// action's own flow and in the flow of a nested action.
func TestLocateActionsByID(t *testing.T) {
	rendering, sym := locatorModel(t, "action.sysml", "", "FlowViews::driveView", "Flows::Drive")
	graph, err := lower.ToActionGraph(sym.Decl, declScope(sym))
	if err != nil {
		t.Fatalf("ToActionGraph: %v", err)
	}
	loc, err := LocateActions(rendering, sym, sym, graph)
	if err != nil {
		t.Fatalf("LocateActions: %v", err)
	}
	count := func(within []lower.FlowNode, flow *lower.ActionGraph) (nodes, edges int) {
		t.Helper()
		for _, id := range flow.NodeIDs() {
			from, ok := loc.NodeAt(within, lower.FlowNode{Graph: flow, ID: id})
			if ok {
				nodes++
			}
			for _, edge := range flow.EdgesOf(id) {
				got, ok := loc.EdgeAt(within, flow, edge)
				if !ok {
					continue
				}
				edges++
				if to, _ := loc.NodeAt(within, lower.FlowNode{Graph: flow, ID: edge.TargetID}); rendering.Data().Edges[got].From != from || rendering.Data().Edges[got].To != to {
					t.Errorf("EdgeAt(from %s) = %d, which does not join its ends", behaviorNodeName(flow.Provenance.Node(id)), got)
				}
			}
		}
		return nodes, edges
	}
	if nodes, edges := count(nil, graph); nodes != 9 || edges != 11 {
		t.Errorf("located %d nodes and %d successions of Drive, want 9 and 11", nodes, edges)
	}

	var monitor lower.FlowNode
	for _, id := range graph.NodeIDs() {
		if behaviorNodeName(graph.Provenance.Node(id)) == "monitor" {
			monitor = lower.FlowNode{Graph: graph, ID: id}
		}
	}
	sub := graph.SubflowOf(monitor.ID)
	if sub == nil || sub.Graph == nil {
		t.Fatal("monitor states no flow of its own")
	}
	nested := sub.Graph
	if nodes, edges := count([]lower.FlowNode{monitor}, nested); nodes != 2 || edges != 1 {
		t.Errorf("located %d nodes and %d successions of monitor, want 2 and 1", nodes, edges)
	}

	// No node, and a nesting the rendering does not draw, fall back to the
	// innermost drawn node, reported as not located.
	if id, ok := loc.NodeAt(nil, lower.FlowNode{}); ok || id != loc.Root() {
		t.Errorf("NodeAt(no node) = %q, %v; want the root, not located", id, ok)
	}
	undeclared := lower.FlowNode{Graph: graph, ID: program.NodeID(len(graph.NodeIDs()) + 100)}
	if id, ok := loc.NodeAt(nil, undeclared); ok || id != loc.Root() {
		t.Errorf("NodeAt(an id the graph does not hold) = %q, %v; want the root, not located", id, ok)
	}
	if id, ok := loc.NodeAt([]lower.FlowNode{undeclared}, monitor); ok || id != loc.Root() {
		t.Errorf("NodeAt(within an id the graph does not hold) = %q, %v; want the root, not located", id, ok)
	}
	record := lower.FlowNode{Graph: nested, ID: nested.NodeIDs()[len(nested.NodeIDs())-1]}
	id, ok := loc.NodeAt([]lower.FlowNode{monitor, record}, lower.FlowNode{})
	if ok || nodeName(t, rendering, id) != "record" {
		t.Errorf("NodeAt(monitor/record/...) = %q, %v; want record, not located", id, ok)
	}
}

// A succession a succession flow gates is located at the edge drawing the flow
// it carries.
func TestLocateActionsByIDFindsAGatedSuccession(t *testing.T) {
	rendering, sym := locatorModel(t, "gated-flow.sysml", "", "GatedViews::passView", "Gated::Pass")
	graph, err := lower.ToActionGraph(sym.Decl, declScope(sym))
	if err != nil {
		t.Fatalf("ToActionGraph: %v", err)
	}
	loc, err := LocateActions(rendering, sym, sym, graph)
	if err != nil {
		t.Fatalf("LocateActions: %v", err)
	}
	gated := 0
	for _, id := range graph.NodeIDs() {
		for _, edge := range graph.EdgesOf(id) {
			if !edge.Gated() {
				continue
			}
			gated++
			index, ok := loc.EdgeAt(nil, graph, edge)
			if !ok {
				t.Fatalf("EdgeAt(gated) = %d, %v; want it located", index, ok)
			}
			if drawn := rendering.Data().Edges[index]; drawn.Kind != EdgeSuccessionFlow {
				t.Errorf("the gated succession is located at a %s edge, want the succession flow", drawn.Kind)
			}
			if got := edgeEnds(t, rendering, index); got != [2]string{"producer", "consumer"} {
				t.Errorf("the gated succession draws %v", got)
			}
		}
	}
	if gated != 1 {
		t.Errorf("the flow has %d gated successions, want 1", gated)
	}
}

// The graph-only states owning a parallel state's regions answer for no node,
// and a fork written in a region is still located, where the rendering draws it.
func TestLocateStatesSkipsGraphOnlyRegionOwners(t *testing.T) {
	const src = `package P {
	state Machine {
		entry; then idle;
		state idle;
		state work parallel {
			state left {
				fork split;
				state inner parallel {
					state upper {
						state a;
					}
					state lower {
						state b;
					}
				}
				transition first split then inner.upper.a;
				transition first split then inner.lower.b;
			}
			state right;
		}
		transition first idle then work.left.split;
	}
}`
	r, idx := loadSources(t, []string{"owners.sysml"}, [][]byte{[]byte(src)})
	sym := lookup(t, idx, "P::Machine")
	rendering, err := r.RenderExposed([]*symbols.Symbol{sym}, KindState, "")
	if err != nil {
		t.Fatalf("RenderExposed: %v", err)
	}
	graph, err := lower.ToStateGraph(sym.Decl, declScope(sym))
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	loc, err := LocateStates(rendering, sym, sym, graph)
	if err != nil {
		t.Fatalf("LocateStates: %v", err)
	}
	forks := 0
	for _, id := range graph.PseudoIDs() {
		node, ok := loc.Vertex(program.PseudoVertex(id))
		if !ok {
			t.Fatalf("pseudostate %d is not located", id)
		}
		if owner := graph.PseudostateOwnerOf(id); owner != 0 {
			if got, ok := loc.Vertex(program.StateVertex(owner)); ok {
				t.Errorf("the graph-only owner of pseudostate %d is located at %q", id, got)
			}
			if got, ok := loc.StateStart(owner); ok {
				t.Errorf("the graph-only owner of pseudostate %d has a start marker %q", id, got)
			}
		}
		if nodeName(t, rendering, node) == "split" {
			forks++
		}
	}
	if forks != 1 {
		t.Errorf("located %d forks named split, want 1", forks)
	}
	drawn := make(map[program.StateID]bool)
	for _, id := range graph.StateIDs() {
		drawn[id] = true
		for _, tr := range graph.TransitionsOf(program.StateVertex(id)) {
			if _, ok := loc.TransitionEdge(tr); !ok {
				t.Errorf("a transition out of %s is not located", graph.Provenance.State(id).Name)
			}
		}
	}
	owners := 0
	for _, id := range graph.StateIDs() {
		for _, region := range graph.RegionsOf(id) {
			if _, ok := loc.Region(region); !ok {
				t.Errorf("region %d is not located", region)
			}
			if owner := graph.RegionStateOf(region); owner != 0 && !drawn[owner] {
				owners++
				if got, ok := loc.Vertex(program.StateVertex(owner)); ok {
					t.Errorf("graph-only region state %d is located at %q", owner, got)
				}
			}
		}
	}
	if owners != 4 {
		t.Errorf("found %d graph-only region states, want 4", owners)
	}
}

// A node id the graph does not hold is not located at a node drawn without
// source, such as the body of a loop: it falls back to the action around it.
func TestLocateActionsByIDDoesNotMatchUnsourcedNodes(t *testing.T) {
	rendering, sym := locatorModel(t, "action-forms.sysml", "", "ActionFormViews::monitorView", "ActionForms::Monitor")
	graph, err := lower.ToActionGraph(sym.Decl, declScope(sym))
	if err != nil {
		t.Fatalf("ToActionGraph: %v", err)
	}
	loc, err := LocateActions(rendering, sym, sym, graph)
	if err != nil {
		t.Fatalf("LocateActions: %v", err)
	}
	var wait lower.FlowNode
	for _, id := range graph.NodeIDs() {
		if behaviorNodeName(graph.Provenance.Node(id)) == "wait" {
			wait = lower.FlowNode{Graph: graph, ID: id}
		}
	}
	drawn, ok := loc.NodeAt(nil, wait)
	if !ok || nodeName(t, rendering, drawn) != "wait" {
		t.Fatalf("NodeAt(wait) = %q, %v; want wait, located", drawn, ok)
	}
	unsourced := false
	for _, node := range rendering.Data().Nodes {
		unsourced = unsourced || node.Parent == drawn && node.Origin.Span.Len == 0
	}
	if !unsourced {
		t.Fatal("wait draws no node without source, so the test proves nothing")
	}
	undeclared := lower.FlowNode{Graph: graph, ID: program.NodeID(len(graph.NodeIDs()) + 100)}
	if id, ok := loc.NodeAt([]lower.FlowNode{wait}, undeclared); ok || id != drawn {
		t.Errorf("NodeAt(wait/an id the graph does not hold) = %q, %v; want wait (%q), not located", id, ok, drawn)
	}
	if id, ok := loc.NodeAt([]lower.FlowNode{wait, undeclared}, lower.FlowNode{}); ok || id != drawn {
		t.Errorf("NodeAt(within wait/an id the graph does not hold) = %q, %v; want wait (%q), not located", id, ok, drawn)
	}
}

// mustVertex is the ID of the node drawing the vertex, which must be drawn.
func mustVertex(t *testing.T, loc *StateLocator, ref program.VertexRef) string {
	t.Helper()
	id, ok := loc.Vertex(ref)
	if !ok {
		t.Fatalf("vertex %+v is not located", ref)
	}
	return id
}
