package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A calc computes as many values as it declares output features, but an
// invocation of it yields exactly one result (KerML 7.4.9). Several outputs are
// therefore read from a calc usage rather than from an invocation: the usage's
// body runs once and each `out` feature is a value readable by name.
//
//	calc def Two { in n; out a = n + 1; out b = n * 2; }
//	calc c : Two { in n = 5; }
//	attribute z = c.b;   // 10
//
// This file evaluates such a usage: its inputs bind from its own member values
// and the defaults along its specialization chain, its computation runs through
// the same lowered statement engine an invocation uses, and its outputs are
// evaluated on demand against the environment that computation left behind.

// declaredOutput is an output of a loaded calc with the declaration, closest to
// the invoked calc, its value answers to.
type declaredOutput struct {
	program.CalcOutput
	Decl calcMemberDecl
}

// declaredOutput is the output at position i of Outputs with its declaration.
func (shape *loadedCalc) declaredOutput(i int) declaredOutput {
	return declaredOutput{CalcOutput: shape.Outputs[i], Decl: shape.outputDecls[i]}
}

// output finds the output feature of that name.
func (shape *loadedCalc) output(name string) (declaredOutput, bool) {
	if name == "" {
		return declaredOutput{}, false
	}
	name = program.Canonical(shape.Aliases, name)
	for i := range shape.Outputs {
		if shape.Outputs[i].Name == name {
			return shape.declaredOutput(i), true
		}
	}
	if name == program.ResultOutputName {
		return shape.anonymousResult()
	}
	return declaredOutput{}, false
}

// anonymousResult is the unnamed result a `return`, a trailing result expression
// or a body returning a value produces, which reads under the name `result`.
func (shape *loadedCalc) anonymousResult() (declaredOutput, bool) {
	for i := range shape.Outputs {
		if out := &shape.Outputs[i]; out.IsResult && out.Name == "" {
			return declaredOutput{
				CalcOutput: program.CalcOutput{Name: program.ResultOutputName, Value: out.Value, Owner: out.Owner, IsResult: true},
				Decl:       shape.outputDecls[i],
			}, true
		}
	}
	if shape.Result != 0 {
		return declaredOutput{CalcOutput: program.CalcOutput{Name: program.ResultOutputName, Value: shape.Result, Owner: shape.Sym, IsResult: true}}, true
	}
	if shape.ResultOutput() == nil && shape.StepsReturn {
		// The body's `return` binds the result, so the run holds it and nothing evaluates it.
		return declaredOutput{CalcOutput: program.CalcOutput{Name: program.ResultOutputName, Owner: shape.BodyOwner, IsResult: true}}, true
	}
	return declaredOutput{}, false
}

// returnsResult reports a calc usage whose value is the unnamed result it
// returns, so naming the usage itself reads that result.
func (ctx *Context) returnsResult(sym *symbols.Symbol) bool {
	shape, err := ctx.calcShapeOf(sym)
	if err != nil {
		return false
	}
	for _, out := range shape.Outputs {
		if out.Name == program.ResultOutputName {
			return false
		}
	}
	_, anonymous := shape.anonymousResult()
	return anonymous
}

// memberName is the name a run of the calc binds the resolved member sym under: a
// parameter, output or local its chain declares, a feature one of those redefines
// (`VerificationCase::subj` as the case's subject), or an inherited result parameter
// (`Case::result`) as the result the calc designates.
func (shape *loadedCalc) memberName(ctx *Context, sym *symbols.Symbol) (string, bool) {
	if shape.members == nil {
		shape.members = ctx.calcMemberNames(shape)
	}
	if name, ok := shape.members[sym]; ok {
		return name, true
	}
	if usage, ok := sym.Decl.(*ast.Usage); ok && usage.IsResult && ctx.libraryDeclared(sym) {
		if out := shape.ResultOutput(); out != nil && out.Name != "" {
			return out.Name, true
		}
		if _, ok := shape.anonymousResult(); ok {
			return program.ResultOutputName, true
		}
	}
	return "", false
}

// qualifiedBy reports whether a name qualified by qualifier (`MassCase::result`,
// `Cases::Case::result`) denotes this calc's run: the calc itself or one it specializes.
func (shape *loadedCalc) qualifiedBy(ctx *Context, qualifier *symbols.Symbol) bool {
	return ctx.isOrSpecializes(shape.Sym, qualifier)
}

// isOrSpecializes reports sym being general, or inheriting its members from it.
func (ctx *Context) isOrSpecializes(sym, general *symbols.Symbol) bool {
	if sym == nil || general == nil {
		return false
	}
	if sym == general {
		return true
	}
	for _, source := range ctx.model.semantics.MemberSources(sym) {
		if source == general {
			return true
		}
	}
	return false
}

// calcMemberNames indexes the named members declared along shape's chain, and the features
// they redefine (KerML §7.3.4.5, one feature), by the name the run binds each under.
func (ctx *Context) calcMemberNames(shape *loadedCalc) map[*symbols.Symbol]string {
	members := make(map[*symbols.Symbol]string)
	redefined := make(map[*symbols.Symbol]string)
	for _, link := range shape.Chain {
		for _, member := range lower.UnwrappedDeclMembers(link.Decl) {
			var name string
			if subject, ok := lower.SubjectDeclaration(member); ok {
				name = subject.Name
			} else if usage, ok := member.(*ast.Usage); ok {
				name, _ = ast.EffectiveName(usage)
			}
			sym := memberSymbol(DeclScope(link), member)
			if name == "" || sym == nil {
				continue
			}
			name = program.Canonical(shape.Aliases, name)
			members[sym] = name
			for _, feature := range ctx.redefinedFeatures(sym, shape.Sym) {
				redefined[feature] = name
			}
		}
	}
	for feature, name := range redefined {
		if _, declared := members[feature]; !declared {
			members[feature] = name
		}
	}
	// An input answers to the name of the parameter its declaration lowered into, which for
	// one redeclared under another name beside a like-named input of an unrelated general is not its own.
	for _, param := range shape.Params {
		for _, declared := range param.Declarations {
			members[declared.Feature] = param.Name
		}
	}
	return members
}

// resultSegments is the member path reading the unnamed result of a usage.
var resultSegments = []ast.NameSegment{{Text: program.ResultOutputName}}

// declaresUsage reports whether the calc's body declares a calc or analysis
// usage named name among its own members, which a read from outside may name.
func (shape *loadedCalc) declaresUsage(name string) bool {
	for _, stmt := range shape.Body {
		if decl, ok := stmt.(lower.DeclareUsage); ok && decl.Name == name {
			return true
		}
	}
	return false
}

// declaresLocal reports whether the calc's body declares a feature of that name.
func (shape *loadedCalc) declaresLocal(name string) bool {
	for _, stmt := range shape.Body {
		if decl, ok := stmt.(lower.Declare); ok && decl.Name == name {
			return true
		}
	}
	return false
}

