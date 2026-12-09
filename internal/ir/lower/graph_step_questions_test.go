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

func TestStepQuestionsTolerateNil(t *testing.T) {
	var graph *ActionGraph
	if graph.StatesMultiplicity(1) || graph.Waits() || graph.PassesValues() || graph.HasStepMultiplicityOf(1, nil) {
		t.Error("a nil flow answered a step question true")
	}
	if count, err := graph.StepCountOf(1, nil); count != 1 || err != nil {
		t.Errorf("StepCountOf on a nil flow = %d, %v; want 1, nil", count, err)
	}
	if err := graph.CheckStepOf(1, nil); err != nil {
		t.Errorf("CheckStepOf on a nil flow = %v", err)
	}
	if err := graph.StepErrorOf(1, nil, StepOrderOpenCode, "reason", nil); err == nil || err.Code != StepOrderOpenCode {
		t.Errorf("StepErrorOf on a nil flow = %v; want an error of the code given", err)
	}
	if site := graph.StepErrorSite(nil, nil); site != nil {
		t.Errorf("StepErrorSite of no error = %v; want nil", site)
	}
	if bodies := graph.DetachedBodies(); bodies != nil {
		t.Errorf("DetachedBodies of a nil flow = %v; want nil", bodies)
	}
	if flow, step := DeclaredStep(nil, nil); flow != nil || step != 0 {
		t.Errorf("DeclaredStep(nil) = %v, %d; want no flow", flow, step)
	}
	var zero ActionGraph
	if zero.StatesMultiplicity(1) || zero.Waits() || zero.PassesValues() || zero.DetachedBodies() != nil {
		t.Error("the zero flow answered a step question true or holds a body")
	}
}

func TestDetachedBodies(t *testing.T) {
	graph := identityActionGraph(t, `
action brew {
	action grind;
	first grind { if true { action pour; } }
}
`)
	bodies := graph.DetachedBodies()
	if len(bodies) != 1 || len(bodies[0]) != 1 {
		t.Fatalf("DetachedBodies = %v; want the one statement of the `first grind` body", bodies)
	}
	if _, conditional := bodies[0][0].(If); !conditional {
		t.Errorf("detached statement is %T; want the conditional", bodies[0][0])
	}
	for _, id := range graph.NodeIDs() {
		if len(graph.BodyOf(id)) != 0 {
			t.Errorf("node %d carries a body; the marker's body belongs to no node", id)
		}
	}
	if plain := identityActionGraph(t, stepQuestionsSource); len(plain.DetachedBodies()) != 0 {
		t.Errorf("DetachedBodies = %v for a flow whose bodies all belong to nodes", plain.DetachedBodies())
	}
}
