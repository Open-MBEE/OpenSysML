package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// TestGraphQuestionsAnswerByID pins what the id-addressed questions answer for each
// way a node is written: its form, its step, its trace label and whether it performs another action.
func TestGraphQuestionsAnswerByID(t *testing.T) {
	graph := actionGraphOf(t, `action outer {
		first start;
		action work;
		action call : Other;
		fork split;
		join gather;
		merge again;
		decide pick;
		assign x := 1;
		done;
		succession first start then work;
		succession first work then call;
	}`)
	type answer struct {
		form    NodeForm
		step    NodeStep
		invokes bool
	}
	want := map[string]answer{
		"start":  {FormInitial, StepInitial, false},
		"work":   {FormUsage, StepNested, false},
		"call":   {FormUsage, StepNested, true},
		"split":  {FormFork, StepFork, false},
		"gather": {FormJoin, StepJoin, false},
		"again":  {FormMerge, StepMerge, false},
		"pick":   {FormDecision, StepDecision, false},
		"done":   {FormFinal, StepFinal, false},
	}
	seen := map[string]bool{}
	assigns := 0
	for _, id := range graph.NodeIDs() {
		if id == 0 {
			t.Fatalf("a node has no id")
		}
		label := graph.TraceLabel(id)
		if graph.FormOf(id) == FormAssign {
			assigns++
			if graph.StepOf(id) != StepStatement {
				t.Errorf("an assignment's step is %d, want a statement's", graph.StepOf(id))
			}
			continue
		}
		w, ok := want[label]
		if !ok {
			t.Errorf("unexpected node %q (%s)", label, graph.FormName(id))
			continue
		}
		seen[label] = true
		if name := graph.NodeName(id); name != label {
			t.Errorf("%s: named %q", label, name)
		}
		if got := (answer{graph.FormOf(id), graph.StepOf(id), graph.Invokes(id)}); got != w {
			t.Errorf("%s: %+v, want %+v", label, got, w)
		}
	}
	if len(seen) != len(want) || assigns != 1 {
		t.Errorf("saw %v and %d assignments, want every one of %d and 1", seen, assigns, len(want))
	}
	if got := graph.TraceLabel(graph.InitialID()); got != "start" {
		t.Errorf("initial node is labelled %q", got)
	}
	var none program.NodeID
	if graph.FormOf(none) != FormOther || graph.Invokes(none) || graph.TraceLabel(none) != "nil" || graph.ExpressionOf(none) != 0 {
		t.Errorf("the zero id answers for a node")
	}
	if graph.NodeName(none) != "" || graph.NodeName(program.NodeID(len(graph.Origins))) != "" {
		t.Errorf("an id of no node has a name")
	}
	if graph.StepOf(none) != StepRefused || graph.StepRefusal(none) != "unsupported node type: <nil>" {
		t.Errorf("the zero id has step %d, refused as %q", graph.StepOf(none), graph.StepRefusal(none))
	}
}

// TestRecordQuestions pins the questions the lowered records answer about how they were written.
func TestRecordQuestions(t *testing.T) {
	graph := actionGraphOf(t, `action outer {
		first start;
		action work {
			while true { assign x := 1; }
			loop { assign y.z := 2; } until false;
			for i in (1, 2) { send S() to p; }
		}
		succession flow start.a to work.b;
		succession first start then work;
	}`)
	var loops []Loop
	var assigns []Assign
	var sends []Send
	var walk func(stmts []Statement)
	walk = func(stmts []Statement) {
		for _, st := range stmts {
			switch s := st.(type) {
			case Loop:
				loops = append(loops, s)
				walk(s.Body.Statements)
			case Assign:
				assigns = append(assigns, s)
			case Send:
				sends = append(sends, s)
			}
		}
	}
	for _, id := range graph.NodeIDs() {
		walk(graph.BodyOf(id))
	}
	if len(loops) != 3 || len(assigns) != 2 || len(sends) != 1 {
		t.Fatalf("lowered %d loops, %d assignments, %d sends", len(loops), len(assigns), len(sends))
	}
	for i, want := range []struct {
		word      string
		forLoop   bool
		postTests bool
	}{{"while", false, false}, {"loop", false, true}, {"for", true, false}} {
		l := loops[i]
		if l.Word() != want.word || l.For() != want.forLoop || l.PostTested() != want.postTests {
			t.Errorf("loop %d: %s for=%v post=%v, want %+v", i, l.Word(), l.For(), l.PostTested(), want)
		}
		if !l.Same(loops[i]) || l.Same(loops[(i+1)%3]) {
			t.Errorf("loop %d is not told from the next", i)
		}
	}
	if assigns[0].Chained() || !assigns[1].Chained() {
		t.Errorf("chained: %v %v, want only the second", assigns[0].Chained(), assigns[1].Chained())
	}
	if got := sends[0].Signal(); got != "S" {
		t.Errorf("send signals %q, want S", got)
	}
	var flows []ObjectFlow
	for _, id := range graph.NodeIDs() {
		flows = append(flows, graph.FlowsOf(id)...)
	}
	if len(flows) != 1 {
		t.Fatalf("lowered %d flows, want 1", len(flows))
	}
	flow := flows[0]
	if span, ok := flow.Written(); !ok || span != flow.decl.Span() || flow.Gated() {
		t.Errorf("flow: written %v %v gated %v", span, ok, flow.Gated())
	}
	if _, ok := (ObjectFlow{}).Written(); ok || (ObjectFlow{}).Gated() {
		t.Errorf("an undeclared flow answers as written or gated")
	}
	carrying := 0
	for _, id := range graph.NodeIDs() {
		for _, edge := range graph.EdgesOf(id) {
			if edge.Carrying(flow) {
				carrying++
			}
			if edge.CountsTarget() {
				t.Errorf("an edge stating no multiplicity counts its target")
			}
		}
	}
	if carrying != 1 {
		t.Errorf("%d edges carry the flow, want 1", carrying)
	}
}

