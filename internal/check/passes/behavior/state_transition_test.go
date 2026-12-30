package behavior_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes/behavior"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// transitionDiags runs the pass alone, so what it reports is not mixed with what
// another tier reports about the same model.
func transitionDiags(t *testing.T, src string) []diag.Diagnostic {
	t.Helper()
	sf := source.New("t.sysml", []byte(src))
	p := parser.New(sf)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("unexpected parse diagnostics: %+v", p.Diagnostics)
	}
	idx := newTestIndexFromDoc("t.sysml", root)
	return behavior.StateTransitionPass{}.Run(passes.NewContext("t.sysml", idx, nil), "t.sysml", root)
}

// analyzeTransitions runs every tier, for a verdict another tier reports.
func analyzeTransitions(t *testing.T, src string) []diag.Diagnostic {
	t.Helper()
	sf := source.New("t.sysml", []byte(src))
	p := parser.New(sf)
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("unexpected parse diagnostics: %+v", p.Diagnostics)
	}
	var out []diag.Diagnostic
	for _, d := range passes.Analyze("t.sysml", root, nil, newTestIndexFromDoc("t.sysml", root)) {
		// The models here are written in our own state notation, which
		// NonstandardNotationPass warns about; the verdict under test is another
		// tier's.
		if d.Code == passes.CodeNonstandardNotation {
			continue
		}
		out = append(out, d)
	}
	return out
}

// A metadata pseudostate in a parallel state's body is not one of its regions,
// so a transition ordering it is checked like the `choice` keyword spelling.
func TestParallelStateMetadataPseudostateIsNotARegion(t *testing.T) {
	keyword := transitionDiags(t, `package test {
	state def M parallel {
		state left {
			state a;
		}
		choice pick;
		transition first pick then left.a;
	}
}`)
	metadata := transitionDiags(t, `package test {
	private import StateMachines::*;
	state def M parallel {
		state left {
			state a;
		}
		#choice state pick;
		transition first pick then left.a;
	}
}`)
	if len(keyword) != len(metadata) {
		t.Fatalf("keyword spelling got %+v, metadata spelling got %+v", keyword, metadata)
	}
	for i := range keyword {
		if keyword[i].Code != metadata[i].Code {
			t.Fatalf("diagnostic %d: keyword %s, metadata %s", i, keyword[i].Code, metadata[i].Code)
		}
		if metadata[i].Code == behavior.CodeParallelStateTransition {
			t.Fatalf("metadata spelling reported %s: %+v", behavior.CodeParallelStateTransition, metadata[i])
		}
	}
}

// A transition between real regions still misorders a parallel state when a
// metadata pseudostate sits beside them.
func TestParallelStateTransitionBetweenRegionsWithMetadataPseudostate(t *testing.T) {
	wantOneError(t, `package test {
	private import StateMachines::*;
	state def M parallel {
		state left {
			state a;
		}
		state right {
			state b;
		}
		#choice state pick;
		transition first pick then left.a;
		transition first left then right;
	}
}`, behavior.CodeParallelStateTransition, behavior.MsgParallelStateTransition)
}

