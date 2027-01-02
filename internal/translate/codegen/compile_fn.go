package codegen

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// funcValue is a function value: one the compiler fixes statically, the calc
// it is a value of and for a library function the compiler implements its
// qualified name, or one chosen at run time (dyn, read by read). A calc binding
// an `in calc` parameter is compiled once per distinct static value, or per
// function type of a value chosen at run time.
type funcValue struct {
	sym  *symbols.Symbol
	lib  string
	dyn  Type
	read Expr
}

// ident is the identifier a specialization over v carries; injective, as identOf is.
func (v funcValue) ident() string {
	if v.dyn.IsFn() {
		return fmt.Sprintf("dyn%d", v.dyn.Fns.ID)
	}
	if v.lib == "" {
		return identOf(v.sym)
	}
	var b strings.Builder
	b.WriteString("lib")
	encodeName(&b, v.lib)
	return b.String()
}

// specKey identifies a compiled function: a calc together with the function
// values its `in calc` parameters are bound to, in declaration order.
type specKey struct {
	sym   *symbols.Symbol
	fargs string
}

func specKeyOf(sym *symbols.Symbol, fargs []funcValue) specKey {
	ids := make([]string, len(fargs))
	for i, f := range fargs {
		ids[i] = f.ident()
	}
	return specKey{sym: sym, fargs: strings.Join(ids, ",")}
}

// specIdent is the C/Go identifier of sym specialized over fargs.
func specIdent(sym *symbols.Symbol, fargs []funcValue) string {
	id := identOf(sym)
	for _, f := range fargs {
		id += "_fn_" + f.ident()
	}
	return id
}

// paramDecl is one in-parameter of a calc: its name, whether it is an `in calc`
// parameter bound to a function value, and the calc such a parameter is typed by, if any.
type paramDecl struct {
	name string
	fn   bool
	typ  *symbols.Symbol
}

// calcParams is the in-parameters of the calc sym, in declaration order: its
// own, or those of the one calc a member-less specialization compiles to.
func (c *Compiler) calcParams(sym *symbols.Symbol) ([]paramDecl, error) {
	body, rels, err := calcDecl(sym.Decl)
	if err != nil {
		return nil, &UnsupportedError{Calc: c.name(sym), What: err.Error()}
	}
	if len(rels) > 0 {
		parent, err := c.inheritedCalc(sym, body, rels)
		if err != nil {
			return nil, err
		}
		return c.calcParams(parent)
	}
	var params []paramDecl
	for _, member := range unwrapped(body) {
		u, ok := member.(*ast.Usage)
		if !ok || (u.Direction != ast.DirIn && u.Direction != ast.DirInOut) {
			continue
		}
		name, _ := ast.EffectiveName(u)
		p := paramDecl{name: name, fn: u.Kind == ast.UsageCalc}
		if p.fn && hasTyping(u) {
			typ, why := c.typingOf(sym.Scope, u, name)
			if why != "" {
				return nil, &UnsupportedError{Calc: c.name(sym), What: why}
			}
			p.typ = typ
		}
		params = append(params, p)
	}
	return params, nil
}

// hasUnsuppliedInput reports an in-parameter of the calc usage sym that no
// read could bind: one with neither a default nor an optional multiplicity.
// Reading such a usage denotes a function value; reading any other computes it.
func (fc *funcCompiler) hasUnsuppliedInput(sym *symbols.Symbol) (bool, error) {
	body, rels, err := calcDecl(sym.Decl)
	if err != nil {
		return false, fc.unsupported(err.Error())
	}
	if len(rels) > 0 {
		parent, err := fc.c.inheritedCalc(sym, body, rels)
		if err != nil {
			return false, err
		}
		return fc.hasUnsuppliedInput(parent)
	}
	for _, member := range unwrapped(body) {
		u, ok := member.(*ast.Usage)
		if !ok || (u.Direction != ast.DirIn && u.Direction != ast.DirInOut) || u.Value != nil {
			continue
		}
		name, _ := ast.EffectiveName(u)
		m, err := fc.multOf(u, name)
		if err != nil {
			return false, err
		}
		if m.Lower != 0 {
			return true, nil
		}
	}
	return false, nil
}

