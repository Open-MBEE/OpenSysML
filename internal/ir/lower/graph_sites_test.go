package lower

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

const sitesSource = `
	action run {
		action def Work { }
		attribute n = 1;
		first start;
		then fork f;
		then action grind : Work;
		then action wait accept after n;
		then join j;
		then action choose { if n > 0 { perform Work; } else { assign n := 2; } }
		then done;
		first f then j;
		bind grind.out1 = choose.in1;
	}
`

// TestSiteOfNamesTheNodesOfAFlow pins what an export calls each node of a flow
// and where, by id.
func TestSiteOfNamesTheNodesOfAFlow(t *testing.T) {
	graph := identityActionGraph(t, sitesSource)
	want := []Site{
		{Kind: "start", Name: "start"},
		{Kind: "fork", Name: "f"},
		{Kind: "action usage", Name: "grind"},
		{Kind: "action usage", Name: "wait"},
		{Kind: "join", Name: "j"},
		{Kind: "action usage", Name: "choose"},
		{Kind: "end", Name: "done"},
	}
	ids := graph.NodeIDs()
	if len(ids) != len(want) {
		t.Fatalf("the flow has %d nodes, want %d", len(ids), len(want))
	}
	for i, id := range ids {
		site, ok := graph.SiteOf(id)
		want[i].Span = graph.Origins[id].Span
		if !ok || site != want[i] || site.Span.Len == 0 {
			t.Errorf("SiteOf(%d) = %+v, %v; want %+v", id, site, ok, want[i])
		}
	}
	if site, ok := graph.SiteOf(0); ok || site != (Site{}) {
		t.Errorf("SiteOf(0) = %+v, %v; want no site", site, ok)
	}
}

// TestFlowRecordsSayWhereTheyWereWritten pins the extents of the successions,
// bindings and statements of a flow, and that what was not written has none.
func TestFlowRecordsSayWhereTheyWereWritten(t *testing.T) {
	graph := identityActionGraph(t, sitesSource)
	named := map[string]program.NodeID{}
	for _, id := range graph.NodeIDs() {
		named[graph.Origins[id].Name] = id
	}
	if edges := graph.EdgesOf(named["f"]); len(edges) != 2 {
		t.Fatalf("the fork has %d successions, want 2", len(edges))
	} else {
		for _, edge := range edges {
			if at := edge.At(); !at.Written || at.Span.Len == 0 {
				t.Errorf("succession out of f: At = %+v, want its declaration", at)
			}
			if gate := edge.GateAt(); gate != (Extent{}) {
				t.Errorf("succession out of f: GateAt = %+v, want none", gate)
			}
		}
	}
	if len(graph.Bindings) != 2 {
		t.Fatalf("the flow has %d bindings, want 2", len(graph.Bindings))
	}
	for _, b := range graph.Bindings {
		at, other := b.Origin.Span, b.OtherAt()
		if b.Origin.Kind != "binding" || !other.Written || other.Span.Offset < at.Offset || other.Span.Offset+other.Span.Len > at.Offset+at.Len {
			t.Errorf("binding: Origin = %+v, OtherAt = %+v; want the other end within the declaration", b.Origin, other)
		}
		if b.PathNames() != nil || b.OtherPathNames() != nil {
			t.Errorf("binding: paths %v, %v; want none", b.PathNames(), b.OtherPathNames())
		}
	}
	body := graph.BodyOf(named["choose"])
	if len(body) != 1 {
		t.Fatalf("choose has %d statements, want 1", len(body))
	}
	branch, ok := body[0].(If)
	if !ok {
		t.Fatalf("choose states %T, want an If", body[0])
	}
	whole := StatementAt(branch)
	if !whole.Written || whole.Span.Len == 0 {
		t.Errorf("StatementAt(if) = %+v, want its place", whole)
	}
	for _, s := range append(append([]Statement{}, branch.Then.Statements...), branch.Else.Statements...) {
		at := StatementAt(s)
		if !at.Written || at.Span.Offset <= whole.Span.Offset || at.Span.Offset+at.Span.Len > whole.Span.Offset+whole.Span.Len {
			t.Errorf("StatementAt(%T) = %+v, want a place within the if at %+v", s, at, whole)
		}
	}
	if at := StatementAt(Assign{}); at != (Extent{}) {
		t.Errorf("StatementAt of a statement lowering supplied = %+v, want none", at)
	}
}

