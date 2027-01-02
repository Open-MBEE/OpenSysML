package runtime

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

const idsStateSrc = `package test {
	state Plant {
		entry; then idle;
		state idle;
		accept after 5 then work;
		state work parallel {
			state left {
				entry; then a;
				state a;
				accept after 5 then b;
				state b;
			}
			state right {
				entry; then c;
				state c;
			}
		}
	}
}`

// stateIDsAgree checks the name read by id of every active leaf against its declaration.
func stateIDsAgree(t *testing.T, exec *StateExecutor) {
	t.Helper()
	for _, id := range exec.ActiveLeafIDs() {
		state := exec.stateDecl(id)
		if got := exec.StateName(id); got != state.Name {
			t.Errorf("StateName(%d) = %q, want %q", id, got, state.Name)
		}
	}
}

// What a debugger reads of a machine by id names the declared states, through
// simple and parallel configurations.
func TestStateExecutorIDAccessorsAgreeWithDeclarations(t *testing.T) {
	ctx, sym := loadState(t, idsStateSrc, "Plant")
	exec, err := ctx.CreateStateExecutor(sym)
	if err != nil {
		t.Fatalf("CreateStateExecutor: %v", err)
	}
	exec.KeepFired(true)
	stateIDsAgree(t, exec)
	if got := activeStateNames(exec); got != "idle" {
		t.Fatalf("active states = %s, want idle", got)
	}
	if _, err := ctx.Advance(5); err != nil {
		t.Fatalf("Advance: %v", err)
	}
	stateIDsAgree(t, exec)
	if len(exec.ActiveLeafIDs()) != 2 {
		t.Fatalf("ActiveLeafIDs() = %v, want the leaves of the two regions", exec.ActiveLeafIDs())
	}
	regions := 0
	for _, id := range exec.ActiveLeafIDs() {
		if exec.RegionIDOf(id) != 0 {
			regions++
		}
	}
	if regions != 2 {
		t.Errorf("%d active leaves stand in a region, want 2", regions)
	}

	transitions, entries := 0, 0
	for _, f := range exec.FiredTransitions() {
		decl, _, target, _ := exec.FiredNodes(f)
		if entry := exec.FiredEntry(f); entry != nil {
			entries++
			if entry.Declared() != decl || exec.FiredTransition(f) != nil {
				t.Errorf("FiredEntry names %v, FiredNodes = %v", entry.Declared(), decl)
			}
			if ref, _ := entry.TargetVertex(); exec.vertexDecl(ref) != target {
				t.Errorf("FiredEntry reaches %v, FiredNodes = %v", exec.vertexDecl(ref), target)
			}
			continue
		}
		transitions++
		if trans := exec.FiredTransition(f); trans == nil || trans.Declared() != decl {
			t.Errorf("FiredTransition = %v, FiredNodes = %v", trans, decl)
		}
	}
	if transitions != 1 || entries < 3 {
		t.Errorf("read %d transitions and %d entry transitions, want 1 and at least 3", transitions, entries)
	}
	if exec.FiredEntry(FiredTransition{Entry: EntryRef{Index: 99}}) != nil {
		t.Error("FiredEntry answers for a position the body does not hold")
	}
	if got := exec.StateName(program.StateID(1000)); got != "" {
		t.Errorf("StateName of an id the graph does not hold = %q", got)
	}
	if got := exec.StatePathOf(program.StateID(1000)); got != "" {
		t.Errorf("StatePathOf of an id the graph does not hold = %q", got)
	}
}

// A breakpoint set by reference pauses where one set by declaration does, and
// the pause is read back as the same reference.
func TestStateBreakpointByReference(t *testing.T) {
	ctx, sym := loadState(t, idsStateSrc, "Plant")
	exec, err := ctx.CreateStateExecutor(sym)
	if err != nil {
		t.Fatalf("CreateStateExecutor: %v", err)
	}
	if !exec.PausedVertex().IsZero() {
		t.Fatalf("PausedVertex() = %+v before any run", exec.PausedVertex())
	}
	b := program.StateVertex(exec.Graph().StateIDOf(stateNamed(t, exec, "b")))
	exec.SetBreakpointOn(b)
	exec.SetBreakpointOn(program.VertexRef{})
	if _, err := ctx.Advance(20); err != nil {
		t.Fatalf("Advance: %v", err)
	}
	if got := exec.PausedVertex(); got != b {
		t.Errorf("PausedVertex() = %+v, want b (%+v)", got, b)
	}
	if got := exec.VertexName(b); got != "b" {
		t.Errorf("VertexName(b) = %q", got)
	}
	if got := exec.VertexName(program.VertexRef{}); got != "" {
		t.Errorf("VertexName(no vertex) = %q", got)
	}
}

