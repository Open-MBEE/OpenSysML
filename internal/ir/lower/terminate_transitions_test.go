package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// A transition leaving a terminate action stays filed under that action once the
// machine is sealed, so a reader walking each vertex's transitions meets every one
// the machine lists.
func TestTransitionsOfATerminateActionSurviveSealing(t *testing.T) {
	graph, err := stateGraphErr(t, `state def M {
		entry; then a;
		state a;
		state b;
		action stop terminate;
		transition first a then stop;
		transition first stop then b;
	}`, "M")
	if err != nil {
		t.Fatal(err)
	}
	stop := program.TerminateVertex(1)
	leaving := graph.TransitionsOf(stop)
	if len(leaving) != 1 || leaving[0].SourceRef != stop || leaving[0].TargetRef.Kind != program.VertexState {
		t.Fatalf("transitions leaving the terminate action = %+v, want the one to b", leaving)
	}
	filed := 0
	for _, tr := range graph.TransitionList() {
		for _, out := range graph.TransitionsOf(tr.SourceRef) {
			if out == tr {
				filed++
			}
		}
	}
	if want := len(graph.TransitionList()); filed != want {
		t.Fatalf("%d of %d listed transitions are filed under their source", filed, want)
	}
	if sources := graph.transitionSources(); len(sources) != 2 {
		t.Fatalf("got %d transition sources, want the state and the terminate action", len(sources))
	}
}
