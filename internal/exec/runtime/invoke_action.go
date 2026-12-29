package runtime

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// maxActionNestingDepth bounds how deep action-in-action invocation may go. An
// action that reaches itself, directly or through a cycle, would otherwise
// recurse until the process ran out of stack rather than reporting the model
// error, since each nested invocation runs on a fresh executor.
const maxActionNestingDepth = 32

// actionInvocation is a nested action usage that performs another action, in any
// of the three forms the parser produces:
//
//	perform Callee;            // anonymous usage, 'references' relationship
//	action call : Callee;      // named usage, 'typing' relationship
//	action call = Callee(1);   // named usage, invocation expression value
//	perform part.callee;       // a feature chain: the action a part of the performer performs
type actionInvocation struct {
	target *ast.QualifiedName
	args   []ast.Node
	named  []ast.NamedArg
	// chain is the `part.callee` form of the target, whose operand denotes the object
	// performing the callee (SysML 7.17.6); target is then its last member.
	chain *ast.FeatureChainExpr
	// expr is the `Callee(...)` form, whose argument list, even an empty one, states
	// every input the caller passes and selects among same-named actions as for calcs.
	expr *ast.InvocationExpr
	// referrer is the usage owning a reference subsetting, whose own effective
	// name is the one the target names (see resolve.ResolveReferenceTarget).
	referrer ast.Node
	// resolved is the inherited or merged action lowering resolved where the node
	// redefined was declared, in place of target, chain and referrer; exprs is the
	// table its performer is read from.
	resolved *lower.PerformedType
	exprs    *lower.ExprTable
	// step is the usage declaring the invocation, whose metadata and parameters
	// bind the performance; nil for an invocation no usage of the body declares.
	step *symbols.Symbol
	// scope is the declaration scope of an invocation inherited through step
	// redefinition; nil uses the owning graph's node scope.
	scope *symbols.Scope
	// within are the types whose redefinitions the callee answers to, nearest first:
	// the running behavior, then the type of the object performing it.
	within []*symbols.Symbol
}

// performed is what the invocation performs: the step declaring it, else the callee itself.
func (inv actionInvocation) performed(callee *symbols.Symbol) *symbols.Symbol {
	if inv.step != nil {
		return inv.step
	}
	return callee
}

// name renders the action as invoked, for diagnostics: the whole chain of a `part.callee`.
func (inv actionInvocation) name() string {
	if p := inv.resolved; p != nil {
		if p.Chained {
			return p.Path
		}
		return p.Name
	}
	if inv.chain != nil {
		return lower.FeaturePath(inv.chain)
	}
	return inv.target.Text()
}

// chained reports whether the invocation is a `part.callee`, performed by the object its operand denotes.
func (inv actionInvocation) chained() bool {
	return inv.chain != nil || inv.resolved != nil && inv.resolved.Chained
}

// simplyNamed reports whether the invocation names its action by one segment.
func (inv actionInvocation) simplyNamed() bool {
	if p := inv.resolved; p != nil {
		return !p.Chained && len(p.Segments) == 1
	}
	return inv.chain == nil && len(inv.target.Parts) == 1
}

// callInvocation is a call lowering read from a node or statement as the runtime performs it.
func callInvocation(call lower.PerformedCall) actionInvocation {
	if call.Expr != nil {
		return expressionInvocation(call.Expr)
	}
	return actionInvocation{target: call.Target, chain: call.Chain, referrer: call.Referrer}
}

// nestedInvocation reports the action a nested usage performs, if any (lower.UsageCall).
func nestedInvocation(usage *ast.Usage) (actionInvocation, bool) {
	call, ok := lower.UsageCall(usage)
	if !ok {
		return actionInvocation{}, false
	}
	return callInvocation(call), true
}

func nestedInvocationInGraph(graph *lower.ActionGraph, usage *ast.Usage) (actionInvocation, bool) {
	if graph != nil {
		if _, merged := graph.MergedTypeOf(nodeID(graph, usage)); merged {
			return actionInvocation{}, false
		}
	}
	if invocation, ok := nestedInvocation(usage); ok {
		return invocation, true
	}
	if graph == nil {
		return actionInvocation{}, false
	}
	performed, ok := graph.PerformedOf(nodeID(graph, usage))
	if !ok || performed.Name == "" {
		return actionInvocation{}, false
	}
	return actionInvocation{resolved: &performed, exprs: graph.Exprs, scope: performed.Scope}, true
}

