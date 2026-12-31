package lower

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// transitionOut is the transition out of the named state at position i.
func transitionOut(t *testing.T, graph *StateGraph, state string, i int) *Transition {
	t.Helper()
	s := stateNamed(graph, state)
	if s == nil {
		t.Fatalf("state %s was not lowered", state)
	}
	transitions := graph.transitionsFrom(s)
	if i >= len(transitions) {
		t.Fatalf("state %s has %d transitions, want one at %d", state, len(transitions), i)
	}
	return transitions[i]
}

// A transition reads its guard and its source's activity, writes its effect's
// targets and the activity of the states it exits and enters; two transitions
// keeping to their own data and states are independent.
func TestTransitionFootprintsProjectGuardEffectAndActivity(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			attribute def Stop;
			state Machine {
				attribute x : Integer = 0;
				attribute y : Integer = 0;
				attribute z : Integer = 0;
				entry; then idle;
				state idle;
				transition first idle accept Go if y > 0 then busy;
				transition first idle accept Stop do assign z := 1 then quiet;
				state busy { entry action { assign x := x + 1; } }
				state quiet;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	goT := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 0)]
	stop := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 1)]
	if !hasPlace(goT.Reads, "y") || !hasPlace(goT.Reads, "idle") {
		t.Fatalf("Go reads %v, want the guard's y and the source's activity", placeNames(goT.Reads))
	}
	if !hasPlace(goT.Writes, "x") || !hasPlace(goT.Writes, "idle") || !hasPlace(goT.Writes, "busy") {
		t.Fatalf("Go writes %v, want busy's entry x and the activity of idle and busy", placeNames(goT.Writes))
	}
	// The event comes off the machine's own queue: the trigger is not a bus accept.
	if len(goT.Accepts) != 0 {
		t.Fatalf("Go accepts %v, want none", goT.Accepts)
	}
	if !hasPlace(stop.Writes, "z") || hasPlace(stop.Writes, "x") {
		t.Fatalf("Stop writes %v, want its effect's z and not busy's x", placeNames(stop.Writes))
	}
	if !strings.Contains(goT.String(), "active idle") {
		t.Fatalf("footprint renders as %q, want the activity spelt `active idle`", goT.String())
	}
	// The activity is named by the state's id in the machine, with no declaration behind it.
	idle := graph.Activity(graph.StateIDOf(stateNamed(graph, "idle")))
	if want := (MachineState{Graph: graph, ID: graph.StateIDOf(stateNamed(graph, "idle"))}); idle.State != want || idle.Name != "idle" || !idle.State.Named() {
		t.Fatalf("Activity = %+v, want idle by id", idle)
	}
	if !slices.ContainsFunc(goT.Reads, idle.Conflicts) || slices.ContainsFunc(goT.Reads, graph.Activity(graph.StateIDOf(stateNamed(graph, "quiet"))).Conflicts) {
		t.Fatalf("Go reads %v, want idle's activity by id and not quiet's", placeNames(goT.Reads))
	}
	if (MachineState{}).Named() {
		t.Fatal("the zero MachineState names a state")
	}
	// Both leave idle: dependent through its activity, as two reactions of one leaf are.
	if !goT.Dependent(stop) {
		t.Fatal("two transitions out of one state must be dependent")
	}
}

// Entering a state starts its do behavior, whose steps may run within the move: the
// transition's footprint carries the do behavior's writes beside the entry's.
func TestTransitionFootprintsCoverEnteredDoBehaviors(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			state Machine {
				attribute x : Integer = 0;
				attribute y : Integer = 0;
				attribute z : Integer = 0;
				entry; then idle;
				state idle {
					do action { assign z := z + 1; }
				}
				transition first idle accept Go then busy;
				state busy {
					entry action { assign x := x + 1; }
					do action { assign y := y + 1; }
				}
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	goT := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 0)]
	if !hasPlace(goT.Writes, "x") || !hasPlace(goT.Writes, "y") {
		t.Fatalf("Go writes %v, want busy's entry x and its do behavior's y", placeNames(goT.Writes))
	}
	if hasPlace(goT.Writes, "z") || hasPlace(goT.Reads, "z") {
		t.Fatalf("Go touches %v / %v, want nothing of the do behavior of the state it leaves", placeNames(goT.Reads), placeNames(goT.Writes))
	}
}

