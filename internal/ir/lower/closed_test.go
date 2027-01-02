package lower

import (
	"bytes"
	"errors"
	"strings"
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

// The call a node performs and its arguments are in the form: another argument is another graph.
func TestClosedActionCarriesWhatANodePerforms(t *testing.T) {
	t.Parallel()
	const model = `
		action def Scale { in a : Integer; in b : Integer; }
		action def Bump;
		action def A {
			action scaled = Scale(3, %s);
			perform Bump;
			action typed : Bump;
			first scaled then checked;
			assert constraint checked : Holds;
		}
		constraint def Holds { true }
	`
	closedA := func(arg string) (*bir.Artifact, []byte) {
		decl, scope, _ := inheritedActionDecl(t, strings.Replace(model, "%s", arg, 1), "A")
		graph, err := ToActionGraph(decl, scope)
		if err != nil {
			t.Fatalf("lower A: %v", err)
		}
		art, err := graph.Closed()
		if err != nil {
			t.Fatal(err)
		}
		return art, closedFormOf(t, graph.Closed)
	}
	art, four := closedA("4")
	_, five := closedA("5")
	if bytes.Equal(four, five) {
		t.Error("a changed argument left the form alone")
	}
	calls := map[string]*bir.Call{}
	for _, node := range art.Flows[art.Root-1].Nodes {
		if node.Call != nil {
			calls[node.Origin.Name] = node.Call
		}
	}
	asserted := false
	for _, node := range art.Flows[art.Root-1].Nodes {
		asserted = asserted || node.Origin.Name == "checked"
	}
	if _, called := calls["checked"]; called || !asserted {
		t.Errorf("the asserted constraint is a node (%t) performing %+v, want a node performing nothing", asserted, calls["checked"])
	}
	scaled, bump, typed := calls["scaled"], calls["Bump"], calls["typed"]
	if scaled == nil || scaled.Target != "Scale" || scaled.Invoke == nil || scaled.Referenced {
		t.Errorf("scaled performs %+v, want the call Scale(3, 4)", scaled)
	}
	if bump == nil || bump.Target != "Bump" || !bump.Referenced || bump.Invoke != nil {
		t.Errorf("perform Bump performs %+v, want a reference to Bump", bump)
	}
	if typed == nil || typed.Target != "Bump" || typed.Referenced {
		t.Errorf("typed performs %+v, want its type Bump", typed)
	}
}

// A machine's form keeps the action a perform effect names and numbers its trigger
// groups, so a blank line above a trigger no rendering keys leaves the form alone.
func TestClosedMachineKeepsPerformsAndGroupsWithoutSpans(t *testing.T) {
	t.Parallel()
	const model = `package M {
		action def Bump;
		attribute def Go;
		part pulse { attribute ready : Boolean; }
		state m {
			entry; then idle;
			state idle;
			state busy;
%s			transition first idle accept when pulse#(1).ready do perform Bump then busy;
			transition first idle accept Go then busy;
			transition first busy accept Go then idle;
		}
	}`
	closedM := func(gap string) (*bir.Artifact, []byte) {
		graph, err := resolvedStateGraph(t, strings.Replace(model, "%s", gap, 1))
		if err != nil {
			t.Fatalf("lower m: %v", err)
		}
		art, err := graph.Closed()
		if err != nil {
			t.Fatal(err)
		}
		return art, closedFormOf(t, graph.Closed)
	}
	art, tight := closedM("")
	_, spaced := closedM("\n\n")
	if !bytes.Equal(tight, spaced) {
		t.Errorf("a blank line above a trigger changed the form:\n%s\n---\n%s", tight, spaced)
	}
	transitions := art.Machine.Transitions
	if len(transitions) != 3 {
		t.Fatalf("%d transitions, want 3", len(transitions))
	}
	if g := [3]uint32{transitions[0].Group, transitions[1].Group, transitions[2].Group}; g != [3]uint32{1, 2, 2} {
		t.Errorf("trigger groups %v, want the change trigger apart and the two accepts of Go together", g)
	}
	var performs *bir.Call
	for _, behavior := range transitions[0].Effect {
		for _, stmt := range behavior.Body {
			if stmt.Kind == bir.StmtEffect && stmt.Call != nil {
				performs = stmt.Call
			}
		}
	}
	if performs == nil || performs.Target != "Bump" {
		t.Errorf("the effect performs %+v, want Bump", performs)
	}
}

// A succession a succession flow states names that flow among those leaving its source.
func TestClosedSuccessionNamesTheFlowItCarries(t *testing.T) {
	t.Parallel()
	art, err := identityActionGraph(t, `action Relay {
		action make { out a : Integer = 1; out b : Integer = 2; }
		action take { in a : Integer; in b : Integer; }
		first start then make;
		flow make.a to take.a;
		succession flow make.b to take.b;
		first take then done;
	}
`).Closed()
	if err != nil {
		t.Fatal(err)
	}
	if err := bir.Validate(art); err != nil {
		t.Fatal(err)
	}
	carried := 0
	for _, node := range art.Flows[art.Root-1].Nodes {
		for _, edge := range node.Edges {
			if !edge.Carries {
				if edge.Flow != 0 {
					t.Errorf("a succession that carries nothing names flow %d", edge.Flow)
				}
				continue
			}
			carried++
			if edge.Flow == 0 || int(edge.Flow) > len(node.Flows) {
				t.Fatalf("carrying succession names flow %d of %d", edge.Flow, len(node.Flows))
			}
			if flow := node.Flows[edge.Flow-1]; flow.Kind != "succession" || flow.TargetPin != "b" || flow.Target != edge.Target {
				t.Errorf("carrying succession names %+v, want the succession flow to take.b", flow)
			}
		}
	}
	if carried != 1 {
		t.Errorf("%d carrying successions, want 1", carried)
	}
}

// A start lists the expression of its object in the flow's own table, beside the start
// expression; a start naming no object adds none. The form gains no member.
func TestClosedStartListsItsObject(t *testing.T) {
	t.Parallel()
	closedStart := func(perform string) (*bir.Artifact, bir.Statement) {
		decl, scope, _ := inheritedActionDecl(t, `
			part def Runner { action beh; }
			action def A { action kick { in target : Runner; `+perform+` } }
		`, "A")
		graph, err := ToActionGraph(decl, scope)
		if err != nil {
			t.Fatalf("lower A: %v", err)
		}
		art, err := graph.Closed()
		if err != nil {
			t.Fatal(err)
		}
		body := art.Flows[art.Root-1].Nodes[0].Body
		if len(body) != 1 || body[0].Effect != "start" || body[0].Started == nil || body[0].TargetExpr == nil {
			t.Fatalf("kick = %+v, want one start effect with its behavior and its expression", body)
		}
		return art, body[0]
	}
	objects := func(art *bir.Artifact, start bir.Statement) int {
		n := 0
		for _, expr := range art.Expressions[start.TargetExpr.Table-1] {
			if expr.Kind == "ref" && expr.Ref != nil && expr.Ref.Name == "target" {
				n++
			}
		}
		return n
	}
	// One reference is the operand of the start expression, the other the object started on.
	if art, start := closedStart("perform target.beh.start;"); objects(art, start) != 2 {
		t.Errorf("the flow's table lists target %d times, want 2:\n%s", objects(art, start), closedFormOf(t, func() (*bir.Artifact, error) { return art, nil }))
	}
	if art, start := closedStart("perform beh.start;"); objects(art, start) != 0 || len(art.Expressions[start.TargetExpr.Table-1]) != 2 {
		t.Errorf("a start naming no object lists %+v, want its start expression alone", art.Expressions[start.TargetExpr.Table-1])
	}
}
