package codegen

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A tensor quantity is the row-major sequence of its components' magnitudes;
// its shape and units are static, so operations compile component by component.

const (
	tensorConstructor = "TensorCalculations::["
	tensorIsZero      = "TensorCalculations::isZeroTensorQuantity"
	tensorIsUnit      = "TensorCalculations::isUnitTensorQuantity"
)

// dimsText is how the interpreter prints a tensor's dimensions.
func dimsText(dims []int64) string {
	parts := make([]string, len(dims))
	for i, d := range dims {
		parts[i] = fmt.Sprint(d)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// operandOrder is whether a tensor operation reads t as a tensor proper: one
// of order two or more, a vector having calculations of its own.
func operandOrder(t Type) bool { return t.IsTensor() && len(t.Q.Tensor.Dims) > 1 }

// components reads the tensor or scalar quantity x as its dimensions and one
// magnitude per component, evaluating x once into a temporary appended to lets.
func (fc *funcCompiler) components(x Expr, what string, lets []Let) ([]int64, []magnitude, []Let, error) {
	t := x.Type()
	if !t.IsTensor() {
		m, err := fc.magnitudeOf(x, what)
		if err != nil {
			return nil, nil, nil, err
		}
		m.x, lets = fc.hoist(m.x, lets)
		return []int64{}, []magnitude{m}, lets, nil
	}
	fc.c.collections = true
	seq, _ := stripUnit(x)
	seq, lets = fc.hoist(seq, lets)
	out := make([]magnitude, len(t.Q.Tensor.Units))
	for i, unit := range t.Q.Tensor.Units {
		// A component is read as the scalar quantity it is, which says how it is held.
		component := AsQty{X: Index{Seq: seq, I: IntLit{Value: int64(i + 1)}}, T: fc.c.quantityType(TypeNum, unit, nil, t.Q.Tensor.Exact[i])}
		out[i] = magnitude{x: Mag{X: component}, unit: unit}
	}
	return t.Q.Tensor.Dims, out, lets, nil
}

// tensorOf is the tensor of dimensions dims computed component by component.
func (fc *funcCompiler) tensorOf(dims []int64, components []magnitude, ref string, bound bool) (Expr, error) {
	fc.c.collections = true
	shape := &Tensor{Dims: dims, Units: make([]semantics.Unit, len(components)), Exact: make([]exactness, len(components)), Ref: ref, Bound: bound}
	elems := make([]Expr, len(components))
	units := false
	for i, m := range components {
		x, exact, err := fc.held(m.x, false)
		if err != nil {
			return nil, err
		}
		shape.Units[i], shape.Exact[i], elems[i] = m.unit, exact, x
		if x.Type() != TypeNum {
			elems[i] = ToNum{X: x}
		}
		units = units || !m.unit.None()
	}
	if !units {
		return nil, fc.unsupported("a tensor whose components are all bare numbers, an Array")
	}
	return AsQty{X: SeqLit{Elems: elems, T: TypeSeqNum}, T: fc.c.tensorTypeOf(shape)}, nil
}

func bound(x Expr, lets []Let) Expr {
	for i := len(lets) - 1; i >= 0; i-- {
		x = Let{Name: lets[i].Name, Value: lets[i].Value, In: x}
	}
	return x
}

// tensorOperator is the binary operator n where an operand is a vector or
// tensor quantity, as TensorCalculations and VectorFunctions define it.
func (fc *funcCompiler) tensorOperator(n *ast.OperatorExpr, l, r Expr) (Expr, error) {
	op := n.Operator
	what := fmt.Sprintf("'%s'", op)
	refuse := func() (Expr, error) {
		return nil, fc.unsupported(fmt.Sprintf("%s over %s and %s", what, l.Type(), r.Type()))
	}
	lt, rt := l.Type(), r.Type()
	if lt.k != kindQty && !numeric(lt) || rt.k != kindQty && !numeric(rt) {
		return refuse()
	}
	vectors := !operandOrder(lt) && !operandOrder(rt)
	ldims, lc, lets, err := fc.components(l, what, nil)
	if err != nil {
		return nil, err
	}
	rdims, rc, lets, err := fc.components(r, what, lets)
	if err != nil {
		return nil, err
	}
	name := "TensorCalculations::" + what
	if vectors {
		name = "VectorFunctions::" + what
	}
	fail := func(failure string) (Expr, error) {
		operands := make([]Expr, len(lets))
		for i, let := range lets {
			operands[i] = let.Value
		}
		return fc.unitFailure(failure, operands...), nil
	}
	var out []magnitude
	dims := ldims
	switch {
	case (op == ast.OpEq || op == ast.OpNeq) && lt.IsTensor() && rt.IsTensor():
		var same Expr = BoolLit{Value: dimsText(ldims) == dimsText(rdims)}
		for i := 0; i < len(lc) && dimsText(ldims) == dimsText(rdims); i++ {
			eq, failure, err := fc.quantityComparison(&ast.OperatorExpr{Operator: ast.OpEq}, lc[i], rc[i])
			if err != nil {
				return nil, err
			}
			if failure != "" {
				// Components of unlike units are unequal, not an error.
				same = BoolLit{}
				break
			}
			if i == 0 {
				same = eq
			} else {
				same = Binary{Op: ast.OpAnd, L: same, R: eq, T: TypeBool}
			}
		}
		if op == ast.OpNeq {
			same = Unary{Op: ast.OpNot, X: same, T: TypeBool}
		}
		return bound(same, lets), nil
	case (op == ast.OpAdd || op == ast.OpSub) && vectors && lt.IsTensor() && rt.IsTensor():
		if len(lc) != len(rc) {
			return fail(fmt.Sprintf("type mismatch: function %s requires vectors of equal dimension, got %d and %d", name, len(lc), len(rc)))
		}
		for i := range lc {
			m, failure, err := fc.quantityArithmetic(op, lc[i], rc[i])
			if err != nil {
				return nil, err
			}
			if failure != "" {
				return fail(fmt.Sprintf("function %s: %s", name, failure))
			}
			out = append(out, m)
		}
	case op == ast.OpDiv && vectors && lt.IsTensor() && !rt.IsTensor():
		if divisor, constant := constRat(rc[0].x); rc[0].unit.None() && (!constant || divisor.Sign() == 0) {
			return nil, fc.unsupported("a vector quantity divided by a number that is not a non-zero literal")
		}
		for _, component := range lc {
			m, failure, err := fc.quantityArithmetic(op, component, rc[0])
			if err != nil {
				return nil, err
			}
			if failure != "" {
				return fail(failure)
			}
			out = append(out, m)
		}
	case (op == ast.OpAdd || op == ast.OpSub) && !vectors && lt.k == kindQty && rt.k == kindQty:
		if dimsText(ldims) != dimsText(rdims) {
			return fail(fmt.Sprintf("multiplicity violation: function %s: dimensions %s and %s differ; both parameters are TensorQuantityValue[1] of one shape", name, dimsText(ldims), dimsText(rdims)))
		}
		for i := range lc {
			m, failure, err := fc.quantityArithmetic(op, lc[i], rc[i])
			if err != nil {
				return nil, err
			}
			if failure != "" {
				return fail(fmt.Sprintf("function %s: %s", name, failure))
			}
			out = append(out, m)
		}
	case op == ast.OpMul && !lt.IsTensor() != !rt.IsTensor():
		// Either way round, each component is the scalar times it.
		scalar, tensor := lc[0], rc
		if lt.IsTensor() {
			scalar, tensor, dims = rc[0], lc, ldims
		} else {
			dims = rdims
		}
		for _, component := range tensor {
			m, failure, err := fc.quantityArithmetic(op, scalar, component)
			if err != nil {
				return nil, err
			}
			if failure != "" {
				return fail(failure)
			}
			out = append(out, m)
		}
	default:
		return refuse()
	}
	x, err := fc.tensorOf(dims, out, "", false)
	if err != nil {
		return nil, err
	}
	return bound(x, lets), nil
}

// vectorSign is the unary `-` or `+` of the vector quantity x, each axis
// signed; the interpreter signs no tensor of a higher order.
func (fc *funcCompiler) vectorSign(op ast.OperatorKind, x Expr) (Expr, error) {
	if operandOrder(x.Type()) {
		return nil, fc.unsupported(fmt.Sprintf("unary '%s' over a %s", op, x.Type()))
	}
	dims, components, lets, err := fc.components(x, fmt.Sprintf("unary '%s'", op), nil)
	if err != nil {
		return nil, err
	}
	for i := range components {
		if components[i].x, err = fc.signOf(op, components[i].x); err != nil {
			return nil, err
		}
	}
	signed, err := fc.tensorOf(dims, components, "", false)
	if err != nil {
		return nil, err
	}
	return bound(signed, lets), nil
}

// sequenceNodes are the expressions a sequence expression lists; any other
// expression is the one it is.
func sequenceNodes(n ast.Node) []ast.Node {
	switch n := n.(type) {
	case *ast.SequenceExpr:
		return n.Elements
	case *ast.BodyExpr:
		if len(n.Members) == 1 {
			if inner := unwrap(n.Members[0]); inner != nil {
				return sequenceNodes(inner)
			}
		}
	}
	return []ast.Node{n}
}

// literalIntegers reads n as the Integer literals it lists.
func literalIntegers(n ast.Node) ([]int64, bool) {
	var out []int64
	for _, e := range sequenceNodes(n) {
		lit, ok := e.(*ast.LiteralInteger)
		if !ok {
			return nil, false
		}
		v, ok := semantics.ParseInteger(lit.Value)
		if !ok {
			return nil, false
		}
		i, ok := v.Int64()
		if !ok {
			return nil, false
		}
		out = append(out, i)
	}
	return out, true
}

// tensorComponent is `t#(i, j, …)`, the scalar quantity at those indexes of
// the tensor x.
func (fc *funcCompiler) tensorComponent(n *ast.IndexExpr, x Expr) (Expr, error) {
	dims := x.Type().Q.Tensor.Dims
	indexes, ok := literalIntegers(n.Index)
	if !ok {
		return nil, fc.unsupported("a tensor index that is not an Integer literal: the component's unit is fixed where the calc is compiled")
	}
	index, err := fc.compileExpr(n.Index)
	if err != nil {
		return nil, err
	}
	_, components, lets, err := fc.components(x, "'#'", nil)
	if err != nil {
		return nil, err
	}
	// The indexes are evaluated after the tensor, for the steps they spend.
	_, lets = fc.hoist(index, lets)
	fail := func(failure string) (Expr, error) {
		return bound(fc.unitFailure(failure), lets), nil
	}
	if len(indexes) != len(dims) {
		return fail(fmt.Sprintf("multiplicity violation: BaseFunctions::'#': %d indexes address an array of rank %d (indexes: Positive[n], n = arr.rank)", len(indexes), len(dims)))
	}
	offset := int64(0)
	for i, at := range indexes {
		if at < 1 || at > dims[i] {
			return fail(fmt.Sprintf("index out of range: BaseFunctions::'#': index %d is %d, dimension %d has 1..%d", i+1, at, i+1, dims[i]))
		}
		offset = offset*dims[i] + at - 1
	}
	component, err := fc.quantityOf(components[offset])
	if err != nil {
		return nil, err
	}
	return bound(component, lets), nil
}

// tensorFeature is the feature name of the tensor x.
func (fc *funcCompiler) tensorFeature(x Expr, name, written string) (Expr, error) {
	shape := x.Type().Q.Tensor
	if len(shape.Dims) < 2 && name == "isBound" {
		return nil, fc.unsupported(fmt.Sprintf("%s: a vector quantity has no feature isBound", written))
	}
	fc.c.collections = true
	seq, _ := stripUnit(x)
	if name == "num" {
		for _, exact := range shape.Exact {
			if exact != binary64 {
				return nil, fc.unsupported(fmt.Sprintf("%s: the numbers of a tensor with an exact Rational component, which a sequence of numbers does not keep exact", written))
			}
		}
		return seq, nil
	}
	_, lets := fc.hoist(seq, nil)
	switch name {
	case "dimensions":
		dims := make([]Expr, len(shape.Dims))
		for i, d := range shape.Dims {
			dims[i] = IntLit{Value: d}
		}
		return bound(SeqLit{Elems: dims, T: TypeSeqInt}, lets), nil
	case "order", "rank":
		return bound(IntLit{Value: int64(len(shape.Dims))}, lets), nil
	case "flattenedSize":
		return bound(IntLit{Value: int64(len(shape.Units))}, lets), nil
	case "isBound":
		if shape.Ref == "" {
			return nil, fc.unsupported(fmt.Sprintf("%s: whether a tensor a calculation computed is bound, which the library does not state", written))
		}
		return bound(BoolLit{Value: shape.Bound}, lets), nil
	}
	return nil, fc.unsupported(fmt.Sprintf("%s: feature %s of a tensor quantity", written, name))
}

// tensorReference reads the TensorMeasurementReference n names: the
// dimensions, component units and boundness its declaration states.
func (fc *funcCompiler) tensorReference(n ast.Node) (*Tensor, error) {
	refuse := func(why string) (*Tensor, error) {
		return nil, fc.unsupported("a tensor on a measurement reference " + why)
	}
	ref, ok := unwrap(n).(*ast.FeatureReference)
	if !ok {
		return refuse("that is computed rather than named")
	}
	sym, ok := fc.c.resolver.ResolveQualified(fc.scope, ref.Name)
	if !ok || sym == nil {
		return refuse("that does not resolve")
	}
	model := fc.c.model
	stated := func(name string) ast.Node {
		member, ok := model.LookupMember(sym, name)
		if !ok || member == nil {
			return nil
		}
		u, _ := member.Decl.(*ast.Usage)
		if u == nil {
			return nil
		}
		return u.Value
	}
	shape := &Tensor{Ref: fc.c.name(sym)}
	dims := stated("dimensions")
	if dims == nil {
		return refuse(fmt.Sprintf("(%s) that states no dimensions", shape.Ref))
	}
	if shape.Dims, ok = literalIntegers(dims); !ok || len(shape.Dims) == 0 {
		return refuse(fmt.Sprintf("(%s) whose dimensions are not Integer literals", shape.Ref))
	}
	size := int64(1)
	for _, d := range shape.Dims {
		if d < 1 || size > maxTensorComponents/d {
			return refuse(fmt.Sprintf("(%s) of dimensions %s", shape.Ref, dimsText(shape.Dims)))
		}
		size *= d
	}
	mRefs := stated("mRefs")
	if mRefs == nil {
		return refuse(fmt.Sprintf("(%s) that states no mRefs", shape.Ref))
	}
	for _, e := range sequenceNodes(mRefs) {
		unit, err := model.UnitOfExpr(sym.Scope, e)
		if err != nil {
			return refuse(fmt.Sprintf("(%s): %v", shape.Ref, err))
		}
		for _, power := range unit.Product.Powers {
			if power.Unit == nil || model.IsMeasurementScale(power.Unit) {
				return refuse(fmt.Sprintf("(%s) whose component reference %s is not a unit", shape.Ref, unit))
			}
		}
		shape.Units = append(shape.Units, unit)
	}
	if int64(len(shape.Units)) != size {
		return refuse(fmt.Sprintf("(%s) stating %d mRefs for dimensions %s", shape.Ref, len(shape.Units), dimsText(shape.Dims)))
	}
	switch isBound := stated("isBound").(type) {
	case nil:
	case *ast.LiteralBool:
		shape.Bound = isBound.Value
	default:
		return refuse(fmt.Sprintf("(%s) whose isBound is not a literal", shape.Ref))
	}
	return shape, nil
}

// maxTensorComponents bounds the components compiled one by one.
const maxTensorComponents = 4096

// compileTensorCall is an invocation of a TensorCalculations function.
func (fc *funcCompiler) compileTensorCall(n *ast.InvocationExpr, fqn string) (Expr, error) {
	want := 1
	if fqn == tensorConstructor {
		want = 2
	}
	if n.Operand != nil || len(n.NamedArgs) != 0 || len(n.Args) != want {
		return nil, fc.unsupported(fmt.Sprintf("an invocation of %s other than with its %d positional arguments", fqn, want))
	}
	x, err := fc.compileExpr(n.Args[0])
	if err != nil {
		return nil, err
	}
	x = fc.need(x)
	if fqn == tensorConstructor {
		return fc.constructTensor(n, x)
	}
	if x.Type().k != kindQty || x.Type().Many() || x.Type().MayUnset() {
		return nil, fc.unsupported(fmt.Sprintf("a %s as the argument of %s", x.Type(), fqn))
	}
	dims, components, lets, err := fc.components(x, fqn, nil)
	if err != nil {
		return nil, err
	}
	if fqn == tensorIsUnit && (len(dims) != 2 || dims[0] != dims[1]) {
		return nil, fc.unsupported(fmt.Sprintf("%s of dimensions %s: only a square tensor of order two has an identity", fqn, dimsText(dims)))
	}
	// Every component is zero, or for the identity one on the diagonal.
	var all Expr = BoolLit{Value: true}
	for i := len(components) - 1; i >= 0; i-- {
		want := int64(0)
		if fqn == tensorIsUnit && int64(i)%(dims[0]+1) == 0 {
			want = 1
		}
		c, err := fc.coerce(components[i].x, TypeNum, "")
		if err != nil {
			return nil, err
		}
		is, err := fc.rationalComparison(Binary{Op: ast.OpEq, L: c, R: ToNum{X: IntLit{Value: want}}, T: TypeBool})
		if err != nil {
			return nil, err
		}
		all = Cond{C: is, Then: all, Else: BoolLit{}, T: TypeBool}
	}
	return bound(all, lets), nil
}

// constructTensor is TensorCalculations::'[': the numbers elements, one per
// component of the measurement reference the second argument names.
func (fc *funcCompiler) constructTensor(n *ast.InvocationExpr, elements Expr) (Expr, error) {
	shape, err := fc.tensorReference(n.Args[1])
	if err != nil {
		return nil, err
	}
	if !numeric(elements.Type()) {
		return nil, fc.unsupported(fmt.Sprintf("a %s as the elements of a tensor", elements.Type()))
	}
	lit, ok := bare(elements).(SeqLit)
	count := 1
	if elements.Type().Many() {
		if !ok {
			return nil, fc.unsupported("tensor elements that are not listed one by one: their count is fixed where the calc is compiled")
		}
		for _, e := range lit.Elems {
			if !e.Type().Scalar() {
				return nil, fc.unsupported("tensor elements that are not listed one by one: their count is fixed where the calc is compiled")
			}
		}
		count = len(lit.Elems)
	}
	fc.c.collections = true
	seq, err := fc.coerce(elements, TypeSeqNum, "the elements of a tensor")
	if err != nil {
		return nil, err
	}
	shape.Exact = make([]exactness, len(shape.Units))
	for i := range shape.Exact {
		element := elements
		if ok {
			element = lit.Elems[min(i, count-1)]
		}
		if _, shape.Exact[i], err = fc.held(element, true); err != nil {
			return nil, err
		}
	}
	seq, lets := fc.hoist(seq, nil)
	if count != len(shape.Units) {
		failure := fmt.Sprintf("multiplicity violation: function %s: %d elements for a reference of dimensions %s: the declaration `in elements: Number[1..n]` has `n = mRef.flattenedSize` = %d, and Array binds mRefs to one reference per component",
			"TensorCalculations::'['", count, dimsText(shape.Dims), len(shape.Units))
		return fc.readReference(n.Args[1], bound(fc.unitFailure(failure), lets))
	}
	if len(shape.Dims) == 1 {
		shape.Ref, shape.Bound = "", false
	}
	return fc.readReference(n.Args[1], bound(AsQty{X: seq, T: fc.c.tensorTypeOf(shape)}, lets))
}

// readReference is x once the measurement reference n names is read: the step
// reading it spends, and those making its object does the first time in a run.
func (fc *funcCompiler) readReference(n ast.Node, x Expr) (Expr, error) {
	sym, ok := fc.c.resolver.ResolveQualified(fc.scope, unwrap(n).(*ast.FeatureReference).Name)
	if !ok || sym == nil {
		return nil, fc.unsupported("a tensor on a measurement reference that does not resolve")
	}
	c := fc.c
	steps, measured := c.readSteps[sym]
	if !measured {
		if c.measure == nil {
			return nil, fc.unsupported(fmt.Sprintf("a tensor on a measurement reference (%s) with no interpreter to measure the steps reading it spends", c.name(sym)))
		}
		var err error
		if steps, err = c.measure(n, fc.scope); err != nil {
			return nil, fc.unsupported(fmt.Sprintf("a tensor on a measurement reference (%s) the interpreter does not read: %v", c.name(sym), err))
		}
		c.readSteps[sym] = steps
	}
	if steps > 1 {
		slot, ok := c.firstReads[sym]
		if !ok {
			slot = len(c.firstReads)
			c.firstReads[sym] = slot
		}
		x = FirstRead{Slot: slot, N: steps - 1, X: x}
	}
	return restep(min(steps, 1), x), nil
}