func mergedTypedSubflowInvocation(graph *lower.ActionGraph, usage *ast.Usage) (actionInvocation, bool) {
	if graph == nil {
		return actionInvocation{}, false
	}
	return mergedTypedInvocationAt(graph, nodeID(graph, usage))
}

// mergedTypedInvocationAt is the action the node behind id merges the typed body of, if it does.
func mergedTypedInvocationAt(graph *lower.ActionGraph, id program.NodeID) (actionInvocation, bool) {
	typed, ok := graph.MergedTypeOf(id)
	if !ok || typed.Name == "" {
		return actionInvocation{}, false
	}
	return actionInvocation{resolved: &typed, exprs: graph.Exprs, scope: typed.Scope}, true
}

// nodeInvocation is the action a node's performance invokes: the one it names, or
// the step it performs as itself (performedStep) in place of its merged body.
func nodeInvocation(perf *actionFrame) (actionInvocation, bool) {
	if inv, ok := nestedInvocationInGraph(perf.at.Graph, perf.decl().(*ast.Usage)); ok {
		return inv, true
	}
	if perf.step == nil {
		return actionInvocation{}, false
	}
	return mergedTypedInvocationAt(perf.at.Graph, perf.at.ID)
}

// performedStep is the usage a merged typed node performs as the action it is, as
// it would standalone: one a tool or state-space dynamics performs rather than the
// flow its merged body states. nil for a node whose typed body runs inline.
func (e *performances) performedStep(at NodeRef) (*symbols.Symbol, error) {
	if at.Graph.FormOf(at.ID) != lower.FormUsage {
		return nil, nil
	}
	if _, merged := mergedTypedInvocationAt(at.Graph, at.ID); !merged {
		return nil, nil
	}
	step, _ := stepSymbol(at.Graph, at.Node())
	if step == nil {
		return nil, nil
	}
	byFlow, err := e.ctx.performedByFlow(step)
	if err != nil || byFlow {
		return nil, err
	}
	return step, nil
}

// expressionInvocation reads an invocation expression as the action call it
// writes. A receiver is the first argument, as `seq->size()` is for a calc.
func expressionInvocation(e *ast.InvocationExpr) actionInvocation {
	args := e.Args
	if e.Operand != nil {
		args = append([]ast.Node{e.Operand}, e.Args...)
	}
	return actionInvocation{target: e.Type, args: args, named: e.NamedArgs, expr: e}
}

// invocationArguments resolves the action a `Callee(...)` invocation names and evaluates its
// arguments in ec, the caller's context, keyed by the input parameter of performanceInterface
// they bind. A call the checker leaves tied on arguments of unknown type is settled by the
// values, evaluated once. The other forms resolve the callee and bind nothing.
func invocationArguments(
	ctx *Context, scope *symbols.Scope, inv actionInvocation, ec *EvalContext,
) (map[string]Value, *symbols.Symbol, error) {
	named, tied, err := namedActionCandidates(ctx, scope, inv)
	if err != nil {
		return nil, nil, err
	}
	if inv.expr == nil {
		return nil, ctx.redefiningAction(inv, named), nil
	}
	if inv.expr.Operand != nil && len(inv.named) > 0 {
		return nil, nil, fmt.Errorf(
			"%w: %s is called with a receiver and named arguments",
			errReceiverWithNamedArgs, inv.name(),
		)
	}
	written := writtenArguments(ec.operandsIn(inv.args, inv.named))
	if named == nil {
		if named, err = settleAction(ec, inv, tied, written); err != nil {
			return nil, nil, err
		}
	}
	sym := ctx.redefiningAction(inv, named)
	held, err := ctx.performanceInterface(inv.performed(sym), sym)
	if err != nil {
		return nil, nil, err
	}
	in := ctx.positionalInputs(named, sym, held)
	arguments := make(map[string]Value, len(written))
	if err := bindArgumentList(ec, inv, held, in, arguments, written); err != nil {
		return nil, nil, err
	}
	return arguments, sym, nil
}

