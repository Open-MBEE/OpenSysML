package runtime

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// lampBulb materializes a Bulb over lampSource and answers the document root with it.
func lampBulb(t *testing.T) (*symbols.Scope, *Context, *Instance) {
	t.Helper()
	idx, _, ctx := buildRuntimeWithLibraries(t, "lamp.sysml", parseAndBuild(t, lampSource))
	root := idx.DocumentRoot("lamp.sysml")
	bulb, err := ctx.Instantiate(resolveSymbol(t, root, "Bulb"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	return root, ctx, bulb
}

// dispatchTo posts a signal to the bulb and lets its machine dispatch it.
func dispatchTo(t *testing.T, root *symbols.Scope, ctx *Context, bulb *Instance, signal string, args map[string]Value) {
	t.Helper()
	msg, err := ctx.SignalMessage(resolveSymbol(t, root, signal), args, bulb)
	if err != nil {
		t.Fatalf("SignalMessage(%s): %v", signal, err)
	}
	ctx.PostMessage(msg)
	behavior, ok := bulb.ExhibitedState()
	if !ok {
		t.Fatalf("object #%d exhibits no machine", bulb.ID)
	}
	if err := behavior.State.ProcessNextEvent(); err != nil {
		t.Fatalf("ProcessNextEvent(%s): %v", signal, err)
	}
}

// lampLeaf is the active leaf of the bulb's machine.
func lampLeaf(t *testing.T, bulb *Instance) string {
	t.Helper()
	behavior, ok := bulb.ExhibitedState()
	if !ok {
		t.Fatalf("object #%d exhibits no machine", bulb.ID)
	}
	return activeLeaf(behavior.State)
}

// lampBrightness is the brightness the bulb's machine holds.
func lampBrightness(t *testing.T, bulb *Instance) string {
	t.Helper()
	behavior, ok := bulb.ExhibitedState()
	if !ok {
		t.Fatalf("object #%d exhibits no machine", bulb.ID)
	}
	return FormatValue(behavior.State.StateData()["brightness"])
}

// imageInto takes an image of the objects and materializes it into a fresh
// context over the same model, answering that context.
func imageInto(t *testing.T, ctx *Context, objects ...*Instance) *Context {
	t.Helper()
	img, err := ctx.Image(objects...)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	dst := NewContext(ctx.Model(), 10000)
	if err := img.Materialize(dst); err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	return dst
}

func TestHeldImageImportRemapsMessageSerialsBeforeAccept(t *testing.T) {
	_, ctx, bulb := lampBulb(t)
	ctx.PostMessage(Message{Object: bulb.ID, SignalType: "Ping"})
	ctx.messages = append(ctx.messages, Message{Object: bulb.ID, SignalType: "Ping"})
	img, err := ctx.Image(bulb)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}

	trace := NewTraceRecorder()
	dst := NewContext(ctx.Model(), 10000)
	dst.SetTrace(trace)
	dst.PostMessage(Message{SignalType: "Ping"})
	if records := trace.Records(); len(records) != 1 || records[0].Kind != TraceSend || records[0].Message != 1 {
		t.Fatalf("destination trace = %+v, want a send of serial 1", records)
	}
	if err := img.Materialize(dst); err != nil {
		t.Fatalf("Materialize: %v", err)
	}

	messages := dst.PendingMessages()
	if len(messages) != 3 || messages[0].Serial != 1 || messages[1].Serial != 2 || messages[2].Serial != 0 {
		t.Fatalf("messages = %+v, want destination serial 1, imported serial 2, and imported serial 0", messages)
	}
	accepted, ok := dst.takeMessage(func(msg Message) bool { return msg.Serial == 2 })
	if !ok {
		t.Fatal("could not take the imported message")
	}
	trace.RecordAccept(TraceOrigin{}, accepted.Serial, accepted.SignalType, nil)
	records := trace.Records()
	if len(records) != 2 || records[0].Message != 1 || records[1].Kind != TraceAccept || records[1].Message != 2 {
		t.Fatalf("trace records = %+v, want send serial 1 and accept serial 2", records)
	}
	dst.PostMessage(Message{SignalType: "Pong"})
	if got := dst.PendingMessages()[len(dst.PendingMessages())-1].Serial; got != 3 {
		t.Errorf("next message serial = %d, want 3", got)
	}
}

// A held entry survives a portable image: the copy remains at the same entry
// boundary and finishes with the same result as the source.
func TestHeldImageCarriesAnEntryBoundary(t *testing.T) {
	const source = `
		private import ScalarValues::*;
		item def Ping;
		state Machine {
			attribute hits : Integer = 0;
			entry; then start;
			state start;
			state working {
				attribute :>> isRunToCompletion = false;
				state step {
					entry action count { assign hits := hits + 1; }
				}
				entry action { send new Ping() to Machine; } then step;
			}
			state done;
			transition first working accept Ping then done;
			succession first start then working;
		}
		part def Host { exhibit state machine : Machine; }
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "held-entry.sysml", parseAndBuild(t, source))
	hostSym := resolveSymbol(t, idx.DocumentRoot("held-entry.sysml"), "Host")
	host, err := ctx.materialize(hostSym, 0, nil, "")
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	decls := ctx.classifierBehaviorsOf(hostSym)
	if len(decls) != 1 {
		t.Fatalf("Host has %d classifier behaviors, want one", len(decls))
	}
	behaviors, err := ctx.attachClassifierBehavior(host, decls[0])
	if err != nil {
		t.Fatalf("attachClassifierBehavior: %v", err)
	}
	for _, behavior := range behaviors {
		behavior.binding = 0
		host.behaviors = append(host.behaviors, behavior)
	}
	ctx.objectBehaviors = append(ctx.objectBehaviors, behaviors...)
	state, ok := host.ExhibitedState()
	if !ok {
		t.Fatal("Host exhibits no state machine")
	}
	if err := state.State.ProcessNextEvent(); err != nil {
		t.Fatalf("ProcessNextEvent: %v", err)
	}
	if !state.State.HoldsEntry() {
		t.Fatal("source did not stop at an entry boundary")
	}

	dst := imageInto(t, ctx, host)
	copied, ok := dst.Instance(host.ID)
	if !ok {
		t.Fatalf("destination has no Host #%d", host.ID)
	}
	copiedBehavior, ok := copied.ExhibitedState()
	if !ok {
		t.Fatal("copy exhibits no state machine")
	}
	if !copiedBehavior.State.HoldsEntry() {
		t.Fatal("imaged copy lost its held entry")
	}
	if err := copiedBehavior.State.RunToQuiescence(); err != nil {
		t.Fatalf("RunToQuiescence(copy): %v", err)
	}
	if err := state.State.RunToQuiescence(); err != nil {
		t.Fatalf("RunToQuiescence(source): %v", err)
	}
	if got, want := FormatValue(copiedBehavior.State.StateData()["hits"]), FormatValue(state.State.StateData()["hits"]); got != want {
		t.Fatalf("copy hits = %s, source hits = %s", got, want)
	}
	if got, want := copiedBehavior.State.stateVisits, state.State.stateVisits; !slices.Equal(got, want) {
		t.Fatalf("copy visits = %v, source visits = %v", got, want)
	}
}

// A held entry and a pending do action carry the transition that entered them
// through a portable image: resumed in the copy, the substate's entry and the do
// behaviors still read the payload the transition accepted.
func TestHeldImageCarriesTheEnteringFiring(t *testing.T) {
	const source = `
		private import ScalarValues::*;
		attribute def Level { attribute n : Integer; }
		state def Machine {
			attribute did : Integer = 0;
			attribute entered : Integer = 0;
			attribute innerDid : Integer = 0;
			entry; then idle;
			state idle;
			state work {
				attribute :>> isRunToCompletion = false;
				do { in level : Integer = raise.l.n ?? 99; assign did := level; }
				entry; then inner;
				state inner {
					entry action { in level : Integer = raise.l.n ?? 99; assign entered := level; }
					do { in level : Integer = raise.l.n ?? 99; assign innerDid := level; }
				}
			}
			transition raise first idle accept l : Level then work;
		}
		part def Host { exhibit state machine : Machine; }
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "entering-firing.sysml", parseAndBuild(t, source))
	root := idx.DocumentRoot("entering-firing.sysml")
	host, err := ctx.Instantiate(resolveSymbol(t, root, "Host"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	dispatchTo(t, root, ctx, host, "Level", map[string]Value{"n": integerValue(7)})
	machine := lampMachine(t, host)
	if !machine.HoldsEntry() {
		t.Fatal("source did not stop at work's entry boundary")
	}
	if len(machine.doActions) != 1 || machine.doActions[0].run != nil {
		t.Fatalf("do actions %v, want work's do behavior pending", machine.doActions)
	}

	dst := imageInto(t, ctx, host)
	copied, ok := dst.Instance(host.ID)
	if !ok {
		t.Fatalf("destination has no Host #%d", host.ID)
	}
	imaged := lampMachine(t, copied)
	if !imaged.HoldsEntry() {
		t.Fatal("imaged copy lost its held entry")
	}
	for name, exec := range map[string]*StateExecutor{"copy": imaged, "source": machine} {
		if err := exec.RunToQuiescence(); err != nil {
			t.Fatalf("RunToQuiescence(%s): %v", name, err)
		}
		if got := activeLeaf(exec); got != "inner" {
			t.Errorf("%s is at %s, want inner", name, got)
		}
		for _, attr := range []string{"did", "entered", "innerDid"} {
			if got := FormatValue(exec.StateData()[attr]); got != "7" {
				t.Errorf("%s %s = %s, want 7: the entering transition's payload", name, attr, got)
			}
		}
	}
}

// A state machine that fired a transition is imaged as it stands: the copy is the
// same object under the same identity in the other context, in the same state,
// and goes on from there as the original does — while neither sees the other's moves.
func TestHeldImageCarriesAMovedStateMachine(t *testing.T) {
	root, src, bulb := lampBulb(t)
	dispatchTo(t, root, src, bulb, "go", nil)
	if got := lampLeaf(t, bulb); got != "on" {
		t.Fatalf("state after go = %s, want on", got)
	}
	if err := src.Pristine(bulb); err == nil {
		t.Fatal("a bulb whose machine fired reads as pristine")
	}

	dst := imageInto(t, src, bulb)
	copied, held := dst.Instance(bulb.ID)
	if !held || copied == bulb || copied.Type != bulb.Type {
		t.Fatalf("Instance(#%d) in the destination = %v, %v; want an object of its own of the same type", bulb.ID, copied, held)
	}
	if got := lampLeaf(t, copied); got != "on" {
		t.Errorf("the copy is at %s, want on as imaged", got)
	}
	var hse *heldStateError
	if err := dst.Pristine(copied); !errors.As(err, &hse) || !strings.Contains(err.Error(), "has moved") {
		t.Errorf("Pristine(copy) = %v, want the moved machine refused as in the source", err)
	}
	if next := dst.ids.next; next <= bulb.ID {
		t.Errorf("the destination's next identity is %d, want past the imaged #%d", next, bulb.ID)
	}

	level := map[string]Value{"level": integerValue(7)}
	dispatchTo(t, root, src, bulb, "Dim", level)
	dispatchTo(t, root, dst, copied, "Dim", level)
	for name, obj := range map[string]*Instance{"source": bulb, "copy": copied} {
		if got := lampLeaf(t, obj); got != "dimmed" {
			t.Errorf("%s at %s after Dim, want dimmed", name, got)
		}
		if got := lampBrightness(t, obj); got != "7" {
			t.Errorf("%s brightness = %s after Dim 7, want 7", name, got)
		}
	}

	// Only the copy's clock advances: the source's machine stays dimmed.
	if _, err := dst.Advance(5); err != nil {
		t.Fatalf("Advance(copy): %v", err)
	}
	if got := lampLeaf(t, copied); got != "off" {
		t.Errorf("the copy is at %s after 5 s, want off", got)
	}
	if got := lampLeaf(t, bulb); got != "dimmed" {
		t.Errorf("the source moved to %s with the copy's clock, want dimmed", got)
	}
	if src.clock.now != 0 {
		t.Errorf("the source's clock reads %v, want 0", src.clock.now)
	}
}

// A fresh object's image is pristine where the object is: the copy's execution is
// as its start left it.
func TestHeldImageOfAFreshObjectIsPristine(t *testing.T) {
	_, src, bulb := lampBulb(t)
	if err := src.Pristine(bulb); err != nil {
		t.Fatalf("Pristine(fresh bulb) = %v, want admitted", err)
	}
	dst := imageInto(t, src, bulb)
	copied, _ := dst.Instance(bulb.ID)
	if err := dst.Pristine(copied); err != nil {
		t.Errorf("Pristine(copy of a fresh bulb) = %v, want admitted", err)
	}
	if got := lampLeaf(t, copied); got != "off" {
		t.Errorf("the copy is at %s, want off", got)
	}
}

const waiterSource = `
	package test {
		part def Waiter {
			attribute woken: Integer = 0;
			perform action await {
				first start;
				action heard accept g : Integer;
				action mark { assign woken := g; }
				done;
				succession first start then heard;
				succession first heard then mark;
				succession first mark then done;
			}
		}
	}
`

// A run draws its choices under the policy set when it started, whatever is set
// later; the copy's run draws under that policy too, from the generator's position,
// not under the destination's.
func TestHeldImageCarriesTheRunsSchedulePolicy(t *testing.T) {
	idx, _, src := buildRuntimeWithLibraries(t, "lamp.sysml", parseAndBuild(t, lampSource))
	root := idx.DocumentRoot("lamp.sysml")
	seeded := mustPolicy(t, "seed:7")
	mustSchedule(t, src, seeded)
	bulb, err := src.Instantiate(resolveSymbol(t, root, "Bulb"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	dispatchTo(t, root, src, bulb, "go", nil)
	mustSchedule(t, src, mustPolicy(t, "declared"))
	machine, _ := bulb.ExhibitedState()
	if got := machine.State.driven.state.scheduler.policy; got != seeded {
		t.Fatalf("the source's run draws under %s, want %s from its start", got, seeded)
	}

	dst := imageInto(t, src, bulb)
	copied, _ := dst.Instance(bulb.ID)
	image, _ := copied.ExhibitedState()
	run := image.State.driven.state
	if run == nil || run.scheduler == nil {
		t.Fatalf("the copy's machine has no run of its own: %v", run)
	}
	if run.scheduler.policy != seeded {
		t.Errorf("the copy's run draws under %s, want %s as the source's does (the destination's is %s)",
			run.scheduler.policy, seeded, dst.Schedule())
	}
	if run.scheduler.pcg == nil || *run.scheduler.pcg != *machine.State.driven.state.scheduler.pcg {
		t.Error("the copy's generator is not at the source's position")
	}
	if run.scheduler.rng == nil {
		t.Error("the copy's seeded run has no generator to draw from")
	}
}

const drawingRollerSource = `
	private import ScalarValues::*;
	private import RandomFunctions::*;
	attribute def go;
	state def Roller {
		attribute first : Real = 0.0;
		attribute second : Real = 0.0;
		entry; then idle;
		state idle;
		transition idle_once first idle accept go do assign first := uniform(0.0, 1.0) then once;
		state once;
		transition once_twice first once accept go do assign second := uniform(0.0, 1.0) then twice;
		state twice;
	}
	part def Die { exhibit state roll : Roller; }
`

// rollerDraw is the value the die's machine holds under name.
func rollerDraw(t *testing.T, die *Instance, name string) Value {
	t.Helper()
	behavior, ok := die.ExhibitedState()
	if !ok {
		t.Fatalf("object #%d exhibits no machine", die.ID)
	}
	return behavior.State.StateData()[name]
}

// A run's modeled draws continue in the copy where the source's stopped: the copy's
// next draw is the source's next, not its first over again, whatever the destination
// seeds — under the model seed and under a `seed:<n>` schedule alike.
func TestHeldImageCarriesTheModeledStream(t *testing.T) {
	seeds := map[string]func(*Context){
		"model seed": func(ctx *Context) { ctx.SetModelSeed(11) },
		"schedule seed": func(ctx *Context) {
			mustSchedule(t, ctx, mustPolicy(t, "seed:7"))
		},
	}
	for name, seed := range seeds {
		t.Run(name, func(t *testing.T) {
			idx, _, src := buildRuntimeWithLibraries(t, "roller.sysml", parseAndBuild(t, drawingRollerSource))
			root := idx.DocumentRoot("roller.sysml")
			seed(src)
			die, err := src.Instantiate(resolveSymbol(t, root, "Die"))
			if err != nil {
				t.Fatalf("Instantiate: %v", err)
			}
			dispatchTo(t, root, src, die, "go", nil)
			first := rollerDraw(t, die, "first")

			dst := imageInto(t, src, die)
			if _, set := dst.ModelSeed(); set || dst.Schedule() != DefaultSchedulePolicy {
				t.Fatalf("the destination seeds its runs itself: %v", dst.Schedule())
			}
			dispatchTo(t, root, src, die, "go", nil)
			second := rollerDraw(t, die, "second")
			if first == second {
				t.Fatalf("the source drew %v twice", first)
			}

			copied, _ := dst.Instance(die.ID)
			dispatchTo(t, root, dst, copied, "go", nil)
			if got := rollerDraw(t, copied, "second"); got != second {
				t.Errorf("the copy drew %v for its second, want the source's %v (its first was %v)", got, second, first)
			}
			if draws := dst.DrawsTaken(); len(draws) != 1 || ConstValue(draws[0].Value) != second {
				t.Errorf("the destination recorded %v, want the one draw the copy made", draws)
			}
		})
	}
}

// A run following a witness is bound to its context: the image refuses it as
// errImageBound rather than restart the witness in the copy.
func TestHeldImageRefusesARunFollowingAWitness(t *testing.T) {
	idx, _, src := buildRuntimeWithLibraries(t, "roller.sysml", parseAndBuild(t, drawingRollerSource))
	root := idx.DocumentRoot("roller.sysml")
	src.SetModelSeed(11)
	die, err := src.Instantiate(resolveSymbol(t, root, "Die"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	dispatchTo(t, root, src, die, "go", nil)
	dispatchTo(t, root, src, die, "go", nil)
	witness := Witness{Draws: src.DrawsTaken()}

	replaying := NewContext(src.Model(), 10000)
	mustSchedule(t, replaying, ReplayOf(witness))
	replayed, err := replaying.Instantiate(resolveSymbol(t, root, "Die"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	dispatchTo(t, root, replaying, replayed, "go", nil)
	if got, want := rollerDraw(t, replayed, "first"), rollerDraw(t, die, "first"); got != want {
		t.Fatalf("the replay drew %v for its first, want the witness's %v", got, want)
	}
	var bound *HeldImageError
	if _, err := replaying.Image(replayed); !errors.Is(err, errImageBound) || !errors.As(err, &bound) || bound.ID != replayed.ID {
		t.Errorf("Image over a run following a witness = %v, want errImageBound naming #%d", err, replayed.ID)
	}
}

// A performed action parked at an accept is imaged with its token where it parked:
// the copy takes the message it awaits in the other context and writes its own object.
// Parking there is where the start left it, so the object stays pristine.
func TestHeldImageCarriesAParkedAction(t *testing.T) {
	model, resolver, root := parseAndBuildModel(t, waiterSource)
	pkg := resolveSymbol(t, root, "test")
	src := NewContext(typedModel(model, resolver), 10000)
	waiter, err := src.Instantiate(resolveSymbol(t, pkg.Scope, "Waiter"))
	if err != nil {
		t.Fatalf("Instantiate Waiter: %v", err)
	}
	if err := src.Pristine(waiter); err != nil {
		t.Fatalf("Pristine(waiter parked by its start) = %v, want admitted", err)
	}

	dst := imageInto(t, src, waiter)
	copied, _ := dst.Instance(waiter.ID)
	behavior, ok := copied.behavior("await")
	if !ok || behavior.Action == nil {
		t.Fatalf("the copy performs no await action, behaviors: %v", copied.Behaviors())
	}
	if behavior.Action.State() != StateWaiting {
		t.Fatalf("the copy's await is %v, want waiting at its accept", behavior.Action.State())
	}
	tokens := behavior.Action.Tokens()
	if len(tokens) != 1 || tokens[0].Wait == nil || tokens[0].Wait.ParamName != "g" {
		t.Fatalf("the copy's tokens = %+v, want one parked at the accept of g", tokens)
	}

	nine := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 9}}
	dst.PostMessage(Message{SignalType: "Integer", Object: copied.ID, Value: &nine})
	if err := behavior.Action.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion(copy): %v", err)
	}
	if behavior.Action.State() != StateCompleted {
		t.Errorf("the copy's await is %v after its message, want completed", behavior.Action.State())
	}
	if got := featureInt(t, dst, copied, "woken"); got != 9 {
		t.Errorf("the copy's woken = %d, want 9", got)
	}
	if got := featureInt(t, src, waiter, "woken"); got != 0 {
		t.Errorf("the source's woken = %d after the copy's message, want 0", got)
	}
	if original, _ := waiter.behavior("await"); original.Action.State() != StateWaiting {
		t.Errorf("the source's await is %v, want still waiting", original.Action.State())
	}
}

// A repeated performed action's image binds each copied behavior its own
// occurrence: the run feature holds one distinct occurrence per performance.
func TestHeldImageCarriesDistinctRepeatedOccurrences(t *testing.T) {
	const source = `
		private import ScalarValues::*;
		part def Performer {
			attribute visits : Integer = 0;
			perform action run[2] {
				action heard accept g : Integer;
				first start then heard;
			}
		}
	`
	idx, _, src := buildRuntimeWithLibraries(t, "repeated-performer.sysml", parseAndBuild(t, source))
	performer, err := src.Instantiate(resolveSymbol(t, idx.DocumentRoot("repeated-performer.sysml"), "Performer"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	assertDistinctRunOccurrences(t, src, performer)

	dst := imageInto(t, src, performer)
	copied, _ := dst.Instance(performer.ID)
	assertDistinctRunOccurrences(t, dst, copied)
}

// lampMachine is the machine the bulb exhibits.
func lampMachine(t *testing.T, bulb *Instance) *StateExecutor {
	t.Helper()
	behavior, ok := bulb.ExhibitedState()
	if !ok {
		t.Fatalf("object #%d exhibits no machine", bulb.ID)
	}
	return behavior.State
}

// runTo posts a signal to the bulb and runs its machine to quiescence: a
// breakpoint pauses a run, not a single dispatch.
func runTo(t *testing.T, root *symbols.Scope, ctx *Context, bulb *Instance, signal string, args map[string]Value) {
	t.Helper()
	msg, err := ctx.SignalMessage(resolveSymbol(t, root, signal), args, bulb)
	if err != nil {
		t.Fatalf("SignalMessage(%s): %v", signal, err)
	}
	ctx.PostMessage(msg)
	if err := lampMachine(t, bulb).RunToQuiescence(); err != nil {
		t.Fatalf("RunToQuiescence(%s): %v", signal, err)
	}
}

// A machine paused at a breakpoint is imaged as its debugger left it: the copy is
// suspended at the same breakpoint, keeps the breakpoints set and the transitions
// fired, and the destination's clock does not move it until it is resumed. A copy
// taken before the breakpoint is reached carries the breakpoint and pauses at it.
func TestHeldImageCarriesAPausedStateMachine(t *testing.T) {
	root, src, bulb := lampBulb(t)
	machine := lampMachine(t, bulb)
	dimmed := machine.vertexRef(stateNamed(t, machine, "dimmed"))
	machine.SetBreakpointOn(dimmed)
	machine.KeepFired(true)
	level := map[string]Value{"level": integerValue(7)}

	early := imageInto(t, src, bulb)
	earlyCopy, _ := early.Instance(bulb.ID)
	runTo(t, root, early, earlyCopy, "go", nil)
	runTo(t, root, early, earlyCopy, "Dim", level)
	if got := lampMachine(t, earlyCopy).PausedVertex(); got != dimmed {
		t.Errorf("the copy imaged before the breakpoint paused at %v, want dimmed: the breakpoint was not carried", got)
	}

	runTo(t, root, src, bulb, "go", nil)
	runTo(t, root, src, bulb, "Dim", level)
	if got := machine.PausedVertex(); got != dimmed || machine.State() != StateSuspended {
		t.Fatalf("the source paused at %v in state %v, want dimmed, suspended", got, machine.State())
	}
	fired := machine.FiredTransitions()

	dst := imageInto(t, src, bulb)
	copied, _ := dst.Instance(bulb.ID)
	imaged := lampMachine(t, copied)
	if imaged.State() != StateSuspended || imaged.PausedVertex() != dimmed {
		t.Errorf("the copy is %v paused at %v, want suspended at dimmed as imaged", imaged.State(), imaged.PausedVertex())
	}
	if got := imaged.FiredTransitions(); !slices.Equal(got, fired) || imaged.FiredCount() != len(fired) {
		t.Errorf("the copy fired %v, want the source's %v", got, fired)
	}
	if got := imaged.FiredSince(len(fired) - 1); len(got) != 1 || got[0] != fired[len(fired)-1] {
		t.Errorf("FiredSince(last) = %v, want the last firing alone", got)
	}
	if got := imaged.FiredTransitions(); len(got) != 1 || imaged.FiredCount() != len(fired) {
		t.Errorf("after FiredSince(last) the copy keeps %v of %d, want the last firing alone, still counting %d", got, imaged.FiredCount(), len(fired))
	}

	if _, err := dst.Advance(5); err != nil {
		t.Fatalf("Advance(imaged): %v", err)
	}
	if got := lampLeaf(t, copied); got != "dimmed" {
		t.Errorf("the paused copy moved to %s with the clock, want held at dimmed until resumed", got)
	}
	if err := imaged.RunToQuiescence(); err != nil {
		t.Fatalf("RunToQuiescence(imaged): %v", err)
	}
	if got := lampLeaf(t, copied); got != "off" {
		t.Errorf("the resumed copy is at %s, want off after 5 s", got)
	}
	if !imaged.PausedVertex().IsZero() {
		t.Errorf("the resumed copy still reads paused at %v", imaged.PausedVertex())
	}
	if imaged.FiredCount() != len(fired)+1 {
		t.Errorf("the copy fired %d transitions, want the imaged %d and dim_out", imaged.FiredCount(), len(fired))
	}

	// The copy resumed from the breakpoint it was imaged at; the source holds it still.
	if got := lampLeaf(t, bulb); got != "dimmed" || machine.PausedVertex() != dimmed {
		t.Errorf("the source is at %s paused at %v, want dimmed, paused at dimmed", got, machine.PausedVertex())
	}
	if machine.FiredCount() != len(fired) {
		t.Errorf("the source fired %d transitions after the copy resumed, want %d", machine.FiredCount(), len(fired))
	}
	runTo(t, root, dst, copied, "go", nil)
	runTo(t, root, dst, copied, "Dim", level)
	if imaged.PausedVertex() != dimmed {
		t.Errorf("the copy reached dimmed again without pausing: the breakpoint was not carried")
	}
}

// An action paused at a breakpoint set by identity is imaged as its debugger left
// it: the copy is suspended at the same node in its flow, keeps the breakpoint and
// the successions kept and counted, and runs on from the pause independently of
// the source.
func TestHeldImageCarriesAPausedAction(t *testing.T) {
	model, resolver, root := parseAndBuildModel(t, waiterSource)
	pkg := resolveSymbol(t, root, "test")
	src := NewContext(typedModel(model, resolver), 10000)
	waiter, err := src.Instantiate(resolveSymbol(t, pkg.Scope, "Waiter"))
	if err != nil {
		t.Fatalf("Instantiate Waiter: %v", err)
	}
	await := func(t *testing.T, obj *Instance) *ActionExecutor {
		t.Helper()
		behavior, ok := obj.behavior("await")
		if !ok || behavior.Action == nil {
			t.Fatalf("object #%d performs no await action, behaviors: %v", obj.ID, obj.Behaviors())
		}
		return behavior.Action
	}
	nine := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 9}}
	action := await(t, waiter)
	mark := actionNodeNamed(t, action, "mark")
	action.ReplaceBreakpointsAt([]NodeBreakpoint{breakpointAt(t, action, nil, mark)})
	action.KeepTraversals(true)

	early := imageInto(t, src, waiter)
	earlyCopy, _ := early.Instance(waiter.ID)
	early.PostMessage(Message{SignalType: "Integer", Object: earlyCopy.ID, Value: &nine})
	if err := await(t, earlyCopy).RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion(early copy): %v", err)
	}
	if bp, ok := await(t, earlyCopy).PausedBreakpoint(); !ok || bp.Node.Node() != mark {
		t.Errorf("the copy imaged before the breakpoint paused at %+v, %v; want mark: the breakpoint was not carried", bp, ok)
	}

	src.PostMessage(Message{SignalType: "Integer", Object: waiter.ID, Value: &nine})
	if err := action.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion: %v", err)
	}
	if bp, ok := action.PausedBreakpoint(); !ok || bp.Node.Node() != mark || action.State() != StateSuspended {
		t.Fatalf("the source paused at %+v, %v in state %v; want mark, suspended", bp, ok, action.State())
	}
	// start then heard was taken before the debugger asked for the record, so only
	// heard then mark is kept, though both are counted.
	traversals, taken := action.Traversals(), action.TraversalCount()
	if len(traversals) != 1 || taken != 2 {
		t.Fatalf("the source keeps %d of %d successions, want heard then mark of start then heard, heard then mark", len(traversals), taken)
	}

	dst := imageInto(t, src, waiter)
	copied, _ := dst.Instance(waiter.ID)
	imaged := await(t, copied)
	if imaged.State() != StateSuspended || imaged.PausedAt() != "mark" {
		t.Errorf("the copy is %v paused at %q, want suspended at mark as imaged", imaged.State(), imaged.PausedAt())
	}
	if bp, ok := imaged.PausedBreakpoint(); !ok || bp.Node.Node() != mark || len(bp.Within) != 0 {
		t.Errorf("the copy's PausedBreakpoint() = %+v, %v, want mark in the action's own flow", bp, ok)
	}
	if got := imaged.Traversals(); imaged.TraversalCount() != taken || !traversalsEqual(got, traversals) {
		t.Errorf("the copy took %v of %d, want the source's %v of %d", got, imaged.TraversalCount(), traversals, taken)
	}
	if got := imaged.TraversalsSince(1); len(got) != 1 || got[0].Edge != traversals[0].Edge {
		t.Errorf("TraversalsSince(1) = %v, want the last succession alone", got)
	}
	if got := imaged.TraversalsSince(taken); got != nil || len(imaged.Traversals()) != 0 || imaged.TraversalCount() != taken {
		t.Errorf("TraversalsSince(%d) = %v leaving %d kept of %d, want nil, none, %d", taken, got, len(imaged.Traversals()), imaged.TraversalCount(), taken)
	}

	if err := imaged.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion(imaged): %v", err)
	}
	if imaged.State() != StateCompleted {
		t.Errorf("the resumed copy is %v, want completed", imaged.State())
	}
	if _, ok := imaged.PausedBreakpoint(); ok {
		t.Error("the completed copy still reads paused")
	}
	if got := featureInt(t, dst, copied, "woken"); got != 9 {
		t.Errorf("the copy's woken = %d, want 9", got)
	}
	if got := imaged.Traversals(); imaged.TraversalCount() != taken+1 || len(got) != 1 || ActionNodeName(got[0].Flow.DeclOf(got[0].Edge.SourceID)) != "mark" {
		t.Errorf("the copy took %d successions keeping %v, want the imaged %d and mark then done, keeping that one", imaged.TraversalCount(), got, taken)
	}
	if action.State() != StateSuspended || action.TraversalCount() != taken {
		t.Errorf("the source is %v after %d successions once the copy ran on, want still suspended after %d", action.State(), action.TraversalCount(), taken)
	}
	if got := featureInt(t, src, waiter, "woken"); got != 0 {
		t.Errorf("the source's woken = %d, want 0", got)
	}
}

func TestHeldImageCarriesRepeatedActionBarrier(t *testing.T) {
	const source = `package test {
		private import ScalarValues::*;
		part def Repeater {
			attribute c : Integer = 0;
			perform action run {
				first start then a;
				action a[3] {
					first start then wait;
					action wait accept g : Integer;
					then increment;
					action increment { assign c := c + 1; }
					then done;
				}
				then done;
			}
		}
	}`
	index, _, src := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, source))
	repeater, err := src.Instantiate(findSymbolByName(index.DocumentRoot("<test>"), "Repeater", ast.DefPart))
	if err != nil {
		t.Fatalf("Instantiate Repeater: %v", err)
	}
	behavior, ok := repeater.behavior("run")
	if !ok || behavior.Action == nil {
		t.Fatal("Repeater has no run action")
	}
	action := behavior.Action
	var repeated ast.Node
	for _, node := range flowDecls(action.Graph()) {
		if ActionNodeName(node) == "a" {
			repeated = node
			break
		}
	}
	if repeated == nil {
		t.Fatal("run graph has no repeated a step")
	}
	for i := 0; i < 20 && action.State() != StateWaiting; i++ {
		if err := action.Step(); err != nil {
			t.Fatalf("Step(source): %v", err)
		}
	}
	if action.State() != StateWaiting {
		t.Fatalf("source action state = %v, want waiting at repeated accepts", action.State())
	}
	repetitions := repetitionsForNode(action.root, repeated)
	if len(repetitions) != 1 {
		t.Fatalf("source repetition groups = %d, want one", len(repetitions))
	}
	repetition := repetitions[0]
	if repetition == nil || repetition.remaining != 3 || len(repetition.live) != 3 {
		t.Fatalf("source repetition barrier = %+v, want three live performances", repetition)
	}

	dst := imageInto(t, src, repeater)
	copied, ok := dst.Instance(repeater.ID)
	if !ok {
		t.Fatal("image has no copied Repeater")
	}
	imagedBehavior, ok := copied.behavior("run")
	if !ok || imagedBehavior.Action == nil {
		t.Fatal("copied Repeater has no run action")
	}
	imagedRepetitions := repetitionsForNode(imagedBehavior.Action.root, repeated)
	if len(imagedRepetitions) != 1 {
		t.Fatalf("imaged repetition groups = %d, want one", len(imagedRepetitions))
	}
	imagedRepetition := imagedRepetitions[0]
	if imagedRepetition == nil || imagedRepetition.remaining != 3 || len(imagedRepetition.live) != 3 {
		t.Fatalf("imaged repetition barrier = %+v, want three live performances", imagedRepetition)
	}
	value := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 1}}
	for i := 0; i < 3; i++ {
		dst.PostMessage(Message{SignalType: "Integer", Object: copied.ID, Value: &value})
	}
	if err := imagedBehavior.Action.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion(imaged): %v", err)
	}
	if got := featureInt(t, dst, copied, "c"); got != 3 {
		t.Errorf("imaged c = %d, want 3", got)
	}
}

