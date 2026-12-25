package migrate

import (
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// dimension is what the number an expression yields measures. A v1 value of a
// value type in a unit is a plain number understood in that unit, so v1 adds
// a mass and 5 as two numbers; v2 adds quantities, and a number beside one must
// be stated in its unit.
type dimension struct {
	// quantity names the quantity value the expression yields, "" for a plain number.
	quantity string
	// unit is the library unit its number is in, "" when the unit is not kept;
	// spelled refers to that unit from where the expression is written.
	unit, spelled string
	// derived marks a quantity no one library unit is known to state: a product,
	// a quotient or a function of quantities.
	derived bool
	// stated marks a derived quantity the expression itself writes in a unit,
	// `5 [SI::kg]`: a quantity for certain, where a quotient may be a number.
	stated bool
	// untyped marks what a feature of no type holds: anything handed to it.
	untyped bool
}

var (
	derivedDimension = dimension{derived: true}
	statedDimension  = dimension{derived: true, stated: true}
)

// plain reports whether the expression yields a number in no unit.
func (d dimension) plain() bool { return d.quantity == "" && !d.derived }

// held names the dimension for a refusal.
func (d dimension) held() string {
	switch {
	case d.stated:
		return "a quantity the expression states in a unit"
	case d.derived:
		return "a quantity no one library unit states"
	case d.quantity == "":
		return "a number in no unit"
	case d.unit == "":
		return d.quantity + " whose unit is not kept"
	}
	return d.quantity + " in " + d.unit
}

// alike is the dimension of two values an operator takes as numbers of one
// unit: the sides of a sum, a difference, a comparison, a conditional's branches.
// state says which plain side is to be stated in the other's unit, and why is
// the refusal when v2 would not read the two as v1 does.
func alike(left, right dimension) (result dimension, stateLeft, stateRight bool, why string) {
	switch {
	case left.plain() && right.plain():
		return dimension{}, false, false, ""
	case left.plain() || right.plain():
		measured := left
		if left.plain() {
			measured = right
		}
		if measured.derived || measured.unit == "" {
			return dimension{}, false, false, "a number in no unit stands beside " + measured.held() + ", so it has no unit to be stated in"
		}
		return measured, left.plain(), right.plain(), ""
	case left.derived || right.derived:
		return derivedDimension, false, false, ""
	case left.quantity != right.quantity || left.unit != right.unit:
		return dimension{}, false, false, left.held() + " stands beside " + right.held() + ", which v1 reads as two plain numbers and v2 does not"
	}
	return left, false, false, ""
}

// scaled is the dimension of left op right for a multiplicative operator: a
// quantity times or over a plain number is still that quantity in its unit.
func scaled(op string, left, right dimension) dimension {
	switch {
	case left.plain() && right.plain():
		return dimension{}
	case right.plain() && !left.derived && (op == "*" || op == "/"):
		return left
	case left.plain() && !right.derived && op == "*":
		return right
	}
	return derivedDimension
}

// stated writes t, a plain number, as a quantity in d's unit.
func (t translated) stated(d dimension) translated {
	return translated{expr: inUnit(t.expr, d.spelled), scalar: t.scalar, plural: t.plural, atomic: true, dim: d}
}

// measuredAlike states the plain one of two operands of op in the other's unit.
func measuredAlike(op string, left, right translated) (translated, translated, dimension, *refusal) {
	d, stateLeft, stateRight, why := alike(left.dim, right.dim)
	if why != "" {
		return left, right, d, &refusal{kind: refusedType, token: op, why: why}
	}
	if stateLeft {
		left = left.stated(d)
	}
	if stateRight {
		right = right.stated(d)
	}
	return left, right, d, nil
}

// measuredInto states value as what target holds: a plain number in the
// target's unit, a quantity only where the target is that quantity in that unit.
func measuredInto(token string, target dimension, value translated) (translated, *refusal) {
	switch {
	case target.untyped, target.plain() && value.dim.plain():
		return value, nil
	case target.plain() && value.dim.stated:
		return value, &refusal{kind: refusedType, token: token, why: value.dim.held() + " is not the number in no unit wanted"}
	case target.derived || value.dim.derived:
		return value, nil // what a product, a quotient or a function yields is not checked
	case target.plain():
		return value, &refusal{kind: refusedType, token: token, why: value.dim.held() + " is not the number in no unit wanted"}
	case value.dim.plain() && target.unit == "":
		return value, &refusal{kind: refusedType, token: token,
			why: "the number " + value.expr + notValueOf + target.quantity + " without a unit, and the unit of its type is not kept"}
	case value.dim.plain():
		return value.stated(target), nil
	case value.dim.quantity != target.quantity || value.dim.unit != target.unit:
		return value, &refusal{kind: refusedType, token: token, why: value.dim.held() + " is not the " + target.held() + " wanted, and v1 hands over its number alone"}
	}
	return value, nil
}

// dimension is the quantity w wants, plain when it wants none.
func (w wanted) dimension() dimension {
	return dimension{quantity: w.quantity, unit: w.unit, spelled: w.unitRef}
}

// measured reports whether w says what the number wanted measures: a quantity,
// or a number in no unit. A wanted value of no known numeric type says neither.
func (w wanted) measured() bool { return w.quantity != "" || isNumeric(w.scalar) }

// dimensionOf is the dimension of what feature f holds, its unit referred to from scope.
func (m *migration) dimensionOf(f, scope *sysmlv1.Element) dimension {
	typ := m.typedAs(f)
	if typ == nil {
		typ = m.inheritedType(f)
	}
	if typ == nil && m.mixedTypesNote(f) == "" {
		return dimension{untyped: true}
	}
	if typ == nil {
		if in := m.inherited(f); in.depth <= inheritedDepth {
			return m.sharedDimension(in.types, scope)
		}
	}
	return m.dimensionOfType(typ, scope)
}

func (m *migration) dimensionOfType(typ, scope *sysmlv1.Element) dimension {
	return wanted{}.measuredAs(m.measureOf(typ)).spelledAt(m, scope).dimension()
}

// sharedDimension is the one quantity in one unit every one of types measures,
// plain where they differ.
func (m *migration) sharedDimension(types []*sysmlv1.Element, scope *sysmlv1.Element) dimension {
	shared := m.dimensionOfType(types[0], scope)
	for _, t := range types[1:] {
		if m.dimensionOfType(t, scope) != shared {
			return dimension{}
		}
	}
	return shared
}

// v2Measures reads the dimensions of an expression already in v2 syntax, whose
// names are refs read at scope, and collects the edits stating its plain numbers.
type v2Measures struct {
	text  string
	dims  map[int]dimension // by the offset of a name's first step
	edits []textEdit
	why   string
}

type textEdit struct {
	at   int
	text string
}

// measuredV2 writes text, v2 expression syntax whose names are refs, with each
// number v1 adds to or compares with a quantity stated in that quantity's unit,
// and the whole stated as what want asks for; why refuses an expression v2
// would not read as v1 does.
func (m *migration) measuredV2(text string, refs []reference, scope *sysmlv1.Element, want wanted) (string, string) {
	text, d, why := m.measuredV2Operands(text, refs, scope)
	if kind, _ := exprLiteral(text); why != "" || kind != "" || !want.measured() {
		return text, why // a literal is stated in the wanted unit where its spelling is checked
	}
	stated, refused := measuredInto(text, want.spelledAt(m, scope).dimension(), translated{expr: text, dim: d})
	if refused != nil {
		return text, refused.why
	}
	return stated.expr, ""
}

// measuredV2Operands is measuredV2 before the whole is stated as what is
// wanted: the text with its operands stated, and the dimension it yields.
func (m *migration) measuredV2Operands(text string, refs []reference, scope *sysmlv1.Element) (string, dimension, string) {
	root, ok := parseExpr(text)
	if !ok {
		return text, dimension{}, ""
	}
	v := &v2Measures{text: text, dims: map[int]dimension{}}
	visible, _ := m.visibleFrom(scope)
	for _, r := range refs {
		if e, _, missing := m.resolve(r, visible, nil); missing == "" && e != nil && (e.Type == "Property" || e.Type == "Port" || e.Type == "Parameter") {
			v.dims[r.start] = m.dimensionOf(e, scope)
		}
	}
	d := v.walk(root)
	if v.why != "" {
		return text, d, v.why
	}
	sort.SliceStable(v.edits, func(i, j int) bool { return v.edits[i].at > v.edits[j].at })
	for _, e := range v.edits {
		text = text[:e.at] + e.text + text[e.at:]
	}
	return text, d, ""
}

// measuredV2Assigned states the right-hand side of a v2 assignment `target op
// rhs` as what the target holds; rhs is "" for `++` and `--`, whose 1 it returns.
func (m *migration) measuredV2Assigned(a v2Assignment, scope *sysmlv1.Element) (string, string) {
	target := m.dimensionOf(a.feature, scope)
	value := translated{expr: "1", atomic: true}
	if a.rhs != "" {
		text, d, why := m.measuredV2Operands(a.rhs, a.refs, scope)
		if why != "" {
			return "", why
		}
		value = translated{expr: text, dim: d}
	}
	switch a.op {
	case "*=", "/=", "%=":
		if !value.dim.plain() && !target.plain() {
			return "", a.name + ", " + target.held() + ", is scaled by " + value.dim.held() + ", which is no longer that quantity"
		}
		if target.plain() && !value.dim.plain() {
			return "", "the number " + a.name + " is scaled by " + value.dim.held()
		}
		return value.expr, ""
	}
	stated, refused := measuredInto(a.name+" "+a.op, target, value)
	if refused != nil {
		return "", refused.why
	}
	return stated.expr, ""
}

// span is the text n covers.
func (v *v2Measures) span(n ast.Node) (start, end int) {
	s := n.Span()
	return s.Offset - len(exprProbePrefix), s.End() - len(exprProbePrefix)
}

// state edits the plain number n into a quantity in d's unit.
func (v *v2Measures) state(n ast.Node, d dimension) {
	start, end := v.span(n)
	switch n.(type) {
	case *ast.LiteralInteger, *ast.LiteralReal:
		v.edits = append(v.edits, textEdit{end, " [" + d.spelled + "]"})
	default:
		// The closing edit is listed first: of two edits at one offset the later listed is applied first.
		v.edits = append(v.edits, textEdit{end, ") [" + d.spelled + "]"}, textEdit{start, "("})
	}
}

// alike reads two operands taken as numbers of one unit.
func (v *v2Measures) alike(left, right ast.Node) dimension {
	l, r := v.walk(left), v.walk(right)
	if _, absent := left.(*ast.NullExpr); absent {
		return r // no value is no number to state in a unit
	}
	if _, absent := right.(*ast.NullExpr); absent {
		return l
	}
	d, stateLeft, stateRight, why := alike(l, r)
	if why != "" && v.why == "" {
		v.why = why
	}
	if stateLeft {
		v.state(left, d)
	}
	if stateRight {
		v.state(right, d)
	}
	return d
}

// walk is the dimension of n.
func (v *v2Measures) walk(n ast.Node) dimension {
	switch e := n.(type) {
	case *ast.FeatureReference, *ast.FeatureChainExpr:
		start, _ := v.span(n)
		return v.dims[start]
	case *ast.OperatorExpr:
		return v.operator(e)
	case *ast.IndexExpr:
		if e.Bracket {
			return statedDimension
		}
		v.walk(e.Index)
		return v.walk(e.Operand) // one of a collection is what the collection holds
	case *ast.InvocationExpr:
		measured := false
		for _, a := range e.Args {
			measured = measured || !v.walk(a).plain()
		}
		for _, a := range e.NamedArgs {
			measured = measured || !v.walk(a.Value).plain()
		}
		if e.Operand != nil {
			measured = measured || !v.walk(e.Operand).plain()
		}
		if e.Type != nil && countsOrTests[e.Type.Text()] {
			return dimension{} // a count or a truth value, whatever the collection holds
		}
		if measured {
			return derivedDimension
		}
	case *ast.SequenceExpr:
		d, same := v.allOf(e.Elements)
		if same {
			return d // of plain numbers alone it is plain, whatever they are counted from
		}
		return derivedDimension
	case *ast.CollectExpr, *ast.SelectExpr, *ast.BodyExpr, *ast.ConstructorExpr:
		if v.readsQuantity(n) {
			return derivedDimension // not read: what it yields is left as written
		}
	}
	return dimension{}
}

// allOf is the one dimension every element holds, where they agree: a quantity
// in one unit, or a number in no unit.
func (v *v2Measures) allOf(elements []ast.Node) (dimension, bool) {
	if len(elements) == 0 {
		return dimension{}, true
	}
	first := v.walk(elements[0])
	same := !first.untyped && !first.derived
	for _, e := range elements[1:] {
		same = v.walk(e) == first && same // every element is read, for the numbers it states
	}
	return first, same
}

// countsOrTests are the SequenceFunctions the library declares to return a
// Natural or a Boolean: what they yield of a collection of quantities is no quantity.
var countsOrTests = map[string]bool{
	"SequenceFunctions::size": true, "SequenceFunctions::isEmpty": true, "SequenceFunctions::notEmpty": true,
	"SequenceFunctions::includes": true, "SequenceFunctions::includesOnly": true, "SequenceFunctions::excludes": true,
}

// readsQuantity reports whether n holds a name of a quantity or a number it
// states in a unit; an expression holding neither yields a number in no unit.
func (v *v2Measures) readsQuantity(n ast.Node) bool {
	start, end := v.span(n)
	for at, d := range v.dims {
		if at >= start && at < end && !d.plain() {
			return true
		}
	}
	stated := false
	ast.Inspect(n, func(c ast.Node) bool {
		if i, ok := c.(*ast.IndexExpr); ok && i.Bracket {
			stated = true
		}
		return !stated
	})
	return stated
}

func (v *v2Measures) operator(e *ast.OperatorExpr) dimension {
	binary := len(e.Operands) == 2
	switch e.Operator {
	case ast.OpAdd, ast.OpSub, ast.OpNullCoalesce:
		if binary {
			return v.alike(e.Operands[0], e.Operands[1])
		}
	case ast.OpLt, ast.OpGt, ast.OpLe, ast.OpGe, ast.OpEq, ast.OpNeq, ast.OpEqEqEq, ast.OpNeqEqEq:
		if binary {
			v.alike(e.Operands[0], e.Operands[1])
			return dimension{}
		}
	case ast.OpMul, ast.OpDiv, ast.OpMod:
		if binary {
			op := map[ast.OperatorKind]string{ast.OpMul: "*", ast.OpDiv: "/", ast.OpMod: "%"}[e.Operator]
			return scaled(op, v.walk(e.Operands[0]), v.walk(e.Operands[1]))
		}
	case ast.OpPow:
		if binary {
			if base, exponent := v.walk(e.Operands[0]), v.walk(e.Operands[1]); !base.plain() || !exponent.plain() {
				return derivedDimension
			}
			return dimension{}
		}
	case ast.OpNeg, ast.OpPos:
		if len(e.Operands) == 1 {
			return v.walk(e.Operands[0])
		}
	case ast.OpConditional:
		if len(e.Operands) == 3 {
			v.walk(e.Operands[0])
			return v.alike(e.Operands[1], e.Operands[2])
		}
	}
	for _, o := range e.Operands {
		v.walk(o)
	}
	return dimension{}
}