// Transitions in two orthogonal regions keeping to their own states and data are
// independent; one leaving the parallel composite writes every region's activity.
func TestTransitionFootprintsKeepRegionsApart(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Tick;
			attribute def Quit;
			state Machine {
				attribute a : Integer = 0;
				attribute b : Integer = 0;
				entry; then both;
				state both parallel {
					state left {
						entry; then l1;
						state l1;
						transition first l1 accept Tick do assign a := 1 then l2;
						state l2;
					}
					state right {
						entry; then r1;
						state r1;
						transition first r1 accept Tick do assign b := 1 then r2;
						state r2;
					}
				}
				transition first both accept Quit then stopped;
				state stopped;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	left := graph.TransitionFootprints()[transitionOut(t, graph, "l1", 0)]
	right := graph.TransitionFootprints()[transitionOut(t, graph, "r1", 0)]
	quit := graph.TransitionFootprints()[transitionOut(t, graph, "both", 0)]
	if left.Dependent(right) {
		t.Fatalf("region-local transitions must be independent:\nleft:\n%s\nright:\n%s", left, right)
	}
	for _, name := range []string{"both", "l1", "l2", "r1", "r2"} {
		if !hasPlace(quit.Writes, name) {
			t.Fatalf("Quit writes %v, want the activity of %s it exits", placeNames(quit.Writes), name)
		}
	}
	if !quit.Dependent(left) || !quit.Dependent(right) {
		t.Fatal("a transition leaving the composite must depend on each region's")
	}
}

// A transition into a choice covers every branch: their guards, effects and
// targets; entering a state with a completion transition queues a completion.
func TestTransitionFootprintsFollowChoiceBranchesAndCompletion(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			state Machine {
				attribute k : Integer = 0;
				attribute p : Integer = 0;
				attribute q : Integer = 0;
				entry; then idle;
				state idle;
				choice pick;
				transition first idle accept Go do assign k := k + 1 then pick;
				transition first pick if k > 1 do assign p := 1 then high;
				transition first pick if k <= 1 do assign q := 1 then low;
				state high;
				state low;
				transition first high then done;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	fp := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 0)]
	for _, name := range []string{"k", "p", "q", "high", "low", "idle"} {
		if !hasPlace(fp.Writes, name) {
			t.Fatalf("writes %v, want %s", placeNames(fp.Writes), name)
		}
	}
	if !hasPlace(fp.Reads, "k") {
		t.Fatalf("reads %v, want the branch guards' k", placeNames(fp.Reads))
	}
	if !fp.Completion {
		t.Fatal("entering high, whose completion transition fires, queues a completion")
	}
	// A pseudostate's branches are segments of the transitions into it, not moves.
	pick := graph.pseudoDecls()[0]
	for _, branch := range graph.transitionsFrom(pick) {
		if _, has := graph.TransitionFootprints()[branch]; has {
			t.Fatal("a branch out of a pseudostate has no footprint of its own")
		}
	}
	var done *ast.StateNode
	for _, state := range graph.stateDecls() {
		if graph.Completes(state) {
			done = state
		}
	}
	if done == nil {
		t.Fatal("no done vertex")
	}
}

