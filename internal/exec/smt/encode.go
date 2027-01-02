package smt

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/exec/solve"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Encoding is the transition relation of one action's flow over k moves: the
// states after each move, the choice each move makes, and the assertions that
// tie state i to state i-1 as one step of the interpreter would.
type Encoding struct {
	// ctx holds the model's expression table, where a held feature's value is read.
	ctx *runtime.Context

	Flow   *Flow
	Sorts  Sorts
	Moves  int
	Unroll int
	// States[i] is the state after move i; States[0] is the initial state.
	States []*State
	// Choices[i-1] is the choice made in move i.
	Choices []*Move
	// Features are the variables the bodies and guards read or write, one per
	// feature, ordered by name; each state holds a copy of every one.
	Features []*solve.Var
	// Choosable[i][t] holds when the token in slot t may act from state i.
	Choosable [][]*solve.Term
	// Completed[i] holds when no token is left in state i.
	Completed []*solve.Term
	// Inputs are the features of the initial state, free in their domains or
	// pinned at the model's values, in the order the performance declares them.
	Inputs []Input
	// Assumptions names the conditions Assume asserted over the initial state, in order.
	Assumptions []string
	// Sorts, variables and assertions of the relation, for a query to build on.
	Query *solve.Query

	translator *solve.Translator
	features   map[string]*solve.Var
	// canonical maps a feature's symbol to its variable, so a chain naming a
	// node's pin (`p.v`) reads the variable the pin's own name declares.
	canonical map[*symbols.Symbol]*solve.Var
	aliases   map[string]*solve.Var
	flagged   map[string]bool
	domains   map[string]*solve.Term
	exprs     map[*lower.ExprEntry]*solve.Expression
	// chained is, by expression, the first read it makes through another feature
	// (`peer.n`), which a satisfaction of the performing object may not take for its own.
	chained map[*solve.Expression]*solve.Var
	// derived is, by variable name, each feature valued by an expression over
	// other features: never framed, defined per state and substituted at every read.
	derived map[string]derivedFeature
	// asserted are the constraints whose reads of the performing object are carried.
	asserted []runtime.Asserted
	// assigned is, by variable name, the refusal of each feature a body assigns,
	// should the feature prove valued by an expression over other features.
	assigned map[string]*UnsupportedError
	// pins are the features each node's performance starts afresh; pending
	// holds the delivery an object flow left at a pin, keyed by the pin.
	pins    map[Node][]pin
	pending map[string]*solve.Var
	// marks are the Boolean features of the encoding's own bookkeeping, every one
	// false at the start; waiting are those flagging a streamed value unreceived.
	marks   map[string]*solve.Var
	waiting []*solve.Var
	// streaming are the pins whose value is being carried over streaming flows, so
	// a flow leading it back to one of them is the interpreter's cycle error.
	streaming map[*solve.Var]bool
	// results are the features an inline expression node writes its value to.
	results map[Node]*solve.Var
	// held are the values the performance holds at its start, ahead of its defaults;
	// unbound indexes the inputs it holds none for.
	held    runtime.Held
	unbound map[string]bool
	// releases names the bound features the question leaves free; released indexes them.
	releases []string
	released map[string]bool
	fresh    int
	// pair is the two-copy relation, built on first use.
	pair *Pair
}

// pin is one feature a node's performance holds, and its declared default.
type pin struct {
	feature lower.Feature
	v       *solve.Var
}

// Unrolling bounds an encoding: the Moves the flow graph takes, and the times each body loop is unrolled.
type Unrolling struct {
	Moves, Loops int
}

// Encode builds the transition relation of action's flow graph for k moves,
// unrolling each body loop unroll times. The action's features resolve as the
// interpreter resolves them, through ctx; held is what the performance holds at
// its start: its features, own and inherited, and their values ahead of the
// defaults it declares. A feature held bound by nothing is free in state 0, in
// the domain its declared type gives it; releases names bound ones to free too.
func Encode(ctx *runtime.Context, action *symbols.Symbol, graph *lower.ActionGraph, held runtime.Held, releases []string, k, unroll int) (*Encoding, error) {
	return EncodeAsserting(ctx, action, graph, held, releases, nil, Unrolling{Moves: k, Loops: unroll})
}

// EncodeAsserting is Encode carrying the attributes of the performing object that the
// asserted constraints read, so a property over them ranges over what the object holds.
func EncodeAsserting(ctx *runtime.Context, action *symbols.Symbol, graph *lower.ActionGraph, held runtime.Held, releases []string, asserted []runtime.Asserted, bound Unrolling) (*Encoding, error) {
	k, unroll := bound.Moves, bound.Loops
	f, err := Analyze(graph, ctx.Semantics(), k)
	if err != nil {
		return nil, err
	}
	if unroll < 0 {
		return nil, fmt.Errorf("smt: an unroll bound of %d iterations", unroll)
	}
	name := "action"
	if action != nil {
		name = action.Name
	}
	released := make(map[string]bool, len(releases))
	for _, release := range releases {
		released[release] = true
	}
	unbound := make(map[string]bool)
	for _, attr := range held.Unbound() {
		unbound[attr.Name] = true
	}
	translator, err := solve.NewTranslator(ctx, solve.Subject{Kind: "action", Name: name, Symbol: action})
	if err != nil {
		return nil, err
	}
	e := &Encoding{
		ctx:        ctx,
		Flow:       f,
		Sorts:      newSorts(name, f),
		Moves:      k,
		Unroll:     unroll,
		translator: translator,
		features:   make(map[string]*solve.Var),
		canonical:  make(map[*symbols.Symbol]*solve.Var),
		aliases:    make(map[string]*solve.Var),
		flagged:    make(map[string]bool),
		domains:    make(map[string]*solve.Term),
		exprs:      make(map[*lower.ExprEntry]*solve.Expression),
		chained:    make(map[*solve.Expression]*solve.Var),
		derived:    make(map[string]derivedFeature),
		pins:       make(map[Node][]pin),
		pending:    make(map[string]*solve.Var),
		marks:      make(map[string]*solve.Var),
		results:    make(map[Node]*solve.Var),
		held:       held,
		asserted:   asserted,
		unbound:    unbound,
		releases:   releases,
		released:   released,
		Query:      &solve.Query{Kind: "action", Element: name},
	}
	if err := e.checkReleases(name); err != nil {
		return nil, err
	}
	if err := e.collectFeatures(); err != nil {
		return nil, err
	}
	e.Query.Sorts = append(e.Query.Sorts, e.Sorts.Node, e.Sorts.Edge, e.Sorts.Choice)
	e.Query.Sorts = append(e.Query.Sorts, translator.Sorts()...)
	for i := 0; i <= k; i++ {
		e.States = append(e.States, newState(e.Sorts, f, i))
		e.declare(e.stateVars(e.States[i])...)
	}
	for i := 1; i <= k; i++ {
		m := newMove(e.Sorts, f, i)
		e.Choices = append(e.Choices, m)
		e.declare(m.vars()...)
	}
	e.Choosable = make([][]*solve.Term, k+1)
	e.Completed = make([]*solve.Term, k+1)
	for i := 0; i <= k; i++ {
		s := e.States[i]
		e.Choosable[i] = make([]*solve.Term, len(s.Slots))
		for t, term := range e.choosable(s) {
			e.assert(eq(solve.VarTerm(s.Slots[t].Able), term), fmt.Sprintf("state %d: slot %d may act", i, t))
			e.Choosable[i][t] = solve.VarTerm(s.Slots[t].Able)
		}
		e.Completed[i] = e.completed(s)
	}
	if err := e.initial(); err != nil {
		return nil, err
	}
	for i := 1; i <= k; i++ {
		if err := e.move(i); err != nil {
			return nil, err
		}
	}
	e.Query.Nonlinear = nonlinear(e.Query.Assertions)
	e.Query.IntegerDivision = integerDivision(e.Query.Assertions)
	return e, nil
}

// declare adds variables to the query.
func (e *Encoding) declare(vars ...*solve.Var) {
	e.Query.Vars = append(e.Query.Vars, vars...)
}

// stateVars lists every variable of the state in the named vector's order.
func (e *Encoding) stateVars(s *State) []*solve.Var {
	return s.vars(e.Features, e.flagged)
}

// assert adds an assertion about role of the relation.
func (e *Encoding) assert(term *solve.Term, role string) {
	if term.Op == solve.OpBool && term.Bool {
		return
	}
	e.Query.Assertions = append(e.Query.Assertions, solve.Assertion{
		Term: term,
		From: solve.Provenance{Kind: "action", Element: e.Query.Element, Condition: role, Role: solve.RoleTransition},
	})
}

// collectFeatures translates every expression the flow evaluates and gathers
// the features they read and the bodies write, refusing one the stage does not
// encode: a feature of the performing object, a free input of a type with no domain.
func (e *Encoding) collectFeatures() error {
	declared := make(map[string]bool)
	for _, attr := range e.held.Features() {
		if err := e.collectAttribute(attr, declared); err != nil {
			return err
		}
	}
	for _, node := range e.Flow.Nodes {
		if err := e.collectPins(node, declared); err != nil {
			return err
		}
	}
	for _, node := range e.Flow.Nodes {
		if err := e.collectNode(node, declared); err != nil {
			return err
		}
	}
	if err := e.checkReadsDeclared(); err != nil {
		return err
	}
	for _, d := range e.translator.Domains() {
		var read *solve.Var
		term := solve.Substitute(d.Term, func(v *solve.Var) *solve.Term {
			read = e.resolve(v)
			return solve.VarTerm(read)
		})
		if read != nil {
			e.domains[read.Name] = term
		}
	}
	for _, a := range e.asserted {
		e.carryAsserted(a)
	}
	if err := e.collectPerformerDerived(); err != nil {
		return err
	}
	if err := e.checkDerived(); err != nil {
		return err
	}
	for i := range e.Inputs {
		e.Inputs[i].Domain = e.domainText(e.Inputs[i].Var)
	}
	e.Features = make([]*solve.Var, 0, len(e.features))
	for _, v := range e.features {
		e.Features = append(e.Features, v)
	}
	sort.Slice(e.Features, func(i, j int) bool { return e.Features[i].Name < e.Features[j].Name })
	return nil
}

// attributeConstruct names an attribute in the construct an UnsupportedError reports.
const attributeConstruct = "attribute "

// featureConstruct opens the construct of a refusal naming a feature.
const featureConstruct = "feature "

