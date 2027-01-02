package smt

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// PropertyKind is what a property asks of every state of a run.
type PropertyKind int

const (
	// PropertyDeadlock asks that no run stops with a token left that can never act.
	PropertyDeadlock PropertyKind = iota
	// PropertyRequirement asks that a requirement's conditions hold at every move boundary.
	PropertyRequirement
	// PropertyConstraint asks that a constraint's conditions hold at every move boundary.
	PropertyConstraint
	// PropertySatisfaction asks that a satisfaction the performing object's type states holds at every move boundary.
	PropertySatisfaction
	// PropertyConditions asks that requirements and constraints together hold at every move boundary.
	PropertyConditions
)

func (k PropertyKind) String() string {
	switch k {
	case PropertyDeadlock:
		return "deadlock freedom"
	case PropertyRequirement:
		return "requirement"
	case PropertyConstraint:
		return "constraint"
	case PropertySatisfaction:
		return "satisfaction"
	case PropertyConditions:
		return "conditions"
	}
	return fmt.Sprintf("property(%d)", int(k))
}

// Property is a property of the runs of an encoding, decided at every state the
// interpreter reaches: after move 0 (the initial state) through move k.
type Property struct {
	Kind PropertyKind
	// Conditions are the requirements and constraints asked about, in the order
	// named; none for deadlock freedom. Several hold together, as one property.
	Conditions []*symbols.Symbol
	// Asserted are the Conditions the action asserts of its own performance, each
	// with the scope it resolves in; one that cannot be evaluated is not violated.
	Asserted map[*symbols.Symbol]*symbols.Scope
	// Name is the property as a verdict names it.
	Name string
	// Violated[i] holds when state i violates the property: a required
	// condition false there, or move i stuttered with tokens left.
	Violated []*solve.Term
	// Undefined[i] holds when the interpreter could not evaluate the property
	// at state i: a feature it reads holds no value, or a side condition fails.
	Undefined []*solve.Term
}

// Deadlock is the property that no run stops short: a move stutters only once
// the flow is complete.
func (e *Encoding) Deadlock() *Property {
	p := &Property{Kind: PropertyDeadlock, Name: "deadlock freedom",
		Violated: make([]*solve.Term, e.Moves+1), Undefined: make([]*solve.Term, e.Moves+1)}
	p.Violated[0] = not(or(or(e.Choosable[0]...), e.Completed[0]))
	p.Undefined[0] = solve.BoolTerm(false)
	for i := 1; i <= e.Moves; i++ {
		stutter := eq(solve.VarTerm(e.Choices[i-1].Choice), solve.ValueTerm(e.Sorts.Choice, Stutter))
		p.Violated[i] = and(stutter, not(e.Completed[i-1]))
		p.Undefined[i] = solve.BoolTerm(false)
	}
	return p
}

// Conditions is the property that every one of syms' requirements and constraints
// (inherited conditions included) holds at every state: a state violating any
// violates it, one where any cannot be evaluated leaves it undefined; one reading
// a feature the action does not carry is refused. An empty set is refused as no condition.
func (e *Encoding) Conditions(ctx *runtime.Context, syms []*symbols.Symbol, scope *symbols.Scope) (*Property, error) {
	return e.ConditionsAsserting(ctx, nil, syms, scope)
}