// A transition between a parallel state's regions is refused by whatever name reaches them
// (SysML v2 8.3.18.5, 8.3.18.6); states of another machine are not mistaken for them.
func TestParallelStateTransitionBetweenQualifiedRegions(t *testing.T) {
	for _, src := range []string{
		`package test { state def M parallel { state a; state b; transition first M::a then M::b; } }`,
		`package test { state def M parallel { state a; state b; transition first a then M::b; } }`,
		`package test { state def M parallel { state a; state b; transition first test::M::a then b; } }`,
		`package test { state def M { state p parallel { state a; state b; transition first p::a then p::b; } } }`,
		`package test { state def M parallel { state a; state b; transition first a then b; } }`,
	} {
		wantOneError(t, src, behavior.CodeParallelStateTransition, behavior.MsgParallelStateTransition)
	}
	for _, d := range transitionDiags(t, `package test {
	state def N { state a; state b; }
	state def M parallel { state a; state b; transition first N::a then N::b; }
}`) {
		if d.Code == behavior.CodeParallelStateTransition {
			t.Fatalf("states of another machine reported as regions: %+v", d)
		}
	}
	wantClean(t, `package test { state def M parallel { state a; state b; first M::a then M::b; } }`)
	// A transition's ends are the features its chains end in, so one through another state so typed is barred too.
	const foreign = `package test { state other : M;
	state def M parallel { entry action init; state a; state b; %s } }`
	for _, src := range []string{
		`package test { state m parallel { state a; state b; transition first m.a then m.b; } }`,
		`package test { state def Top { state m parallel { state a; state b; transition first m.a then m.b; } } }`,
		`package test { state def Top { state outer { state m parallel { state a; state b; transition first outer.m.a then outer.m.b; } } } }`,
		fmt.Sprintf(foreign, `transition first other.a then other.b;`),
		fmt.Sprintf(foreign, `transition first init then other.a;`),
	} {
		wantOneError(t, src, behavior.CodeParallelStateTransition, behavior.MsgParallelStateTransition)
	}
	// For the endpoint checks a chain is one of this state's regions only through the state itself:
	// `other.a` is a vertex like any other, so the succession is read as outside a parallel state.
	wantOneError(t, fmt.Sprintf(foreign, `succession first init then other.a;`), "endpoint-not-of-machine", "not a vertex")
	wantOneError(t, fmt.Sprintf(foreign, `first init then other.a;`), "endpoint-not-of-machine", "not a vertex")
	wantClean(t, fmt.Sprintf(foreign, `junction j; succession first j then other.a;`))
	wantClean(t, `package test { state def Top { state m parallel { state a; state b; succession first m.a then m.b; } } }`)
}

// A succession between a region and something else has that other end checked, by whatever name the
// region is reached: a state of another machine is no vertex, one of this machine or its entry action is.
func TestParallelStateSuccessionChecksItsOtherEnd(t *testing.T) {
	const (
		inDefinition = `package test { state def Other { state x; } state other : Other;
	state def M parallel { state a; state b; state c { state j; } %s } }`
		inUsage = `package test { state def Other { state x; }
	state def Top { state t; state m parallel { state a; state b; %s } } }`
	)
	type form struct{ model, body, foreign string }
	spellings := func(model, body string, names ...string) []string {
		var srcs []string
		for _, name := range names {
			srcs = append(srcs, fmt.Sprintf(model, fmt.Sprintf(body, name)))
		}
		return srcs
	}
	for _, f := range []form{
		{inDefinition, `succession first %s then Other::x;`, "Other::x"},
		{inDefinition, `succession s first %s then Other::x;`, "Other::x"},
		{inDefinition, `succession first Other::x then %s;`, "Other::x"},
		{inDefinition, `first %s then Other::x;`, "Other::x"},
		{inDefinition, `succession first %s then other.x;`, "other.x"},
		{inDefinition, `first other.x then %s;`, "other.x"},
		{inUsage, `succession first %s then Other::x;`, "Other::x"},
	} {
		names := []string{"a", "M::a", "test::M::a"}
		if f.model == inUsage {
			names = []string{"a", "m::a", "Top::m::a"}
		}
		for _, src := range spellings(f.model, f.body, names...) {
			d := wantOneError(t, src, "endpoint-not-of-machine", f.foreign)
			if got := src[d.Span.Offset : d.Span.Offset+d.Span.Len]; got != f.foreign {
				t.Errorf("%s: reported at %q, want %q", src, got, f.foreign)
			}
		}
	}
	for _, f := range []form{
		{inDefinition, `entry action init; succession first init then %s;`, ""},
		{inDefinition, `succession first %s then c.j;`, ""},
		{inDefinition, `succession first %s then b;`, ""},
		{inUsage, `succession first %s then t;`, ""},
		{inUsage, `succession first t then %s;`, ""},
		{inUsage, `first %s then t;`, ""},
	} {
		names := []string{"a", "M::a"}
		if f.model == inUsage {
			names = []string{"a", "m::a"}
		}
		for _, src := range spellings(f.model, f.body, names...) {
			wantClean(t, src)
		}
	}
	// A junction that only a succession to a region leaves has no outgoing transition.
	for _, src := range spellings(inDefinition, `junction j; succession first j then %s;`, "a", "M::a") {
		wantOneError(t, src, "no-outgoing-transition", "junction j")
	}
}