// boundFunction is the function value the body being compiled binds the name qn
// to: an `in calc` parameter by its own name, or qualified by the calc declaring
// it (`Apply::f`, `Pkg::Apply::f`), which the interpreter reads from the run of
// that calc. False when qn names anything else.
func (fc *funcCompiler) boundFunction(qn *ast.QualifiedName) (*funcValue, bool) {
	if qn == nil || len(qn.Parts) == 0 {
		return nil, false
	}
	if len(qn.Parts) == 1 {
		if qn.Global {
			return nil, false
		}
		b, ok := fc.env.lookup(qn.Parts[0].Text)
		if !ok || b.fn == nil {
			return nil, false
		}
		return b.fn, true
	}
	// The compiled body has no specialization chain, so the run the qualifier
	// names is this one exactly when it names the calc declaring the parameter.
	rd := fc.c.resolver.ReadQualified(fc.scope, qn)
	sym, ok := rd.Symbol()
	if !ok || sym.Owner() != fc.sym {
		return nil, false
	}
	if qualifier, ok := rd.Part(len(qn.Parts) - 2); !ok || qualifier != fc.sym {
		return nil, false
	}
	u, ok := sym.Decl.(*ast.Usage)
	if !ok || u.Kind != ast.UsageCalc || (u.Direction != ast.DirIn && u.Direction != ast.DirInOut) {
		return nil, false
	}
	name, _ := ast.EffectiveName(u)
	b, ok := fc.env.frames[0][name]
	if !ok || b.fn == nil {
		return nil, false
	}
	return b.fn, true
}

// compileFuncArg is the function value the argument node names, or the typed
// refusal naming what it is instead; where names the binding for diagnostics.
func (fc *funcCompiler) compileFuncArg(node ast.Node, where string) (funcValue, error) {
	ref, ok := node.(*ast.FeatureReference)
	if !ok {
		// Any other expression computes the function value at run time.
		v, err := fc.compileExpr(node)
		if err != nil {
			return funcValue{}, err
		}
		if v.Type().Many() && v.Type().Elem().IsFn() {
			// A function value held in a sequence (a bare calc result) is its one element.
			fc.c.collections = true
			v = ToOne{X: v, Where: where}
		}
		if !v.Type().Scalar() || !v.Type().IsFn() {
			return funcValue{}, fc.unsupported(fmt.Sprintf("%s: a %s where a function value is expected", where, v.Type()))
		}
		return funcValue{dyn: v.Type(), read: v}, nil
	}
	qn := ref.Name
	if f, ok := fc.boundFunction(qn); ok {
		return referenced(*f), nil
	}
	if qn != nil && len(qn.Parts) == 1 && !qn.Global {
		if b, ok := fc.env.lookup(qn.Parts[0].Text); ok {
			if b.unread != "" {
				_, err := fc.readBinding(qn.Parts[0].Text, b)
				return funcValue{}, err
			}
			if b.sampled != nil {
				return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, a SampledFunction, where a function value is expected", where, qn.Parts[0].Text))
			}
			if b.t.Scalar() && b.t.IsFn() || b.t.Many() && b.t.Elem().IsFn() {
				v, err := fc.compileExpr(node)
				if err != nil {
					return funcValue{}, err
				}
				if v.Type().Many() {
					// A function value held in a sequence (a bare calc result) is its one element.
					fc.c.collections = true
					v = ToOne{X: v, Where: where}
				}
				return funcValue{dyn: v.Type(), read: v}, nil
			}
			return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, a %s, where a function value is expected", where, qn.Parts[0].Text, b.t))
		}
	}
	sym, ok := fc.c.resolver.ResolveQualified(fc.scope, qn)
	if !ok {
		return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s does not resolve", where, qn.Text()))
	}
	f, err := fc.functionValueOf(sym, where)
	return referenced(f), err
}

// referenced is f read by a feature reference: one step, as the interpreter
// spends it, charged where a value chosen at run time is passed on.
func referenced(f funcValue) funcValue {
	if f.dyn.IsFn() {
		f.read = charged(1, f.read)
	}
	return f
}

