package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

const stepQuestionsSource = `
action brew {
	action grind;
	action pour[2];
	action serve;
	first grind then pour;
	first pour if false then serve;
	first grind if true then serve;
}
`

func nodeIDNamed(t *testing.T, graph *ActionGraph, name string) program.NodeID {
	t.Helper()
	node := namedNode(graph, name)
	if node == nil {
		t.Fatalf("no node named %s", name)
	}
	return graph.ID[node]
}

// The step questions a reader asks by id answer as the declaration-keyed tables do.
func TestActionGraphStepQuestionsByID(t *testing.T) {
	graph := identityActionGraph(t, stepQuestionsSource)
	grind, pour, serve := nodeIDNamed(t, graph, "grind"), nodeIDNamed(t, graph, "pour"), nodeIDNamed(t, graph, "serve")

	if graph.StatesMultiplicity(grind) || !graph.StatesMultiplicity(pour) || graph.StatesMultiplicity(0) {
		t.Errorf("StatesMultiplicity = grind %t, pour %t, none %t; want only pour",
			graph.StatesMultiplicity(grind), graph.StatesMultiplicity(pour), graph.StatesMultiplicity(0))
	}
	if graph.Waits() || graph.PassesValues() {
		t.Errorf("Waits = %t, PassesValues = %t; the flow accepts nothing and binds no pin", graph.Waits(), graph.PassesValues())
	}

	var guarded, falseGuards, unguarded int
	for _, edge := range graph.IncomingOf(serve) {
		if edge.Guarded() {
			guarded++
		}
		if edge.GuardedFalse() {
			falseGuards++
			if edge.SourceID != pour {
				t.Errorf("the false guard leaves node %d, want pour (%d)", edge.SourceID, pour)
			}
		}
	}
	for _, edge := range graph.IncomingOf(pour) {
		if !edge.Guarded() && !edge.GuardedFalse() {
			unguarded++
		}
	}
	if guarded != 2 || falseGuards != 1 || unguarded != 1 {
		t.Errorf("guarded = %d, false = %d into serve, unguarded into pour = %d; want 2, 1, 1", guarded, falseGuards, unguarded)
	}

	const reason = "refused for the test"
	stepErr := graph.StepErrorOf(pour, nil, StepOrderOpenCode, reason, nil)
	if stepErr.Node != graph.Provenance.Node(pour) || stepErr.Code != StepOrderOpenCode || stepErr.Reason != reason {
		t.Errorf("StepErrorOf = %+v, want pour refused with %s", stepErr, StepOrderOpenCode)
	}
	if site, ok := graph.StepErrorSite(stepErr, nil).(*ast.Multiplicity); !ok || site != graph.Multiplicities[stepErr.Node] {
		t.Errorf("StepErrorSite = %T, want pour's multiplicity", graph.StepErrorSite(stepErr, nil))
	}
	edge := graph.IncomingOf(pour)[0]
	named := graph.StepErrorOf(pour, nil, StepOrderOpenCode, reason, edge.Succession())
	if got := graph.StepErrorSite(named, nil); got != edge.Succession() {
		t.Errorf("StepErrorSite = %T, want the declaration the error names", got)
	}
	bare := &StepMultiplicityError{Node: graph.Provenance.Node(grind)}
	if got := graph.StepErrorSite(bare, nil); got != bare.Node {
		t.Errorf("StepErrorSite = %T, want the step itself where nothing governs it", got)
	}
}

// A step no flow orders is asked the step questions through a flow of its own.
func TestDeclaredStep(t *testing.T) {
	for _, c := range []struct {
		name, src string
		states    bool
		count     int64
	}{
		{"stated", "action pour[3];", true, 3},
		{"unstated", "action pour;", false, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			usage := actionUsageOf(t, c.src)
			graph, step := DeclaredStep(usage, nil)
			if step == 0 || graph.Provenance.Node(step) != ast.Node(usage) {
				t.Fatalf("DeclaredStep id %d names %T, want the usage", step, graph.Provenance.Node(step))
			}
			if got := graph.NodeIDs(); len(got) != 1 || got[0] != step {
				t.Errorf("NodeIDs = %v, want [%d]", got, step)
			}
			if got := graph.StatesMultiplicity(step); got != c.states {
				t.Errorf("StatesMultiplicity = %t, want %t", got, c.states)
			}
			if got, err := graph.StepCountOf(step, nil); err != nil || got != c.count {
				t.Errorf("StepCountOf = %d, %v; want %d", got, err, c.count)
			}
		})
	}
}