// wantClean fails when the pass reports anything about a legal model, which is
// the failure mode that breaks models a modeller wrote correctly.
func wantClean(t *testing.T, src string) {
	t.Helper()
	if got := transitionDiags(t, src); len(got) != 0 {
		t.Fatalf("got %+v, want no diagnostics", got)
	}
}

// wantOneError fails unless the pass reports exactly the expected diagnostic.
func wantOneError(t *testing.T, src, code, messagePart string) diag.Diagnostic {
	t.Helper()
	got := transitionDiags(t, src)
	if len(got) != 1 {
		t.Fatalf("got %+v, want exactly one diagnostic", got)
	}
	d := got[0]
	if d.Severity != diag.SeverityError || d.Source != "state-transition" || d.Code != code {
		t.Fatalf("got %+v, want severity=error source=state-transition code=%s", d, code)
	}
	if !strings.Contains(d.Message, messagePart) {
		t.Fatalf("got message %q, want it to contain %q", d.Message, messagePart)
	}
	return d
}

// A vertex of a sibling orthogonal region belongs to the same state machine, so
// a transition crossing regions is legal (UML 2.5.1 §14.2.3.9).
func TestTransitionTargetInSiblingRegionIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		state a parallel {
			state r1 {
				entry; then i1;
				state i1;
				state x;
				succession first i1 then x;
				transition first x then r2.y;
			}
			state r2 {
				entry; then i2;
				state i2;
				state y;
				succession first i2 then y;
			}
		}
	}
}`)
}

// The same crossing written with the `region` keyword, the spelling the runtime
// conformance cases use, is legal too.
func TestTransitionTargetInSiblingRegionKeywordIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		attribute crossed;
		entry; then start;
		state start;
		state running parallel {
			state left {
				entry; then lstart;
				state lstart;
				state lidle;

				succession first lstart then lidle;
				transition first lidle then right.rtarget;
			}
			state right {
				entry; then rstart;
				state rstart;
				state ridle;
				state rtarget;

				succession first rstart then ridle;
			}
		}

		succession first start then running;
	}
}`)
}

// A vertex of another state machine is not a vertex of this one, so naming it is
// illegal however well the name resolves.
func TestTransitionTargetInUnrelatedMachineIsIllegal(t *testing.T) {
	wantOneError(t, `package test {
	state def Other { entry; then s; state s; state running; succession first s then running; }
	state def M {
		entry; then i;
		state i;
		state busy;
		succession first i then busy;
		transition first busy then Other::running;
	}
}`, behavior.CodeEndpointNotOfMachine, "Other::running")
}

// The same endpoint written as a succession is the same violation.
func TestSuccessionTargetInUnrelatedMachineIsIllegal(t *testing.T) {
	wantOneError(t, `package test {
	state def Other { entry; then s; state s; state running; succession first s then running; }
	state def M {
		entry; then i;
		state i;
		state busy;
		succession first i then busy;
		succession first busy then Other::running;
	}
}`, behavior.CodeEndpointNotOfMachine, "Other::running")
}