func TestHeldImageCarriesConcurrentRepeatedActionBarriers(t *testing.T) {
	const source = `package test {
		private import ScalarValues::*;
		part def Repeater {
			attribute c : Integer = 0;
			perform action run {
				first start then split;
				fork split;
				action left;
				action right;
				merge joined;
				action p;
				action a[2] {
					first start then wait;
					action wait accept g : Integer;
					then increment;
					action increment { assign c := c + 1; }
					then done;
				}
				succession first split then left;
				succession first split then right;
				succession first left then joined;
				succession first right then joined;
				succession first joined then p;
				succession first [1] p then [2] a;
				succession first a then done;
			}
		}
	}`
	index, _, src := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, source))
	repeater, err := src.Instantiate(findSymbolByName(index.DocumentRoot("<test>"), "Repeater", ast.DefPart))
	if err != nil {
		t.Fatalf("Instantiate Repeater: %v", err)
	}
	behavior, ok := repeater.behavior("run")
	if !ok || behavior.Action == nil {
		t.Fatal("Repeater has no run action")
	}
	action := behavior.Action
	var repeated ast.Node
	for _, node := range flowDecls(action.Graph()) {
		if ActionNodeName(node) == "a" {
			repeated = node
			break
		}
	}
	if repeated == nil {
		t.Fatal("run graph has no repeated a step")
	}
	for i := 0; i < 100; i++ {
		if len(repetitionsForNode(action.root, repeated)) == 2 && action.State() == StateWaiting {
			break
		}
		if err := action.Step(); err != nil {
			t.Fatalf("Step(source): %v", err)
		}
	}
	repetitions := repetitionsForNode(action.root, repeated)
	if len(repetitions) != 2 {
		t.Fatalf("source repetition groups = %d, want two", len(repetitions))
	}
	for _, repetition := range repetitions {
		if repetition.remaining != 2 || len(repetition.live) != 2 {
			t.Fatalf("source repetition barrier = %+v, want two live performances", repetition)
		}
	}
	if action.State() != StateWaiting {
		t.Fatalf("source action state = %v, want waiting at repeated accepts", action.State())
	}

	dst := imageInto(t, src, repeater)
	copied, ok := dst.Instance(repeater.ID)
	if !ok {
		t.Fatal("image has no copied Repeater")
	}
	imagedBehavior, ok := copied.behavior("run")
	if !ok || imagedBehavior.Action == nil {
		t.Fatal("copied Repeater has no run action")
	}
	imagedRepetitions := repetitionsForNode(imagedBehavior.Action.root, repeated)
	if len(imagedRepetitions) != 2 {
		t.Fatalf("imaged repetition groups = %d, want two", len(imagedRepetitions))
	}
	for _, repetition := range imagedRepetitions {
		if repetition.remaining != 2 || len(repetition.live) != 2 {
			t.Fatalf("imaged repetition barrier = %+v, want two live performances", repetition)
		}
	}
	value := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 1}}
	for i := 0; i < 4; i++ {
		dst.PostMessage(Message{SignalType: "Integer", Object: copied.ID, Value: &value})
	}
	if err := imagedBehavior.Action.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion(imaged): %v", err)
	}
	if got := featureInt(t, dst, copied, "c"); got != 4 {
		t.Errorf("imaged c = %d, want 4", got)
	}
}

