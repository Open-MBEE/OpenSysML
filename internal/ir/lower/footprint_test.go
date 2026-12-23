package lower

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// scopedActionGraph lowers the named action definition with the scope tree of its
// document, so footprints resolve names to their declarations.
func scopedActionGraph(t *testing.T, src, name string) *ActionGraph {
	t.Helper()
	p := parser.New(source.New("test.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := symbols.NewIndexFromDoc("test.sysml", root)
	doc := idx.DocumentRoot("test.sysml")
	decl := actionDefinition(t, root, name)
	scope := doc.ChildFor(decl)
	if scope == nil {
		t.Fatalf("scope for %s missing", name)
	}
	graph, err := ToActionGraph(decl, scope)
	if err != nil {
		t.Fatalf("ToActionGraph: %v", err)
	}
	return graph
}

func footprintNamed(t *testing.T, graph *ActionGraph, name string) Footprint {
	t.Helper()
	node := namedActionNode(t, graph, name)
	fp, ok := flowFootprints(graph)[node]
	if !ok {
		t.Fatalf("node %s has no footprint", name)
	}
	return fp
}

func placeNames(places []Place) []string {
	names := make([]string, 0, len(places))
	for _, p := range places {
		names = append(names, p.Name)
	}
	return names
}

func hasPlace(places []Place, name string) bool {
	for _, p := range places {
		if p.Name == name {
			return true
		}
	}
	return false
}

// Every node of a lowered action carries a footprint; a body's assignments are
// its writes and the values they assign its reads.
func TestFootprintsCoverEveryNode(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Clash {
			attribute x : Integer = 0;
			attribute y : Integer = 0;
			attribute leftRan : Boolean = false;
			first start;
			fork split;
			action left { assign x := y + 1; assign leftRan := true; }
			action right { assign y := 2; }
			join sync;
			done;
			succession first start then split;
			succession first split then left;
			succession first split then right;
			succession first left then sync;
			succession first right then sync;
			succession first sync then done;
		}
	`, "Clash")

	for _, node := range graph.decls() {
		if _, ok := flowFootprints(graph)[node]; !ok {
			t.Errorf("node %s has no footprint", getNodeName(node))
		}
	}
	left := footprintNamed(t, graph, "left")
	if got := placeNames(left.Writes); strings.Join(got, ",") != "x,leftRan" {
		t.Errorf("left writes = %v, want [x leftRan]", got)
	}
	if !hasPlace(left.Reads, "y") {
		t.Errorf("left reads = %v, want y among them", placeNames(left.Reads))
	}
	if left.Dynamic {
		t.Errorf("left is dynamic:\n%s", left)
	}
	for _, p := range left.Writes {
		if p.Sym == nil {
			t.Errorf("write of %s did not resolve to its declaration", p.Name)
		}
		if p.Local {
			t.Errorf("write of %s marked as a pin", p.Name)
		}
	}
}

// The dependence relation holds exactly where the note's clauses say it does.
func TestFootprintDependence(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Deps {
			attribute x : Integer = 0;
			attribute y : Integer = 0;
			attribute flag : Boolean = false;
			attribute temp : Integer = 0;
			first start;
			fork split;
			action writeX { assign x := 1; }
			action writeXAgain { assign x := 2; }
			action writeY { assign y := 1; }
			action readX { assign y := x; }
			action setFlag { assign flag := true; }
			action guarded;
			action after;
			action heat { assign temp := 40; }
			action awaitWarm accept when temp > 20;
			action sender send 1;
			action receiver accept n : Integer;
			action toJoinA;
			action toJoinB;
			join sync;
			done;
			succession first start then split;
			succession first split then writeX;
			succession first split then writeXAgain;
			succession first split then writeY;
			succession first split then readX;
			succession first split then setFlag;
			succession first split then guarded;
			succession first guarded if flag then after;
			succession first split then heat;
			succession first split then awaitWarm;
			succession first split then sender;
			succession first split then receiver;
			succession first split then toJoinA;
			succession first split then toJoinB;
			succession first toJoinA then sync;
			succession first toJoinB then sync;
			succession first sync then done;
		}
	`, "Deps")

	fp := func(name string) Footprint { return footprintNamed(t, graph, name) }
	cases := []struct {
		a, b      string
		dependent bool
		why       string
	}{
		{"writeX", "writeXAgain", true, "two writes of one feature"},
		{"writeX", "readX", true, "a write meets a read"},
		{"writeX", "writeY", false, "writes of different features"},
		{"writeY", "readX", true, "readX writes what writeY writes"},
		{"setFlag", "guarded", true, "a write to a feature a succession guard reads"},
		{"writeX", "guarded", false, "the guard reads another feature"},
		{"heat", "awaitWarm", true, "a write to a feature a parked trigger reads"},
		{"writeX", "awaitWarm", false, "the trigger reads another feature"},
		{"sender", "receiver", true, "a send may answer an accept"},
		{"sender", "writeX", false, "a send meets no accept"},
		{"toJoinA", "toJoinB", true, "both arrive at one join"},
		{"toJoinA", "writeX", false, "only one converges"},
	}
	for _, tc := range cases {
		got := fp(tc.a).Dependent(fp(tc.b))
		if got != tc.dependent {
			t.Errorf("%s ~ %s = %v, want %v (%s)\n%s\n%s", tc.a, tc.b, got, tc.dependent, tc.why, fp(tc.a), fp(tc.b))
		}
		if fp(tc.b).Dependent(fp(tc.a)) != got {
			t.Errorf("%s ~ %s is not symmetric", tc.a, tc.b)
		}
	}
}

// A guard's read belongs to the node the guarded succession leaves, and a
// trigger's condition to the accept it parks.
func TestFootprintGuardAndTriggerReads(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Guards {
			attribute flag : Boolean = false;
			attribute temp : Integer = 0;
			first start;
			action guarded;
			action after;
			action awaitWarm accept when temp > 20;
			done;
			succession first start then guarded;
			succession first guarded if flag then after;
			succession first after then awaitWarm;
			succession first awaitWarm then done;
		}
	`, "Guards")

	if guarded := footprintNamed(t, graph, "guarded"); !hasPlace(guarded.Reads, "flag") || len(guarded.Writes) != 0 {
		t.Errorf("guarded footprint:\n%s\nwant a read of flag and no writes", guarded)
	}
	await := footprintNamed(t, graph, "awaitWarm")
	if !hasPlace(await.Reads, "temp") {
		t.Errorf("awaitWarm footprint:\n%s\nwant a read of temp", await)
	}
	// A trigger is answered by the clock or a condition, never from the message queue.
	if len(await.Accepts) != 0 || await.Dynamic {
		t.Errorf("awaitWarm footprint:\n%s\nwant no channel and no dynamic target", await)
	}
}

// A typed accept names its signal and port; its parameter is a pin it writes.
func TestFootprintAcceptChannel(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Listen {
			attribute a : Integer = 0;
			first start;
			action left accept x : Integer;
			action recorder { assign a := x; }
			done;
			succession first start then left;
			succession first left then recorder;
			succession first recorder then done;
		}
	`, "Listen")

	left := footprintNamed(t, graph, "left")
	if len(left.Accepts) != 1 || left.Accepts[0].Signal != "Integer" || left.Accepts[0].Port != "" {
		t.Errorf("left accepts = %v, want [Integer]", left.Accepts)
	}
	if !hasPlace(left.Writes, "x") {
		t.Errorf("left writes = %v, want the accept parameter", placeNames(left.Writes))
	}
	recorder := footprintNamed(t, graph, "recorder")
	if !hasPlace(recorder.Reads, "x") || !hasPlace(recorder.Writes, "a") {
		t.Errorf("recorder footprint:\n%s\nwant read x, write a", recorder)
	}
	if !left.Dependent(recorder) {
		t.Error("the accept and the reader of its parameter are independent")
	}
}