// memberNames lists the features a usage of the calc has: its parameters, the
// features its body declares and its outputs, in that order.
func (shape *loadedCalc) memberNames() string {
	var names []string
	for _, param := range shape.Params {
		names = append(names, param.Name)
	}
	for _, stmt := range shape.Body {
		if decl, ok := stmt.(lower.Declare); ok && decl.Name != "" {
			names = append(names, decl.Name)
		}
	}
	for _, out := range shape.Outputs {
		switch {
		case out.Name != "":
			names = append(names, out.Name)
		case out.IsResult:
			names = append(names, shape.resultName())
		}
	}
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// designatedOutput returns the output feature an invocation of the calc yields
// as its result: the one declared with `return`, or, failing that, the only
// output the calc binds a value to. A calc binding several of them designates
// none, so its values are read from a calc usage's output features instead of
// being narrowed to whichever output comes first.
func (shape *loadedCalc) designatedOutput() (declaredOutput, error) {
	if shape.Result != 0 {
		// The bound value is the declared result's, so it answers to that declaration.
		out := declaredOutput{CalcOutput: program.CalcOutput{Name: program.ResultOutputName, Value: shape.Result, Owner: shape.Sym, IsResult: true}}
		if at := shape.ResultOutputIndex(); at >= 0 {
			out.Decl = shape.outputDecls[at]
		}
		return out, nil
	}
	var valued []declaredOutput
	for i := range shape.Outputs {
		out := &shape.Outputs[i]
		if out.IsResult {
			if out.Value == 0 {
				break
			}
			return shape.declaredOutput(i), nil
		}
		// An output the body assigns is computed as much as one a declaration binds,
		// so it is a candidate result of an invocation just the same.
		if out.Value != 0 || shape.BodyOutputs[out.Name] {
			valued = append(valued, shape.declaredOutput(i))
		}
	}

	switch len(valued) {
	case 0:
		// The calc computed nothing to hand back: a body that fell off its end,
		// or outputs none of which states a value, so the result has no value.
		return declaredOutput{}, fmt.Errorf("%w: %s ended without a return", ErrNoValue, shape.Label)
	case 1:
		return valued[0], nil
	default:
		names := make([]string, 0, len(valued))
		for _, out := range valued {
			names = append(names, out.Name)
		}
		return declaredOutput{}, fmt.Errorf(
			"%w: %s computes %d output features (%s) and designates no result; read them from a usage instead: %s",
			errAmbiguousResult, shape.Label, len(valued), strings.Join(names, ", "), shape.UsageSpelling(valued[0].Name),
		)
	}
}

// calcUsageKey identifies one evaluation of one calc usage within an activation:
// the usage and the object whose state it reads. The bound input values are not
// part of it, so a read after an assignment to a feature an input names cannot
// key a second evaluation and observe a different binding.
type calcUsageKey struct {
	sym      *symbols.Symbol
	instance int64
}

// calcRun is one evaluation of a calc: the environment its computation left
// behind and the outputs read from it so far. The computation runs once, when
// the run is created, so reading several outputs of a calc usage does not run
// its body again.
type calcRun struct {
	shape *loadedCalc
	scope *symbols.Scope // scope of whoever reads the usage, for a calc that owns none
	self  *Instance      // object the usage is a feature of, nil when unbound
	env   frame
	// outer is the environment of the evaluation reading the usage, for a usage
	// nested in a calc: the bindings the usage itself declares are written there.
	outer  *EvalContext
	result Value
	// returned reports whether the computation returned a value, which a calc
	// whose outputs are all features does not.
	returned bool
	outputs  map[string]Value
	// computing holds the outputs whose bindings are being evaluated, so an
	// output written in terms of itself is reported as a cycle rather than
	// evaluated until the step budget runs out.
	computing map[string]bool
	// onStack reports whether this evaluation already holds a nesting feature value, so
	// the outputs of it that name each other do not count a level apiece.
	onStack bool
	// activation is the execution this run is, so a usage its outputs read is
	// evaluated once for the whole run rather than once per output.
	activation int64
	// bodyFrames are the root statement locals left by the run, which output
	// bindings read after its statements have completed.
	bodyFrames []frame
	// perf is the case's performance, whose steps an output binding reads by name
	// (`step.pin`); nil for a calc, which performs none.
	perf *actionFrame
	// boundInputs are the values the run's input parameters were bound to.
	boundInputs []InputBinding
	// unsupplied names the parameters nothing bound: a read of one is undetermined,
	// whatever the body ran with (SysML v2 §7.17.2: the caller binds a parameter).
	unsupplied map[string]bool
	// open names the required input nothing supplied, which the usage computes
	// nothing without: its body did not run, and its outputs read undetermined.
	open string
	// occurrence is the performance instance a definition invocation's `this`
	// denotes, shared with the invocation so its output bindings see the one
	// made there; nil for a usage, which materializes none.
	occurrence *calcOccurrence
}

// lookup searches the calc's body frames before its enclosing evaluation frame.
func (run *calcRun) lookup(name string) (Value, bool) {
	for i := len(run.bodyFrames) - 1; i >= 0; i-- {
		if value, ok := run.bodyFrames[i].lookup(name); ok {
			return value, true
		}
	}
	return run.env.lookup(name)
}

// boundInputs are the values each non-subject input parameter of shape was
// bound to in env, in declaration order.
func boundInputs(shape *loadedCalc, env frame) []InputBinding {
	var inputs []InputBinding
	for i := range shape.Params {
		param := &shape.Params[i]
		if param.IsSubject || param.IsActor {
			continue
		}
		if value, ok := env.lookup(param.Name); ok {
			inputs = append(inputs, InputBinding{Name: param.Name, Value: value})
		}
	}
	return inputs
}

// inputs are the values the run's input parameters were bound to.
func (run *calcRun) inputs() []InputBinding {
	return run.boundInputs
}

// newCalcRun holds the environment one evaluation of a calc computed.
func newCalcRun(shape *loadedCalc, scope *symbols.Scope, self *Instance, env frame) *calcRun {
	return &calcRun{
		shape:     shape,
		scope:     scope,
		self:      self,
		env:       env,
		outputs:   make(map[string]Value),
		computing: make(map[string]bool),
	}
}

// detached is this evaluation over storage of its own, for a body that outlives
// the invocation whose frame it ran in; its outputs stay memoized in common.
func (run *calcRun) detached() *calcRun {
	if run == nil {
		return nil
	}
	out := *run
	out.env = run.env.snapshot()
	out.bodyFrames = snapshotFrames(run.bodyFrames)
	if run.outer != nil {
		out.outer = run.outer.closure()
	}
	out.onStack = false
	return &out
}

// CalcOutputValue is the value one output feature of a calc usage took, in the
// order the calc declares its outputs.
type CalcOutputValue struct {
	Name  string
	Value Value
}

// calcUsageOutput evaluates a calc usage and returns the value of one of its
// output features. The usage's inputs bind from its own member values, falling
// back to the defaults declared along its specialization chain; self, when
// non-null, is the object the usage is a feature of, whose feature values the inputs may
// name. Reading several outputs of the same usage runs its body once.
func (ctx *Context) calcUsageOutput(sym *symbols.Symbol, name string, scope *symbols.Scope, self *Instance) (Value, error) {
	defer ctx.beginRun()()

	run, err := ctx.calcUsageRun(NewEvalContextIn(ctx, scope, self), sym)
	if err != nil {
		return Value{}, err
	}
	return run.output(ctx, name)
}

// CalcUsageOutputs evaluates a calc usage and returns the value of every output
// feature it declares, in declaration order, from one run of its body.
func (ctx *Context) CalcUsageOutputs(sym *symbols.Symbol, scope *symbols.Scope, self *Instance) ([]CalcOutputValue, error) {
	defer ctx.beginRun()()

	run, err := ctx.calcUsageRun(NewEvalContextIn(ctx, scope, self), sym)
	if err != nil {
		return nil, err
	}
	values := make([]CalcOutputValue, 0, len(run.shape.Outputs))
	for _, out := range run.shape.Outputs {
		if out.Name == "" {
			continue
		}
		value, err := run.output(ctx, out.Name)
		if err != nil {
			return nil, err
		}
		values = append(values, CalcOutputValue{Name: out.Name, Value: value})
	}
	return values, nil
}

// calcUsageRun returns the evaluation of a calc usage that the values read from
// it come from, running its body the first time it is needed. reader is the
// evaluation reading the usage, whose environment the usage's own input
// bindings are evaluated in. The run is memoized per usage, object and reading
// activation, so every output read of one usage within one activation answers
// from one execution of its body, while another activation gets its own.
func (ctx *Context) calcUsageRun(reader *EvalContext, sym *symbols.Symbol) (*calcRun, error) {
	start, run, err := ctx.beginCalcUsage(reader, sym)
	if err != nil || run != nil {
		return run, err
	}
	return ctx.finishCalcUsageRun(start)
}

// finishCalcUsageRun runs the begun usage's body to its end, refusing a wait the
// body would pause on while its outputs are read.
func (ctx *Context) finishCalcUsageRun(start *calcUsageStart) (*calcRun, error) {
	restore := ctx.readBoundary()
	run, err := ctx.finishCalcUsage(start)
	restore()
	if paused(err) && ctx.body.paused.onWait {
		return nil, ctx.caseReadWaits(start)
	}
	return run, err
}

// caseReadWaits refuses the wait a case's body paused the body on the stack for
// while an expression read the case's outputs: the read takes the case whole.
func (ctx *Context) caseReadWaits(start *calcUsageStart) error {
	wait := ctx.body.paused.wait
	ctx.body.paused = bodyPause{}
	what := "the clock"
	if wait.onMessage {
		what = "a message"
	}
	err := fmt.Errorf("%w: %s waits for %s (%s) while its outputs are read, which only a case performed as a step may",
		errCaseReadWaits, start.shape.Label, what, wait.exec.describeWaits(wait.perf))
	if start.ec.trace != nil {
		start.ec.trace.recordCalculationExitError(start.shape.Kind, start.shape.Name, err)
	}
	return calcFrame(start.shape.Kind, start.shape.Name, err)
}

// calcUsageStart is an evaluation of a calc usage under way: its inputs bound and
// its body about to run, or paused part-way for a wait, as a case's steps may.
type calcUsageStart struct {
	shape              *loadedCalc
	key                calcUsageKey
	ec, nested, reader *EvalContext
	env                frame
	host               *calcStmtHost
	engine             *stmtEngine
	// occurrence is the box the run and host share with `this`: the occurrence
	// the usage itself is, materialized on the first read of it.
	occurrence *calcOccurrence
	// deferResults leaves the results ending the steps unrun, for a Monte Carlo to
	// evaluate over its sample once the run's observation is in.
	deferResults bool
	// unsupplied names the parameters no argument and no default bound.
	unsupplied map[string]bool
	// inputs are the values each input parameter was bound to, captured before the
	// body runs so a body's assignments cannot rewrite what it was given.
	inputs []InputBinding
}

// beginCalcUsage binds the usage's inputs and makes ready to run its body; the
// run is answered instead, with no start, where this activation evaluated the
// usage already.
func (ctx *Context) beginCalcUsage(reader *EvalContext, sym *symbols.Symbol) (*calcUsageStart, *calcRun, error) {
	return ctx.beginCalcUsageWith(reader, sym, ctx.calcShapeOf)
}

// calcUsageMembersRun is calcUsageRun for a read of the usage's members: a usage
// computing no result still performs, and its other features hold values.
func (ctx *Context) calcUsageMembersRun(reader *EvalContext, sym *symbols.Symbol) (*calcRun, error) {
	start, run, err := ctx.beginCalcUsageWith(reader, sym, ctx.calcInterfaceOf)
	if err != nil || run != nil {
		return run, err
	}
	return ctx.finishCalcUsageRun(start)
}

func (ctx *Context) beginCalcUsageWith(reader *EvalContext, sym *symbols.Symbol, shapeOf func(*symbols.Symbol) (*loadedCalc, error)) (*calcUsageStart, *calcRun, error) {
	if !lower.IsCalcUsageSymbol(sym) {
		return nil, nil, fmt.Errorf(
			"%w: %s does not evaluate output features", errNotACalcUsage, ctx.QualifiedName(sym),
		)
	}
	if err := ctx.checkCalcTyping(sym); err != nil {
		return nil, nil, err
	}
	shape, err := shapeOf(sym)
	if err != nil {
		return nil, nil, err
	}

	// The evaluation is looked up before the inputs are bound, so a usage already
	// evaluated in this activation is not re-bound: its outputs all answer from
	// the binding its first read established.
	key := calcUsageKey{sym: sym}
	if reader.self != nil {
		key.instance = reader.self.ID
	}
	// A binding of the usage that reads the usage itself reads this same evaluation.
	if run := reader.calcRun; run != nil && run.shape.reads(sym) {
		return nil, run, nil
	}
	if run, ok := ctx.run.calcUsageRuns[reader.activation][key]; ok {
		if ctx.trace != nil {
			ctx.trace.recordCalcUsageReuse(shape.Kind, shape.Name)
		}
		return nil, run, nil
	}

	start, err := ctx.startCalcUsage(shape, key, reader, calcArgs{})
	if err != nil {
		return nil, nil, err
	}
	return start, nil, nil
}

// startCalcUsage binds the usage's inputs from args and makes its body ready to run.
func (ctx *Context) startCalcUsage(shape *loadedCalc, key calcUsageKey, reader *EvalContext, args calcArgs) (*calcUsageStart, error) {
	leave, err := ctx.enterCalcUsageRun(shape, key)
	if err != nil {
		return nil, err
	}
	defer leave()
	start := &calcUsageStart{shape: shape, key: key, reader: reader}
	// `this` in the usage's bindings denotes the occurrence the usage itself is,
	// made on the first read of it as every other usage's occurrence is. A
	// definition's `this` denotes the occurrence the run itself is — one per run,
	// seeded with the parameters bound so far, ending with it — not the object
	// occurrenceOf caches under the symbol, which every run would share.
	start.occurrence = &calcOccurrence{}
	if shape.Sym.Kind.IsBehaviorDef() {
		start.occurrence.materialize = func() (*Instance, error) { return ctx.definitionRunOccurrence(start) }
	} else {
		start.occurrence.materialize = func() (*Instance, error) { return ctx.usageRunOccurrence(start) }
	}
	start.ec, start.nested, start.env, start.unsupplied, err = ctx.bindCalcUsage(shape, reader, args, start.occurrence)
	if err != nil {
		// A definition run that fails to bind never runs, so its occurrence —
		// materialized already if an earlier parameter read `this` — ends with
		// it; a usage's symbol-cached object is no run's to end.
		if shape.Sym.Kind.IsBehaviorDef() && start.occurrence.inst != nil {
			start.occurrence.ended = true
			ctx.endPerformanceLife(start.occurrence.inst)
		}
		return nil, err
	}
	start.inputs = boundInputs(shape, start.env)
	start.host = &calcStmtHost{ctx: ctx, shape: shape, self: reader.self, occ: start.occurrence}
	// A usage nested in a behavior body computes over that body's bindings, as
	// an invocation of it does.
	var enclosing []frame
	if start.nested != nil {
		enclosing = ctx.bodyEnclosing(shape, start.nested.enclosingRun(shape))
	}
	start.engine = newStmtEngineIn(ctx, start.host, start.env, enclosing)
	if shape.hosted && start.nested != nil {
		start.engine.features = ctx.bodyHosting(shape, start.nested.hostFeatures(enclosingBehavior(shape.Sym)))
	}
	if shape.restated {
		start.engine.env.restating = reader.statingSite()
	}
	start.engine.exprs = &shape.Exprs
	start.host.attachPerformances(start.engine)
	return start, nil
}

// definitionRunOccurrence is the occurrence a definition's run itself is, made on
// the first read of `this` and seeded with the parameters bound so far.
func (ctx *Context) definitionRunOccurrence(start *calcUsageStart) (*Instance, error) {
	if start.occurrence.inst != nil {
		return start.occurrence.inst, nil
	}
	shape := start.shape
	inst, err := ctx.materialize(shape.Sym, 0, nil, "")
	if err != nil {
		return nil, err
	}
	for i, name := range shape.ParamNames {
		if shape.Params[i].Unnamed {
			continue
		}
		if value, held := start.occurrence.params.lookup(name); held {
			if err := inst.BindFeatureValue(ctx, name, value); err != nil {
				return nil, fmt.Errorf("%w: seed %s of object #%d: %w",
					errActionPerformanceOccurrence, name, inst.ID, err)
			}
		}
	}
	activation := start.reader.activation
	if start.engine != nil {
		activation = start.engine.activation
	}
	ctx.beginPerformanceLife(inst, activation)
	start.occurrence.inst = inst
	return inst, nil
}

// usageRunOccurrence is the occurrence the usage itself is, made on the first
// read of `this` as every other usage's occurrence is.
func (ctx *Context) usageRunOccurrence(start *calcUsageStart) (*Instance, error) {
	if start.occurrence.inst != nil {
		return start.occurrence.inst, nil
	}
	var inst *Instance
	var err error
	if start.reader.self != nil {
		inst, err = ctx.usageOccurrenceOf(start.key, start.reader.self)
	} else {
		inst, err = ctx.occurrenceOf(start.key.sym)
	}
	if err != nil {
		return nil, err
	}
	start.occurrence.inst = inst
	return inst, nil
}

// enterCalcUsageRun spends the calc depth on the usage and marks it running for the
// call under way (binding its inputs, or running its body until it ends or pauses).
func (ctx *Context) enterCalcUsageRun(shape *loadedCalc, key calcUsageKey) (leave func(), err error) {
	if err := ctx.enterCalc(shape.Name); err != nil {
		return nil, err
	}
	leaveUsage, err := ctx.enterCalcUsage(shape, key)
	if err != nil {
		ctx.leaveCalc()
		return nil, err
	}
	return func() {
		leaveUsage()
		ctx.leaveCalc()
	}, nil
}

// finishCalcUsage runs the started usage's body to its end and records the run for
// this activation; a body that pauses for a wait answers the pause, to be
// finished again once the wait is over.
func (ctx *Context) finishCalcUsage(start *calcUsageStart) (*calcRun, error) {
	run, err := ctx.runCalcUsage(start)
	if err != nil {
		return nil, err
	}
	runs, ok := ctx.run.calcUsageRuns[start.reader.activation]
	if !ok {
		runs = make(map[calcUsageKey]*calcRun)
		if ctx.run.calcUsageRuns == nil {
			ctx.run.calcUsageRuns = make(map[int64]map[calcUsageKey]*calcRun)
		}
		ctx.run.calcUsageRuns[start.reader.activation] = runs
	}
	runs[start.key] = run
	return run, nil
}

// enterCalcUsage marks the usage's body as running until leave is called; a usage
// read while its own body runs would run itself without end, so that is an error.
func (ctx *Context) enterCalcUsage(shape *loadedCalc, key calcUsageKey) (leave func(), err error) {
	if running := ctx.calcUsageRunning[key]; running != nil && running.reads(shape.Sym) {
		return nil, fmt.Errorf("%w: %s reads itself while its body runs", errCalcUsageRecursion, shape.Label)
	}
	ctx.calcUsageRunning[key] = shape
	return func() { delete(ctx.calcUsageRunning, key) }, nil
}

// reads reports whether sym, read from within the body of the usage this is the
// shape of, is that usage itself rather than a same-named usage its body declares
// (a `calc next : Down` inside Down, read while a `next` runs, is the next level down).
func (shape *loadedCalc) reads(sym *symbols.Symbol) bool {
	return shape.Sym == sym && sym.OwnerScope != shape.BodyScope()
}

// bodyUsageSymbol resolves the usage a body-local declaration declares, in the
// scope the declaration was written in.
func (ctx *Context) bodyUsageSymbol(stmt lower.DeclareUsage) (*symbols.Symbol, error) {
	if ctx.model.resolver == nil {
		return nil, fmt.Errorf("%w: calc usage %s needs a resolved model", errNotACalcUsage, stmt.Name)
	}
	sym, ok := ctx.lookupName(stmt.Scope, stmt.Name)
	if !ok || !lower.IsCalcUsageSymbol(sym) {
		return nil, fmt.Errorf(
			"%w: calc usage %s is declared in this body but is not resolved to one",
			errNotACalcUsage, stmt.Name,
		)
	}
	if err := ctx.checkCalcTyping(sym); err != nil {
		return nil, err
	}
	return sym, nil
}

// forgetCalcUsage drops the evaluation of one calc usage an activation holds, so
// the next read of it in that activation evaluates its body again.
func (ctx *Context) forgetCalcUsage(activation int64, sym *symbols.Symbol) {
	runs, ok := ctx.run.calcUsageRuns[activation]
	if !ok {
		return
	}
	for key, run := range runs {
		if key.sym == sym {
			ctx.endActivation(run.activation)
			delete(runs, key)
		}
	}
}

// bindCalcUsage binds a calc usage's inputs from args and its own declarations,
// answering with the environment the usage's body runs in, the environment
// reading it (null unless it is nested in a calc), and the bindings themselves.
func (ctx *Context) bindCalcUsage(shape *loadedCalc, reader *EvalContext, args calcArgs, occurrence *calcOccurrence) (*EvalContext, *EvalContext, frame, map[string]bool, error) {
	ec := NewEvalContextIn(ctx, ctx.calcScope(shape.BodyOwner, shape.Sym, reader.scope), reader.self)
	if ec.trace != nil {
		ec.trace.recordCalculationEnter(shape.Kind, shape.Name)
	}
	// A parameter default written `this` reads the run's own occurrence, made on
	// that first read, as an invoked def's does; the run's bindings then mirror
	// into it through bindCalcParameters.
	if occurrence != nil {
		ec.occurrence, ec.thisOccurrence = occurrence.inst, occurrence.thisOccurrence()
	}

	env := frame{vars: make(map[string]Value, len(shape.Params)), aliases: shape.Aliases, owner: shape, run: ctx.newRun()}
	env.write = calcFeatureWriter(ctx, shape, occurrence)
	ec.pushFrame(env)
	if occurrence != nil {
		// The frame's vars are shared, so a `this` materializing mid-binding
		// seeds the inputs already bound — env is not the run's until returned.
		occurrence.params = env
	}

	// A usage declared in a behavior's body is written in that body, so its own
	// bindings see the values the evaluation reading it holds, and none of the
	// inputs being bound here, so every input resolves names in the enclosing
	// environment alike.
	var nested *EvalContext
	if writtenInBody(shape.Sym) {
		nested = reader.writtenEnv(ctx.calcScope(shape.Sym, shape.Sym, reader.scope), shape.Sym)
	}

	// Read as a feature, a usage passes no arguments: every input binds from the value
	// the usage or its definition declares, and one declaring none is left unsupplied.
	unsupplied := shape.unsuppliedParameters(args)
	var open map[string]bool
	if shape.readsOpen(nested, args) {
		open = unsupplied
	}
	if err := ctx.bindCalcParameters(shape, ec, args, reader.scope, env, calcBindingSite{nested: nested, occurrence: occurrence, open: open}); err != nil {
		if ec.trace != nil {
			ec.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
		}
		return nil, nil, frame{}, nil, err
	}
	return ec, nested, env, unsupplied, nil
}

// enclosedByBehaviorBody reports whether sym is declared in the body of a behavior
// that holds running values — a calc, an action or a state machine, among its
// members or in a body-local block of it, which declares no owner of its own —
// rather than in a part or a package, whose members hold no running values.
func enclosedByBehaviorBody(sym *symbols.Symbol) bool {
	return holdsRunningValues(enclosingBehavior(sym))
}

// writtenInBody reports whether sym is declared in a body whose evaluation holds the
// values sym's own bindings read: a behavior holding running values, or a constraint.
func writtenInBody(sym *symbols.Symbol) bool {
	return enclosedByBehaviorBody(sym) || isConstraintSymbol(enclosingBehavior(sym))
}

// holdsRunningValues reports a behavior whose runs bind values: a calc, an action
// or a state machine.
func holdsRunningValues(sym *symbols.Symbol) bool {
	return isCalcSymbol(sym) || isActionSymbol(sym) || isStateSymbol(sym)
}

// bodyEnclosing is the part of enclosing, the bindings of the behavior body the
// calc is declared in, shape's body reads.
func (ctx *Context) bodyEnclosing(shape *loadedCalc, enclosing []frame) []frame {
	return ctx.writtenFrames(shape, shape.BodyOwner, ctx.calcScope(shape.BodyOwner, shape.Sym, nil), enclosing)
}

// writtenFrames is what a body or default of shape written in owner, in scope, reads of
// enclosing: nothing when owner is declared elsewhere, else the names it denotes there.
func (ctx *Context) writtenFrames(shape *loadedCalc, owner *symbols.Symbol, scope *symbols.Scope, enclosing []frame) []frame {
	if len(enclosing) == 0 || !ctx.writtenAround(shape, owner) {
		return nil
	}
	if owner == shape.Sym && owner.OwnerScope != nil {
		// What the usage itself binds names what is around it: `in n = n` the outer n.
		scope = owner.OwnerScope
	}
	if scope == nil || lexicalRuns(enclosing, scope) {
		return enclosing
	}
	read := slices.Clone(enclosing)
	for i := range read {
		read[i] = viewOf(read[i], ctx.namedWhereWritten(read[i], scope, shape.Sym, nil))
	}
	return read
}

// namedWhereWritten is the names of f an expression written in scope, within stating,
// reads: keep, and those denoting there a feature of a behavior stating is nested in.
func (ctx *Context) namedWhereWritten(f frame, scope *symbols.Scope, stating *symbols.Symbol, keep map[string]bool) map[string]bool {
	visible := f.visibleNames()
	for name := range visible {
		if !keep[name] && !ctx.boundAround(f, scope, name, stating) {
			delete(visible, name)
		}
	}
	return visible
}

// lexicalRuns reports whether every run frames hold is of a behavior scope is written
// in, whose features are then the ones the names written in scope denote.
func lexicalRuns(frames []frame, scope *symbols.Scope) bool {
	lexical := func(run *symbols.Symbol) bool {
		for behavior := scopeBehavior(scope); behavior != nil; behavior = enclosingBehavior(behavior) {
			if behavior == run {
				return true
			}
		}
		return false
	}
	for _, f := range frames {
		if run := f.running(); run != nil && !lexical(run) {
			return false
		}
		for _, run := range f.merged {
			if !lexical(run) {
				return false
			}
		}
	}
	return true
}

// bodyHosting is the part of hosting, the features of the constraint the calc is
// declared in, shape's body reads, chosen as bodyEnclosing chooses the bindings.
func (ctx *Context) bodyHosting(shape *loadedCalc, hosting map[string]scopedExpr) map[string]scopedExpr {
	if len(hosting) == 0 || !ctx.writtenAround(shape, shape.BodyOwner) {
		return nil
	}
	scope := ctx.calcScope(shape.BodyOwner, shape.Sym, nil)
	if scope == nil {
		return hosting
	}
	read := make(map[string]scopedExpr, len(hosting))
	for name, feature := range hosting {
		if ctx.statedAround(scope, name, shape.Sym) != nil {
			read[name] = feature
		}
	}
	return read
}

// writtenAround reports whether owner, the calc a body or a parameter default of shape
// is written in, is declared in a behavior shape is declared in or in one that behavior
// specializes, whose values what is written there then reads.
func (ctx *Context) writtenAround(shape *loadedCalc, owner *symbols.Symbol) bool {
	// A part or a package around a calc is no run: its features are read as declared.
	bindsValues := func(sym *symbols.Symbol) bool { return holdsRunningValues(sym) || isConstraintSymbol(sym) }
	for written := enclosingBehavior(owner); bindsValues(written); written = enclosingBehavior(written) {
		for around := enclosingBehavior(shape.Sym); bindsValues(around); around = enclosingBehavior(around) {
			if ctx.isOrSpecializes(around, written) {
				return true
			}
		}
	}
	return false
}

// runOf is what sym, declared in behavior, closes over among frames: those through the innermost
// run of behavior, then the applications of the body expressions sym is declared in; nil for none.
func runOf(ctx *Context, frames []frame, behavior, sym *symbols.Symbol) []frame {
	end := 0
	if holdsRunningValues(behavior) {
		for i := len(frames) - 1; i >= 0; i-- {
			if frames[i].runs(ctx, behavior) {
				end = i + 1
				break
			}
		}
	}
	bodies := end
	for bodies < len(frames) && frames[bodies].body != nil && declaredInScope(sym, frames[bodies].body) {
		bodies++
	}
	if bodies > end {
		if end == 0 {
			// No run is active: the applications found past whatever else frames hold.
			var applied []frame
			for _, f := range frames {
				if f.body != nil && declaredInScope(sym, f.body) {
					applied = append(applied, f)
				}
			}
			return applied
		}
		return frames[:bodies]
	}
	if end == 0 {
		return nil
	}
	return frames[:end]
}

// closesOverBody reports the calc reading the bindings of the behavior body it is
// declared in: its body or a default names one of them.
func (ctx *Context) closesOverBody(shape *loadedCalc) bool {
	shape.closesOnce.Do(func() { shape.closes = ctx.namesBodyAround(shape) })
	return shape.closes
}

// namesBodyAround reports shape's body or a default naming a value of the behavior body
// shape is declared in, where that body's values reach what names it (writtenAround).
func (ctx *Context) namesBodyAround(shape *loadedCalc) bool {
	if !writtenInBody(shape.Sym) {
		return false
	}
	// The table also holds a bracket's content as an expression of its own: told by its node.
	brackets := map[*ast.QualifiedName]ast.Node{}
	shape.Exprs.Each(func(entry *lower.ExprEntry) bool {
		entry.Mentions(func(name *ast.QualifiedName, bracket ast.Node) bool {
			if bracket != nil {
				brackets[name] = bracket
			}
			return true
		})
		return true
	})
	for i := range shape.Params {
		param := &shape.Params[i]
		if param.Default == 0 || !ctx.writtenAround(shape, param.Owner) {
			continue
		}
		entry := shape.Exprs.Entry(param.Default)
		scope := entry.Scope
		if param.Owner == shape.Sym && param.Owner.OwnerScope != nil {
			// What the usage itself binds names what is around it: `in n = n` the outer n.
			scope = param.Owner.OwnerScope
		}
		if ctx.namesAround(shape, entry, scope, brackets) {
			return true
		}
	}
	if !ctx.writtenAround(shape, shape.BodyOwner) {
		return false
	}
	closes := false
	shape.Exprs.Each(func(entry *lower.ExprEntry) bool {
		closes = ctx.namesAround(shape, entry, entry.Scope, brackets)
		return !closes
	})
	return closes
}

// namesAround reports entry, whose first names are read in scope, naming a feature of a
// behavior shape is nested in, or a behavior declared in shape's own bodies, which may name
// one in turn. A node resolves where it is written: the resolver remembers its answer.
func (ctx *Context) namesAround(shape *loadedCalc, entry *lower.ExprEntry, scope *symbols.Scope, brackets map[*ast.QualifiedName]ast.Node) bool {
	found := false
	entry.Mentions(func(name *ast.QualifiedName, bracket ast.Node) bool {
		// A unit is read as declared; a frame in its place is evaluated, whatever it names.
		if bracket == nil {
			bracket = brackets[name]
		}
		if bracket != nil && !ctx.writesFrame(entry.Scope, bracket, false) {
			return true
		}
		// A qualified name reads what it denotes, reached through what its first name does.
		syms := make([]*symbols.Symbol, 0, 2)
		if sym, ok := ctx.model.resolvedName(scope, name.Parts[0].Text, nil); ok {
			syms = append(syms, sym)
		}
		if len(name.Parts) > 1 || name.Global {
			if sym, ok := ctx.model.resolver.ResolveQualified(entry.Scope, name); ok {
				syms = append(syms, sym)
			}
		}
		for _, sym := range syms {
			if sym == nil {
				continue
			}
			if ctx.behaviorAround(sym, shape.Sym) != nil ||
				(holdsRunningValues(sym) || isConstraintSymbol(sym)) && slices.Contains(shape.Chain, enclosingBehavior(sym)) {
				found = true
			}
		}
		return !found
	})
	return found
}

// declaredWithin reports sym declared in the body of behavior, directly or in a
// behavior nested in it.
func declaredWithin(sym, behavior *symbols.Symbol) bool {
	if behavior == nil {
		return false
	}
	for owner := enclosingBehavior(sym); owner != nil; owner = enclosingBehavior(owner) {
		if owner == behavior {
			return true
		}
	}
	return false
}

// checkCalcTyping rejects a calc usage typed by something that is not a calc: it
// inherits no parameters, no outputs and no body from it, so reading an output
// of it would report a missing feature rather than the specialization error.
func (ctx *Context) checkCalcTyping(sym *symbols.Symbol) error {
	for _, super := range ctx.model.semantics.DirectSupertypes(sym) {
		if super == nil || isCalcSymbol(super) {
			continue
		}
		return fmt.Errorf(
			"%w: calc usage %s specializes %s, which is not a calc",
			ErrNotACalc, ctx.QualifiedName(sym), ctx.QualifiedName(super),
		)
	}
	return nil
}

// runCalcUsage runs a calc usage's computation once over its bound inputs,
// keeping the environment the computation ends with so the usage's outputs can
// be evaluated against it.
func (ctx *Context) runCalcUsage(start *calcUsageStart) (*calcRun, error) {
	shape, ec, nested, env, reader, host, engine := start.shape, start.ec, start.nested, start.env, start.reader, start.host, start.engine
	leave, err := ctx.enterCalcUsageRun(shape, start.key)
	if err != nil {
		return nil, err
	}
	defer leave()
	// With no body to pause, a case's flow drives the clock itself, so it is on the
	// clock for the run as a top-level executor is; a body performing the case lists it.
	if flow := host.flow; flow != nil && ctx.body == nil {
		ctx.clock.attach(flow)
		defer ctx.clock.detach(flow)
	}
	run := newCalcRun(shape, reader.scope, reader.self, env)
	run.outer = nested
	run.activation, run.perf, run.boundInputs, run.occurrence = engine.activation, host.performance(), start.inputs, start.occurrence
	run.unsupplied = start.unsupplied
	if name := start.openInput(); name != "" {
		run.open = name
		if ec.trace != nil {
			ec.trace.recordCalcUsageExit(shape.Kind, shape.Name)
		}
		return run, nil
	}
	// A definition's occurrence lives for the whole run: a run abandoned to an
	// error has nothing left to read, so its occurrence ends here; one returned
	// is its caller's to end after the outputs and verdicts are read.
	kept := false
	defer func() {
		if !kept {
			run.endOccurrence(ctx)
		}
	}()

	// A tool-computed calc runs no body: the tool's answers are its outputs, the
	// result parameter's answer its result, and reading an unanswered one is the
	// reply's failure rather than a binding to evaluate.
	if shape.Tool != nil {
		result, returned, outputs, err := ctx.computeCalcByTool(shape, ec.scope, env.lookup)
		if err != nil {
			if ec.trace != nil {
				ec.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
			}
			return nil, calcFrame(shape.Kind, shape.Name, err)
		}
		run.result, run.returned = result, returned
		for name, value := range outputs {
			run.outputs[name] = value
		}
		if ec.trace != nil {
			if returned {
				ec.trace.recordCalculationExit(shape.Kind, shape.Name, result)
			} else {
				ec.trace.recordCalcUsageExit(shape.Kind, shape.Name)
			}
		}
		kept = true
		return run, nil
	}

	steps := shape.Steps
	if start.deferResults {
		steps, _ = shape.observationSteps()
	}
	result, returned, err := runCalcSteps(engine, host, steps)
	run.env.cells = engine.env.data.cells
	run.bodyFrames = []frame{engine.env.localFrame().snapshot()}
	if err != nil {
		if paused(err) {
			return nil, err
		}
		if ec.trace != nil {
			ec.trace.recordCalculationExitError(shape.Kind, shape.Name, err)
		}
		return nil, calcFrame(shape.Kind, shape.Name, err)
	}
	if ec.trace != nil {
		if returned {
			ec.trace.recordCalculationExit(shape.Kind, shape.Name, result)
		} else {
			ec.trace.recordCalcUsageExit(shape.Kind, shape.Name)
		}
	}

	run.result, run.returned = result, returned
	// The returned value is the result parameter's, read under its name or as
	// `result`; every other output states its own value, never the returned one.
	if returned {
		if out := shape.ResultOutput(); out != nil && out.Name != "" {
			run.outputs[out.Name] = result
		} else if _, anonymous := shape.anonymousResult(); anonymous {
			run.outputs[program.ResultOutputName] = result
		}
	}
	kept = true
	return run, nil
}

// endOccurrence ends the performance occurrence a definition's run materialized
// for `this`, once the run's outputs and verdicts have all been read; a usage
// run's occurrence is the object the symbol caches, which outlives the run.
func (run *calcRun) endOccurrence(ctx *Context) {
	if run == nil || run.occurrence == nil || !run.shape.Sym.Kind.IsBehaviorDef() || run.occurrence.ended {
		return
	}
	run.occurrence.ended = true
	if run.occurrence.inst != nil {
		ctx.endPerformanceLife(run.occurrence.inst)
	}
}

// output returns the value of one output feature of this evaluation, evaluating
// its binding the first time it is read.
func (run *calcRun) output(ctx *Context, name string) (Value, error) {
	if value, ok := run.outputs[name]; ok {
		if out, found := run.shape.output(name); found && (out.Value == 0 || out.IsInitial) {
			if _, held := run.env.lookup(out.Name); held {
				return run.readBodyOutput(ctx, out.Name)
			}
		}
		return value, nil
	}
	out, ok := run.shape.output(name)
	if !ok {
		if value, answered, err := run.inheritedResult(ctx, name); answered {
			return value, err
		}
		return Value{}, fmt.Errorf(
			"%w: %s declares no member %s (it declares: %s)",
			errUnknownOutput, run.shape.Label, name, run.shape.memberNames(),
		)
	}
	if run.open != "" {
		var count semantics.Range
		var feature *symbols.Symbol
		if target := out.Decl.Target; target != nil {
			count, feature = target.mult, target.feature
		}
		return run.openValue(name, count, feature), nil
	}
	value, err := run.value(ctx, out)
	if err != nil {
		return Value{}, err
	}
	if ctx.trace != nil {
		ctx.trace.recordCalcOutput(run.shape.Name, name, value)
	}
	return value, nil
}

// inheritedResult answers a read of a result parameter the calc inherits rather
// than declares (`Case::result`, `VerificationCase::verdict`): the result parameter
// the calc declares redefines it and answers for it; a calc declaring none binds it no value.
func (run *calcRun) inheritedResult(ctx *Context, name string) (Value, bool, error) {
	sym, found := ctx.model.semantics.LookupMember(run.shape.Sym, name)
	if !found || !resultParameter(sym) {
		return Value{}, false, nil
	}
	if out := run.shape.ResultOutput(); out != nil && out.Name != "" && out.Name != name {
		value, err := run.output(ctx, out.Name)
		return value, true, err
	}
	feat := ctx.effectiveFeature(name, sym, run.shape.Sym)
	return undeterminedFeatureValue(fmt.Sprintf("%s binds no value to %s", run.shape.Label, name), feat.Multiplicity, sym), true, nil
}

// readBodyOutput returns a calc output after deriving its body-local dependencies.
func (run *calcRun) readBodyOutput(ctx *Context, name string) (Value, error) {
	if run.env.cells == nil && len(ctx.deriving) != 0 {
		run.env.cells = newBodyCells(run.env.vars, nil)
	}
	value, ok, err := run.env.read(ctx, name)
	if err != nil {
		return Value{}, err
	}
	if !ok {
		return Value{}, &NoValueError{Feature: name}
	}
	return value, nil
}

// value evaluates one output feature's binding in the scope of the calc that
// declares it, with the calc's parameters and locals in scope, and memoizes it
// for this evaluation. An output that names another output has it evaluated on
// demand; one that names itself, directly or through others, is a cycle.
func (run *calcRun) value(ctx *Context, out declaredOutput) (Value, error) {
	if value, ok := run.outputs[out.Name]; ok && out.Name != "" {
		return value, nil
	}
	if run.shape.Tool != nil {
		// The tool's reply is the output's whole computation: one it left
		// unanswered has no binding to fall back on.
		return Value{}, &ToolError{Tool: run.shape.Tool.tool, Kind: ToolMissingOutput,
			Detail: fmt.Sprintf("%s (%s of %s) was not answered", out.Name, run.outputDescription(out), run.shape.Label)}
	}
	if out.Value == 0 || out.IsInitial {
		// An output the body assigned, and an `inout` the invocation bound, are values
		// the activation left behind rather than bindings to evaluate.
		if _, ok := run.env.lookup(out.Name); ok && out.Name != "" {
			value, err := run.readBodyOutput(ctx, out.Name)
			if err != nil {
				return Value{}, err
			}
			run.outputs[out.Name] = value
			return value, nil
		}
	}
	if out.Value == 0 {
		return Value{}, &unassignedOutputError{Output: run.outputDescription(out), Calc: run.shape.Label}
	}
	if run.computing[out.Name] {
		return Value{}, fmt.Errorf(
			"%w: output %s of %s depends on itself",
			errCyclicOutput, run.outputDescription(out), run.shape.Label,
		)
	}
	run.computing[out.Name] = true
	defer delete(run.computing, out.Name)

	// An output is evaluated after the run that produced it has left the stack,
	// so the chain of usages a binding reads through is counted here.
	leave, err := run.enter(ctx)
	if err != nil {
		return Value{}, err
	}
	defer leave()

	env := run.bindingEnv(ctx, out.Owner)
	value, err := env.evalExpr(ctx.calcExpr(run.shape, out.Value, env.scope))
	if err != nil {
		return Value{}, calcFrame(run.shape.Kind, run.shape.Name, fmt.Errorf("output %s: %w", run.outputDescription(out), err))
	}
	// A binding gives the output its value as a write does, so it answers to the
	// output's declared type and multiplicity the same way.
	if err := out.Decl.check(ctx, &value, func() string {
		return fmt.Sprintf("%s: output %s", run.shape.Label, run.outputDescription(out))
	}); err != nil {
		return Value{}, err
	}
	if out.Name != "" {
		run.outputs[out.Name] = value
	}
	return value, nil
}

// enter counts this evaluation onto the calc stack while one of its outputs is
// worked out, unless it is counted already — by the invocation running it, or by
// an output of the same run whose binding named this one.
func (run *calcRun) enter(ctx *Context) (func(), error) {
	if run.onStack {
		return func() { /* counted already; nothing to take off the stack */ }, nil
	}
	if err := ctx.enterCalc(run.shape.Name); err != nil {
		return nil, err
	}
	run.onStack = true
	return func() { run.onStack = false; ctx.leaveCalc() }, nil
}

// bindingEnv is the environment one of this run's bindings is evaluated in: the
// calc's own, over the environment reading the usage for a binding the usage
// itself declares, which is written in the enclosing calc's body.
func (run *calcRun) bindingEnv(ctx *Context, owner *symbols.Symbol) *EvalContext {
	scope := ctx.calcScope(owner, run.shape.Sym, run.scope)
	ec := NewEvalContextIn(ctx, scope, run.self)
	// A binding of the calc's own belongs to this run; one the usage declares is
	// written in the enclosing body and belongs to the activation reading it.
	ec.activation = run.activation
	if run.outer != nil && owner == run.shape.Sym {
		ec = run.outer.nestedEnv(scope)
	}
	if run.occurrence != nil {
		ec.occurrence, ec.thisOccurrence = run.occurrence.inst, run.occurrence.thisOccurrence()
	}
	ec.pushFrame(run.env)
	if run.perf != nil {
		ec.pushFrame(performanceFrame(run.perf))
	}
	for _, frame := range run.bodyFrames {
		ec.pushFrame(frame)
	}
	ec.calcRun = run
	return ec
}

// outputDescription names an output for a diagnostic, saying what an anonymous
// result parameter is rather than naming it with an empty string.
func (run *calcRun) outputDescription(out declaredOutput) string {
	if out.Name != "" {
		return out.Name
	}
	return "(result)"
}

// lookupOutput answers a name an output binding refers to when it names another
// output of the same calc, evaluating that output on demand. It reports false
// for every other name, which the enclosing environment answers.
func (run *calcRun) lookupOutput(ctx *Context, name string) (Value, bool, error) {
	if run == nil {
		return Value{}, false, nil
	}
	out, ok := run.shape.output(name)
	if !ok {
		return Value{}, false, nil
	}
	value, err := run.value(ctx, out)
	return value, true, err
}

// evalCalcUsageMembers reads a name written after a calc usage: its first part
// is an output feature of the usage, evaluated from one run of the usage's body,
// or a usage the body declares, whose own members the parts after it read; any
// further part is read through the object that output names.
func (ec *EvalContext) evalCalcUsageMembers(sym *symbols.Symbol, parts []ast.NameSegment) (Value, error) {
	if len(parts) == 0 {
		return Value{}, fmt.Errorf("empty member chain")
	}
	return ec.evalCalcUsageMembersAs(sym, parts[0].Text, parts)
}

// evalCalcUsageMembersAs is evalCalcUsageMembers reading the first of parts under the
// name first, which the usage gives the member an inherited path wrote under another.
func (ec *EvalContext) evalCalcUsageMembersAs(sym *symbols.Symbol, first string, parts []ast.NameSegment) (Value, error) {
	run, err := ec.ctx.calcUsageMembersRun(ec, sym)
	if err != nil {
		if value, ok := ec.ctx.unboundSubjectRead(sym, first, err); ok {
			return ec.chainMemberValue(value, parts[1:], first)
		}
		return Value{}, err
	}
	name := first
	for {
		nested, ok, err := run.nestedUsage(ec.ctx, name)
		if err != nil {
			return Value{}, err
		}
		if !ok {
			break
		}
		run, parts = nested, parts[1:]
		if len(parts) == 0 && ec.ctx.returnsResult(run.shape.Sym) {
			parts = resultSegments
		}
		if len(parts) == 0 {
			if run.shape.Uncomputed != nil {
				return Value{}, run.shape.Uncomputed
			}
			return Value{}, fmt.Errorf(
				"%w: %s computes output features (%s); read one of them",
				ErrNoValue, run.shape.Label, run.shape.OutputNames(),
			)
		}
		name = parts[0].Text
	}
	if value, ok, err := run.memberValue(ec.ctx, name); ok {
		if err != nil {
			return Value{}, err
		}
		return ec.chainMemberValue(value, parts[1:], name)
	}
	if run.shape.Uncomputed != nil && run.readsOutput(ec.ctx, name) {
		return Value{}, run.shape.Uncomputed
	}
	value, err := run.output(ec.ctx, name)
	if errors.Is(err, errUnknownOutput) {
		if value, ok, readErr := ec.occurrenceMember(run, name, parts[1:]); ok {
			return value, readErr
		}
	}
	if err != nil {
		return Value{}, err
	}
	return ec.chainMemberValue(value, parts[1:], name)
}

// readsOutput reports whether name reads an output of the usage, its result
// parameter included: what a usage computing nothing holds no value for. An
// `inout` holds what the usage is given, and a member that happens to be named
// `result` is read as the member it is.
func (run *calcRun) readsOutput(ctx *Context, name string) bool {
	if out, declared := run.shape.output(name); declared {
		return !out.IsInOut
	}
	if sym, found := ctx.model.semantics.LookupMember(run.shape.Sym, name); found {
		return resultParameter(sym)
	}
	return name == program.ResultOutputName
}

// memberValue reads a member of the usage that is no output — a parameter (subject,
// actor or input) or a body local as the run bound it; undetermined where it bound none.
func (run *calcRun) memberValue(ctx *Context, name string) (Value, bool, error) {
	if _, isOutput := run.shape.output(name); isOutput {
		return Value{}, false, nil
	}
	param := run.shape.Parameter(name)
	if param == nil && !run.shape.declaresUsage(name) {
		if feature, ok := run.unvaluedLocal(ctx, name); ok {
			// One that may hold nothing holds nothing, as on an object; a required one is unset.
			count := ctx.effectiveFeature(name, feature, run.shape.Sym).Multiplicity
			if lower := count.Lower; lower.Known && !lower.Infinite && lower.Value > 0 {
				return unsetFeatureValue(name, count, feature), true, nil
			}
		}
		if value, ok := run.lookupBody(ctx, name); ok {
			return value, true, nil
		}
		if run.open != "" && run.shape.declaresLocal(name) {
			var count semantics.Range
			var feature *symbols.Symbol
			if sym, found := ctx.model.semantics.LookupMember(run.shape.Sym, name); found {
				count, feature = ctx.effectiveFeature(name, sym, run.shape.Sym).Multiplicity, sym
			}
			return run.openValue(name, count, feature), true, nil
		}
		return Value{}, false, nil
	}
	if value, ok := run.lookup(name); ok && !run.unsupplied[name] {
		return value, true, nil
	}
	var member *symbols.Symbol
	if param != nil {
		member = param.Sym
	}
	var count semantics.Range
	if member != nil {
		count = ctx.effectiveFeature(name, member, run.shape.Sym).Multiplicity
	}
	return undeterminedFeatureValue(fmt.Sprintf("%s binds no value to %s", run.shape.Label, name), count, member), true, nil
}

// openInput names the required input (no value, no default, whatever its lower bound) of
// a usage read as a feature: it computes nothing without it, so no body runs on a null.
func (start *calcUsageStart) openInput() string {
	shape := start.shape
	if !shape.readsOpen(start.nested, calcArgs{}) {
		return ""
	}
	for i := range shape.Params {
		param := &shape.Params[i]
		if start.unsupplied[param.Name] && shape.opensRun(i, start.ec.ctx.model.semantics) {
			return param.Name
		}
	}
	return ""
}

// opensRun reports whether leaving this parameter unsupplied stops the usage computing: a
// case still runs without a subject, an actor or an input whose range admits none.
func (shape *loadedCalc) opensRun(i int, m *semantics.Model) bool {
	if param := &shape.Params[i]; shape.IsCase() && (param.IsSubject || param.IsActor || optionalParameter(param, m)) {
		return false
	}
	return !shape.declaredOptional(i)
}

// readsOpen reports a calc or case usage read as a feature, whose unsupplied inputs
// are left open: one passed no arguments (an invocation binds its parameters, KerML
// §7.4.9.4) and not written in a behavior body (nested reads it), which binds its
// inputs from that body's evaluation.
func (shape *loadedCalc) readsOpen(nested *EvalContext, args calcArgs) bool {
	sym := shape.Sym
	if !lower.IsCalcUsageSymbol(sym) || nested != nil || len(args.positional) > 0 || len(args.named) > 0 {
		return false
	}
	owner := sym.Owner()
	return owner == nil || !(owner.Kind.IsBehaviorDef() || lower.IsCalcUsageSymbol(owner))
}

// openValue is the undetermined value an output or body local of an open run reads:
// nothing supplies the input, so the usage computed nothing for name.
func (run *calcRun) openValue(name string, count semantics.Range, feature *symbols.Symbol) Value {
	reason := fmt.Sprintf("%s: nothing supplies parameter %q, so %s is not computed", run.shape.Label, run.open, name)
	return undeterminedFeatureValue(reason, count, feature)
}

// unsuppliedParameters names the parameters args and the declared defaults leave
// unbound; the subject binds through its own rule and is never among them.
func (shape *loadedCalc) unsuppliedParameters(args calcArgs) map[string]bool {
	var out map[string]bool
	positional := 0
	for i := range shape.Params {
		param := &shape.Params[i]
		// An actor takes no positional slot, so the cursor passes it by.
		supplied := false
		if !param.IsActor {
			supplied = positional < len(args.positional)
			positional++
		}
		if param.Default != 0 || param.IsSubject || supplied {
			continue
		}
		if _, named := args.named[param.Name]; named {
			continue
		}
		if out == nil {
			out = make(map[string]bool)
		}
		out[param.Name] = true
	}
	return out
}

// lookupBody answers a local the run's body statements left bound, never a parameter:
// the feature name denotes in the usage, not another one the body binds under that name.
func (run *calcRun) lookupBody(ctx *Context, name string) (Value, bool) {
	feature, resolved := ctx.model.semantics.LookupMember(run.shape.Sym, name)
	for i := len(run.bodyFrames) - 1; i >= 0; i-- {
		f := &run.bodyFrames[i]
		bound := name
		if resolved {
			if held, ok := f.heldName(feature); ok {
				bound = held
			} else if f.holdsAnother(name, feature) {
				continue
			}
		}
		if value, ok := f.lookup(bound); ok {
			return value, true
		}
	}
	return Value{}, false
}

// unvaluedLocal is the feature name denotes when the body states it without a value and no
// step wrote it: bound to nothing (KerML 8.4.4.11), though the body reads it as null.
func (run *calcRun) unvaluedLocal(ctx *Context, name string) (*symbols.Symbol, bool) {
	feature, resolved := ctx.model.semantics.LookupMember(run.shape.Sym, name)
	if !resolved || !run.shape.declaresLocal(name) {
		return nil, false
	}
	for i := len(run.bodyFrames) - 1; i >= 0; i-- {
		f := &run.bodyFrames[i]
		if f.stated[program.Canonical(f.aliases, name)] {
			return feature, true
		}
	}
	return nil, false
}

// unboundSubjectRead answers a read of the subject the case binds nothing to as
// undetermined — a feature holding no value — though the case cannot run for want of it.
func (ctx *Context) unboundSubjectRead(sym *symbols.Symbol, name string, err error) (Value, bool) {
	var unbound *subjectUnboundError
	if !errors.As(err, &unbound) || unbound.Subject != name {
		return Value{}, false
	}
	shape, shapeErr := ctx.calcInterfaceOf(sym)
	if shapeErr != nil || unbound.Element != shape.Name {
		return Value{}, false
	}
	param, ok := shape.SubjectParameter()
	if !ok || param.Name != name {
		return Value{}, false
	}
	feat := ctx.effectiveFeature(name, param.Sym, sym)
	reason := fmt.Sprintf("%s binds no value to its subject %s", shape.Label, name)
	return undeterminedFeatureValue(reason, feat.Multiplicity, param.Sym), true
}

// usageOccurrenceOf returns the occurrence the usage is on the object it is a feature
// of, materializing it once per object: two owners read two objectives, two parts.
func (ctx *Context) usageOccurrenceOf(key calcUsageKey, owner *Instance) (*Instance, error) {
	if id, ok := ctx.usageOccurrences[key]; ok {
		if inst, live := ctx.instances[id]; live {
			return inst, nil
		}
	}
	mark := len(ctx.created)
	inst, err := ctx.materialize(key.sym, 0, owner, key.sym.Name)
	if err != nil {
		ctx.abandonInstancesSince(mark)
		return nil, err
	}
	ctx.usageOccurrences[key] = inst.ID
	if err := ctx.startClassifierBehaviors(inst, mark); err != nil {
		return nil, err
	}
	return inst, nil
}

// occurrenceMember reads a feature the run holds no binding for — the objective, a
// requirement or part the usage declares — from the usage's occurrence, as on any object.
func (ec *EvalContext) occurrenceMember(run *calcRun, name string, rest []ast.NameSegment) (Value, bool, error) {
	sym, found := ec.ctx.model.semantics.LookupMember(run.shape.Sym, name)
	if !found || declaresType(sym) || run.occurrence == nil || run.occurrence.materialize == nil {
		return Value{}, false, nil
	}
	inst, err := run.occurrence.materialize()
	if err != nil {
		return Value{}, true, err
	}
	if _, carried := inst.FeatureValues[name]; !carried {
		return Value{}, false, nil
	}
	value, err := ec.chainFeatureValue(inst, name, rest, name)
	return value, true, err
}

// nestedUsage is the evaluation of a calc or analysis usage this run's body
// declares under name, read over this run's environment so its bindings see the
// values the body holds; false when the body declares no such usage.
func (run *calcRun) nestedUsage(ctx *Context, name string) (*calcRun, bool, error) {
	if _, isOutput := run.shape.output(name); isOutput || ctx.model.resolver == nil {
		return nil, false, nil
	}
	if !run.shape.declaresUsage(name) {
		return nil, false, nil
	}
	scope := ctx.calcScope(run.shape.BodyOwner, run.shape.Sym, run.scope)
	sym, ok := ctx.lookupName(scope, name)
	if !ok || !lower.IsCalcUsageSymbol(sym) {
		return nil, false, nil
	}
	nested, err := ctx.calcUsageMembersRun(run.bindingEnv(ctx, run.shape.BodyOwner), sym)
	if err != nil {
		return nil, true, err
	}
	return nested, true, nil
}

// calcUsageOperand reports whether the operand of a feature chain names a calc
// usage, whose members are computed rather than declared values. A local binding
// or valued feature of the same name is the value the expression names, so it
// masks the declaration.
func (ec *EvalContext) calcUsageOperand(operand ast.Node) (*symbols.Symbol, bool, error) {
	ref, ok := operand.(*ast.FeatureReference)
	if !ok || ref.Name == nil || len(ref.Name.Parts) == 0 || ec.ctx.model.resolver == nil {
		return nil, false, nil
	}
	if len(ref.Name.Parts) == 1 {
		names, err := ec.namesValue(ref.Name.Parts[0].Text)
		if err != nil {
			return nil, false, err
		}
		if names {
			return nil, false, nil
		}
	}
	sym, ok := ec.ctx.resolveQualified(ec.scope, ref.Name)
	if !ok || !lower.IsCalcUsageSymbol(sym) {
		return nil, false, nil
	}
	return sym, true, nil
}

// redefiningCalcUsage is the calc usage the running behavior, else the type of the object
// being evaluated, has in place of the inherited sym by redefining it under any name, and
// the name that usage gives the member an inherited expression wrote after sym as first.
func (ec *EvalContext) redefiningCalcUsage(operand ast.Node, sym *symbols.Symbol, first string) (*symbols.Symbol, string) {
	if ref, ok := operand.(*ast.FeatureReference); !ok || len(ref.Name.Parts) != 1 {
		return sym, first
	}
	for _, typ := range []*symbols.Symbol{ec.runningBehavior(), ec.selfType()} {
		if member := ec.ctx.redefinerOfKind(typ, sym, lower.IsCalcUsageSymbol); member != nil {
			return member, ec.redefiningMemberName(sym, member, first)
		}
	}
	return sym, first
}

// redefinerOfKind is the member of the wanted kind typ has in place of the inherited sym
// by redefining it under any name; nil when typ inherits sym or has no such member.
func (ctx *Context) redefinerOfKind(typ, sym *symbols.Symbol, wanted func(*symbols.Symbol) bool) *symbols.Symbol {
	sem := ctx.model.semantics
	if typ == nil || !sem.InheritanceMasked(typ, sym) {
		return nil
	}
	for _, member := range sem.MembersOf(typ) {
		if wanted(member) && ctx.redefinesTransitively(member, sym) {
			return member
		}
	}
	return nil
}

// redefiningMemberName is the name redefining gives the member usage holds as name; a
// member it declares anew under name is another feature and does not stand for that one.
func (ec *EvalContext) redefiningMemberName(usage, redefining *symbols.Symbol, name string) string {
	sem := ec.ctx.model.semantics
	written, found := sem.LookupMember(usage, name)
	if !found {
		return name
	}
	for _, member := range sem.MembersOf(redefining) {
		if !ec.ctx.redefinesTransitively(member, written) {
			continue
		}
		// An unnamed redefining member answers to the name of the one it redefines.
		if effective := sem.EffectiveNameOf(member); effective != "" {
			return effective
		}
		return name
	}
	return name
}

// selfType is the type of the object the expression is bound to, nil when it is bound to none.
func (ec *EvalContext) selfType() *symbols.Symbol {
	if ec.self == nil {
		return nil
	}
	return ec.self.Type
}

// namesValue reports whether name is a local binding or a valued feature of the
// element being evaluated, which the expression names rather than a declaration.
func (ec *EvalContext) namesValue(name string) (bool, error) {
	if _, bound, err := ec.Lookup(name); err != nil {
		return false, err
	} else if bound {
		return true, nil
	}
	_, valued := ec.valuedFeature(name)
	return valued, nil
}

// occurrenceOperand reports whether the operand of a feature chain names occurrences of
// its own — a part or item, or a namespace's collection of them — that no local binding
// or valued feature, and no feature value of the object being evaluated, already answers with.
func (ec *EvalContext) occurrenceOperand(operand ast.Node) (*symbols.Symbol, bool, error) {
	ref, ok := operand.(*ast.FeatureReference)
	if !ok || ref.Name == nil || len(ref.Name.Parts) == 0 || ec.ctx.model.resolver == nil {
		return nil, false, nil
	}
	if len(ref.Name.Parts) == 1 {
		name := ref.Name.Parts[0].Text
		names, err := ec.namesValue(name)
		if err != nil {
			return nil, false, err
		}
		if names {
			return nil, false, nil
		}
		if ec.self != nil {
			if _, carried := ec.self.FeatureValues[name]; carried {
				return nil, false, nil
			}
		}
	}
	sym, ok := ec.ctx.resolveQualified(ec.scope, ref.Name)
	if !ok || !ec.ctx.namesOneObject(sym) && !ec.ctx.namesObjects(sym) {
		return nil, false, nil
	}
	if isReferenceUsage(sym) {
		// A reference member of a behavior — `Raise::context` — holds the value
		// its run bound, not an occurrence of its own: read it as a value.
		return nil, false, nil
	}
	return sym, true, nil
}

// calcUsageMemberValue reads parts from a calc usage a part declares, running it
// against that object so its inputs read the object's feature values. Naming the usage
// itself names no value: its outputs are what it computes.
func (ec *EvalContext) calcUsageMemberValue(sym *symbols.Symbol, self *Instance, parts []ast.NameSegment) (Value, error) {
	if len(parts) == 0 && ec.ctx.readsAsFunction(sym) {
		return NewEvalContextIn(ec.ctx, sym.OwnerScope, self).functionValueOf(sym)
	}
	if len(parts) == 0 && ec.ctx.returnsResult(sym) {
		parts = resultSegments
	}
	if len(parts) == 0 {
		return Value{}, fmt.Errorf(
			"%w: calc usage %s computes output features (%s); read one of them",
			ErrNoValue, sym.Name, ec.ctx.calcUsageOutputSummary(sym),
		)
	}
	scope := sym.OwnerScope
	if scope == nil {
		scope = ec.scope
	}
	// The chained read belongs to the evaluation making it, so it shares its
	// activation: what it reads lives no longer than that evaluation.
	chained := NewEvalContextIn(ec.ctx, scope, self)
	chained.activation = ec.activation
	return chained.evalCalcUsageMembers(sym, parts)
}

// calcUsageOutputSummary describes what a calc usage computes, for a diagnostic
// about reading the usage itself rather than one of its outputs.
func (ctx *Context) calcUsageOutputSummary(sym *symbols.Symbol) string {
	names := make([]string, 0)
	calc, _ := lower.ToCalc(sym, ctx.calcEnv())
	for _, out := range calc.Outputs {
		if out.Name != "" {
			names = append(names, out.Name)
		}
	}
	if len(names) == 0 {
		return "no output feature"
	}
	return strings.Join(names, ", ")
}