func TestHeldImageCarriesNestedUnorderedRepeatedActionBarriers(t *testing.T) {
	const source = `package test {
		private import ScalarValues::*;
		part def Repeater {
			attribute c : Integer = 0;
			perform action run {
				action a[2] {
					action x { assign c := c + 1; }
					action y {
						first start then wait;
						action wait accept g : Integer;
						then increment;
						action increment { assign c := c + 1; }
						then done;
					}
				}
			}
		}
	}`
	index, _, src := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, source))
	repeater, err := src.Instantiate(findSymbolByName(index.DocumentRoot("<test>"), "Repeater", ast.DefPart))
	if err != nil {
		t.Fatalf("Instantiate Repeater: %v", err)
	}
	behavior, ok := repeater.behavior("run")
	if !ok || behavior.Action == nil {
		t.Fatal("Repeater has no run action")
	}
	action := behavior.Action
	var repeated ast.Node
	for _, node := range flowDecls(action.Graph()) {
		if ActionNodeName(node) == "a" {
			repeated = node
			break
		}
	}
	if repeated == nil {
		t.Fatal("run graph has no repeated a step")
	}
	for i := 0; i < 100; i++ {
		repetitions := repetitionsForNode(action.root, repeated)
		if len(repetitions) == 1 && repetitions[0].remaining == 2 &&
			len(repetitions[0].live) == 2 && action.State() == StateWaiting {
			break
		}
		if err := action.Step(); err != nil {
			t.Fatalf("Step(source): %v", err)
		}
	}
	repetitions := repetitionsForNode(action.root, repeated)
	if len(repetitions) != 1 {
		t.Fatalf("source repetition groups = %d, want one", len(repetitions))
	}
	group := repetitions[0]
	if group.remaining != 2 || len(group.live) != 2 {
		t.Fatalf("source repetition barrier = %+v, want two live performances", group)
	}
	for _, performance := range group.live {
		if performance.live != 1 {
			t.Errorf("source repeated performance has %d nested tokens, want its accept token still live", performance.live)
		}
	}
	if action.State() != StateWaiting {
		t.Fatalf("source action state = %v, want waiting at nested accepts", action.State())
	}

	dst := imageInto(t, src, repeater)
	copied, ok := dst.Instance(repeater.ID)
	if !ok {
		t.Fatal("image has no copied Repeater")
	}
	imagedBehavior, ok := copied.behavior("run")
	if !ok || imagedBehavior.Action == nil {
		t.Fatal("copied Repeater has no run action")
	}
	imagedRepetitions := repetitionsForNode(imagedBehavior.Action.root, repeated)
	if len(imagedRepetitions) != 1 || imagedRepetitions[0].remaining != 2 ||
		len(imagedRepetitions[0].live) != 2 {
		t.Fatalf("imaged repetition barriers = %+v, want one two-performance barrier", imagedRepetitions)
	}
	for _, performance := range imagedRepetitions[0].live {
		if performance.live != 1 {
			t.Errorf("imaged repeated performance has %d nested tokens, want its accept token still live", performance.live)
		}
	}
	value := Value{Kind: ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 1}}
	for i := 0; i < 2; i++ {
		dst.PostMessage(Message{SignalType: "Integer", Object: copied.ID, Value: &value})
	}
	if err := imagedBehavior.Action.RunToCompletion(); err != nil {
		t.Fatalf("RunToCompletion(imaged): %v", err)
	}
	if got := featureInt(t, dst, copied, "c"); got != 4 {
		t.Errorf("imaged c = %d, want 4", got)
	}
}