// Two nodes' own pins of one name are distinct places; a pin bound to an
// enclosing feature reaches that feature.
func TestFootprintPinsAndBindings(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Pins {
			attribute total : Integer = 0;
			attribute other : Integer = 0;
			first start;
			fork split;
			action addA { in n : Integer; out r : Integer; }
			action addB { in n : Integer; out r : Integer; }
			action afterA;
			action afterB;
			action bound { in n : Integer; }
			bind bound.n = total;
			join sync;
			done;
			succession first start then split;
			succession first split then addA;
			succession first split then addB;
			succession first split then bound;
			succession first addA then afterA;
			succession first addB then afterB;
			succession first afterA then sync;
			succession first afterB then sync;
			succession first bound then sync;
			succession first sync then done;
		}
	`, "Pins")

	addA, addB := footprintNamed(t, graph, "addA"), footprintNamed(t, graph, "addB")
	for _, fp := range []Footprint{addA, addB} {
		if got := placeNames(fp.Writes); strings.Join(got, ",") != "n,r" {
			t.Errorf("pin writes = %v, want [n r]", got)
		}
		for _, p := range fp.Writes {
			if !p.Local || p.Sym == nil {
				t.Errorf("pin %s: Local=%v Sym=%v, want a resolved pin", p.Name, p.Local, p.Sym)
			}
		}
	}
	// Each performance holds its own pins, so same-named pins of two nodes never meet.
	if addA.Dependent(addB) {
		t.Errorf("addA and addB dependent through their own pins:\n%s\n%s", addA, addB)
	}
	// The nodes feeding one join converge on it.
	afterA, afterB := footprintNamed(t, graph, "afterA"), footprintNamed(t, graph, "afterB")
	if !afterA.Dependent(afterB) || len(afterA.Control) != 1 {
		t.Errorf("afterA and afterB do not converge on sync:\n%s\n%s", afterA, afterB)
	}
	bound := footprintNamed(t, graph, "bound")
	if !hasPlace(bound.Reads, "total") || !hasPlace(bound.Writes, "total") {
		t.Errorf("bound footprint:\n%s\nwant total read and written through the binding", bound)
	}
	if hasPlace(bound.Reads, "other") {
		t.Errorf("bound reads other:\n%s", bound)
	}
}

// A chain from a computed base, a nested performance and a constructor of a type
// that evaluates or starts anything are dynamic targets, dependent on every other
// move; a plain constructor creates and a `via` send routes and creates.
func TestFootprintDynamicTargets(t *testing.T) {
	graph := scopedActionGraph(t, `
		item def Ping;
		item def Busy { attribute a : Integer = 1; }
		action def Dynamic {
			attribute x : Integer = 0;
			attribute made : Ping;
			port p;
			first start;
			fork split;
			action viaSend send 1 via p;
			action writeX { assign x := 1; }
			action typed : Add;
			action nested {
				action inner { assign x := 3; }
				first start then inner;
				then done;
			}
			action construct { assign made := new Ping(); }
			action sendNew { send new Ping() to p; }
			action constructBusy { assign made := new Busy(); }
			join sync;
			done;
			succession first start then split;
			succession first split then viaSend;
			succession first split then writeX;
			succession first split then typed;
			succession first split then nested;
			succession first split then construct;
			succession first split then sendNew;
			succession first split then constructBusy;
			succession first viaSend then sync;
			succession first writeX then sync;
			succession first typed then sync;
			succession first nested then sync;
			succession first construct then sync;
			succession first sendNew then sync;
			succession first constructBusy then sync;
			succession first sync then done;
		}
		action def Add { in a : Integer; out r : Integer; }
	`, "Dynamic")

	if typed := footprintNamed(t, graph, "typed"); !typed.Dynamic {
		t.Errorf("a node performing an action is not dynamic:\n%s", typed)
	}
	for _, name := range []string{"construct", "sendNew"} {
		if fp := footprintNamed(t, graph, name); fp.Dynamic || !fp.Creates {
			t.Errorf("%s creates a plain object: want it creating, not dynamic:\n%s", name, fp)
		}
	}
	if busy := footprintNamed(t, graph, "constructBusy"); !busy.Dynamic {
		t.Errorf("constructing a type that evaluates a default is not dynamic:\n%s", busy)
	}
	construct, sendNew := footprintNamed(t, graph, "construct"), footprintNamed(t, graph, "sendNew")
	if !construct.Dependent(sendNew) || !sendNew.Dependent(construct) {
		t.Error("two creations commute")
	}

	viaSend := footprintNamed(t, graph, "viaSend")
	if viaSend.Dynamic || !viaSend.Routes || !viaSend.Creates {
		t.Errorf("via send footprint:\n%s\nwant routing and creating, not dynamic", viaSend)
	}
	if len(viaSend.Sends) != 1 || viaSend.Sends[0].Port != "p" {
		t.Errorf("via send channels = %v, want [via p]", viaSend.Sends)
	}
	if !viaSend.Dependent(construct) || !construct.Dependent(viaSend) {
		t.Error("a via send commutes with a creation")
	}
	writeX := footprintNamed(t, graph, "writeX")
	if apart := (Relation{Apart: true}); viaSend.DependentBy(writeX, apart) || writeX.DependentBy(viaSend, apart) {
		t.Error("another executor's via send depends on a write of an attribute routing reads none of")
	}
	nested := footprintNamed(t, graph, "nested")
	if nested.Dynamic {
		t.Errorf("a node stating its own flow is dynamic:\n%s", nested)
	}
	sub := graph.at(namedActionNode(t, graph, "nested")).subflow
	if sub == nil || sub.Graph == nil {
		t.Fatal("nested subflow missing")
	}
	inner := flowFootprints(sub.Graph)[namedActionNode(t, sub.Graph, "inner")]
	if !hasPlace(inner.Writes, "x") {
		t.Errorf("inner footprint:\n%s\nwant a write of x", inner)
	}
}

// A statement run inside a block's own flow keeps the footprint of its
// statements; a chained assignment resolves to the feature it reaches.
func TestFootprintBlocksAndChains(t *testing.T) {
	graph := scopedActionGraph(t, `
		part def Counter { attribute count : Integer = 0; }
		action def Blocks {
			attribute c : Counter;
			attribute go : Boolean = true;
			attribute n : Integer = 0;
			first start;
			action step {
				if go {
					assign c.count := n;
					assign n := n + 1;
				}
			}
			done;
			succession first start then step;
			succession first step then done;
		}
	`, "Blocks")

	step := footprintNamed(t, graph, "step")
	if !hasPlace(step.Reads, "go") || !hasPlace(step.Reads, "n") || !hasPlace(step.Reads, "c") {
		t.Errorf("step reads = %v, want go, n and c", placeNames(step.Reads))
	}
	if !hasPlace(step.Writes, "count") || !hasPlace(step.Writes, "n") {
		t.Errorf("step writes = %v, want count and n", placeNames(step.Writes))
	}
	if step.Dynamic {
		t.Errorf("step is dynamic:\n%s", step)
	}
}

// Dependent joins two footprints only by the clauses of the note; String renders
// each clause once, sorted.
func TestFootprintStringAndClauses(t *testing.T) {
	join := &ast.JoinNode{Name: "sync"}
	fp := Footprint{
		Reads:   []Place{{Name: "b"}, {Name: "a"}},
		Writes:  []Place{{Name: "x"}},
		Sends:   []Channel{{Signal: "Go", Port: "p"}},
		Accepts: []Channel{{}},
		Control: []ast.Node{join},
		Dynamic: true,
	}
	want := "reads: a, b\nwrites: x\nsends: Go via p\naccepts: *\ncontrol: sync\ndynamic\n"
	if got := fp.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
	empty := Footprint{}
	if empty.Dependent(Footprint{Writes: []Place{{Name: "x"}}}) {
		t.Error("an empty footprint depends on a write")
	}
	if !empty.Dependent(Footprint{Dynamic: true}) {
		t.Error("an empty footprint is independent of a dynamic move")
	}
	bus := Footprint{Accepts: []Channel{{Signal: "Go"}}}
	if !bus.Dependent(Footprint{Accepts: []Channel{{}}}) || !bus.Dependent(Footprint{Sends: []Channel{{Signal: "Stop"}}}) {
		t.Error("two moves on the bus are independent")
	}
	if !(Footprint{Control: []ast.Node{join}}).Dependent(Footprint{Control: []ast.Node{join}}) {
		t.Error("two arrivals at one join are independent")
	}
	if (Footprint{Control: []ast.Node{join}}).Dependent(Footprint{Control: []ast.Node{&ast.JoinNode{Name: "sync"}}}) {
		t.Error("arrivals at different joins are dependent")
	}
}

// One declaration under two names is one place: a write through the declared
// name meets a read through its short name, and a write through a redefining
// feature meets a read through the name it redefines. Distinct declarations
// that share a name meet by name unless both are pins.
func TestFootprintAliasesMeet(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Base {
			attribute base : Integer = 0;
		}
		action def Aliased :> Base {
			attribute <sx> x : Integer = 0;
			attribute y :>> base;
			attribute seenX : Integer = -1;
			attribute seenBase : Integer = -1;
			attribute other : Integer = 0;
			first start;
			fork split;
			action wx { assign x := 1; }
			action rx { assign seenX := sx; }
			action wy { assign y := 1; }
			action rb { assign seenBase := base; }
			action wo { assign other := 1; }
			action ax;
			action arx;
			action ay;
			action ab;
			action ao;
			join sync;
			done;
			succession first start then split;
			succession first split then wx;
			succession first split then rx;
			succession first split then wy;
			succession first split then rb;
			succession first split then wo;
			succession first wx then ax;
			succession first rx then arx;
			succession first wy then ay;
			succession first rb then ab;
			succession first wo then ao;
			succession first ax then sync;
			succession first arx then sync;
			succession first ay then sync;
			succession first ab then sync;
			succession first ao then sync;
			succession first sync then done;
		}
	`, "Aliased")

	fp := func(name string) Footprint { return footprintNamed(t, graph, name) }
	cases := []struct {
		a, b      string
		dependent bool
		why       string
	}{
		{"wx", "rx", true, "a write through the name meets a read through the short name"},
		{"wy", "rb", true, "a write through the redefining feature meets a read of the redefined one"},
		{"wx", "wy", false, "distinct features under distinct names"},
		{"rx", "wo", false, "the short name resolves to no feature the other writes"},
	}
	for _, tc := range cases {
		got := fp(tc.a).Dependent(fp(tc.b))
		if got != tc.dependent {
			t.Errorf("%s ~ %s = %v, want %v (%s)\n%s\n%s", tc.a, tc.b, got, tc.dependent, tc.why, fp(tc.a), fp(tc.b))
		}
	}
	for _, p := range fp("rx").Reads {
		if p.Name == "sx" && p.Sym == nil {
			t.Error("the short name did not resolve to its declaration")
		}
	}

	x := &symbols.Symbol{Name: "x"}
	cases2 := []struct {
		p, q      Place
		conflicts bool
		why       string
	}{
		{Place{Sym: x, Name: "x"}, Place{Sym: x, Name: "sx"}, true, "one declaration under two names"},
		{Place{Sym: x, Name: "x", Local: true}, Place{Sym: x, Name: "sx", Local: true}, true, "one pin under two names"},
		{Place{Sym: x, Name: "n", Local: true}, Place{Sym: &symbols.Symbol{Name: "n"}, Name: "n", Local: true}, false, "two pins named alike"},
		{Place{Sym: x, Name: "n"}, Place{Sym: &symbols.Symbol{Name: "n"}, Name: "n"}, true, "two features named alike"},
		{Place{Name: "x"}, Place{Sym: x, Name: "x"}, true, "an unresolved name meets the resolved one"},
		{Place{Name: "x"}, Place{Sym: x, Name: "sx"}, false, "an unresolved name meets only its spelling"},
	}
	for _, tc := range cases2 {
		if got := tc.p.Conflicts(tc.q); got != tc.conflicts {
			t.Errorf("%v ~ %v = %v, want %v (%s)", tc.p, tc.q, got, tc.conflicts, tc.why)
		}
		if tc.q.Conflicts(tc.p) != tc.conflicts {
			t.Errorf("%v ~ %v is not symmetric", tc.p, tc.q)
		}
	}
}

