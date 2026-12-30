package runtime

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// AssertedConstraints are the constraints the action asserts of its own performance, each
// holding at every state it reaches; one a succession orders is a step of the flow instead.
func (e *ActionExecutor) AssertedConstraints() []Asserted {
	if !e.assertedKnown {
		e.assertedKnown = true
		e.asserted = append(e.ctx.assertedBy(e.graph, e.action, e.performed), e.ctx.assertedOf(e.self)...)
	}
	return e.asserted
}

// AssertedConstraints are the constraints the machine asserts of its own performance,
// each holding at every state it reaches.
func (e *StateExecutor) AssertedConstraints() []Asserted {
	if !e.assertedKnown {
		e.assertedKnown = true
		e.asserted = append(e.ctx.assertedBy(nil, e.stateMachine), e.ctx.assertedOf(e.self)...)
	}
	return e.asserted
}

// assertedBy lists the constraints the behaviors assert, inherited ones first, less
// those among the flow's steps.
func (ctx *Context) assertedBy(flow *lower.ActionGraph, behaviors ...*symbols.Symbol) []Asserted {
	var asserted []Asserted
	seen := make(map[*symbols.Symbol]bool)
	for _, behavior := range behaviors {
		for _, a := range ctx.AssertionsOf(behavior, nil) {
			if _, step := flow.NodeIDOf(a.usage); a.Kind == AssertionConstraint && !seen[a.Symbol] && !step {
				seen[a.Symbol] = true
				asserted = append(asserted, a)
			}
		}
	}
	return asserted
}

// assertedOf lists the satisfactions self's types state with no `by`, whose subject
// self is (SysML v2 §7.21.4); their `assert constraint`s stay verdicts for validation.
func (ctx *Context) assertedOf(self *Instance) []Asserted {
	if self == nil {
		return nil
	}
	var asserted []Asserted
	seen := make(map[*symbols.Symbol]bool)
	for _, typ := range self.types() {
		for _, a := range ctx.AssertionsOf(typ, typ.OwnerScope) {
			if seen[a.Symbol] {
				continue
			}
			seen[a.Symbol] = true
			if a.Kind != AssertionSatisfaction {
				continue
			}
			if sa := ctx.satisfyAssertionOf(a.Symbol); sa != nil && sa.StatingType() != nil {
				asserted = append(asserted, a)
			}
		}
	}
	return asserted
}

// asserting is a behavior under way that asserts constraints of its own performance.
type asserting interface {
	AssertedConstraints() []Asserted
	Holds(sym *symbols.Symbol, scope *symbols.Scope) (bool, error)
	behaviorName() string
}

func (e *ActionExecutor) behaviorName() string { return e.ctx.QualifiedName(e.action) }

func (e *StateExecutor) behaviorName() string { return e.ctx.QualifiedName(e.stateMachine) }

// violationOf keeps err when it is an asserted constraint found false: one that
// cannot be evaluated at a state is not violated there.
func violationOf(err error) error {
	var violation *ViolationError
	if errors.As(err, &violation) || errors.Is(err, errBindingConflict) {
		return err
	}
	return nil
}

// assertedViolation is the violation of the first constraint exec asserts of its own
// performance that is false at the state it is in.
func assertedViolation(exec asserting) error {
	for _, a := range exec.AssertedConstraints() {
		if _, err := exec.Holds(a.Symbol, a.Scope); violationOf(err) != nil {
			return err
		}
	}
	return nil
}

// nodeAsserted lists the constraints the action node perf performs asserts of that
// performance, less those among the steps of its own flow; a body's flow performs
// the action whose body it is.
func (e *performances) nodeAsserted(perf *actionFrame) []Asserted {
	if perf == nil || perf.parent == nil || perf.decl() == nil {
		return nil
	}
	if perf.body && (perf.scope == nil || perf.scope.Node() != perf.decl()) {
		return nil
	}
	if asserted, known := e.asserted[perf.decl()]; known {
		return asserted
	}
	behavior := memberSymbol(perf.parent.scope, perf.decl())
	if perf.body {
		behavior = perf.scope.Owner()
	}
	asserted := e.ctx.assertedBy(perf.graph, behavior)
	if e.asserted == nil {
		e.asserted = make(map[ast.Node][]Asserted)
	}
	e.asserted[perf.decl()] = asserted
	return asserted
}