// ConditionsAsserting is Conditions with the constraints the action asserts of itself:
// a state where one is false violates the property, one where it is undefined does not.
func (e *Encoding) ConditionsAsserting(ctx *runtime.Context, asserted []runtime.Asserted, syms []*symbols.Symbol, scope *symbols.Scope) (*Property, error) {
	if len(syms) == 0 && len(asserted) == 0 {
		return nil, fmt.Errorf("%w: no constraint or requirement named", runtime.ErrNotAConstraint)
	}
	p := &Property{Violated: make([]*solve.Term, e.Moves+1), Undefined: make([]*solve.Term, e.Moves+1),
		Asserted: make(map[*symbols.Symbol]*symbols.Scope, len(asserted))}
	for i := range p.Violated {
		p.Violated[i], p.Undefined[i] = solve.BoolTerm(false), solve.BoolTerm(false)
	}
	var names []string
	add := func(sym *symbols.Symbol, scope *symbols.Scope, asserted bool) error {
		kind, expr, err := e.condition(ctx, sym, scope)
		if err != nil {
			return err
		}
		switch {
		case len(p.Conditions) == 0:
			p.Kind = kind
		case p.Kind != kind:
			p.Kind = PropertyConditions
		}
		p.Conditions = append(p.Conditions, sym)
		names = append(names, kind.String()+" "+runtime.SymbolText(sym))
		for s := 0; s <= e.Moves; s++ {
			value, defined := e.environment(e.States[s]).evaluate(expr)
			p.Violated[s] = or(p.Violated[s], and(defined, not(value)))
			if !asserted {
				p.Undefined[s] = or(p.Undefined[s], not(defined))
			}
		}
		return nil
	}
	for _, a := range asserted {
		if slices.Contains(syms, a.Symbol) {
			continue
		}
		p.Asserted[a.Symbol] = a.Scope
		if err := add(a.Symbol, a.Scope, true); err != nil {
			return nil, err
		}
	}
	for _, sym := range syms {
		if err := add(sym, scope, false); err != nil {
			return nil, err
		}
	}
	p.Name = strings.Join(names, " and ")
	return p, nil
}

// Assume asserts sym's requirement or constraint over state 0 alone, narrowing the
// initial states the queries range over; it is translated and refused as a property is.
func (e *Encoding) Assume(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope) error {
	kind, expr, err := e.condition(ctx, sym, scope)
	if err != nil {
		return err
	}
	name := kind.String() + " " + sym.Name
	value, defined := e.environment(e.States[0]).evaluate(expr)
	e.assert(and(defined, value), "assumed "+name)
	e.Assumptions = append(e.Assumptions, name)
	return nil
}

// condition translates sym's conditions (inherited ones included) over the
// encoding's features, telling a requirement from a constraint.
func (e *Encoding) condition(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope) (PropertyKind, *solve.Expression, error) {
	if sym == nil {
		return 0, nil, fmt.Errorf("%w: no constraint or requirement named", runtime.ErrNotAConstraint)
	}
	translator, conds, kind, err := e.conditionsOf(ctx, sym, scope)
	if err != nil {
		return 0, nil, err
	}
	expr, err := translator.Conditions(conds)
	if err != nil {
		return 0, nil, err
	}
	if err := e.adopt(translator, expr, kind.String()+" "+sym.Name, boundParameters(ctx, sym), adopting{performer: kind == PropertySatisfaction}); err != nil {
		return 0, nil, err
	}
	if kind == PropertySatisfaction {
		if err := e.subsetting(expr, kind.String()+" "+sym.Name, make(map[string]bool)); err != nil {
			return 0, nil, err
		}
	}
	return kind, expr, nil
}

// subsetting refuses a satisfaction that reads, directly or through the features an expression
// values, a feature of the performing object related to another by subsetting, or a feature
// of another object, which is not the performing object's own.
func (e *Encoding) subsetting(expr *solve.Expression, within string, seen map[string]bool) error {
	for _, read := range expressionReads(expr) {
		if seen[read.Name] {
			continue
		}
		seen[read.Name] = true
		if read.Symbol != nil && !e.heldObjects(read) {
			name := e.held.PerformerFeature(read.Symbol).Name
			if other := e.held.PerformerSubsetting(name); other != "" && e.held.PerformerMember(name) != nil {
				return &UnsupportedError{Node: nodeLabel(initialOf(e.Flow.Graph)), Construct: within,
					Reason: "`" + name + "` and `" + other + "` of the performing object are related by subsetting, which the encoding does not carry"}
			}
		}
		if d, derived := e.derived[read.Name]; derived {
			if chained := e.chained[d.expr]; chained != nil {
				return &UnsupportedError{Node: nodeLabel(initialOf(e.Flow.Graph)), Construct: within,
					Reason: "it reads " + chained.Name + ", a feature the action does not carry; objects and their features are encoded by a later stage"}
			}
			if err := e.subsetting(d.expr, within, seen); err != nil {
				return err
			}
		}
	}
	return nil
}