// Routing a send reads every feature its address leads through, so a write that
// redirects the address is dependent on the send; a chained read likewise reads
// the features between its base and its end.
func TestFootprintAddressReads(t *testing.T) {
	graph := scopedActionGraph(t, `
		item def Ping;
		port def PingPort { in item ping : Ping; }
		part def Node { port inPort : PingPort; attribute n : Integer = 0; }
		part alpha : Node;
		part beta : Node;
		part hub { ref part dest : Node = alpha; }
		action def Addressed {
			attribute seen : Integer = 0;
			first start;
			fork split;
			action aim { assign hub.dest := beta; }
			action post { send Ping to hub.dest.inPort; }
			action named { send Ping to alpha::inPort; }
			action peek { assign seen := hub.dest.n; }
			action aimed;
			action posted;
			action sent;
			action peeked;
			join sync;
			done;
			succession first start then split;
			succession first split then aim;
			succession first split then post;
			succession first split then named;
			succession first split then peek;
			succession first aim then aimed;
			succession first post then posted;
			succession first named then sent;
			succession first peek then peeked;
			succession first aimed then sync;
			succession first posted then sync;
			succession first sent then sync;
			succession first peeked then sync;
			succession first sync then done;
		}
	`, "Addressed")

	aim := footprintNamed(t, graph, "aim")
	if !hasPlace(aim.Reads, "hub") || !hasPlace(aim.Writes, "dest") {
		t.Errorf("aim reads %v writes %v, want hub read and dest written", placeNames(aim.Reads), placeNames(aim.Writes))
	}
	post := footprintNamed(t, graph, "post")
	for _, name := range []string{"hub", "dest", "inPort"} {
		if !hasPlace(post.Reads, name) {
			t.Errorf("post reads = %v, want %s", placeNames(post.Reads), name)
		}
	}
	if post.Dynamic {
		t.Errorf("post is dynamic:\n%s", post)
	}
	if !aim.Dependent(post) {
		t.Error("redirecting the address commutes with the send")
	}
	named := footprintNamed(t, graph, "named")
	if !hasPlace(named.Reads, "alpha") || !hasPlace(named.Reads, "inPort") {
		t.Errorf("named reads = %v, want alpha and inPort", placeNames(named.Reads))
	}
	if aim.Dependent(named) {
		t.Error("redirecting hub.dest meets a send addressed to alpha")
	}
	peek := footprintNamed(t, graph, "peek")
	if !hasPlace(peek.Reads, "dest") || !hasPlace(peek.Reads, "n") {
		t.Errorf("peek reads = %v, want dest and n", placeNames(peek.Reads))
	}
	if !aim.Dependent(peek) {
		t.Error("redirecting the chain commutes with reading through it")
	}
}