// collectAttribute declares the variable of an attribute the performance holds,
// free or valued, and records it as an input; declared gains the variable.
func (e *Encoding) collectAttribute(attr lower.Attribute, declared map[string]bool) error {
	graph := e.Flow.Graph
	scope := attr.Scope
	if scope == nil {
		scope = graph.Scope
	}
	// A hidden inherited feature is keyed by its ShadowedKey; the declaring
	// scope spells it by name.
	written := attr.Name
	if attr.Shadowed && attr.Symbol != nil {
		written = attr.Symbol.Name
	}
	if fp, derived := derivation(e.ctx, graph, attr); derived {
		return e.collectDerived(attr, fp, written, scope, declared)
	}
	free, released := e.frees(attr)
	if free {
		if _, err := e.translator.Variable(written, scope, attributeConstruct+attr.Name); err != nil {
			return noDomain(attr, err)
		}
	}
	v, err := e.variable(written, scope, attributeConstruct+attr.Name, nodeLabel(initialOf(graph)))
	if err != nil {
		return err
	}
	declared[v.Name] = true
	in := Input{Name: attr.Name, Type: attr.Type, Var: v, Free: free, Released: released, def: e.ctx.ExprEntry(attr.ValueID)}
	switch {
	case free && v.Sort.Kind == solve.SortString:
		return noDomain(attr, errors.New("a string ranges over no domain the solver decides"))
	case free && attr.Optional:
		e.flagged[v.Name] = true
		in.Optional = true
	case free:
	case attr.ValueID == 0:
		e.flagged[v.Name] = true
		in.Value, _ = e.held.Value(attr.Name)
	default:
		in.Value, _ = e.held.Value(attr.Name)
		if _, err := e.expression(e.ctx.ExprEntry(attr.ValueID), scope, "default of "+attr.Name, nodeLabel(initialOf(graph))); err != nil {
			return err
		}
	}
	e.Inputs = append(e.Inputs, in)
	return nil
}

// collectDerived declares the variable of a feature valued by an expression over other
// features and keeps the expression every state defines it by; it is no input.
func (e *Encoding) collectDerived(attr lower.Attribute, fp lower.Footprint, written string, scope *symbols.Scope, declared map[string]bool) error {
	label, construct := nodeLabel(initialOf(e.Flow.Graph)), attributeConstruct+attr.Name
	if fp.Dynamic {
		return &UnsupportedError{Node: label, Construct: construct,
			Reason: "a feature valued by an expression whose reads the lowering cannot resolve is not encoded"}
	}
	v, err := e.variable(written, scope, construct, label)
	if err != nil {
		return err
	}
	declared[v.Name] = true
	expr, err := e.expression(e.ctx.ExprEntry(attr.ValueID), scope, "value of "+attr.Name, label)
	if err != nil {
		return err
	}
	e.derived[v.Name] = derivedFeature{name: attr.Name, expr: expr}
	return nil
}

// derivedFeature is a feature valued by an expression over other features, as
// the performance names it, with the expression translated.
type derivedFeature struct {
	name string
	expr *solve.Expression
}

