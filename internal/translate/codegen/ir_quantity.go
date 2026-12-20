package codegen

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// tensorType is the library type every quantity value is of, and vectorType the
// one its vectors are of.
const (
	tensorType = "Quantities::TensorQuantityValue"
	vectorType = "Quantities::VectorQuantityValue"
)

// Quantity is what the compiler fixes of a quantity value: its unit, the type
// it is held as and a tensor's shape. Only magnitudes are left to run time.
type Quantity struct {
	// Mag is the compiled type of a scalar quantity's magnitude.
	Mag  Type
	Unit semantics.Unit
	// Exact is how the interpreter holds a magnitude that is no Integer.
	Exact exactness
	// Kind is the quantity value type a feature holding the quantity marked it
	// as (SysML v2 §9.8.9.1), nil for one no such feature has held.
	Kind *symbols.Symbol
	// Tensor is the shape of a vector or tensor quantity, nil for a scalar.
	Tensor *Tensor
	key    string
}

// FirstRead spends N steps the first time a run reaches Slot, then evaluates
// X: the interpreter materializes a model-level object once a run.
type FirstRead struct {
	Slot int
	N    int64
	X    Expr
}

func (x FirstRead) Type() Type { return x.X.Type() }

// Tensor is the shape of a vector (one dimension) or tensor quantity: Units
// holds one unit per component, in row-major order.
type Tensor struct {
	Dims  []int64
	Units []semantics.Unit
	// Exact is Quantity.Exact of each component.
	Exact []exactness
	// Ref names the measurement reference the tensor was constructed on, empty
	// once a calculation computed it; Bound is that reference's isBound.
	Ref   string
	Bound bool
}

// Uniform reports whether every component is in the same unit, which the
// tensor then prints once.
func (t *Tensor) Uniform() bool {
	first := t.Units[0]
	named := func(u semantics.Unit) bool { return u.Term.Dimensionless() && u.Product.NamesDimensionOne() }
	for _, u := range t.Units[1:] {
		if !first.Term.Same(u.Term) || (named(first) || named(u)) && !first.Product.Equal(u.Product) {
			return false
		}
	}
	return true
}

func (q *Quantity) String() string {
	if q.Tensor == nil {
		return fmt.Sprintf("quantity in [%s]", q.Unit)
	}
	dims := make([]string, len(q.Tensor.Dims))
	for i, d := range q.Tensor.Dims {
		dims[i] = fmt.Sprint(d)
	}
	return fmt.Sprintf("tensor quantity of dimensions [%s]", strings.Join(dims, ", "))
}

// unitKey identifies a unit by its spelling and what it reduces to.
func unitKey(u semantics.Unit) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q %q %v/%v", u.Text, u.Product.String(), u.Term.Scale.Num, u.Term.Scale.Den)
	for _, f := range u.Term.Factors {
		fmt.Fprintf(&b, " %s^%v", symbols.FQNOf(f.Unit), f.Exponent)
	}
	return b.String()
}

// quantityType is the type of the scalar quantities of magnitude type mag in
// unit, held as kind. Equal quantity types are the same Type value.
func (c *Compiler) quantityType(mag Type, unit semantics.Unit, kind *symbols.Symbol, exact exactness) Type {
	if mag == TypeInt {
		exact = binary64
	}
	return c.internQuantity(&Quantity{Mag: mag, Unit: unit, Kind: kind, Exact: exact,
		key: fmt.Sprintf("s %d %d %s %s", mag.k, exact, unitKey(unit), symbols.FQNOf(kind))})
}

// tensorTypeOf is the type of the vector or tensor quantities of shape t.
func (c *Compiler) tensorTypeOf(t *Tensor) Type {
	var b strings.Builder
	fmt.Fprintf(&b, "t %v %q %v %v", t.Dims, t.Ref, t.Bound, t.Exact)
	for _, u := range t.Units {
		b.WriteString(" | " + unitKey(u))
	}
	return c.internQuantity(&Quantity{Tensor: t, key: b.String()})
}

func (c *Compiler) internQuantity(q *Quantity) Type {
	if have, ok := c.quantities[q.key]; ok {
		return Type{k: kindQty, Q: have}
	}
	if c.quantities == nil {
		c.quantities = map[string]*Quantity{}
	}
	c.quantities[q.key] = q
	return Type{k: kindQty, Q: q}
}

// IsQuantity reports whether t's values are scalar quantities.
func (t Type) IsQuantity() bool { return t.k == kindQty && t.Q.Tensor == nil }

// IsTensor reports whether t's values are vector or tensor quantities.
func (t Type) IsTensor() bool { return t.k == kindQty && t.Q.Tensor != nil }

// Magnitude is the type compiled code holds t's values as: a quantity as its
// magnitude, a tensor as the sequence of its components' magnitudes.
func (t Type) Magnitude() Type {
	if t.k != kindQty {
		return t
	}
	if t.Q.Tensor != nil {
		return TypeSeqNum
	}
	m := t.Q.Mag
	m.many, m.unset = t.many, t.unset
	return m
}

// AsQty is the magnitude X as a quantity of type T.
type AsQty struct {
	X Expr
	T Type
}

// Mag is the magnitude of the quantity X.
type Mag struct{ X Expr }

// Rescale is the Real X given over the scale From expressed over the scale To,
// as semantics.ConvertMagnitude computes it; a result no Real holds fails.
type Rescale struct {
	X        Expr
	From, To semantics.Scale
}

func (x AsQty) Type() Type { return x.T }
func (x Mag) Type() Type   { return x.X.Type().Magnitude() }
func (Rescale) Type() Type { return TypeReal }

// factor is the ratio of the scales, as the numerator and denominator
// semantics.ConvertMagnitude multiplies and divides by.
func (x Rescale) factor() (num, den float64) {
	return x.From.Num * x.To.Den, x.From.Den * x.To.Num
}

// QuantityPrint is how a quantity result prints: Open, the magnitude, Close.
// Each prints a tensor's magnitudes with their Units; Seq a sequence of scalars.
type QuantityPrint struct {
	Open, Close string
	Each, Seq   bool
	Units       []string
}

// quantityPrint is how a result of type t prints, nil where t is no quantity;
// held is a tensor leaving the program as the one element of a sequence.
func quantityPrint(t Type, held bool) *QuantityPrint {
	switch {
	case t.k != kindQty || t.MayUnset():
		return nil
	case t.Q.Tensor != nil:
	case t.Many():
		return &QuantityPrint{Close: unitText(t.Q.Unit), Seq: true}
	default:
		return &QuantityPrint{Close: unitText(t.Q.Unit)}
	}
	shape := t.Q.Tensor
	p := &QuantityPrint{Open: "⟨", Close: "⟩", Each: true, Units: make([]string, len(shape.Units))}
	if len(shape.Dims) > 1 {
		dims := make([]string, len(shape.Dims))
		for i, d := range shape.Dims {
			dims[i] = fmt.Sprint(d)
		}
		p.Open, p.Close = "Tensor("+strings.Join(dims, ", ")+")[", "]"
	}
	if shape.Uniform() {
		p.Close += unitText(shape.Units[0])
	} else {
		for i, unit := range shape.Units {
			p.Units[i] = unitText(unit)
		}
	}
	if t.Many() || held {
		p.Open, p.Close = "["+p.Open, p.Close+"]"
	}
	return p
}