// A history pseudostate is a vertex the composite state owns, so a transition to
// it is legal.
func TestTransitionToHistoryIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then i;
		state i;
		state comp {
			history resume;
			entry; then ci;
			state ci;
			state cs;
			succession first ci then cs;
		}
		succession first i then comp;
		transition first comp then comp::resume;
	}
}`)
}

// An attribute is no vertex, so a transition reaching one has no target vertex.
// Endpoint resolution reports this one, so the pass must not report it twice.
func TestTransitionTargetResolvingToNonVertexIsIllegal(t *testing.T) {
	src := `package test {
	state def M {
		attribute count;
		entry; then i;
		state i;
		state busy;
		succession first i then busy;
		transition first busy then count;
	}
}`
	got := analyzeTransitions(t, src)
	if len(got) != 1 {
		t.Fatalf("got %+v, want exactly one diagnostic", got)
	}
	if got[0].Severity != diag.SeverityError || got[0].Code != "not-a-vertex" {
		t.Fatalf("got %+v, want an error coded not-a-vertex", got[0])
	}
	if len(transitionDiags(t, src)) != 0 {
		t.Fatalf("the pass reported an endpoint name resolution already reported")
	}
}

// A sourceless `accept … then` leaves the state declared before it in the same
// body (SysML v2 §7.18.3), so it has a source, and reporting it would break a
// legal model.
func TestSourcelessAcceptTransitionIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then i;
		state i;
		state busy;
		state done;
		succession first i then busy;
		state idle;
		accept go then done;
	}
}`)
}

// Several sourceless transitions after one state all leave it, and the succession
// `then state wait;` declares is looked past, as is a preceding sourceless
// transition; the shorthand is legal in a composite state's body too.
func TestSourcelessTransitionChainAndSuccessionAreLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then start;
		state start;
		then state normal;
		accept go then maintenance;
		if ready then degraded;
		state maintenance;
		accept after 5 then normal;
		state degraded {
			entry; then low;
			state low;
			accept go then high;
			state high;
		}
	}
}`)
}

// The shorthand's source is the member before it (SysML v2 §7.18.3), so as the
// first member of its body it has none, and the check reports it where the
// endpoint diagnostics report.
func TestSourcelessTransitionWithNothingBeforeIsReported(t *testing.T) {
	d := wantOneError(t, `package test {
	state def M {
		accept go then active;
		entry; then init;
		state init;
		state active;
	}
}`, behavior.CodeNoTransitionSource, "has no member before it to leave")
	if d.Message != lower.NoTransitionSourceMessage {
		t.Fatalf("got message %q, want %q", d.Message, lower.NoTransitionSourceMessage)
	}
}

// A guarded shorthand right after the body's entry action is the guarded entry
// transition of SysML v2 §7.18.3 (`EntryTransitionMember`), which the pilot
// accepts, an unguarded default among them included.
func TestGuardedEntryTransitionIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		in attribute isInitOff : Boolean;
		entry;
		if isInitOff then off;
		if not isInitOff then on;
		state off;
		state on;
	}
}`)
	wantClean(t, `package test {
	state def M {
		in attribute isInitOff : Boolean;
		entry; then off;
		if isInitOff then on;
		state off;
		state on;
	}
}`)
	wantClean(t, `package test {
	state def M {
		in attribute isInitOff : Boolean;
		entry action boot { }
		if isInitOff then off;
		then on;
		state off;
		state on;
	}
}`)
}

// An entry transition accepts a guard alone unless it has an explicit source.
func TestEntryTransitionShapeIsReported(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		entry action boot { }
		accept go then active;
		state active;
	}
}`, behavior.CodeEntryTransitionShape, "A transition with an accepter must have a state as its source")
	wantOneError(t, `package test {
	state def M {
		entry; then init;
		accept go then active;
		state init;
		state active;
	}
}`, behavior.CodeEntryTransitionShape, "A transition with an accepter must have a state as its source")
	wantOneError(t, `package test {
	state def M {
		entry;
		if true do action mark then active;
		state active;
	}
}`, behavior.CodeEntryTransitionShape, "a shorthand transition out of an entry action may carry a guard at most")
	wantOneError(t, `package test {
	state def M {
		entry;
		if true then pick;
		fork pick;
		state active;
	}
}`, behavior.CodeEntryTransitionTarget, "reaches the fork pick")
	wantOneError(t, `package test {
	state def M {
		entry action boot { }
		transition boot accept go then active;
		state active;
	}
}`, behavior.CodeAccepterSourceNotState, behavior.MsgAccepterSourceNotState)
	wantClean(t, `package test {
	action def mark;
	state def M {
		entry action boot { }
		transition boot do action mark then active;
		state active;
	}
}`)
}

func TestEntryActionTransitionIntoChoiceIsClean(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry action boot { }
		transition boot then pick;
		choice pick;
		transition first pick then active;
		state active;
	}
}`)
}