// conditionsOf starts the translation of what sym states: a constraint's or requirement's
// conditions, or those of the requirement a satisfaction asserts of the performing object.
func (e *Encoding) conditionsOf(ctx *runtime.Context, sym *symbols.Symbol, scope *symbols.Scope) (*solve.Translator, []runtime.Condition, PropertyKind, error) {
	if assertion, err := ctx.SatisfyAssertionOf(sym); err == nil && assertion.StatingType() != nil {
		if !e.held.PerformerStates(sym) {
			return nil, nil, 0, &UnsupportedError{Construct: "satisfaction " + sym.Name + " of another object",
				Reason: "an object of " + ctx.QualifiedName(assertion.StatingType()) + " states it, not the performing object; the encoding carries the performing object's features only"}
		}
		translator, conds, err := solve.PerformerSatisfaction(ctx, assertion, e.held)
		return translator, conds, PropertySatisfaction, err
	}
	kind := PropertyConstraint
	if err := runtime.RequireConstraint(sym); err != nil {
		if runtime.RequireRequirement(sym) != nil {
			return nil, nil, 0, err
		}
		kind = PropertyRequirement
	}
	subject := solve.Subject{Kind: kind.String(), Name: sym.Name, Symbol: sym, Negated: runtime.NegatedDecl(sym)}
	translator, err := solve.NewTranslator(ctx, subject)
	return translator, ctx.ConditionsOf(sym, scope), kind, err
}

// carryAsserted makes features of the attributes of the performing object that an asserted
// constraint reads; what it cannot translate is refused where the property is built.
func (e *Encoding) carryAsserted(a runtime.Asserted) {
	translator, conds, kind, err := e.conditionsOf(e.ctx, a.Symbol, a.Scope)
	if err != nil {
		return
	}
	expr, err := translator.Conditions(conds)
	if err != nil {
		return
	}
	_ = e.adopt(translator, expr, a.Symbol.Name, boundParameters(e.ctx, a.Symbol), adopting{carry: true, performer: kind == PropertySatisfaction})
}

// Consistency is satisfiable exactly when some initial state meets the
// assumptions; unsat, the assumptions admit none and every query is vacuous.
func (e *Encoding) Consistency() *solve.Query {
	return e.query(solve.BoolTerm(true), "an initial state under the assumptions")
}

// boundParameters are the features of a condition's own that a binding values
// (`in v = n` on a constraint usage), which read what the binding names.
func boundParameters(ctx *runtime.Context, sym *symbols.Symbol) map[*symbols.Symbol]runtime.EffectiveFeature {
	bound := make(map[*symbols.Symbol]runtime.EffectiveFeature)
	for _, f := range ctx.FeaturesOf(sym) {
		if f.Symbol != nil && f.DefaultValueID != 0 && f.Binds() {
			bound[f.Symbol] = f
		}
	}
	return bound
}

// adopt rewrites a property's reads to the encoding's features and declares the
// sorts it ranges over: a bound parameter reads its binding, and a read of a
// feature no state carries is refused, or with carry made a feature when it is an
// attribute of the performing object, which is all a carrying adoption does.
func (e *Encoding) adopt(translator *solve.Translator, expr *solve.Expression, within string, bound map[*symbols.Symbol]runtime.EffectiveFeature, how adopting) error {
	carry := how.carry
	a := &adoption{
		e: e, translator: translator, expr: expr, within: within, bound: bound, carry: carry, performer: how.performer,
		label:   nodeLabel(initialOf(e.Flow.Graph)),
		reading: make(map[*symbols.Symbol]bool),
		reach:   reaches{always: make(map[string]bool), tracing: make(map[*solve.Var]bool)},
	}
	visit, reach := a.visit, &a.reach
	expr.Term = solve.Substitute(expr.Term, visit)
	for i, d := range expr.Defined {
		expr.Defined[i] = solve.Substitute(d, visit)
	}
	if a.refused != nil || carry {
		return a.refused
	}
	expr.Reached = reach.sometimes
	e.noteQueryOf(translator, expr.Term)
	return nil
}