// settleAction selects among the tied actions by the types of the arguments' values,
// evaluated in source order.
func settleAction(ec *EvalContext, inv actionInvocation, tied []*symbols.Symbol, written []*writtenArgument) (*symbols.Symbol, error) {
	args := make([]semantics.Argument, 0, len(written))
	for k, w := range written {
		var name *ast.QualifiedName
		if k >= len(inv.args) {
			name = inv.named[k-len(inv.args)].Name
			if name == nil || len(name.Parts) == 0 {
				continue
			}
		}
		val, err := w.eval(ec)
		if err != nil {
			return nil, fmt.Errorf("eval argument %d of %s: %w", k+1, inv.name(), err)
		}
		args = append(args, ec.valueArgument(val, name))
	}
	sel := ec.ctx.model.semantics.SelectAmongArguments(ec.scope, tied, args, semantics.PerformsAction)
	if sel.Ambiguous || sel.Called() == nil {
		return nil, ambiguousInvocationError(inv.name(), sel.Tied)
	}
	return sel.Called(), nil
}

// positionalInputs are the input parameters of held, the interface of the action performed
// in place of named, in the order a call written against named gives its arguments: each
// input of named by the name of the parameter held has for it, or "" where held takes
// no input for it, then those held adds.
func (ctx *Context) positionalInputs(named, performed, held *symbols.Symbol) []string {
	params := ctx.actionParametersOf(held)
	in, _ := parameterNames(params)
	if performed == named {
		return in
	}
	ordered := make([]string, 0, len(in))
	for _, written := range ctx.actionParametersOf(named) {
		if written.Direction != ast.DirIn && written.Direction != ast.DirInOut {
			continue
		}
		for _, param := range params {
			if param.Symbol != written.Symbol && !ctx.redefinesTransitively(param.Symbol, written.Symbol) {
				continue
			}
			name := ""
			if slices.Contains(in, param.Name) {
				name = param.Name
			}
			ordered = append(ordered, name)
			break
		}
	}
	for _, name := range in {
		if !slices.Contains(ordered, name) {
			ordered = append(ordered, name)
		}
	}
	return ordered
}

// invokeAction runs the action named by inv to completion as a sub-execution of
// the caller, performed by self or by the part a `part.callee` target denotes, and
// returns the values its features ended with and, among them, its output parameters'.
//
// The callee gets a fresh executor with its own tokens, so values cross the
// boundary only through parameters: arguments, evaluated in the caller's data (or,
// for an argument-less invocation, caller values of the same name) seed the
// callee's `in` and `inout` parameters, and its `out` and `inout` parameters come
// back to the caller. An action with no parameters therefore reads and writes
// nothing in its caller.
//
// A body around the call pauses where the callee waits, and the call is
// re-entered to go on with it.
func invokeAction(
	ctx *Context,
	scope *symbols.Scope,
	inv actionInvocation,
	data map[string]Value,
	self *Instance,
	running *symbols.Symbol,
) (features, outputs map[string]Value, err error) {
	if callee, resumed, err := popFrame[*calleeFrame](ctx); err != nil {
		return nil, nil, err
	} else if resumed {
		return ctx.runCallee(callee)
	}
	inv.within = redefiningTypes(running, self)
	// Arguments are evaluated as the caller's body is: over its values, performed by self.
	ec := NewEvalContextIn(ctx, scope, self)
	ec.inBehaviorBody = true
	ec.Push(data)
	defer ec.beginStep()()
	arguments, sym, err := invocationArguments(ctx, scope, inv, ec)
	if err != nil {
		return nil, nil, err
	}
	performer, err := ctx.performerOf(ec, inv, self)
	if err != nil {
		return nil, nil, err
	}
	return invokeBoundAction(ctx, inv, sym, arguments, data, performer)
}

// redefiningTypes are the types whose redefinitions an action performed in a run of
// running by self answers to.
func redefiningTypes(running *symbols.Symbol, self *Instance) []*symbols.Symbol {
	var types []*symbols.Symbol
	if running != nil {
		types = append(types, running)
	}
	if self != nil && self.Type != nil {
		types = append(types, self.Type)
	}
	return types
}

