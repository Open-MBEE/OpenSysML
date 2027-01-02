package runtime

import (
	"fmt"
	"maps"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// frame is one level of local bindings an evaluation reads: a calc invocation's
// parameter slots, a map of named values, or both.
type frame struct {
	slots       *slotFrame
	vars        map[string]Value
	cells       *bodyCells
	ensureCells func() *bodyCells
	// tracked is the store a snapshot copied its bindings from, so a value being
	// derived that reads the copy still depends on the binding; nil for a live frame.
	tracked *trackedBindings
	masked  map[string]bool
	visible map[string]bool
	// unvalued marks names the frame declares but holds no value for: a read
	// answers as missing, a write binds.
	unvalued map[string]bool
	// stated marks names a calc body stated without a value and nothing has written
	// since: the null the frame holds for one is the run's, not a value of the model.
	stated map[string]bool
	// stale are the bound values a snapshot found out of date, by name: a read derives
	// one from what the snapshot holds.
	stale map[string]*staleBinding
	// body is the scope of the body expression whose parameters the frame binds, nil for another's.
	body *symbols.Scope
	// aliases map the name of a redefined feature to the name of the feature
	// redefining it, which the frame binds it under (`in g :>> x` holds x as g).
	aliases map[string]string
	// held indexes the bindings by the feature each is a value of: the declared
	// feature and every feature it redefines, mapped to the name the frame binds
	// it under, so a read resolved to a feature finds its cell whatever else
	// shares the name (feature_identity.go).
	held map[*symbols.Symbol]string
	// first gives a nested state's attribute still pending under a name its first value,
	// set while that state's attributes are initialized (initializeStateAttributes).
	first func(key string) (bool, error)
	// perf is the action performance vars belongs to, if any, whose flow's nodes
	// the frame also answers for (action_frame.go).
	perf *actionFrame
	// step is the statement node of perf whose body reads the frame, which owns the
	// performances of the nodes that body declares; nil outside one.
	step *actionFrame
	// owner is the calc whose parameters, locals and outputs the frame binds, so a
	// qualified name of one of its members (`MassCase::result`) reads the binding.
	owner *loadedCalc
	// lexical marks local statement bindings, which are not qualified members.
	lexical bool
	// write is the run's own write path for a feature the frame binds — checked
	// against its declaration and mirrored or streamed the way the run's
	// statements write it — nil where the frame is a snapshot or plain bindings,
	// which a write lands in directly. f is the frame the write lands in, so a
	// frame derived by withVars still writes its own bindings.
	write func(f frame, name string, value Value) error
	// performed is the action whose performance a snapshot copied its bindings from,
	// so the copy still answers for a run of that action without the live perf.
	performed *symbols.Symbol
	// run numbers the behavior run the frame binds (Context.newRun), 0 for bindings
	// that are no run's; a function closing over the run is identified by it.
	run int64
	// merged are the behaviors whose runs' bindings the frame flattened into its
	// own (flattenFrames), which it still answers for.
	merged []*symbols.Symbol
	// flattened are the frames the frame flattened into its own, where a binding
	// another of the same name shadowed in it is still read.
	flattened []frame
	// whole is the frame this one shows only the names an expression reads of (viewOf);
	// what that expression invokes, written elsewhere, closes over whole. nil for none.
	whole *frame
	// firing is the state machine firing the frame's values are read within, so
	// `T.d` answers what the taken transition's trigger bound; nil outside a machine.
	firing *firing
	// machine is the state machine whose data the frame holds, whose active
	// configuration a read of a state's activity (StateActivity::isActive) consults.
	machine *StateExecutor
}

// firing is one transition being taken by a state machine, as the behaviors it
// performs read it: the transition and the values its trigger bound, by name.
type firing struct {
	taken   *lower.Transition
	payload map[string]Value
}

// mapFrame is a frame holding vars alone.
func mapFrame(vars map[string]Value) frame {
	return frame{vars: vars}
}

// ownedFrame is a frame holding the values a run of owner bound, by name.
func ownedFrame(owner *loadedCalc, vars map[string]Value) frame {
	return frame{vars: vars, owner: owner}
}

// viewOf is f showing only visible, for an expression that reads no other name of it.
func viewOf(f frame, visible map[string]bool) frame {
	view := f
	view.visible = visible
	if f.whole == nil {
		view.whole = &f
	}
	return view
}

// wholeFrames is frames with each view replaced by the frame it is a view of: the
// environment handed to what is written elsewhere than the expression viewing it.
func wholeFrames(frames []frame) []frame {
	for i := range frames {
		if frames[i].whole == nil {
			continue
		}
		whole := slices.Clone(frames)
		for j := i; j < len(whole); j++ {
			if whole[j].whole != nil {
				whole[j] = *whole[j].whole
			}
		}
		return whole
	}
	return frames
}

// runs reports whether the frame holds a run of behavior: an invocation or usage of
// that calc or one specializing it, or a performance of that action or one typed by it.
func (f frame) runs(ctx *Context, behavior *symbols.Symbol) bool {
	if run := f.running(); run != nil && ctx.isOrSpecializes(run, behavior) {
		return true
	}
	for _, run := range f.merged {
		if ctx.isOrSpecializes(run, behavior) {
			return true
		}
	}
	return false
}

// running is the behavior the frame holds a run of: its owning calc, else the
// action it performs; nil for plain bindings.
func (f frame) running() *symbols.Symbol {
	if f.owner != nil {
		return f.owner.Sym
	}
	return f.performs()
}

// performs is the action the frame holds a performance of: the live one's, or
// the one a snapshot copied; nil for a frame of a calc run or of plain bindings.
func (f frame) performs() *symbols.Symbol {
	if f.perf != nil && f.perf.scope != nil {
		return f.perf.scope.Owner()
	}
	return f.performed
}

// withVars is the frame holding vars in place of its own, still answering for
// the same run and performance.
func (f frame) withVars(vars map[string]Value) frame {
	return frame{
		vars: vars, masked: f.masked, visible: f.visible, unvalued: f.unvalued, stated: f.stated,
		aliases: f.aliases, held: f.held, perf: f.perf, step: f.step, owner: f.owner, lexical: f.lexical, write: f.write,
		performed: f.performed, run: f.run, merged: f.merged, firing: f.firing, machine: f.machine,
		tracked: f.tracked,
	}
}

// lookup finds name in the frame: a slot binding it, else the map.
func (f *frame) lookup(name string) (Value, bool) {
	name = program.Canonical(f.aliases, name)
	if f.visible != nil && !f.visible[name] {
		return Value{}, false
	}
	if f.unvalued[name] {
		return Value{}, false
	}
	if f.slots != nil {
		if value, ok := f.slots.lookup(name); ok {
			return value, true
		}
	}
	value, ok := f.vars[name]
	return value, ok
}

// read resolves a name and derives its body cell when the stored value is stale.
func (f frame) read(ctx *Context, name string) (Value, bool, error) {
	name = program.Canonical(f.aliases, name)
	if f.masked[name] || (f.visible != nil && !f.visible[name]) {
		return Value{}, false, nil
	}
	if f.unvalued[name] {
		return Value{}, false, &NoValueError{Feature: name}
	}
	if f.slots != nil {
		if value, ok := f.slots.lookup(name); ok {
			return value, true, nil
		}
	}
	if f.cells == nil && len(ctx.deriving) != 0 && f.ensureCells != nil {
		f.cells = f.ensureCells()
	}
	var value Value
	var ok bool
	if f.cells == nil {
		value, ok = f.vars[name]
	} else {
		var err error
		if value, ok, err = ctx.readBodyCell(f.cells, name); err != nil {
			return Value{}, false, err
		}
		if !ok && len(ctx.deriving) != 0 && f.perf != nil {
			// A feature of the performance read before it is valued: the value being
			// derived depends on it all the same, and derives again once it is written.
			if _, declared := f.perf.features[name]; declared {
				ctx.noteRead(nil, &f.cells.cell(name).fv)
			}
		}
	}
	if stale := f.stale[name]; !ok && stale != nil {
		var err error
		if value, err = stale.derive(ctx, name); err != nil {
			return Value{}, false, err
		}
		ok = true
	}
	if f.tracked != nil && len(ctx.deriving) != 0 {
		ctx.noteCopiedRead(f.tracked, name)
	}
	if held, ok := f.occurrenceValue(name, ok); ok {
		f.set(name, held) // the run's data mirrors what its occurrence holds
		return held, true, nil
	}
	if !ok && f.perf != nil && f.perf.unvalued[name] {
		// The performance's own attribute, unvalued: that is the answer, not
		// a same-named value some enclosing frame holds.
		return Value{}, false, &NoValueError{Feature: name}
	}
	return value, ok, nil
}

// occurrenceValue is what the occurrence the frame's run materialized holds for a
// feature the run declares, when a write landed there or the data holds no value:
// the occurrence is authoritative for the features the run declares.
func (f *frame) occurrenceValue(name string, valued bool) (Value, bool) {
	if f.lexical {
		return Value{}, false // a local only shares the feature's name; the run's own frame holds that
	}
	var occurrence *Instance
	switch {
	case f.machine != nil && f.machine.declaresAttribute(name):
		occurrence = f.machine.occurrence
	case f.perf != nil && f.perf.parent == nil && f.perf.perfs != nil:
		if _, declared := f.perf.features[name]; declared {
			occurrence = f.perf.perfs.occurrence
		}
	}
	if occurrence == nil {
		return Value{}, false
	}
	fv, held := occurrence.FeatureValues[name]
	if !held || !fv.Materialized || (valued && !fv.Written) {
		return Value{}, false
	}
	if value := fv.HeldValue(); value.Kind != ValInvalid {
		return value, true
	}
	return Value{}, false
}

// hides reports whether the frame masks name or keeps it out of sight, so a read
// of it passes to the frames outside.
func (f *frame) hides(name string) bool {
	name = program.Canonical(f.aliases, name)
	return f.masked[name] || (f.visible != nil && !f.visible[name])
}

// has reports whether the frame binds name or declares it unvalued.
func (f *frame) has(name string) bool {
	if f.unvalued[name] {
		return true
	}
	_, ok := f.lookup(name)
	return ok
}

// markUnvalued records a name the frame declares but holds no value for, which
// a read answers as missing and a write binds.
func (f *frame) markUnvalued(name string) {
	if f.unvalued == nil {
		f.unvalued = map[string]bool{}
	}
	f.unvalued[name] = true
}

// set binds name: in its slot when the frame has one for it, else in the map.
func (f frame) set(name string, value Value) {
	name = program.Canonical(f.aliases, name)
	delete(f.unvalued, name)
	delete(f.stated, name)
	if f.slots != nil && f.slots.set(name, value) {
		return
	}
	f.vars[name] = value
}

// setBody writes through the frame's dependency cell when one is present.
func (f frame) setBody(ctx *Context, name string, value Value) {
	name = program.Canonical(f.aliases, name)
	delete(f.unvalued, name)
	delete(f.stated, name)
	if f.slots != nil && f.slots.set(name, value) {
		return
	}
	if f.cells != nil {
		ctx.writeBodyCell(f.cells, name, value)
		return
	}
	f.vars[name] = value
}

// bindParam binds parameter i, named name: by position in the slots, else by name.
func (f frame) bindParam(i int, name string, value Value) {
	name = program.Canonical(f.aliases, name)
	delete(f.unvalued, name)
	delete(f.stated, name)
	if f.slots != nil {
		f.slots.bind(i, value)
		return
	}
	f.vars[name] = value
}

// each calls fn for every name the frame binds.
func (f frame) each(fn func(name string, value Value)) {
	if f.slots != nil {
		f.slots.each(func(name string, value Value) {
			name = program.Canonical(f.aliases, name)
			if !f.unvalued[name] && (f.visible == nil || f.visible[name]) {
				fn(name, value)
			}
		})
	}
	for name, value := range f.vars {
		name = program.Canonical(f.aliases, name)
		if !f.unvalued[name] && (f.visible == nil || f.visible[name]) {
			fn(name, value)
		}
	}
}

// visibleNames returns the visible names bound by the frame and its cells.
func (f frame) visibleNames() map[string]bool {
	names := make(map[string]bool, len(f.vars))
	f.each(func(name string, _ Value) { names[program.Canonical(f.aliases, name)] = true })
	if f.cells != nil {
		for _, name := range f.cells.order {
			names[program.Canonical(f.aliases, name)] = true
		}
	}
	for name := range f.unvalued {
		name = program.Canonical(f.aliases, name)
		if f.visible == nil || f.visible[name] {
			names[name] = true
		}
	}
	return names
}

// eachCurrent visits frame values after settling its tracked bindings.
func (f frame) eachCurrent(ctx *Context, fn func(name string, value Value)) error {
	if f.cells != nil {
		if err := ctx.deriveBodyCells(f.cells); err != nil {
			return err
		}
	}
	f.each(fn)
	return nil
}

// staleBinding is a bound value a snapshot found out of date, and the environment
// around it as the snapshot holds it.
type staleBinding struct {
	binding  bodyBinding
	env      *EvalContext
	deriving bool
}

// derive is the value the binding gives, of the feature name, in what the snapshot holds.
func (s *staleBinding) derive(ctx *Context, name string) (Value, error) {
	if s.deriving {
		return Value{}, fmt.Errorf("%w: %s", ErrCyclicFeatureValue, name)
	}
	s.deriving = true
	defer func() { s.deriving = false }()
	env := *s.env
	env.trace = ctx.trace // the reader's, as of any deferred expression (Value.exprEnv)
	return s.binding.evaluate(&env)
}

// outOfDate yields the names whose bound values the store is to derive again.
func (cells *bodyCells) outOfDate(yield func(name string, binding *bodyBinding)) {
	for _, name := range cells.order {
		cell := cells.cells[name]
		if cell.binding != nil && !cell.binding.frozen && !cell.fv.Written && !cell.fv.Materialized {
			yield(name, cell.binding)
		}
	}
}

// snapshot copies the frame's bindings, and the aliases they are read through,
// into storage of its own, unchanged by whatever later reuses the frame's. The
// copy still answers for the run it was taken from, though not for its flow's nodes.
func (f frame) snapshot() frame {
	vars := make(map[string]Value, f.width())
	f.each(func(name string, value Value) { vars[name] = value })
	out := ownedFrame(f.owner, vars)
	out.performed, out.run, out.merged, out.lexical = f.performs(), f.run, f.merged, f.lexical
	if f.visible != nil {
		out.visible = make(map[string]bool, len(f.visible))
		for name, visible := range f.visible {
			out.visible[name] = visible
		}
	}
	out.unvalued = maps.Clone(f.unvalued)
	out.stated = maps.Clone(f.stated)
	out.stale, out.body = f.stale, f.body
	if len(f.aliases) > 0 {
		out.aliases = make(map[string]string, len(f.aliases))
		for name, alias := range f.aliases {
			out.aliases[name] = alias
		}
	}
	out.firing = f.firing.snapshot()
	out.machine = f.machine
	out.held = f.held
	out.tracked = f.trackedBindings()
	return out
}

// trackedBindings is the store a snapshot of the frame copies its bindings from:
// the frame's own, or the one a snapshot it is itself was taken from.
func (f frame) trackedBindings() *trackedBindings {
	if f.cells == nil {
		return f.tracked
	}
	tracked := &trackedBindings{cells: f.cells}
	if perf := f.perf; perf != nil {
		tracked.declared = func(name string) bool { _, ok := perf.features[name]; return ok }
	}
	return tracked
}

// snapshot copies the firing and its payload into independent storage.
func (f *firing) snapshot() *firing {
	if f == nil {
		return nil
	}
	out := &firing{taken: f.taken}
	if len(f.payload) > 0 {
		out.payload = make(map[string]Value, len(f.payload))
		for name, value := range f.payload {
			out.payload[name] = value
		}
	}
	return out
}

// width is the number of names the frame binds.
func (f frame) width() int {
	n := len(f.vars)
	if f.slots != nil {
		n += f.slots.width()
	}
	return n
}

// slotFrame holds a calc invocation's parameters by position, the names coming
// from its shape, so binding and reading them index rather than hash.
type slotFrame struct {
	names  []string
	values []Value
	bound  []bool
}

// reset prepares the frame for a calc binding the named parameters, with none
// bound yet, reusing the storage it holds.
func (s *slotFrame) reset(names []string) {
	s.names = names
	n := len(names)
	if cap(s.values) < n {
		s.values = make([]Value, n)
		s.bound = make([]bool, n)
	} else {
		s.values = s.values[:n]
		s.bound = s.bound[:n]
		clear(s.values)
		clear(s.bound)
	}
}

// release drops what the frame holds, keeping its storage for the next reset.
func (s *slotFrame) release() {
	clear(s.values)
	clear(s.bound)
	s.names = nil
	s.values = s.values[:0]
	s.bound = s.bound[:0]
}

// bind binds the parameter in slot i.
func (s *slotFrame) bind(i int, value Value) {
	s.values[i] = value
	s.bound[i] = true
}

// lookup finds a bound parameter by name.
func (s *slotFrame) lookup(name string) (Value, bool) {
	for i, n := range s.names {
		if n == name && s.bound[i] {
			return s.values[i], true
		}
	}
	return Value{}, false
}

// set binds the parameter named name and reports whether there is one.
func (s *slotFrame) set(name string, value Value) bool {
	for i, n := range s.names {
		if n == name {
			s.bind(i, value)
			return true
		}
	}
	return false
}

// each calls fn for every bound parameter.
func (s *slotFrame) each(fn func(name string, value Value)) {
	for i, n := range s.names {
		if s.bound[i] {
			fn(n, s.values[i])
		}
	}
}

// width is the number of bound parameters.
func (s *slotFrame) width() int {
	n := 0
	for _, b := range s.bound {
		if b {
			n++
		}
	}
	return n
}
