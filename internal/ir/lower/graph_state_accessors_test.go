package lower

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestStatePlansAndListsByID pins the id accessors of a machine's fork and join plans,
// transitions and states against the tables lowering keeps by declaration.
func TestStatePlansAndListsByID(t *testing.T) {
	graph, err := ToStateGraph(stateDefinitionIn(t, forkMachine(
		`state a;`,
		`state b;`,
		`transition first split then work.left.a;
		 transition first split then work.right.b;
		 join sync;
		 transition first work.left.a then sync;
		 transition first work.right.b then sync;
		 transition first sync then idle;`,
	)), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if len(forkPlans(graph)) != 1 || len(joinPlans(graph)) != 1 {
		t.Fatalf("fixture lowers %d fork plans and %d join plans", len(forkPlans(graph)), len(joinPlans(graph)))
	}
	for _, id := range graph.PseudoIDs() {
		ps := graph.Provenance.Pseudostate(id)
		if graph.ForkPlanOf(id) != graph.forkPlan(ps) || graph.JoinPlanOf(id) != graph.joinPlan(ps) {
			t.Errorf("pseudostate %s: plans by id differ from the tables", ps.Name)
		}
	}
	if graph.ForkPlanOf(0) != nil || graph.JoinPlanOf(0) != nil {
		t.Error("the zero pseudostate has a plan")
	}

	var listed []*Transition
	for _, source := range graph.transitionSources() {
		listed = append(listed, graph.transitionsFrom(source)...)
	}
	if len(listed) != 6 || !slices.Equal(graph.TransitionList(), listed) {
		t.Errorf("TransitionList has %d transitions, the table %d in another order or number", len(graph.TransitionList()), len(listed))
	}
	for i, trans := range graph.TransitionList() {
		if graph.TransID[trans] != program.TransID(i+1) {
			t.Errorf("transition %d has id %d", i+1, graph.TransID[trans])
		}
	}

	every := graph.EveryStateID()
	if len(every) != len(graph.idOf)+1 || every[len(every)-1] != graph.MachineID() {
		t.Fatalf("EveryStateID = %v over %d numbered states and machine %d", every, len(graph.idOf), graph.MachineID())
	}
	for _, state := range scopedStates(graph) {
		if !slices.Contains(every, graph.StateIDOf(state)) {
			t.Errorf("state %s owns a scope and is not listed", state.Name)
		}
	}
	if graph.Terminating() {
		t.Error("a machine without a terminate action is terminating")
	}
	var none *StateGraph
	if none.EveryStateID() != nil || none.TransitionList() != nil {
		t.Error("a nil graph lists states or transitions")
	}
}

// TestTerminatePerformsByRef pins the occurrence a terminate action performs and the
// completion vertex it enters against the tables keyed by its declaration.
func TestTerminatePerformsByRef(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Stop;
			attribute def Go;
			part worker;
			state Machine {
				attribute alarm : Integer = 0;
				attribute level : Integer = 0;
				entry; then busy;
				state busy;
				transition first busy accept Stop then halt;
				transition first busy accept Go then stop;
				action halt terminate worker { assign alarm := level; }
				action stop terminate;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if !graph.Terminating() {
		t.Fatal("a machine with terminate actions is not terminating")
	}
	halt := terminateNamed(t, graph, "halt")
	stop := graph.terminateDecls()[slices.IndexFunc(graph.terminateDecls(), func(u *ast.Usage) bool { return u != halt })]
	behavior, completion, named := graph.TerminatePerforms(graph.VertexOf(halt))
	if !named || behavior.Node != graph.terminate(halt).behavior.Node || behavior.Node == nil ||
		completion == 0 || completion != graph.StateIDOf(graph.terminateCompletion(halt)) {
		t.Errorf("halt: performs = %v, completion %d", named, completion)
	}
	if _, completion, named := graph.TerminatePerforms(graph.VertexOf(stop)); named || completion != 0 {
		t.Errorf("stop names no occurrence: performs = %v, completion %d", named, completion)
	}
	if _, _, named := graph.TerminatePerforms(program.VertexRef{}); named {
		t.Error("the zero vertex performs an occurrence")
	}
}