// performerOf is the object the callee runs as: for a `part.callee` target, the one
// object the chain's operand denotes over the caller's values in ec; else self.
func (ctx *Context) performerOf(ec *EvalContext, inv actionInvocation, self *Instance) (*Instance, error) {
	if !inv.chained() {
		return self, nil
	}
	var value Value
	var err error
	if inv.resolved != nil {
		value, err = ec.reading(inv.exprs).evalPayload(inv.resolved.Performer)
	} else {
		value, err = ec.Eval(inv.chain.Operand)
	}
	if err != nil {
		return nil, fmt.Errorf("eval performer of %s: %w", inv.name(), err)
	}
	value = soleElement(value)
	if value.Kind != ValInstance {
		return nil, fmt.Errorf("%w: %s is performed by %s, which is no one object",
			errPerformerNotObject, inv.name(), FormatValue(value))
	}
	performer, ok := ctx.Instance(value.Instance)
	if !ok {
		return nil, fmt.Errorf("%w: %s is performed by object #%d, which no longer exists",
			errPerformerNotObject, inv.name(), value.Instance)
	}
	return performer, nil
}

// invokeBoundAction is invokeAction with the callee sym resolved and its inputs already
// bound in pins (the performing node's, arguments included); a bare `perform`/typed usage
// still reads data.
func invokeBoundAction(
	ctx *Context,
	inv actionInvocation,
	sym *symbols.Symbol,
	pins, data map[string]Value,
	self *Instance,
) (features, outputs map[string]Value, err error) {
	if callee, resumed, err := popFrame[*calleeFrame](ctx); err != nil {
		return nil, nil, err
	} else if resumed {
		return ctx.runCallee(callee)
	}
	if ctx.actionDepth >= maxActionNestingDepth {
		return nil, nil, fmt.Errorf(
			"action invocation nested more than %d deep at %s (recursive action?)",
			maxActionNestingDepth, inv.name(),
		)
	}

	params, err := ctx.performanceParameters(inv.performed(sym), sym)
	if err != nil {
		return nil, nil, err
	}
	in, out := parameterNames(params)
	inputs := make(map[string]Value, len(in))
	for _, name := range in {
		if value, ok := pins[name]; ok {
			inputs[name] = value
		}
	}
	if inv.expr == nil {
		// A bare `perform`/typed usage reads the caller's values of the parameters'
		// own names, which is how data reaches an action performed inside a flow.
		for _, name := range in {
			if _, bound := inputs[name]; bound {
				continue
			}
			if value, ok := data[name]; ok {
				inputs[name] = value
			}
		}
	}
	if err := checkInputsBound(inv, params, inputs); err != nil {
		return nil, nil, err
	}

	callee, err := ctx.beginOrJoinCallee(inv, sym, self, nil, inputs, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("invoke action %s: %w", inv.name(), err)
	}
	callee.name, callee.out = inv.name(), out
	if err := ctx.startShotMove(callee); err != nil {
		return nil, nil, err
	}
	return ctx.runCallee(callee)
}

// startShotMove pauses a body going one move at a time after a callee's start shot
// read its initial values, a move of its own before its flow's first.
func (ctx *Context) startShotMove(callee *calleeFrame) error {
	if !callee.exec.readsAtStart() || callee.exec.state.Ended() {
		return nil
	}
	if err := ctx.tokenStepBody(callee.exec.graph); err != nil {
		callee.exec.held = paused(err)
		return ctx.pausing(callee, err)
	}
	return nil
}

// calleeFrame is an action a body performs as a sub-execution, kept where the body
// paused on the action's wait: name is the action as invoked and out the names of
// its output parameters, read once it completes. joined marks the performance the
// performer already runs of the action, which the caller waits on rather than owns.
type calleeFrame struct {
	exec   *ActionExecutor
	name   string
	out    []string
	joined bool
	// performer is the node's performance, listening to a joined callee's outputs
	// across the node's pauses.
	performer *actionFrame
}

