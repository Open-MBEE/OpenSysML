package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A valueless machine attribute still reaches the graph as machine-owned data.
func TestToStateGraph_KeepsValuelessAttributes(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				attribute count : Integer;
				entry; then active;
				state active;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if len(graph.Attributes) != 1 {
		t.Fatalf("attributes = %d, want 1", len(graph.Attributes))
	}
	if got := graph.Attributes[0]; got.Name != "count" || got.Value != nil {
		t.Errorf("attribute = %#v, want valueless count", got)
	}
}

// `defer` is an ordinary name: a state so named lowers as any state does.
func TestToStateGraph_DeferIsAnOrdinaryName(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				entry; then defer;
				state defer;
				state busy;
				transition first defer accept Go then busy;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	var names []string
	for _, state := range graph.stateDecls() {
		names = append(names, state.Name)
	}
	if len(names) != 2 || names[0] != "defer" || names[1] != "busy" {
		t.Fatalf("states = %v, want [defer busy]", names)
	}
	if graph.initialDecl() == nil || graph.initialDecl().Name != "defer" {
		t.Fatalf("initial = %v, want the state named defer", graph.initialDecl())
	}
}

// History pseudostates written in the textual notation reach the graph with
// the kind their keyword names and with the composite state that declares them
// as their owner.
func TestToStateGraph_HistoryNotation(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				entry; then start;
				state start;
				state outer {
					state a;
					history resume;
					deep history resumeDeep;
					shallow history resumeShallow;
				}
				succession first start then outer;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}

	want := map[string]ast.PseudostateKind{
		"resume":        ast.PseudostateShallowHistory,
		"resumeDeep":    ast.PseudostateDeepHistory,
		"resumeShallow": ast.PseudostateShallowHistory,
	}
	for name, kind := range want {
		ps := pseudostateNamed(graph, name)
		if ps == nil {
			t.Errorf("pseudostate %q is not in the graph", name)
			continue
		}
		if ps.Kind != kind {
			t.Errorf("pseudostate %q: expected kind %v, got %v", name, kind, ps.Kind)
		}
		owner := graph.pseudoOwner(ps)
		if owner == nil || owner.Name != "outer" {
			t.Errorf("pseudostate %q: expected owner outer, got %v", name, owner)
		}
	}
}

// A succession out of the machine's own entry subaction is how standard
// notation names the state a machine starts in, so the target is the graph's
// initial state without an `initial` pseudostate being declared.
func TestToStateGraph_EntrySuccessionNamesInitialState(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				entry; then off;
				state off;
				state on;
				succession first off then on;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if graph.initialDecl() == nil {
		t.Fatal("expected the entry succession to name an initial state")
	}
	if graph.initialDecl().Name != "off" {
		t.Errorf("expected off to be the initial state, got %q", graph.initialDecl().Name)
	}
}

// A transition out of a named entry action names the state the machine starts
// in the same way, the action standing in for a start pseudostate.
func TestToStateGraph_EntryActionTransitionNamesInitialState(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				entry action start { }
				transition start then off;
				state off;
				state on;
				transition off then on;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if graph.initialDecl() == nil {
		t.Fatal("expected the entry action's transition to name an initial state")
	}
	if graph.initialDecl().Name != "off" {
		t.Errorf("expected off to be the initial state, got %q", graph.initialDecl().Name)
	}
	if got := len(transitionsBySource(graph)); got != 1 {
		t.Errorf("expected only off's transition to be an edge, got %d sources", got)
	}
}

// The succession spelling of the same designation names the initial state too.
func TestToStateGraph_EntryActionSuccessionNamesInitialState(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				entry action begin { }
				succession first begin then off;
				state off;
				state on;
				succession first off then on;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if graph.initialDecl() == nil {
		t.Fatal("expected the entry action's succession to name an initial state")
	}
	if graph.initialDecl().Name != "off" {
		t.Errorf("expected off to be the initial state, got %q", graph.initialDecl().Name)
	}
}

// A machine lowered from its scope tree alone — as a view rendering lowers it,
// without a resolver over the document — names the same initial state.
func TestToStateGraph_EntryActionNamesInitialStateFromScopeAlone(t *testing.T) {
	root, machine := parseStateUsage(t, `
		package test {
			state Machine {
				entry action begin { }
				transition begin then off;
				state off;
				state on;
				succession first off then on;
			}
		}
	`)
	idx := symbols.NewIndexFromDoc("test.sysml", root)
	scope := scopeOfNode(idx.DocumentRoot("test.sysml"), machine)
	if scope == nil {
		t.Fatal("the index has no scope for the machine")
	}

	graph, err := ToStateGraph(machine, scope)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	if graph.initialDecl() == nil {
		t.Fatal("expected the entry action's transition to name an initial state")
	}
	if graph.initialDecl().Name != "off" {
		t.Errorf("expected off to be the initial state, got %q", graph.initialDecl().Name)
	}
}

// Each spelling that designates an initial state records it on the graph, which
// is where the runtime reads it from.
func TestToStateGraph_InitialDesignationIsRecordedOnTheGraph(t *testing.T) {
	for _, tc := range []struct {
		name string
		body string
	}{
		{"named entry action", "entry action begin { }\ntransition first begin then off;"},
		{"anonymous entry", "entry; then off;"},
		{"named entry action, keyword-less succession", "entry action begin { }\nfirst begin then off;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			machine := stateUsageIn(t, `
				package test {
					state Machine {
						`+tc.body+`
						state off;
						state on;
						succession first off then on;
					}
				}
			`)
			graph, err := ToStateGraph(machine, nil)
			if err != nil {
				t.Fatalf("ToStateGraph: %v", err)
			}
			if graph.initialDecl() == nil || graph.initialDecl().Name != "off" {
				t.Fatalf("expected off to be the initial state, got %v", graph.initialDecl())
			}
			if !graph.IsInitial(graph.initialDecl()) {
				t.Error("expected the graph to report its initial state as initial")
			}
			for _, state := range graph.stateDecls() {
				if state != graph.initialDecl() && graph.IsInitial(state) {
					t.Errorf("state %q designated initial as well", state.Name)
				}
			}
		})
	}
}