// nodeViolation is the violation of the first constraint perf's node asserts that
// is false of what the performance holds now.
func (e *performances) nodeViolation(perf *actionFrame) error {
	for _, a := range e.nodeAsserted(perf) {
		if _, err := e.ctx.holdsIn(a.Symbol, a.Scope, e.self, perf.lexicalFrames()); violationOf(err) != nil {
			return err
		}
	}
	return nil
}

// ownBindingConflict reports a binding between two features of the performance's own
// action whose ends both hold values, a derived end read afresh, and hold unequal ones.
func (perf *actionFrame) ownBindingConflict(ctx *Context) error {
	if perf.graph == nil {
		return nil
	}
	own := performanceFrame(perf)
	for _, binding := range perf.graph.OwnBindings {
		if ctx.bindingLinksNothing(binding.Binding) {
			continue
		}
		left, heldLeft, errLeft := own.read(ctx, perf.heldKey(ctx, binding.In[0], binding.Ends[0]))
		right, heldRight, errRight := own.read(ctx, perf.heldKey(ctx, binding.In[1], binding.Ends[1]))
		if errLeft == nil && errRight == nil && heldLeft && heldRight && !ctx.equalValues(left, right) {
			return &bindingConflictError{Left: binding.Ends[0], Right: binding.Ends[1], LeftValue: left, RightValue: right}
		}
	}
	return nil
}

// movedViolation judges the state one token move left: the nested performances still
// under way and the action's own, but for an action a check judges by its properties
// and a calculation's flow, whose case reports its assertions as verdicts.
func (e *ActionExecutor) movedViolation() error {
	if err := e.root.ownBindingConflict(e.ctx); err != nil {
		e.failure = err
		return err
	}
	seen := make(map[*actionFrame]bool)
	for _, t := range e.tokens {
		for perf := t.frame; perf != nil && perf != e.root && !seen[perf]; perf = perf.parent {
			seen[perf] = true
			if err := perf.ownBindingConflict(e.ctx); err != nil {
				e.failure = err
				return err
			}
			if err := e.nodeViolation(perf); err != nil {
				return err
			}
		}
	}
	_, own := e.owner.(*ActionExecutor)
	if _, hosted := e.owner.(*stateStmtHost); (!own && !hosted) || (own && e.ctx.scheduling().oneMove()) {
		return nil
	}
	for _, a := range e.AssertedConstraints() {
		if _, err := e.holds(a.Symbol, a.Scope); violationOf(err) != nil {
			return err
		}
	}
	if !own {
		return nil
	}
	return e.ctx.attachedViolation(e)
}

// stateViolation is the violation of the first constraint an active state, or a
// state enclosing one, asserts that is false of what the machine and the states
// around it hold now.
func (e *StateExecutor) stateViolation() error {
	for _, state := range e.activeChains() {
		for _, a := range e.assertedIn(state) {
			frames := append([]frame{e.dataFrame()}, e.attrFramesFor(state)...)
			if _, err := e.ctx.holdsIn(a.Symbol, a.Scope, e.self, frames); violationOf(err) != nil {
				return err
			}
		}
	}
	return nil
}

// activeChains lists the active states and the states enclosing them, each once.
func (e *StateExecutor) activeChains() []program.StateID {
	var states []program.StateID
	for _, active := range e.activeStates() {
		for _, state := range e.getParentChain(active) {
			if !slices.Contains(states, state) {
				states = append(states, state)
			}
		}
	}
	return states
}