// functionValueOf is the declaration sym read as a function value, as the
// interpreter reads it, when the compiler can fix that value statically: a calc
// def or a calc usage with an unsupplied input owned by packages alone, or a
// library function the compiler implements. A calc owned by a part or declared
// in a behavior body closes over the object or run it is read in and is refused.
func (fc *funcCompiler) functionValueOf(sym *symbols.Symbol, where string) (funcValue, error) {
	name := fc.c.name(sym)
	if fc.c.resolver.Index().Library(sym) {
		if _, _, ok := seqOpByName(name); ok {
			return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s binds its arguments unevaluated and cannot be read as a value", where, name))
		}
		if _, ok := runtime.LibraryFunctionParams(name); ok {
			return funcValue{sym: sym, lib: name}, nil
		}
		return funcValue{}, fc.unsupported(fmt.Sprintf("%s: library function %s is not compiled", where, name))
	}
	if !isCalc(sym.Decl) {
		return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, which is not a calc, where a function value is expected", where, name))
	}
	if u, ok := sym.Decl.(*ast.Usage); ok {
		if u.Direction != ast.DirNone {
			return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, an `in calc` parameter, read outside the body of the calc declaring it", where, name))
		}
		unsupplied, err := fc.hasUnsuppliedInput(sym)
		if err != nil {
			return funcValue{}, err
		}
		if !unsupplied {
			return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, a calc usage with no unsupplied input, which reads as its result rather than as a function value", where, name))
		}
	}
	for owner := sym.Owner(); owner != nil; owner = owner.Owner() {
		switch owner.Kind {
		case symbols.SymbolPackage, symbols.SymbolNamespace:
			continue
		case symbols.SymbolCalcDef, symbols.SymbolCalcUsage, symbols.SymbolActionDef,
			symbols.SymbolAcceptActionUsage, symbols.SymbolAssignmentActionUsage, symbols.SymbolPerformActionUsage,
			symbols.SymbolIfActionUsage, symbols.SymbolWhileLoopActionUsage, symbols.SymbolForLoopActionUsage,
			symbols.SymbolTerminateActionUsage, symbols.SymbolSendActionUsage, symbols.SymbolActionUsage:
			if owner == sym.Owner() {
				return fc.closureValue(sym)
			}
			return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, a calc declared in the body of %s, whose function value closes over that run's bindings", where, name, fc.c.name(owner)))
		}
		return funcValue{}, fc.unsupported(fmt.Sprintf("%s: %s, a calc owned by %s, whose function value closes over that object", where, name, fc.c.name(owner)))
	}
	return funcValue{sym: sym}, nil
}

// checkFuncArgType refuses the function value f bound to the typed `in calc`
// parameter p unless f's calc, model or library, conforms to the calc p is
// typed by: the relation the interpreter binds the value under.
// A value chosen at run time is checked for each function it may be.
func (fc *funcCompiler) checkFuncArgType(p paramDecl, f funcValue) error {
	if p.typ == nil {
		return nil
	}
	syms := []*symbols.Symbol{f.sym}
	if f.dyn.IsFn() {
		syms = syms[:0]
		for _, k := range f.dyn.Fns.Cases {
			syms = append(syms, k.val.sym)
		}
	}
	for _, sym := range syms {
		if !fc.c.model.Conforms(sym, p.typ) {
			return fc.unsupported(fmt.Sprintf("%s: cannot bind the function value %s to a parameter typed by %s", paramWhere(p.name), fc.c.name(sym), fc.c.name(p.typ)))
		}
	}
	return nil
}

// functionValueName is the calc qn names when the interpreter reads it as a
// function value: a calc def, or a calc usage with an unsupplied input,
// declared in the model; false when it names anything else.
func (fc *funcCompiler) functionValueName(qn *ast.QualifiedName) (*symbols.Symbol, bool) {
	if qn == nil {
		return nil, false
	}
	if len(qn.Parts) == 1 && !qn.Global {
		if _, ok := fc.env.lookup(qn.Parts[0].Text); ok {
			return nil, false
		}
	}
	sym, ok := fc.c.resolver.ResolveQualified(fc.scope, qn)
	if !ok || !isCalc(sym.Decl) {
		return nil, false
	}
	if fc.c.resolver.Index().Library(sym) {
		return nil, false
	}
	if u, isUsage := sym.Decl.(*ast.Usage); isUsage {
		if u.Direction != ast.DirNone {
			return nil, false
		}
		if unsupplied, err := fc.hasUnsuppliedInput(sym); err != nil || !unsupplied {
			return nil, false
		}
	}
	return sym, true
}

