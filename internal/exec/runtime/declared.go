package runtime

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// DeclaredReader reads feature values as the model declares them for a concrete
// carrier, materializing each element once and starting no behavior.
type DeclaredReader struct {
	ctx     *Context
	objects map[*symbols.Symbol]*Instance
}

// NewDeclaredReader creates a reader over a fresh, behavior-free runtime context.
// model carries the checker's argument typing, as NewModel requires: a feature
// valued by a call is read through it, and fails with errNoArgumentTyper without one.
func NewDeclaredReader(model *semantics.Model, resolver *resolve.Resolver) *DeclaredReader {
	ctx := NewContext(NewModel(model, resolver), DefaultMaxSteps)
	ctx.declarative = true
	return &DeclaredReader{ctx: ctx, objects: make(map[*symbols.Symbol]*Instance)}
}

// NewDeclaredReaderIn creates a reader on a fresh declarative context seeded
// from held: its tool runner, so tool-computed calcs a derived feature calls
// answer through the same runner, the parser reading the units they answer
// in, the budgets it runs under, its unit system, and the notes a run makes, which held's own
// Notes report.
func NewDeclaredReaderIn(held *Context) *DeclaredReader {
	r := NewDeclaredReader(held.Semantics(), held.Resolver())
	r.ctx.model.parse = held.model.parse
	if err := r.ctx.SetBudgets(held.Budgets()); err != nil {
		// held's budgets were validated when it was configured.
		panic(err)
	}
	r.ctx.unitSystem = held.unitSystem
	r.ctx.SetToolRunner(held.ToolRunner())
	r.ctx.forwardNotes = held.note
	// A note held reports keeps the serial it was made under.
	r.ctx.choiceSerials = held.choiceSerials
	return r
}

// Read evaluates the named feature of the element sym denotes, resolving every
// leaf through that element's redefinitions. An unbound leaf is a *NoValueError.
func (r *DeclaredReader) Read(sym *symbols.Symbol, name string) (Value, error) {
	inst, err := r.objectOf(sym)
	if err != nil {
		return Value{}, err
	}
	fv, err := inst.GetFeatureValue(r.ctx, name)
	if err != nil {
		return Value{}, err
	}
	val, err := r.ctx.readFeatureValue(fv, name)
	if err != nil {
		return Value{}, err
	}
	if r.ctx.HoldsNoValue(val) {
		return Value{}, &NoValueError{Feature: name, Symbol: fv.Feature.Symbol}
	}
	return val, nil
}

// Validate checks every assertion about the object the element declares, and the
// objects it holds, as the model declares them: ErrNotAnObject for an element
// with no object (a package, an attribute).
func (r *DeclaredReader) Validate(sym *symbols.Symbol, scopes []*symbols.Scope) (ValidationReport, error) {
	if sym == nil {
		return ValidationReport{}, fmt.Errorf("%w: no element to validate", ErrUnresolvedReference)
	}
	if err := RequireObject(sym); err != nil {
		return ValidationReport{}, err
	}
	inst, err := r.objectOf(sym)
	if err != nil {
		return ValidationReport{}, err
	}
	return r.ctx.ValidateObject(inst, scopes)
}

// VerificationVerdictsIn runs the verification cases in scopes whose objective
// verifies req, in the reader's behavior-free context.
func (r *DeclaredReader) VerificationVerdictsIn(scopes []*symbols.Scope, req *symbols.Symbol) []VerificationVerdict {
	return r.ctx.VerificationVerdictsIn(scopes, req)
}

// objectOf materializes the element once, so all its features read from one object.
func (r *DeclaredReader) objectOf(sym *symbols.Symbol) (*Instance, error) {
	if sym == nil {
		return nil, fmt.Errorf("%w: no element to read", ErrUnresolvedReference)
	}
	if inst, ok := r.objects[sym]; ok {
		return inst, nil
	}
	mark := len(r.ctx.created)
	inst, err := r.ctx.materialize(sym, 0, nil, "")
	if err != nil {
		r.ctx.abandonInstancesSince(mark)
		return nil, err
	}
	if r.ctx.registersOccurrence(sym) {
		r.ctx.occurrences[sym] = []int64{inst.ID}
	}
	r.objects[sym] = inst
	return inst, nil
}

// QuantityUnary applies a unary operator to a quantity as evaluation does: a
// point on a measurement scale (`26.85 [SI::'°C_abs']`) has no negative.
func (r *DeclaredReader) QuantityUnary(op ast.OperatorKind, q semantics.Quantity) (semantics.Quantity, error) {
	if op == ast.OpNeg && q.Num.IsNumeric() {
		return scalarQuantity(r.ctx.negateQuantity(&q))
	}
	return semantics.QuantityUnary(op, q)
}

// QuantityBinary applies a binary operator to two quantities as evaluation does,
// the affine cases of a point on a measurement scale included.
func (r *DeclaredReader) QuantityBinary(op ast.OperatorKind, left, right semantics.Quantity) (semantics.Quantity, error) {
	if left.Unit.None() && right.Unit.None() || !left.Num.IsNumeric() || !right.Num.IsNumeric() {
		return semantics.QuantityBinary(op, left, right)
	}
	switch op {
	case ast.OpAdd, ast.OpSub:
		return scalarQuantity(r.ctx.addQuantities(lower.OperatorOf(op), &left, &right))
	case ast.OpMul, ast.OpDiv:
		return scalarQuantity(r.ctx.scaleQuantities(lower.OperatorOf(op), &left, &right))
	case ast.OpPow:
		if !right.Unit.None() {
			return semantics.Quantity{}, semantics.ErrQuantityOperand
		}
		return scalarQuantity(r.ctx.powQuantity(&left, right.Num))
	case ast.OpEq, ast.OpNeq:
		return scalarQuantity(r.ctx.equalQuantities(lower.OperatorOf(op), &left, &right))
	case ast.OpLt, ast.OpGt, ast.OpLe, ast.OpGe:
		return scalarQuantity(r.ctx.compareQuantities(lower.OperatorOf(op), &left, &right))
	}
	return semantics.Quantity{}, semantics.ErrQuantityOperand
}

// CompareMagnitudes orders two quantities on the left one's reference, a point
// on a measurement scale carried through its anchor.
func (r *DeclaredReader) CompareMagnitudes(left, right semantics.Quantity) (int, error) {
	return r.ctx.compareMagnitudes(&left, &right)
}

// scalarQuantity reads an evaluated scalar result back as a quantity: a bare
// constant is one in no unit.
func scalarQuantity(val Value, err error) (semantics.Quantity, error) {
	if err != nil {
		return semantics.Quantity{}, err
	}
	switch val.Kind {
	case ValQuantity:
		return *val.Quantity(), nil
	case ValConst:
		return semantics.Quantity{Num: val.Const, Unit: semantics.UnitOne()}, nil
	}
	return semantics.Quantity{}, fmt.Errorf("%w: %s is no quantity", ErrTypeMismatch, val.Kind)
}