func (f *calleeFrame) abandon(*Context) {
	if !f.joined {
		f.exec.Release()
		return
	}
	f.exec.unlisten(f.performer)
}

func (f *calleeFrame) clone() bodyFrame { c := *f; return &c }

// beginOrJoinCallee begins a performance of the action inv names on self, or, for a
// `part.callee` whose object performs the callee already (its type performs it), joins
// that one performance, as a run of the action named on an object does (performAction);
// listener, if any, takes each write to the outputs of either.
func (ctx *Context) beginOrJoinCallee(inv actionInvocation, sym *symbols.Symbol, self, occurrence *Instance, inputs map[string]Value, listener *outputListener) (*calleeFrame, error) {
	if inv.chained() {
		exec, err := ctx.performanceOf(sym, self, inputs)
		if err != nil {
			return nil, err
		}
		if exec != nil {
			if listener != nil {
				exec.listen(listener.perf, listener.take)
			}
			return &calleeFrame{exec: exec, joined: true}, nil
		}
	}
	return ctx.beginCallee(inv.performed(sym), sym, self, occurrence, inputs, listener)
}

// beginCallee starts action, a performance of performed, as a sub-execution of
// the caller nested one deeper, on the clock until run to completion; listener,
// if any, takes each write to its outputs from its first declared value on.
func (ctx *Context) beginCallee(performed, action *symbols.Symbol, self, occurrence *Instance, inputs map[string]Value, listener *outputListener) (*calleeFrame, error) {
	ctx.actionDepth++
	defer func() { ctx.actionDepth-- }()
	defer ctx.nestRun()()
	exec, err := ctx.beginPerformed(performed, action, self, occurrence, inputs, performanceStart{listener: listener, start: startActionStep})
	if err != nil {
		return nil, err
	}
	return &calleeFrame{exec: exec}, nil
}

// runCallee runs the sub-execution to completion, nested one deeper while it runs,
// and returns the values its features ended with and those of its outputs; a body
// around it pauses on the action's waits, keeping the frame to go on from.
func (ctx *Context) runCallee(callee *calleeFrame) (features, outputs map[string]Value, err error) {
	ctx.actionDepth++
	defer func() { ctx.actionDepth-- }()
	defer ctx.nestRun()()
	if err := ctx.runCalleePerformance(callee); err != nil {
		if paused(err) {
			return nil, nil, ctx.pausing(callee, err)
		}
		return nil, nil, fmt.Errorf("invoke action %s: %w", callee.name, err)
	}
	features = callee.exec.root.data
	outputs = make(map[string]Value, len(callee.out))
	for _, name := range callee.out {
		if value, ok := features[name]; ok {
			outputs[name] = value
		}
	}
	return features, outputs, nil
}

// runCalleePerformance runs the callee's performance on; one the caller owns leaves
// the clock once run, one joined stays the object's, on the clock as its type binds it.
func (ctx *Context) runCalleePerformance(callee *calleeFrame) error {
	if callee.joined {
		return ctx.runPerformance(callee.exec, false)
	}
	return ctx.runPerformed(callee.exec, false)
}

// resolveActionSymbol is the action inv names; a call only its arguments' values can
// settle is refused as ambiguous.
func resolveActionSymbol(
	ctx *Context,
	scope *symbols.Scope,
	inv actionInvocation,
) (*symbols.Symbol, error) {
	sym, tied, err := actionCandidates(ctx, scope, inv)
	if err != nil {
		return nil, err
	}
	if sym == nil {
		return nil, ambiguousInvocationError(inv.name(), tied)
	}
	return sym, nil
}

// actionCandidates resolves the action inv performs: the one it denotes, or the one
// redefining it where it runs (redefiningAction), or, for a call the checker leaves tied
// on arguments of unknown type, nil and the tied actions.
func actionCandidates(
	ctx *Context,
	scope *symbols.Scope,
	inv actionInvocation,
) (*symbols.Symbol, []*symbols.Symbol, error) {
	named, tied, err := namedActionCandidates(ctx, scope, inv)
	if named == nil || err != nil {
		return nil, tied, err
	}
	return ctx.redefiningAction(inv, named), nil, nil
}