func repetitionsForNode(frame *actionFrame, node ast.Node) []*stepRepetition {
	var found []*stepRepetition
	for _, state := range frame.repeats {
		if state.at.Node() == node {
			found = append(found, state)
		}
	}
	return found
}

// traversalsEqual reports whether a and b record the same successions by the same tokens.
func traversalsEqual(a, b []Traversal) bool {
	return slices.EqualFunc(a, b, func(x, y Traversal) bool {
		return x.Token == y.Token && x.Edge == y.Edge && slices.Equal(x.Within, y.Within)
	})
}

// An image is refused, by its typed reason, where the state cannot be carried: a
// context inside a step, an object of another context, a destination holding the
// identity or past the image's instant, a feature being written, a value of a body, a destroyed root.
func TestHeldImageRefusesWhatItCannotCarry(t *testing.T) {
	root, src, bulb := lampBulb(t)
	src.runDepth++
	if _, err := src.Image(bulb); !errors.Is(err, ErrSnapshotMidRun) {
		t.Errorf("Image inside a step = %v, want ErrSnapshotMidRun", err)
	}
	src.runDepth--

	other := NewContext(src.Model(), 10000)
	if _, err := other.Image(bulb); !errors.Is(err, errImageRoot) {
		t.Errorf("Image of another context's object = %v, want errImageRoot", err)
	}

	img, err := src.Image(bulb)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	taken := imageInto(t, src, bulb)
	var hie *HeldImageError
	if err := img.Materialize(taken); !errors.Is(err, errImageIdentityTaken) || !errors.As(err, &hie) || hie.ID != bulb.ID {
		t.Errorf("Materialize over a held identity = %v, want errImageIdentityTaken naming #%d", err, bulb.ID)
	}
	if err := img.Materialize(src); !errors.Is(err, errImageIdentityTaken) {
		t.Errorf("Materialize into the source = %v, want errImageIdentityTaken", err)
	}
	ahead := NewContext(src.Model(), 10000)
	ahead.clock.now = 5
	if err := img.Materialize(ahead); !errors.Is(err, errImageClock) {
		t.Errorf("Materialize into a context at t=5 = %v, want errImageClock", err)
	}
	if n := len(ahead.instances); n != 0 {
		t.Errorf("the refused materialization left %d objects behind", n)
	}

	// A feature being written is state bound to the context writing it.
	src.instances[bulb.ID].FeatureValues["lamp"].changing = true
	if _, err := src.Image(bulb); !errors.Is(err, errImageBound) || !errors.As(err, &hie) || hie.ID != bulb.ID {
		t.Errorf("Image over a feature being written = %v, want errImageBound naming #%d", err, bulb.ID)
	}
	src.instances[bulb.ID].FeatureValues["lamp"].changing = false

	// A value closed over the run that made it names what no other context holds.
	inBody := Value{Kind: ValFunction, ref: &functionValue{
		shape:     &loadedCalc{Calc: &program.Calc{Sym: &symbols.Symbol{Name: "inBody"}, Name: "inBody"}},
		enclosing: []frame{{vars: map[string]Value{"k": integerValue(1)}, run: 1}},
	}}
	src.instances[bulb.ID].FeatureValues["lamp"].Value = inBody
	var notPortable *notPortableError
	if _, err := src.Image(bulb); !errors.As(err, &notPortable) || !errors.As(err, &hie) || hie.ID != bulb.ID {
		t.Errorf("Image over a function of a body = %v, want a notPortableError naming #%d", err, bulb.ID)
	}

	// A destroyed object is no longer one to sweep on: the image refuses it as a root.
	plain, err := src.Instantiate(resolveSymbol(t, root, "Plain"))
	if err != nil {
		t.Fatalf("Instantiate(Plain): %v", err)
	}
	if err := src.destroy(plain); err != nil {
		t.Fatalf("destroy: %v", err)
	}
	if _, err := src.Image(plain); !errors.Is(err, errOccurrenceDestroyed) || !errors.As(err, &hie) || hie.ID != plain.ID {
		t.Errorf("Image of a destroyed object = %v, want errOccurrenceDestroyed naming #%d", err, plain.ID)
	}
}

