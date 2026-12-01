package runtime

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Invocation is what one check searches: the behaviors started on one clock, in
// the order started, and the horizon the clock runs to. The objects the started
// behaviors materialize bring their own behaviors onto the clock.
type Invocation struct {
	Actions []*ActionExecutor
	States  []*StateExecutor
	// Names are the names the behaviors' observables are reported under in a joint
	// outcome, actions first; the behaviors' own names when absent.
	Names []string
	// PerformerNames spell, beside Names, the object each behavior performs on as the
	// surface named it, "" for none; `object #<id>` when absent.
	PerformerNames []string
	Horizon        Horizon
}

// Horizon is the instant a check runs the clock to: the zero Horizon is none,
// and one at t=0 dispatches what is due at the start alone.
type Horizon struct {
	at      float64
	bounded bool
	// initial stops each machine started at its initial transition, the clock held.
	initial bool
}

// HorizonAt is the horizon at instant t.
func HorizonAt(t float64) Horizon { return Horizon{at: t, bounded: true} }

// HorizonInitial is the horizon of machines run without a duration: each takes its
// initial transition only, as a run of a state machine with no `-advance` does.
func HorizonInitial() Horizon { return Horizon{initial: true} }

// bound is the instant the horizon stops the clock at, false for none.
func (h Horizon) Bound() (at float64, ok bool) { return h.at, h.bounded }

// reaches reports whether the instant lies within the horizon; no wait ahead
// lies within an initial one.
func (h Horizon) reaches(t float64) bool { return !h.initial && (!h.bounded || t <= h.at) }

// reachable is the refusal of a bounded horizon the clock cannot run to from
// now: one behind it, or not a finite instant.
func (h Horizon) reachable(now float64) error {
	switch {
	case !h.bounded:
		return nil
	case math.IsNaN(h.at) || math.IsInf(h.at, 0):
		return fmt.Errorf("%w: a horizon at %s is no instant the clock can hold", ErrNegativeDuration, semantics.FormatReal(h.at))
	case h.at < now:
		return fmt.Errorf("%w: a horizon at t=%s lies behind the clock at t=%s", ErrNegativeDuration, semantics.FormatReal(h.at), semantics.FormatReal(now))
	}
	return nil
}

// Starter builds and starts the behaviors a check runs, in the context given; a
// replay starts the same invocation the same way.
type Starter func(*Context) (*Invocation, error)

// errNothingStarted is the typed error a check whose starter started no behavior,
// or one in another context, wraps.
var errNothingStarted = errors.New("the invocation started nothing to check")

// started checks the invocation runs in ctx: at least one behavior, each started
// there, and a horizon the clock can run to.
func (inv *Invocation) started(ctx *Context) error {
	if len(inv.Actions) == 0 && len(inv.States) == 0 {
		return errNothingStarted
	}
	if err := inv.Horizon.reachable(ctx.clock.now); err != nil {
		return err
	}
	if inv.Horizon.initial && len(inv.Actions) > 0 {
		return fmt.Errorf("%w: an initial-transition horizon stops state machines, and the invocation starts an action", errNothingStarted)
	}
	for _, exec := range inv.Actions {
		if exec.ctx != ctx {
			return fmt.Errorf("%w: action %s runs in another context", errNothingStarted, SymbolText(exec.action))
		}
	}
	for _, exec := range inv.States {
		if exec.ctx != ctx {
			return fmt.Errorf("%w: state machine %s runs in another context", errNothingStarted, SymbolText(exec.stateMachine))
		}
	}
	return nil
}

// Context is the context the started behaviors run in, nil for an empty invocation.
func (inv *Invocation) Context() *Context {
	if len(inv.Actions) > 0 {
		return inv.Actions[0].ctx
	}
	if len(inv.States) > 0 {
		return inv.States[0].ctx
	}
	return nil
}

// Release ends every started executor's run.
func (inv *Invocation) Release() {
	for _, exec := range inv.Actions {
		exec.Release()
	}
	for _, exec := range inv.States {
		exec.Release()
	}
}

// Performers lists the distinct objects the started behaviors perform on, in start order.
func (inv *Invocation) Performers() []*Instance {
	performers := inv.performers()
	selves := make([]*Instance, len(performers))
	for i, p := range performers {
		selves[i] = p.self
	}
	return selves
}