// namedActionCandidates resolves the action inv names, as actionCandidates does the one
// it performs.
func namedActionCandidates(
	ctx *Context,
	scope *symbols.Scope,
	inv actionInvocation,
) (*symbols.Symbol, []*symbols.Symbol, error) {
	if inv.scope != nil {
		scope = inv.scope
	}
	target, performed := inv.target, inv.resolved
	var name string
	switch {
	case performed != nil:
		name = performed.Name
	case target == nil || len(target.Parts) == 0:
		return nil, nil, fmt.Errorf("empty action reference")
	default:
		name = target.Text()
	}
	if scope == nil || ctx.model.resolver == nil {
		return nil, nil, fmt.Errorf("cannot resolve action %s: no scope", name)
	}
	var sym *symbols.Symbol
	var ok bool
	switch {
	case performed != nil && performed.Referenced:
		// Lowering resolved the reference hiding the referring declaration's own
		// binding: a read no later context replays.
		ctx.noteOpaqueRead()
		sym, ok = performed.Callee, performed.Callee != nil
	case performed != nil:
		sym, ok = performed.Callee, performed.Callee != nil
		if ctx.recordingReads() {
			denoted, renders := ctx.denotation(sym, ok)
			read := nameRead{query: queryQualified, name: spellSegments(performed.Segments, performed.Global)}
			ctx.noteNameRead(scope, read, denoted, renders)
		}
		if ok {
			sym = ctx.performedThrough(inv.step, sym)
		}
	case inv.chain != nil:
		// A `::>` target is written in the usage's head, so it resolves in the
		// scope enclosing the usage (as the document walk resolves it), not the
		// usage's own scope where a parameter the typed def declares, such as
		// the context parameter, would shadow the enclosing def's. A caller
		// already passing the enclosing scope needs no walk.
		chainScope := scope
		if owner := scope.Owner(); owner != nil && owner.Decl == inv.referrer {
			if parent := scope.Parent(); parent != nil {
				chainScope = parent
			}
		}
		sym, ok = ctx.resolveReferenceTarget(chainScope, inv.referrer, inv.chain)
	case inv.referrer != nil:
		sym, ok = ctx.resolveReferenceTarget(scope, inv.referrer, target)
	case inv.expr != nil:
		sel, err := ctx.selectInvocation(scope, inv.expr, semantics.PerformsAction)
		if err != nil {
			return nil, nil, err
		}
		switch {
		case sel.Ambiguous && sel.Undetermined:
			return nil, sel.Tied, nil
		case sel.Ambiguous:
			return nil, nil, ambiguousInvocationError(name, sel.Tied)
		}
		sym = sel.Called()
		ok = sym != nil
	default:
		if sym, ok = ctx.resolveQualified(scope, target); ok {
			sym = ctx.performedThrough(inv.step, sym)
		}
	}
	if !ok || sym == nil {
		return nil, nil, &UnresolvedActionError{Name: name}
	}
	if performed != nil && performed.Self || inv.referrer != nil && sym.Decl == inv.referrer {
		return nil, nil, &UnresolvedActionError{Name: name, Detail: "a perform statement cannot perform itself"}
	}
	if !ctx.model.semantics.Performable(semantics.PerformsAction, sym) {
		return nil, nil, fmt.Errorf("%w: %s is not an action (%v)", errNotABehavior, name, sym.Kind)
	}
	return sym, nil, nil
}

// redefiningAction is the action the types the invocation runs within have in place of
// the inherited sym a simple name wrote, by redefining it (KerML §7.3.4.5), the most
// specific where several do; else sym.
func (ctx *Context) redefiningAction(inv actionInvocation, sym *symbols.Symbol) *symbols.Symbol {
	if !inv.simplyNamed() {
		return sym
	}
	performable := func(member *symbols.Symbol) bool {
		return ctx.model.semantics.Performable(semantics.PerformsAction, member)
	}
	action := sym
	for _, typ := range inv.within {
		for b := typ; b != nil; b = enclosingBehavior(b) {
			redefiner := ctx.redefinerOfKind(b, sym, performable)
			if redefiner != nil && ctx.redefinesTransitively(redefiner, action) {
				action = redefiner
			}
		}
	}
	return action
}