// A message in flight naming an object the context does not hold — as its event
// occurrence, or the port it reached — is errImageRoot naming that object, whether the
// message is bound for an object of the closure or open to any consumer; the image
// panics on none of them.
func TestHeldImageRefusesAMessageNamingAnObjectNotHeld(t *testing.T) {
	root, src, bulb := lampBulb(t)
	dispatchTo(t, root, src, bulb, "go", nil)
	sound := slices.Clone(src.messages)
	for _, tc := range []struct {
		name string
		msg  Message
	}{
		{"event occurrence of a message to the bulb", Message{Object: bulb.ID, SignalType: "go", EventObject: 404}},
		{"port of a message to the bulb", Message{Object: bulb.ID, SignalType: "go", PortID: 404}},
		{"event occurrence of an open message", Message{SignalType: "go", EventObject: 404}},
		{"port of an open message", Message{SignalType: "go", PortID: 404}},
	} {
		src.messages = append(slices.Clone(sound), tc.msg)
		_, err := src.Image(bulb)
		var hie *HeldImageError
		if !errors.Is(err, errImageRoot) || !errors.As(err, &hie) || !strings.Contains(err.Error(), "object #404") {
			t.Errorf("Image with the %s not held = %v, want errImageRoot naming #404", tc.name, err)
		}
	}
	src.messages = sound
	if _, err := src.Image(bulb); err != nil {
		t.Errorf("Image with the messages as they were = %v, want taken", err)
	}
}

// The messages open to any consumer are the shared bus, which only an execution
// reads: the image of a closure running no behavior leaves them be, so an open message
// carrying what no image can — or naming objects of its own — does not keep a written
// plain object from sweeping; a closure with an execution carries them as before.
func TestHeldImageOfABehaviorlessClosureLeavesTheBusBe(t *testing.T) {
	root, src, bulb := lampBulb(t)
	plain, err := src.Instantiate(resolveSymbol(t, root, "Plain"))
	if err != nil {
		t.Fatalf("Instantiate(Plain): %v", err)
	}
	inBody := Value{Kind: ValFunction, ref: &functionValue{
		shape:     &loadedCalc{Calc: &program.Calc{Sym: &symbols.Symbol{Name: "inBody"}, Name: "inBody"}},
		enclosing: []frame{{vars: map[string]Value{"k": integerValue(1)}, run: 1}},
	}}
	src.PostMessage(Message{SignalType: "go", Payload: map[string]Value{"k": inBody}})
	src.PostMessage(Message{SignalType: "go", EventObject: bulb.ID})

	img, err := src.Image(plain)
	if err != nil {
		t.Fatalf("Image of a plain object beside an open message it cannot carry = %v, want taken", err)
	}
	if len(img.messages) != 0 || img.Holds(bulb.ID) {
		t.Errorf("the plain object's image carries %d messages and holds the bulb: %v; want none and no", len(img.messages), img.Holds(bulb.ID))
	}
	dst := NewContext(src.Model(), 10000)
	if err := img.Materialize(dst); err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	if n := len(dst.messages); n != 0 {
		t.Errorf("the destination has %d messages in flight, want none", n)
	}

	var notPortable *notPortableError
	if _, err := src.Image(bulb); !errors.As(err, &notPortable) {
		t.Errorf("Image of the bulb, whose machine reads the bus = %v, want a notPortableError", err)
	}
}

