package queryexec

import (
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// State rows report where an object's state machines stand: one row per active
// leaf state, read from the session's executors as they are now.

// stateFQN declares the state properties a column expression may reference.
const stateFQN = "DocumentQueries::State"

// State properties, beside the metadata every row answers.
const (
	propertyObject    = "object"
	propertyMachine   = "machine"
	propertyStatePath = "statePath"
	propertyState     = "state"
	propertyRegion    = "region"
	propertyEnclosing = "enclosing"
)

// evaluateStates lists the active leaf states of each source row's object, one
// row per leaf, machines in the object's order and leaves in region order.
func (e *executor) evaluateStates(expression queryplan.Expression) (sequence, error) {
	if err := e.requireRuntime(expression); err != nil {
		return sequence{}, err
	}
	source, err := e.objectArgument(expression, "source")
	if err != nil {
		return sequence{}, err
	}
	var result sequence
	for _, row := range source.values {
		if err := e.interrupt.step(); err != nil {
			return sequence{}, err
		}
		inst, label, _ := row.Object()
		machines := stateMachinesOf(inst)
		if len(machines) == 0 {
			return sequence{}, &Error{
				Kind:      ErrorNoStateMachine,
				Query:     e.definition.Name(),
				Operation: expression.Operation(),
				Parameter: "source",
				Target:    label,
				Origin:    expression.Origin(),
			}
		}
		for _, machine := range machines {
			for _, leaf := range machine.State.ActiveStates() {
				if err := e.spend(expression); err != nil {
					return sequence{}, err
				}
				result.values = append(result.values, StateValue(activeState(inst, label, machine, leaf)))
			}
		}
	}
	return result, nil
}

// evaluateInState lists the session's objects whose state machine is in the
// named state, a leaf or a state enclosing one, each object once in session order.
func (e *executor) evaluateInState(expression queryplan.Expression) (sequence, error) {
	if err := e.requireRuntime(expression); err != nil {
		return sequence{}, err
	}
	name, err := e.stringArgument(expression, "name")
	if err != nil {
		return sequence{}, err
	}
	if name == "" {
		return sequence{}, e.invalidArgument(expression, "name", name)
	}
	var result sequence
	declared := false
	err = e.eachSessionObject(expression, func(row Value) {
		inst, _, _ := row.Object()
		// A destroyed object left the population; its executor may hold a stale configuration.
		if _, gone := e.context.Runtime.Destroyed(inst); gone {
			return
		}
		matched := false
		for _, machine := range stateMachinesOf(inst) {
			declared = declared || machineDeclaresState(machine.State, name)
			for _, leaf := range machine.State.ActiveStates() {
				if stateNamed(machine.State, leaf, name) {
					matched = true
				}
			}
		}
		if matched {
			result.values = append(result.values, row)
		}
	})
	if err != nil {
		return sequence{}, err
	}
	if !declared {
		return sequence{}, &Error{
			Kind:      ErrorUnknownState,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Parameter: "name",
			Actual:    name,
			Origin:    expression.Origin(),
		}
	}
	return result, nil
}

// stateActivityIndex answers isActive for every state from one walk of the
// session, charged once and shared by every executor of one execution.
type stateActivityIndex struct {
	built  bool
	active map[symbols.ElementKey]bool
	// err is the failed scan, retained so no read can treat a partial walk as
	// a complete one.
	err error
}

// build walks the session on first read and publishes the index only once the
// whole walk succeeded; a partial scan is never served as complete data.
func (idx *stateActivityIndex) build(e *executor, expression queryplan.Expression) error {
	if idx == nil {
		return nil
	}
	if idx.err != nil {
		return idx.err
	}
	if idx.built {
		return nil
	}
	active := make(map[symbols.ElementKey]bool)
	if e.context.Runtime != nil {
		err := e.eachSessionObject(expression, func(row Value) {
			inst, _, _ := row.Object()
			if _, gone := e.context.Runtime.Destroyed(inst); gone {
				return
			}
			for _, machine := range stateMachinesOf(inst) {
				for key, isActive := range machine.State.ActiveSymbols() {
					if isActive {
						active[key] = true
					}
				}
			}
		})
		if err != nil {
			idx.err = err
			return err
		}
	}
	idx.active = active
	idx.built = true
	return nil
}

// stateActivityValues answers isActive for a state usage from the session's
// machines; it is absent on rows that are not state usages.
func (e *executor) stateActivityValues(sym *symbols.Symbol) ([]Value, bool, error) {
	if sym == nil || sym.Kind != symbols.SymbolStateUsage {
		return nil, false, nil
	}
	if e.stateActivity == nil {
		e.stateActivity = &stateActivityIndex{}
	}
	if err := e.stateActivity.build(e, queryplan.Expression{}); err != nil {
		return nil, false, err
	}
	return []Value{BooleanValue(e.stateActivity.active[symbols.KeyOf(sym)])}, true, nil
}

// objectArgument evaluates an argument whose rows must denote session objects:
// object rows as they are, an element by the session objects it declares.
func (e *executor) objectArgument(expression queryplan.Expression, name string) (sequence, error) {
	value, err := e.rowArgument(expression, name)
	if err != nil {
		return sequence{}, err
	}
	var result sequence
	for _, item := range value.values {
		if inst, label, ok := item.Object(); ok {
			if at, destroyed := e.context.Runtime.Destroyed(inst); destroyed {
				return sequence{}, e.objectDestroyedError(expression, name, label, at)
			}
			result.values = append(result.values, item)
			continue
		}
		if verdict, ok := item.Verdict(); ok {
			return sequence{}, e.verdictRowError(expression, name, verdict)
		}
		if state, ok := item.State(); ok {
			return sequence{}, e.rowKindError(expression, name, ErrorStateRow, state.Label())
		}
		if event, ok := item.Event(); ok {
			return sequence{}, e.rowKindError(expression, name, ErrorEventRow, event.Label())
		}
		sym, _ := item.Element()
		live, destroyed, err := e.objectsDeclaredBy(expression, sym)
		if err != nil {
			return sequence{}, err
		}
		if len(live) == 0 {
			if len(destroyed) > 0 {
				inst, label, _ := destroyed[0].Object()
				at, _ := e.context.Runtime.Destroyed(inst)
				return sequence{}, e.objectDestroyedError(expression, name, label, at)
			}
			return sequence{}, &Error{
				Kind:      ErrorNotHeld,
				Query:     e.definition.Name(),
				Operation: expression.Operation(),
				Parameter: name,
				Target:    symbols.FQNOf(sym),
				Origin:    expression.Origin(),
			}
		}
		result.values = append(result.values, live...)
	}
	return result, nil
}

// objectDestroyedError reports a source object the run destroyed.
func (e *executor) objectDestroyedError(expression queryplan.Expression, name, label string, at int64) error {
	return &Error{
		Kind:      ErrorObjectDestroyed,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Parameter: name,
		Target:    label,
		Actual:    strconv.FormatInt(at, 10),
		Origin:    expression.Origin(),
	}
}

// objectsDeclaredBy lists the session's objects an element declares: those it
// is the declaration of, or that are typed by it or a type conforming to it,
// split into the live ones and the ones the run destroyed.
func (e *executor) objectsDeclaredBy(expression queryplan.Expression, sym *symbols.Symbol) (live, destroyed []Value, err error) {
	err = e.eachSessionObject(expression, func(row Value) {
		inst, _, _ := row.Object()
		if !symbols.SameElement(objectDeclaration(inst), sym) && !e.objectConforms(inst, sym) {
			return
		}
		if _, gone := e.context.Runtime.Destroyed(inst); gone {
			destroyed = append(destroyed, row)
			return
		}
		live = append(live, row)
	})
	return live, destroyed, err
}

// stateMachinesOf lists the state machines an object exhibits, in its order.
func stateMachinesOf(inst *runtime.Instance) []*runtime.ObjectBehavior {
	var out []*runtime.ObjectBehavior
	for _, b := range inst.Behaviors() {
		if b.Kind == lower.ExhibitedState && b.State != nil {
			out = append(out, b)
		}
	}
	return out
}

// activeState describes one active leaf of a machine as a row, by the origins
// the graph lowered for the leaf and the states enclosing it.
func activeState(inst *runtime.Instance, label string, machine *runtime.ObjectBehavior, leaf *ast.StateNode) State {
	exec := machine.State
	graph := exec.Graph()
	enclosing := exec.EnclosingStates(leaf)
	names := make([]string, 0, len(enclosing))
	for _, s := range enclosing {
		names = append(names, stateName(graph, s))
	}
	return State{
		object:    inst,
		label:     label,
		machine:   machineName(machine),
		symbol:    stateSymbol(graph, graph.ID[leaf]),
		name:      stateName(graph, leaf),
		path:      exec.StatePath(leaf),
		region:    regionName(exec, leaf),
		enclosing: names,
		behavior:  machine.Symbol,
	}
}

// stateName is a state's name as its origin records it.
func stateName(graph *lower.StateGraph, state *ast.StateNode) string {
	return graph.Origins[graph.ID[state]].Name
}

// regionName names the innermost orthogonal region state stands in, its own or an
// ancestor's, "" for a state outside every region.
func regionName(exec *runtime.StateExecutor, state *ast.StateNode) string {
	if region := exec.RegionOf(state); region != nil {
		graph := exec.Graph()
		return graph.RegionOrigins[graph.RegionID[region]].Name
	}
	return ""
}

// machineName names a machine as the object exhibits it, or as declared when
// it is exhibited anonymously.
func machineName(machine *runtime.ObjectBehavior) string {
	if machine.Name != "" {
		return machine.Name
	}
	if sym := machine.State.StateMachineSymbol(); sym != nil {
		return sym.Name
	}
	return ""
}

// stateSymbol is the symbol declaring the state with id in the graph, found
// through the graph's provenance; nil for one lowering synthesized without a declaration.
func stateSymbol(graph *lower.StateGraph, id program.StateID) *symbols.Symbol {
	state := graph.Provenance.State(id)
	if state == nil {
		return nil
	}
	return graph.StateSymbol(state)
}

// stateNamed reports whether name denotes leaf or a state enclosing it, by
// the state's own name or by its path (`on.run`).
func stateNamed(exec *runtime.StateExecutor, leaf *ast.StateNode, name string) bool {
	graph := exec.Graph()
	chain := append(exec.EnclosingStates(leaf), leaf)
	parts := make([]string, 0, len(chain))
	for _, state := range chain {
		own := stateName(graph, state)
		parts = append(parts, own)
		if own == name || strings.Join(parts, ".") == name {
			return true
		}
	}
	return false
}

// machineDeclaresState reports whether any state of a machine, active or not,
// answers to name.
func machineDeclaresState(exec *runtime.StateExecutor, name string) bool {
	graph := exec.Graph()
	for _, state := range graph.States {
		if graph.HiddenStates[state] {
			continue
		}
		if stateNamed(exec, state, name) {
			return true
		}
	}
	return false
}

// rowKindError reports a row of a kind an operation's parameter does not take.
func (e *executor) rowKindError(expression queryplan.Expression, name string, kind ErrorKind, target string) error {
	return &Error{
		Kind:      kind,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Parameter: name,
		Target:    target,
		Origin:    expression.Origin(),
	}
}

// statePropertyValues reads a property of a state row: the row's own
// properties first, then the metadata of the state as declared.
func (e *executor) statePropertyValues(row Value, property string) ([]Value, bool, error) {
	values, present, _, err := e.statePropertyValuesWithSource(row, property)
	return values, present, err
}

// statePropertyValuesWithSource keeps the source of a delegated read: the
// terminal property may be a built-in the declaration does not shadow.
func (e *executor) statePropertyValuesWithSource(row Value, property string) ([]Value, bool, []valueSource, error) {
	return e.statePropertyValuesWithSourceMode(row, property, false)
}

// statePropertyValuesWithSourceMode carries the evidence flag into the
// declaration's read so evidence cannot run the isActive activity scan.
func (e *executor) statePropertyValuesWithSourceMode(row Value, property string, evidence bool) ([]Value, bool, []valueSource, error) {
	state, _ := row.State()
	origin := row.Origin()
	serve := func(values []Value) ([]Value, bool, []valueSource, error) {
		return values, true, sourcesOf(len(values), sourceModel), nil
	}
	text := func(values ...string) []Value {
		out := make([]Value, 0, len(values))
		for _, value := range values {
			out = append(out, valueAt(StringValue(value), origin))
		}
		return out
	}
	switch property {
	case propertyObject:
		return serve([]Value{valueAt(ObjectValue(state.object, state.label), origin)})
	case propertyPath:
		return serve(text(state.label))
	case propertyMachine:
		return serve(text(state.machine))
	case query.PropertyName:
		return serve(text(state.name))
	case propertyStatePath:
		return serve(text(state.path))
	case propertyState:
		if state.symbol == nil {
			return serve(nil)
		}
		return serve([]Value{valueAt(ElementValue(state.symbol), origin)})
	case propertyRegion:
		return serve(text(state.region))
	case propertyEnclosing:
		return serve(text(state.enclosing...))
	}
	if state.symbol == nil {
		return nil, false, nil, nil
	}
	values, reach, sources, err := e.propertyReachWithSourceMode(ElementValue(state.symbol), property, evidence)
	return values, reach != pathAbsent, sources, err
}