// libraryFunction reports a library function the interpreter can read as a value.
func (fc *funcCompiler) libraryFunction(sym *symbols.Symbol) bool {
	name := fc.c.name(sym)
	if _, _, ok := seqOpByName(name); ok {
		return true
	}
	_, ok := runtime.LibraryFunctionParams(name)
	return ok
}

// applyFunction compiles an invocation of the function value f with n's arguments.
func (fc *funcCompiler) applyFunction(f funcValue, n *ast.InvocationExpr) (Expr, error) {
	if f.lib != "" {
		return fc.compileLibCall(n, f.lib)
	}
	return fc.callCalc(f.sym, n)
}

// applyToOne compiles the application of f to the one argument x, as
// `calculation(x)` inside SampledFunctions::Sample applies it.
func (fc *funcCompiler) applyToOne(f funcValue, x Expr) (Expr, error) {
	args := []Arg{{Param: 0, Value: x}}
	if f.lib != "" {
		params, err := fc.sampledLibParams(f)
		if err != nil {
			return nil, err
		}
		return fc.finishLibCall(f.lib, params, args)
	}
	callee, err := fc.sampledCalc(f)
	if err != nil {
		return nil, err
	}
	return fc.finishCalcCall(callee, args)
}

// sampledLibParams is the one parameter of the library function f, which Sample applies.
func (fc *funcCompiler) sampledLibParams(f funcValue) ([]string, error) {
	params, _ := runtime.LibraryFunctionParams(f.lib)
	if len(params) != 1 {
		return nil, fc.unsupported(fmt.Sprintf("Sample of %s, which takes %d arguments", f.lib, len(params)))
	}
	return params, nil
}

// sampledCalc compiles the calc f, which Sample applies to one value argument.
func (fc *funcCompiler) sampledCalc(f funcValue) (*Func, error) {
	if f.dyn.IsFn() {
		return nil, fc.unsupported("Sample of a function value chosen at run time")
	}
	params, err := fc.c.calcParams(f.sym)
	if err != nil {
		return nil, err
	}
	if len(params) != 1 || params[0].fn {
		return nil, fc.unsupported(fmt.Sprintf("Sample of %s, which does not take one value argument", fc.c.name(f.sym)))
	}
	return fc.c.compileCalcWith(f.sym, nil)
}

// sampledElemType is the element type of a domain sampled over f whose values fix none:
// f's declared parameter type, Real for a library function over any NumericalValue.
func (fc *funcCompiler) sampledElemType(f funcValue) (Type, error) {
	if f.dyn.IsFn() {
		return TypeInvalid, fc.unsupported("Sample of a function value chosen at run time")
	}
	if f.lib != "" {
		if _, err := fc.sampledLibParams(f); err != nil {
			return TypeInvalid, err
		}
		elem := TypeReal
		if declared, ok := fc.libParamType(f.sym); ok {
			elem = declared
		}
		op, why := libOpFor(f.lib, []Type{elem})
		if why != "" {
			return TypeInvalid, fc.unsupported(why)
		}
		return op.Operands()[0], nil
	}
	callee, err := fc.sampledCalc(f)
	if err != nil {
		return TypeInvalid, err
	}
	return callee.Params[0].Type.Elem(), nil
}

// libParamType is the scalar type the library function sym declares its one
// in-parameter with, if it is one the targets compile.
func (fc *funcCompiler) libParamType(sym *symbols.Symbol) (Type, bool) {
	body, _, err := calcDecl(sym.Decl)
	if err != nil {
		return TypeInvalid, false
	}
	for _, member := range unwrapped(body) {
		u, ok := member.(*ast.Usage)
		if !ok || u.Direction != ast.DirIn || !hasTyping(u) {
			continue
		}
		name, _ := ast.EffectiveName(u)
		typ, why := fc.c.typingOf(sym.Scope, u, name)
		if why != "" {
			return TypeInvalid, false
		}
		t, _, ok := scalarType(fc.c.name(typ))
		return t, ok
	}
	return TypeInvalid, false
}