// A materialization that fails after its objects stand — here on the last message
// carried — leaves the destination as it found it: no object, behavior, identity,
// counter, clock or run of the image stays behind, and the image goes in whole next time.
func TestHeldImageMaterializeFailsWhole(t *testing.T) {
	root, src, bulb := lampBulb(t)
	dispatchTo(t, root, src, bulb, "go", nil)
	if _, err := src.Advance(2); err != nil {
		t.Fatalf("Advance: %v", err)
	}
	img, err := src.Image(bulb)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	if len(img.behaviors) == 0 || img.clock != 2 {
		t.Fatalf("the image carries %d behaviors at t=%v, want a machine at t=2", len(img.behaviors), img.clock)
	}
	sound := img.messages
	inBody := Value{Kind: ValFunction, ref: &functionValue{
		shape:     &loadedCalc{Calc: &program.Calc{Sym: &symbols.Symbol{Name: "inBody"}, Name: "inBody"}},
		enclosing: []frame{{vars: map[string]Value{"k": integerValue(1)}, run: 1}},
	}}
	img.messages = append(slices.Clone(sound), Message{Object: bulb.ID, SignalType: "go", Payload: map[string]Value{"k": inBody}})

	dst := NewContext(src.Model(), 10000)
	before := destinationStateOf(dst)
	var notPortable *notPortableError
	if err := img.Materialize(dst); !errors.As(err, &notPortable) {
		t.Fatalf("Materialize with a message it cannot carry = %v, want a notPortableError", err)
	}
	if after := destinationStateOf(dst); after != before {
		t.Errorf("the failed materialization changed the destination:\n before %+v\n after  %+v", before, after)
	}

	// A destination on a sequence another context took ahead of it holds what it
	// took, not the sequence's high-water mark, once the failed materialization is undone.
	ahead := NewContext(src.Model(), 10000)
	ahead.claimID(99)
	shared := NewContext(src.Model(), 10000)
	shared.AdoptIdentities(ahead)
	if shared.ids.next != 100 || shared.took.high != 1 {
		t.Fatalf("the shared sequence is at %d with the destination's mark at %d, want 100 and 1", shared.ids.next, shared.took.high)
	}
	before = destinationStateOf(shared)
	if err := img.Materialize(shared); !errors.As(err, &notPortable) {
		t.Fatalf("Materialize into the shared sequence = %v, want a notPortableError", err)
	}
	if after := destinationStateOf(shared); after != before {
		t.Errorf("the failed materialization changed the destination on a shared sequence:\n before %+v\n after  %+v", before, after)
	}

	img.messages = sound
	if err := img.Materialize(dst); err != nil {
		t.Fatalf("Materialize after the failure: %v", err)
	}
	copied, ok := dst.Instance(bulb.ID)
	if !ok {
		t.Fatalf("the destination holds no #%d", bulb.ID)
	}
	if got := lampLeaf(t, copied); got != "on" {
		t.Errorf("the copy's state = %s, want on", got)
	}
	if dst.clock.now != 2 {
		t.Errorf("the destination's clock = %v, want 2", dst.clock.now)
	}
}