// A breakpoint named by flow node resolves as the one named by declaration, a token
// reports the node it stands at by reference, and a traversal names the flow of its edge.
func TestActionDebugByReference(t *testing.T) {
	exec := blockDebugExecutor(t)
	exec.KeepTraversals(true)
	graph := exec.Graph()
	choose := actionNodeNamed(t, exec, "choose")
	chooseAt := lower.FlowNode{Graph: graph, ID: nodeID(graph, choose)}
	var q lower.FlowNode
	for _, node := range graph.BlockNodesOf(chooseAt.ID) {
		if NodeRef(node).Name() == "q" {
			q = node
		}
	}
	want := breakpointAt(t, exec, []ast.Node{choose}, NodeRef(q).Node())
	got, ok := exec.BreakpointOn([]lower.FlowNode{chooseAt}, q)
	if !ok || got.Node != want.Node || !slices.Equal(got.Within, want.Within) {
		t.Fatalf("BreakpointOn(choose/q) = %+v, %v; BreakpointAt = %+v", got, ok, want)
	}
	if bp, ok := exec.BreakpointOn(nil, q); ok {
		t.Errorf("BreakpointOn(q) = %+v, want q unresolved in the action's own flow", bp)
	}
	if got.Node.FlowNode() != q || !slices.Equal(FlowNodes(got.Within), []lower.FlowNode{chooseAt}) || FlowNodes(nil) != nil {
		t.Errorf("the breakpoint reads back as %+v within %+v", got.Node.FlowNode(), FlowNodes(got.Within))
	}

	exec.ReplaceBreakpointsAt([]NodeBreakpoint{got})
	if err := exec.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion: %v", err)
	}
	tokens := exec.Tokens()
	if len(tokens) != 1 {
		t.Fatalf("%d tokens at the pause, want 1", len(tokens))
	}
	tok := tokens[0]
	if tok.At().FlowNode() != chooseAt || tok.NodeName() != "choose" {
		t.Errorf("the token stands at %+v (%s), want choose", tok.At(), tok.NodeName())
	}
	if form, stands := tok.Form(); !stands || form != graph.FormOf(chooseAt.ID) {
		t.Errorf("Form() = %v, %v; want the form of choose", form, stands)
	}
	if form, stands := (Token{}).Form(); stands || form != lower.FormOther || (Token{}).At() != (NodeRef{}) {
		t.Errorf("a token standing nowhere reports form %v, %v", form, stands)
	}
	traversals := exec.Traversals()
	if len(traversals) == 0 {
		t.Fatal("the run kept no traversal")
	}
	for _, tr := range traversals {
		if tr.Flow == nil || !slices.Contains(tr.Flow.EdgesOf(tr.Edge.SourceID), tr.Edge) {
			t.Errorf("traversal %+v names a flow that does not hold its succession", tr.Edge)
		}
	}
}

// A traversal inside a nested action names that action's flow, not the outer one.
func TestNestedTraversalNamesTheNestedFlow(t *testing.T) {
	ctx, sym := loadAction(t, `package test {
		action Drive {
			first start;
			action prep { first begin; action warm; succession first begin then warm; }
			done;
			succession first start then prep;
			succession first prep then done;
		}
	}`, "Drive")
	exec, err := ctx.CreateActionExecutor(sym)
	if err != nil {
		t.Fatalf("CreateActionExecutor: %v", err)
	}
	exec.KeepTraversals(true)
	if err := exec.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion: %v", err)
	}
	prep := NodeRef{Graph: exec.Graph(), ID: nodeID(exec.Graph(), actionNodeNamed(t, exec, "prep"))}
	nested := 0
	for _, tr := range exec.Traversals() {
		want := exec.Graph()
		if len(tr.Within) > 0 {
			nested++
			if !slices.Equal(tr.Within, []NodeRef{prep}) {
				t.Fatalf("traversal %+v ran within %+v, want prep", tr.Edge, tr.Within)
			}
			want = exec.Graph().SubflowOf(prep.ID).Graph
		}
		if tr.Flow != want || !slices.Contains(tr.Flow.EdgesOf(tr.Edge.SourceID), tr.Edge) {
			t.Errorf("traversal %+v within %d action(s) names a flow that is not its own", tr.Edge, len(tr.Within))
		}
	}
	if nested != 1 {
		t.Errorf("%d traversals ran in prep's flow, want begin->warm alone", nested)
	}
}

// flowDecls are the declarations of the flow's nodes, in graph order.
func flowDecls(graph *lower.ActionGraph) []ast.Node {
	ids := graph.NodeIDs()
	decls := make([]ast.Node, len(ids))
	for i, id := range ids {
		decls[i] = graph.DeclOf(id)
	}
	return decls
}