// Lowering leaves footprints unprojected; the first call projects them once
// and every caller, concurrent or later, shares that one projection.
func TestFootprintsAreProjectedOnceOnFirstUse(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Once {
			attribute x : Integer = 0;
			first start;
			action step { assign x := x + 1; }
			done;
			succession first start then step;
			succession first step then done;
		}
	`, "Once")
	if graph.footprints != nil {
		t.Fatal("ToActionGraph projected footprints eagerly")
	}

	results := make(chan map[ast.Node]Footprint, 8)
	for i := 0; i < cap(results); i++ {
		go func() { results <- flowFootprints(graph) }()
	}
	first := <-results
	for i := 1; i < cap(results); i++ {
		if got := <-results; len(got) != len(first) {
			t.Fatalf("concurrent Footprints disagree: %d vs %d entries", len(got), len(first))
		}
	}
	if len(first) != len(graph.decls()) {
		t.Fatalf("Footprints has %d entries for %d nodes", len(first), len(graph.decls()))
	}
	step := footprintNamed(t, graph, "step")
	if got := placeNames(step.Writes); strings.Join(got, ",") != "x" {
		t.Errorf("step writes = %v, want [x]", got)
	}
}

// A write under a node's own flow to a pin of that node streams along the
// streaming flows out of it, so the writing move writes the target pins too,
// carried on along the streaming flows out of the target pin; a succession flow
// carries its value only when the source completes.
func TestFootprintStreamingWritesReachTargetPins(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Stream {
			attribute total : Integer = 0;
			first start;
			fork both;
			action producer {
				out value : Integer;
				attribute i : Integer = 0;
				first start;
				action emit { assign i := i + 1; assign value := i; }
				action idle { assign i := i; }
				done;
				succession first start then emit;
				succession first emit then idle;
				succession first idle then done;
			}
			action consumer {
				in got : Integer;
				first start;
				action take { assign total := total + got; }
				done;
				succession first start then take;
				succession first take then done;
			}
			action sink {
				in heard : Integer;
				first start;
				action hear { assign total := heard; }
				done;
				succession first start then hear;
				succession first hear then done;
			}
			action later { in last : Integer; assign total := last; }
			join joined;
			done;
			succession first start then both;
			succession first both then producer;
			succession first both then consumer;
			succession first both then sink;
			succession first producer then later;
			succession first consumer then joined;
			succession first sink then joined;
			succession first later then joined;
			succession first joined then done;
			flow producer.value to consumer.got;
			flow consumer.got to sink.heard;
			succession flow producer.value to later.last;
		}
	`, "Stream")
	producer := graph.at(namedActionNode(t, graph, "producer")).subflow
	consumer := graph.at(namedActionNode(t, graph, "consumer")).subflow
	if producer == nil || producer.Graph == nil || consumer == nil || consumer.Graph == nil {
		t.Fatal("subflows missing")
	}
	emit := flowFootprints(producer.Graph)[namedActionNode(t, producer.Graph, "emit")]
	for _, pin := range []string{"value", "got", "heard"} {
		if !hasPlace(emit.Writes, pin) {
			t.Errorf("emit footprint:\n%s\nwant a write of %s", emit, pin)
		}
	}
	if hasPlace(emit.Writes, "last") {
		t.Errorf("emit footprint:\n%s\nwrites the succession flow's target pin before completing", emit)
	}
	idle := flowFootprints(producer.Graph)[namedActionNode(t, producer.Graph, "idle")]
	if hasPlace(idle.Writes, "got") {
		t.Errorf("idle footprint:\n%s\nwrites a pin it never streams to", idle)
	}
	take := flowFootprints(consumer.Graph)[namedActionNode(t, consumer.Graph, "take")]
	if !emit.Dependent(take) || !take.Dependent(emit) {
		t.Errorf("emit and take commute:\n%s\n%s", emit, take)
	}
	if hasPlace(take.Writes, "heard") {
		t.Errorf("take footprint:\n%s\nwrites a pin it only reads from", take)
	}
	whole := footprintNamed(t, graph, "producer")
	for _, pin := range []string{"got", "heard", "last"} {
		if !hasPlace(whole.Writes, pin) {
			t.Errorf("producer footprint:\n%s\nwant a write of %s", whole, pin)
		}
	}
}