// The member before the shorthand is an entry action or an attribute rather than
// a vertex, which the check names in modelling terms.
func TestSourcelessTransitionAfterANonVertexIsReported(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		entry; then init;
		state init;
		attribute count : Integer = 0;
		accept go then active;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex, "leaves the attribute usage count, the member declared before it")
	wantOneError(t, `package test {
	state def M {
		entry; then init;
		state init;
		first init then active;
		accept go then done;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex, "leaves an unnamed succession usage, the member declared before it, which is not a state")
	// The pilot's grammar chains the shorthand straight off the usage it leaves: a
	// parameter, a written succession or documentation between them is what it leaves.
	wantOneError(t, `package test {
	part def V;
	state def M {
		entry; then init;
		state init;
		in v : V;
		accept go then active;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex, "leaves the in parameter v, the member declared before it")
	wantOneError(t, `package test {
	state def M {
		entry; then init;
		state init;
		succession first init then active;
		accept go then done;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex, "leaves an unnamed succession usage, the member declared before it")
	// A pseudostate is a vertex, but not the state usage the rule names; only a
	// transition naming it as `first` leaves it, whatever the shorthand carries.
	wantOneError(t, `package test {
	state def M {
		entry; then init;
		state init;
		transition first init then pick;
		choice pick;
		accept go then active;
		transition first pick then active;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex,
		"leaves the choice pick, the member declared before it, which is a pseudostate rather than a state (SysML v2 7.18.3): write `transition first pick … then …;` to leave it")
	wantOneError(t, `package test {
	state def M {
		attribute ready : Boolean = true;
		entry; then init;
		state init;
		transition first init then sync;
		join sync;
		if ready then active;
		transition first sync then active;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex, "leaves the join sync, the member declared before it, which is a pseudostate rather than a state")
	wantOneError(t, `package test {
	state def M {
		entry; then init;
		state init;
		doc /* Serviced, then back to normal. */
		accept go then active;
		state active;
	}
}`, behavior.CodeTransitionSourceNotVertex, "leaves the documentation, the member declared before it")
}

// A region of a parallel state before the shorthand is not a state the machine
// can leave, and the diagnostic says which kind of member it is.
func TestSourcelessTransitionAfterARegionIsReported(t *testing.T) {
	wantOneError(t, `package test {
	attribute def Go;
	state def M {
		entry; then p;
		state p parallel {
			state r1 {
				entry; then a;
				state a;
			}
			accept Go then r2.b;
			state r2 {
				entry; then b;
				state b;
			}
		}
	}
}`, behavior.CodeTransitionSourceNotVertex,
		"leaves the state usage r1, the member declared before it, which is an orthogonal region of a parallel state")
}

// A junction no transition leaves routes a transition reaching it nowhere, which
// no cycle check finds, since the chain reaching it is acyclic.
func TestJunctionChainTerminatingNowhereIsIllegal(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		entry; then i;
		state i;
		state busy;
		junction j;
		succession first i then busy;
		transition first busy then j;
	}
}`, behavior.CodeNoOutgoingTransition, "junction j has no outgoing transition")
}

// A junction a transition does leave routes onward, so it is legal — the check
// above must rest on the missing transition, not on the junction itself.
func TestJunctionWithOutgoingTransitionIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then i;
		state i;
		state busy;
		state done;
		junction j;
		succession first i then busy;
		transition first busy then j;
		transition first j then done;
	}
}`)
}

// Sibling regions may declare same-named junctions, so a dead end is reported by
// the declaration it is: one region's `pick then …` says nothing about the other's.
func TestDeadEndJunctionIsReportedBesideASameNamedOneThatRoutes(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		state both parallel {
			state left {
				state lidle;
				state ldone;
				junction pick;
				succession first lidle then pick;
				succession first pick then ldone;
			}
			state right {
				state ridle;
				junction pick;
				succession first ridle then pick;
			}
		}
	}
}`, behavior.CodeNoOutgoingTransition, "junction pick has no outgoing transition")
}