// performedThrough is the action usage a typed step subsets when its performances are that
// usage's (subsettedBehavior) and the usage is of the type, else the type itself.
func (ctx *Context) performedThrough(step, typ *symbols.Symbol) *symbols.Symbol {
	through := ctx.subsettedBehavior(step)
	if through == nil || !ctx.model.semantics.Conforms(through, typ) {
		return typ
	}
	return through
}

// bindArgumentList binds an invocation's arguments, written, into inputs by the callee's
// parameter order (positional) or names (named); each is evaluated in ec, the caller's
// context, unless settling the callee already did. A parameter two arguments would bind
// is rejected rather than taking the later one.
func bindArgumentList(ec *EvalContext, inv actionInvocation, callee *symbols.Symbol, in []string, inputs map[string]Value, written []*writtenArgument) error {
	if len(inv.args) > len(in) {
		return fmt.Errorf(
			"%w: action %s takes %d input parameter(s), got %d argument(s)",
			errActionArity, inv.name(), len(in), len(inv.args),
		)
	}
	bound := make(map[string]bool, len(written))
	for i := range inv.args {
		value, err := written[i].eval(ec)
		if err != nil {
			return fmt.Errorf("eval argument %d of %s: %w", i+1, inv.name(), err)
		}
		switch {
		case in[i] == "":
			return fmt.Errorf(
				"%w: action %s takes no input for argument %d",
				errActionArity, inv.name(), i+1,
			)
		case bound[in[i]]:
			return fmt.Errorf(
				"%w: input parameter %q of %s is given more than one argument",
				errDuplicateArgument, in[i], inv.name(),
			)
		}
		inputs[in[i]] = value
		bound[in[i]] = true
	}

	names, unbound := ec.ctx.boundParameterNames(ec.scope, callee, inv.named)
	for i := range inv.named {
		name := names[i]
		if name == "" {
			return fmt.Errorf("unnamed argument in invocation of %s", inv.name())
		}
		if err := unbound[i]; err != nil {
			return err
		}
		if !slices.Contains(in, name) {
			return fmt.Errorf(
				"%w: action %s has no input parameter %q",
				errUnknownParameter, inv.name(), name,
			)
		}
		if bound[name] {
			return fmt.Errorf(
				"%w: input parameter %q of %s is given more than one argument",
				errDuplicateArgument, name, inv.name(),
			)
		}
		bound[name] = true
		value, err := written[len(inv.args)+i].eval(ec)
		if err != nil {
			return fmt.Errorf("eval argument %q of %s: %w", name, inv.name(), err)
		}
		inputs[name] = value
	}
	return nil
}

// actionParameter is one parameter an action declares.
type actionParameter struct {
	Name string
	// Direction is the parameter's declared direction, which decides whether the
	// caller writes it, reads it back, or both.
	Direction ast.FeatureDirection
	// IsReference marks a `ref` parameter, which binds an object reference; a
	// `::>` performance's performer supplies it, never a like-named feature of
	// the caller's frame.
	IsReference bool
	// Optional reports whether an invocation may bind no argument to the parameter: it
	// or a parameter it redefines gives a value, or its multiplicity admits none.
	Optional bool
	// IsResult marks the `return` parameter, what the action's value read yields.
	IsResult bool
	// Symbol is the parameter's declaration, from which its declared default
	// and type are read.
	Symbol *symbols.Symbol
}

// actionParametersOf returns an action's parameters in invocation order: its own, then
// the inherited ones none redefines (KerML 7.4.7.2) — the signature the type checker uses.
func (ctx *Context) actionParametersOf(sym *symbols.Symbol) []actionParameter {
	var params []actionParameter
	for _, param := range ctx.model.semantics.BehaviorParametersOf(sym) {
		if param.Symbol == nil || !param.Symbol.Named() {
			continue
		}
		params = append(params, actionParameter{
			Name:        param.Symbol.Name,
			Direction:   param.Direction,
			IsReference: isReferenceUsage(param.Symbol),
			Optional:    ctx.model.semantics.OptionalParameter(param.Symbol),
			IsResult:    param.IsResult,
			Symbol:      param.Symbol,
		})
	}
	return params
}