// adopting is how adopt reads an expression: carry makes features of the performing
// object's attributes, and performer marks a satisfaction that object states, whose
// reads are the object's own only where their path starts at it.
type adopting struct {
	carry, performer bool
}

// adoption is one expression being adopted into an encoding, and what reading it has found.
type adoption struct {
	e          *Encoding
	translator *solve.Translator
	expr       *solve.Expression
	within     string
	bound      map[*symbols.Symbol]runtime.EffectiveFeature
	carry      bool
	performer  bool
	label      string
	// refused is the first refusal met; reading holds the parameters whose bindings are being read.
	refused error
	reading map[*symbols.Symbol]bool
	reach   reaches
}

// refuse records that the expression reads v, which the action does not carry.
func (a *adoption) refuse(v *solve.Var) {
	if a.refused == nil {
		a.refused = &UnsupportedError{Node: a.label, Construct: a.within,
			Reason: "it reads " + v.Name + ", a feature the action does not carry; objects and their features are encoded by a later stage"}
	}
}

// visit gives the term standing for v in the encoding, or nil where v stands for itself.
func (a *adoption) visit(v *solve.Var) *solve.Term {
	e := a.e
	if a.performer && len(v.Steps) > 1 && !e.ownRun(v) {
		a.refuse(v)
		return nil
	}
	held := e.resolve(v)
	outer, traced := a.reach.enter(v, a.visit)
	if traced {
		defer a.reach.leave(v, outer)
	}
	if _, ok := e.features[held.Name]; !ok {
		return a.unheld(v, held)
	}
	if traced {
		a.reach.read(held.Name)
	}
	if held == v {
		return nil
	}
	return solve.VarTerm(held)
}

// unheld is visit for a v the encoding holds no feature for: the performer's own is
// carried, and a bound parameter reads its binding.
func (a *adoption) unheld(v, held *solve.Var) *solve.Term {
	e := a.e
	f, binds := a.bound[v.Symbol]
	if _, _, owned := e.held.PerformerValue(v.Symbol); a.carry && !binds && owned && !e.heldObjects(v) {
		e.features[held.Name], e.canonical[e.held.PerformerFeature(v.Symbol)] = held, held
		return nil
	}
	if !binds || a.reading[v.Symbol] {
		a.refuse(v)
		return nil
	}
	value, err := a.translator.Expression(e.ctx.ExprEntry(f.DefaultValueID), f.DefaultScope(), a.within)
	if err != nil {
		if a.refused == nil {
			a.refused = refusal(a.label, a.within, err)
		}
		return nil
	}
	a.reading[v.Symbol] = true
	defer delete(a.reading, v.Symbol)
	// The binding is evaluated where the parameter is read: one a short circuit skips need not be defined.
	for _, d := range value.Defined {
		if v.Reached != nil {
			d = solve.Or(solve.Not(v.Reached), d)
		}
		a.expr.Defined = append(a.expr.Defined, solve.Substitute(d, a.visit))
	}
	return solve.Substitute(value.Term, a.visit)
}

// noteQueryOf has the query declare the sorts translator read and note the arithmetic term asks of the solver.
func (e *Encoding) noteQueryOf(translator *solve.Translator, term *solve.Term) {
	declared := make(map[string]bool, len(e.Query.Sorts))
	for _, s := range e.Query.Sorts {
		declared[s.Name] = true
	}
	for _, s := range translator.Sorts() {
		if !declared[s.Name] {
			e.Query.Sorts = append(e.Query.Sorts, s)
		}
	}
	e.Query.Nonlinear = e.Query.Nonlinear || nonlinear([]solve.Assertion{{Term: term}})
	e.Query.IntegerDivision = e.Query.IntegerDivision || integerDivision([]solve.Assertion{{Term: term}})
}