// TestSuccessionIDsNameWhatItWasLoweredFrom pins that a succession's ids say all its
// handles do: its ends by node id, its guard and the scope it reads in by expression id.
func TestSuccessionIDsNameWhatItWasLoweredFrom(t *testing.T) {
	graph := actionGraphOf(t, `action outer {
		attribute level : Integer = 1;
		first start;
		then decide pick;
			if level > 0 then work;
			else rest;
		action work;
		action rest;
		first work then done;
		first rest then done;
	}`)
	guarded, edges := 0, 0
	for _, id := range graph.NodeIDs() {
		for _, edge := range graph.EdgesOf(id) {
			edges++
			if edge.SourceID != id || graph.Provenance.Node(edge.SourceID) != edge.source || graph.Provenance.Node(edge.TargetID) != edge.target {
				t.Errorf("succession %d -> %d under %d does not name its ends", edge.SourceID, edge.TargetID, id)
			}
			if edge.Guarded() != (edge.GuardID != 0) {
				t.Errorf("succession %d -> %d: guarded %t with guard id %d", edge.SourceID, edge.TargetID, edge.Guarded(), edge.GuardID)
			}
			if !edge.Guarded() {
				continue
			}
			guarded++
			if entry := graph.Exprs.Entry(edge.GuardID); entry == nil || entry.Tree != edge.guard || entry.Scope != graph.DeclScope(edge.decl) {
				t.Errorf("succession %d -> %d: guard id %d is not its guard in its scope", edge.SourceID, edge.TargetID, edge.GuardID)
			}
		}
	}
	if guarded != 1 || edges < 5 {
		t.Fatalf("%d guarded of %d successions, want 1 of at least 5", guarded, edges)
	}
}

// TestTransitionIDsNameWhatItWasLoweredFrom pins that the ids of a transition and of an
// entry transition say all their handles do: ends and owner by id, guard by expression id.
func TestTransitionIDsNameWhatItWasLoweredFrom(t *testing.T) {
	graph := stateGraphOf(t, `state def Machine {
		attribute level : Integer = 1;
		entry; then idle;
		state idle;
		state busy {
			entry action boot;
			transition boot if level > 1 then first;
			transition boot then second;
			state first;
			state second;
			transition first first if level > 2 then second;
		}
		transition first idle if level > 0 then pick;
		junction pick;
		transition first pick if level > 3 then busy;
		transition first pick then stop;
		action stop terminate;
	}`, "Machine")
	guarded := 0
	for _, trans := range graph.TransitionList() {
		if graph.VertexDecl(trans.SourceRef) != trans.source || graph.VertexDecl(trans.TargetRef) != trans.target {
			t.Errorf("transition %v -> %v does not name its ends", trans.SourceRef, trans.TargetRef)
		}
		if (trans.owner != nil) != (trans.OwnerID != 0) || graph.Provenance.State(trans.OwnerID) != trans.owner {
			t.Errorf("transition %v -> %v: owner id %d does not name its owner", trans.SourceRef, trans.TargetRef, trans.OwnerID)
		}
		if !trans.Guarded() {
			if trans.GuardID != 0 {
				t.Errorf("transition %v -> %v states no guard and has guard id %d", trans.SourceRef, trans.TargetRef, trans.GuardID)
			}
			continue
		}
		guarded++
		if entry := graph.Exprs.Entry(trans.GuardID); trans.GuardID == 0 || entry == nil || entry.Tree != trans.guard {
			t.Errorf("transition %v -> %v: guard id %d is not its guard", trans.SourceRef, trans.TargetRef, trans.GuardID)
		}
	}
	entries, guardedEntries := 0, 0
	for _, entry := range graph.EntryTransitionList() {
		entries++
		if graph.Provenance.State(entry.TargetID) != entry.target || graph.Provenance.Pseudostate(entry.ViaID) != entry.via {
			t.Errorf("entry transition to %d via %d does not name its ends", entry.TargetID, entry.ViaID)
		}
		if !entry.Guarded() {
			continue
		}
		guardedEntries++
		if stated := graph.Exprs.Entry(entry.GuardID); entry.GuardID == 0 || stated == nil || stated.Tree != entry.guard {
			t.Errorf("entry transition to %d: guard id %d is not its guard", entry.TargetID, entry.GuardID)
		}
	}
	if guarded != 3 || entries != 3 || guardedEntries != 1 {
		t.Fatalf("%d guarded transitions, %d entry transitions with %d guarded; want 3, 3 with 1", guarded, entries, guardedEntries)
	}
}