// assertedIn lists the constraints state asserts of the time it is active.
func (e *StateExecutor) assertedIn(state program.StateID) []Asserted {
	asserted, known := e.stateAsserted[state]
	if known {
		return asserted
	}
	if scope := e.graph.StateScope(state); scope != nil && scope.Owner() != e.stateMachine {
		asserted = e.ctx.assertedBy(nil, scope.Owner())
	}
	if e.stateAsserted == nil {
		e.stateAsserted = make(map[program.StateID][]Asserted)
	}
	e.stateAsserted[state] = asserted
	return asserted
}

// entersAsserting reports a state outside the active ones that asserts a constraint
// and that a transition of the machine may yet enter, itself or a state enclosing it.
func (e *StateExecutor) entersAsserting() bool {
	entered := make(map[program.VertexRef]bool)
	for _, t := range e.graph.TransitionList() {
		entered[t.TargetRef] = true
	}
	active := e.activeChains()
	for _, state := range e.graph.EveryStateID() {
		if slices.Contains(active, state) || len(e.assertedIn(state)) == 0 {
			continue
		}
		if slices.ContainsFunc(e.getParentChain(state), func(s program.StateID) bool { return entered[program.StateVertex(s)] }) {
			return true
		}
	}
	return false
}

// startedViolation judges the state the machine's start left: under a sweep the
// machine's own asserted constraints too, which a check judges as properties.
func (e *StateExecutor) startedViolation() error {
	if e.ctx.scheduling().oneMove() {
		return e.stateViolation()
	}
	return e.settledViolation()
}

// settledViolation judges the state a unit of the machine's work left: the machine's
// own asserted constraints, then those of its active states.
func (e *StateExecutor) settledViolation() error {
	if err := assertedViolation(e); err != nil {
		return err
	}
	return e.stateViolation()
}

// AssertedNames names each asserted constraint as written, numbering those alike.
func AssertedNames(asserted []Asserted) []string {
	names := make([]string, len(asserted))
	seen := make(map[string]int)
	for i, a := range asserted {
		names[i] = a.Text
		if seen[a.Text]++; seen[a.Text] > 1 {
			names[i] = fmt.Sprintf("%s #%d", a.Text, seen[a.Text])
		}
	}
	return names
}

// assertedProperties are the constraints the invocation's behaviors assert of their
// own performances, as properties of a check; one that cannot be evaluated holds.
func assertedProperties(inv *Invocation) []CheckProperty {
	var all []Asserted
	var owners []asserting
	for _, exec := range inv.asserting() {
		for _, a := range exec.AssertedConstraints() {
			all, owners = append(all, a), append(owners, exec)
		}
	}
	props := make([]CheckProperty, len(all))
	for i, name := range inv.assertedNames(all, owners) {
		a, exec := all[i], owners[i]
		props[i] = CheckProperty{Name: name, Holds: func(*Context, *Invocation) (bool, error) {
			holds, err := exec.Holds(a.Symbol, a.Scope)
			if err != nil && violationOf(err) == nil {
				return true, nil
			}
			return holds, nil
		}}
	}
	return props
}

// assertedNames names each asserted constraint as written, one that several of the
// started behaviors assert alike also by the behavior asserting it.
func (inv *Invocation) assertedNames(asserted []Asserted, owners []asserting) []string {
	by := make(map[string][]asserting)
	for i, a := range asserted {
		if !slices.Contains(by[a.Text], owners[i]) {
			by[a.Text] = append(by[a.Text], owners[i])
		}
	}
	qualified := make([]Asserted, len(asserted))
	for i, a := range asserted {
		if qualified[i] = a; len(by[a.Text]) > 1 {
			qualified[i].Text = a.Text + " of " + owners[i].behaviorName()
		}
	}
	return AssertedNames(qualified)
}