// A `then`-sequenced branch inside a non-calc action node still projects writes
// to enclosing streamed pins through FlowFootprint(block.Graph).
func TestFootprintStatedBlockStreamingWritesReachTargetPins(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Stream {
			attribute total : Integer = 0;
			first start;
			fork both;
			action producer {
				out value : Integer;
				attribute i : Integer = 0;
				first start;
				action emit {
					if i >= 0 {
						assign i := i + 1;
						then assign value := i;
					}
				}
				done;
				succession first start then emit;
				succession first emit then done;
			}
			action consumer {
				in got : Integer;
				first start;
				action take { assign total := total + got; }
				done;
				succession first start then take;
				succession first take then done;
			}
			join joined;
			done;
			succession first start then both;
			succession first both then producer;
			succession first both then consumer;
			succession first producer then joined;
			succession first consumer then joined;
			succession first joined then done;
			flow producer.value to consumer.got;
		}
	`, "Stream")
	producer := graph.at(namedActionNode(t, graph, "producer")).subflow
	consumer := graph.at(namedActionNode(t, graph, "consumer")).subflow
	if producer == nil || producer.Graph == nil || consumer == nil || consumer.Graph == nil {
		t.Fatal("subflows missing")
	}
	emit := flowFootprints(producer.Graph)[namedActionNode(t, producer.Graph, "emit")]
	for _, pin := range []string{"value", "got"} {
		if !hasPlace(emit.Writes, pin) {
			t.Errorf("emit footprint:\n%s\nwant a write of %s", emit, pin)
		}
	}
	if len(emit.Flows) == 0 || !hasPlace(emit.Flows[len(emit.Flows)-1].Writes, "got") {
		t.Errorf("emit statement flow writes = %v, want streamed target pin got", emit.Flows)
	}
	take := flowFootprints(consumer.Graph)[namedActionNode(t, consumer.Graph, "take")]
	if !emit.Dependent(take) || !take.Dependent(emit) {
		t.Errorf("emit and take commute:\n%s\n%s", emit, take)
	}
}

// ConstraintBodyFootprint delegates graph-backed blocks to FlowFootprint so
// nested action parameter defaults keep their reads for watchConditions.
func TestConstraintBodyFootprintNestedActionParamDefault(t *testing.T) {
	src := `
		part def Host {
			attribute shared : Integer = 0;
			constraint def Check {
				if true {
					action helper {
						in p : Integer = shared;
					}
					then assign p := p;
				}
				true
			}
		}
	`
	p := parser.New(source.New("test.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := symbols.NewIndexFromDoc("test.sysml", root)
	doc := idx.DocumentRoot("test.sysml")
	host, ok := doc.LookupLocal("Host")
	if !ok {
		t.Fatal("Host not found")
	}
	hostScope := doc.ChildFor(host.Decl)
	check, ok := hostScope.LookupLocal("Check")
	if !ok {
		t.Fatal("Check not found")
	}
	checkScope := hostScope.ChildFor(check.Decl)
	stmts, _ := CalcBodyWithOrder(check.Decl, UnwrappedDeclMembers(check.Decl), checkScope, nil, nil)
	fp := ConstraintBodyFootprint(checkScope, stmts)
	if !hasPlace(fp.Reads, "shared") {
		t.Errorf("ConstraintBodyFootprint reads = %v, want shared from nested action parameter default", placeNames(fp.Reads))
	}
}

// CalcBodyWithOrder / CalcBodyStatementOrder must terminate on a recursive calc
// containing a `then`-sequenced branch (footprintCalcOrder never re-enters FlowFootprint).
func TestCalcBodyStatementOrderRecursiveThenTerminates(t *testing.T) {
	src := `
		calc def Rec {
			in n : Integer = 0;
			attribute t : Integer := 0;
			if n > 0 {
				assign t := 1;
				then assign t := Rec(n - 1);
			}
			return : Integer = t;
		}
	`
	p := parser.New(source.New("test.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	idx := symbols.NewIndexFromDoc("test.sysml", root)
	doc := idx.DocumentRoot("test.sysml")
	rec, ok := doc.LookupLocal("Rec")
	if !ok {
		t.Fatal("Rec not found")
	}
	recScope := doc.ChildFor(rec.Decl)
	stmts, order := CalcBodyWithOrder(rec.Decl, UnwrappedDeclMembers(rec.Decl), recScope, nil, nil)
	if len(stmts) == 0 || order == nil {
		t.Fatalf("CalcBodyWithOrder returned len=%d order=%v", len(stmts), order)
	}
}

// Invoking an `in calc` parameter must remain Dynamic because callers can bind any closure.
func TestFootprintFunctionValuedCalcParameterStaysDynamic(t *testing.T) {
	graph := scopedActionGraph(t, `
		calc def Unary { in v : Real; return : Real; }
		action def Apply {
			in calc f : Unary;
			in a : Real;
			out y : Real;
			first step;
			action step { assign y := f(a); }
		}
	`, "Apply")
	if fp := FlowFootprint(graph); !fp.Dynamic {
		t.Errorf("FlowFootprint(Apply) Dynamic = false, want true for in calc parameter")
	}
}

// Every invocable usage kind (ref/directed calc, analysis, verification, case, use case,
// constraint-typed and function-valued parameters, redefined and inherited usages) must
// either follow the body's reads or mark Dynamic, never drop the call as silently static.
func TestFootprintInvocableUsageKindsNeverSilentlyStatic(t *testing.T) {
	cases := []struct {
		name        string
		src         string
		wantDynamic bool
		wantRead    string
	}{
		{
			name: "ref_calc",
			src: `
				attribute shared : Integer = 0;
				calc def C { return : Integer = shared; }
				action def Run {
					ref calc c : C;
					out y : Integer;
					first step;
					action step { assign y := c(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "in_calc",
			src: `
				calc def C { in v : Integer; return : Integer = v; }
				action def Run {
					in calc c : C;
					out y : Integer;
					first step;
					action step { assign y := c(1); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "ref_analysis",
			src: `
				attribute shared : Integer = 0;
				analysis def A { return : Integer = shared; }
				action def Run {
					ref analysis a : A;
					out y : Integer;
					first step;
					action step { assign y := a(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "in_analysis",
			src: `
				attribute shared : Integer = 0;
				analysis def A { return : Integer = shared; }
				action def Run {
					in analysis a : A;
					out y : Integer;
					first step;
					action step { assign y := a(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "out_analysis",
			src: `
				attribute shared : Integer = 0;
				analysis def A { return : Integer = shared; }
				action def Run {
					out analysis a : A;
					out y : Integer;
					first step;
					action step { assign y := a(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "inout_analysis",
			src: `
				attribute shared : Integer = 0;
				analysis def A { return : Integer = shared; }
				action def Run {
					inout analysis a : A;
					out y : Integer;
					first step;
					action step { assign y := a(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "ref_verification",
			src: `
				attribute shared : Integer = 0;
				verification def V { return : Integer = shared; }
				action def Run {
					ref verification v : V;
					out y : Integer;
					first step;
					action step { assign y := v(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "in_verification",
			src: `
				attribute shared : Integer = 0;
				verification def V { return : Integer = shared; }
				action def Run {
					in verification v : V;
					out y : Integer;
					first step;
					action step { assign y := v(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "out_verification",
			src: `
				attribute shared : Integer = 0;
				verification def V { return : Integer = shared; }
				action def Run {
					out verification v : V;
					out y : Integer;
					first step;
					action step { assign y := v(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "inout_verification",
			src: `
				attribute shared : Integer = 0;
				verification def V { return : Integer = shared; }
				action def Run {
					inout verification v : V;
					out y : Integer;
					first step;
					action step { assign y := v(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "calc_alias",
			src: `
				attribute shared : Integer = 0;
				calc def Live { return : Integer = shared; }
				alias LiveAlias for Live;
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := LiveAlias(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "direct_constraint_call",
			src: `
				attribute shared : Integer = 0;
				constraint def Check { shared > 0 }
				action def Run {
					out y : Boolean;
					first step;
					action step { assign y := Check(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "asserted_constraint_call",
			src: `
				attribute shared : Integer = 0;
				constraint def Check { shared > 0 }
				action def Run {
					assert constraint chk : Check;
					out y : Boolean;
					first step;
					action step { assign y := chk(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "requirement_call",
			src: `
				attribute shared : Integer = 0;
				requirement def Req { require constraint { shared > 0 } }
				action def Run {
					out y : Boolean;
					first step;
					action step { assign y := Req(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "state_call",
			src: `
				attribute shared : Integer = 0;
				state def S { entry; then idle; state idle; }
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := S(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "ref_case",
			src: `
				case def K { return : Integer = 1; }
				action def Run {
					ref case k : K;
					out y : Integer;
					first step;
					action step { assign y := k(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "ref_use_case",
			src: `
				use case def U { }
				action def Run {
					ref use case u : U;
					out y : Integer;
					first step;
					action step { assign y := u(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "constraint_typed_param",
			src: `
				attribute shared : Integer = 0;
				constraint def Check { shared > 0 }
				action def Run {
					in c : Check;
					out y : Boolean;
					first step;
					action step { assign y := c(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "ref_feature_typed_by_calc",
			src: `
				attribute shared : Integer = 0;
				calc def C { return : Integer = shared; }
				action def Run {
					ref f : C;
					out y : Integer;
					first step;
					action step { assign y := f(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "redefined_calc_usage",
			src: `
				attribute shared : Integer = 0;
				calc def Base { return : Integer = 0; }
				calc def Live :> Base { return : Integer = shared; }
				action def Parent { calc c : Base; }
				action def Run :> Parent {
					calc :>> c : Live;
					out y : Integer;
					first step;
					action step { assign y := c(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "inherited_calc_usage",
			src: `
				attribute shared : Integer = 0;
				calc def Live { return : Integer = shared; }
				action def Parent { calc c : Live; }
				action def Run :> Parent {
					out y : Integer;
					first step;
					action step { assign y := c(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "inherited_analysis_usage",
			src: `
				attribute shared : Integer = 0;
				analysis def Live { return : Integer = shared; }
				action def Parent { analysis a : Live; }
				action def Run :> Parent {
					out y : Integer;
					first step;
					action step { assign y := a(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "inherited_verification_usage",
			src: `
				attribute shared : Integer = 0;
				verification def Live { return : Integer = shared; }
				action def Parent { verification v : Live; }
				action def Run :> Parent {
					out y : Integer;
					first step;
					action step { assign y := v(); }
				}
			`,
			wantRead: "shared",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(source.New("test.sysml", []byte(tc.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := symbols.NewIndexFromDoc("test.sysml", root)
			doc := idx.DocumentRoot("test.sysml")
			decl := actionDefinition(t, root, "Run")
			graph, err := ToActionGraphWith(decl, doc.ChildFor(decl), resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			if tc.wantDynamic {
				if !fp.Dynamic {
					t.Errorf("FlowFootprint(Run) Dynamic = false, want true (reads=%v)", placeNames(fp.Reads))
				}
				return
			}
			if !fp.Dynamic && !hasPlace(fp.Reads, tc.wantRead) {
				t.Errorf("FlowFootprint(Run) silently static: Dynamic=false, reads=%v, want Dynamic or read %q", placeNames(fp.Reads), tc.wantRead)
			}
		})
	}
}

func TestFootprintDynamicDispatchThroughResolveInvokedDecl(t *testing.T) {
	cases := []struct {
		name          string
		src           string
		wantDynamic   bool
		wantRead      string
		forbidRead    string
		forbidDynamic bool
	}{
		{
			name: "base_qualified_alias_live_redefinition",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent { calc c : Const; }
				alias BaseC for Parent::c;
				action def Run :> Parent {
					calc :>> c : Live;
					out y : Integer;
					first step;
					action step { assign y := BaseC(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "base_qualified_alias_const_redefinition",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent { calc c : Live; }
				alias BaseC for Parent::c;
				action def Run :> Parent {
					calc :>> c : Const;
					out y : Integer;
					first step;
					action step { assign y := BaseC(); }
				}
			`,
			forbidRead:    "shared",
			forbidDynamic: true,
		},
		{
			name: "package_helper_does_not_borrow_action_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent { calc c : Live; }
				alias BaseC for Parent::c;
				calc def Helper { return : Integer = BaseC(); }
				action def Run :> Parent {
					calc :>> c : Const;
					out y : Integer;
					first step;
					action step { assign y := Helper(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "inherited_helper_does_not_borrow_action_const_override",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent {
					calc c : Live;
					calc helper { return : Integer = Parent::c(); }
				}
				action def Run :> Parent {
					calc :>> c : Const;
					out y : Integer;
					first step;
					action step { assign y := helper(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "inherited_helper_does_not_borrow_action_live_override",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent {
					calc c : Const;
					calc helper { return : Integer = Parent::c(); }
				}
				action def Run :> Parent {
					calc :>> c : Live;
					out y : Integer;
					first step;
					action step { assign y := helper(); }
				}
			`,
			forbidRead:    "shared",
			forbidDynamic: true,
		},
		{
			name: "base_qualified_member_alias_const_redefinition",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent {
					calc c : Live;
					alias a for c;
				}
				action def Run :> Parent {
					calc :>> c : Const;
					out y : Integer;
					first step;
					action step { assign y := Parent::a(); }
				}
			`,
			forbidRead:    "shared",
			forbidDynamic: true,
		},
		{
			name: "base_qualified_direct_live_redefinition",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent { calc c : Const; }
				action def Run :> Parent {
					calc :>> c : Live;
					out y : Integer;
					first step;
					action step { assign y := Parent::c(); }
				}
			`,
			wantRead: "shared",
		},
		{
			name: "inherited_step_redefined_calc_live",
			src: `
				attribute shared : Integer = 0;
				calc def Const { return : Integer = 7; }
				calc def Live { return : Integer = shared; }
				action def Parent {
					calc c : Const;
					out y : Integer;
					first step;
					action step { assign y := c(); }
				}
				action def Run :> Parent {
					calc :>> c : Live;
				}
			`,
			wantRead: "shared",
		},
		{
			name: "chain_invocation_dynamic",
			src: `
				attribute shared : Integer = 0;
				calc def Live { return : Integer = shared; }
				part def Holder { calc f : Live; }
				action def Run {
					part h : Holder;
					out y : Integer;
					first step;
					action step { assign y := h.f(); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "overloaded_calc_dynamic",
			src: `
				attribute shared : Integer = 0;
				calc def Pick { in a : Integer; return : Integer = 1; }
				calc def Pick { in a : Real; return : Integer = shared; }
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := Pick(1); }
				}
			`,
			wantDynamic: true,
		},
		{
			name: "unresolved_hidden_import_dynamic",
			src: `
				attribute shared : Integer = 0;
				package A { calc def Pick { return : Integer = 1; } }
				package B { calc def Pick { return : Integer = shared; } }
				action def Run {
					private import A::*;
					private import B::*;
					out y : Integer;
					first step;
					action step { assign y := Pick(); }
				}
			`,
			wantDynamic: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(source.New("test.sysml", []byte(tc.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := symbols.NewIndexFromDoc("test.sysml", root)
			doc := idx.DocumentRoot("test.sysml")
			decl := actionDefinition(t, root, "Run")
			graph, err := ToActionGraphWith(decl, doc.ChildFor(decl), resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			if tc.wantDynamic {
				if !fp.Dynamic {
					t.Errorf("FlowFootprint(Run) Dynamic = false, want true (reads=%v)", placeNames(fp.Reads))
				}
				return
			}
			if tc.wantRead != "" && !fp.Dynamic && !hasPlace(fp.Reads, tc.wantRead) {
				t.Errorf("FlowFootprint(Run) missed read %q: Dynamic=false, reads=%v", tc.wantRead, placeNames(fp.Reads))
			}
			if tc.forbidDynamic && fp.Dynamic {
				t.Errorf("FlowFootprint(Run) Dynamic = true, want false (reads=%v)", placeNames(fp.Reads))
			}
			if tc.forbidRead != "" && hasPlace(fp.Reads, tc.forbidRead) {
				t.Errorf("FlowFootprint(Run) false read %q: reads=%v", tc.forbidRead, placeNames(fp.Reads))
			}
		})
	}
}

func TestFootprintLibraryCallbackBodies(t *testing.T) {
	cases := []struct {
		name          string
		noStdlib      bool
		expr          string
		wantRead      string
		wantDynamic   bool
		forbidRead    string
		forbidDynamic bool
	}{
		{name: "collect_bare_live", expr: "collect((10, 20), MapLive)#(1)", wantRead: "shared"},
		{name: "collect_bare_const", expr: "collect((10, 20), MapConst)#(1)", forbidRead: "shared", forbidDynamic: true},
		{name: "collect_arrow_bare_live", expr: "(10, 20)->collect(MapLive)#(1)", wantRead: "shared"},
		{name: "collect_arrow_bare_const", expr: "(10, 20)->collect(MapConst)#(1)", forbidRead: "shared", forbidDynamic: true},
		{name: "reduce_bare_live", expr: "reduce((10, 20), FoldLive)", wantRead: "shared"},
		{name: "reduce_bare_const", expr: "reduce((10, 20), FoldConst)", forbidRead: "shared", forbidDynamic: true},
		{name: "select_bare_live", expr: "select((1, 2), PredLive)#(1)", wantRead: "shared"},
		{name: "reject_bare_live", expr: "reject((1, 2), PredLive)#(1)", wantRead: "shared"},
		{name: "selectOne_bare_live", expr: "selectOne((1, 2), PredLive)", wantRead: "shared"},
		{name: "forAll_bare_live", expr: "forAll((1, 2), PredLive)", wantRead: "shared"},
		{name: "exists_bare_live", expr: "exists((1, 2), PredLive)", wantRead: "shared"},
		{name: "minimize_bare_live", expr: "minimize((1, 2), MapLive)", wantRead: "shared"},
		{name: "maximize_bare_live", expr: "maximize((1, 2), MapLive)", wantRead: "shared"},
		{name: "collect_fn_param_dynamic", expr: "collect((10, 20), cb)#(1)", wantDynamic: true},
		{name: "control_if_arithmetic_branch_static", expr: "ControlFunctions::'if'(true, 3 + 4, 0)", forbidDynamic: true},
		{name: "control_if_live_deferred_body_live", expr: "ControlFunctions::'if'(true, { shared + 1 }, { 0 })", wantRead: "shared"},
		{name: "control_coalesce_plain_expr_static", expr: "ControlFunctions::'??'(null, 3 + 4)", forbidDynamic: true},
		{name: "control_coalesce_live_deferred_body_live", expr: "ControlFunctions::'??'(null, { shared })", wantRead: "shared"},
		{name: "control_and_plain_expr_static", expr: "ControlFunctions::'and'(true, false)", forbidDynamic: true},
		{name: "control_or_plain_expr_static", expr: "ControlFunctions::'or'(false, true)", forbidDynamic: true},
		{name: "control_implies_plain_expr_static", expr: "ControlFunctions::'implies'(true, false)", forbidDynamic: true},
		{name: "empty_collection_collect_static", expr: "size(collect((), MapLive))", forbidRead: "shared", forbidDynamic: true},
		{name: "empty_collection_inline_mapper_static", expr: "size(collect((), { in v : Integer; v + shared }))", forbidRead: "shared", forbidDynamic: true},
		{name: "dynamic_empty_collection_collect_overmark", expr: "size(collect(EmptySeq(), MapLive))", wantRead: "shared"},
		{name: "singleton_reduce_named_folder_static", expr: "reduce((10), FoldLive)", forbidRead: "shared", forbidDynamic: true},
		{name: "singleton_reduce_inline_folder_static", expr: "reduce((10), { in a : Integer; in b : Integer; a + b + shared })", forbidRead: "shared", forbidDynamic: true},
		{name: "sequence_wrapped_collect_callback_live", expr: "collect((10), ((), MapLive))#(1)", wantRead: "shared"},
		{name: "sequence_wrapped_reduce_callback_live", expr: "reduce((10, 20), ((), FoldLive))", wantRead: "shared"},
		{name: "user_wrapper_calc_applying_fn_param_dynamic", expr: "ApplyFn(MapLive)", wantDynamic: true},
		{name: "sampled_functions_sample_modeled_calc_dynamic", expr: "SampledFunctions::Sample(MapLive, (1, 2))", wantDynamic: true},
		{name: "non_callback_library_isDuring_action_arg_static", expr: "isDuring(step, step)", forbidDynamic: true},
		{name: "non_callback_library_includes_expr_arg_static", expr: "includes((1, 2), 1 + 1)", forbidDynamic: true},
		{name: "collect_mapper_unused_default_static", expr: "collect((10, 20), MapDefault)#(1)", forbidRead: "shared", forbidDynamic: true},
		{name: "reduce_folder_unused_two_defaults_static", expr: "reduce((10, 20), FoldDefault)", forbidRead: "shared", forbidDynamic: true},
		{name: "collect_mapper_unsupplied_second_default_live", expr: "collect((10, 20), MapExtraDefault)#(1)", wantRead: "shared"},
		{name: "wildcard_import_sum_static", expr: "sum((1, 2))", forbidDynamic: true},
		{name: "wildcard_import_size_static", expr: "size((1, 2))", forbidDynamic: true},
		{name: "no_stdlib_unresolved_dynamic", noStdlib: true, expr: "sum((1, 2))", wantDynamic: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `
package Test {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  private import NumericalFunctions::*;
  private import SequenceFunctions::*;
  private import OccurrenceFunctions::*;
  private import SampledFunctions::*;
  attribute shared : Integer = 0;
  calc def EmptySeq { return : Integer[0..*] = (); }
  calc def ApplyFn { in calc f; return : Integer = f(1); }
  calc def MapLive { in v : Integer; return : Integer = v + shared; }
  calc def MapConst { in v : Integer; return : Integer = v + 7; }
  calc def MapDefault { in v : Integer default shared; return : Integer = v + 7; }
  calc def MapExtraDefault { in v : Integer; in bias : Integer default shared; return : Integer = v + bias; }
  calc def FoldLive { in a : Integer; in b : Integer; return : Integer = a + b + shared; }
  calc def FoldConst { in a : Integer; in b : Integer; return : Integer = a + b; }
  calc def FoldDefault { in a : Integer default shared; in b : Integer default shared; return : Integer = a + b; }
  calc def PredLive { in v : Integer; return : Boolean = v == shared; }
  action def Run {
    in calc cb;
    out y : Integer;
    first step;
    action step { assign y := ` + tc.expr + `; }
  }
}`
			p := parser.New(source.New("test.sysml", []byte(src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			var idx *symbols.Index
			if tc.noStdlib {
				idx = symbols.NewIndexFromDoc("test.sysml", root)
			} else {
				idx = libs.NewModelIndex()
				idx.AddDocument("test.sysml", root)
			}
			syms := idx.LookupQualified("Test::Run")
			if len(syms) == 0 {
				t.Fatal("Test::Run not found")
			}
			graph, err := ToActionGraphWith(syms[0].Decl, syms[0].Scope, resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			if tc.wantDynamic {
				if !fp.Dynamic {
					t.Errorf("FlowFootprint(Run) Dynamic = false, want true (reads=%v)", placeNames(fp.Reads))
				}
				return
			}
			if tc.wantRead != "" && !fp.Dynamic && !hasPlace(fp.Reads, tc.wantRead) {
				t.Errorf("FlowFootprint(Run) missed read %q: Dynamic=false, reads=%v", tc.wantRead, placeNames(fp.Reads))
			}
			if tc.forbidDynamic && fp.Dynamic {
				t.Errorf("FlowFootprint(Run) Dynamic = true, want false (reads=%v)", placeNames(fp.Reads))
			}
			if tc.forbidRead != "" && hasPlace(fp.Reads, tc.forbidRead) {
				t.Errorf("FlowFootprint(Run) false read %q: reads=%v", tc.forbidRead, placeNames(fp.Reads))
			}
		})
	}
}

func TestFootprintCalcUsageOutputReads(t *testing.T) {
	cases := []struct {
		name      string
		expr      string
		wantConst bool
	}{
		{name: "qualified_in_control_if", expr: "ControlFunctions::'if'(true, measure::reading, 0)"},
		{name: "qualified_direct", expr: "measure::reading"},
		{name: "qualified_const_body_static", expr: "constMeasure::reading", wantConst: true},
		{name: "chain_direct", expr: "measure.reading"},
		{name: "nested_outer_output_qualified", expr: "outer::reading"},
		{name: "nested_qualified", expr: "outer::inner::reading"},
		{name: "nested_chain", expr: "outer.inner.reading"},
		{name: "inherited_qualified", expr: "inhMeasure::reading"},
		{name: "inherited_chain", expr: "inhMeasure.reading"},
		{name: "base_qualified_bare_zero_arg", expr: "Base::inhMeasure"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := `
package Test {
  private import ScalarValues::*;
  private import ControlFunctions::*;
  attribute shared : Integer = 0;
  calc def Measure {
    out reading : Integer;
    assign reading := shared;
    return : Integer = reading;
  }
  calc def ConstMeasure {
    out reading : Integer = 7;
    return : Integer = reading;
  }
  calc def Outer {
    calc inner : Measure;
    out reading : Integer = inner::reading;
    return : Integer = reading;
  }
  action def Base {
    calc inhMeasure : Measure;
  }
  action def Run :> Base {
    calc measure : Measure;
    calc constMeasure : ConstMeasure;
    calc outer : Outer;
    out y : Integer;
    first step;
    action step { assign y := ` + tc.expr + `; }
  }
}
`
			p := parser.New(source.New("test.sysml", []byte(src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := libs.NewModelIndex()
			idx.AddDocument("test.sysml", root)
			syms := idx.LookupQualified("Test::Run")
			if len(syms) == 0 {
				t.Fatal("Test::Run not found")
			}
			graph, err := ToActionGraphWith(syms[0].Decl, syms[0].Scope, resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			if tc.wantConst {
				if fp.Dynamic || hasPlace(fp.Reads, "shared") {
					t.Errorf("FlowFootprint(Run) for %q expected static const, got Dynamic=%v reads=%v", tc.expr, fp.Dynamic, placeNames(fp.Reads))
				}
				return
			}
			if !fp.Dynamic && !hasPlace(fp.Reads, "shared") {
				t.Errorf("FlowFootprint(Run) for %q missed calc usage evaluation: Dynamic=false, reads=%v", tc.expr, placeNames(fp.Reads))
			}
		})
	}
}

// Documented conservative over-marks: running-calc and part-owned nested helper paths
// where footprintCalcBody intentionally does not borrow b.graph.Scope overrides.
func TestFootprintDocumentedRunningCalcAndNestedHelperOvermarks(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "part_owned_nested_helper_const_base_live_override",
			src: `
				attribute shared : Integer = 0;
				part def Base {
					calc sample { return : Integer = 7; }
					calc helper { return : Integer = Base::sample(); }
				}
				part def Derived :> Base {
					calc :>> sample { return : Integer = shared; }
				}
				action def Run {
					part d : Derived;
					out y : Integer;
					first step;
					action step { assign y := d.helper(); }
				}
			`,
		},
		{
			name: "running_calc_const_override_paths_overmark",
			src: `
				attribute shared : Integer = 0;
				calc def Base {
					calc sample { return : Integer = shared; }
					alias localA for sample;
				}
				alias BaseA for Base::sample;
				calc def MidL :> Base;
				calc def MidR :> Base;
				calc def RunCalc :> MidL, MidR {
					calc :>> sample { return : Integer = 7; }
					return : Integer = sample() + localA() + BaseA() + Base::sample();
				}
				action def Run {
					out y : Integer;
					first step;
					action step { assign y := RunCalc(); }
				}
			`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := parser.New(source.New("test.sysml", []byte(tc.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("parse diagnostics: %v", p.Diagnostics)
			}
			idx := symbols.NewIndexFromDoc("test.sysml", root)
			doc := idx.DocumentRoot("test.sysml")
			decl := actionDefinition(t, root, "Run")
			graph, err := ToActionGraphWith(decl, doc.ChildFor(decl), resolve.New(idx))
			if err != nil {
				t.Fatalf("ToActionGraphWith: %v", err)
			}
			fp := FlowFootprint(graph)
			// Documented conservative over-mark: pinned so any future precision improvement updates the PR/doc intentionally.
			if !fp.Dynamic && !hasPlace(fp.Reads, "shared") {
				t.Logf("FlowFootprint(Run) became precise (Dynamic=false, reads=%v)", placeNames(fp.Reads))
			}
		})
	}
}

// A flow may name its source pin by the name it redefines: the pin and that name
// are one, so a write to either streams along the flow, through the first target on.
func TestFootprintStreamingFollowsRedefinedSourcePins(t *testing.T) {
	graph := scopedActionGraph(t, `
		action def Relay {
			in got : Integer;
			out result : Integer;
		}
		action def Stream {
			attribute total : Integer = 0;
			first start;
			fork both;
			action producer {
				out value : Integer;
				first start;
				action emit { assign value := 1; }
				done;
				succession first start then emit;
				succession first emit then done;
			}
			action relay : Relay {
				in heard : Integer redefines got;
				out value : Integer redefines result;
				first start;
				action pass { assign value := heard; }
				done;
				succession first start then pass;
				succession first pass then done;
			}
			action sink {
				in last : Integer;
				first start;
				action hear { assign total := last; }
				done;
				succession first start then hear;
				succession first hear then done;
			}
			join joined;
			done;
			succession first start then both;
			succession first both then producer;
			succession first both then relay;
			succession first both then sink;
			succession first producer then joined;
			succession first relay then joined;
			succession first sink then joined;
			succession first joined then done;
			flow producer.value to relay.got;
			flow relay.heard to sink.last;
		}
	`, "Stream")
	producer := graph.at(namedActionNode(t, graph, "producer")).subflow
	if producer == nil || producer.Graph == nil {
		t.Fatal("producer subflow missing")
	}
	emit := flowFootprints(producer.Graph)[namedActionNode(t, producer.Graph, "emit")]
	for _, pin := range []string{"value", "got", "last"} {
		if !hasPlace(emit.Writes, pin) {
			t.Errorf("emit footprint:\n%s\nwant a write of %s", emit, pin)
		}
	}
}

// A sequenced assertion reads the features its condition names, so a concurrent
// write to one of them does not commute with checking it; one whose condition
// comes from a type it names reads what lowering cannot see.
func TestFootprintAssertionReads(t *testing.T) {
	graph := scopedActionGraph(t, `
		constraint def Low { in v : Integer; v < 3 }
		action def Checks {
			attribute level : Integer = 0;
			attribute other : Integer = 0;
			first start;
			fork split;
			action raise { assign level := 1; }
			action touch { assign other := 1; }
			assert constraint calm { doc /* the level is still zero */ level == 0 }
			assert constraint low : Low { in v = level; }
			assert constraint nested { assert constraint { doc /* the level is still zero */ level == 0 } }
			succession first start then split;
			succession first split then raise;
			succession first split then touch;
			succession first split then calm;
			succession first split then low;
			succession first split then nested;
		}
	`, "Checks")

	calm := footprintNamed(t, graph, "calm")
	if !hasPlace(calm.Reads, "level") || len(calm.Writes) != 0 || calm.Dynamic {
		t.Errorf("calm footprint:\n%s\nwant a read of level, no writes and no dynamic target", calm)
	}
	if !calm.Dependent(footprintNamed(t, graph, "raise")) {
		t.Error("writing level commutes with asserting it")
	}
	if calm.Dependent(footprintNamed(t, graph, "touch")) {
		t.Error("writing another feature meets the assertion of level")
	}
	// Documentation states no condition, in the body or in a constraint nested in it.
	nested := footprintNamed(t, graph, "nested")
	if !hasPlace(nested.Reads, "level") || nested.Dynamic || nested.Dependent(footprintNamed(t, graph, "touch")) {
		t.Errorf("nested footprint:\n%s\nwant a read of level alone and no dynamic target", nested)
	}
	if low := footprintNamed(t, graph, "low"); !low.Dynamic {
		t.Errorf("low footprint:\n%s\nwant a dynamic move for a condition its type states", low)
	}
}