// TestStatementIDsNameTheExpressionsItStates pins that the ids of a statement lowered with a
// table name every expression its handles hold, and that it reports which it states.
func TestStatementIDsNameTheExpressionsItStates(t *testing.T) {
	root := parser.New(source.New("test.sysml", []byte(`calc def Sum {
		in limit : Integer;
		attribute total : Integer = limit + 1;
		if total > 0 { assign total := total - 1; }
		while total < limit { assign total := total + 1; } until total > 8;
		loop { assign total := total + 2; } until total > 10;
		for step in (1, 2) { assign total := total + step; }
		total * 2
	}`))).ParseFile()
	def := root.Members[0].(*ast.Membership).Member.(*ast.Definition)
	table := NewExprTable(nil)
	body, _ := CalcBodyWithOrder(def, def.Members, nil, nil, table)
	is := func(what string, id program.ExprID, tree ast.Node) {
		t.Helper()
		if entry := table.Entry(id); tree == nil || id == 0 || entry == nil || entry.Tree != tree {
			t.Errorf("%s: id %d is not its expression in the table", what, id)
		}
	}
	seen := map[string]int{}
	var walk func(stmts []Statement)
	walk = func(stmts []Statement) {
		for _, stmt := range stmts {
			switch s := stmt.(type) {
			case Declare:
				seen["declare"]++
				if s.Valued() {
					is("declaration", s.ValueID, s.value)
				}
			case Assign:
				seen["assign"]++
				is("assignment", s.ValueID, s.value)
			case Return:
				seen["return"]++
				if !s.Valued() {
					t.Error("the return reports no value")
				}
				is("return", s.ValueID, s.value)
			case If:
				seen["if"]++
				if !s.Conditioned() {
					t.Error("the conditional reports no condition")
				}
				is("if condition", s.ConditionID, s.condition)
				walk(s.Then.Statements)
			case Loop:
				seen[s.Word()]++
				if s.For() {
					is("collection", s.CollectionID, s.collection)
				} else {
					if !s.Conditioned() {
						t.Errorf("the %s loop reports no condition", s.Word())
					}
					is(s.Word()+" condition", s.ConditionID, s.condition)
				}
				if (s.until != nil) != (s.UntilID != 0) {
					t.Errorf("the %s loop: until id %d", s.Word(), s.UntilID)
				}
				if s.until != nil {
					is("until", s.UntilID, s.until)
				}
				walk(s.Body.Statements)
			case Block:
				walk(s.Statements)
			}
		}
	}
	walk(body)
	if seen["assign"] != 4 || seen["return"] != 1 || seen["if"] != 1 || seen["while"]+seen["loop"]+seen["until"]+seen["for"] != 3 {
		t.Fatalf("statements seen: %v", seen)
	}
}

// TestSendAndChainIDsNameTheExpressionsTheyState pins that a send's and a chained target's
// ids name the expressions their handles hold, and that a send reports the receiver it states.
func TestSendAndChainIDsNameTheExpressionsTheyState(t *testing.T) {
	graph := actionGraphOf(t, `action outer {
		part box { attribute level : Integer; part inner; }
		action work {
			send 1 to box.inner;
			send 2 via box to box.inner;
			assign box.level := 3;
		}
		first start then work;
	}`)
	is := func(what string, id program.ExprID, tree ast.Node) {
		t.Helper()
		if entry := graph.Exprs.Entry(id); tree == nil || id == 0 || entry == nil || entry.Tree != tree {
			t.Errorf("%s: id %d is not its expression in the table", what, id)
		}
	}
	sends, chains := 0, 0
	for _, id := range graph.NodeIDs() {
		for _, stmt := range graph.BodyOf(id) {
			switch s := stmt.(type) {
			case Send:
				sends++
				is("message", s.MessageID, s.message)
				if s.Addressed() != (s.targetExpr != nil) || s.Routed() != (s.receiverExpr != nil) {
					t.Errorf("send %d: addressed %t, routed %t", sends, s.Addressed(), s.Routed())
				}
				if s.Addressed() {
					is("target", s.TargetExprID, s.targetExpr)
				}
				if s.Routed() {
					is("receiver", s.ReceiverExprID, s.receiverExpr)
				}
				if !s.Addressed() && !s.Routed() {
					t.Errorf("send %d states no receiver expression", sends)
				}
			case Assign:
				if s.Chained() {
					chains++
					is("chain base", s.Chain.BaseID, s.Chain.base)
				}
			}
		}
	}
	if sends != 2 || chains != 1 {
		t.Fatalf("%d sends and %d chained assignments, want 2 and 1", sends, chains)
	}
}