// reaches collects, per feature a property reads, the condition under which the
// evaluator reads it: within is that of the bound parameter being read through.
type reaches struct {
	always    map[string]bool
	sometimes map[string]*solve.Term
	within    *solve.Term
	tracing   map[*solve.Var]bool
}

// enter starts the read of v under the condition the evaluator reaches it, answering the
// one to restore; traced is false for a read met while tracing v's own condition.
func (r *reaches) enter(v *solve.Var, visit func(*solve.Var) *solve.Term) (outer *solve.Term, traced bool) {
	if r.tracing[v] {
		return nil, false
	}
	r.tracing[v] = true
	outer = r.within
	if v.Reached != nil {
		reached := solve.Substitute(v.Reached, visit)
		if outer != nil {
			reached = and(outer, reached)
		}
		r.within = reached
	}
	return outer, true
}

// leave ends the read of v, restoring the condition enter answered as outer.
func (r *reaches) leave(v *solve.Var, outer *solve.Term) {
	delete(r.tracing, v)
	r.within = outer
}

// read records feature name read under the condition now within, nil for every path.
func (r *reaches) read(name string) {
	switch {
	case r.always[name]:
	case r.within == nil:
		r.always[name] = true
		delete(r.sometimes, name)
	default:
		if r.sometimes == nil {
			r.sometimes = make(map[string]*solve.Term)
		}
		if earlier := r.sometimes[name]; earlier != nil {
			r.sometimes[name] = or(earlier, r.within)
		} else {
			r.sometimes[name] = r.within
		}
	}
}

// exact holds when state i is one the interpreter reaches as encoded: no move
// so far failed, overflowed the token slots or ran a body loop past its unrolling.
func (e *Encoding) exact(i int) *solve.Term {
	return and(not(solve.VarTerm(e.States[i].Failed)), not(e.cut(i)))
}

// cut holds when a bound has cut state i short of the interpreter's run: a
// fork found no free slot, or a body loop ran past its unrolling.
func (e *Encoding) cut(i int) *solve.Term {
	s := e.States[i]
	terms := make([]*solve.Term, 0, len(s.Loop)+1)
	if s.Overflow != nil {
		terms = append(terms, solve.VarTerm(s.Overflow))
	}
	for _, flag := range s.Loop {
		terms = append(terms, solve.VarTerm(flag))
	}
	return or(terms...)
}

// MarkVar is the integer variable a violation or failure query adds: the state
// its model points at, so a witness knows how far to replay.
const MarkVar = "mark"

// Violation is satisfiable exactly when some run reaches, without an error, a state violating p;
// its model decodes as a witness through MarkVar.
func (e *Encoding) Violation(p *Property) *solve.Query {
	cases := make([]*solve.Term, 0, e.Moves+1)
	for i := 0; i <= e.Moves; i++ {
		cases = append(cases, and(e.exact(i), p.Violated[i]))
	}
	return e.marked(cases, "violation of "+p.Name)
}

// Failure is satisfiable exactly when some run within the bounds meets what the interpreter
// reports as an error: a body or guard that fails, or p undecidable.
func (e *Encoding) Failure(p *Property) *solve.Query {
	cases := make([]*solve.Term, 0, e.Moves+1)
	for i := 0; i <= e.Moves; i++ {
		failed := solve.VarTerm(e.States[i].Failed)
		if p != nil {
			failed = or(failed, p.Undefined[i])
		}
		cases = append(cases, and(not(e.cut(i)), failed))
	}
	return e.marked(cases, "failure")
}

// Completion is satisfiable exactly when some run completes within the bounds, MarkVar naming
// the state; its models, told apart by Outputs, are the exploration's outcomes.
func (e *Encoding) Completion() *solve.Query {
	cases := make([]*solve.Term, 0, e.Moves+1)
	for i := 0; i <= e.Moves; i++ {
		cases = append(cases, and(e.exact(i), e.Completed[i]))
	}
	return e.marked(cases, "completion")
}