// The identities a carry-over set aside for connectors not materialized again are the
// image's too: the destination hands none of them out, so a connector asked for after
// the materialization takes its identity back; a destination already holding an object
// under one refuses the image whole.
func TestHeldImageKeepsTheIdentitiesSetAsideForConnectors(t *testing.T) {
	src := strings.Replace(adoptConnectSrc, "connect a.p to b.q;", "connect a.p to b.q; connection c connect a.p to b.q;", 1)
	prev := contextOver(t, src)
	obj, err := prev.Instantiate(lookupOne(t, prev.Resolver().Index(), "Demo::Sys"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, err := obj.OwnedConnectors(prev); err != nil {
		t.Fatalf("OwnedConnectors: %v", err)
	}
	fvInstance(t, prev, obj, "c")
	shapes := prev.ShapesOf(obj)
	ctx := contextOver(t, src+"\npart def Widget;")
	if _, err := ctx.Adopt(prev, shapes, obj); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	kept := obj.KeptConnectorIDs()
	if len(kept) != 2 {
		t.Fatalf("KeptConnectorIDs() = %v after the carry-over, want the two connectors", kept)
	}
	img, err := ctx.Image(obj)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	widget := lookupOne(t, ctx.Resolver().Index(), "Widget")

	dst := NewContext(ctx.Model(), 10000)
	if err := img.Materialize(dst); err != nil {
		t.Fatalf("Materialize: %v", err)
	}
	copied, ok := dst.Instance(obj.ID)
	if !ok {
		t.Fatalf("the destination holds no #%d", obj.ID)
	}
	if got := copied.KeptConnectorIDs(); !slices.Equal(got, kept) {
		t.Fatalf("the copy's KeptConnectorIDs() = %v, want %v", got, kept)
	}
	for range kept {
		made, err := dst.Instantiate(widget)
		if err != nil {
			t.Fatalf("Instantiate: %v", err)
		}
		if slices.Contains(kept, made.ID) {
			t.Errorf("the destination handed out #%d, an identity set aside for a connector", made.ID)
		}
	}
	for _, id := range kept {
		conn, err := copied.RestoreConnector(dst, id)
		if err != nil {
			t.Fatalf("RestoreConnector(%d): %v", id, err)
		}
		if conn == nil || conn.ID != id || len(conn.Ends) != 2 {
			t.Fatalf("RestoreConnector(%d) = %v, want the connector under that identity", id, conn)
		}
		port := fvInstance(t, dst, copied, "a", "p")
		if end := conn.Ends[0].Value; !holdsObject(end, port.ID) {
			t.Errorf("connector %d's end holds %v, want the port object %d of the copy", id, end, port.ID)
		}
	}

	taken := NewContext(ctx.Model(), 10000)
	taken.claimID(kept[0] - 1)
	holder, err := taken.Instantiate(widget)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if holder.ID != kept[0] {
		t.Fatalf("the holder is #%d, want #%d", holder.ID, kept[0])
	}
	before := destinationStateOf(taken)
	err = img.Materialize(taken)
	var imageErr *HeldImageError
	if !errors.Is(err, errImageIdentityTaken) || !errors.As(err, &imageErr) || imageErr.ID != obj.ID {
		t.Fatalf("Materialize into a context holding #%d = %v, want errImageIdentityTaken about #%d", kept[0], err, obj.ID)
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("connector #%d set aside", kept[0])) {
		t.Errorf("Materialize = %v, want it to name connector #%d", err, kept[0])
	}
	if after := destinationStateOf(taken); after != before {
		t.Errorf("the refused materialization changed the destination:\n before %+v\n after  %+v", before, after)
	}
}

// An identity the destination set aside for a connector is held though no object is
// under it yet: an image whose object has that identity is refused, so the connector
// takes its identity back when asked for.
func TestHeldImageRefusesAnIdentitySetAsideByTheDestination(t *testing.T) {
	src := strings.Replace(adoptConnectSrc, "connect a.p to b.q;", "connect a.p to b.q; connection c connect a.p to b.q;", 1)
	prev := contextOver(t, src)
	obj, err := prev.Instantiate(lookupOne(t, prev.Resolver().Index(), "Demo::Sys"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if _, err := obj.OwnedConnectors(prev); err != nil {
		t.Fatalf("OwnedConnectors: %v", err)
	}
	fvInstance(t, prev, obj, "c")
	dst := contextOver(t, src+"\npart def Widget;")
	if _, err := dst.Adopt(prev, prev.ShapesOf(obj), obj); err != nil {
		t.Fatalf("Adopt: %v", err)
	}
	kept := obj.KeptConnectorIDs()
	if len(kept) != 2 {
		t.Fatalf("KeptConnectorIDs() = %v after the carry-over, want the two connectors", kept)
	}
	if _, held := dst.Instance(kept[0]); held {
		t.Fatalf("the destination holds an object under #%d, want the identity set aside only", kept[0])
	}

	other := NewContext(dst.Model(), 10000)
	other.claimID(kept[0] - 1)
	widget, err := other.Instantiate(lookupOne(t, dst.Resolver().Index(), "Widget"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if widget.ID != kept[0] {
		t.Fatalf("the widget is #%d, want #%d", widget.ID, kept[0])
	}
	img, err := other.Image(widget)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	before := destinationStateOf(dst)
	err = img.Materialize(dst)
	var imageErr *HeldImageError
	if !errors.Is(err, errImageIdentityTaken) || !errors.As(err, &imageErr) || imageErr.ID != widget.ID {
		t.Fatalf("Materialize over an identity set aside = %v, want errImageIdentityTaken about #%d", err, widget.ID)
	}
	if after := destinationStateOf(dst); after != before {
		t.Errorf("the refused materialization changed the destination:\n before %+v\n after  %+v", before, after)
	}
	conn, err := obj.RestoreConnector(dst, kept[0])
	if err != nil {
		t.Fatalf("RestoreConnector(%d): %v", kept[0], err)
	}
	if conn == nil || conn.ID != kept[0] {
		t.Fatalf("RestoreConnector(%d) = %v, want the connector under that identity", kept[0], conn)
	}
}

// A usage the image has denote an object of its own is refused where the destination
// already has it denote another live object; a destination not yet holding one has the
// usage denote the copy.
func TestHeldImageRefusesAUsageDenotingAnotherObjectOfTheDestination(t *testing.T) {
	root, src, _ := lampBulb(t)
	usage := resolveSymbol(t, root, "plain")
	plain, err := src.Instantiate(usage)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if got := src.OccurrenceUsage(plain); got != "plain" {
		t.Fatalf("OccurrenceUsage(#%d) = %q, want plain", plain.ID, got)
	}
	img, err := src.Image(plain)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}

	dst := NewContext(src.Model(), 10000)
	dst.claimID(100)
	own, err := dst.Instantiate(usage)
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	before := destinationStateOf(dst)
	err = img.Materialize(dst)
	var imageErr *HeldImageError
	if !errors.Is(err, errImageBindingTaken) || !errors.As(err, &imageErr) || imageErr.ID != plain.ID {
		t.Fatalf("Materialize where plain denotes #%d = %v, want errImageBindingTaken about #%d", own.ID, err, plain.ID)
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("usage plain denotes #%d", own.ID)) {
		t.Errorf("Materialize = %v, want it to name the usage and #%d", err, own.ID)
	}
	if after := destinationStateOf(dst); after != before {
		t.Errorf("the refused materialization changed the destination:\n before %+v\n after  %+v", before, after)
	}
	if got := dst.OccurrenceUsage(own); got != "plain" {
		t.Errorf("OccurrenceUsage(#%d) = %q after the refusal, want plain", own.ID, got)
	}

	free := NewContext(src.Model(), 10000)
	if err := img.Materialize(free); err != nil {
		t.Fatalf("Materialize into a context not holding plain: %v", err)
	}
	copied, ok := free.Instance(plain.ID)
	if !ok {
		t.Fatalf("the destination holds no #%d", plain.ID)
	}
	if got := free.OccurrenceUsage(copied); got != "plain" {
		t.Errorf("OccurrenceUsage(copy) = %q, want plain", got)
	}
}

// destinationState is every part of a context a materialization writes, as one value to compare.
type destinationState struct {
	instances, created, lives, behaviors, messages, occurrences, metadata, variants, selected int
	onClock, shared                                                                           int
	nextID, tookHigh, activations, runs                                                       int64
	clock                                                                                     float64
	clockRun                                                                                  *runState
}

func destinationStateOf(ctx *Context) destinationState {
	return destinationState{
		instances: len(ctx.instances), created: len(ctx.created), lives: len(ctx.lives), behaviors: len(ctx.objectBehaviors),
		messages: len(ctx.messages), occurrences: len(ctx.occurrences), metadata: len(ctx.metadataObjects),
		variants: len(ctx.variantObjects), selected: len(ctx.selectedVariants),
		onClock: len(ctx.clock.waiters), shared: len(ctx.sharedDefaults),
		nextID: ctx.ids.next, tookHigh: ctx.took.high, activations: ctx.activations, runs: ctx.runs,
		clock: ctx.clock.now, clockRun: ctx.clockRun.state,
	}
}

// An object whose start left a do action's body paused at its accept is refused
// by the portable image, whose model may not be the one the body's statements are
// of; the in-place snapshot captures the wait and restores the body to it.
func TestHeldImageRefusesAPausedBody(t *testing.T) {
	const source = `
	private import SI::*;
	state def Watching {
		entry; then watching;
		state watching {
			do action poll {
				first start;
				then action wait accept after 3 [s];
				then done;
			}
		}
	}
	part def Watcher { exhibit state w : Watching; }
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "watcher.sysml", parseAndBuild(t, source))
	watcher, err := ctx.Instantiate(resolveSymbol(t, idx.DocumentRoot("watcher.sysml"), "Watcher"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	if err := ctx.Pristine(watcher); err != nil {
		t.Fatalf("Pristine = %v, want the watcher as its start left it", err)
	}
	var hie *HeldImageError
	_, err = ctx.Image(watcher)
	if !errors.Is(err, ErrSnapshotPausedBody) || !errors.As(err, &hie) || hie.ID != watcher.ID {
		t.Fatalf("Image = %v, want ErrSnapshotPausedBody naming #%d", err, watcher.ID)
	}
	snapshot, err := ctx.Snapshot()
	if err != nil {
		t.Fatalf("Snapshot = %v, want the paused body captured", err)
	}
	pausedDo := func() *doRun {
		for _, behavior := range ctx.objectBehaviors {
			if behavior.State != nil {
				for _, act := range behavior.State.doActions {
					return act.run
				}
			}
		}
		return nil
	}
	if run := pausedDo(); run == nil || len(run.body.cursor) == 0 || !run.body.paused.onWait {
		t.Fatalf("do body = %+v, want paused on its wait", run)
	}
	if _, err := ctx.Advance(3); err != nil {
		t.Fatalf("Advance = %v", err)
	}
	if run := pausedDo(); run != nil {
		t.Fatalf("do body after the wait = %+v, want done", run)
	}
	snapshot.Restore()
	if run := pausedDo(); run == nil || !run.body.paused.onWait {
		t.Fatalf("restored do body = %+v, want paused on its wait again", run)
	}
	if _, err := ctx.Advance(3); err != nil {
		t.Fatalf("Advance after the restore = %v", err)
	}
	if run := pausedDo(); run != nil {
		t.Fatalf("restored do body after the wait = %+v, want done", run)
	}
	snapshot.Release()
}

// heldDigest renders the objects held under ids, their lifetimes, features,
// behaviors and executions, so a copy can be compared with what it was taken from.
func heldDigest(ctx *Context, held func(id int64) bool) string {
	var b strings.Builder
	for _, id := range ctx.created {
		inst := ctx.instances[id]
		if inst == nil || !held(id) {
			continue
		}
		owner := int64(0)
		if inst.owner != nil {
			owner = inst.owner.ID
		}
		fmt.Fprintf(&b, "#%d %s owner=#%d.%s life=%+v ends=%d\n", id, SymbolText(inst.Type), owner, inst.ownerFeature, ctx.lives[id], len(inst.Ends))
		for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
			fv := inst.FeatureValues[name]
			fmt.Fprintf(&b, "  %s = %s written=%t materialized=%t\n", name, FormatValue(fv.HeldValue()), fv.Written, fv.Materialized)
		}
		for _, behavior := range inst.behaviors {
			fmt.Fprintf(&b, "  behavior %s %s moved=%t\n", behavior.Kind, behavior.Name, behavior.moved())
			if exec := behavior.Action; exec != nil {
				fmt.Fprintf(&b, "    action state=%v inputs=%s\n", exec.State(), formatValues(exec.inputs))
				for _, token := range exec.Tokens() {
					fmt.Fprintf(&b, "    token %d at %s wait=%+v\n", token.ID, ActionNodeName(token.Node()), token.Wait)
				}
			}
			if exec := behavior.State; exec != nil {
				var active []string
				for _, state := range exec.ActiveStateIDs() {
					active = append(active, exec.StateName(state))
				}
				fmt.Fprintf(&b, "    state=%v active=%v queue=%d data=%s\n",
					exec.State(), active, exec.eventQueue.Len(), formatValues(exec.StateData()))
			}
		}
	}
	fmt.Fprintf(&b, "clock=%v\n", ctx.clock.now)
	for _, msg := range ctx.messages {
		if msg.Object == 0 || held(msg.Object) {
			fmt.Fprintf(&b, "message %s -> %s #%d\n", msg.SignalType, msg.Target, msg.Object)
		}
	}
	return b.String()
}

// TestHeldImageRoundTrip images the object graph of every instance conformance case
// as its materialization left it, materializes the image into another context, and
// runs the case's object machines in both: the same graph, trace and error either
// side, the source untouched by the copy's run. No instance case is refused; the
// refusals are pinned by TestHeldImageRefusesWhatItCannotCarry.
func TestHeldImageRoundTrip(t *testing.T) {
	t.Parallel()
	forEachConformanceCase(t, func(t *testing.T, conformanceDir, testName string, expected ExpectedOutcome) {
		if expected.Type != "instance" {
			t.Skip("not an instance case")
		}
		ctx, idx, _ := loadTraceCase(t, conformanceDir, testName, expected, DefaultSchedulePolicy)
		typeSym := oneSymbol(t, idx, expected.Instantiate)
		first, err := ctx.Instantiate(typeSym)
		if err != nil {
			t.Skipf("materialization fails, so nothing is held: %v", err)
		}
		objects := materializations(t, ctx, typeSym, first, expected.Objects)

		img, err := ctx.Image(objects...)
		if err != nil {
			t.Fatalf("Image as materialized: %v", err)
		}
		dst := NewContext(ctx.Model(), 10000)
		mustSchedule(t, dst, casePolicy(t, expected, DefaultSchedulePolicy))
		if err := img.Materialize(dst); err != nil {
			t.Fatalf("Materialize: %v", err)
		}
		before := heldDigest(ctx, img.Holds)
		if got := heldDigest(dst, everyObject); got != before {
			t.Fatalf("the copy differs from the graph imaged, line %d\n=== SOURCE ===\n%s\n=== COPY ===\n%s", firstDifferingLine(before, got), before, got)
		}
		if dst.ids.next <= ctx.ids.next-1 && len(img.objects) > 0 && dst.ids.next <= img.objects[len(img.objects)-1].id {
			t.Fatalf("the copy's next identity %d is not past the imaged objects", dst.ids.next)
		}

		// The copy's run leaves the source as imaged.
		copyTrace := NewTraceRecorder()
		dst.SetTrace(copyTrace)
		copyErr := runImagedMachines(t, dst, objects, expected)
		if got := heldDigest(ctx, img.Holds); got != before {
			t.Fatalf("the copy's run wrote the source, line %d\n=== BEFORE ===\n%s\n=== AFTER ===\n%s", firstDifferingLine(before, got), before, got)
		}
		sourceTrace := NewTraceRecorder()
		ctx.SetTrace(sourceTrace)
		sourceErr := runImagedMachines(t, ctx, objects, expected)
		want := roundTripOutcome{trace: sourceTrace.String(), values: heldDigest(ctx, everyObject), err: errorText(sourceErr)}
		got := roundTripOutcome{trace: copyTrace.String(), values: heldDigest(dst, everyObject), err: errorText(copyErr)}
		if got != want {
			t.Fatalf("the copy's run differs from the source's\n%s", outcomeDiff(want, got))
		}

		// The graph the run left, moved executions and all, images too.
		ran, err := ctx.Image(objects...)
		if err != nil {
			t.Fatalf("Image after the run: %v", err)
		}
		later := NewContext(ctx.Model(), 10000)
		mustSchedule(t, later, casePolicy(t, expected, DefaultSchedulePolicy))
		if err := ran.Materialize(later); err != nil {
			t.Fatalf("Materialize after the run: %v", err)
		}
		if got := heldDigest(later, everyObject); got != want.values {
			t.Fatalf("the copy of the graph the run left differs, line %d\n=== SOURCE ===\n%s\n=== COPY ===\n%s", firstDifferingLine(want.values, got), want.values, got)
		}
	})
}

// runImagedMachines runs the case's object machines on the objects ctx holds under
// the given objects' identities, as runObjectMachines does on the objects themselves.
func runImagedMachines(t *testing.T, ctx *Context, objects []*Instance, expected ExpectedOutcome) error {
	t.Helper()
	for _, run := range expected.Objects {
		obj, held := ctx.Instance(objects[instanceIndexOf(run)].ID)
		if !held {
			t.Fatalf("the context holds no object #%d", objects[instanceIndexOf(run)].ID)
		}
		if run.Path != "" {
			obj = instanceAtPath(t, ctx, obj, run.Path)
		}
		exec := objectMachine(t, obj, run.Behavior)
		injectEvents(t, exec, run.Events)
		if err := exec.RunToCompletion(); err != nil {
			return err
		}
	}
	return nil
}

// everyObject holds every identity: the digest of a whole context.
func everyObject(int64) bool { return true }

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// One image serves two sweeps at once: each on a goroutine of its own materializes it
// into eight contexts, each over a model of its own on the shared index as the parallel
// sweep's jobs are, and runs the copies concurrently; the source — the digest of its
// objects and the state of its machine — is as it was before.
func TestHeldImageServesConcurrentSweeps(t *testing.T) {
	idx, _, src := buildRuntimeWithLibraries(t, "lamp.sysml", parseAndBuild(t, lampSource))
	root := idx.DocumentRoot("lamp.sysml")
	bulb, err := src.Instantiate(resolveSymbol(t, root, "Bulb"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	dispatchTo(t, root, src, bulb, "go", nil)
	img, err := src.Image(bulb)
	if err != nil {
		t.Fatalf("Image: %v", err)
	}
	before := heldDigest(src, everyObject)
	dim := resolveSymbol(t, root, "Dim")

	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for sweep := 0; sweep < 2; sweep++ {
		for row := 0; row < 8; row++ {
			wg.Add(1)
			go func(level int64) {
				defer wg.Done()
				resolver := resolve.New(idx)
				dst := NewContext(typedModel(semantics.NewModel(resolver), resolver), 10000)
				if err := img.Materialize(dst); err != nil {
					errs <- fmt.Errorf("Materialize: %w", err)
					return
				}
				copied, held := dst.Instance(bulb.ID)
				if !held {
					errs <- fmt.Errorf("the copy holds no #%d", bulb.ID)
					return
				}
				msg, err := dst.SignalMessage(dim, map[string]Value{"level": integerValue(level)}, copied)
				if err != nil {
					errs <- err
					return
				}
				dst.PostMessage(msg)
				behavior, _ := copied.ExhibitedState()
				if err := behavior.State.ProcessNextEvent(); err != nil {
					errs <- err
					return
				}
				if got := FormatValue(behavior.State.StateData()["brightness"]); got != fmt.Sprint(level) {
					errs <- fmt.Errorf("a row dimmed to %d reads brightness %s", level, got)
				}
			}(int64(sweep*8 + row + 1))
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if got := lampLeaf(t, bulb); got != "on" {
		t.Errorf("the source is at %s after the sweeps, want on", got)
	}
	if after := heldDigest(src, everyObject); after != before {
		t.Errorf("the sweeps changed the source:\n%s\nwas\n%s", after, before)
	}
}

// A nested redefinition carried below a member not yet materialized survives
// the image: the copy applies it when the member materializes after the restore.
func TestHeldImageCarriesANestedRedefinition(t *testing.T) {
	ctx := contextOver(t, `package test {
		private import ScalarValues::Real;
		part def Leaf { attribute value : Real default = 1.0; }
		part def Mid { part leaf : Leaf; }
		part def Top { part mid : Mid; }
		part top : Top { attribute :>> mid.leaf.value = 99.0; }
	}`)
	obj, err := ctx.Instantiate(lookupOne(t, ctx.model.resolver.Index(), "test::top"))
	if err != nil {
		t.Fatalf("Instantiate: %v", err)
	}
	mid := readInstance(t, ctx, obj, "mid")
	if len(mid.nested) == 0 {
		t.Fatal("mid carries no nested redefinition for the image to hold")
	}
	dst := imageInto(t, ctx, obj)
	restored, ok := dst.Instance(obj.ID)
	if !ok {
		t.Fatalf("the materialized image holds no object under #%d", obj.ID)
	}
	leaf := readInstance(t, dst, readInstance(t, dst, restored, "mid"), "leaf")
	fv, err := leaf.GetFeatureValue(dst, "value")
	if err != nil {
		t.Fatalf("GetFeatureValue(value): %v", err)
	}
	if got := realValue(t, fv.HeldValue()); got != 99.0 {
		t.Fatalf("mid.leaf.value after the image = %v, want 99.0", got)
	}
}

// A feature a governing chain adjusted keeps its marking through the image:
// the restore materializes a fresh object under the chain's reading rather
// than reviving the bound one the canonical feature still names.
func TestHeldImageCarriesAGovernedBoundFeature(t *testing.T) {
	model := `package test {
		private import ScalarValues::Real;
		part def Leaf { attribute value : Real default = 1.0; }
		part def Mid { part leaf : Leaf; }
		part existing : Mid;
		part def Top { part mid : Mid = existing; }
		part def Sport :> Top { attribute :>> mid.leaf.value = 99.0; }
		part top : Top;
	}`
	for _, readFirst := range []bool{false, true} {
		name := "imaged_before_reading_mid"
		if readFirst {
			name = "imaged_after_reading_mid"
		}
		t.Run(name, func(t *testing.T) {
			ctx := contextOver(t, model)
			obj, err := ctx.Instantiate(lookupOne(t, ctx.model.resolver.Index(), "test::top"))
			if err != nil {
				t.Fatalf("Instantiate: %v", err)
			}
			if err := ctx.classify(obj, lookupOne(t, ctx.model.resolver.Index(), "test::Sport")); err != nil {
				t.Fatalf("classify(top, Sport): %v", err)
			}
			if readFirst {
				readInstance(t, ctx, readInstance(t, ctx, obj, "mid"), "leaf")
			}
			dst := imageInto(t, ctx, obj)
			restored, ok := dst.Instance(obj.ID)
			if !ok {
				t.Fatalf("the materialized image holds no object under #%d", obj.ID)
			}
			for _, pair := range [][2]any{{ctx, obj}, {dst, restored}} {
				c, o := pair[0].(*Context), pair[1].(*Instance)
				leaf := readInstance(t, c, readInstance(t, c, o, "mid"), "leaf")
				fv, err := leaf.GetFeatureValue(c, "value")
				if err != nil {
					t.Fatalf("GetFeatureValue(value): %v", err)
				}
				if got := realValue(t, fv.HeldValue()); got != 99.0 {
					t.Fatalf("mid.leaf.value after the image = %v, want the chain's 99.0", got)
				}
			}
			existing, err := ctx.Instantiate(lookupOne(t, ctx.model.resolver.Index(), "test::existing"))
			if err != nil {
				t.Fatalf("Instantiate(existing): %v", err)
			}
			if readInstance(t, ctx, obj, "mid") == existing {
				t.Fatalf("top.mid adopted the bound object, want a fresh one")
			}
		})
	}
}

// Synchronizes concurrent materialized copies at ProcessNextEvent so they hit
// a shared StateGraph's cold behavior-order cache simultaneously under -race.
func TestHeldImageConcurrentTransitionsShareGraphRaceFree(t *testing.T) {
	for round := 0; round < 12; round++ {
		idx, _, src := buildRuntimeWithLibraries(t, "lamp.sysml", parseAndBuild(t, lampSource))
		root := idx.DocumentRoot("lamp.sysml")
		bulb, err := src.Instantiate(resolveSymbol(t, root, "Bulb"))
		if err != nil {
			t.Fatalf("round %d Instantiate: %v", round, err)
		}
		dispatchTo(t, root, src, bulb, "go", nil)
		img, err := src.Image(bulb)
		if err != nil {
			t.Fatalf("round %d Image: %v", round, err)
		}
		dim := resolveSymbol(t, root, "Dim")

		const workers = 16
		var ready, done sync.WaitGroup
		start := make(chan struct{})
		errs := make(chan error, workers)
		for row := 0; row < workers; row++ {
			ready.Add(1)
			done.Add(1)
			go func(level int64) {
				defer done.Done()
				resolver := resolve.New(idx)
				dst := NewContext(typedModel(semantics.NewModel(resolver), resolver), 10000)
				if err := img.Materialize(dst); err != nil {
					ready.Done()
					errs <- fmt.Errorf("Materialize: %w", err)
					return
				}
				copied, held := dst.Instance(bulb.ID)
				if !held {
					ready.Done()
					errs <- fmt.Errorf("the copy holds no #%d", bulb.ID)
					return
				}
				msg, err := dst.SignalMessage(dim, map[string]Value{"level": integerValue(level)}, copied)
				if err != nil {
					ready.Done()
					errs <- err
					return
				}
				dst.PostMessage(msg)
				behavior, _ := copied.ExhibitedState()
				ready.Done()
				<-start
				if err := behavior.State.ProcessNextEvent(); err != nil {
					errs <- err
					return
				}
				if got := FormatValue(behavior.State.StateData()["brightness"]); got != fmt.Sprint(level) {
					errs <- fmt.Errorf("a row dimmed to %d reads brightness %s", level, got)
				}
			}(int64(row + 1))
		}
		ready.Wait()
		close(start)
		done.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("round %d: %v", round, err)
		}
	}
}
