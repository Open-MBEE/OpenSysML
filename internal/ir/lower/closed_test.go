package lower

import (
	"bytes"
	"errors"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
)

const closedActionSrc = `action Brew {
		attribute x : Integer = 0;
		first start;
		action grind;
		if x > 1 { action a1; }
		assign x := 2;
		first start then grind;
		first grind then done;
	}
`

func closedFormOf(t *testing.T, closed func() (*bir.Artifact, error)) []byte {
	t.Helper()
	art, err := closed()
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	form, err := bir.Encode(art)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	return form
}

// Layout and comments leave an action's form and its graph id alone; a changed guard moves both.
func TestClosedActionFollowsTheModelNotItsLayout(t *testing.T) {
	t.Parallel()
	base := identityActionGraph(t, closedActionSrc)
	spaced := identityActionGraph(t, "// a comment above\n\n"+closedActionSrc)
	changed := identityActionGraph(t, `action Brew {
		attribute x : Integer = 0;
		first start;
		action grind;
		if x > 3 { action a1; }
		assign x := 2;
		first start then grind;
		first grind then done;
	}
`)
	if !bytes.Equal(closedFormOf(t, base.Closed), closedFormOf(t, spaced.Closed)) {
		t.Error("a comment and a blank line changed the form")
	}
	baseID, err := base.GraphID()
	if err != nil || baseID.IsZero() {
		t.Fatalf("graph id %s: %v", baseID, err)
	}
	if spacedID, _ := spaced.GraphID(); spacedID != baseID {
		t.Errorf("a comment and a blank line changed the graph id: %s, %s", baseID, spacedID)
	}
	if changedID, _ := changed.GraphID(); changedID == baseID {
		t.Error("a changed guard kept the graph id")
	}
}

// A block's own flow is a flow of the artifact, named by the node whose body holds it.
func TestClosedActionCarriesItsBlockFlows(t *testing.T) {
	t.Parallel()
	art, err := identityActionGraph(t, closedActionSrc).Closed()
	if err != nil {
		t.Fatal(err)
	}
	if art.Kind != bir.KindAction || art.Root != 1 || len(art.Flows) < 2 {
		t.Fatalf("kind %s, root %d, %d flows; want the action and its block's flow", art.Kind, art.Root, len(art.Flows))
	}
	nested := 0
	for _, flow := range art.Flows[1:] {
		if flow.Enclosing != 0 || len(flow.Nodes) > 0 {
			nested++
		}
	}
	if nested == 0 {
		t.Errorf("no flow beside the root has a node: %+v", art.Flows)
	}
}

// A body typed by its own definition is lowered once and closes to a flow that names itself.
func TestClosedActionEndsOnARecursiveBody(t *testing.T) {
	t.Parallel()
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
	art, err := graph.Closed()
	if err != nil {
		t.Fatal(err)
	}
	if err := bir.Validate(art); err != nil {
		t.Fatal(err)
	}
	recursive := false
	for at, flow := range art.Flows {
		for _, node := range flow.Nodes {
			if sub := node.Subflow; sub != nil && sub.Deferred && int(sub.Flow) == at+1 {
				recursive = true
			}
		}
	}
	if !recursive {
		t.Errorf("no deferred body names its own flow among %d flows", len(art.Flows))
	}
}

// A fork's branches are written in region order on every lowering, whatever order its plan's map yields.
func TestClosedMachineOrdersAForksBranches(t *testing.T) {
	t.Parallel()
	const src = `package M {
		attribute def Go;
		state m {
			entry; then idle;
			state idle;
			state work parallel {
				state left { state a; }
				state mid { state c; }
				state right { state b; }
			}
			fork split;
			transition first idle accept Go then split;
			transition first split then work.left.a;
			transition first split then work.mid.c;
			transition first split then work.right.b;
		}
	}`
	var first []byte
	for range 8 {
		graph, err := resolvedStateGraph(t, src)
		if err != nil {
			t.Fatalf("lower m: %v", err)
		}
		form := closedFormOf(t, graph.Closed)
		if first == nil {
			first = form
			art, _ := bir.Decode(form)
			if art == nil || len(art.Machine.Pseudostates) != 1 || art.Machine.Pseudostates[0].Fork == nil {
				t.Fatalf("the machine's fork is not in its form:\n%s", form)
			}
			branches := art.Machine.Pseudostates[0].Fork.Branches
			if len(branches) != 3 || branches[0].Region >= branches[1].Region || branches[1].Region >= branches[2].Region {
				t.Fatalf("fork branches %+v, want three in region order", branches)
			}
		} else if !bytes.Equal(first, form) {
			t.Fatalf("a later lowering wrote another form:\n%s\n---\n%s", first, form)
		}
	}
}

func TestClosedRefusesNoGraph(t *testing.T) {
	t.Parallel()
	var action *ActionGraph
	var machine *StateGraph
	var unclosed *UnclosedError
	if _, err := action.Closed(); !errors.As(err, &unclosed) {
		t.Errorf("no action graph: %v", err)
	}
	if _, err := machine.Closed(); !errors.As(err, &unclosed) {
		t.Errorf("no state graph: %v", err)
	}
	if art, err := new(ActionGraph).Closed(); err != nil || bir.Validate(art) != nil || len(art.Flows) != 1 {
		t.Errorf("the zero action graph: %+v, %v", art, err)
	}
	if art, err := new(StateGraph).Closed(); err != nil || bir.Validate(art) != nil || art.Machine == nil {
		t.Errorf("the zero state graph: %+v, %v", art, err)
	}
	if _, err := (&ActionGraph{draft: &flowDraft{}}).Closed(); !errors.As(err, &unclosed) {
		t.Errorf("an action graph still being lowered: %v", err)
	}
	if _, err := (&StateGraph{draft: &machineDraft{}}).Closed(); !errors.As(err, &unclosed) {
		t.Errorf("a state graph still being lowered: %v", err)
	}
	if id, err := machine.GraphID(); err == nil || !id.IsZero() {
		t.Errorf("graph id of no state graph: %s, %v", id, err)
	}
}