// TestPerformedByResolvesWhatANodePerforms pins the behaviors a typed node and a
// `perform` of a block name, and that a node naming none has none.
func TestPerformedByResolvesWhatANodePerforms(t *testing.T) {
	graph := identityActionGraph(t, sitesSource)
	for _, id := range graph.NodeIDs() {
		var got []string
		for _, sym := range graph.PerformedBy(id, graph.Resolver(), graph.Scope) {
			got = append(got, symbols.FQNOf(sym))
		}
		var want []string
		if graph.Origins[id].Name == "grind" {
			want = []string{"run::Work"}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s performs %v, want %v", graph.Origins[id].Name, got, want)
		}
	}
	var members []FlowNode
	for _, id := range graph.NodeIDs() {
		members = append(members, graph.BlockNodesOf(id)...)
	}
	if len(members) != 1 {
		t.Fatalf("the blocks of the flow declare %d nodes, want the perform alone", len(members))
	}
	block, id := members[0].Graph, members[0].ID
	if site, ok := block.SiteOf(id); !ok || site.Kind != "action usage" || site.Name != "Work" {
		t.Errorf("the block's node: SiteOf = %+v, %v; want the usage performing Work", site, ok)
	}
	for what, got := range map[string][]*symbols.Symbol{
		"node":   block.PerformedBy(id, graph.Resolver(), graph.Scope),
		"effect": Effect{Kind: EffectPerform, Node: block.Provenance.Node(id)}.Performed(graph.Resolver(), graph.Scope),
	} {
		if len(got) != 1 || symbols.FQNOf(got[0]) != "run::Work" {
			t.Errorf("the perform as a %s names %v, want run::Work", what, got)
		}
	}
}

// TestTriggerWrittenDescribesATimer pins the trigger of a timed accept and the
// nodes a footprint converges on, by id.
func TestTriggerWrittenDescribesATimer(t *testing.T) {
	graph := identityActionGraph(t, sitesSource)
	named := map[string]program.NodeID{}
	for _, id := range graph.NodeIDs() {
		named[graph.Origins[id].Name] = id
	}
	accept, ok := graph.AcceptOf(named["wait"])
	if !ok {
		t.Fatal("wait is not an accept")
	}
	trigger, ok := accept.TriggerWritten()
	if !ok || trigger.Kind != "time" || trigger.Absolute || !trigger.Expr.Written || trigger.Expr.Span.Len != 1 {
		t.Errorf("TriggerWritten = %+v, %v; want a relative timer over n", trigger, ok)
	}
	if trigger.Expr.Span.Offset <= trigger.Span.Offset || accept.SignalName() != "" || accept.SubsetsAt() != (Extent{}) {
		t.Errorf("trigger %+v, signal %q, subsets %+v", trigger, accept.SignalName(), accept.SubsetsAt())
	}
	if _, ok := (Accept{}).TriggerWritten(); ok {
		t.Error("an accept stating no trigger has one")
	}
	fp, ok := graph.FootprintOf(named["f"])
	if !ok || !reflect.DeepEqual(graph.ControlIDs(fp), []program.NodeID{named["j"]}) {
		t.Errorf("the fork converges on %v, %v; want the join %d", graph.ControlIDs(fp), ok, named["j"])
	}
	if join := (FlowNode{Graph: graph, ID: named["j"]}); !reflect.DeepEqual(fp.Control, []FlowNode{join}) || !join.Named() || (FlowNode{}).Named() {
		t.Errorf("the fork converges on %v, want the join by its id in the flow", fp.Control)
	}
	// The same join lowered into another flow is another flow's: neither names the other's.
	again := identityActionGraph(t, sitesSource)
	other, _ := again.FootprintOf(named["f"])
	if fp.Dependent(other) || !fp.Dependent(fp) {
		t.Error("arrivals at the joins of two flows converge, or two at one join do not")
	}
	if ids := again.ControlIDs(fp); !reflect.DeepEqual(ids, []program.NodeID{0}) {
		t.Errorf("another flow names the join %v, want no node of its own", ids)
	}
	if _, ok := graph.FootprintOf(0); ok {
		t.Error("no node has a footprint")
	}
}