// A succession is an outgoing transition too, so a junction one leaves is legal.
func TestJunctionLeftBySuccessionIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then i;
		state i;
		state busy;
		state done;
		junction j;
		succession first i then busy;
		transition first busy then j;
		succession first j then done;
	}
}`)
}

// A one-ended `first marker;` is a marker, not a vertex, and the parser now
// rejects one outside an action body outright (see the negative parser tests).

// In a state body `first X then Y;` is the succession X -> Y that `succession
// first X then Y;` spells with its keyword, so its ends are checked as vertices
// and the body's `first` designates no initial state.
func TestStateBodyFirstIsASuccession(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then a;
		state a;
		state b;
		state c { state c1; state c2; first c1 then c2; }
		first a then b;
		first b then c.c1;
		first c then done;
	}
}`)
	for _, spelling := range []string{"first a then count;", "succession first a then count;"} {
		got := endpointDiags(t, `package test {
	state def M {
		entry; then a;
		state a;
		attribute count;
		`+spelling+`
	}
}`)
		if len(got) != 1 || !strings.Contains(got[0].Message, "count is not a state or pseudostate") {
			t.Errorf("%s: got %+v, want the target reported as no vertex", spelling, got)
		}
	}
}

// A one-ended `first X;` orders nothing in a state body, whose members are
// vertices rather than a token flow, so the parser rejects it outright (see
// the negative parser tests).

// A final state is a vertex, so a transition to one is legal.
func TestTransitionToFinalStateIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry; then i;
		state i;
		state busy;
		succession first i then busy;
		transition first busy then done;
	}
}`)
}

// A machine written as a usage is checked like one written as a definition.
func TestStateUsageMachineIsChecked(t *testing.T) {
	wantOneError(t, `package test {
	state def Other { entry; then s; state s; state running; succession first s then running; }
	state machine {
		entry; then i;
		state i;
		state busy;
		succession first i then busy;
		transition first busy then Other::running;
	}
}`, behavior.CodeEndpointNotOfMachine, "Other::running")
}

// The machine's entry action stands in for a start pseudostate, so a transition
// naming it as a source is legal (an ordinary action is rejected by name
// resolution, see resolve.TestResolveEndpointOrdinaryActionIsNotAVertex).
func TestTransitionOutOfEntryActionIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry action start { }
		transition start then busy;
		state busy;
		state done;
		transition first busy then done;
	}
}`)
}

// An entry action stands in for a start pseudostate in the completion shape,
// guarded or not: a triggered transition is an edge between two vertices, and
// an entry action is none. A trigger names the accepter rule, which is the
// specific reading of the same rejection.
func TestTriggeredTransitionOutOfEntryActionIsRejected(t *testing.T) {
	src := `package test {
	state def M {
		entry action begin { }
		transition begin accept Warning then busy;
		state busy;
	}
	}`
	d := wantOneError(t, src, behavior.CodeAccepterSourceNotState, behavior.MsgAccepterSourceNotState)
	if d.Message != behavior.MsgAccepterSourceNotState {
		t.Fatalf("message = %q, want %q", d.Message, behavior.MsgAccepterSourceNotState)
	}
	at := src[d.Span.Offset : d.Span.Offset+d.Span.Len]
	if at != "accept Warning" {
		t.Fatalf("reported at %q, want the trigger span %q", at, "accept Warning")
	}
	wantClean(t, `package test {
	state def M {
		in attribute c : Boolean;
		entry action begin { }
		transition begin if c then busy;
		transition begin if not c then idle;
		state busy;
		state idle;
	}
}`)
}

func TestTriggeredTransitionOutOfEntryActionIntoRoutingPseudostateKeepsAccepterDiagnostic(t *testing.T) {
	for _, tc := range []struct {
		name        string
		pseudostate string
	}{
		{name: "junction", pseudostate: "junction"},
		{name: "choice", pseudostate: "choice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package test {
	state def M {
		entry action begin { }
		transition begin accept Warning then route;
		` + tc.pseudostate + ` route;
		transition first route then active;
		state active;
	}
}`
			d := wantOneError(t, src, behavior.CodeAccepterSourceNotState, behavior.MsgAccepterSourceNotState)
			if d.Message != behavior.MsgAccepterSourceNotState {
				t.Fatalf("message = %q, want %q", d.Message, behavior.MsgAccepterSourceNotState)
			}
			at := src[d.Span.Offset : d.Span.Offset+d.Span.Len]
			if at != "accept Warning" {
				t.Fatalf("reported at %q, want the trigger span %q", at, "accept Warning")
			}
		})
	}
}

