package lower

import (
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
)

// One table interned into from many goroutines gives each expression one id
// and every id its own record.
func TestExprTableInternIsSafeForConcurrentUse(t *testing.T) {
	values, scope, resolver := exprFixture(t)
	table := NewExprTable(resolver)
	const workers = 16
	ids := make([]map[string]program.ExprID, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			ids[w] = make(map[string]program.ExprID, len(values))
			for name, node := range values {
				id := table.Intern(node, scope)
				if table.Tree(id) != node {
					t.Errorf("%s: id %d answers for another tree", name, id)
				}
				ids[w][name] = id
			}
		})
	}
	wg.Wait()
	for name := range values {
		for w := 1; w < workers; w++ {
			if ids[w][name] != ids[0][name] {
				t.Fatalf("%s interned as %d and %d", name, ids[0][name], ids[w][name])
			}
		}
	}
}

// Performances starting at once unfold a deferred body to one flow.
func TestDeferredSubflowUnfoldIsSafeForConcurrentUse(t *testing.T) {
	decl, scope, _ := inheritedActionDecl(t, `
		action def A {
			attribute c : Integer := 0;
			first start then x;
			action x : A {
				assign c := c + 1;
			}
			then done;
		}
	`, "A")
	graph, err := ToActionGraph(decl, scope)
	if err != nil {
		t.Fatalf("lower A: %v", err)
	}
	subflow := graph.at(namedNode(graph, "x")).subflow
	if subflow == nil || subflow.Deferred == nil {
		t.Fatalf("x subflow = %#v, want deferred", subflow)
	}
	const workers = 16
	flows := make([]*ActionGraph, workers)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			flow, err := subflow.Unfold()
			if err != nil {
				t.Errorf("Unfold: %v", err)
			}
			flows[w] = flow
		})
	}
	wg.Wait()
	for w, flow := range flows {
		if flow == nil || flow != flows[0] {
			t.Fatalf("worker %d unfolded %p, want the one flow %p", w, flow, flows[0])
		}
	}
}
