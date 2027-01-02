package codegen

import (
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ErrUnsupported reports notation outside the compiled subset. The message
// names the construct so the model can be adjusted or run interpreted.
var ErrUnsupported = errors.New("not compilable")

// UnsupportedError is an ErrUnsupported with the construct and calc it was met in.
type UnsupportedError struct {
	Calc string
	What string
	// fails is set where the interpreter fails too, so What is not left out of a program.
	fails bool
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("%s: in calc %s: %s", ErrUnsupported, e.Calc, e.What)
}

func (e *UnsupportedError) Unwrap() error { return ErrUnsupported }

// Compiler lowers calc definitions to the codegen IR. One Compiler compiles one
// Program; the functions it produces are shared across calls within it.
type Compiler struct {
	model    *semantics.Model
	resolver *resolve.Resolver
	// funcs holds each calc once per tuple of function values it is specialized over.
	funcs map[specKey]*Func
	order []*Func
	// collections is set once any compiled value is a collection.
	collections bool
	// keys is the specialization each function compiles.
	keys  map[*Func]specKey
	entry specKey
	// nums are the Real-typed slots some write gives an Integer, compiled as
	// numbers of either kind; widened is set when a pass adds one.
	nums    map[slot]bool
	widened bool
	// omitted is why each attribute left out of a body ordering its steps does not compile;
	// omitting is set when a pass adds one, and attributes are those this pass compiled.
	omitted    map[ownAttribute]string
	omitting   bool
	attributes []compiledAttribute
	// unsets are the slots some write gives a value that may be unset.
	unsets map[slot]bool
	// enums are the enumerations compiled values are literals of, in the
	// order first met; literalNames is the printed form of every literal.
	enums        map[*symbols.Symbol]*Enum
	enumOrder    []*Enum
	literals     map[*symbols.Symbol]enumLiteral
	records      map[*symbols.Symbol]*Record
	recOrder     []*Record
	literalNames []string
	// fns are the function values met, kept across passes so their types are
	// stable; fnSlots are the cases each function-typed slot is widened to.
	fns     fnTables
	fnSlots map[slot]*FnSet
	// sets is set once a set is read: a sequence-holding feature then holds one
	// written to it as the sequence of its members.
	sets bool
	// pass counts the passes, so a closure case met in an earlier one is known.
	pass int
	// quantities are the quantity types met, one per unit and shape.
	quantities map[string]*Quantity
	// quantityArgs is the type of the quantity each call passes a parameter
	// declared by a quantity value type: a compiled calc takes one unit there.
	quantityArgs map[slot]Type
	// measure is the steps the interpreter spends reading a model-level object;
	// readSteps keeps them and firstReads is the slot of each the program reads.
	measure    ReadSteps
	readSteps  map[*symbols.Symbol]int64
	firstReads map[*symbols.Symbol]int
}

// slot is a Real-typed feature of one specialization: a parameter by name, a
// body-local attribute by declaration, or the result (neither).
type slot struct {
	key  specKey
	name string
	decl ast.Node
}

// ownAttribute is an attribute of a body ordering its steps, in the compiled function named fn:
// another specialization of the calc may compile a value this one does not.
type ownAttribute struct {
	fn   string
	decl ast.Node
}

// compiledAttribute is an ownAttribute and the statements declaring it.
type compiledAttribute struct {
	ownAttribute
	stmts []Stmt
}

// New returns a Compiler resolving names through resolver and typing through model.
func New(model *semantics.Model, resolver *resolve.Resolver) *Compiler {
	return &Compiler{model: model, resolver: resolver, nums: map[slot]bool{}, unsets: map[slot]bool{}, records: map[*symbols.Symbol]*Record{}, fnSlots: map[slot]*FnSet{}, literals: map[*symbols.Symbol]enumLiteral{}, omitted: map[ownAttribute]string{}}
}

// ReadSteps is the evaluation steps a run of the interpreter spends evaluating
// node in scope (runtime.Context.StepsEvaluating over a context of its own).
type ReadSteps func(node ast.Node, scope *symbols.Scope) (int64, error)

// MeasuringWith is c charging the read of a model-level object what measure reports.
func (c *Compiler) MeasuringWith(measure ReadSteps) *Compiler {
	c.measure, c.readSteps = measure, map[*symbols.Symbol]int64{}
	return c
}

// Compile compiles entry and every calc it invokes, transitively, for target.
// A Real-typed feature that may be given an Integer keeps its kind, as the
// interpreter's does, so compiling repeats until no further such feature is found.
func (c *Compiler) Compile(entry *symbols.Symbol, target Target) (*Program, error) {
	c.entry = specKeyOf(entry, nil)
	c.fns = newFnTables()
	for {
		c.funcs, c.order, c.keys, c.collections, c.widened = map[specKey]*Func{}, nil, map[*Func]specKey{}, false, false
		c.recOrder, c.quantityArgs, c.firstReads, c.attributes = nil, map[slot]Type{}, map[*symbols.Symbol]int{}, nil
		c.pass++
		fn, err := c.compileCalcWith(entry, nil)
		if err == nil {
			// A callee's attributes come first: once its own is left out, its caller may compile.
			for _, a := range c.attributes {
				c.omit(a.ownAttribute, deferredRefusal(a.stmts))
			}
		}
		if c.omitting {
			c.restart()
			return c.Compile(entry, target)
		}
		if c.widened {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, p := range fn.Params {
			if p.Type.MayUnset() {
				return nil, &UnsupportedError{Calc: fn.Name, What: fmt.Sprintf("parameter %s: a value that may be %s, which a command-line argument cannot state", p.Name, runtime.UnsetText)}
			}
		}
		if fn.Result.Elem().IsRec() {
			return nil, &UnsupportedError{Calc: fn.Name, What: fmt.Sprintf("result: a %s, a record, which a program cannot print: the interpreter names a data value by an object number that a compiled run does not reproduce", fn.Result)}
		}
		prog := &Program{Funcs: c.order, Enums: c.enumOrder, Records: c.recOrder, FnCases: c.fns.order, Entry: fn, Collections: c.collections, Target: target, FirstReads: len(c.firstReads)}
		prog.Print = quantityPrint(fn.Result, fn.HeldResult)
		if err := prog.eraseUnits(); err != nil {
			return nil, err
		}
		return prog, nil
	}
}

// restart drops all that compiling met but the attributes to leave out, which are then not met.
func (c *Compiler) restart() {
	fresh := New(c.model, c.resolver)
	fresh.measure, fresh.readSteps, fresh.omitted = c.measure, c.readSteps, c.omitted
	*c = *fresh
}

// omit leaves a out of the next pass where err refuses it in a pass that is otherwise complete.
func (c *Compiler) omit(a ownAttribute, err error) {
	var refused *UnsupportedError
	if !c.omitting && !c.widened && errors.As(err, &refused) && !refused.fails {
		c.omitted[a], c.omitting = refused.What, true
	}
}

// widen records that slot s needs a number with its kind or exact source.
func (c *Compiler) widen(s slot) {
	if !c.nums[s] {
		c.nums[s], c.widened = true, true
	}
}

// widenFn records that the function-typed slot s may hold the functions of t.
func (c *Compiler) widenFn(s slot, t Type) {
	if have := c.fnSlots[s]; have == nil || !fnSubset(t, FnType(have)) {
		if have != nil {
			t = c.fnUnion(t, FnType(have))
		}
		c.fnSlots[s], c.widened = t.Fns, true
	}
}

// slotted is b, declared by slot s, compiled as numbers once s may hold an
// Integer, and over every function some write gives it.
func (c *Compiler) slotted(b binding, s slot) binding {
	b.slot = &s
	if b.t.Elem() == TypeReal && c.nums[s] {
		b.t = numbers(b.t)
	}
	if fns := c.fnSlots[s]; b.t.Elem().IsFn() && fns != nil && !fnSubset(FnType(fns), b.t) {
		b.t = c.fnUnion(b.t, FnType(fns))
		if b.fn != nil {
			f := *b.fn
			f.dyn = b.t
			if v, ok := f.read.(Var); ok {
				f.read = Var{Name: v.Name, T: b.t}
			}
			b.fn = &f
		}
	}
	if c.unsets[s] && b.t.Scalar() {
		b.t = b.t.Unsettable()
	}
	return b
}

// numbers is the number type of t's shape.
func numbers(t Type) Type {
	if t.Many() {
		return TypeSeqNum
	}
	return TypeNum
}

// env is the lexical environment of a body: parameters and body-local variables,
// innermost block last.
type env struct {
	frames []map[string]binding
	// outer binds a name no frame binds, in a closure: one its enclosing body binds.
	outer func(string) (binding, bool)
}

// binding is the declared type of a variable, the range its elements are
// narrowed to and, for a collection, the multiplicity a write must satisfy and
// whether its elements are unique. A body-expression local is read on demand,
// so inline names its initializer. An `in calc` parameter is the function value
// fn it is specialized over, typed when that value is chosen at run time; an
// attribute holding a SampledFunction is sampled and has no type.
type binding struct {
	t      Type
	r      Range
	m      Mult
	unique bool
	// local is a body-local variable, which keeps a set bound to it a set.
	local bool
	// shaped holds a parameter or result in the shape its multiplicity gives it (Held).
	shaped  bool
	inline  Expr
	fn      *funcValue
	sampled *sampledFn
	// slot is the declaration a write widens, for a Real-typed binding.
	slot *slot
	// holds is the quantity value type the feature is declared by, which every
	// quantity written to it is held as; t is then the type of what was written.
	holds *symbols.Symbol
	// unread is why a body attribute in scope cannot be read, where it cannot.
	unread string
	// own is an attribute of a body ordering its steps, which no calc declared outside that body
	// reads; variable names what stores it, apart from an outer feature of its name.
	own      bool
	variable string
}

// stored is the variable holding the feature name, bound to b.
func (b binding) stored(name string) string {
	if b.variable != "" {
		return b.variable
	}
	return name
}

func (e *env) push()                    { e.frames = append(e.frames, map[string]binding{}) }
func (e *env) pop()                     { e.frames = e.frames[:len(e.frames)-1] }
func (e *env) bind(n string, b binding) { e.frames[len(e.frames)-1][n] = b }
func (e *env) lookup(n string) (binding, bool) {
	return e.find(n, func(binding) bool { return true })
}

// captured is the binding of n a calc declared in the calc body reads, wherever it is invoked.
func (e *env) captured(n string) (binding, bool) {
	return e.find(n, func(b binding) bool { return !b.own })
}

func (e *env) find(n string, visible func(binding) bool) (binding, bool) {
	for i := len(e.frames) - 1; i >= 0; i-- {
		if b, ok := e.frames[i][n]; ok && visible(b) {
			return b, true
		}
	}
	if e.outer != nil {
		return e.outer(n)
	}
	return binding{}, false
}

// funcCompiler compiles one calc body.
type funcCompiler struct {
	c     *Compiler
	fn    *Func
	key   specKey
	sym   *symbols.Symbol
	scope *symbols.Scope
	env   env
	// result is the return binding once a declaration or a return has fixed it.
	result binding
	temps  int
	// exactTemps is how the interpreter holds each hoisted temporary's value.
	exactTemps map[string]exactness
	// binary64Temps tracks hoisted TypeReal temps compiled as binary64 arithmetic.
	binary64Temps map[string]bool
	// constTemps is the exact value of each hoisted temporary that holds a literal.
	constTemps map[string]*big.Rat
	// outer is the body enclosing a closure; captured are the names the closure
	// reads from it, captureErr the first it cannot, and selfCalls is set once
	// the closure calls itself.
	outer      *funcCompiler
	captured   map[string]bool
	captureErr error
	selfCalls  bool
}

// resultWhere names the result in a multiplicity diagnostic.
const resultWhere = "result"

// The library functions the compiler and the library table both name.
const (
	fnBaseToString = "BaseFunctions::ToString"
	fnRealFloor    = "RealFunctions::floor"
	fnRealRound    = "RealFunctions::round"
)

// paramWhere names a parameter's binding in a multiplicity diagnostic.
func paramWhere(name string) string { return fmt.Sprintf("argument for parameter %q", name) }

// compileCalcWith compiles the calc sym with its `in calc` parameters bound, in
// declaration order, to the function values fargs; each distinct tuple is a
// function of its own, so a call through such a parameter is a direct call.
func (c *Compiler) compileCalcWith(sym *symbols.Symbol, fargs []funcValue) (*Func, error) {
	if sym == nil || sym.Decl == nil {
		return nil, &UnsupportedError{Calc: "?", What: "no declaration"}
	}
	if fn, ok := c.funcs[specKeyOf(sym, fargs)]; ok {
		return fn, nil
	}
	return c.compileBody(sym, fargs, nil)
}

// compileBody compiles the calc sym over fargs or, as a closure, over the
// bindings it reads from the body outer compiles.
func (c *Compiler) compileBody(sym *symbols.Symbol, fargs []funcValue, outer *funcCompiler) (*Func, error) {
	key := specKeyOf(sym, fargs)
	body, rels, err := calcDecl(sym.Decl)
	if err != nil {
		return nil, &UnsupportedError{Calc: c.name(sym), What: err.Error()}
	}
	if u, ok := sym.Decl.(*ast.Usage); ok && u.Direction != ast.DirNone {
		return nil, &UnsupportedError{Calc: c.name(sym), What: "an `in calc` parameter invoked outside the body of the calc declaring it"}
	}
	if len(rels) > 0 {
		if outer != nil {
			return nil, &UnsupportedError{Calc: c.name(sym), What: "a calc declared in a body that specializes another calc"}
		}
		return c.compileInheriting(sym, body, rels, fargs)
	}

	fn := &Func{Name: c.name(sym), Ident: specIdent(sym, fargs)}
	if outer != nil {
		key = closureKey(sym, outer.fn)
		fn.Ident += "_in_" + outer.fn.Ident
	}
	// Registered before the body is compiled so recursion finds it; the result
	// type of a recursive call is fixed by an earlier return (see compileCall).
	c.funcs[key] = fn
	c.keys[fn] = key
	c.order = append(c.order, fn)
	if outer == nil {
		return fn, c.compileFunc(fn, key, sym, body, fargs, nil, nil)
	}
	// A closure calling itself before it has captured all it reads is compiled
	// again with those captures bound from the start.
	c.fns.open[fn] = true
	defer delete(c.fns.open, fn)
	var seed []Param
	for {
		fn.Params, fn.Captured, fn.Run = nil, 0, ""
		fc, err := c.compileFuncWith(fn, key, sym, body, fargs, outer, seed)
		if err != nil {
			return nil, err
		}
		if !fc.selfCalls || fn.Captured == len(seed) {
			return fn, nil
		}
		seed = slices.Clone(fn.Params[len(fn.Params)-fn.Captured:])
	}
}

// compileFunc compiles the body of fn, the calc sym over fargs.
func (c *Compiler) compileFunc(fn *Func, key specKey, sym *symbols.Symbol, body []ast.Node, fargs []funcValue, outer *funcCompiler, seed []Param) error {
	_, err := c.compileFuncWith(fn, key, sym, body, fargs, outer, seed)
	return err
}

// compileFuncWith compiles the body of fn; a closure's reads of its enclosing
// body's bindings resolve through outer, those in seed bound first.
func (c *Compiler) compileFuncWith(fn *Func, key specKey, sym *symbols.Symbol, body []ast.Node, fargs []funcValue, outer *funcCompiler, seed []Param) (*funcCompiler, error) {
	fc := &funcCompiler{c: c, fn: fn, key: key, sym: sym, scope: sym.Scope, outer: outer, captured: map[string]bool{}}
	fc.env.push()
	nextFn := 0
	for _, member := range unwrapped(body) {
		u, ok := member.(*ast.Usage)
		if !ok {
			continue
		}
		if u.Direction != ast.DirIn && u.Direction != ast.DirInOut {
			continue
		}
		name, _ := ast.EffectiveName(u)
		if name == "" {
			return nil, fc.unsupported("an unnamed parameter")
		}
		if u.Value != nil {
			return nil, fc.unsupported(fmt.Sprintf("parameter %s has a default value", name))
		}
		if u.Kind == ast.UsageCalc {
			switch {
			case outer != nil:
				return nil, fc.unsupported(fmt.Sprintf("parameter %s of a calc declared in a body binds a function value", name))
			case nextFn == len(fargs):
				return nil, fc.unsupported(fmt.Sprintf("parameter %s binds a function value, which a program cannot take on its command line", name))
			}
			f := fargs[nextFn]
			nextFn++
			if !f.dyn.IsFn() {
				fc.env.bind(name, binding{fn: &f})
				continue
			}
			// A function value chosen at run time is passed as one.
			f.read = Var{Name: name, T: f.dyn}
			fn.Params = append(fn.Params, Param{Name: name, Type: f.dyn, Mult: MultOne})
			fc.env.bind(name, binding{t: f.dyn, m: MultOne, fn: &f})
			continue
		}
		b, quantity, err := fc.quantityParam(sym.Scope, u, name)
		if err != nil {
			return nil, err
		}
		if quantity {
			fn.Params = append(fn.Params, Param{Name: name, Type: b.t, Mult: MultOne, holds: b.holds})
			fc.env.bind(name, b)
			continue
		}
		if b, err = fc.declaredBinding(sym.Scope, u, name); err != nil {
			return nil, err
		}
		if key == c.entry && b.t.Elem().IsRec() {
			return nil, fc.unsupported(fmt.Sprintf("parameter %s takes a %s, a record, which a program cannot take on its command line", name, b.t))
		}
		s := slot{key: key, name: name}
		if key == c.entry && b.t.Elem() == TypeReal {
			// A program reads a Real argument in either notation, as the interpreter does.
			c.nums[s] = true
		}
		b = c.slotted(b, s)
		fn.Params = append(fn.Params, Param{Name: name, Type: b.t, Range: b.r, Mult: b.m, Unique: b.unique, Held: true})
		fc.env.bind(name, b)
	}
	if nextFn != len(fargs) {
		return nil, fc.unsupported(fmt.Sprintf("%d function values bound to %d `in calc` parameters", len(fargs), nextFn))
	}
	if fn.self != nil {
		self := binding{t: RecType(fn.self), m: MultOne}
		fn.Params = append(fn.Params, Param{Name: selfParam, Type: self.t, Mult: MultOne})
		fc.env.bind(selfParam, self)
	}
	if outer != nil {
		for _, p := range seed {
			b, ok := outer.env.captured(p.Name)
			if !ok {
				return nil, fc.unsupported(fmt.Sprintf("%s, which it reads, is no longer bound", p.Name))
			}
			fc.capture(p.Name, b)
		}
		fc.env.outer = func(name string) (binding, bool) {
			b, ok := outer.env.captured(name)
			if !ok {
				return binding{}, false
			}
			return fc.capture(name, b)
		}
	}

	stmts := lower.CalcBodyWith(sym.Decl, body, sym.Scope, fc.c.resolver)
	if !lower.Returns(stmts) {
		return nil, fc.unsupported("a calc that binds `out` features rather than returning a value")
	}
	if declared, err := fc.declaredResult(sym, body); err != nil {
		return nil, err
	} else if fc.result = declared; declared.t != TypeInvalid {
		fn.Result = declared.t
		if declared.t.Concrete().Scalar() {
			fn.ResultRange = declared.r
		}
	}
	compiled, err := fc.compileBlock(stmts)
	if fc.captureErr != nil {
		return nil, fc.captureErr
	}
	if err != nil {
		return nil, err
	}
	if fc.result.t == TypeInvalid {
		return nil, fc.unsupported("the result type could not be inferred")
	}
	fn.Result = fc.result.t
	fn.Body = compiled
	return fc, nil
}

// calcDecl is the body and the declared relationships of a calc def or a calc
// usage; any other declaration is not a calc.
func calcDecl(decl ast.Node) ([]ast.Node, []*ast.Relationship, error) {
	switch d := decl.(type) {
	case *ast.Definition:
		if d.Kind == ast.DefCalc {
			return d.Members, d.Relationships, nil
		}
	case *ast.Usage:
		if d.Kind == ast.UsageCalc {
			return d.Members, d.Relationships, nil
		}
	}
	return nil, nil, errors.New("not a calc def or calc usage")
}

// compileInheriting compiles a calc that specializes or is typed by another.
// The interpreter flattens parameters and body along the chain of calc
// supertypes; a calc adding no member of its own is that chain's one other
// calc, so it compiles to that calc's function. Anything richer is refused.
func (c *Compiler) compileInheriting(sym *symbols.Symbol, body []ast.Node, rels []*ast.Relationship, fargs []funcValue) (*Func, error) {
	parent, err := c.inheritedCalc(sym, body, rels)
	if err != nil {
		return nil, err
	}
	if specKeyOf(sym, fargs) == c.entry {
		c.entry = specKeyOf(parent, fargs)
	}
	if err := c.inheritQuantities(specKeyOf(sym, fargs), specKeyOf(parent, fargs)); err != nil {
		return nil, err
	}
	fn, err := c.compileCalcWith(parent, fargs)
	if err != nil {
		return nil, err
	}
	c.funcs[specKeyOf(sym, fargs)] = fn
	return fn, nil
}

// inheritedCalc is the one compiled calc a member-less calc specializing or
// typed by another compiles as.
func (c *Compiler) inheritedCalc(sym *symbols.Symbol, body []ast.Node, rels []*ast.Relationship) (*symbols.Symbol, error) {
	var parent *symbols.Symbol
	for _, super := range c.model.DirectSupertypes(sym) {
		if super == nil || !isCalc(super.Decl) || c.resolver.Index().Library(super) {
			continue
		}
		if parent != nil && parent != super {
			return nil, &UnsupportedError{Calc: c.name(sym), What: "a calc inheriting from several calcs"}
		}
		parent = super
	}
	if parent == nil {
		return nil, &UnsupportedError{Calc: c.name(sym), What: "a calc declaring `" + rels[0].Kind.String() + "` of something that is not a compiled calc"}
	}
	if len(unwrapped(body)) > 0 {
		return nil, &UnsupportedError{Calc: c.name(sym), What: "a calc declaring `" + rels[0].Kind.String() + "` and members of its own; redefinition of inherited parameters and body is not compiled"}
	}
	return parent, nil
}

func isCalc(decl ast.Node) bool {
	_, _, err := calcDecl(decl)
	return err == nil
}

// declaredResult is the binding the `return` parameter declares, of type
// TypeInvalid when the value returned fixes it; its multiplicity still holds.
func (fc *funcCompiler) declaredResult(sym *symbols.Symbol, body []ast.Node) (binding, error) {
	for _, member := range unwrapped(body) {
		u, ok := member.(*ast.Usage)
		if !ok || !(u.IsResult || u.Direction == ast.DirOut) {
			continue
		}
		if u.Direction == ast.DirOut && !u.IsResult {
			return binding{}, fc.unsupported("an `out` parameter")
		}
		name, _ := ast.EffectiveName(u)
		if !hasTyping(u) {
			if m, err := fc.multOf(u, "the result"); err != nil {
				return binding{}, err
			} else if m != MultOne {
				return binding{}, fc.unsupported("an untyped result declaring a multiplicity")
			}
			held, err := fc.resultHeld(sym.Scope, u)
			if err != nil {
				return binding{}, err
			}
			if held {
				// The value fixes the count; one is held as a one-element sequence.
				unique, err := fc.uniqueOf(sym.Scope, u, name)
				if err != nil {
					return binding{}, err
				}
				return binding{m: MultAny, shaped: true, unique: unique}, nil
			}
			return binding{m: MultOne}, nil
		}
		if anything, err := fc.typedAnything(sym.Scope, u, name); err != nil {
			return binding{}, err
		} else if anything {
			m, err := fc.multOf(u, resultWhere)
			if err != nil {
				return binding{}, err
			}
			if fc.fn.HeldResult, err = fc.resultHeld(sym.Scope, u); err != nil {
				return binding{}, err
			}
			b := binding{m: m, shaped: true}
			if m != MultOne {
				if b.unique, err = fc.uniqueOf(sym.Scope, u, name); err != nil {
					return binding{}, err
				}
			}
			return b, nil
		}
		if holds, err := fc.holdsQuantity(sym.Scope, u, resultWhere); err != nil {
			return binding{}, err
		} else if holds != nil {
			if fc.fn.HeldResult, err = fc.resultHeld(sym.Scope, u); err != nil {
				return binding{}, err
			}
			return binding{m: MultOne, shaped: true, holds: holds}, nil
		}
		b, err := fc.declaredBinding(sym.Scope, u, name)
		if err != nil {
			return binding{}, err
		}
		if fc.fn.HeldResult, err = fc.resultHeld(sym.Scope, u); err != nil {
			return binding{}, err
		}
		b.shaped = true
		return fc.c.slotted(b, slot{key: fc.key}), nil
	}
	// No owned result: the inherited one, ultimately Evaluation::result `[0..*]`,
	// holds the value in that shape.
	held := true
	if inherited := fc.c.model.ResultParameterOf(sym); inherited != nil {
		m, err := fc.multFromRange(fc.c.model.EffectiveParameterRange(inherited), resultWhere)
		if err != nil {
			return binding{}, err
		}
		held = m.MultiValued()
	}
	return binding{m: MultAny, shaped: held}, nil
}

// resultHeld reports a result that states no multiplicity and whose effective one
// is multi-valued: the compiled value stays the scalar the body computes, held
// as a one-element sequence when it leaves the program (Func.HeldResult).
func (fc *funcCompiler) resultHeld(scope *symbols.Scope, u *ast.Usage) (bool, error) {
	if _, stated := fc.c.model.RangeOf(u.Multiplicity); stated {
		return false, nil
	}
	sym := fc.symbolOf(scope, u, resultWhere)
	if sym == nil || !semantics.IsParameter(sym) {
		return false, nil
	}
	m, err := fc.multFromRange(fc.c.model.EffectiveParameterRange(sym), resultWhere)
	if err != nil {
		return false, err
	}
	return m.MultiValued(), nil
}

// typedAnything reports a usage typed by Base::Anything, which classifies every
// value, so its initializer fixes the compiled type.
func (fc *funcCompiler) typedAnything(scope *symbols.Scope, u *ast.Usage, name string) (bool, error) {
	if !hasTyping(u) {
		return false, nil
	}
	typ, err := fc.typingOf(scope, u, name)
	if err != nil {
		return false, err
	}
	return fc.c.name(typ) == anythingType, nil
}

// multOf is the multiplicity a usage declares, `[1]` when it declares none.
func (fc *funcCompiler) multOf(u *ast.Usage, what string) (Mult, error) {
	rng, ok := fc.c.model.RangeOf(u.Multiplicity)
	if !ok {
		return MultOne, nil
	}
	return fc.multFromRange(rng, what)
}

// multFromRange is rng as a compiled multiplicity.
func (fc *funcCompiler) multFromRange(rng semantics.Range, what string) (Mult, error) {
	bound := func(b semantics.Bound) (int64, error) {
		switch {
		case b.Infinite:
			return -1, nil
		case !b.Known:
			return 0, fc.unsupported(what + " declares a multiplicity that is not a literal")
		}
		return b.Value, nil
	}
	lo, err := bound(rng.Lower)
	if err != nil {
		return Mult{}, err
	}
	hi, err := bound(rng.Upper)
	if err != nil {
		return Mult{}, err
	}
	if lo < 0 {
		return Mult{}, fc.unsupported(what + " declares an infinite lower bound")
	}
	return Mult{Lower: lo, Upper: hi}, nil
}

// declaredBinding is the binding a typed usage declares: a scalar for `[1]`,
// otherwise a collection of the declared multiplicity.
func (fc *funcCompiler) declaredBinding(scope *symbols.Scope, u *ast.Usage, name string) (binding, error) {
	t, r, err := fc.declaredType(scope, u, name)
	if err != nil {
		return binding{}, err
	}
	m, err := fc.multOf(u, name)
	if err != nil {
		return binding{}, err
	}
	if m == MultOne {
		return binding{t: t, r: r, m: m}, nil
	}
	unique, err := fc.uniqueOf(scope, u, name)
	if err != nil {
		return binding{}, err
	}
	fc.c.collections = true
	return binding{t: t.Seq(), r: r, m: m, unique: unique}, nil
}

// uniqueOf is the effective uniqueness of the feature a usage declares: what
// the interpreter checks when the feature is written (semantics.Model.IsUnique).
func (fc *funcCompiler) uniqueOf(scope *symbols.Scope, u *ast.Usage, name string) (bool, error) {
	if sym := fc.symbolOf(scope, u, name); sym != nil {
		return fc.c.model.IsUnique(sym), nil
	}
	if name == "" {
		name = resultWhere
	}
	return false, fc.unsupported(fmt.Sprintf("%s: the declaration does not resolve in its scope", name))
}

// symbolOf is the symbol a usage declares in scope, nil where none resolves.
func (fc *funcCompiler) symbolOf(scope *symbols.Scope, u *ast.Usage, name string) *symbols.Symbol {
	if sym, ok := fc.c.resolver.LookupName(scope, name); ok && sym != nil && sym.Decl == u {
		return sym
	}
	// An anonymous `return` is declared without a name to look up.
	for s := scope; s != nil; s = s.Parent() {
		for _, sym := range s.AllMembers() {
			if sym.Decl == u {
				return sym
			}
		}
	}
	return nil
}

// inheritsShape reports a usage redefining or subsetting another feature, whose type,
// multiplicity and uniqueness it may take from that feature rather than state.
func inheritsShape(u *ast.Usage) bool {
	for _, r := range u.Relationships {
		if r != nil && (r.Kind == ast.RelRedefines || r.Kind == ast.RelSubsets) {
			return true
		}
	}
	return false
}

func hasTyping(u *ast.Usage) bool {
	for _, r := range u.Relationships {
		if r != nil && r.Kind == ast.RelTyping {
			return true
		}
	}
	return false
}

// typingOf resolves the one type a usage is typed by.
func (fc *funcCompiler) typingOf(scope *symbols.Scope, u *ast.Usage, name string) (*symbols.Symbol, error) {
	typ, why := fc.c.typingOf(scope, u, name)
	if why != "" {
		return nil, fc.unsupported(why)
	}
	return typ, nil
}

// typingOf resolves the one type a usage is typed by, or says why it cannot.
func (c *Compiler) typingOf(scope *symbols.Scope, u *ast.Usage, name string) (*symbols.Symbol, string) {
	var typ *symbols.Symbol
	for _, r := range u.Relationships {
		if r == nil || r.Kind != ast.RelTyping || r.Target == nil {
			continue
		}
		target := r.Target
		if fr, ok := target.(*ast.FeatureReference); ok {
			target = fr.Name
		}
		qn, ok := target.(*ast.QualifiedName)
		if !ok {
			return nil, fmt.Sprintf("%s: typing by an expression", name)
		}
		resolved, ok := c.resolver.ResolveQualified(scope, qn)
		if !ok {
			return nil, fmt.Sprintf("%s: type %s does not resolve", name, qn.Text())
		}
		if typ != nil {
			return nil, fmt.Sprintf("%s is typed more than once", name)
		}
		typ = resolved
	}
	if typ == nil {
		return nil, fmt.Sprintf("%s declares no type", name)
	}
	return typ, ""
}

// declaredType resolves the scalar type a usage is typed by, and its range.
func (fc *funcCompiler) declaredType(scope *symbols.Scope, u *ast.Usage, name string) (Type, Range, error) {
	typ, err := fc.typingOf(scope, u, name)
	if err != nil {
		return TypeInvalid, RangeAny, err
	}
	t, r, why := fc.valueType(typ)
	if why != "" {
		return TypeInvalid, RangeAny, fc.unsupported(fmt.Sprintf("%s: %s", name, why))
	}
	return t, r, nil
}

// valueType is the compiled representation of the values typ classifies and
// the range a write to it is checked against, or why it has none.
func (fc *funcCompiler) valueType(typ *symbols.Symbol) (Type, Range, string) {
	if typ.Kind == symbols.SymbolEnumerationDef {
		e, why := fc.c.enumOf(typ)
		if why != "" {
			return TypeInvalid, RangeAny, why
		}
		return EnumType(e), RangeAny, ""
	}
	if typ.Kind == symbols.SymbolAttributeDef && !fc.c.resolver.Index().Library(typ) {
		r, why := fc.recordOf(typ)
		if why != "" {
			return TypeInvalid, RangeAny, why
		}
		return RecType(r), RangeAny, ""
	}
	t, r, ok := scalarType(fc.c.name(typ))
	if !ok && collectionKinds[fc.c.name(typ)] {
		return TypeInvalid, RangeAny, fmt.Sprintf("type %s holds elements of any type; a compiled collection is a definition specializing it that redefines `elements` with the type they have", fc.c.name(typ))
	}
	if !ok && fc.quantityDeclared(typ) {
		return TypeInvalid, RangeAny, fmt.Sprintf("type %s holds quantities here; a quantity is compiled as a calc's `[1]` parameter, result or body-local attribute, whose value fixes its unit", fc.c.name(typ))
	}
	if !ok {
		return TypeInvalid, RangeAny, fmt.Sprintf("type %s is not Integer, Real, Boolean, String or an enumeration", fc.c.name(typ))
	}
	if t == TypeString {
		fc.c.collections = true
	}
	return t, r, ""
}

// scalarType maps a library data type to the compiled representation and the
// range a write to it is checked against.
func scalarType(fqn string) (Type, Range, bool) {
	switch fqn {
	case "ScalarValues::Integer":
		return TypeInt, RangeAny, true
	case "ScalarValues::Natural":
		return TypeInt, RangeNatural, true
	case "ScalarValues::Positive":
		return TypeInt, RangePositive, true
	case "ScalarValues::Real":
		return TypeReal, RangeAny, true
	case "ScalarValues::Boolean":
		return TypeBool, RangeAny, true
	case "ScalarValues::String":
		return TypeString, RangeAny, true
	}
	return TypeInvalid, RangeAny, false
}

// compileSteps compiles a block whose steps run in the order they are declared. A flow
// of its own (an accept, a performed action, a stated succession) is refused, not dropped.
func (fc *funcCompiler) compileSteps(block lower.Block) ([]Stmt, error) {
	graph := block.Graph
	if graph == nil {
		return fc.compileBlock(block.Statements)
	}
	if graph.Waits() {
		return nil, fc.unsupported("an accept, which waits for a message")
	}
	if graph.PassesValues() {
		return nil, fc.unsupported("a flow between the pins of action nodes")
	}
	ids := graph.NodeIDs()
	for i, id := range ids {
		if len(graph.BodyOf(id)) == 0 {
			return nil, fc.unsupported("a node of a token flow that is no statement: a performed action or a control node")
		}
		if graph.StatesMultiplicity(id) {
			return nil, fc.unsupported("an action node stating how many times it is performed")
		}
		for _, edge := range graph.EdgesOf(id) {
			next := i+1 < len(ids) && edge.TargetID == ids[i+1]
			if !next || edge.Guarded() || edge.Probability != nil || edge.Else || edge.Carries {
				return nil, fc.unsupported("a token flow ordering its steps other than as they are declared")
			}
		}
	}
	decls, err := fc.compileAttributes(block.Declarations())
	if err != nil {
		return nil, err
	}
	steps, err := fc.compileBlock(block.Steps())
	return append(decls, steps...), err
}

// compileAttributes declares the attributes of a body ordering its steps. One that does not
// compile is left out and refused where it is read, so one nothing reads refuses no program.
func (fc *funcCompiler) compileAttributes(decls []lower.Statement) ([]Stmt, error) {
	if err := fc.failingAttribute(decls); err != nil {
		return nil, err
	}
	for _, stmt := range decls {
		if d, ok := stmt.(lower.Declare); ok {
			fc.env.bind(d.Name, binding{own: true, unread: "read before its value is computed"})
		}
	}
	var out []Stmt
	for _, stmt := range decls {
		d, ok := stmt.(lower.Declare)
		if !ok {
			continue
		}
		if !d.Valued() {
			fc.env.bind(d.Name, binding{own: true, unread: "declared without a value in a body ordering its steps"})
			continue
		}
		attr := ownAttribute{fn: fc.fn.Ident, decl: d.Declared()}
		if why, ok := fc.c.omitted[attr]; ok {
			fc.env.bind(d.Name, binding{own: true, unread: "which does not compile: " + why})
			continue
		}
		compiled, err := fc.compileDeclare(d)
		if err != nil {
			fc.c.omit(attr, err)
			return nil, err
		}
		compiled = fc.ownVariable(d.Name, compiled)
		fc.c.attributes = append(fc.c.attributes, compiledAttribute{attr, compiled})
		out = append(out, compiled...)
		if d.Binding {
			// A `=` value follows what it reads, which the compiled variable does not.
			fc.env.bind(d.Name, binding{own: true, unread: "bound with `=` in a body ordering its steps"})
		}
	}
	return out, nil
}

// ownVariable stores the attribute name, which compiled declares, in a variable of its own.
func (fc *funcCompiler) ownVariable(name string, compiled []Stmt) []Stmt {
	b, _ := fc.env.lookup(name)
	b.own = true
	for i, s := range compiled {
		if d, ok := s.(Declare); ok {
			d.Name = fc.temp(d.T).Name
			b.variable, compiled[i] = d.Name, d
			if b.fn != nil {
				b.fn = &funcValue{dyn: b.fn.dyn, read: Var{Name: d.Name, T: d.T}}
			}
		}
	}
	fc.env.bind(name, b)
	return compiled
}

func (fc *funcCompiler) compileBlock(stmts []lower.Statement) ([]Stmt, error) {
	var out []Stmt
	for _, s := range stmts {
		if d, ok := s.(lower.Declare); ok {
			declared, err := fc.compileDeclare(d)
			if err != nil {
				return nil, err
			}
			out = append(out, declared...)
			continue
		}
		compiled, err := fc.compileStmt(s)
		if err != nil {
			return nil, err
		}
		if compiled != nil {
			out = append(out, compiled)
		}
	}
	return out, nil
}

func (fc *funcCompiler) compileStmt(s lower.Statement) (Stmt, error) {
	switch s := s.(type) {
	case lower.Assign:
		if s.Chain != nil {
			return nil, fc.unsupported("assignment through a feature chain")
		}
		b, ok := fc.env.lookup(s.Target)
		if !ok {
			return nil, fc.unsupported(fmt.Sprintf("assignment to %s, which the body does not declare", s.Target))
		}
		if b.unread != "" {
			return nil, fc.unsupported(fmt.Sprintf("assignment to attribute %s, %s", s.Target, b.unread))
		}
		if b.fn != nil && (b.slot == nil || fc.captured[s.Target]) {
			return nil, fc.unsupported(fmt.Sprintf("assignment to %s, an `in calc` parameter", s.Target))
		}
		if fc.captured[s.Target] {
			return nil, fc.unsupported(fmt.Sprintf("assignment to %s, a binding of the body enclosing %s", s.Target, fc.fn.Name))
		}
		if b.sampled != nil {
			return nil, fc.unsupported(fmt.Sprintf("assignment to %s, an attribute holding a SampledFunction", s.Target))
		}
		v, err := fc.compileExpr(s.Syntax())
		if err != nil {
			return nil, err
		}
		v, err = fc.bind(v, b, s.Target, "assignment to "+s.Target)
		if err != nil {
			return nil, err
		}
		if b.t.Many() {
			return Assign{Name: b.stored(s.Target), Value: v}, nil
		}
		return Assign{Name: b.stored(s.Target), Range: b.r, Value: v}, nil
	case lower.If:
		cond, err := fc.compileBool(s.ConditionSyntax(), "condition of if", failStmtCondition("if"))
		if err != nil {
			return nil, err
		}
		fc.env.push()
		then, err := fc.compileSteps(s.Then)
		fc.env.pop()
		if err != nil {
			return nil, err
		}
		var els []Stmt
		if s.Else != nil {
			fc.env.push()
			els, err = fc.compileSteps(*s.Else)
			fc.env.pop()
			if err != nil {
				return nil, err
			}
		}
		return If{Cond: cond, Then: then, Else: els}, nil
	case lower.Loop:
		return fc.compileLoop(s)
	case lower.Return:
		v, err := fc.compileExpr(s.Syntax())
		if err != nil {
			return nil, err
		}
		if fc.result.holds != nil {
			if v, err = fc.heldAs(fc.need(v), fc.result.holds, resultWhere); err != nil {
				return nil, err
			}
		}
		if fc.result.t == TypeInvalid {
			if v.Type() == TypeNull {
				return nil, fc.unsupported("a return of null from a calc declaring no result type")
			}
			t := v.Type().Seq()
			if fc.result.m == MultOne {
				t = v.Type().Elem()
			}
			fc.result = fc.c.slotted(binding{t: t, m: fc.result.m, unique: fc.result.unique, shaped: fc.result.shaped, holds: fc.result.holds}, slot{key: fc.key})
			fc.fn.Result = fc.result.t
		}
		v, err = fc.bind(v, fc.result, resultWhere, resultWhere)
		if err != nil {
			return nil, err
		}
		return Return{Value: v}, nil
	case lower.Block:
		fc.env.push()
		body, err := fc.compileSteps(s)
		fc.env.pop()
		if err != nil {
			return nil, err
		}
		return If{Cond: BoolLit{Value: true}, Then: body}, nil
	case lower.Unsupported:
		return nil, fc.unsupported(s.Description)
	case lower.DeclareUsage:
		if u := s.Declared(); u != nil && u.Kind == ast.UsageCalc {
			// A body-local calc is compiled where it is read or invoked.
			return nil, nil
		}
		return nil, fc.unsupported("a body-local calc usage")
	case lower.Effect:
		return nil, fc.unsupported("a statement acting outside the calc")
	case lower.Send:
		return nil, fc.unsupported("a send, which posts a message outside the calc")
	default:
		return nil, fc.unsupported(fmt.Sprintf("statement %T", s))
	}
}

// compileDeclare declares a body-local attribute. Its binding is a scalar only
// when it is declared `[1]` and initialized with a scalar: an unbound attribute
// is null, and an initializer's shape is kept whatever the declaration says.
func (fc *funcCompiler) compileDeclare(s lower.Declare) ([]Stmt, error) {
	u, _ := s.Declared().(*ast.Usage)
	var declared binding
	if u != nil && inheritsShape(u) {
		return nil, fc.unsupported(fmt.Sprintf("attribute %s redefines or subsets a feature, inheriting a shape it does not state", s.Name))
	}
	// An omitted multiplicity keeps the initializer's count; a stated one is checked.
	multStated := false
	if u != nil {
		_, multStated = fc.c.model.RangeOf(u.Multiplicity)
	}
	if u != nil && hasTyping(u) {
		typ, err := fc.typingOf(s.Scope, u, s.Name)
		if err != nil {
			return nil, err
		}
		switch fc.c.name(typ) {
		case sampledFunctionType:
			return fc.compileSampledDeclare(s)
		case anythingType:
			if s.Syntax() == nil {
				return nil, fc.unsupported(fmt.Sprintf("attribute %s is typed by %s and has no value", s.Name, anythingType))
			}
		default:
			if fc.quantityDeclared(typ) {
				return fc.declareQuantity(s, u, typ)
			}
			b, err := fc.declaredBinding(s.Scope, u, s.Name)
			if err != nil {
				return nil, err
			}
			declared = fc.c.slotted(b, slot{key: fc.key, decl: u})
		}
	} else if _, ok := fc.sampleCall(s.Syntax()); ok {
		return fc.compileSampledDeclare(s)
	}
	if s.Syntax() == nil {
		if declared.t == TypeInvalid {
			return nil, fc.unsupported(fmt.Sprintf("attribute %s has neither a type nor a value", s.Name))
		}
		declared.t = declared.t.Seq()
		declared.local = true
		fc.c.collections = true
		fc.env.bind(s.Name, declared)
		return []Stmt{Declare{Name: s.Name, T: declared.t}}, nil
	}
	v, err := fc.compileExpr(s.Syntax())
	if err != nil {
		return nil, err
	}
	if declared.t == TypeInvalid {
		if declared, err = fc.inferredBinding(s, u, v, multStated); err != nil {
			return nil, err
		}
		if declared.t.Elem().IsFn() && u != nil {
			declared = fc.c.slotted(declared, slot{key: fc.key, decl: u})
		}
	}
	if declared.t.Scalar() && declared.t.IsFn() {
		// An attribute holding one function value can be invoked.
		declared.fn = &funcValue{dyn: declared.t, read: Var{Name: s.Name, T: declared.t}}
	}
	if declared.t.Scalar() && !v.Type().Scalar() && !v.Type().MayUnset() {
		declared.t = declared.t.Seq()
		fc.c.collections = true
	}
	declared.local = true
	checked := binding{t: declared.t, r: declared.r, m: MultAny, unique: declared.unique, slot: declared.slot, local: true}
	if multStated {
		checked.m = declared.m
	}
	init, err := fc.bind(v, checked, "", "declaration of "+s.Name)
	if err != nil {
		return nil, fc.unsupported(fmt.Sprintf("a %s bound to %s, which is %s", v.Type(), s.Name, declared.t))
	}
	fc.env.bind(s.Name, declared)
	if declared.t.Many() {
		return []Stmt{Declare{Name: s.Name, T: declared.t, Init: init}}, nil
	}
	return []Stmt{Declare{Name: s.Name, T: declared.t, Range: declared.r, Init: init}}, nil
}

// inferredBinding types an untyped body-local attribute from its initializer,
// checking a stated multiplicity against the value's shape.
func (fc *funcCompiler) inferredBinding(s lower.Declare, u *ast.Usage, v Expr, multStated bool) (binding, error) {
	if v.Type() == TypeNull {
		return binding{}, fc.unsupported(fmt.Sprintf("attribute %s is null and declares no type", s.Name))
	}
	declared := binding{t: v.Type(), m: MultAny}
	if v.Type().Many() {
		declared.m = MultOne
	}
	if u == nil {
		return declared, nil
	}
	if !v.Type().Many() {
		if !multStated {
			return declared, nil
		}
		m, err := fc.multOf(u, s.Name)
		if err != nil {
			return binding{}, err
		}
		if m.Lower > 1 || m.Upper == 0 {
			return binding{}, fc.unsupported(fmt.Sprintf("attribute %s declares no type and a multiplicity one value cannot satisfy", s.Name))
		}
		return declared, nil
	}
	m, err := fc.multOf(u, s.Name)
	if err != nil {
		return binding{}, err
	}
	if multStated {
		declared.m = m
	}
	if m != MultOne {
		if declared.unique, err = fc.uniqueOf(s.Scope, u, s.Name); err != nil {
			return binding{}, err
		}
	}
	return declared, nil
}

func (fc *funcCompiler) compileLoop(s lower.Loop) (Stmt, error) {
	if s.For() {
		return fc.compileForEach(s)
	}
	// `loop { … } until c` keeps its post-condition in Condition; a `while`
	// loop's optional `until` clause is in Until (see lower.Loop).
	cond, until := s.ConditionSyntax(), s.UntilSyntax()
	if s.PostTested() {
		cond, until = nil, s.ConditionSyntax()
	}
	if cond == nil && until == nil {
		return nil, fc.unsupported("a loop with neither a while nor an until condition")
	}
	loop := While{Cond: BoolLit{Value: true}}
	if cond != nil {
		c, err := fc.compileBool(cond, "condition of while", failStmtCondition("while"))
		if err != nil {
			return nil, err
		}
		loop.Cond = c
	}
	// The post-condition is tested after the body but is the loop's own, beside the body:
	// it does not read what the body declares.
	fc.env.push()
	body, err := fc.compileSteps(s.Body)
	fc.env.pop()
	if err != nil {
		return nil, err
	}
	loop.Body = body
	if until != nil {
		u, err := fc.compileBool(until, "condition of until", failStmtCondition("until"))
		if err != nil {
			return nil, err
		}
		loop.Until = u
	}
	return loop, nil
}

// compileBool compiles a Boolean operand; fail is the run-time message for a
// collection, function or null there (%s the description of what was found),
// what names it at compile time.
func (fc *funcCompiler) compileBool(n ast.Node, what, fail string) (Expr, error) {
	v, err := fc.compileExpr(n)
	if err != nil {
		return nil, err
	}
	v = fc.need(v)
	if v.Type() == TypeSeqBool {
		v = ToOne{X: v, Fail: fail}
	}
	if v.Type().Elem().IsFn() {
		if v, err = fc.scalarOperandWith(v, fail, false, what); err != nil {
			return nil, err
		}
		fc.c.collections = true
		return Refusal{Operands: []Expr{v}, Parts: []string{strings.TrimSuffix(fail, "%s"), ""}, Describe: true, T: TypeBool}, nil
	}
	if v.Type() != TypeBool {
		return nil, fc.unsupported(fmt.Sprintf("%s is %s, not Boolean", what, v.Type()))
	}
	return v, nil
}

// coerce widens an Integer operand to a Real where a Real is expected, and views
// a number of one kind as a number of either; any other mismatch is outside the subset.
func (fc *funcCompiler) coerce(v Expr, t Type, what string) (Expr, error) {
	ve, te := v.Type().Elem(), t.Elem()
	switch {
	case v.Type() == t:
		return v, nil
	case v.Type() == TypeNull && t.Many():
		return fc.retype(v, t), nil
	case ve.IsFn() && te.IsFn() && fnSubset(ve, te) && v.Type().Many() == t.Many():
		return FnWiden{X: v, T: t}, nil
	case ve.IsFn() && te.IsFn() && fnSubset(ve, te):
		return fc.toMany(FnWiden{X: v, T: te}, t, what)
	case te == TypeNum && (ve == TypeInt || ve == TypeReal):
		if v.Type().Scalar() && fc.canBoundNum(v) {
			return fc.coerce(toBoundNum(v), t, what)
		}
		return fc.coerce(ToNum{X: v}, t, what)
	case te == TypeReal && (ve == TypeInt || ve == TypeNum):
		return fc.coerce(ToReal{X: v}, t, what)
	case v.Type().Scalar() && t.Many():
		return fc.toMany(v, t, what)
	}
	return nil, fc.unsupported(fmt.Sprintf("a %s %s where %s is expected", v.Type(), what, t))
}

// compileExpr compiles n charged the steps the interpreter spends on it.
// A value that may be unset is Named by the text a failure to find it names.
func (fc *funcCompiler) compileExpr(n ast.Node) (Expr, error) {
	x, err := fc.compileNode(n)
	if err != nil {
		return nil, err
	}
	nm, named := x.(Named)
	if named {
		x = nm.X
	}
	x = fc.stepped(n, x)
	if !x.Type().MayUnset() {
		return x, nil
	}
	if !named {
		nm.Feature = runtime.ConditionText(n)
	}
	return Named{X: x, Feature: nm.Feature}, nil
}

func (fc *funcCompiler) compileNode(n ast.Node) (Expr, error) {
	switch n := n.(type) {
	case *ast.LiteralInteger:
		v, ok := semantics.ParseInteger(n.Value)
		if !ok {
			return nil, fc.unsupported(fmt.Sprintf("literal %s is not an Integer", n.Value))
		}
		return intLit(v), nil
	case *ast.LiteralReal:
		v, err := semantics.ParseReal(n.Value)
		if err != nil {
			return nil, fc.unsupported(fmt.Sprintf("literal %s is outside the Real range", n.Value))
		}
		exact, lower, err := semantics.ParseRationalLiteral(n.Value, semantics.DefaultMaxIntegerBits)
		if err != nil {
			return nil, fc.unsupported(fmt.Sprintf("literal %s: %v", n.Value, err))
		}
		lit := RealLit{Value: v, Rat: exact.Rat()}
		reduced := int64(lit.Rat.Num().BitLen() + lit.Rat.Denom().BitLen())
		if max(lower, reduced) > 64 {
			lit.check = &literalCheck{Text: n.Value, Lower: lower, Reduced: reduced}
		}
		return lit, nil
	case *ast.LiteralBool:
		return BoolLit{Value: n.Value}, nil
	case *ast.LiteralString:
		fc.c.collections = true
		return StrLit{Value: source.StringValue(n.Value)}, nil
	case *ast.FeatureReference:
		return fc.compileName(n.Name)
	case *ast.OperatorExpr:
		return fc.compileOperator(n)
	case *ast.InvocationExpr:
		return fc.compileCall(n)
	case *ast.ConstructorExpr:
		return fc.compileConstructor(n)
	case *ast.FeatureChainExpr:
		return fc.compileChain(n)
	case *ast.BodyExpr:
		// A parenthesized expression parses as a body holding one expression.
		if len(n.Members) == 1 {
			if inner := unwrap(n.Members[0]); inner != nil {
				if _, decl := inner.(*ast.Usage); !decl {
					return fc.compileExpr(inner)
				}
			}
		}
		return nil, fc.unsupported("an expression body outside a collection operation")
	case *ast.NullExpr:
		return NullLit{T: TypeNull}, nil
	case *ast.SequenceExpr:
		return fc.compileSequence(n)
	case *ast.IndexExpr:
		return fc.compileIndex(n)
	case *ast.CollectExpr:
		return fc.compileBodyOp(SeqCollect, n.Operand, n.Body)
	case *ast.SelectExpr:
		return fc.compileBodyOp(SeqSelect, n.Operand, n.Body)
	}
	return nil, fc.unsupported(fmt.Sprintf("expression %T", n))
}

func unwrap(n ast.Node) ast.Node {
	if m, ok := n.(*ast.Membership); ok {
		return m.Member
	}
	return n
}

func (fc *funcCompiler) compileName(qn *ast.QualifiedName) (Expr, error) {
	if qn != nil && len(qn.Parts) == 1 && !qn.Global {
		if b, ok := fc.env.lookup(qn.Parts[0].Text); ok {
			return fc.readBinding(qn.Parts[0].Text, b)
		}
	}
	if f, ok := fc.boundFunction(qn); ok {
		return fc.fnRead(*f), nil
	}
	if x, ok := fc.selfFeature(qn); ok {
		return x, nil
	}
	// A library constant reads as its value, as the interpreter's feature seam gives it.
	if qn != nil {
		if sym, ok := fc.c.resolver.ResolveQualified(fc.scope, qn); ok {
			if x, isLit, err := fc.compileEnumLiteral(sym); isLit {
				return x, err
			}
			if fc.c.resolver.Index().Library(sym) {
				if v, ok := libFeatureValue(fc.c.name(sym)); ok {
					return v, nil
				}
				if fc.libraryFunction(sym) {
					f, err := fc.functionValueOf(sym, "a read of "+qn.Text())
					if err != nil {
						return nil, err
					}
					return fc.fnRead(f), nil
				}
			}
		}
	}
	if sym, isFn := fc.functionValueName(qn); isFn {
		f, err := fc.functionValueOf(sym, "a read of "+qn.Text())
		if err != nil {
			return nil, err
		}
		return fc.fnRead(f), nil
	}
	return nil, fc.unsupported(fmt.Sprintf("reference to %s, which is not a parameter, body-local attribute or compiled library constant", qn.Text()))
}

// readBinding is a read of name, bound to b.
func (fc *funcCompiler) readBinding(name string, b binding) (Expr, error) {
	switch {
	case b.unread != "":
		return nil, fc.unsupported(fmt.Sprintf("attribute %s, %s", name, b.unread))
	case b.fn != nil && b.fn.dyn.IsFn():
		return Var{Name: b.stored(name), T: b.t}, nil
	case b.fn != nil:
		return fc.fnRead(*b.fn), nil
	case b.sampled != nil:
		return nil, fc.unsupported(fmt.Sprintf("%s, a SampledFunction, where a value is expected; only Domain(%[1]s) and Range(%[1]s) are compiled", name))
	case b.inline != nil:
		return b.inline, nil
	}
	return Var{Name: b.stored(name), T: b.t}, nil
}

func (fc *funcCompiler) compileOperator(n *ast.OperatorExpr) (Expr, error) {
	switch n.Operator {
	case ast.OpConditional:
		return fc.compileConditional(n)
	case ast.OpNullCoalesce:
		return fc.compileCoalesce(n)
	case ast.OpRange:
		return fc.compileRange(n)
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpMod, ast.OpPow:
		return fc.compileArithmetic(n)
	case ast.OpLt, ast.OpLe, ast.OpGt, ast.OpGe:
		return fc.compileOrdering(n)
	case ast.OpEq, ast.OpNeq, ast.OpEqEqEq, ast.OpNeqEqEq:
		return fc.compileEquality(n)
	case ast.OpAnd, ast.OpConditionalAnd, ast.OpOr, ast.OpConditionalOr, ast.OpXor, ast.OpImplies:
		return fc.compileLogical(n)
	case ast.OpNeg, ast.OpPos:
		return fc.compileSign(n)
	case ast.OpNot:
		if len(n.Operands) != 1 {
			return nil, fc.unsupported("a unary operator with two operands")
		}
		x, err := fc.compileBool(n.Operands[0], "operand of not", "type mismatch: logical not requires bool operand, got %s")
		if err != nil {
			return nil, err
		}
		return Unary{Op: n.Operator, X: x, T: TypeBool}, nil
	case ast.OpMeta:
		return nil, fc.unsupported("a `meta` cast, whose metaobject reflects a model element and has no native representation")
	}
	return nil, fc.unsupported(fmt.Sprintf("operator '%s'", n.Operator))
}

// compileConditional compiles an if expression, unifying its branches to one type.
func (fc *funcCompiler) compileConditional(n *ast.OperatorExpr) (Expr, error) {
	if len(n.Operands) != 3 {
		return nil, fc.unsupported("an `if` with no else")
	}
	cond, err := fc.compileBool(n.Operands[0], "condition of if", "type mismatch: condition of 'if' must be Boolean, got %s")
	if err != nil {
		return nil, err
	}
	then, err := fc.compileExpr(n.Operands[1])
	if err != nil {
		return nil, err
	}
	els, err := fc.compileExpr(n.Operands[2])
	if err != nil {
		return nil, err
	}
	if then.Type().MayUnset() || els.Type().MayUnset() {
		then, els, t, err := fc.unsetBranches(then, els)
		if err != nil {
			return nil, err
		}
		return Cond{C: cond, Then: then, Else: els, T: t}, nil
	}
	t, err := fc.unify(then, els, "branches of if")
	if err != nil {
		return nil, err
	}
	if t == TypeNull {
		return nil, fc.unsupported("an `if` whose branches are both null")
	}
	if then, err = fc.coerce(then, t, "branch of if"); err != nil {
		return nil, err
	}
	if els, err = fc.coerce(els, t, "branch of if"); err != nil {
		return nil, err
	}
	return Cond{C: cond, Then: then, Else: els, T: t}, nil
}

// compileArithmetic compiles a binary arithmetic operator over quantities or scalars.
func (fc *funcCompiler) compileArithmetic(n *ast.OperatorExpr) (Expr, error) {
	l, r, wrap, err := fc.hoistedOperands(n)
	if err != nil {
		return nil, err
	}
	if x, ok, err := fc.quantityOperator(n, l, r); ok {
		if err != nil {
			return nil, err
		}
		return wrap(x), nil
	}
	if l, err = fc.scalarOperand(l, r, n.Operator, true); err != nil {
		return nil, err
	}
	x, err := fc.signOrArithmetic(n.Operator, l, r)
	if err != nil {
		return nil, err
	}
	return wrap(x), nil
}

// compileOrdering compiles an ordering comparison over functions, enumerations, quantities or scalars.
func (fc *funcCompiler) compileOrdering(n *ast.OperatorExpr) (Expr, error) {
	l, r, wrap, err := fc.binaryOperands(n)
	if err != nil {
		return nil, err
	}
	if x, ok, err := fc.fnOperator(n.Operator, l, r); ok {
		if err != nil {
			return nil, err
		}
		return wrap(x), nil
	}
	if x, ok, err := fc.enumOperator(n.Operator, l, r); ok {
		if err != nil {
			return nil, err
		}
		return wrap(x), nil
	}
	if x, ok, err := fc.quantityOperator(n, l, r); ok {
		if err != nil {
			return nil, err
		}
		return wrap(x), nil
	}
	x, err := fc.ordering(n.Operator, l, r)
	if err != nil {
		return nil, err
	}
	return wrap(x), nil
}

// compileLogical compiles a Boolean connective over two Boolean operands.
func (fc *funcCompiler) compileLogical(n *ast.OperatorExpr) (Expr, error) {
	// The right operand is checked only after the left has been read and,
	// for the lazy operators, evaluated only if the left does not decide.
	l, r, err := fc.rawOperands(n)
	if err != nil {
		return nil, err
	}
	l, r = fc.need(l), fc.need(r)
	if l, err = fc.scalarOperand(l, r, n.Operator, true); err != nil {
		return nil, err
	}
	if r, err = fc.scalarOperand(r, l, n.Operator, false); err != nil {
		return nil, err
	}
	if l.Type() != TypeBool || r.Type() != TypeBool {
		return nil, fc.unsupported(fmt.Sprintf("'%s' over non-Boolean operands", n.Operator))
	}
	return Binary{Op: n.Operator, L: l, R: r, T: TypeBool}, nil
}

// compileSign compiles a unary plus or minus.
func (fc *funcCompiler) compileSign(n *ast.OperatorExpr) (Expr, error) {
	if len(n.Operands) != 1 {
		return nil, fc.unsupported("a unary operator with two operands")
	}
	// The least Integer is only writable as a negated literal.
	if lit, ok := n.Operands[0].(*ast.LiteralInteger); ok && n.Operator == ast.OpNeg {
		if v, ok := semantics.ParseInteger("-" + lit.Value); ok {
			return intLit(v), nil
		}
	}
	x, err := fc.compileExpr(n.Operands[0])
	if err != nil {
		return nil, err
	}
	if x = fc.need(x); x.Type().k == kindQty {
		return fc.quantitySign(n.Operator, x)
	}
	if x, err = fc.scalarOperandWith(x, fmt.Sprintf("type mismatch: unary '%s' requires numeric operand, got %%s", n.Operator), true, fmt.Sprintf("'%s'", n.Operator)); err != nil {
		return nil, err
	}
	return fc.signOf(n.Operator, x)
}

// binaryOperands compiles both operands of a strict operator n as scalars: a
// collection operand is taken as the one value it holds, failing as the
// interpreter's operator does. A collection left operand is checked only once
// both are evaluated, into temporaries the returned wrap binds around the operation.
func (fc *funcCompiler) binaryOperands(n *ast.OperatorExpr) (Expr, Expr, func(Expr) Expr, error) {
	l, r, wrap, err := fc.hoistedOperands(n)
	if err != nil {
		return nil, nil, nil, err
	}
	if l, err = fc.scalarOperand(l, r, n.Operator, true); err != nil {
		return nil, nil, nil, err
	}
	if r, err = fc.scalarOperand(r, l, n.Operator, false); err != nil {
		return nil, nil, nil, err
	}
	return l, r, wrap, nil
}

// hoistedOperands compiles both operands of the binary operator n, a collection
// operand into a temporary the returned wrap binds around the operation.
func (fc *funcCompiler) hoistedOperands(n *ast.OperatorExpr) (Expr, Expr, func(Expr) Expr, error) {
	l, r, err := fc.rawOperands(n)
	if err != nil {
		return nil, nil, nil, err
	}
	l, r = fc.need(l), fc.need(r)
	wrap := func(x Expr) Expr { return x }
	if l.Type().Many() || r.Type().Many() && l.Type() == TypeNum {
		// A right operand whose evaluation only spends steps spends them in place.
		if n, x := leading(r); n > 0 && pure(x) {
			l, r = fc.then(l, n), x
		}
		var lets []Let
		l, lets = fc.hoist(l, lets)
		r, lets = fc.hoist(r, lets)
		wrap = func(x Expr) Expr {
			for i := len(lets) - 1; i >= 0; i-- {
				x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
			}
			return x
		}
	}
	return l, r, wrap, nil
}

// ordering is the comparison op over the scalar numbers or Strings l and r.
func (fc *funcCompiler) ordering(op ast.OperatorKind, l, r Expr) (Expr, error) {
	l, r, t, err := fc.numericOperands(op, l, r)
	if err != nil {
		return nil, err
	}
	if t == TypeNum {
		if fc.meetsExact(l, r) {
			return fc.kindSplit(Binary{Op: op, L: l, R: r, T: TypeBool}, fc.exactCompare), nil
		}
		l, _ = fc.coerce(l, TypeNum, "")
		r, _ = fc.coerce(r, TypeNum, "")
	}
	return fc.rationalComparison(Binary{Op: op, L: l, R: r, T: TypeBool})
}

// signOrArithmetic is op over the scalar l and the operand r; an empty r of `+`
// or `-` is the unary sign of l, as in the interpreter's arithmeticValues.
func (fc *funcCompiler) signOrArithmetic(op ast.OperatorKind, l, r Expr) (Expr, error) {
	sign := (op == ast.OpAdd || op == ast.OpSub) && l.Type() != TypeString
	if sign && r.Type() == TypeNull {
		r = fc.retype(r, l.Type().Seq())
	}
	if !sign || !r.Type().Many() {
		one, err := fc.scalarOperand(r, l, op, false)
		if err != nil {
			return nil, err
		}
		return fc.arithmetic(op, l, one)
	}
	// r is consulted twice, for its emptiness and for its one value, so it is
	// evaluated once: its leading steps spent first, an impure r held in a temporary.
	k, r := leading(r)
	var lets []Let
	l, lets = fc.hoist(l, lets)
	r, lets = fc.hoist(r, lets)
	one, err := fc.scalarOperand(r, l, op, false)
	if err != nil {
		return nil, err
	}
	x, err := fc.arithmetic(op, l, one)
	if err != nil {
		return nil, err
	}
	signed, err := fc.signOf(signOperator(op), l)
	if err != nil {
		return nil, err
	}
	if signed.Type() == TypeInt && x.Type() == TypeReal {
		// The sign of an Integer stays one where the arithmetic is a Real's.
		if x, err = fc.coerce(x, TypeNum, ""); err != nil {
			return nil, err
		}
	}
	if signed, err = fc.coerce(signed, x.Type(), ""); err != nil {
		return nil, err
	}
	fc.c.collections = true
	x = Cond{C: SeqCall{Op: SeqIsEmpty, Args: []Expr{r}, T: TypeBool}, Then: signed, Else: x, T: x.Type()}
	for i := len(lets) - 1; i >= 0; i-- {
		x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
	}
	return restep(k, x), nil
}

// signOperator is the unary sign a binary `+` or `-` becomes with its second
// operand omitted.
func signOperator(op ast.OperatorKind) ast.OperatorKind {
	if op == ast.OpSub {
		return ast.OpNeg
	}
	return ast.OpPos
}

// signOf is the unary `-` or `+` over the scalar x.
func (fc *funcCompiler) signOf(op ast.OperatorKind, x Expr) (Expr, error) {
	if x.Type() == TypeBool {
		return nil, fc.unsupported(fmt.Sprintf("'%s' over a Boolean", op))
	}
	if x.Type().IsEnum() || x.Type().IsFn() {
		fc.c.collections = true
		kind := "enumeration literal"
		if x.Type().IsFn() {
			kind = "function"
		}
		return Refusal{Operands: []Expr{x}, Parts: []string{fmt.Sprintf("type mismatch: unary '%s' requires numeric operand, got %s", op, kind)}, T: x.Type()}, nil
	}
	if op == ast.OpNeg && x.Type() == TypeReal {
		return fc.rationalNeg(x), nil
	}
	return Unary{Op: op, X: x, T: x.Type()}, nil
}

// arithmetic is the strict arithmetic operator op over the scalars l and r.
func (fc *funcCompiler) arithmetic(op ast.OperatorKind, l, r Expr) (Expr, error) {
	if x, ok, err := fc.fnOperator(op, l, r); ok {
		return x, err
	}
	if x, ok, err := fc.enumOperator(op, l, r); ok {
		return x, err
	}
	l, r, t, err := fc.numericOperands(op, l, r)
	if err != nil {
		return nil, err
	}
	if t == TypeString {
		if op != ast.OpAdd {
			return nil, fc.unsupported(fmt.Sprintf("'%s' over Strings", op))
		}
		return Binary{Op: op, L: l, R: r, T: TypeString}, nil
	}
	if t == TypeNum {
		return fc.numArith(op, l, r)
	}
	if op == ast.OpDiv {
		// A quotient of Integers is a Rational.
		t = TypeReal
	}
	if op == ast.OpPow && t == TypeInt {
		// Integer ** Integer is an Integer only for a non-negative exponent,
		// a distinction a static type cannot make of a run-time exponent.
		lit, isLit := bare(r).(IntLit)
		switch {
		case isLit && lit.sign() >= 0:
		case isLit:
			k, _ := leading(r)
			base, lets := fc.hoist(l, nil)
			var x Expr = restep(k, fc.reciprocalPow(base, lit))
			for i := len(lets) - 1; i >= 0; i-- {
				x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
			}
			return x, nil
		default:
			return nil, fc.unsupported("`**` of an Integer by a non-literal Integer exponent (write the exponent as a literal, or make the base Real)")
		}
	}
	var x Expr = Binary{Op: op, L: l, R: r, T: t}
	if t == TypeReal {
		return fc.rationalArithmetic(x.(Binary))
	}
	return x, nil
}

// hoist evaluates an impure v into a fresh temporary, appended to lets, and
// returns the Var reading it; a pure v is returned as is.
func (fc *funcCompiler) hoist(v Expr, lets []Let) (Expr, []Let) {
	if pure(v) {
		return v, lets
	}
	fc.temps++
	// A NUL cannot occur in a source name, so the temporary shadows nothing.
	name := fmt.Sprintf("\x00%d", fc.temps)
	if fc.exactTemps == nil {
		fc.exactTemps = map[string]exactness{}
	}
	fc.exactTemps[name] = fc.classify(v, false)
	if fc.isBinary64Real(v) {
		if fc.binary64Temps == nil {
			fc.binary64Temps = map[string]bool{}
		}
		fc.binary64Temps[name] = true
	}
	if r, ok := constRat(v); ok && v.Type() == TypeReal {
		if fc.constTemps == nil {
			fc.constTemps = map[string]*big.Rat{}
		}
		fc.constTemps[name] = r
	}
	return Var{Name: name, T: v.Type()}, append(lets, Let{Name: name, Value: v})
}

func (fc *funcCompiler) rawOperands(n *ast.OperatorExpr) (Expr, Expr, error) {
	if len(n.Operands) != 2 {
		return nil, nil, fc.unsupported(fmt.Sprintf("'%s' with %d operands", n.Operator, len(n.Operands)))
	}
	l, err := fc.compileExpr(n.Operands[0])
	if err != nil {
		return nil, nil, err
	}
	r, err := fc.compileExpr(n.Operands[1])
	if err != nil {
		return nil, nil, err
	}
	return l, r, nil
}

// numericOperands widens the operands of op to a common numeric type.
func (fc *funcCompiler) numericOperands(op ast.OperatorKind, l, r Expr) (Expr, Expr, Type, error) {
	if l.Type() == TypeString && r.Type() == TypeString {
		return l, r, TypeString, nil
	}
	if !numeric(l.Type()) || !numeric(r.Type()) {
		return nil, nil, TypeInvalid, fc.unsupported(fmt.Sprintf("'%s' over %s and %s", op, l.Type(), r.Type()))
	}
	if l.Type() == TypeNum || r.Type() == TypeNum {
		return l, r, TypeNum, nil
	}
	t := l.Type()
	if l.Type() != r.Type() {
		t = TypeReal
	}
	l, _ = fc.coerce(l, t, "")
	r, _ = fc.coerce(r, t, "")
	return l, r, t, nil
}

// unify is the common type of two values: Integers and Reals meet as numbers,
// each keeping its kind.
func (fc *funcCompiler) unify(a, b Expr, what string) (Type, error) {
	at, bt := a.Type(), b.Type()
	switch {
	case at == bt:
		return at, nil
	case at == TypeNull:
		return bt.Seq(), nil
	case bt == TypeNull:
		return at.Seq(), nil
	case at.Elem() == bt.Elem():
		return at.Seq(), nil
	case at.Elem().IsFn() && bt.Elem().IsFn():
		return fc.c.fnUnion(at, bt), nil
	case !numeric(at) || !numeric(bt):
		return TypeInvalid, fc.unsupported(fmt.Sprintf("%s are %s and %s", what, at, bt))
	}
	if at.Scalar() && bt.Scalar() {
		return TypeNum, nil
	}
	return TypeSeqNum, nil
}

func (fc *funcCompiler) compileCall(n *ast.InvocationExpr) (Expr, error) {
	if chain := semantics.ChainCallee(n); chain != nil {
		return fc.compileChainCall(n, chain)
	}
	if n.Type == nil {
		return nil, fc.unsupported("an invocation naming no calc")
	}
	// A name bound as an `in calc` parameter applies the function value it holds.
	if f, ok := fc.boundFunction(n.Type); ok {
		if n.Operand != nil {
			return nil, fc.unsupported("an invocation of a function value with a receiver (`x->f()`)")
		}
		if f.dyn.IsFn() {
			return fc.dispatch(f.read, n)
		}
		return fc.applyFunction(*f, n)
	}
	// The declaration the checker and interpreter select by the arguments' types.
	sel := passes.SelectInvocation(fc.c.resolver, fc.c.model, fc.scope, n, semantics.PerformsBehavior)
	if sel.Ambiguous {
		names := make([]string, len(sel.Tied))
		for i, tied := range sel.Tied {
			names[i] = fc.c.name(tied)
		}
		return nil, fc.unsupported(fmt.Sprintf("invocation of %s, which is ambiguous between %s",
			n.Type.Text(), strings.Join(names, ", ")))
	}
	sym := sel.Called()
	if sym == nil {
		// As the interpreter: a name that denotes nothing is not the library
		// function of that name.
		written := n.Type.Text()
		if len(n.Type.Parts) == 1 && !n.Type.Global {
			written = fc.c.resolver.UnresolvedName(fc.scope, written, n.Type)
		}
		return nil, fc.unsupported(fmt.Sprintf("invocation of %s, which does not resolve", written))
	}
	if !isCalc(sym.Decl) {
		return nil, fc.unsupported(fmt.Sprintf("invocation of %s, which is not a calc", fc.c.name(sym)))
	}
	if x, ok, err := fc.callSelfCalc(sym, n); ok {
		return x, err
	}
	if fc.c.resolver.Index().Library(sym) {
		return fc.compileLibCall(n, fc.c.name(sym))
	}
	if n.Operand != nil {
		return nil, fc.unsupported("an invocation of a model calc with a receiver (`x->F()`)")
	}
	return fc.callCalc(sym, n)
}

// callCalc compiles a call of the model calc sym with n's arguments: the
// function values among them select the specialization called, the rest are
// bound to its parameters.
func (fc *funcCompiler) callCalc(sym *symbols.Symbol, n *ast.InvocationExpr) (Expr, error) {
	if fc.declaring(sym) != nil {
		callee := fc.fn
		if fc.outer == nil || fc.sym != sym {
			var err error
			if callee, _, err = fc.closureOf(sym); err != nil {
				return nil, err
			}
		}
		return fc.callClosure(sym, callee, n, func() ([]Expr, error) { return fc.captureValues(callee) })
	}
	params, err := fc.c.calcParams(sym)
	if err != nil {
		return nil, err
	}
	args, fargs, trailing, err := fc.bindArgs(n, fc.c.name(sym), params)
	if err != nil {
		return nil, err
	}
	if err := fc.passQuantities(specKeyOf(sym, fargs), params, args); err != nil {
		return nil, err
	}
	callee, err := fc.c.compileCalcWith(sym, fargs)
	if err != nil {
		return nil, err
	}
	return fc.finishCall(callee, passFunctions(args, params, fargs), trailing)
}

// passFunctions renumbers args, indexed among the value parameters of params,
// by the callee's parameters, which take the function values chosen at run
// time too; those are passed where bindArgs placed them.
func passFunctions(args []Arg, params []paramDecl, fargs []funcValue) []Arg {
	index := map[int]int{}
	values, fns, at := 0, 0, 0
	for _, p := range params {
		if p.fn {
			if fargs[fns].dyn.IsFn() {
				index[-1-fns] = at
				at++
			}
			fns++
			continue
		}
		index[values] = at
		values++
		at++
	}
	out := make([]Arg, len(args))
	for i, a := range args {
		out[i] = Arg{Param: index[a.Param], Value: a.Value}
	}
	return out
}

// finishCall binds args to callee's parameters, trailing the steps spent after the last.
func (fc *funcCompiler) finishCall(callee *Func, args []Arg, trailing int64) (Expr, error) {
	call, err := fc.finishCalcCall(callee, args)
	if err != nil || trailing == 0 {
		return call, err
	}
	c := call.(Call)
	if len(c.Args) == 0 {
		return charged(trailing, c), nil
	}
	last := &c.Args[len(c.Args)-1]
	last.Value = fc.then(last.Value, trailing)
	return c, nil
}

// then is x followed by spending n steps once it is evaluated.
func (fc *funcCompiler) then(x Expr, n int64) Expr {
	t := fc.temp(x.Type())
	return Let{Name: t.Name, Value: x, In: Steps{N: n, X: Var{Name: t.Name, T: t.Type}}}
}

// finishCalcCall binds the value arguments args to callee's parameters.
func (fc *funcCompiler) finishCalcCall(callee *Func, args []Arg) (Expr, error) {
	var err error
	for i, a := range args {
		p := callee.Params[a.Param]
		// The callee checks multiplicity and range on entry; only the shape is bound here.
		b := binding{t: p.Type, m: MultAny, slot: &slot{key: fc.c.keys[callee], name: p.Name}, holds: p.holds}
		if args[i].Value, err = fc.bind(a.Value, b, paramWhere(p.Name), paramWhere(p.Name)); err != nil {
			return nil, err
		}
	}
	if callee.Result == TypeInvalid {
		// Reached only from inside callee's own body, before a return fixed it.
		if fc.fn != callee || fc.result.t == TypeInvalid {
			return nil, fc.unsupported(fmt.Sprintf("call of %s before a return fixes its result type; declare its return type", callee.Name))
		}
		callee.Result = fc.result.t
	}
	return Call{Fn: callee, Args: args}, nil
}

// compileLibCall compiles a call of the library function fqn; the operation is
// chosen from the operand types, as the interpreter's kind-preserving functions are.
func (fc *funcCompiler) compileLibCall(n *ast.InvocationExpr, fqn string) (Expr, error) {
	if op, realAgg, ok := seqOpByName(fqn); ok {
		return fc.compileSeqCall(n, op, realAgg, fqn)
	}
	switch fqn {
	case tensorConstructor, tensorIsZero, tensorIsUnit:
		return fc.compileTensorCall(n, fqn)
	case sampleCalc:
		return nil, fc.unsupported("Sample(…) where a value is expected; a SampledFunction is compiled only bound to an attribute, or read by Domain or Range right there")
	case sampleDomain, sampleRange:
		return fc.compileSampledRead(n, fqn)
	}
	if n.Operand != nil {
		return nil, fc.unsupported(fmt.Sprintf("an invocation of %s with a receiver (`x->F()`)", fqn))
	}
	params, ok := runtime.LibraryFunctionParams(fqn)
	if !ok {
		return nil, fc.unsupported(fmt.Sprintf("library function %s is not compiled", fqn))
	}
	decls := make([]paramDecl, len(params))
	for i, p := range params {
		decls[i] = paramDecl{name: p}
	}
	args, _, _, err := fc.bindArgs(n, fqn, decls)
	if err != nil {
		return nil, err
	}
	return fc.finishLibCall(fqn, params, args)
}

// finishLibCall chooses the operation of fqn from the argument types and coerces
// the arguments to its operands.
func (fc *funcCompiler) finishLibCall(fqn string, params []string, args []Arg) (Expr, error) {
	var err error
	types := make([]Type, len(params))
	for i, a := range args {
		if args[i].Value, err = fc.scalarOperandOf(a.Value, fqn, params[a.Param]); err != nil {
			return nil, err
		}
		types[a.Param] = args[i].Value.Type()
	}
	if fqn == fnBaseToString && len(args) == 1 && types[0].IsEnum() {
		fc.c.collections = true
		return EnumText{X: args[0].Value}, nil
	}
	if fqn == fnBaseToString && len(args) == 1 && types[0].IsFn() {
		fc.c.collections = true
		prefix := fmt.Sprintf("type mismatch: function %s parameter %q has no String notation for ", fqn, params[args[0].Param])
		return Refusal{Operands: []Expr{args[0].Value}, Parts: []string{prefix, ""}, Describe: true, T: TypeString}, nil
	}
	if isExactLibFn(fqn) {
		if x, ok, err := fc.splitExactLibCall(fqn, params, args); ok || err != nil {
			return x, err
		}
	}
	if slices.Contains(types, TypeNum) {
		return fc.numLibCall(fqn, params, args, types)
	}
	op, why := libOpFor(fqn, types)
	if why != "" {
		return nil, fc.unsupported(why)
	}
	return fc.libCall(op, fqn, params, args)
}

// isExactLibFn reports whether fqn must see the exact value of a selected branch.
func isExactLibFn(fqn string) bool {
	switch fqn {
	case fnRealFloor, fnRealRound, "RealFunctions::ToString", fnBaseToString,
		"NumericalFunctions::abs", "NumericalFunctions::min", "NumericalFunctions::max",
		"RationalFunctions::abs", "RationalFunctions::min", "RationalFunctions::max":
		return true
	}
	return false
}

// splitExactLibCall pushes an exact-sensitive call into a Cond (or NumSplit for
// floor/round) operand that carries an exactRational branch so each branch keeps its own exactness.
func (fc *funcCompiler) splitExactLibCall(fqn string, params []string, args []Arg) (Expr, bool, error) {
	floorOrRound := fqn == fnRealFloor || fqn == fnRealRound
	idx := fc.exactSplitArg(args, floorOrRound)
	if idx < 0 {
		return nil, false, nil
	}
	prefix, m, lets := fc.settleSplitPrefix(fqn, args, idx)
	s := exactLibSplit{fc: fc, fqn: fqn, params: params, prefix: prefix, idx: idx, floorOrRound: floorOrRound}
	out, err := s.split(args[idx].Value, false)
	if err != nil {
		return nil, true, err
	}
	out = restep(m, out)
	for i := len(lets) - 1; i >= 0; i-- {
		out = Let{Name: lets[i].Name, Value: lets[i].Value, In: out}
	}
	return out, true, nil
}

// exactSplitArg is the index of the argument an exact Rational call splits over, or -1.
func (fc *funcCompiler) exactSplitArg(args []Arg, floorOrRound bool) int {
	anyExactRat := slices.ContainsFunc(args, func(a Arg) bool { return fc.exactness(a.Value) == exactRational })
	if !anyExactRat {
		return -1
	}
	// A unary projection replaces existing leaves. Only splitting across
	// operands can duplicate another argument at each leaf.
	for i, a := range args {
		if (hasCond(a.Value) || (floorOrRound && hasNumSplit(a.Value))) &&
			(len(args) == 1 || condLeaves(a.Value) <= maxCondSplitLeaves) {
			return i
		}
	}
	return -1
}

// settleSplitPrefix settles the arguments beside the split one: their leading steps and hoisted lets.
func (fc *funcCompiler) settleSplitPrefix(fqn string, args []Arg, idx int) ([]Arg, int64, []Let) {
	var m int64
	var lets []Let
	prefix := slices.Clone(args)
	extremum := fqn == "NumericalFunctions::min" || fqn == "NumericalFunctions::max"
	for i := range prefix {
		if i == idx {
			continue
		}
		// Preserve the numerator for either operand order. Only a product
		// preceding the conditional may be evaluated before branch selection.
		if extremum && fc.decimalBranches(args[idx].Value) {
			if product, den, ok := scaledInteger(prefix[i].Value); ok {
				if i < idx {
					product, lets = fc.hoist(product, lets)
				}
				prefix[i].Value = scaledQuotient(product, den)
				continue
			}
		}
		if i > idx {
			continue
		}
		if k, v := leading(prefix[i].Value); pure(v) {
			m += k
			prefix[i].Value = v
		} else {
			prefix[i].Value, lets = fc.hoist(prefix[i].Value, lets)
		}
	}
	return prefix, m, lets
}

// exactLibSplit applies a library call at each leaf of its split argument.
type exactLibSplit struct {
	fc           *funcCompiler
	fqn          string
	params       []string
	prefix       []Arg
	idx          int
	floorOrRound bool
}

func (s *exactLibSplit) split(x Expr, inExtremum bool) (Expr, error) {
	switch w := x.(type) {
	case Steps:
		inner, err := s.split(w.X, inExtremum)
		if err != nil {
			return nil, err
		}
		w.X = inner
		return w, nil
	case Let:
		inner, err := s.split(w.In, inExtremum)
		if err != nil {
			return nil, err
		}
		w.In = inner
		return w, nil
	case NumSplit:
		if s.floorOrRound {
			return s.splitNum(w, inExtremum)
		}
	case Refusal:
		if out, done, err := s.refusal(w, inExtremum); done {
			return out, err
		}
	case Cond:
		return s.splitCond(w, inExtremum)
	}
	return s.leaf(x, inExtremum)
}

func (s *exactLibSplit) splitNum(w NumSplit, inExtremum bool) (Expr, error) {
	i, err := s.split(w.Int, inExtremum)
	if err != nil {
		return nil, err
	}
	r, err := s.split(w.Real, inExtremum)
	if err != nil {
		return nil, err
	}
	w.Int, w.Real, w.T = i, r, TypeInt
	return w, nil
}

// refusal settles a refused leaf the call can still answer, or reports it unsupported.
func (s *exactLibSplit) refusal(w Refusal, inExtremum bool) (Expr, bool, error) {
	fc, fqn := s.fc, s.fqn
	if fqn == fnRealFloor && w.Floor != nil {
		return w.Floor, true, nil
	}
	if fqn == fnRealRound && w.Floor != nil && w.Fraction != nil {
		return fc.roundFromFloor(w.Floor, w.Fraction), true, nil
	}
	if (fqn == "RealFunctions::ToString" || fqn == fnBaseToString) &&
		inExtremum && len(w.Parts) > 0 && strings.HasPrefix(w.Parts[0], "unsupported: ") {
		return nil, true, fc.unsupported(strings.Join(w.Parts, ""))
	}
	return nil, false, nil
}

func (s *exactLibSplit) splitCond(w Cond, inExtremum bool) (Expr, error) {
	ext := inExtremum || w.Extremum
	thenExpr, err := s.split(w.Then, ext)
	if err != nil {
		return nil, err
	}
	elseExpr, err := s.split(w.Else, ext)
	if err != nil {
		return nil, err
	}
	t := thenExpr.Type()
	if elseExpr.Type() != t {
		t = TypeNum
		if thenExpr.Type() != TypeNum {
			thenExpr = toBoundNum(thenExpr)
		}
		if elseExpr.Type() != TypeNum {
			elseExpr = toBoundNum(elseExpr)
		}
	}
	w.Then, w.Else, w.T = thenExpr, elseExpr, t
	return w, nil
}

func (s *exactLibSplit) leaf(x Expr, inExtremum bool) (Expr, error) {
	fc, fqn := s.fc, s.fqn
	leaf := x
	if n, ok := leaf.(ToNum); ok {
		leaf = n.X
	}
	branchArgs := slices.Clone(s.prefix)
	branchArgs[s.idx].Value = leaf
	res, err := fc.finishLibCall(fqn, s.params, branchArgs)
	if err != nil {
		return nil, err
	}
	if inExtremum {
		if call, ok := bare(res).(LibCall); ok &&
			(call.Op == LibFloor || call.Op == LibRound || call.Op == LibRealToString) &&
			fc.exactness(call.Args[0].Value) == exactRational {
			return nil, fc.unsupported(fmt.Sprintf("%s of an exact Rational binary64 does not hold exactly (compiled code holds Rationals as binary64)", fqn))
		}
	}
	return res, nil
}

// hasCond reports whether x ends in a Cond past Steps and Let wrappers.
func hasCond(x Expr) bool {
	switch w := x.(type) {
	case Steps:
		return hasCond(w.X)
	case Let:
		return hasCond(w.In)
	case Cond:
		return true
	}
	return false
}

// hasNumSplit reports whether x ends in a NumSplit past Steps and Let wrappers.
func hasNumSplit(x Expr) bool {
	switch w := x.(type) {
	case Steps:
		return hasNumSplit(w.X)
	case Let:
		return hasNumSplit(w.In)
	case NumSplit:
		return true
	}
	return false
}

// libCall applies op to args, each coerced to its operand's type.
func (fc *funcCompiler) libCall(op LibOp, fqn string, params []string, args []Arg) (Expr, error) {
	return fc.libCallExact(op, fqn, params, args, nil)
}

func (fc *funcCompiler) libCallExact(op LibOp, fqn string, params []string, args []Arg, exactArgs []bool) (Expr, error) {
	args = slices.Clone(args)
	var err error
	inexactTest := (op == LibIsZero || op == LibIsUnit) &&
		slices.ContainsFunc(args, func(a Arg) bool { return fc.exactness(a.Value) == exactRational })
	if inexactTest {
		return nil, fc.unsupported(fmt.Sprintf("%s of an exact Rational binary64 does not hold exactly (compiled code holds Rationals as binary64)", fqn))
	}
	rationalFn := strings.HasPrefix(fqn, "RationalFunctions::")
	exactOp := (rationalFn || strings.HasPrefix(fqn, "NumericalFunctions::")) && (op == LibAbsReal || op == LibMinReal || op == LibMaxReal)
	if exactOp || op == LibFloor || op == LibRound || op == LibRealToString {
		if folded, ok := fc.foldExactLibCall(op, args); ok {
			return folded, nil
		}
	}
	if exactOp {
		if cond, ok := fc.exactConstExtremum(op, args, rationalFn); ok {
			return cond, nil
		}
	}
	scaledPair := exactOp && !rationalFn && (op == LibMinReal || op == LibMaxReal) &&
		len(args) == 2 && (fc.isBinary64Real(args[0].Value) || fc.isBinary64Real(args[1].Value))
	for i, a := range args {
		if exactOp {
			v, err := fc.exactOperand(fqn, a.Value, rationalFn, scaledPair, i < len(exactArgs) && exactArgs[i])
			if err != nil {
				return nil, err
			}
			args[i].Value = v
			continue
		}
		if args[i].Value, err = fc.coerce(a.Value, op.Operands()[a.Param], fmt.Sprintf("argument for %s of %s", params[a.Param], fqn)); err != nil {
			return nil, err
		}
	}
	if op.Result() == TypeString || slices.Contains(op.Operands(), TypeString) {
		fc.c.collections = true
	}
	return LibCall{Op: op, Args: args, Exact: exactOp}, nil
}

// exactOperand is an operand of an exact extremum or absolute value in the form the call reads.
// RationalFunctions reads a bound Real's exact comparison value; both it and NumericalFunctions keep exact Integers and Rationals.
func (fc *funcCompiler) exactOperand(fqn string, x Expr, rationalFn, scaledPair, exactArg bool) (Expr, error) {
	switch x.Type() {
	case TypeReal:
		return fc.exactRealOperand(fqn, x, rationalFn, scaledPair)
	case TypeInt:
		return ToReal{X: x, Exact: !scaledPair}, nil
	}
	v, err := fc.coerce(x, TypeNum, "argument for "+fqn)
	if err != nil {
		return nil, err
	}
	if rationalFn || exactArg || fc.exactness(x) == exactRational {
		return LibCall{Op: LibRatArg, Args: []Arg{{Value: v}}}, nil
	}
	return ToReal{X: v, Exact: !scaledPair}, nil
}

// exactRealOperand keeps a Real operand that already compares exactly and widens the rest.
func (fc *funcCompiler) exactRealOperand(fqn string, x Expr, rationalFn, scaledPair bool) (Expr, error) {
	if fc.exactness(x) == exactRational {
		_, isConst := constRat(x)
		if rationalFn || (!fc.isBinary64Real(x) && !(scaledPair && isConst)) {
			return nil, fc.unsupported(fqn + " over a Rational binary64 does not hold exactly")
		}
		return x, nil
	}
	if scaledPair || (!rationalFn && fc.isBinary64Real(x)) {
		return x, nil
	}
	return exactWiden(x), nil
}

// numLibCall applies a library function to number arguments: a function that
// keeps its arguments' kind applies its Integer form when every one holds an
// Integer, any other its Real form.
func (fc *funcCompiler) numLibCall(fqn string, params []string, args []Arg, types []Type) (Expr, error) {
	as := func(k Type) []Type {
		ts := slices.Clone(types)
		for i, t := range ts {
			if t == TypeNum {
				ts[i] = k
			}
		}
		return ts
	}
	realOp, why := libOpFor(fqn, as(TypeReal))
	if why != "" {
		return nil, fc.unsupported(why)
	}
	intOp, why := libOpFor(fqn, as(TypeInt))
	if why != "" || intOp == realOp {
		return fc.libCall(realOp, fqn, params, args)
	}
	values := make([]Expr, len(args))
	exactArgs := make([]bool, len(args))
	for i, a := range args {
		values[i] = a.Value
		exactArgs[i] = fc.exactness(a.Value) == exactRational
	}
	t := intOp.Result()
	if t != realOp.Result() {
		t = TypeNum
	}
	var failed error
	branch := func(op LibOp, k Type) func([]Expr) Expr {
		return func(vs []Expr) Expr {
			bound := slices.Clone(args)
			for i := range bound {
				bound[i].Value = vs[i]
				if k == TypeInt {
					bound[i].Value = asInt(vs[i])
				}
			}
			x, err := fc.libCallExact(op, fqn, params, bound, exactArgs)
			if err != nil {
				failed = err
				return BoolLit{}
			}
			if t == TypeNum {
				return ToNum{X: x}
			}
			return x
		}
	}
	x := fc.split(values, branch(intOp, TypeInt), branch(realOp, TypeReal), t)
	return x, failed
}

// bindArgs compiles n's arguments in source order, each bound to one of params;
// every parameter must be bound, by position or by name. A value argument is
// an Arg indexed among the value parameters; a function value bound to an
// `in calc` parameter is returned among fargs, in parameter order.
// A function-value argument spends the step reading it, charged before the
// next value argument; trailing is what the arguments after the last spend.
func (fc *funcCompiler) bindArgs(n *ast.InvocationExpr, callee string, params []paramDecl) (args []Arg, fargs []funcValue, trailing int64, err error) {
	names := make([]string, len(params))
	valueIndex := make([]int, len(params))
	var fnCount, valueCount int
	for i, p := range params {
		names[i] = p.name
		if p.fn {
			valueIndex[i] = fnCount
			fnCount++
		} else {
			valueIndex[i] = valueCount
			valueCount++
		}
	}
	fargs = make([]funcValue, fnCount)
	bound := make([]bool, len(params))
	bindOne := func(i int, node ast.Node) error {
		if params[i].fn {
			f, err := fc.compileFuncArg(node, paramWhere(params[i].name))
			if err != nil {
				return err
			}
			if err := fc.checkFuncArgType(params[i], f); err != nil {
				return err
			}
			fargs[valueIndex[i]] = f
			if !f.dyn.IsFn() {
				trailing++
				bound[i] = true
				return nil
			}
			// A function value chosen at run time is passed as an argument, in order.
			v := f.read
			if trailing > 0 {
				v, trailing = charged(trailing, v), 0
			}
			args = append(args, Arg{Param: -1 - valueIndex[i], Value: v})
		} else {
			v, err := fc.compileExpr(node)
			if err != nil {
				return err
			}
			if trailing > 0 {
				v, trailing = charged(trailing, v), 0
			}
			args = append(args, Arg{Param: valueIndex[i], Value: v})
		}
		bound[i] = true
		return nil
	}
	if len(n.NamedArgs) > 0 {
		for _, na := range n.NamedArgs {
			i := paramIndex(names, na.Name)
			if i < 0 {
				return nil, nil, 0, fc.unsupported(fmt.Sprintf("%s has no parameter %s", callee, na.Name.Text()))
			}
			if bound[i] {
				return nil, nil, 0, fc.unsupported(fmt.Sprintf("%s binds parameter %s twice", callee, names[i]))
			}
			if err := bindOne(i, na.Value); err != nil {
				return nil, nil, 0, err
			}
		}
	} else {
		if len(n.Args) != len(params) {
			return nil, nil, 0, fc.unsupported(fmt.Sprintf("%s takes %d arguments, %d given", callee, len(params), len(n.Args)))
		}
		for i, a := range n.Args {
			if err := bindOne(i, a); err != nil {
				return nil, nil, 0, err
			}
		}
	}
	for i, b := range bound {
		if !b {
			return nil, nil, 0, fc.unsupported(fmt.Sprintf("%s: parameter %s is not bound", callee, names[i]))
		}
	}
	return args, fargs, trailing, nil
}

func paramIndex(params []string, name *ast.QualifiedName) int {
	if name == nil || len(name.Parts) != 1 {
		return -1
	}
	for i, p := range params {
		if p == name.Parts[0].Text {
			return i
		}
	}
	return -1
}

func (fc *funcCompiler) unsupported(what string) error {
	return &UnsupportedError{Calc: fc.fn.Name, What: what}
}

func (c *Compiler) name(sym *symbols.Symbol) string {
	if idx := c.resolver.Index(); idx != nil {
		if fqn := idx.GetFQN(sym); fqn != "" {
			return fqn
		}
	}
	return sym.Name
}

// unwrapped is members with each membership wrapper removed.
func unwrapped(members []ast.Node) []ast.Node {
	out := make([]ast.Node, 0, len(members))
	for _, m := range members {
		if inner := unwrap(m); inner != nil {
			out = append(out, inner)
		}
	}
	return out
}

// identOf gives a symbol a C/Go identifier, injectively: names of the owner
// chain are joined by `_s_`, non-alphanumeric runes (`_` too) become `_hex_`.
func identOf(sym *symbols.Symbol) string {
	var names []string
	for s := sym; s != nil; {
		names = append(names, s.Name)
		if s.OwnerScope == nil {
			break
		}
		s = s.OwnerScope.Owner()
	}
	var b strings.Builder
	b.WriteString("calc")
	for i := len(names) - 1; i >= 0; i-- {
		b.WriteString("_s_")
		encodeName(&b, names[i])
	}
	return b.String()
}

func encodeName(b *strings.Builder, name string) {
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			fmt.Fprintf(b, "_%x_", r)
		}
	}
}