// Nothing transitions into an entry action.
func TestTransitionIntoEntryActionIsNotAVertex(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		entry action begin { }
		transition begin then busy;
		state busy;
		transition busy then begin;
	}
}`, behavior.CodeEndpointNotOfMachine, "begin")
}

// Only the body a transition is written in lends it an entry action to leave: a
// name reaching another state's is not a start designation, and lowering agrees.
func TestTransitionOutOfAnotherStatesEntryActionIsNotAVertex(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		state a { entry action begin { } }
		state b;
		transition a.begin then b;
	}
}`, behavior.CodeEndpointNotOfMachine, "begin")
}

// A transition out of an entry action may target a junction or choice route.
func TestEntryActionTransitionIntoJunctionIsClean(t *testing.T) {
	wantClean(t, `package test {
	state def M {
		entry action begin { }
		transition begin then j;
		junction j;
		state b;
		transition first j then b;
	}
}`)
}

func TestEntryActionTransitionIntoJunctionInAnotherBodyIsReported(t *testing.T) {
	wantOneError(t, `package test {
	state def M {
		entry action begin { }
		transition begin then inner::route;
		state inner {
			junction route;
			state active;
			transition route then active;
		}
	}
}`, behavior.CodeEntryTransitionTarget, "not a state or junction/choice route the body can start in")
}

// TestImplicitSourcePseudostateBothSpellings: a sourceless transition hangs
// the same diagnostic on a pseudostate whether it is spelled with the keyword
// or with the StateMachines metadata the fixes write.
func TestImplicitSourcePseudostateBothSpellings(t *testing.T) {
	for _, tc := range []struct{ name, decl string }{
		{"keyword", "join sync;"},
		{"metadata", "#StateMachines::junction state sync;"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package test {
	state def M {
		entry; then init;
		state init;
		transition first init then sync;
		` + tc.decl + `
		transition then active;
		state active;
	}
}`
			var hits int
			for _, d := range transitionDiags(t, src) {
				if d.Code == behavior.CodeTransitionSourceNotVertex {
					hits++
				}
			}
			if hits != 1 {
				t.Errorf("got %d %s findings, want 1", hits, behavior.CodeTransitionSourceNotVertex)
			}
		})
	}
}

// TestImplicitSourceLocalAliasPseudostate: a sourceless transition reads the
// local-alias spelling of a pseudostate the same as the direct one.
func TestImplicitSourceLocalAliasPseudostate(t *testing.T) {
	for _, tc := range []struct{ name, decl string }{
		{"direct", "#StateMachines::junction state sync;"},
		{"alias", "#localJoin state sync { alias localJoin for StateMachines::JunctionMetadata; }"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := `package test {
	state def M {
		entry; then init;
		state init;
		transition first init then sync;
		` + tc.decl + `
		transition then active;
		state active;
	}
}`
			var hits int
			for _, d := range transitionDiags(t, src) {
				if d.Code == behavior.CodeTransitionSourceNotVertex {
					hits++
				}
			}
			if hits != 1 {
				t.Errorf("got %d %s findings, want 1", hits, behavior.CodeTransitionSourceNotVertex)
			}
		})
	}
}