// asserting lists the started behaviors, actions first.
func (inv *Invocation) asserting() []asserting {
	execs := make([]asserting, 0, len(inv.Actions)+len(inv.States))
	for _, exec := range inv.Actions {
		execs = append(execs, exec)
	}
	for _, exec := range inv.States {
		execs = append(execs, exec)
	}
	return execs
}

// attached lists the behaviors of the objects still under way, those among started apart.
func (ctx *Context) attached(started ...asserting) []*ObjectBehavior {
	var attached []*ObjectBehavior
	for _, behavior := range ctx.objectBehaviors {
		switch {
		case behavior.Err != nil:
		case behavior.State != nil && !behavior.State.State().Ended() && !slices.Contains(started, asserting(behavior.State)):
			attached = append(attached, behavior)
		case behavior.Action != nil && !behavior.Action.State().Ended() && !slices.Contains(started, asserting(behavior.Action)):
			attached = append(attached, behavior)
		}
	}
	return attached
}

// attachedViolation is the violation of the first constraint a behavior of an object under
// way, or an active state of its machine, asserts of its own performance, those among started apart.
func (ctx *Context) attachedViolation(started ...asserting) error {
	for _, behavior := range ctx.attached(started...) {
		if behavior.State == nil {
			if err := assertedViolation(behavior.Action); err != nil {
				return err
			}
			continue
		}
		if err := behavior.State.settledViolation(); err != nil {
			return err
		}
	}
	return nil
}

// writesLeaving reports a transition of the machine out of one of its states whose
// firing may write: its effect, the exits it runs or the entries of what it enters.
func (e *StateExecutor) writesLeaving() bool {
	footprints := e.graph.TransitionFootprints()
	for _, t := range e.graph.TransitionList() {
		if t.SourceRef.State() == 0 {
			continue
		}
		fp, known := footprints[t]
		if !known || fp.Dynamic || fp.Creates || len(fp.Sends) > 0 ||
			slices.ContainsFunc(fp.Writes, func(p lower.Place) bool { return !p.State.Named() }) {
			return true
		}
	}
	return false
}

// AttachedAsserted are the constraints the other behaviors of the objects under way assert
// of their own performances and of their machines' active states, which hold their place while
// started moves; entered is set where a machine may yet enter a state asserting one, and
// moved where a machine may yet take a transition out of a state that may write.
func (ctx *Context) AttachedAsserted(started *ActionExecutor) (asserted []Asserted, entered, moved bool) {
	for _, behavior := range ctx.attached(started) {
		if behavior.State == nil {
			asserted = append(asserted, behavior.Action.AssertedConstraints()...)
			continue
		}
		machine := behavior.State
		asserted = append(asserted, machine.AssertedConstraints()...)
		for _, state := range machine.activeChains() {
			asserted = append(asserted, machine.assertedIn(state)...)
		}
		entered = entered || machine.entersAsserting()
		moved = moved || machine.writesLeaving()
	}
	return asserted, entered, moved
}

// assertsUnnamed reports whether a state of a started machine, or another behavior of an
// object under way, asserts a constraint: one judged at every state, yet no property of inv.
func (ctx *Context) assertsUnnamed(inv *Invocation) bool {
	asserts := func(machine *StateExecutor) bool {
		for _, state := range machine.graph.EveryStateID() {
			if len(machine.assertedIn(state)) > 0 {
				return true
			}
		}
		return false
	}
	if slices.ContainsFunc(inv.States, asserts) {
		return true
	}
	for _, behavior := range ctx.attached(inv.asserting()...) {
		switch {
		case behavior.State == nil:
			if len(behavior.Action.AssertedConstraints()) > 0 {
				return true
			}
		case len(behavior.State.AssertedConstraints()) > 0 || asserts(behavior.State):
			return true
		}
	}
	return false
}

// propertyNames lists the names of props, in order.
func propertyNames(props []CheckProperty) []string {
	names := make([]string, len(props))
	for i, p := range props {
		names[i] = p.Name
	}
	return names
}