// TestAttributeAndFeatureIDsNameTheValuesTheyState pins that the value id of an attribute and
// of a node's feature names the value it holds, and what giving an attribute a value changes.
func TestAttributeAndFeatureIDsNameTheValuesTheyState(t *testing.T) {
	graph := actionGraphOf(t, `action outer {
		attribute level : Integer = 1 + 2;
		attribute bare : Integer;
		action work { in amount : Integer = 4; in open : Integer; }
		first start then work;
	}`)
	if len(graph.Attributes) != 2 {
		t.Fatalf("%d attributes, want 2", len(graph.Attributes))
	}
	level, bare := graph.Attributes[0], graph.Attributes[1]
	if entry := graph.Exprs.Entry(level.ValueID); !level.Valued() || entry == nil || entry.Tree != level.value {
		t.Errorf("level: valued %t, id %d is not its value in the table", level.Valued(), level.ValueID)
	}
	if bare.Valued() || bare.ValueID != 0 {
		t.Errorf("bare: valued %t with id %d", bare.Valued(), bare.ValueID)
	}
	other := NewExprTable(nil)
	if id := level.InternedIn(other, graph.Scope); id == 0 || other.Entry(id).Tree != level.value {
		t.Errorf("level interned in another table as %d is not its value", id)
	}
	if id := bare.InternedIn(other, graph.Scope); id != 0 {
		t.Errorf("bare interned as %d, want none", id)
	}
	given := bare.WithValue(level.value, graph.Scope, true)
	if !given.Valued() || !given.Binding || given.Scope != graph.Scope || bare.Valued() {
		t.Errorf("bare given a value: valued %t, binding %t; the original valued %t", given.Valued(), given.Binding, bare.Valued())
	}
	if f := level.FeatureIn(graph.Scope); !f.Bound() || f.ValueID != level.ValueID || f.Name != "level" || f.Scope != graph.Scope {
		t.Errorf("level as a feature: bound %t, id %d, name %q", f.Bound(), f.ValueID, f.Name)
	}
	bound, open := 0, 0
	for _, id := range graph.NodeIDs() {
		for _, feature := range graph.FeaturesOf(id) {
			if !feature.Bound() {
				open++
				if feature.ValueID != 0 {
					t.Errorf("feature %s states no value but has id %d", feature.Name, feature.ValueID)
				}
				continue
			}
			bound++
			if entry := graph.Exprs.Entry(feature.ValueID); entry == nil || entry.Tree != feature.value {
				t.Errorf("feature %s: id %d is not its value in the table", feature.Name, feature.ValueID)
			}
		}
	}
	if bound != 1 || open != 1 {
		t.Fatalf("%d valued and %d unvalued features, want 1 and 1", bound, open)
	}
}

// TestTraceLabelNamesAStatementNodeByWhatItDoes pins the label of each node written
// as a statement: what it does, never the type of its syntax node.
func TestTraceLabelNamesAStatementNodeByWhatItDoes(t *testing.T) {
	graph := actionGraphOf(t, `action outer {
		assign x := 1;
		while x < 3 { assign x := x + 1; }
		if x > 2 { assign x := 0; }
		send new Ping() to target;
		terminate;
	}`)
	want := map[NodeForm]string{
		FormAssign:    "assign x",
		FormLoop:      "while",
		FormIf:        "if",
		FormSend:      "send",
		FormTerminate: "terminate",
	}
	got := map[string]bool{}
	for _, id := range graph.NodeIDs() {
		label := graph.TraceLabel(id)
		got[label] = true
		if w, ok := want[graph.FormOf(id)]; ok && label != w {
			t.Errorf("form %d is labelled %q, want %q", graph.FormOf(id), label, w)
		}
	}
	for _, label := range []string{"assign x", "while", "if", "send", "terminate"} {
		if !got[label] {
			t.Errorf("no node is labelled %q among %v", label, got)
		}
	}
}