// collectPerformerDerived keeps, for each attribute of the performing object the flow
// reads that a binding values over other features, the expression every state defines it by.
// One the flow writes holds the value it started with until written, so it stays a feature
// of its own unless the flow also writes what its binding reads.
func (e *Encoding) collectPerformerDerived() error {
	label := nodeLabel(initialOf(e.Flow.Graph))
	written := make(map[string]*solve.Expression)
	for settled := false; !settled; {
		settled = true
		for _, name := range slices.Sorted(maps.Keys(e.features)) {
			v := e.features[name]
			if _, derived := e.derived[name]; derived || v.Symbol == nil || written[name] != nil {
				continue
			}
			if e.assigned[name] != nil && e.held.PerformerReadOnly(v.Symbol) {
				return &UnsupportedError{Node: e.assigned[name].Node, Construct: e.assigned[name].Construct,
					Reason: "the performing object holds the feature constant or derived, so the run refuses the write; the encoding does not carry the refusal"}
			}
			binding, scope := e.held.PerformerBinding(v.Symbol)
			if binding == nil {
				continue
			}
			expr, err := e.expression(binding, scope, "value of "+v.Symbol.Name, label)
			if err != nil {
				return err
			}
			if len(expressionReads(expr)) == 0 {
				continue
			}
			settled = false
			if e.assigned[name] != nil {
				written[name] = expr
				continue
			}
			e.derived[name] = derivedFeature{name: v.Symbol.Name, expr: expr}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(written)) {
		if e.readsAssigned(written[name], make(map[string]bool)) {
			return e.assigned[name]
		}
	}
	return nil
}

// readsAssigned reports an expression reading a feature a body assigns, directly or
// through the features an expression values.
func (e *Encoding) readsAssigned(expr *solve.Expression, seen map[string]bool) bool {
	for _, read := range expressionReads(expr) {
		if seen[read.Name] {
			continue
		}
		seen[read.Name] = true
		if e.assigned[read.Name] != nil {
			return true
		}
		if d, derived := e.derived[read.Name]; derived && e.readsAssigned(d.expr, seen) {
			return true
		}
	}
	return false
}

// checkDerived refuses a derived feature whose declared type narrows its sort, and one that
// may have no value: the interpreter settles it at completion and fails then even unread.
func (e *Encoding) checkDerived() error {
	undefined := make(map[string]bool)
	var visit func(name string) bool
	visit = func(name string) bool {
		if may, visited := undefined[name]; visited {
			return may
		}
		expr := e.derived[name].expr
		may := len(expr.Defined) > 0
		for _, read := range expressionReads(expr) {
			if _, derived := e.derived[read.Name]; derived {
				may = visit(read.Name) || may
			}
			may = may || e.flagged[read.Name]
		}
		undefined[name] = may
		return may
	}
	label := nodeLabel(initialOf(e.Flow.Graph))
	for _, name := range slices.Sorted(maps.Keys(e.derived)) {
		construct := attributeConstruct + e.derived[name].name
		if _, narrowed := e.domains[name]; narrowed {
			return &UnsupportedError{Node: label, Construct: construct,
				Reason: "a feature valued by an expression over other features, with a declared type narrowing its sort, is not encoded: the value is checked against the type at each read"}
		}
		if visit(name) {
			return &UnsupportedError{Node: label, Construct: construct,
				Reason: "a feature valued by an expression that may have no value (a side condition, or a feature it reads holding none) is not encoded: the interpreter settles it when the performance completes, failing then even unread"}
		}
	}
	return nil
}

// expressionReads are the variables an expression reads, each once, in first-read order.
func expressionReads(expr *solve.Expression) []*solve.Var {
	seen := make(map[string]bool)
	var vars []*solve.Var
	visit := func(t *solve.Term) {
		if t.Op == solve.OpVar && !seen[t.Var.Name] {
			seen[t.Var.Name] = true
			vars = append(vars, t.Var)
		}
	}
	walk(expr.Term, visit)
	for _, d := range expr.Defined {
		walk(d, visit)
	}
	return vars
}

// deriveValues defines each feature valued by an expression in state s by the
// expression over the state's values; checkDerived left only those always defined.
func (e *Encoding) deriveValues(s *State, where string) {
	env := e.environment(s)
	for _, base := range e.Features {
		d, derived := e.derived[base.Name]
		if !derived {
			continue
		}
		value, _ := env.evaluate(d.expr)
		e.assert(eq(solve.VarTerm(s.value(base)), value), where+": "+base.Name)
	}
}

// derivation reports whether attr is valued by an expression over other
// features (`y = x + 1`, a binding the interpreter computes at every read rather
// than a `:=` initial value), with what the expression reads.
func derivation(ctx *runtime.Context, graph *lower.ActionGraph, attr lower.Attribute) (lower.Footprint, bool) {
	if !attr.Binding || attr.ValueID == 0 {
		return lower.Footprint{}, false
	}
	scope := attr.Scope
	if scope == nil {
		scope = graph.Scope
	}
	fp := ctx.ExprEntry(attr.ValueID).Footprint(graph.Resolver(), graph.Semantics(), scope)
	return fp, len(fp.Reads) > 0 || fp.Dynamic
}

// collectNode translates what one node evaluates: its flows, its body, an
// inline expression and its result pin, and the guards of its outgoing edges.
func (e *Encoding) collectNode(node Node, declared map[string]bool) error {
	label := e.Flow.label(node)
	frame := e.Flow.graphOf(node)
	if err := e.collectFlows(node); err != nil {
		return err
	}
	if err := e.collectBody(node, frame.BodyOf(node.ID), label, declared); err != nil {
		return err
	}
	if inline := node.entry(frame.ExpressionOf(node.ID)); inline != nil {
		if _, err := e.expression(inline, frame.Scope, "expression of "+label, label); err != nil {
			return err
		}
		result := resultPin(frame, node)
		v, err := e.variable(result, frame.Scope, "result "+result+" of "+label, label)
		if err != nil {
			return err
		}
		e.results[node] = v
	}
	for _, i := range e.Flow.Outgoing[node] {
		edge := e.Flow.Edges[i]
		guard := node.entry(edge.GuardID)
		if guard == nil {
			continue
		}
		if _, err := e.boolean(guard, guard.Scope, "guard of "+edgeLabel(e.Flow, i), label); err != nil {
			return err
		}
	}
	return nil
}

// checkReadsDeclared refuses a variable the expressions read that is neither a
// declared feature nor an alias of one.
func (e *Encoding) checkReadsDeclared() error {
	for _, v := range e.translator.Vars() {
		if _, ok := e.features[v.Name]; ok {
			continue
		}
		if _, ok := e.aliases[v.Name]; ok {
			continue
		}
		return &UnsupportedError{Node: nodeLabel(initialOf(e.Flow.Graph)), Construct: featureConstruct + v.Name,
			Reason: "a feature the action does not declare is read; objects and their features are encoded by a later stage"}
	}
	return nil
}

// resultPin names the feature an inline expression node writes its value to: the
// source pin of its first object flow, else `result`, as the interpreter picks it.
func resultPin(graph *lower.ActionGraph, node Node) string {
	if flows := graph.FlowsOf(node.ID); len(flows) > 0 && flows[0].SourcePin != "" {
		return flows[0].SourcePin
	}
	return "result"
}

// collectPins registers the features a node's performance holds, each starting
// without a value unless a delivery or its own default gives it one.
func (e *Encoding) collectPins(node Node, declared map[string]bool) error {
	label := e.Flow.label(node)
	graph := e.Flow.graphOf(node)
	for _, feature := range graph.FeaturesOf(node.ID) {
		scope := feature.Scope
		if scope == nil {
			scope = graph.ScopeOf(node.ID)
		}
		v, err := e.variable(feature.Name, scope, "pin "+feature.Name, label)
		if err != nil {
			return err
		}
		if declared[v.Name] {
			return &UnsupportedError{Node: label, Construct: "pin " + feature.Name,
				Reason: "a pin sharing its variable with a feature the action declares is not encoded"}
		}
		declared[v.Name] = true
		e.flagged[v.Name] = true
		e.pins[node] = append(e.pins[node], pin{feature: feature, v: v})
		if feature.ValueID != 0 {
			if _, err := e.expression(node.entry(feature.ValueID), scope, "default of pin "+feature.Name, label); err != nil {
				return err
			}
		}
	}
	return nil
}

// collectFlows registers the pins the object flows out of node read and write,
// and a pending slot per pin a flow delivers to a node performing in a frame of its own.
func (e *Encoding) collectFlows(node Node) error {
	graph := e.Flow.graphOf(node)
	label := e.Flow.label(node)
	for _, flow := range graph.FlowsOf(node.ID) {
		within := flowLabel(flow)
		if _, err := e.flowEnd(node, flow.SourcePin, within, label); err != nil {
			return err
		}
		target, err := e.flowEnd(node.at(flow.TargetID), flow.TargetPin, within, label)
		if err != nil {
			return err
		}
		if !node.at(flow.TargetID).performs() {
			continue
		}
		if _, ok := e.pending[target.Name]; ok {
			continue
		}
		p := &solve.Var{Name: "pending(" + target.Name + ")", Sort: target.Sort, Symbol: target.Symbol,
			Dimension: target.Dimension, Unit: target.Unit, Binary64: target.Binary64}
		e.pending[target.Name] = p
		e.features[p.Name] = p
		e.flagged[p.Name] = true
	}
	for _, flow := range graph.FlowsOf(node.ID) {
		if !node.at(flow.TargetID).performs() || flow.Kind != lower.FlowStreaming {
			continue
		}
		target, err := e.flowEnd(node.at(flow.TargetID), flow.TargetPin, flowLabel(flow), label)
		if err != nil {
			return err
		}
		e.mark(performedName(e.Flow.label(node.at(flow.TargetID))))
		if v := e.mark(unreceivedName(target.Name)); v != nil {
			e.waiting = append(e.waiting, v)
		}
	}
	return nil
}

// mark declares a Boolean feature of the encoding's own bookkeeping, false at the
// start, reporting it when new.
func (e *Encoding) mark(name string) *solve.Var {
	if _, ok := e.features[name]; ok {
		return nil
	}
	v := boolVar(name)
	e.features[name] = v
	e.marks[name] = v
	return v
}

// flowEnd is the variable an object flow reads or writes at node: the pin a
// node performing in a frame of its own declares, else the action's feature.
func (e *Encoding) flowEnd(node Node, name, within, label string) (*solve.Var, error) {
	if !node.performs() {
		return e.variable(name, e.Flow.graphOf(node).Scope, within, label)
	}
	for _, p := range e.pins[node] {
		if p.feature.Name == name {
			return p.v, nil
		}
	}
	return nil, &UnsupportedError{Node: label, Construct: within,
		Reason: fmt.Sprintf("%s declares no pin %s", e.Flow.label(node), name)}
}

// flowLabel names an object flow as a diagnostic does.
func flowLabel(flow lower.ObjectFlow) string {
	if flow.Name != "" {
		return "flow " + flow.Name
	}
	return fmt.Sprintf("flow from %s to %s", flow.SourcePin, flow.TargetPin)
}

// stagedSlot keys the queue place a streaming flow's values hold at target: two flows
// out of one pin are two transfers, so each declaration keeps a place of its own.
func stagedSlot(flow lower.ObjectFlow, source, target *solve.Var) string {
	slot := target.Name + " from " + source.Name
	if written, ok := flow.Written(); ok {
		slot += fmt.Sprintf(" by %d", written.Offset)
	}
	return slot
}

// assignmentConstruct prefixes the target of an assignment in diagnostics.
const assignmentConstruct = "assignment to "

// collectBody translates a body's expressions and registers what it declares.
func (e *Encoding) collectBody(node Node, body []lower.Statement, label string, declared map[string]bool) error {
	for _, stmt := range body {
		switch s := stmt.(type) {
		case lower.Assign:
			if _, err := e.expression(node.entry(s.ValueID), s.Scope, assignmentConstruct+s.Target, label); err != nil {
				return err
			}
			v, err := e.variable(s.Target, s.Scope, assignmentConstruct+s.Target, label)
			if err != nil {
				return err
			}
			refusal := &UnsupportedError{Node: label, Construct: assignmentConstruct + s.Target,
				Reason: "a feature valued by an expression over other features holds the value written until written again; the encoding computes it from the expression at every read"}
			if _, derived := e.derived[v.Name]; derived {
				return refusal
			}
			if e.assigned == nil {
				e.assigned = make(map[string]*UnsupportedError)
			}
			if e.assigned[v.Name] == nil {
				e.assigned[v.Name] = refusal
			}
		case lower.Declare:
			construct := "declaration of " + s.Name
			v, err := e.variable(s.Name, s.Scope, construct, label)
			if err != nil {
				return err
			}
			if declared[v.Name] {
				return &UnsupportedError{Node: label, Construct: construct,
					Reason: "a body declaring a name the action declares is not encoded"}
			}
			if s.ValueID == 0 {
				e.flagged[v.Name] = true
			} else if _, err := e.expression(node.entry(s.ValueID), s.Scope, construct, label); err != nil {
				return err
			}
		case lower.Block:
			if err := e.collectBody(node, s.Statements, label, declared); err != nil {
				return err
			}
		case lower.If:
			if _, err := e.boolean(node.entry(s.ConditionID), s.Scope, "condition of 'if'", label); err != nil {
				return err
			}
			if err := e.collectBody(node, s.Then.Statements, label, declared); err != nil {
				return err
			}
			if s.Else != nil {
				if err := e.collectBody(node, s.Else.Statements, label, declared); err != nil {
					return err
				}
			}
		case lower.Loop:
			if s.ConditionID != 0 {
				if _, err := e.boolean(node.entry(s.ConditionID), s.Body.Scope.LoopGuard(), "condition of '"+s.Word()+"'", label); err != nil {
					return err
				}
			}
			if s.UntilID != 0 {
				if _, err := e.boolean(node.entry(s.UntilID), s.Body.Scope.LoopGuard(), "condition of 'until'", label); err != nil {
					return err
				}
			}
			if err := e.collectBody(node, s.Body.Statements, label, declared); err != nil {
				return err
			}
		}
	}
	return nil
}

// variable is the feature name resolves to in scope, registered as one the
// states carry.
func (e *Encoding) variable(name string, scope *symbols.Scope, within, label string) (*solve.Var, error) {
	v, err := e.translator.Variable(name, scope, within)
	if err != nil {
		return nil, refusal(label, within, err)
	}
	if held, ok := e.features[v.Name]; ok {
		return held, nil
	}
	if key := e.canonicalKey(v); key != nil {
		if held, ok := e.canonical[key]; ok {
			e.aliases[v.Name] = held
			return held, nil
		}
		e.canonical[key] = v
	}
	e.features[v.Name] = v
	return v, nil
}

// canonicalKey is the feature v shares a variable by; nil for a feature of an
// object other than the performing one, which is that object's own value.
func (e *Encoding) canonicalKey(v *solve.Var) *symbols.Symbol {
	if v.Symbol == nil || e.otherObject(v) {
		return nil
	}
	return e.held.PerformerFeature(v.Symbol)
}

// heldObjects reports whether v reads through a feature of the performing object that holds
// an object other than the run encoded.
func (e *Encoding) heldObjects(v *solve.Var) bool {
	steps := e.ownSteps(v)
	return len(steps) > 1 && e.held.PerformerMember(steps[0].Name) == steps[0]
}

// otherObject reports whether v reads a feature of an object other than the performing one:
// one it holds, or one a usage names.
func (e *Encoding) otherObject(v *solve.Var) bool {
	steps := e.ownSteps(v)
	return len(steps) > 1 && (e.held.PerformerMember(steps[0].Name) == steps[0] || !performed(steps[0]))
}

// ownRun reports whether v reads a feature of the run encoded through the feature of the
// performing object that run is a value of (`run.x`).
func (e *Encoding) ownRun(v *solve.Var) bool {
	return len(v.Steps) == 2 && len(e.ownSteps(v)) == 1 && e.held.PerformerRuns(v.Steps[0])
}

// ownSteps is the chain v reads through without the leading steps that name the performing
// object and the run encoded, whose features are the encoding's own.
func (e *Encoding) ownSteps(v *solve.Var) []*symbols.Symbol {
	steps := v.Steps
	if len(steps) > 1 && e.held.PerformerDenotes(steps[0]) {
		steps = steps[1:]
	}
	if len(steps) == 2 && e.held.PerformerRuns(steps[0]) {
		steps = steps[1:]
	}
	return steps
}

// performed reports whether sym declares an action or state, whose features its performance holds.
func performed(sym *symbols.Symbol) bool {
	return sym.Kind == symbols.SymbolActionUsage || sym.Kind == symbols.SymbolStateUsage
}

// written is the variable the states carry for the feature name resolves to in scope.
func (e *Encoding) written(name string, scope *symbols.Scope) *solve.Var {
	translated := e.translatedName(name, scope)
	if v, ok := e.features[translated]; ok {
		return v
	}
	return e.aliases[translated]
}

// resolve is the variable standing for the feature v reads: the one its symbol
// declares when a chain named it otherwise, else v itself.
func (e *Encoding) resolve(v *solve.Var) *solve.Var {
	if held, ok := e.features[v.Name]; ok {
		return held
	}
	if key := e.canonicalKey(v); key != nil {
		if held, ok := e.canonical[key]; ok {
			e.aliases[v.Name] = held
			return held
		}
	}
	return v
}

// expression translates node once, in scope, registering the features it reads.
func (e *Encoding) expression(node *lower.ExprEntry, scope *symbols.Scope, within, label string) (*solve.Expression, error) {
	if expr, ok := e.exprs[node]; ok {
		return expr, nil
	}
	expr, err := e.translator.Expression(node, scope, within)
	if err != nil {
		return nil, refusal(label, within, err)
	}
	e.register(expr)
	e.exprs[node] = expr
	return expr, nil
}

// boolean translates a condition once, in scope, refusing one that is not Boolean.
func (e *Encoding) boolean(node *lower.ExprEntry, scope *symbols.Scope, within, label string) (*solve.Expression, error) {
	if expr, ok := e.exprs[node]; ok {
		return expr, nil
	}
	expr, err := e.translator.Boolean(node, scope, within)
	if err != nil {
		return nil, refusal(label, within, err)
	}
	e.register(expr)
	e.exprs[node] = expr
	return expr, nil
}

// register records the features an expression reads, rewriting each read
// to the variable the feature's own name declares.
func (e *Encoding) register(expr *solve.Expression) {
	visit := func(v *solve.Var) *solve.Term {
		if _, seen := e.chained[expr]; len(v.Steps) > 1 && !seen && !e.ownRun(v) {
			e.chained[expr] = v
		}
		held := e.resolve(v)
		if _, ok := e.features[held.Name]; !ok {
			e.features[held.Name] = held
		}
		if held == v {
			return nil
		}
		return solve.VarTerm(held)
	}
	expr.Term = solve.Substitute(expr.Term, visit)
	for i, d := range expr.Defined {
		expr.Defined[i] = solve.Substitute(d, visit)
	}
}

// refusal wraps a translation refusal as the stage's typed refusal naming the node.
func refusal(label, within string, err error) error {
	return &UnsupportedError{Node: label, Construct: within, Reason: err.Error()}
}

// choosable is, per slot, whether its token may act from state s: a token at
// a node, unless a join it arrived at waits for an arrival or would let an
// earlier arrival act for it.
func (e *Encoding) choosable(s *State) []*solve.Term {
	f := e.Flow
	terms := make([]*solve.Term, len(s.Slots))
	for t, slot := range s.Slots {
		at := solve.VarTerm(slot.At)
		var cases []*solve.Term
		for n, node := range f.Nodes {
			here := eq(at, nodeValue(e.Sorts, f, n))
			if !e.synchronizes(node) {
				cases = append(cases, here)
				continue
			}
			var complete []*solve.Term
			for _, i := range f.Incoming[node] {
				var arrived []*solve.Term
				for _, other := range s.Slots {
					arrived = append(arrived, and(
						eq(solve.VarTerm(other.At), nodeValue(e.Sorts, f, n)),
						eq(solve.VarTerm(other.Via), edgeValue(e.Sorts, f, i))))
				}
				complete = append(complete, or(arrived...))
			}
			var earliest []*solve.Term
			for u, other := range s.Slots {
				if u == t {
					continue
				}
				earliest = append(earliest, implies(
					and(eq(solve.VarTerm(other.At), nodeValue(e.Sorts, f, n)), not(e.noEdge(other.Via))),
					gt(solve.VarTerm(other.ID), solve.VarTerm(slot.ID))))
			}
			cases = append(cases, and(here, or(
				e.noEdge(slot.Via),
				and(and(complete...), and(earliest...)))))
		}
		terms[t] = or(cases...)
	}
	return terms
}

// synchronizes reports whether node waits for an arrival over each of its
// successions before a token acts: a join does; a merge never does.
func (e *Encoding) synchronizes(node Node) bool {
	return node.form() == lower.FormJoin
}

// completed holds when no slot of s holds a token.
func (e *Encoding) completed(s *State) *solve.Term {
	terms := make([]*solve.Term, len(s.Slots))
	for t, slot := range s.Slots {
		terms[t] = e.absent(slot.At)
	}
	return and(terms...)
}

func (e *Encoding) absent(at *solve.Var) *solve.Term {
	return eq(solve.VarTerm(at), solve.ValueTerm(e.Sorts.Node, Absent))
}

func (e *Encoding) noEdge(via *solve.Var) *solve.Term {
	return eq(solve.VarTerm(via), solve.ValueTerm(e.Sorts.Edge, NoEdge))
}

// initial constrains state 0: one token at the initial node, the attributes at the
// values held for them, else their defaults, in declaration order as the interpreter
// initializes them.
func (e *Encoding) initial() error {
	const initialToken, initialState = "initial token", "initial state"
	s := e.States[0]
	f := e.Flow
	for t, slot := range s.Slots {
		if t == 0 {
			e.assert(eq(solve.VarTerm(slot.At), nodeValue(e.Sorts, f, f.Index[initialOf(f.Graph)])), initialToken)
			e.assert(eq(solve.VarTerm(slot.ID), solve.IntTerm(1)), initialToken)
		} else {
			e.assert(e.absent(slot.At), initialToken)
			e.assert(eq(solve.VarTerm(slot.ID), solve.IntTerm(0)), initialToken)
		}
		e.assert(e.noEdge(slot.Via), initialToken)
	}
	e.assert(eq(solve.VarTerm(s.NextID), solve.IntTerm(2)), initialToken)
	for _, flag := range s.Loop {
		e.assert(not(solve.VarTerm(flag)), initialState)
	}
	if s.Overflow != nil {
		e.assert(not(solve.VarTerm(s.Overflow)), initialState)
	}
	env := e.environment(s)
	open := make(map[string]bool, len(e.Inputs))
	for _, in := range e.Inputs {
		if in.Optional {
			open[in.Var.Name] = true
		}
	}
	for _, base := range e.Features {
		if _, derived := e.derived[base.Name]; derived {
			continue
		}
		// A flagged feature starts absent, but an optional free input's presence is
		// the solver's to choose: its state-0 flag stays open.
		if e.flagged[base.Name] && !open[base.Name] {
			env.has[base.Name] = solve.BoolTerm(false)
		}
		if _, marked := e.marks[base.Name]; marked {
			env.values[base.Name] = solve.BoolTerm(false)
		}
	}
	if err := e.initialPerformer(env); err != nil {
		return err
	}
	failed, err := e.initialInputs(env)
	if err != nil {
		return err
	}
	e.deriveValues(s, initialState)
	for _, base := range e.Features {
		if _, derived := e.derived[base.Name]; derived {
			continue
		}
		if value := env.values[base.Name]; value.Op != solve.OpVar || value.Var != s.value(base) {
			e.assert(eq(solve.VarTerm(s.value(base)), value), "initial value of "+base.Name)
		}
		if !e.flagged[base.Name] {
			continue
		}
		if has := env.has[base.Name]; has.Op != solve.OpVar || has.Var != s.has(base) {
			e.assert(eq(solve.VarTerm(s.has(base)), has), "initial value of "+base.Name)
		}
	}
	e.assert(eq(solve.VarTerm(s.Failed), or(failed...)), initialState)
	return nil
}

// initialPerformer starts each attribute of the performing object the flow reads or
// writes at the value the object holds, refusing one it holds no value for.
func (e *Encoding) initialPerformer(env *env) error {
	label := e.Flow.label(initialOf(e.Flow.Graph))
	for _, base := range e.Features {
		if base.Symbol == nil {
			continue
		}
		value, held, owned := e.held.PerformerValue(base.Symbol)
		if _, derived := e.derived[base.Name]; !owned || derived {
			continue
		}
		if e.held.PerformerConnected(base.Symbol) {
			return &UnsupportedError{Node: label, Construct: featureConstruct + base.Name,
				Reason: "a binding connector of the performing object ends at it; the encoding does not carry the equality the connector holds"}
		}
		if !held {
			return &UnsupportedError{Node: label, Construct: featureConstruct + base.Name,
				Reason: "the performing object holds no value for it; a performing object's feature is encoded from the value it holds"}
		}
		term, err := e.translator.Literal(base, value)
		if err != nil {
			return refusal(label, "value the performing object holds for "+base.Name, err)
		}
		env.write(base.Name, term)
	}
	return nil
}

// initialInputs writes each held or defaulted input into env and bounds the free
// ones; the terms returned are the ways a default or domain fails in state 0.
func (e *Encoding) initialInputs(env *env) ([]*solve.Term, error) {
	f := e.Flow
	var failed []*solve.Term
	for _, in := range e.Inputs {
		v := in.Var
		if in.Free {
			if domain := e.domain(v.Name, env.values[v.Name]); domain != nil {
				e.assert(domain, "domain of "+in.Name)
			}
			continue
		}
		var value *solve.Term
		if in.Value.Kind != runtime.ValInvalid {
			term, err := e.translator.Literal(v, in.Value)
			if err != nil {
				return nil, refusal(f.label(initialOf(f.Graph)), "value held by "+in.Name, err)
			}
			value = term
		} else if expr, ok := e.exprs[in.def]; ok {
			var defined *solve.Term
			value, defined = env.evaluate(expr)
			failed = append(failed, not(defined))
		} else {
			continue
		}
		env.write(v.Name, value)
		if domain := e.domain(v.Name, value); domain != nil {
			failed = append(failed, not(domain))
		}
	}
	return failed, nil
}

// translatedName is the name the translator gives the feature name resolves to in scope.
func (e *Encoding) translatedName(name string, scope *symbols.Scope) string {
	v, err := e.translator.Variable(name, scope, name)
	if err != nil {
		return ""
	}
	return v.Name
}

// domain is the declared domain of feature name over value, nil when none.
func (e *Encoding) domain(name string, value *solve.Term) *solve.Term {
	d, ok := e.domains[name]
	if !ok {
		return nil
	}
	return solve.Substitute(d, func(*solve.Var) *solve.Term { return value })
}

// environment is the symbolic values of the features as state s holds them.
func (e *Encoding) environment(s *State) *env {
	env := &env{enc: e, values: make(map[string]*solve.Term), has: make(map[string]*solve.Term)}
	for _, base := range e.Features {
		env.values[base.Name] = solve.VarTerm(s.value(base))
		if e.flagged[base.Name] {
			env.has[base.Name] = solve.VarTerm(s.has(base))
		}
	}
	return env
}

// nodeEffect is one performance's effect on the features, when it errors and when a body loop
// passes the unroll bound; guards is the environment its guards read (after the body).
type nodeEffect struct {
	env      *env
	guards   *env
	failed   []*solve.Term
	overflow []*solve.Term
	loops    map[int]*solve.Term
	// staged holds, per pin queue, resolved source pin and flow this performance streamed along, when it did.
	staged map[string]*solve.Term
}

// move ties state i to state i-1 by the choice of move i.
func (e *Encoding) move(i int) error {
	prev, next := e.States[i-1], e.States[i]
	m := e.Choices[i-1]
	f := e.Flow
	choice := solve.VarTerm(m.Choice)
	stutter := eq(choice, solve.ValueTerm(e.Sorts.Choice, Stutter))

	// The choice is a choosable token, or a stutter when none is.
	anyChoosable := or(e.Choosable[i-1]...)
	e.assert(eq(stutter, not(anyChoosable)), fmt.Sprintf("move %d stutters only when no token may act", i))
	for t := range prev.Slots {
		e.assert(implies(eq(choice, solve.ValueTerm(e.Sorts.Choice, slotLabel(t))), e.Choosable[i-1][t]),
			fmt.Sprintf("move %d acts on a token that may act", i))
	}

	acts := e.actsAt(prev, choice)
	effects, guards, err := e.performances(i, prev, m, acts)
	if err != nil {
		return err
	}
	e.featureValues(i, prev, next, effects, acts)
	e.deriveValues(next, fmt.Sprintf("move %d", i))
	failed, overflow := e.carried(prev, effects, acts)
	e.loopsPastBound(i, prev, next, effects, acts)

	// The tokens after the move.
	travel := solve.VarTerm(m.Travel)
	var frame []*solve.Term
	for t := range prev.Slots {
		frame = append(frame, e.unchanged(prev.Slots[t], next.Slots[t]))
	}
	e.assert(implies(stutter, and(
		and(frame...),
		eq(solve.VarTerm(next.NextID), solve.VarTerm(prev.NextID)),
		eq(travel, solve.ValueTerm(e.Sorts.Edge, NoEdge)))), fmt.Sprintf("move %d stutters", i))

	for t := range prev.Slots {
		for n, node := range f.Nodes {
			pick := and(eq(choice, solve.ValueTerm(e.Sorts.Choice, slotLabel(t))),
				eq(solve.VarTerm(prev.Slots[t].At), nodeValue(e.Sorts, f, n)))
			step, fails, full := e.tokens(t, n, node, prev, next, m, guards[n])
			e.assert(implies(pick, step), fmt.Sprintf("move %d: slot %d acts at %s", i, t, f.Labels[n]))
			if fails != nil {
				failed = append(failed, and(pick, fails))
			}
			if full != nil {
				overflow = append(overflow, and(pick, full))
			}
		}
	}
	if len(e.waiting) > 0 {
		// A value streamed after its target's last performance fails the action as it completes.
		waiting := make([]*solve.Term, len(e.waiting))
		for w, v := range e.waiting {
			waiting[w] = solve.VarTerm(next.value(v))
		}
		failed = append(failed, and(e.Completed[i], or(waiting...)))
	}
	e.assert(eq(solve.VarTerm(next.Failed), or(failed...)), fmt.Sprintf("move %d fails", i))
	if next.Overflow != nil {
		e.assert(eq(solve.VarTerm(next.Overflow), or(overflow...)), fmt.Sprintf("move %d overflows", i))
	} else if len(overflow) > 0 {
		return &FlowError{Node: nodeLabel(initialOf(f.Graph)), Reason: "a move may overflow a state declaring no overflow"}
	}
	return nil
}

// actsAt is, per node, whether the token choice picks is at that node in state prev.
func (e *Encoding) actsAt(prev *State, choice *solve.Term) []*solve.Term {
	f := e.Flow
	acts := make([]*solve.Term, len(f.Nodes))
	for n := range f.Nodes {
		var cases []*solve.Term
		for t, slot := range prev.Slots {
			at := and(
				eq(choice, solve.ValueTerm(e.Sorts.Choice, slotLabel(t))),
				eq(solve.VarTerm(slot.At), nodeValue(e.Sorts, f, n)))
			if f.Repeats[f.Nodes[n]] > 1 {
				// A token pending its split makes the siblings; the body performs no move.
				at = and(at, not(eq(solve.VarTerm(slot.Via), solve.ValueTerm(e.Sorts.Edge, Pending))))
			}
			cases = append(cases, at)
		}
		acts[n] = or(cases...)
	}
	return acts
}

// outgoingGuards are what a node's successions' guards evaluate to after its
// performance, in succession order, and whether each evaluation is defined.
type outgoingGuards struct {
	holds, defined []*solve.Term
}

// performances are the effect of each node's performance in move i on the features,
// and the guards it then reads, over the values before the move.
func (e *Encoding) performances(i int, prev *State, m *Move, acts []*solve.Term) ([]*nodeEffect, []outgoingGuards, error) {
	f := e.Flow
	effects := make([]*nodeEffect, len(f.Nodes))
	guards := make([]outgoingGuards, len(f.Nodes))
	for n, node := range f.Nodes {
		effect, err := e.perform(i, n, node, prev)
		if err != nil {
			return nil, nil, err
		}
		effects[n] = effect
		g := outgoingGuards{
			holds:   make([]*solve.Term, len(f.Outgoing[node])),
			defined: make([]*solve.Term, len(f.Outgoing[node])),
		}
		for p, edge := range f.Outgoing[node] {
			guard := node.entry(f.Edges[edge].GuardID)
			if guard == nil {
				g.holds[p], g.defined[p] = solve.BoolTerm(true), solve.BoolTerm(true)
				continue
			}
			g.holds[p], g.defined[p] = effect.guards.evaluate(e.exprs[guard])
			if held := m.Held[edge]; held != nil {
				e.assert(eq(solve.VarTerm(held), and(acts[n], g.defined[p], g.holds[p])),
					fmt.Sprintf("move %d: the guard of %s is read and holds", i, edgeLabel(f, edge)))
			}
		}
		guards[n] = g
	}
	return effects, guards, nil
}

// featureValues ties the features after move i to what the acting node's body left,
// else to their values before it.
func (e *Encoding) featureValues(i int, prev, next *State, effects []*nodeEffect, acts []*solve.Term) {
	for _, base := range e.Features {
		if _, derived := e.derived[base.Name]; derived {
			continue
		}
		value := solve.VarTerm(prev.value(base))
		var has *solve.Term
		if e.flagged[base.Name] {
			has = solve.VarTerm(prev.has(base))
		}
		for n := len(e.Flow.Nodes) - 1; n >= 0; n-- {
			after := effects[n].env
			if after.values[base.Name] != solve.VarTerm(prev.value(base)) && !sameVar(after.values[base.Name], prev.value(base)) {
				value = ite(acts[n], after.values[base.Name], value)
			}
			if has != nil && !sameVar(after.has[base.Name], prev.has(base)) {
				has = ite(acts[n], after.has[base.Name], has)
			}
		}
		e.assert(eq(solve.VarTerm(next.value(base)), value), fmt.Sprintf("move %d: %s", i, base.Name))
		if has != nil {
			e.assert(eq(solve.VarTerm(next.has(base)), has), fmt.Sprintf("move %d: %s", i, base.Name))
		}
	}
}

// carried is the errors and overflows a move carries: those already met, which
// stay, and those the acting node's performance meets.
func (e *Encoding) carried(prev *State, effects []*nodeEffect, acts []*solve.Term) (failed, overflow []*solve.Term) {
	failed = []*solve.Term{solve.VarTerm(prev.Failed)}
	if prev.Overflow != nil {
		overflow = append(overflow, solve.VarTerm(prev.Overflow))
	}
	for n := range e.Flow.Nodes {
		if len(effects[n].failed) > 0 {
			failed = append(failed, and(acts[n], or(effects[n].failed...)))
		}
		if len(effects[n].overflow) > 0 {
			overflow = append(overflow, and(acts[n], or(effects[n].overflow...)))
		}
	}
	return failed, overflow
}

// loopsPastBound ties each body loop's past-the-bound flag after move i to the flag
// before it or the acting node's body passing the bound.
func (e *Encoding) loopsPastBound(i int, prev, next *State, effects []*nodeEffect, acts []*solve.Term) {
	for l := range e.Flow.Loops {
		loop := []*solve.Term{solve.VarTerm(prev.Loop[l])}
		for n := range e.Flow.Nodes {
			if term, ok := effects[n].loops[l]; ok {
				loop = append(loop, and(acts[n], term))
			}
		}
		e.assert(eq(solve.VarTerm(next.Loop[l]), or(loop...)), fmt.Sprintf("move %d: loop %d past the bound", i, l))
	}
}

// sameVar reports whether term reads exactly the variable v.
func sameVar(term *solve.Term, v *solve.Var) bool {
	return term != nil && term.Op == solve.OpVar && term.Var == v
}

// unchanged says slot after holds what slot before did.
func (e *Encoding) unchanged(before, after Slot) *solve.Term {
	return and(
		eq(solve.VarTerm(after.At), solve.VarTerm(before.At)),
		eq(solve.VarTerm(after.Via), solve.VarTerm(before.Via)),
		eq(solve.VarTerm(after.ID), solve.VarTerm(before.ID)))
}

// tokenStep is the token in slot t at node n acting in a move: the slots it consumes
// and frees, the ones a fork places tokens in, and the terms the step asserts.
type tokenStep struct {
	e          *Encoding
	t, n       int
	node       Node
	out        []int
	prev, next *State
	guards     outgoingGuards
	travel     *solve.Term
	noEdge     *solve.Term
	absent     *solve.Term
	// actorID is the acting token's identifier, fresh after a synchronization;
	// base is the next identifier to give out after it.
	actorID, base *solve.Term
	// gate is the condition under which the acting token may take a succession:
	// false while sibling performances of a repeated step are still at it, so
	// every token but the last retires behind the barrier.
	gate *solve.Term
	// pending holds when the acting token sits at a repeated step whose split
	// it must still take, so the move makes the siblings rather than performs.
	pending     *solve.Term
	consumed    []*solve.Term
	free        []*solve.Term
	placed      []*solve.Term
	terms       []*solve.Term
	nextID      *solve.Term
	fails, full *solve.Term
}

// tokens moves the token in slot t at node n (synchronization, then succession); the
// other results are when the succession errors and when a fork finds no free slot, nil if never.
func (e *Encoding) tokens(t, n int, node Node, prev, next *State, m *Move, guards outgoingGuards) (step, fails, full *solve.Term) {
	s := &tokenStep{
		e: e, t: t, n: n, node: node, out: e.Flow.Outgoing[node], prev: prev, next: next, guards: guards,
		travel:  solve.VarTerm(m.Travel),
		noEdge:  solve.ValueTerm(e.Sorts.Edge, NoEdge),
		absent:  solve.ValueTerm(e.Sorts.Node, Absent),
		gate:    solve.BoolTerm(true),
		pending: solve.BoolTerm(false),
	}
	s.synchronize()
	s.nextID = s.base
	switch node.form() {
	case lower.FormFinal:
		s.terms = append(s.terms, s.retire())
	case lower.FormFork:
		s.fork(false)
	case lower.FormDecision:
		s.decide()
	default:
		if count := e.Flow.Repeats[node]; count > 1 {
			s.pending = eq(solve.VarTerm(prev.Slots[s.t].Via), solve.ValueTerm(e.Sorts.Edge, Pending))
			s.split(count)
			if e.Flow.Crosses[node] {
				s.gate = not(s.pending)
			} else {
				// A barrier: the token performs, then retires while sibling
				// performances are still at the step; the last succeeds.
				var siblings []*solve.Term
				for u, other := range prev.Slots {
					if u == t {
						continue
					}
					siblings = append(siblings, eq(solve.VarTerm(other.At), nodeValue(e.Sorts, e.Flow, n)))
				}
				s.gate = and(not(s.pending), not(or(siblings...)))
			}
		}
		if e.Flow.fansOut(node) {
			s.fork(true)
		} else {
			s.succeed()
		}
	}
	s.others()
	s.terms = append(s.terms, eq(solve.VarTerm(next.NextID), s.nextID))
	return and(s.terms...), s.fails, s.full
}

// synchronize is the synchronization at a join: the earliest arrival over each
// succession collapses into a fresh token and the slots consumed are freed.
func (s *tokenStep) synchronize() {
	e, f, prev := s.e, s.e.Flow, s.prev
	slot := prev.Slots[s.t]
	synced := solve.BoolTerm(false)
	if e.synchronizes(s.node) {
		synced = not(e.noEdge(slot.Via))
	}
	s.consumed = make([]*solve.Term, len(prev.Slots))
	for u, other := range prev.Slots {
		if u == s.t {
			s.consumed[u] = solve.BoolTerm(false)
			continue
		}
		var earliest []*solve.Term
		for w, third := range prev.Slots {
			if w == u {
				continue
			}
			earliest = append(earliest, implies(
				and(eq(solve.VarTerm(third.At), nodeValue(e.Sorts, f, s.n)), eq(solve.VarTerm(third.Via), solve.VarTerm(other.Via))),
				gt(solve.VarTerm(third.ID), solve.VarTerm(other.ID))))
		}
		s.consumed[u] = and(synced,
			eq(solve.VarTerm(other.At), nodeValue(e.Sorts, f, s.n)),
			not(e.noEdge(other.Via)),
			and(earliest...))
	}
	s.actorID = ite(synced, solve.VarTerm(prev.NextID), solve.VarTerm(slot.ID))
	s.base = ite(synced, add(solve.VarTerm(prev.NextID), solve.IntTerm(1)), solve.VarTerm(prev.NextID))

	// free[u] says slot u (other than t) is free once consumption is done.
	s.free = make([]*solve.Term, len(prev.Slots))
	s.placed = make([]*solve.Term, len(prev.Slots))
	for u, other := range prev.Slots {
		s.placed[u] = solve.BoolTerm(false)
		if u == s.t {
			s.free[u] = solve.BoolTerm(false)
			continue
		}
		s.free[u] = or(e.absent(other.At), s.consumed[u])
	}
}

// retire says the acting token leaves the flow.
func (s *tokenStep) retire() *solve.Term {
	after := s.next.Slots[s.t]
	return and(
		eq(solve.VarTerm(after.At), s.absent),
		eq(solve.VarTerm(after.Via), s.noEdge),
		eq(solve.VarTerm(after.ID), s.actorID),
		eq(s.travel, s.noEdge))
}

// land places a token on slot at the p-th succession's target: pending when
// the target repeats, since the interpreter's splitRepeatedStep spends the
// token's own next move minting its siblings rather than minting them here.
func (s *tokenStep) land(slot Slot, p int, id *solve.Term, travels bool) *solve.Term {
	e, f := s.e, s.e.Flow
	via := edgeValue(e.Sorts, f, s.out[p])
	if f.Repeats[f.Ends[s.out[p]][1]] > 1 {
		via = solve.ValueTerm(e.Sorts.Edge, Pending)
	}
	terms := []*solve.Term{
		eq(solve.VarTerm(slot.At), nodeValue(e.Sorts, f, f.Index[f.Ends[s.out[p]][1]])),
		eq(solve.VarTerm(slot.Via), via),
		eq(solve.VarTerm(slot.ID), id),
	}
	if travels {
		terms = append(terms, eq(s.travel, edgeValue(e.Sorts, f, s.out[p])))
	}
	return and(terms...)
}

// stay says the acting token stays where it is.
func (s *tokenStep) stay() *solve.Term {
	before, after := s.prev.Slots[s.t], s.next.Slots[s.t]
	return and(
		eq(solve.VarTerm(after.At), solve.VarTerm(before.At)),
		eq(solve.VarTerm(after.Via), solve.VarTerm(before.Via)),
		eq(solve.VarTerm(after.ID), s.actorID),
		eq(s.travel, s.noEdge))
}

// fork gives each enabled succession one fresh token, in order: the first in
// the actor's slot, the rest in the free slots, as the interpreter's
// stepForkNode does; a repeated target's split follows on the token's own move.
// keepsOne moves a lone token on.
func (s *tokenStep) fork(keepsOne bool) {
	f, out, next := s.e.Flow, s.out, s.next
	guards := s.guards.holds
	rank := make([]*solve.Term, len(out))
	count := solve.IntTerm(0)
	for p := range out {
		rank[p] = count
		count = add(count, ite(guards[p], solve.IntTerm(1), solve.IntTerm(0)))
	}
	none := eq(count, solve.IntTerm(0))
	// An ordinary node moves its token on when one succession is enabled; a fork always replaces it.
	moves := solve.BoolTerm(false)
	if keepsOne {
		moves = eq(count, solve.IntTerm(1))
	}
	var actor []*solve.Term
	for p := range out {
		isFirst := and(s.gate, guards[p], eq(rank[p], solve.IntTerm(0)))
		actor = append(actor, implies(isFirst, s.land(next.Slots[s.t], p, ite(moves, s.actorID, s.base), true)))
	}
	s.terms = append(s.terms,
		implies(and(s.gate, none), s.retire()),
		implies(and(not(s.pending), not(s.gate)), s.retire()),
		implies(not(none), and(actor...)))
	ranks, running := s.freeRanks()
	for u := range s.prev.Slots {
		if u == s.t {
			continue
		}
		after := next.Slots[u]
		var here []*solve.Term
		for p := range out {
			takes := and(s.gate, guards[p], ge(rank[p], solve.IntTerm(1)),
				eq(ranks[u], sub(rank[p], solve.IntTerm(1))))
			here = append(here, takes)
			s.terms = append(s.terms, implies(and(s.free[u], takes), s.land(after, p, add(s.base, rank[p]), false)))
		}
		s.placed[u] = or(s.placed[u], and(s.free[u], or(here...)))
	}
	s.nextID = add(s.nextID, ite(and(s.gate, not(moves)), count, solve.IntTerm(0)))
	s.fails = and(not(s.pending), or(undefinedGuards(s.guards.defined)...))
	if f.Cyclic || f.Repeated {
		s.full = and(s.gate, gt(count, add(running, solve.IntTerm(1))))
	}
}

// decide takes the branch whose guard holds; none holding takes the unguarded
// one, and without one the run fails.
func (s *tokenStep) decide() {
	e, f, out := s.e, s.e.Flow, s.out
	guards, defined := s.guards.holds, s.guards.defined
	var holds []*solve.Term
	unguarded := -1
	var anyHolds *solve.Term = solve.BoolTerm(false)
	var undefined []*solve.Term
	for p := range out {
		if f.Edges[out[p]].GuardID == 0 {
			unguarded = p
			continue
		}
		held := and(defined[p], guards[p])
		undefined = append(undefined, and(not(anyHolds), not(defined[p])))
		holds = append(holds, held)
		anyHolds = or(anyHolds, held)
	}
	var branches []*solve.Term
	q := 0
	for p := range out {
		if f.Edges[out[p]].GuardID == 0 {
			continue
		}
		picked := and(anyHolds, eq(s.travel, edgeValue(e.Sorts, f, out[p])))
		branches = append(branches, and(eq(s.travel, edgeValue(e.Sorts, f, out[p])), holds[q]))
		s.terms = append(s.terms, implies(picked, s.arrive(p)))
		q++
	}
	if len(branches) > 0 {
		s.terms = append(s.terms, implies(anyHolds, or(branches...)))
	}
	if unguarded >= 0 {
		s.terms = append(s.terms, implies(not(anyHolds), s.arrive(unguarded)))
	} else {
		s.terms = append(s.terms, implies(not(anyHolds), s.stay()))
		undefined = append(undefined, not(anyHolds))
	}
	s.fails = or(undefined...)
}

// succeed takes the one enabled succession; none retires the token; several
// out of a node other than the initial one is an error. A false guard on a
// succession into a repeated step fails, as the interpreter reports it.
func (s *tokenStep) succeed() {
	f := s.e.Flow
	guards := s.guards.holds
	initial := s.node.form() == lower.FormInitial
	count := solve.IntTerm(0)
	taken := solve.BoolTerm(false)
	for p := range s.out {
		isFirst := and(s.gate, guards[p], not(taken))
		s.terms = append(s.terms, implies(isFirst, s.arrive(p)))
		taken = or(taken, isFirst)
		count = add(count, ite(guards[p], solve.IntTerm(1), solve.IntTerm(0)))
	}
	s.terms = append(s.terms, implies(and(not(s.pending), not(taken)), s.retire()))
	failures := undefinedGuards(s.guards.defined)
	if !initial && len(s.out) > 1 {
		failures = append(failures, gt(count, solve.IntTerm(1)))
	}
	for p := range s.out {
		edge := f.Edges[s.out[p]]
		if edge.GuardID != 0 && edge.CountsTarget() && f.Repeats[s.node.at(edge.TargetID)] > 1 {
			failures = append(failures, and(s.guards.defined[p], not(guards[p])))
		}
	}
	if len(failures) > 0 {
		s.fails = and(not(s.pending), or(failures...))
	}
}

// freeRanks numbers the slots free after the acting token's consumption: rank 0
// is the first free slot, and total how many there are.
func (s *tokenStep) freeRanks() (ranks []*solve.Term, total *solve.Term) {
	ranks = make([]*solve.Term, len(s.prev.Slots))
	total = solve.IntTerm(0)
	for u := range s.prev.Slots {
		ranks[u] = total
		if u != s.t {
			total = add(total, ite(s.free[u], solve.IntTerm(1), solve.IntTerm(0)))
		}
	}
	return ranks, total
}

// arrive takes the acting token's p-th succession into its target. Into a step
// performed n times the token lands pending its split: the interpreter's
// splitRepeatedStep spends the step after arrival minting the siblings, so the
// encoding places them on the token's next move, marked by the Pending edge.
func (s *tokenStep) arrive(p int) *solve.Term {
	return s.land(s.next.Slots[s.t], p, s.actorID, true)
}

// split is the move a token pending at a count-repeated step takes: it stays,
// minting the count-1 sibling tokens the interpreter's splitRepeatedStep does,
// in the free slots. Every sibling performs on a later move.
func (s *tokenStep) split(count int64) {
	e, f := s.e, s.e.Flow
	target := nodeValue(e.Sorts, f, s.n)
	s.terms = append(s.terms, implies(s.pending, and(
		eq(solve.VarTerm(s.next.Slots[s.t].At), target),
		eq(solve.VarTerm(s.next.Slots[s.t].Via), s.noEdge),
		eq(solve.VarTerm(s.next.Slots[s.t].ID), s.actorID),
		eq(s.travel, s.noEdge))))
	extra := count - 1
	ranks, total := s.freeRanks()
	for u := range s.prev.Slots {
		if u == s.t {
			continue
		}
		after := s.next.Slots[u]
		var hits []*solve.Term
		for r := int64(0); r < extra; r++ {
			hit := and(s.pending, s.free[u], eq(ranks[u], solve.IntTerm(r)))
			hits = append(hits, hit)
			s.terms = append(s.terms, implies(hit, and(
				eq(solve.VarTerm(after.At), target),
				eq(solve.VarTerm(after.Via), s.noEdge),
				eq(solve.VarTerm(after.ID), add(s.base, solve.IntTerm(r))))))
		}
		s.placed[u] = or(s.placed[u], or(hits...))
	}
	s.nextID = add(s.nextID, ite(s.pending, solve.IntTerm(extra), solve.IntTerm(0)))
	s.full = and(s.pending, gt(solve.IntTerm(extra), total))
}

// others ties the other slots: consumed ones are freed, the rest are as they
// were unless a fork placed a token in them.
func (s *tokenStep) others() {
	prev, next := s.prev, s.next
	for u := range prev.Slots {
		if u == s.t {
			continue
		}
		freed := and(
			eq(solve.VarTerm(next.Slots[u].At), s.absent),
			eq(solve.VarTerm(next.Slots[u].Via), s.noEdge),
			eq(solve.VarTerm(next.Slots[u].ID), solve.VarTerm(prev.Slots[u].ID)))
		s.terms = append(s.terms,
			implies(and(s.consumed[u], not(s.placed[u])), freed),
			implies(and(not(s.consumed[u]), not(s.placed[u])), s.e.unchanged(prev.Slots[u], next.Slots[u])))
	}
}

// undefinedGuards are the conditions under which evaluating the guards, in
// order, meets an error before a decision is reached.
func undefinedGuards(defined []*solve.Term) []*solve.Term {
	var terms []*solve.Term
	for p := range defined {
		if defined[p].Op == solve.OpBool && defined[p].Bool {
			continue
		}
		terms = append(terms, not(defined[p]))
	}
	return terms
}

// perform is one performance of node n in move i, in the interpreter's order: pins take their
// deliveries or defaults, the body runs over prev, the guards are read, the object flows carry.
func (e *Encoding) perform(i, n int, node Node, prev *State) (*nodeEffect, error) {
	effect := &nodeEffect{env: e.environment(prev), loops: make(map[int]*solve.Term), staged: make(map[string]*solve.Term)}
	where := fmt.Sprintf("%d.%s", i, e.Flow.Labels[n])
	if count, repeated := e.Flow.Repeats[node]; repeated && count == 0 {
		// A step performed zero times passes its token on; nothing performs.
		effect.guards = effect.env.clone()
		return effect, nil
	}
	if err := e.begin(effect, node, where); err != nil {
		return nil, err
	}
	body := e.Flow.graphOf(node).BodyOf(node.ID)
	if err := e.statements(effect, body, solve.BoolTerm(true), where, node); err != nil {
		return nil, err
	}
	if inline := node.entry(e.Flow.graphOf(node).ExpressionOf(node.ID)); inline != nil {
		value, defined := effect.env.evaluate(e.exprs[inline])
		effect.fail(solve.BoolTerm(true), defined)
		e.write(effect, solve.BoolTerm(true), e.results[node], value, where)
		if err := e.stream(effect, solve.BoolTerm(true), node, e.results[node], effect.env.values[e.results[node].Name], where); err != nil {
			return nil, err
		}
	}
	effect.guards = effect.env.clone()
	if err := e.flows(effect, node, where); err != nil {
		return nil, err
	}
	return effect, nil
}

// begin starts a performance of node: each pin holds the delivery queued for
// it, else the value its own declaration gives it, else none; then each pin's value
// streams, a stream back to a pin of the node standing over what it began with.
func (e *Encoding) begin(x *nodeEffect, node Node, where string) error {
	always := solve.BoolTerm(true)
	label := e.Flow.label(node)
	if _, marked := e.marks[performedName(label)]; marked {
		x.env.write(performedName(label), always)
	}
	for _, flow := range e.Flow.graphOf(node).FlowsOf(node.ID) {
		if flow.Kind != lower.FlowStreaming {
			continue
		}
		source, err := e.flowEnd(node, flow.SourcePin, flowLabel(flow), label)
		if err != nil {
			return err
		}
		x.env.has[streamedName(source.Name)] = solve.BoolTerm(false)
	}
	var started []*solve.Var
	for _, p := range e.pins[node] {
		name := p.v.Name
		value, has := x.env.values[name], solve.BoolTerm(false)
		seeded := always
		pending, queued := e.pending[name]
		if queued {
			seeded = not(x.env.has[pending.Name])
		}
		if _, marked := e.marks[unreceivedName(name)]; marked {
			x.env.write(unreceivedName(name), solve.BoolTerm(false))
		}
		if p.feature.ValueID != 0 {
			declared, defined := x.env.evaluate(e.exprs[node.entry(p.feature.ValueID)])
			x.fail(seeded, defined)
			if domain := e.domain(name, declared); domain != nil {
				x.fail(seeded, domain)
			}
			value, has = declared, always
		}
		if queued {
			value = ite(seeded, value, x.env.values[pending.Name])
			has = ite(seeded, has, always)
			x.env.has[pending.Name] = solve.BoolTerm(false)
		}
		e.fresh++
		v := &solve.Var{Name: fmt.Sprintf("%s@%s#%d", name, where, e.fresh), Sort: p.v.Sort,
			Symbol: p.v.Symbol, Dimension: p.v.Dimension, Unit: p.v.Unit, Binary64: p.v.Binary64}
		e.declare(v)
		e.assert(eq(solve.VarTerm(v), value), "start of "+name)
		x.env.values[name] = solve.VarTerm(v)
		x.env.has[name] = has
		if queued || p.feature.ValueID != 0 {
			started = append(started, p.v)
		}
	}
	for _, pin := range started {
		if err := e.stream(x, x.env.has[pin.Name], node, pin, x.env.values[pin.Name], where); err != nil {
			return err
		}
	}
	return nil
}

// streamedName flags in a body's environment that a value written to pin already
// streamed over its flows, so completion does not carry it a second time.
func streamedName(pin string) string { return "streamed(" + pin + ")" }

// stream carries a value written to pin of node over its streaming flows where
// cond holds, at the write rather than at completion as the interpreter does.
func (e *Encoding) stream(x *nodeEffect, cond *solve.Term, node Node, pin *solve.Var, value *solve.Term, where string) error {
	if e.streaming == nil {
		e.streaming = make(map[*solve.Var]bool)
	}
	e.streaming[pin] = true
	defer delete(e.streaming, pin)
	label := e.Flow.label(node)
	for _, flow := range e.Flow.graphOf(node).FlowsOf(node.ID) {
		if flow.Kind != lower.FlowStreaming {
			continue
		}
		source, err := e.flowEnd(node, flow.SourcePin, flowLabel(flow), label)
		if err != nil {
			return err
		}
		if source != pin {
			continue
		}
		target, err := e.flowEnd(node.at(flow.TargetID), flow.TargetPin, flowLabel(flow), label)
		if err != nil {
			return err
		}
		streamed := cond
		if held, ok := x.env.has[streamedName(pin.Name)]; ok {
			streamed = or(held, cond)
		}
		x.env.has[streamedName(pin.Name)] = streamed
		if node.at(flow.TargetID) == node {
			if err := e.place(x, cond, node, target, value, where); err != nil {
				return err
			}
			continue
		}
		e.carry(x, cond, node, flow, carried{pin, target, value}, where)
	}
	return nil
}

// place writes a flow's payload to the pin of the performance under way that reads it,
// where cond holds, and streams it on from there; a pin it is already streaming from
// is a cycle, which fails the action as the interpreter's does.
func (e *Encoding) place(x *nodeEffect, cond *solve.Term, node Node, target *solve.Var, value *solve.Term, where string) error {
	if e.streaming[target] {
		x.fail(cond, solve.BoolTerm(false))
		return nil
	}
	if domain := e.domain(target.Name, value); domain != nil {
		x.fail(cond, domain)
	}
	e.settle(x, cond, target, value, where)
	return e.stream(x, cond, node, target, value, where)
}

// performedName is the feature set once a node in a frame of its own has performed.
func performedName(label string) string { return "performed(" + label + ")" }

// unreceivedName is the feature set while a streamed value queued at pin arrived
// after its target's last performance, which fails the action if none takes it.
func unreceivedName(pin string) string { return "unreceived(" + pin + ")" }

// carried is what a flow moves: the pin it leaves, the pin it reaches and the value it carries.
type carried struct {
	source, target *solve.Var
	value          *solve.Term
}

// carry puts a flow's payload where its target reads it, where cond holds: the pin
// queue of a node in a frame of its own, else the action's feature. A queue holding a
// value from another performance, source pin or flow is an overflow; a streaming flow's
// own earlier value it replaces, and a value queued after its target performed is unreceived.
func (e *Encoding) carry(x *nodeEffect, cond *solve.Term, node Node, flow lower.ObjectFlow, moved carried, where string) {
	source, target, value := moved.source, moved.target, moved.value
	if domain := e.domain(target.Name, value); domain != nil {
		x.fail(cond, domain)
	}
	if pending, queued := e.pending[target.Name]; queued {
		full := x.env.has[pending.Name]
		if flow.Kind == lower.FlowStreaming {
			slot := stagedSlot(flow, source, target)
			if staged := x.staged[slot]; staged != nil {
				full = and(full, not(staged))
				x.staged[slot] = or(staged, cond)
			} else {
				x.staged[slot] = cond
			}
			unreceived := unreceivedName(target.Name)
			late := and(cond, x.env.values[performedName(e.Flow.label(node.at(flow.TargetID)))])
			x.env.write(unreceived, or(x.env.values[unreceived], late))
		}
		x.overflow = append(x.overflow, and(cond, full))
		target = pending
	}
	e.settle(x, cond, target, value, where)
}

// settle writes value to target where cond holds, leaving it as it was elsewhere.
func (e *Encoding) settle(x *nodeEffect, cond *solve.Term, target *solve.Var, value *solve.Term, where string) {
	if cond.Op == solve.OpBool && cond.Bool {
		e.write(x, cond, target, value, where)
		return
	}
	had, flagged := x.env.has[target.Name]
	e.write(x, cond, target, ite(cond, value, x.env.values[target.Name]), where)
	if flagged {
		x.env.has[target.Name] = or(cond, had)
	}
}

// flows carries what a completed node produced over its object flows: to a pin queue of a node in
// a frame of its own, else to the action's feature. An empty source pin is the interpreter's error.
func (e *Encoding) flows(x *nodeEffect, node Node, where string) error {
	label := e.Flow.label(node)
	for _, flow := range e.Flow.graphOf(node).FlowsOf(node.ID) {
		source, err := e.flowEnd(node, flow.SourcePin, flowLabel(flow), label)
		if err != nil {
			return err
		}
		target, err := e.flowEnd(node.at(flow.TargetID), flow.TargetPin, flowLabel(flow), label)
		if err != nil {
			return err
		}
		cond := e.gated(x, node, flow)
		if has, flagged := x.env.has[source.Name]; flagged {
			x.fail(cond, has)
		}
		if flow.Kind == lower.FlowStreaming {
			if streamed, ok := x.env.has[streamedName(source.Name)]; ok {
				cond = not(streamed)
			}
		}
		e.carry(x, cond, node, flow, carried{source, target, x.env.values[source.Name]}, where)
	}
	return nil
}

// gated is when node's flow moves its value: always, unless a guarded succession leads
// to it, when only where that guard is defined and holds after the body.
func (e *Encoding) gated(x *nodeEffect, node Node, flow lower.ObjectFlow) *solve.Term {
	if !flow.Gated() {
		return solve.BoolTerm(true)
	}
	for _, i := range e.Flow.Outgoing[node] {
		if edge := e.Flow.Edges[i]; edge.Carrying(flow) && edge.GuardID != 0 {
			holds, defined := x.guards.evaluate(e.exprs[node.entry(edge.GuardID)])
			return and(defined, holds)
		}
	}
	return solve.BoolTerm(true)
}

// fail records that the interpreter reports an error where path holds and
// defined does not.
func (x *nodeEffect) fail(path, defined *solve.Term) {
	if defined.Op == solve.OpBool && defined.Bool {
		return
	}
	x.failed = append(x.failed, and(path, not(defined)))
}

// statements runs a body's statements symbolically under path.
func (e *Encoding) statements(x *nodeEffect, body []lower.Statement, path *solve.Term, where string, node Node) error {
	for _, stmt := range body {
		switch s := stmt.(type) {
		case lower.Assign:
			target := e.written(s.Target, s.Scope)
			value, defined := x.env.evaluate(e.exprs[node.entry(s.ValueID)])
			x.fail(path, defined)
			e.write(x, path, target, value, where)
			if err := e.stream(x, path, node, target, x.env.values[target.Name], where); err != nil {
				return err
			}
		case lower.Declare:
			target := e.features[e.translatedName(s.Name, s.Scope)]
			if s.ValueID == 0 {
				x.env.has[target.Name] = solve.BoolTerm(false)
				continue
			}
			value, defined := x.env.evaluate(e.exprs[node.entry(s.ValueID)])
			x.fail(path, defined)
			e.write(x, path, target, value, where)
			if err := e.stream(x, path, node, target, x.env.values[target.Name], where); err != nil {
				return err
			}
		case lower.Block:
			if err := e.statements(x, s.Statements, path, where, node); err != nil {
				return err
			}
		case lower.If:
			cond, defined := x.env.evaluate(e.exprs[node.entry(s.ConditionID)])
			x.fail(path, defined)
			then := x.branch()
			if err := e.statements(then, s.Then.Statements, and(path, cond), where, node); err != nil {
				return err
			}
			otherwise := x.branch()
			if s.Else != nil {
				if err := e.statements(otherwise, s.Else.Statements, and(path, not(cond)), where, node); err != nil {
					return err
				}
			}
			x.env = e.merge(cond, then.env, otherwise.env, where)
			x.absorb(then)
			x.absorb(otherwise)
		case lower.Loop:
			if err := e.loop(x, s, path, where, node); err != nil {
				return err
			}
		default:
			return &UnsupportedError{Node: e.Flow.label(node), Construct: fmt.Sprintf("%T", stmt), Reason: "the interpreter runs no such statement"}
		}
	}
	return nil
}

// branch is the effect of a body's branch or loop pass, over a copy of x's
// environment and what x has staged so far.
func (x *nodeEffect) branch() *nodeEffect {
	return &nodeEffect{env: x.env.clone(), loops: make(map[int]*solve.Term), staged: maps.Clone(x.staged)}
}

// absorb takes the failures, overflows, loop conditions and staging of a branch's
// effect into x; each is already conditioned on the branch's path.
func (x *nodeEffect) absorb(branch *nodeEffect) {
	x.failed = append(x.failed, branch.failed...)
	x.overflow = append(x.overflow, branch.overflow...)
	for l, term := range branch.loops {
		if held, ok := x.loops[l]; ok {
			x.loops[l] = or(held, term)
		} else {
			x.loops[l] = term
		}
	}
	for pin, term := range branch.staged {
		if held, ok := x.staged[pin]; ok && held != term {
			x.staged[pin] = or(held, term)
		} else {
			x.staged[pin] = term
		}
	}
}

// write records a body's write of value to target in x's environment through a
// fresh variable, so the terms stay linear in the body's size; a value the
// feature's declared type does not hold is the interpreter's error.
func (e *Encoding) write(x *nodeEffect, path *solve.Term, target *solve.Var, value *solve.Term, where string) {
	if domain := e.domain(target.Name, value); domain != nil {
		x.fail(path, domain)
	}
	e.fresh++
	v := &solve.Var{Name: fmt.Sprintf("%s@%s#%d", target.Name, where, e.fresh), Sort: target.Sort,
		Symbol: target.Symbol, Dimension: target.Dimension, Unit: target.Unit, Binary64: target.Binary64}
	e.declare(v)
	e.assert(eq(solve.VarTerm(v), value), "write to "+target.Name)
	x.env.write(target.Name, solve.VarTerm(v))
}

// merge joins the environments of two branches by cond, through fresh
// variables for the features they left different.
func (e *Encoding) merge(cond *solve.Term, then, otherwise *env, where string) *env {
	merged := &env{enc: e, values: make(map[string]*solve.Term), has: make(map[string]*solve.Term), written: then.written || otherwise.written}
	for name, a := range then.values {
		b := otherwise.values[name]
		if a == b {
			merged.values[name] = a
			continue
		}
		e.fresh++
		v := &solve.Var{Name: fmt.Sprintf("%s@%s#%d", name, where, e.fresh), Sort: a.Sort,
			Symbol: e.features[name].Symbol, Dimension: e.features[name].Dimension, Unit: e.features[name].Unit,
			Binary64: e.features[name].Binary64}
		e.declare(v)
		e.assert(eq(solve.VarTerm(v), ite(cond, a, b)), "merge of "+name)
		merged.values[name] = solve.VarTerm(v)
	}
	for name, a := range then.has {
		b := otherwise.has[name]
		if a == b {
			merged.has[name] = a
			continue
		}
		merged.has[name] = ite(cond, a, b)
	}
	return merged
}

// loop unrolls a conditional loop e.Unroll times; the condition still holding
// after the last iteration is the loop running past the bound.
func (e *Encoding) loop(x *nodeEffect, s lower.Loop, path *solve.Term, where string, node Node) error {
	index := -1
	for l, bl := range e.Flow.Loops {
		if bl.Node == node && bl.Loop.Same(s) {
			index = l
			break
		}
	}
	if index < 0 {
		return &FlowError{Node: e.Flow.label(node), Reason: "a body loop the flow's analysis did not record"}
	}
	pre, post := node.entry(s.ConditionID), node.entry(s.UntilID)
	if s.PostTested() {
		pre, post = nil, pre
	}
	alive := path
	for j := 0; j < e.Unroll; j++ {
		if pre != nil {
			cond, defined := x.env.evaluate(e.exprs[pre])
			x.fail(alive, defined)
			alive = and(alive, cond)
		}
		body := x.branch()
		if err := e.statements(body, s.Body.Statements, alive, where, node); err != nil {
			return err
		}
		x.env = e.merge(alive, body.env, x.env, where)
		x.absorb(body)
		if post != nil {
			cond, defined := x.env.evaluate(e.exprs[post])
			x.fail(alive, defined)
			alive = and(alive, not(cond))
		}
	}
	past := alive
	if pre != nil {
		cond, defined := x.env.evaluate(e.exprs[pre])
		x.fail(alive, defined)
		past = and(alive, cond)
	}
	if held, ok := x.loops[index]; ok {
		x.loops[index] = or(held, past)
	} else {
		x.loops[index] = past
	}
	return nil
}

// env is the symbolic value of every feature at one point of a body, and for a
// feature that may hold no value, whether it holds one.
type env struct {
	enc    *Encoding
	values map[string]*solve.Term
	has    map[string]*solve.Term
	// written reports a write since the state the values came from, after which a
	// feature valued by an expression is read by its expression, not the state's variable.
	written bool
}

func (v *env) clone() *env {
	c := &env{enc: v.enc, values: make(map[string]*solve.Term, len(v.values)), has: make(map[string]*solve.Term, len(v.has)), written: v.written}
	for k, t := range v.values {
		c.values[k] = t
	}
	for k, t := range v.has {
		c.has[k] = t
	}
	return c
}

// write sets a feature's value; it then holds one.
func (v *env) write(name string, value *solve.Term) {
	v.values[name] = value
	v.written = true
	if _, flagged := v.has[name]; flagged {
		v.has[name] = solve.BoolTerm(true)
	}
}

// evaluate is expr's value over the environment, and the condition under which
// the interpreter computes it: its own side conditions, and every feature it
// reads holding a value.
func (v *env) evaluate(expr *solve.Expression) (value, defined *solve.Term) {
	var reads []*solve.Term
	guarding := make(map[string]bool)
	var replace func(base *solve.Var) *solve.Term
	replace = func(base *solve.Var) *solve.Term {
		if d, derived := v.enc.derived[base.Name]; derived && v.written {
			value, _ := v.evaluate(d.expr)
			return value
		}
		if has, flagged := v.has[base.Name]; flagged {
			if reached := expr.Reached[base.Name]; reached != nil && !guarding[base.Name] {
				// A read a short circuit skips needs no value there.
				guarding[base.Name] = true
				has = or(not(solve.Substitute(reached, replace)), has)
				delete(guarding, base.Name)
			}
			reads = append(reads, has)
		}
		if held, ok := v.values[base.Name]; ok {
			return held
		}
		return nil
	}
	value = solve.Substitute(expr.Term, replace)
	conditions := make([]*solve.Term, 0, len(expr.Defined)+len(reads))
	for _, d := range expr.Defined {
		conditions = append(conditions, solve.Substitute(d, replace))
	}
	conditions = append(conditions, reads...)
	defined = and(conditions...)
	if len(conditions) > 0 {
		// Where the interpreter would not compute it, the value is any of its
		// sort, so no term the relation states is ever evaluated undefined.
		value = ite(defined, value, zeroOf(value.Sort))
	}
	return value, defined
}

// zeroOf is a literal of the sort, the value an undefined computation stands in as.
func zeroOf(sort solve.Sort) *solve.Term {
	switch sort.Kind {
	case solve.SortBool:
		return solve.BoolTerm(false)
	case solve.SortInt:
		return solve.IntTerm(0)
	case solve.SortReal:
		return solve.RealTerm(new(big.Rat))
	case solve.SortString:
		return solve.StringTerm("")
	}
	return solve.ValueTerm(sort, sort.Values[0])
}

// has is state s's copy of the flag saying whether base holds a value.
func (s *State) has(base *solve.Var) *solve.Var {
	name := "has " + base.Name
	if v, ok := s.Values[name]; ok {
		return v
	}
	v := &solve.Var{Name: fmt.Sprintf("has(%s)@%d", base.Name, s.Move), Sort: solve.Bool, Symbol: base.Symbol}
	s.Values[name] = v
	return v
}

// nonlinear reports whether an assertion multiplies or divides two non-literal terms.
func nonlinear(assertions []solve.Assertion) bool {
	found := false
	for _, a := range assertions {
		walk(a.Term, func(t *solve.Term) {
			if (t.Op == solve.OpMul || t.Op == solve.OpDiv) && !t.Args[0].Literal() && !t.Args[1].Literal() {
				found = true
			}
		})
	}
	return found
}

// integerDivision reports whether an assertion divides integers.
func integerDivision(assertions []solve.Assertion) bool {
	found := false
	for _, a := range assertions {
		walk(a.Term, func(t *solve.Term) {
			if t.Op == solve.OpIntDiv {
				found = true
			}
		})
	}
	return found
}

func walk(t *solve.Term, visit func(*solve.Term)) {
	if t == nil {
		return
	}
	visit(t)
	for _, arg := range t.Args {
		walk(arg, visit)
	}
}