// sampledFn is a SampledFunction held as two hidden locals: the domain values and the
// sampled calc's result at each; one a body expression declares is taken at each read (onDemand).
type sampledFn struct {
	dom, rng   string
	domT, rngT Type
	onDemand   *Sample
}

// sampledRead is `Domain(s)` or `Range(s)` of the SampledFunction s holds,
// spending the step reading s where an attribute holds it.
func (fc *funcCompiler) sampledRead(s *sampledFn, rangeRead, held bool) Expr {
	read := Var{Name: s.dom, T: s.domT}
	if rangeRead {
		read = Var{Name: s.rng, T: s.rngT}
	}
	var x Expr = fc.projection(read)
	if s.onDemand != nil {
		x = Sampled{S: *s.onDemand, In: x}
	}
	if held {
		return charged(1, x)
	}
	return x
}

const (
	sampledFunctionType = "SampledFunctions::SampledFunction"
	anythingType        = "Base::Anything"
	sampleCalc          = "SampledFunctions::Sample"
	sampleDomain        = "SampledFunctions::Domain"
	sampleRange         = "SampledFunctions::Range"
)

// sampleCall is node as an invocation of SampledFunctions::Sample, if it is one.
func (fc *funcCompiler) sampleCall(node ast.Node) (*ast.InvocationExpr, bool) {
	n, ok := node.(*ast.InvocationExpr)
	if !ok || n.Type == nil || n.Operand != nil {
		return nil, false
	}
	sym, ok := fc.c.resolver.ResolveQualified(fc.scope, n.Type)
	if !ok || !fc.c.resolver.Index().Library(sym) || fc.c.name(sym) != sampleCalc {
		return nil, false
	}
	return n, true
}

// compileSample compiles `Sample(calculation, domainValues)` into a Sample of
// two fresh locals: the domain is the sequence of samples taken (so null
// samples to `[]`, as the library's collect does) and the range the
// calculation at each, in order, failing at the first element that fails.
func (fc *funcCompiler) compileSample(n *ast.InvocationExpr) (Sample, error) {
	args, fargs, trailing, err := fc.bindArgs(n, sampleCalc, []paramDecl{{name: "calculation", fn: true}, {name: "domainValues"}})
	if err != nil {
		return Sample{}, err
	}
	if trailing > 0 {
		args[0].Value = fc.then(args[0].Value, trailing)
	}
	dom := args[0].Value
	if dom.Type() == TypeNull {
		elem, err := fc.sampledElemType(fargs[0])
		if err != nil {
			return Sample{}, err
		}
		dom = fc.retype(dom, elem.Seq())
	}
	if dom, err = fc.toMany(dom, dom.Type().Seq(), "argument for parameter \"domainValues\""); err != nil {
		return Sample{}, err
	}
	if err := fc.exactOperands("Sample", dom); err != nil {
		return Sample{}, err
	}
	x := fc.temp(dom.Type().Elem())
	at, err := fc.applyToOne(fargs[0], Var{Name: x.Name, T: x.Type})
	if err != nil {
		return Sample{}, err
	}
	if !at.Type().Scalar() {
		return Sample{}, fc.unsupported(fmt.Sprintf("Sample of a calc whose result is a %s, not a scalar", at.Type()))
	}
	fc.c.collections = true
	return Sample{Dom: fc.temp(dom.Type()).Name, Rng: fc.temp(at.Type().Seq()).Name, Seq: charged(1, dom), Body: Lambda{Params: []Param{x}, Body: at}, Steps: sampleSteps}, nil
}

// sampleSteps are the steps SampledFunctions::Sample's body spends: `new
// SampledFunction(samples = domainValues->collect { in x; … })` on entry, `new
// SamplePair(x, calculation(x))` before the calculation's own, each pair's
// materialization after it, and the SampledFunction's once all are collected.
var sampleSteps = SampleSteps{Enter: 4, Before: 4, After: 1, Done: 1}

// projectionSteps are the steps Domain or Range spends reading `fn.samples.domainValue`:
// the chain, read as one from `fn`, and `fn` itself.
const projectionSteps = 2