// Holds reports whether a requirement or constraint holds in every started behavior,
// each reading it against what its own performance and performing object hold now.
func (inv *Invocation) Holds(sym *symbols.Symbol, scope *symbols.Scope) (bool, error) {
	for _, exec := range inv.asserting() {
		if holds, err := exec.Holds(sym, scope); err != nil && !errors.Is(err, ErrViolated) {
			return false, err
		} else if !holds {
			return false, nil
		}
	}
	return true, nil
}

// performer is an object a started behavior performs on, spelled as the surface named it.
type performer struct {
	name string
	self *Instance
}

// performers lists the distinct objects the started behaviors perform on, in
// start order, each spelled as the first behavior performing on it names it.
func (inv *Invocation) performers() []performer {
	selves := inv.selves()
	names := inv.performerNames(selves)
	var performers []performer
	for i, self := range selves {
		if self == nil || slices.ContainsFunc(performers, func(p performer) bool { return p.self == self }) {
			continue
		}
		performers = append(performers, performer{name: names[i], self: self})
	}
	return performers
}

// selves are the objects the behaviors perform on, actions first, nil for none.
func (inv *Invocation) selves() []*Instance {
	selves := make([]*Instance, 0, len(inv.Actions)+len(inv.States))
	for _, exec := range inv.Actions {
		selves = append(selves, exec.self)
	}
	for _, exec := range inv.States {
		selves = append(selves, exec.self)
	}
	return selves
}

// performerNames spell the objects the behaviors perform on: as PerformerNames has
// them, else by identity.
func (inv *Invocation) performerNames(selves []*Instance) []string {
	names := make([]string, len(selves))
	for i, self := range selves {
		if i < len(inv.PerformerNames) && inv.PerformerNames[i] != "" {
			names[i] = inv.PerformerNames[i]
		} else if self != nil {
			names[i] = fmt.Sprintf("object #%d", self.ID)
		}
	}
	return names
}

// performerPrefixes are what the performing objects' features are named under:
// `this.` for the one object the behaviors perform on, else each object's name.
func (inv *Invocation) performerPrefixes() []performer {
	performers := inv.performers()
	if len(performers) == 1 {
		return []performer{{name: "this.", self: performers[0].self}}
	}
	for i := range performers {
		performers[i].name += "."
	}
	return performers
}

// snapshot captures every executor on the clock along with the context's state.
func (inv *Invocation) snapshot() (*Snapshot, error) {
	return inv.Context().snapshotWith(slices.Clone(inv.Actions), slices.Clone(inv.States))
}

// Completed reports whether every started action reached its end.
func (inv *Invocation) Completed() bool {
	for _, exec := range inv.Actions {
		if !exec.state.Ended() {
			return false
		}
	}
	return true
}

// names are the names the behaviors' observables are reported under, in order.
func (inv *Invocation) names() []string {
	n := len(inv.Actions) + len(inv.States)
	if len(inv.Names) == n {
		return inv.Names
	}
	names := make([]string, 0, n)
	for _, exec := range inv.Actions {
		names = append(names, SymbolText(exec.action))
	}
	for _, exec := range inv.States {
		names = append(names, SymbolText(exec.stateMachine))
	}
	return names
}

// joint reports an invocation of several behaviors, whose observables go under their names.
func (inv *Invocation) joint() bool {
	return len(inv.Actions)+len(inv.States) > 1
}

// prefixes are what each behavior's observables are named under, actions first:
// `<name>.` in a joint invocation, nothing in a single one.
func (inv *Invocation) prefixes() []string {
	names := inv.names()
	prefixes := make([]string, len(names))
	if inv.joint() {
		for i, name := range names {
			prefixes[i] = name + "."
		}
	}
	return prefixes
}

// behaviorOf is the behavior an observable's name belongs to, by index among
// actions then states, and the name under its prefix; -1 for none. A joint
// invocation's names are `<name>.<feature>` or `<name> finalState`; a single one's are bare.
func (inv *Invocation) behaviorOf(prefixes []string, name string) (int, string) {
	if !inv.joint() {
		return 0, name
	}
	for i, prefix := range prefixes {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			return i, rest
		}
		if name == finalStateKey(prefix) {
			return i, ""
		}
	}
	return -1, ""
}