// TestTriggerWrittenNamesWhatAnAcceptSubsets pins the event an accept subsets as
// it was written, a feature chain with every segment.
func TestTriggerWrittenNamesWhatAnAcceptSubsets(t *testing.T) {
	graph, err := ToStateGraph(stateDefinitionIn(t, `
		state def Machine {
			part fall { ref touchdown; ref 'touch::d'; }
			ref alert;
			entry; then idle;
			state idle;
			state falling;
			state landed;
			state rooted;
			state quoted;
			transition first idle accept :> alert then falling;
			transition first falling accept :> fall.touchdown then landed;
			transition first landed accept :> $::P::fall.touchdown then rooted;
			transition first rooted accept :> fall.'touch::d' then quoted;
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	want := map[string]string{"idle": "alert", "falling": "fall.touchdown",
		"landed": "$::P::fall.touchdown", "rooted": "fall.'touch::d'"}
	for _, id := range graph.StateIDs() {
		name := graph.Origins[id].Name
		subset, ok := want[name]
		if !ok {
			continue
		}
		for _, trans := range graph.TransitionsOf(program.StateVertex(id)) {
			trigger, ok := trans.TriggerWritten()
			if !ok || trigger.Kind != "accept" || !trigger.Subsetting || trigger.Subset != subset {
				t.Errorf("TriggerWritten out of %s = %+v, %v; want an accept subsetting %s", name, trigger, ok, subset)
			}
			if trans.SignalType.Written() || trans.subsets == nil || graph.Exprs.Entry(trans.SubsetsID).Tree != trans.subsets {
				t.Errorf("out of %s the subsetted event %d is not what the trigger states in the machine's table", name, trans.SubsetsID)
			}
			// Only an event named by a chain has a holder: what the chain is written on.
			holder := ""
			if trans.SubsetsHolderID != 0 {
				holder = FeaturePath(graph.Exprs.Entry(trans.SubsetsHolderID).Tree)
			}
			if wantHolder := map[string]string{"falling": "fall", "landed": "P.fall", "rooted": "fall"}[name]; holder != wantHolder {
				t.Errorf("out of %s the subsetted event is held by %q, want %q", name, holder, wantHolder)
			}
			delete(want, name)
		}
	}
	if len(want) != 0 {
		t.Errorf("no transition was checked out of %v", want)
	}
}

// TestAwaitsStatesTheKindOfEventATriggerIs pins the kind, trace name and description a
// transition and an accept carry of the event they wait for.
func TestAwaitsStatesTheKindOfEventATriggerIs(t *testing.T) {
	graph, err := ToStateGraph(stateDefinitionIn(t, `
		state def Machine {
			attribute delay; attribute hot; attribute def Ping;
			entry; then a;
			state a; state b; state c; state d; state e; state f; state g;
			transition first a accept Ping then b;
			transition first b accept after delay then c;
			transition first c accept at delay then d;
			transition first d accept when hot then e;
			transition first e accept after 5 then f;
			transition first f then g;
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	want := map[string]Awaited{
		"a": {TriggerAccept, "accept Ping", "accept Ping"},
		"b": {TriggerAfter, "time", "accept after delay"},
		"c": {TriggerAt, "time", "accept at delay"},
		"d": {TriggerChange, "change", "accept when hot"},
		"e": {TriggerAfter, "time", "accept after"},
		"f": {},
	}
	for _, id := range graph.StateIDs() {
		name := graph.Origins[id].Name
		for _, trans := range graph.TransitionsOf(program.StateVertex(id)) {
			if trans.Awaits != want[name] || (trans.trigger == nil) != (trans.Awaits.Kind == TriggerNone) {
				t.Errorf("out of %s the transition awaits %+v, want %+v", name, trans.Awaits, want[name])
			}
			if typed := name == "a"; typed != trans.SignalType.Written() || typed && trans.SignalType.Text() != "Ping" || trans.SubsetsID != 0 {
				t.Errorf("out of %s the transition takes its occurrence by %v, subsetting %d", name, trans.SignalType, trans.SubsetsID)
			}
			stated := triggerExpr(trans.trigger)
			if (stated == nil) != (trans.TriggerExprID == 0) || stated != nil && graph.Exprs.Entry(trans.TriggerExprID).Tree != stated {
				t.Errorf("out of %s the trigger's expression %d is not what it states in the machine's table", name, trans.TriggerExprID)
			}
			delete(want, name)
		}
	}
	if len(want) != 0 {
		t.Errorf("no transition was checked out of %v", want)
	}
	if !TriggerAfter.Timed() || !TriggerAt.Timed() || TriggerChange.Timed() || TriggerNone.Timed() {
		t.Error("Timed is of the two clock triggers alone")
	}
	flow := identityActionGraph(t, sitesSource)
	for _, id := range flow.NodeIDs() {
		if accept, ok := flow.AcceptOf(id); ok && flow.Origins[id].Name == "wait" {
			if accept.Awaits != (Awaited{TriggerAfter, "time", "accept after n"}) {
				t.Errorf("the timed accept awaits %+v", accept.Awaits)
			}
			if stated := triggerExpr(accept.trigger); stated == nil || flow.Exprs.Entry(accept.TriggerExprID).Tree != stated {
				t.Errorf("the timed accept's expression %d is not its delay in the flow's table", accept.TriggerExprID)
			}
			return
		}
	}
	t.Error("the flow has no timed accept wait")
}

// TestStateTriggerRecordsWhatACallTriggerNames pins the operation and the arguments a
// transition carries of a call trigger, an unnamed one taking any operation.
func TestStateTriggerRecordsWhatACallTriggerNames(t *testing.T) {
	named := &Transition{}
	named.stateTrigger(&ast.CallEvent{
		Operation:  &ast.QualifiedName{Parts: []ast.NameSegment{{Text: "Door"}, {Text: "open"}}},
		Parameters: []ast.NameSegment{{Text: "angle"}, {Text: "speed"}},
	})
	if named.Awaits.Kind != TriggerCall || named.Operation != "open" || !reflect.DeepEqual(named.Parameters, []string{"angle", "speed"}) {
		t.Errorf("the call trigger names %q taking %v as a %v", named.Operation, named.Parameters, named.Awaits.Kind)
	}
	if !reflect.DeepEqual(named.Accepted, named.Parameters) || named.SignalType.Written() || named.subsets != nil {
		t.Errorf("the call trigger binds %v, typed %v", named.Accepted, named.SignalType)
	}
	any := &Transition{}
	any.stateTrigger(&ast.CallEvent{})
	if any.Awaits.Kind != TriggerCall || any.Operation != "" || any.Parameters != nil {
		t.Errorf("the unnamed call trigger names %q taking %v", any.Operation, any.Parameters)
	}
}

// TestVertexSiteNamesTheVerticesOfAMachine pins what an export calls the states,
// pseudostates and regions of a machine, by id.
func TestVertexSiteNamesTheVerticesOfAMachine(t *testing.T) {
	graph := identityStateGraph(t)
	for _, id := range graph.StateIDs() {
		site, ok := graph.VertexSite(program.StateVertex(id))
		origin := graph.Origins[id]
		if !ok || site != (Site{Kind: "state", Name: origin.Name, Span: origin.Span}) {
			t.Errorf("state %d: VertexSite = %+v, %v; want %s", id, site, ok, origin.Name)
		}
		if graph.StateScope(id) == nil {
			t.Errorf("state %s owns no scope", origin.Name)
		}
	}
	machine, ok := graph.VertexSite(program.StateVertex(graph.MachineID()))
	if !ok || machine.Kind != "state" || machine.Name != "Machine" {
		t.Errorf("machine: VertexSite = %+v, %v", machine, ok)
	}
	pseudo := graph.PseudoIDs()
	if len(pseudo) != 1 {
		t.Fatalf("the machine has %d pseudostates, want 1", len(pseudo))
	}
	fork := program.PseudoVertex(pseudo[0])
	if site, ok := graph.VertexSite(fork); !ok || site.Kind != "pseudostate fork" || site.Name != "split" || site.Span != graph.PseudoOrigins[pseudo[0]].Span {
		t.Errorf("fork: VertexSite = %+v, %v", site, ok)
	}
	for _, trans := range graph.TransitionsOf(fork) {
		if at := trans.At(); !at.Written || at.Span.Len == 0 {
			t.Errorf("transition out of the fork: At = %+v", at)
		}
		if _, ok := trans.TriggerWritten(); ok {
			t.Error("a completion transition has a trigger")
		}
	}
	composite := graph.CompositeIDs()
	if len(composite) != 1 || graph.Origins[composite[0]].Name != "work" {
		t.Fatalf("CompositeIDs = %v, want work alone", composite)
	}
	for i, id := range graph.RegionsOf(composite[0]) {
		site, ok := graph.RegionSite(id)
		if !ok || site.Kind != "region" || site.Name != []string{"left", "right"}[i] || site.Span != graph.RegionOrigins[id].Span {
			t.Errorf("region %d: RegionSite = %+v, %v", id, site, ok)
		}
	}
	if _, ok := graph.VertexSite(program.VertexRef{}); ok {
		t.Error("no vertex has a site")
	}
	if _, ok := graph.RegionSite(0); ok {
		t.Error("no region has a site")
	}
}

// TestValuedIsTheExpressionADeclarationIsValuedBy pins the value of a valued
// declaration and that an unvalued one, or no declaration, has none.
func TestValuedIsTheExpressionADeclarationIsValuedBy(t *testing.T) {
	graph := identityActionGraph(t, sitesSource)
	n, ok := graph.Scope.LookupLocal("n")
	if !ok {
		t.Fatal("the flow declares no n")
	}
	value := Valued(n)
	if at := value.Extent(); value == nil || !at.Written || at.Span.Len != 1 || at.Span != value.Origin.Span {
		t.Fatalf("Valued(n) = %+v at %+v, want the literal 1", value, at)
	}
	if decl := Declared(n).Extent(); !decl.Written || decl.Span.Offset >= value.Origin.Span.Offset {
		t.Errorf("Declared(n) at %+v, want the declaration around its value", decl)
	}
	work, ok := graph.Scope.LookupLocal("Work")
	if !ok {
		t.Fatal("the flow declares no Work")
	}
	if Valued(work) != nil || Valued(nil) != nil {
		t.Error("an unvalued declaration has a value")
	}
	if at := (*ExprEntry)(nil).Extent(); at != (Extent{}) {
		t.Errorf("no expression is written at %+v", at)
	}
}

// TestTriggerWrittenNamesTheEventByFeaturePath pins the dotted path of what an
// accept subsets, and that a transition answers for whether it states a guard.
func TestTriggerWrittenNamesTheEventByFeaturePath(t *testing.T) {
	graph, err := ToStateGraph(stateDefinitionIn(t, `
		state def Machine {
			part fall { ref touchdown; }
			ref alert;
			attribute armed : ScalarValues::Boolean;
			item def Go;
			entry; then idle;
			state idle;
			state falling;
			state landed;
			state done;
			transition first idle accept :> alert if armed then falling;
			transition first falling accept :> fall.touchdown then landed;
			transition first landed accept Go then done;
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	type fact struct {
		event   string
		guarded bool
	}
	want := map[string]fact{"idle": {"alert", true}, "falling": {"fall.touchdown", false}, "landed": {"", false}}
	for _, id := range graph.StateIDs() {
		name := graph.Origins[id].Name
		expect, ok := want[name]
		if !ok {
			continue
		}
		for _, trans := range graph.TransitionsOf(program.StateVertex(id)) {
			trigger, _ := trans.TriggerWritten()
			if got := (fact{trigger.Event, trans.Guarded()}); got != expect {
				t.Errorf("out of %s: %+v, want %+v", name, got, expect)
			}
			delete(want, name)
		}
	}
	if len(want) != 0 {
		t.Errorf("no transition was checked out of %v", want)
	}
}