// Output is one attribute of the action as a completed run leaves it: the copy
// of its value the final state holds, and whether it holds one.
type Output struct {
	Name string
	Var  *solve.Var
	// Has is nil for an attribute that holds a value in every state.
	Has *solve.Var
	// Sequence reports a feature the interpreter holds as a sequence of its one
	// value, which a result spells as such (`[2]`).
	Sequence bool
}

// Outputs are the features the performance holds as the final state leaves
// them, in declaration order: what the interpreter reports as a run's results.
func (e *Encoding) Outputs() []Output {
	final := e.States[e.Moves]
	features := e.held.Features()
	outputs := make([]Output, 0, len(features))
	for _, attr := range features {
		scope := attr.Scope
		if scope == nil {
			scope = e.Flow.Graph.Scope
		}
		base, ok := e.features[e.translatedName(attr.Name, scope)]
		if !ok {
			continue
		}
		out := Output{Name: attr.Name, Var: final.value(base)}
		if held, ok := e.held.Value(attr.Name); ok && held.Kind == runtime.ValSequence {
			out.Sequence = true
		}
		if e.flagged[base.Name] {
			out.Has = final.has(base)
		}
		outputs = append(outputs, out)
	}
	return outputs
}

// marked is the query satisfiable when some state i meets cases[i], with
// MarkVar naming the first such state of the run in every model.
func (e *Encoding) marked(cases []*solve.Term, role string) *solve.Query {
	mark := intVar(MarkVar)
	terms := make([]*solve.Term, len(cases))
	for i, c := range cases {
		first := make([]*solve.Term, 0, i+2)
		first = append(first, eq(solve.VarTerm(mark), solve.IntTerm(int64(i))), c)
		for _, earlier := range cases[:i] {
			first = append(first, not(earlier))
		}
		terms[i] = and(first...)
	}
	q := e.query(or(terms...), role)
	q.Vars = append(slices.Clone(e.Query.Vars), mark)
	return q
}

// Uncertainty is satisfiable exactly when some non-failing run is cut short by a bound (a token
// live after move k, a loop past its unrolling, no free slot); unsat makes an unsat property proved.
func (e *Encoding) Uncertainty() *solve.Query {
	k := e.Moves
	live := or(e.Choosable[k]...)
	return e.query(and(not(solve.VarTerm(e.States[k].Failed)), or(live, e.cut(k))), "cut by the bound")
}

// Cut is which bounds a model of Uncertainty shows reached.
type Cut struct {
	// Moves: a token may still act after move k.
	Moves bool
	// Unroll: a body loop ran past its unrolling.
	Unroll bool
	// Slots: a fork found no free token slot.
	Slots bool
}

// Cuts reads a model of Uncertainty back as the bounds it reached.
func (e *Encoding) Cuts(result *solve.Result) (Cut, error) {
	if result == nil || result.Status != solve.StatusSat || len(result.Model) == 0 {
		return Cut{}, ErrNoWitness
	}
	m, err := readModel(result.Model)
	if err != nil {
		return Cut{}, err
	}
	var c Cut
	s := e.States[e.Moves]
	for _, slot := range s.Slots {
		able, err := m.boolean(slot.Able.Name)
		if err != nil {
			return Cut{}, err
		}
		c.Moves = c.Moves || able
	}
	for _, flag := range s.Loop {
		ran, err := m.boolean(flag.Name)
		if err != nil {
			return Cut{}, err
		}
		c.Unroll = c.Unroll || ran
	}
	if s.Overflow != nil {
		if c.Slots, err = m.boolean(s.Overflow.Name); err != nil {
			return Cut{}, err
		}
	}
	return c, nil
}

// query is the relation with one more assertion, sharing the relation's own.
func (e *Encoding) query(term *solve.Term, role string) *solve.Query {
	q := *e.Query
	q.Assertions = make([]solve.Assertion, 0, len(e.Query.Assertions)+1)
	q.Assertions = append(q.Assertions, e.Query.Assertions...)
	q.Assertions = append(q.Assertions, solve.Assertion{
		Term: term,
		From: solve.Provenance{Kind: "action", Element: e.Query.Element, Condition: role, Role: solve.RoleRequired},
	})
	return &q
}