// Outcome is what the started behaviors came to: one behavior's own outcome, or the joint
// outcome of several, plus what the performing objects hold (`this.` for one, `<object>.` else).
func (inv *Invocation) Outcome() Outcome {
	ctx := inv.Context()
	outcomes := make([]Outcome, 0, len(inv.Actions)+len(inv.States))
	for _, exec := range inv.Actions {
		outcomes = append(outcomes, exec.Outcome())
	}
	for _, exec := range inv.States {
		outcomes = append(outcomes, exec.Outcome())
	}
	var outcome Outcome
	switch len(outcomes) {
	case 0:
		return Outcome{Outputs: make(map[string]Value)}
	case 1:
		outcome = outcomes[0]
	default:
		outcome = ctx.jointOutcome(inv.names(), outcomes)
	}
	maps.Copy(outcome.Outputs, inv.PerformerAttributes())
	if inv.leftPending() {
		outcome.Scope = []ObservationReason{reasonInitialTransitionOnly}
	}
	return outcome
}

// ObservationReason says how far short of quiescence an outcome was observed: its
// claim holds at that point, and its strength stands.
type ObservationReason string

// reasonInitialTransitionOnly scopes the outcome of a machine stopped at its
// initial transition with work left that a duration would run.
const reasonInitialTransitionOnly ObservationReason = "after the initial transition only; -advance <time> runs the do behaviors, events and waits it left pending"

// leftPending reports whether the horizon stopped a machine at its initial
// transition with a do behavior, an event, a signal, a wait or a change condition left.
func (inv *Invocation) leftPending() bool {
	if !inv.Horizon.initial {
		return false
	}
	for _, exec := range inv.States {
		if exec.drivable() && (exec.HasPendingWork() || len(exec.clockWaits()) > 0 || exec.WatchesChangeCondition()) {
			return true
		}
	}
	return false
}

// PerformerAttributes are the attributes the behaviors' performers hold, as an
// outcome reports them: under `this.` for one performer, under its name for several.
func (inv *Invocation) PerformerAttributes() map[string]Value {
	ctx := inv.Context()
	held := make(map[string]Value)
	for _, p := range inv.performerPrefixes() {
		for name, value := range ctx.attributesHeld(p.self) {
			held[p.name+name] = value
		}
	}
	return held
}

// attributesHeld is the value each attribute of the object holds, a default derived
// when not yet read; an attribute holding nothing is left out.
func (ctx *Context) attributesHeld(self *Instance) map[string]Value {
	held := make(map[string]Value)
	for name, fv := range self.FeatureValues {
		if of := fv.Feature; of == nil || of.Symbol == nil || !of.Symbol.Kind.IsAttributeLike() {
			continue
		}
		fv, err := self.GetFeatureValue(ctx, name)
		switch {
		case err != nil || !fv.Materialized:
		case fv.Feature.Scalar():
			held[name] = fv.Value
		default:
			held[name] = fv.Values
		}
	}
	return held
}

// executors lists every executor the check moves, in canonical order: the started
// behaviors as started, then the objects' behaviors in the order attached.
func (inv *Invocation) executors() []checkedExecutor {
	ctx := inv.Context()
	execs := make([]checkedExecutor, 0, len(inv.Actions)+len(inv.States)+len(ctx.objectBehaviors))
	for _, exec := range inv.Actions {
		execs = append(execs, exec)
	}
	for _, exec := range inv.States {
		execs = append(execs, exec)
	}
	for _, behavior := range ctx.objectBehaviors {
		if behavior.Err != nil {
			continue
		}
		switch {
		case behavior.State != nil && !slices.Contains(inv.States, behavior.State):
			execs = append(execs, behavior.State)
		case behavior.Action != nil && !slices.Contains(inv.Actions, behavior.Action):
			execs = append(execs, behavior.Action)
		}
	}
	return execs
}

// executorLabels names the executors as a due-order choice lists them, a label
// two share numbered so a witness names one.
func executorLabels(execs []checkedExecutor) []string {
	labels := make([]string, len(execs))
	counts := make(map[string]int, len(execs))
	for i, exec := range execs {
		label := exec.dueLabel()
		counts[label]++
		if n := counts[label]; n > 1 {
			label += " #" + strconv.Itoa(n)
		}
		labels[i] = label
	}
	return labels
}