// temp is a fresh hidden local of type t.
func (fc *funcCompiler) temp(t Type) Param {
	fc.temps++
	return Param{Name: fmt.Sprintf("\x00%d", fc.temps), Type: t, Mult: MultOne}
}

// projection compiles `Domain(fn)` or `Range(fn)` over the sample's values held
// in seq: the library calc collects them into a fresh sequence, one frame deeper.
func (fc *funcCompiler) projection(seq Var) Expr {
	x := fc.temp(seq.T.Elem())
	return Framed{X: charged(projectionSteps, Fold{Op: SeqCollect, Seq: seq, Body: Lambda{Params: []Param{x}, Body: Var{Name: x.Name, T: x.Type}}, T: seq.T})}
}

// compileSampledDeclare declares an attribute holding a SampledFunction, which
// must be taken by Sample right there: its domain and range become two locals.
func (fc *funcCompiler) compileSampledDeclare(s lower.Declare) ([]Stmt, error) {
	if s.Syntax() == nil {
		return nil, fc.unsupported(fmt.Sprintf("attribute %s, a SampledFunction bound to no Sample", s.Name))
	}
	n, ok := fc.sampleCall(s.Syntax())
	if !ok {
		return nil, fc.unsupported(fmt.Sprintf("attribute %s, a SampledFunction bound to something other than `Sample(…)`", s.Name))
	}
	if u, isUsage := s.Declared().(*ast.Usage); isUsage {
		if m, err := fc.multOf(u, s.Name); err != nil {
			return nil, err
		} else if m != MultOne {
			return nil, fc.unsupported(fmt.Sprintf("attribute %s, a SampledFunction declaring a multiplicity", s.Name))
		}
	}
	sample, err := fc.compileSample(n)
	if err != nil {
		return nil, err
	}
	fc.env.bind(s.Name, binding{sampled: sampledFnOf(sample, false)})
	return []Stmt{sample}, nil
}

// compileSampledRead compiles `Domain(s)` or `Range(s)` of a SampledFunction:
// one held by an attribute, or taken by `Sample(…)` in the argument itself.
func (fc *funcCompiler) compileSampledRead(n *ast.InvocationExpr, fqn string) (Expr, error) {
	if n.Operand != nil {
		return nil, fc.unsupported(fmt.Sprintf("an invocation of %s with a receiver (`x->F()`)", fqn))
	}
	var arg ast.Node
	switch {
	case len(n.NamedArgs) == 1 && paramIndex([]string{"fn"}, n.NamedArgs[0].Name) == 0:
		arg = n.NamedArgs[0].Value
	case len(n.NamedArgs) == 0 && len(n.Args) == 1:
		arg = n.Args[0]
	default:
		return nil, fc.unsupported(fmt.Sprintf("%s takes 1 argument, %d given", fqn, len(n.Args)+len(n.NamedArgs)))
	}
	rangeRead := fqn == sampleRange
	if ref, ok := arg.(*ast.FeatureReference); ok && ref.Name != nil && len(ref.Name.Parts) == 1 && !ref.Name.Global {
		if b, ok := fc.env.lookup(ref.Name.Parts[0].Text); ok {
			if b.sampled == nil {
				return nil, fc.unsupported(fmt.Sprintf("%s of %s, which is not a SampledFunction", fqn, ref.Name.Parts[0].Text))
			}
			return fc.sampledRead(b.sampled, rangeRead, true), nil
		}
	}
	n, ok := fc.sampleCall(arg)
	if !ok {
		return nil, fc.unsupported(fmt.Sprintf("%s of something other than an attribute holding a SampledFunction or `Sample(…)` itself", fqn))
	}
	sample, err := fc.compileSample(n)
	if err != nil {
		return nil, err
	}
	return fc.sampledRead(sampledFnOf(sample, true), rangeRead, false), nil
}

// sampledFnOf is the SampledFunction the sample holds, taken once where declared or at each read.
func sampledFnOf(sample Sample, onDemand bool) *sampledFn {
	s := &sampledFn{dom: sample.Dom, rng: sample.Rng, domT: sample.DomType(), rngT: sample.RngType()}
	if onDemand {
		s.onDemand = &sample
	}
	return s
}