// Firing a join runs the effect of every transition into it, so each incoming
// transition's footprint writes what all the incoming effects write.
func TestTransitionFootprintsFoldJoinIncomingEffects(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine parallel {
				attribute p : Integer = 0;
				attribute q : Integer = 0;
				state left {
					entry; then l1;
					state l1;
					transition first l1 do assign p := 1 then sync;
				}
				state right {
					entry; then r1;
					state r1;
					transition first r1 do assign q := 1 then sync;
				}
				join sync;
				transition first sync then done;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	for _, source := range []string{"l1", "r1"} {
		fp := graph.TransitionFootprints()[transitionOut(t, graph, source, 0)]
		if !hasPlace(fp.Writes, "p") || !hasPlace(fp.Writes, "q") {
			t.Fatalf("out of %s writes %v, want both incoming effects' p and q", source, placeNames(fp.Writes))
		}
	}
}

// Firing a join synchronizes every transition into it: each incoming
// transition's footprint reads the other segments' guards, triggers and sources'
// activity, and writes the activity and exit behaviors of every state the join
// leaves, the sibling regions' included, whichever state declares the join.
func TestTransitionFootprintsFoldJoinSiblingSegments(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			attribute def Tick;
			state Machine {
				attribute armed : Boolean = false;
				attribute level : Integer = 0;
				attribute x : Integer = 0;
				attribute y : Integer = 0;
				entry; then work;
				state work parallel {
					state left {
						entry; then a1;
						state a1;
						transition first a1 accept Go then sync;
					}
					state right {
						entry; then b1;
						state b1 { exit action { assign x := x + 1; } }
						transition first b1 accept Go if armed then sync;
					}
					state third {
						entry; then c1;
						state c1 { exit action { assign y := 1; } }
						transition first c1 accept when level > 1 then sync;
					}
					state fourth {
						entry; then d1;
						state d1;
						transition first d1 accept Tick do assign armed := true then d1;
					}
				}
				join sync;
				transition first sync then finished;
				state finished;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	fp := graph.TransitionFootprints()[transitionOut(t, graph, "a1", 0)]
	for _, name := range []string{"armed", "level", "b1", "c1"} {
		if !hasPlace(fp.Reads, name) {
			t.Fatalf("out of a1 reads %v, want %s: the sibling segments' guards, triggers and sources", placeNames(fp.Reads), name)
		}
	}
	for _, name := range []string{"x", "y", "a1", "b1", "c1", "d1", "left", "right", "third", "fourth", "work"} {
		if !hasPlace(fp.Writes, name) {
			t.Fatalf("out of a1 writes %v, want %s: every state the join leaves and its exits", placeNames(fp.Writes), name)
		}
	}
	tick := graph.TransitionFootprints()[transitionOut(t, graph, "d1", 0)]
	if !fp.Dependent(tick) {
		t.Fatalf("the join reads the armed Tick writes:\njoin:\n%s\ntick:\n%s", fp, tick)
	}
}

// A segment pending into a join is classified by what it does on its own: its
// trigger, guard and effect and the exits from its source up to the join's
// owner, not the other transitions out of its source, nor the owner's exit and
// the join's way out, which follow whichever segment fires first.
func TestJoinSegmentFootprintsCoverOnlyTheSegment(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			attribute def Other;
			state Machine {
				attribute a : Integer = 0;
				attribute b : Integer = 0;
				attribute log : Integer = 0;
				attribute armed : Boolean = false;
				entry; then Owner;
				state Owner parallel {
					exit action { assign log := log + 1; }
					state left {
						entry; then l1;
						state l1 { exit action { assign a := a + 1; } }
						transition first l1 accept Go do assign a := 1 then sync;
						transition first l1 accept Other do assign log := 10 then l1;
					}
					state right {
						entry; then r1;
						state r1;
						transition first r1 accept Go if armed do assign b := 2 then sync;
						transition first r1 accept Other do assign log := 20 then r1;
					}
					join sync;
					transition first sync do assign log := log + 100 then done;
				}
				state done;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	var join *ast.PseudostateNode
	for _, ps := range graph.pseudoDecls() {
		if ps.Kind == ast.PseudostateJoin {
			join = ps
		}
	}
	if join == nil {
		t.Fatal("no join lowered")
	}
	segs := []*Transition{transitionOut(t, graph, "l1", 0), transitionOut(t, graph, "r1", 0)}
	fps := graph.JoinSegmentFootprints(join, segs)
	left, right := fps[0], fps[1]
	for _, name := range []string{"a", "l1", "left"} {
		if !hasPlace(left.Writes, name) {
			t.Fatalf("the left segment writes %v, want %s: its effect and the states it exits", placeNames(left.Writes), name)
		}
	}
	if hasPlace(left.Writes, "log") || hasPlace(right.Writes, "log") {
		t.Fatalf("a segment writes log (left %v, right %v): the unrelated transitions, the owner's exit and the way out are not the segment's own", placeNames(left.Writes), placeNames(right.Writes))
	}
	if !hasPlace(right.Reads, "armed") || !hasPlace(right.Writes, "b") {
		t.Fatalf("the right segment reads %v, writes %v, want its guard read and its effect written", placeNames(right.Reads), placeNames(right.Writes))
	}
	if left.Dependent(right) {
		t.Fatalf("the segments conflict:\nleft:\n%s\nright:\n%s", left, right)
	}
	if fp := graph.TransitionFootprints()[segs[0]]; !hasPlace(fp.Writes, "log") {
		t.Fatalf("the whole transition out of l1 writes %v, want log: it follows the join out", placeNames(fp.Writes))
	}
}

// A join of the machine's own regions leaves every one of them.
func TestTransitionFootprintsFoldJoinOfTopRegions(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			state Machine parallel {
				attribute x : Integer = 0;
				state left {
					entry; then l1;
					state l1;
					transition first l1 accept Go then sync;
				}
				state right {
					entry; then r1;
					state r1 { exit action { assign x := 1; } }
					transition first r1 accept Go then sync;
				}
				state third {
					entry; then t1;
					state t1;
				}
				join sync;
				transition first sync then done;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	fp := graph.TransitionFootprints()[transitionOut(t, graph, "l1", 0)]
	for _, name := range []string{"x", "l1", "r1", "t1"} {
		if !hasPlace(fp.Writes, name) {
			t.Fatalf("out of l1 writes %v, want %s: every region is left", placeNames(fp.Writes), name)
		}
	}
	if !hasPlace(fp.Reads, "r1") {
		t.Fatalf("out of l1 reads %v, want the sibling source r1", placeNames(fp.Reads))
	}
}

// A transition into a fork covers the regions the fork omits as well as its
// branches' targets: the omitted region starts by default, so its states'
// activity, entry behavior and completion are the fork's too.
func TestTransitionFootprintsCoverForkOmittedRegions(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			attribute def Tick;
			state Machine {
				attribute k : Integer = 0;
				attribute n : Integer = 0;
				entry; then idle;
				state idle;
				state other;
				state work parallel {
					state left { state a; }
					state right { state b; }
					state third {
						entry; then c;
						state c { entry action { assign n := n + 1; } }
						transition first c then c2;
						state c2;
					}
				}
				fork split;
				transition first idle accept Go do assign k := 1 then split;
				transition first idle accept Tick do assign n := 0 then other;
				transition first split then work.left.a;
				transition first split then work.right.b;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	fork := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 0)]
	for _, name := range []string{"k", "n", "work", "a", "b", "c", "c2"} {
		if !hasPlace(fork.Writes, name) {
			t.Fatalf("writes %v, want %s", placeNames(fork.Writes), name)
		}
	}
	if !fork.Completion {
		t.Fatal("entering c, whose completion transition fires, queues a completion")
	}
	tick := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 1)]
	if hasPlace(tick.Writes, "c") || hasPlace(tick.Writes, "a") {
		t.Fatalf("Tick writes %v, want none of work's states", placeNames(tick.Writes))
	}
}

// A transition from inside a parallel composite into a fork over its regions
// restarts every region: the sibling regions' active states are exited too, so
// their activity and exit behaviors are the fork's.
func TestTransitionFootprintsCoverForkSiblingRegionExits(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			attribute def Tick;
			state Machine {
				attribute x : Integer = 0;
				attribute y : Integer = 0;
				entry; then work;
				state work parallel {
					state left {
						entry; then a;
						state a;
						state c;
						transition first a accept Go then split;
					}
					state right {
						entry; then b;
						state b { exit action { assign x := x + 1; } }
						state d;
						transition first b accept Tick do assign y := x then d;
					}
				}
				fork split;
				transition first split then work.left.c;
				transition first split then work.right.d;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	fork := graph.TransitionFootprints()[transitionOut(t, graph, "a", 0)]
	for _, name := range []string{"x", "a", "b", "c", "d"} {
		if !hasPlace(fork.Writes, name) {
			t.Fatalf("writes %v, want %s", placeNames(fork.Writes), name)
		}
	}
	if hasPlace(fork.Writes, "work") {
		t.Fatalf("writes %v, want work's own activity untouched: it stays active", placeNames(fork.Writes))
	}
	tick := graph.TransitionFootprints()[transitionOut(t, graph, "b", 0)]
	if !fork.Dependent(tick) {
		t.Fatalf("the fork exits b, whose exit writes the x Tick reads:\nfork:\n%s\ntick:\n%s", fork, tick)
	}
}

// A sealed machine numbers its behaviors and the effects of its transitions densely from
// 1, alike in two lowerings, and keeps under each ID the footprint of that behavior.
func TestBehaviorsAreNumberedAndFootprintedByID(t *testing.T) {
	const src = `
		package test {
			state Machine {
				attribute n : Integer = 0;
				attribute m : Integer = 0;
				entry; then s;
				state s {
					entry action { assign n := 1; }
					do action { assign m := n; }
					exit action { assign n := 0; }
				}
				state u;
				transition first s do action { assign m := 2; } then u;
			}
		}
	`
	lowered := func() (*StateGraph, []string) {
		graph, err := ToStateGraph(stateUsageIn(t, src), nil)
		if err != nil {
			t.Fatalf("ToStateGraph: %v", err)
		}
		var prints []string
		next := program.BehaviorID(1)
		graph.eachBehavior(func(behavior *StateBehavior) {
			if behavior.ID != next {
				t.Fatalf("behavior %d in order has ID %d", next, behavior.ID)
			}
			next++
			want, got := behaviorFootprint(graph, *behavior).String(), graph.BehaviorFootprint(*behavior).String()
			if got != want || graph.BehaviorFootprints()[behavior.ID].String() != want {
				t.Fatalf("behavior %d has the footprint\n%s\nwant its own\n%s", behavior.ID, got, want)
			}
			prints = append(prints, want)
		})
		if len(graph.BehaviorFootprints()) != int(next) {
			t.Fatalf("%d footprints for %d behaviors", len(graph.BehaviorFootprints())-1, next-1)
		}
		return graph, prints
	}
	graph, first := lowered()
	_, second := lowered()
	if len(first) != 4 || !slices.Equal(first, second) {
		t.Fatalf("two lowerings number %d and %d behaviors, want 4 alike:\n%v\n%v", len(first), len(second), first, second)
	}
	effect := transitionOut(t, graph, "s", 0).Effect
	if len(effect) != 1 || effect[0].ID != 4 || !hasPlace(graph.BehaviorFootprint(effect[0]).Writes, "m") {
		t.Fatalf("the transition's effect is %+v, want behavior 4 writing m", effect)
	}
	unnumbered := effect[0]
	unnumbered.ID = 0
	if got := graph.BehaviorFootprint(unnumbered).String(); got != first[3] {
		t.Fatalf("an unnumbered behavior has the footprint\n%s\nwant its own\n%s", got, first[3])
	}
}

// Every entry, do and exit behavior has a footprint: what its statements touch
// and the activity of the state it belongs to.
func TestBehaviorFootprintsCoverEveryBehavior(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				attribute n : Integer = 0;
				attribute m : Integer = 0;
				entry; then s;
				state s {
					entry action { assign n := 1; }
					do action { assign m := n; }
					exit action { assign n := 0; }
				}
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	s := stateNamed(graph, "s")
	behaviors := graph.behaviorsAt(s)
	do := graph.BehaviorFootprint(behaviors.Do[0])
	if !hasPlace(do.Writes, "m") || !hasPlace(do.Reads, "n") || !hasPlace(do.Reads, "s") {
		t.Fatalf("do footprint reads %v writes %v, want n and s's activity read, m written",
			placeNames(do.Reads), placeNames(do.Writes))
	}
	for _, behavior := range append(behaviors.Entry, behaviors.Exit...) {
		if id := int(behavior.ID); id == 0 || id >= len(graph.BehaviorFootprints()) {
			t.Fatalf("behavior %v has no footprint", behavior.node)
		}
	}
}

// A transition into a named terminate node carries the node body's places and the
// source's activity, and stays dynamic for the occurrence the node ends.
func TestTransitionFootprintsCoverNamedTerminateNode(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Stop;
			attribute def Go;
			part worker;
			state Machine {
				attribute alarm : Integer = 0;
				attribute level : Integer = 0;
				entry; then busy;
				state busy;
				transition first busy accept Stop then halt;
				transition first busy accept Go then quiet;
				action halt terminate worker { assign alarm := level; }
				action stop terminate;
				state quiet;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	halt := graph.TransitionFootprints()[transitionOut(t, graph, "busy", 0)]
	if !hasPlace(halt.Writes, "alarm") || !hasPlace(halt.Reads, "level") {
		t.Fatalf("Stop reads %v writes %v, want the node body's level read and alarm written",
			placeNames(halt.Reads), placeNames(halt.Writes))
	}
	if !hasPlace(halt.Writes, "busy") {
		t.Fatalf("Stop writes %v, want the activity of the state it leaves", placeNames(halt.Writes))
	}
	if !halt.Dynamic {
		t.Fatal("ending another occurrence reaches beyond the machine: the footprint must be dynamic")
	}
	halting, _ := graph.terminateBehavior(terminateNamed(t, graph, "halt"))
	if id := int(halting.ID); id == 0 || id >= len(graph.BehaviorFootprints()) {
		t.Fatal("the named terminate node's behavior has no footprint")
	}
}

// A branch out of a pseudostate into a named terminate node, taken by a transition
// whose origin is unknown, carries the node body's places and the completion entered.
func TestBranchFootprintsCoverNamedTerminateNode(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			part worker;
			state Machine {
				attribute alarm : Integer = 0;
				attribute level : Integer = 0;
				entry; then pick;
				choice pick;
				transition first pick if level > 1 then halt;
				transition first pick if level <= 1 then quiet;
				action halt terminate worker { assign alarm := level; }
				state quiet;
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	pick := graph.pseudoDecls()[0]
	halt := graph.BranchFootprints()[graph.transitionsFrom(pick)[0]]
	if !hasPlace(halt.Writes, "alarm") || !hasPlace(halt.Reads, "level") {
		t.Fatalf("halt branch reads %v writes %v, want the node body's level read and alarm written",
			placeNames(halt.Reads), placeNames(halt.Writes))
	}
	completion := graph.terminateCompletion(terminateNamed(t, graph, "halt"))
	if !hasPlace(halt.Writes, completion.Name) {
		t.Fatalf("halt branch writes %v, want the activity of the completion vertex %s", placeNames(halt.Writes), completion.Name)
	}
	if !halt.Dynamic {
		t.Fatal("ending another occurrence reaches beyond the machine: the footprint must be dynamic")
	}
	quiet := graph.BranchFootprints()[graph.transitionsFrom(pick)[1]]
	if hasPlace(quiet.Writes, "alarm") || quiet.Dynamic {
		t.Fatalf("quiet branch writes %v dynamic %v, want neither the node body nor dynamism", placeNames(quiet.Writes), quiet.Dynamic)
	}
}

func terminateNamed(t *testing.T, graph *StateGraph, name string) *ast.Usage {
	t.Helper()
	for _, usage := range namedTerminates(graph) {
		if n, _ := ast.EffectiveName(usage); n == name {
			return usage
		}
	}
	t.Fatalf("no named terminate node %q", name)
	return nil
}

// A guard reading a feature that redefines, through an alias, one valued by an
// expression reads what that expression reads, by the graph's semantic model.
func TestTransitionFootprintsFollowInheritedBindings(t *testing.T) {
	graph, err := resolvedStateGraph(t, `
		package M {
			private import ScalarValues::*;
			attribute def Go;
			state def Base {
				attribute x : Integer = 0;
				attribute y : Integer = x + 1;
			}
			alias B for Base;
			state m : Base {
				attribute :>> B::y;
				entry; then idle;
				state idle;
				transition first idle accept Go if y > 1 then busy;
				state busy;
			}
		}
	`)
	if err != nil {
		t.Fatalf("ToStateGraphWithEndpoints: %v", err)
	}
	fp := graph.TransitionFootprints()[transitionOut(t, graph, "idle", 0)]
	if !hasPlace(fp.Reads, "y") || !hasPlace(fp.Reads, "x") {
		t.Fatalf("guard reads %v, want y and the x its inherited value is computed from", placeNames(fp.Reads))
	}
}

// The steps of a transition's body name the body by the ID of its first step, a body of
// another transition by its own, and a behavior that is no step of a body names none.
func TestBodyStepsNameTheirBodyByItsFirstStep(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			state Machine {
				attribute n : Integer = 0;
				entry; then s;
				state s { entry action { assign n := 1; } }
				state u;
				state v;
				transition first s do action { assign n := 2; } then u {
					assign n := 3;
					assign n := 4;
				}
				transition first u then v {
					assign n := 5;
				}
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	var got []program.BehaviorID
	graph.eachBehavior(func(behavior *StateBehavior) {
		if (behavior.block != nil) != (behavior.StepOf != 0) {
			t.Errorf("behavior %d names body %d, a step of a body: %t", behavior.ID, behavior.StepOf, behavior.block != nil)
		}
		got = append(got, behavior.StepOf)
	})
	// The entry of s, the `do` effect, the two steps of the first body, the step of the second.
	if want := []program.BehaviorID{0, 0, 3, 3, 5}; !slices.Equal(got, want) {
		t.Errorf("the behaviors name the bodies %v, want %v", got, want)
	}
}

// Invoking a calc that writes an enclosing feature keeps that write in the transition footprint.
func TestTransitionFootprintPreservesInvokedCalcWrites(t *testing.T) {
	graph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			state Machine parallel {
				attribute x : Integer = 0;
				attribute fixed : Integer = 0;
				calc def Mutate {
					assign x := 2;
					return result : Integer = 7;
				}
				state left {
					entry; then l0;
					state l0; state l1;
					transition first l0 accept Go do assign fixed := Mutate() then l1;
				}
				state right {
					entry; then r0;
					state r0; state r1;
					transition first r0 accept Go do assign x := 1 then r1;
				}
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph: %v", err)
	}
	fps := graph.TransitionFootprints()
	left := fps[transitionOut(t, graph, "l0", 0)]
	right := fps[transitionOut(t, graph, "r0", 0)]
	if !hasPlace(left.Writes, "x") {
		t.Fatalf("calc-invoking transition writes %v, want x", placeNames(left.Writes))
	}
	if !left.Dependent(right) {
		t.Fatalf("expected calc-writing transition to conflict with independent x writer:\nleft:\n%s\nright:\n%s", left, right)
	}

	localGraph, err := ToStateGraph(stateUsageIn(t, `
		package test {
			attribute def Go;
			state Machine parallel {
				attribute x : Integer = 0;
				attribute fixed : Integer = 0;
				calc def LocalShadow {
					attribute x : Integer = 0;
					assign x := 6;
					return result : Integer = 7;
				}
				state left {
					entry; then l0;
					state l0; state l1;
					transition first l0 accept Go do assign fixed := LocalShadow() then l1;
				}
				state right {
					entry; then r0;
					state r0; state r1;
					transition first r0 accept Go do assign x := 1 then r1;
				}
			}
		}
	`), nil)
	if err != nil {
		t.Fatalf("ToStateGraph(local): %v", err)
	}
	localFPs := localGraph.TransitionFootprints()
	localLeft := localFPs[transitionOut(t, localGraph, "l0", 0)]
	localRight := localFPs[transitionOut(t, localGraph, "r0", 0)]
	if hasPlace(localLeft.Writes, "x") {
		t.Fatalf("calc-local shadowing transition exported write x: %v", placeNames(localLeft.Writes))
	}
	if localLeft.Dependent(localRight) {
		t.Fatalf("calc-local write should not conflict with enclosing x writer:\nleft:\n%s\nright:\n%s", localLeft, localRight)
	}
}

func TestConcurrentBehaviorOrderRaceFree(t *testing.T) {
	const src = `package M {
		private import ScalarValues::*;
		attribute def Dim { attribute level : Integer; }
		state def Base {
			attribute brightness : Integer = 0;
			attribute fallback : Integer = brightness + 1;
		}
		state m : Base {
			entry; then on;
			state on;
			transition first on accept d : Dim do action { assign brightness := d.level + fallback; } then on;
		}
	}`
	for range 8 {
		graph, err := resolvedStateGraph(t, src)
		if err != nil {
			t.Fatalf("resolvedStateGraph: %v", err)
		}
		tr := transitionOut(t, graph, "on", 0)
		if len(tr.Effect) == 0 || len(tr.Effect[0].Body) == 0 {
			t.Fatalf("expected non-empty transition effect body")
		}
		effect := tr.Effect[0]
		start := make(chan struct{})
		var wg sync.WaitGroup
		for range 16 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				if order := graph.BehaviorOrder(effect, effect.Body); order == nil {
					t.Errorf("BehaviorOrder returned nil")
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_ = graph.TransitionFootprints()
		}()
		close(start)
		wg.Wait()
	}
}

// Queries one after another read one isolated model; a query never reads the model
// another still holds.
func TestQuerySemanticsServesOneQueryAtATime(t *testing.T) {
	graph, err := resolvedStateGraph(t, `package M { state m { entry; then on; state on; } }`)
	if err != nil {
		t.Fatalf("resolvedStateGraph: %v", err)
	}
	first, done := graph.isolated.take(graph.resolver)
	if first.resolver != nil || first.sem != nil {
		t.Fatalf("the query's semantics were built before a query read them")
	}
	if first.names() == nil || first.sem == nil {
		t.Fatalf("the query's resolver was built without its semantic model attached")
	}
	if first.model() == nil || first.names() == graph.resolver {
		t.Fatalf("the query's semantics are not isolated from the graph's resolver")
	}
	second, doneSecond := graph.isolated.take(graph.resolver)
	if second == first || second.model() == first.model() {
		t.Errorf("two queries in flight share one semantic model")
	}
	doneSecond()
	done()
	next, doneNext := graph.isolated.take(graph.resolver)
	defer doneNext()
	if next != first {
		t.Errorf("a later query built its semantics anew, want the model the last one handed back")
	}
}

// A join's segment footprints, an unnumbered behavior's footprint and a body order asked for
// directly read names through nodes made per call: the kept semantics must not retain them.
func TestPerCallQueriesLeaveKeptSemanticsAlone(t *testing.T) {
	graph, err := resolvedStateGraph(t, `
		package M {
			attribute def Go;
			part def Flags { attribute armed : ScalarValues::Boolean = false; attribute n : ScalarValues::Integer = 0; }
			part flags : Flags;
			state m {
				attribute a : ScalarValues::Integer = 0;
				entry; then Owner;
				state Owner parallel {
					state left {
						entry; then l1;
						state l1;
						transition first l1 accept Go if M::flags::armed do assign a := M::flags::n then sync;
					}
					state right {
						entry; then r1;
						state r1;
						transition first r1 accept Go if M::flags::armed then sync;
					}
					join sync;
					transition first sync then done;
				}
				state done;
			}
		}
	`)
	if err != nil {
		t.Fatalf("resolvedStateGraph: %v", err)
	}
	var join *ast.PseudostateNode
	for _, ps := range graph.pseudoDecls() {
		if ps.Kind == ast.PseudostateJoin {
			join = ps
		}
	}
	if join == nil {
		t.Fatal("no join lowered")
	}
	segs := []*Transition{transitionOut(t, graph, "l1", 0), transitionOut(t, graph, "r1", 0)}
	if len(segs[0].Effect) != 1 || len(segs[0].Effect[0].Body) == 0 {
		t.Fatalf("the left segment's effect is %+v, want one behavior with a body", segs[0].Effect)
	}
	unnumbered := segs[0].Effect[0]
	unnumbered.ID = 0
	flow := &ActionGraph{Scope: unnumbered.Scope, resolver: graph.resolver, isolatedOf: &graph.isolated}
	queries := map[string]func() string{
		"join segment footprints": func() string {
			fps := graph.JoinSegmentFootprints(join, segs)
			return fps[0].String() + fps[1].String()
		},
		"unnumbered behavior footprint": func() string { return graph.BehaviorFootprint(unnumbered).String() },
		"body order": func() string {
			return fmt.Sprint(BodyStatementOrder(flow, unnumbered.node, unnumbered.Body).before)
		},
	}
	kept := func() int {
		own, done := graph.isolated.take(graph.resolver)
		defer done()
		return own.names().MemoSize()
	}
	for name, query := range queries {
		first := query()
		before := kept()
		for range 50 {
			if again := query(); again != first {
				t.Fatalf("%s: a later call answers %s, want the first's %s", name, again, first)
			}
		}
		if after := kept(); after != before {
			t.Errorf("%s: the kept semantics hold %d entries after 50 more calls, want the %d before them", name, after, before)
		}
	}
}