// performerSeedsRef reports whether the object a behavior runs on supplies an
// unbound ref input: only when the parameter declares no default of its own —
// which the binding resolves instead — and, when it declares a type, the
// performer conforms to it.
func (ctx *Context) performerSeedsRef(param actionParameter, performer *Instance) bool {
	return param.Symbol == nil || ctx.performerSeedsRefParam(param.Symbol, performer)
}

// performerSuppliesRef reports whether a `::>` performance fills a `ref` input
// without the caller's like-named binding: the performer seeds it, or a
// declared default — such as the usage's `in ref :>> context = this` — resolves
// once it runs on the performer. A ref neither supplies keeps the caller's.
func (ctx *Context) performerSuppliesRef(param actionParameter, performer *Instance) bool {
	if param.Symbol != nil {
		if value, _ := ctx.model.semantics.ParameterDefault(param.Symbol); value != nil {
			return true
		}
	}
	return ctx.performerSeedsRef(param, performer)
}

// performerSeedsRefParam is performerSeedsRef on the parameter's own symbol.
func (ctx *Context) performerSeedsRefParam(param *symbols.Symbol, performer *Instance) bool {
	if value, _ := ctx.model.semantics.ParameterDefault(param); value != nil {
		return false
	}
	if typ := ctx.extractType(param); typ != nil && !ctx.instanceConforms(performer, typ) {
		return false
	}
	return true
}

// actionInputNames is the action's `in` and `inout` parameter names in
// declaration order — the parameters an invocation's arguments bind.
func (ctx *Context) actionInputNames(sym *symbols.Symbol) []string {
	in, _ := parameterNames(ctx.actionParametersOf(sym))
	return in
}

// NamedInput is one named argument of an action invocation: the parameter name
// as written and its value, given in the order the invocation wrote them.
type NamedInput struct {
	Name  string
	Value Value
}

// ActionInputs is the inputs an invocation of sym binds, as bindArgumentList
// binds them: the positional arguments to the first `in` parameters in
// declaration order, then the named ones in their order — each written name
// resolved through BoundParameter as an invocation's is. More positional
// arguments than parameters is errActionArity, a name no `in` parameter carries
// is errUnknownParameter, and one already bound is errDuplicateArgument.
func (ctx *Context) ActionInputs(scope *symbols.Scope, sym *symbols.Symbol, positional []Value, named []NamedInput) (map[string]Value, error) {
	names := ctx.actionInputNames(sym)
	if len(positional) > len(names) {
		return nil, fmt.Errorf("%w: action %s takes %d input parameter(s), got %d argument(s)",
			errActionArity, SymbolText(sym), len(names), len(positional))
	}
	inputs := make(map[string]Value, len(names))
	bound := make(map[string]bool, len(names))
	for i, value := range positional {
		inputs[names[i]] = value
		bound[names[i]] = true
	}
	for _, arg := range named {
		name := arg.Name
		if ctx.model.semantics != nil {
			qn := &ast.QualifiedName{}
			qn.SetSingleton(ast.NameSegment{Text: arg.Name})
			if resolved, ok := ctx.model.semantics.BoundParameter(scope, sym, qn); ok {
				name = resolved
			}
		}
		if !slices.Contains(names, name) {
			return nil, fmt.Errorf("%w: action %s has no input parameter %q",
				errUnknownParameter, SymbolText(sym), name)
		}
		if bound[name] {
			return nil, fmt.Errorf("%w: input parameter %q of %s is given more than one argument",
				errDuplicateArgument, name, SymbolText(sym))
		}
		bound[name] = true
		inputs[name] = arg.Value
	}
	return inputs, nil
}

// parameterNames splits parameters into those the caller writes and reads back.
func parameterNames(params []actionParameter) (in, out []string) {
	for _, param := range params {
		switch param.Direction {
		case ast.DirIn:
			in = append(in, param.Name)
		case ast.DirOut:
			out = append(out, param.Name)
		case ast.DirInOut:
			in = append(in, param.Name)
			out = append(out, param.Name)
		}
	}
	return in, out
}
