// Package queryexec executes immutable document-query plans.
package queryexec

import (
	"math"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ValueKind classifies one scalar query value.
type ValueKind string

const (
	ValueElement ValueKind = "element"
	// ValueObject is a runtime object a session holds, `car.wheels[2]`, as opposed
	// to the model element declaring it.
	ValueObject ValueKind = "object"
	// ValueVerdict is an assertion checked about an object, carried as a row whose
	// declaration is the asserting element.
	ValueVerdict ValueKind = "verdict"
	// ValueState is one active state of an object's state machine, carried as a
	// row whose declaration is the state.
	ValueState ValueKind = "state"
	// ValueEvent is one record of a session's trace, carried as a row whose
	// declaration is the behavior that made it.
	ValueEvent   ValueKind = "event"
	ValueString  ValueKind = "string"
	ValueInteger ValueKind = "integer"
	ValueReal    ValueKind = "real"
	// ValueRational is an exact non-integer Rational, `1/3` or `0.1`.
	ValueRational ValueKind = "rational"
	ValueBoolean  ValueKind = "boolean"
	ValueInfinity ValueKind = "infinity"
	// ValueQuantity is a magnitude in a measurement unit, `2290000 [kg]`.
	ValueQuantity ValueKind = "quantity"
	// ValueConnectorEnd is one end of a connector usage, reached by navigating
	// its Connector::connectorEnd: it names the features its attachment walks.
	ValueConnectorEnd ValueKind = "connectorEnd"
)

// Value is one immutable scalar carried through query execution.
type Value struct {
	kind     ValueKind
	element  *symbols.Symbol
	object   *runtime.Instance
	verdict  *Verdict
	state    *State
	event    *Event
	text     string
	integer  semantics.Value
	real     float64
	boolean  bool
	quantity *semantics.Quantity
	heldAs   *symbols.Symbol
	origin   symbols.Origin
}

// ElementValue constructs an element value with declaration provenance.
func ElementValue(sym *symbols.Symbol) Value {
	return Value{kind: ValueElement, element: sym, origin: sym.Origin()}
}

// ObjectValue constructs a runtime object value under the label a session
// reaches it by (`car.wheels[2]`, `#7`), with its declaration as provenance.
func ObjectValue(inst *runtime.Instance, label string) Value {
	value := Value{kind: ValueObject, object: inst, text: label}
	if inst != nil {
		value.origin = objectDeclaration(inst).Origin()
	}
	return value
}

// ConnectorEndValue constructs the value of end position of connector, labelled
// by the attachment it names (`bench.ccd.usb`), with the connector as provenance.
func ConnectorEndValue(connector *symbols.Symbol, position int, label string) Value {
	return Value{kind: ValueConnectorEnd, element: connector, integer: semantics.IntValue(int64(position)), text: label, origin: connector.Origin()}
}

// StringValue constructs a string value.
func StringValue(value string) Value {
	return Value{kind: ValueString, text: value}
}

// IntegerValue constructs an integer value.
func IntegerValue(value int64) Value {
	return Value{kind: ValueInteger, integer: semantics.IntValue(value)}
}

// IntegerOf constructs the integer value of the Integer constant value, which
// may lie beyond int64.
func IntegerOf(value semantics.Value) Value {
	return Value{kind: ValueInteger, integer: value}
}

// RationalOf constructs the value of the exact Rational constant value.
func RationalOf(value semantics.Value) Value {
	return Value{kind: ValueRational, integer: value}
}

// A column decimal projects as Real but carries its exact value through
// arithmetic, collection bindings and comparisons.
func decimalValue(number semantics.Value) Value {
	return Value{kind: ValueReal, real: number.AsReal(), integer: number}
}

func (v Value) exactNumber() bool {
	return v.kind == ValueInteger || v.kind == ValueRational ||
		v.kind == ValueReal && v.integer.Kind == semantics.ValRational
}

// RealValue constructs a real value.
func RealValue(value float64) Value {
	return Value{kind: ValueReal, real: value}
}

// BooleanValue constructs a Boolean value.
func BooleanValue(value bool) Value {
	return Value{kind: ValueBoolean, boolean: value}
}

// QuantityValue constructs a quantity value from a magnitude in a unit; the
// quantity is deep-copied, so the value stays immutable.
func QuantityValue(quantity semantics.Quantity) Value {
	clone := quantity.Clone()
	return Value{kind: ValueQuantity, quantity: &clone}
}

// constantValue converts a folded semantic constant to the query value of the
// same kind.
func constantValue(constant semantics.Value) (Value, bool) {
	switch constant.Kind {
	case semantics.ValInt:
		return IntegerOf(constant), true
	case semantics.ValRational:
		return RationalOf(constant), true
	case semantics.ValReal:
		return RealValue(constant.Real), true
	case semantics.ValBool:
		return BooleanValue(constant.Bool), true
	case semantics.ValInfinity:
		// ValueInfinity is the unbounded `*`; `-*` is the Real below every other.
		if constant.IsNegativeInfinity() {
			return RealValue(math.Inf(-1)), true
		}
		return Value{kind: ValueInfinity}, true
	default:
		return Value{}, false
	}
}

func valueAt(value Value, origin symbols.Origin) Value {
	value.origin = origin
	return value
}

// Kind returns the value's scalar kind.
func (v Value) Kind() ValueKind { return v.kind }

// Element returns the value's element and whether it is an element value.
func (v Value) Element() (*symbols.Symbol, bool) {
	return v.element, v.kind == ValueElement && v.element != nil
}

// ConnectorEnd returns the connector and end position a connector-end value
// stands for, and whether it is one.
func (v Value) ConnectorEnd() (*symbols.Symbol, int, bool) {
	position, _ := v.integer.Int64()
	return v.element, int(position), v.kind == ValueConnectorEnd && v.element != nil
}

// Label is the text a connector-end value is labelled by: the attachment it
// names, as written on the connector.
func (v Value) Label() string {
	if v.kind != ValueConnectorEnd {
		return ""
	}
	return v.text
}

// Declaration returns the element a value is declared by: an element itself, the
// usage or definition an object stands for, the assertion a verdict is about,
// the state a state row is of, the behavior an event row came from (its object's
// declaration when the record names none), and nil for a scalar.
func (v Value) Declaration() *symbols.Symbol {
	if inst, _, ok := v.Object(); ok {
		return objectDeclaration(inst)
	}
	if verdict, ok := v.Verdict(); ok {
		return verdict.assertion
	}
	if state, ok := v.State(); ok {
		return state.Declaration()
	}
	if event, ok := v.Event(); ok {
		if behavior := event.Behavior(); behavior != nil {
			return behavior
		}
		if inst, _ := event.Object(); inst != nil {
			return objectDeclaration(inst)
		}
		return nil
	}
	sym, _ := v.Element()
	return sym
}

// Object returns the value's runtime object, the label it is reached by, and
// whether it is an object value.
func (v Value) Object() (*runtime.Instance, string, bool) {
	if v.kind != ValueObject || v.object == nil {
		return nil, "", false
	}
	return v.object, v.text, true
}

// String returns the value's string and whether it is a string value.
func (v Value) String() (string, bool) { return v.text, v.kind == ValueString }

// Integer returns the value's integer and whether it is an integer value
// within int64; IntegerConst reads any integer value.
func (v Value) Integer() (int64, bool) {
	if v.kind != ValueInteger {
		return 0, false
	}
	return v.integer.Int64()
}

// IntegerConst returns the value's Integer, of any size, and whether it is an
// integer value.
func (v Value) IntegerConst() (semantics.Value, bool) { return v.integer, v.kind == ValueInteger }

// ValueText renders one typed value as plain, unescaped text: an element by the name
// names gives it, by its qualified name when names is nil.
func ValueText(value Value, names func(*symbols.Symbol) string) string {
	if element, ok := value.Element(); ok {
		if names == nil {
			return symbols.FQNOf(element)
		}
		return names(element)
	}
	if _, label, ok := value.Object(); ok {
		return label
	}
	if _, _, ok := value.ConnectorEnd(); ok {
		return value.Label()
	}
	if verdict, ok := value.Verdict(); ok {
		return verdict.Summary()
	}
	if state, ok := value.State(); ok {
		return state.Label()
	}
	if event, ok := value.Event(); ok {
		return event.Summary()
	}
	if text, ok := value.String(); ok {
		return text
	}
	if integer, ok := value.IntegerConst(); ok {
		return integer.FormatInt()
	}
	if rational, ok := value.Rational(); ok {
		return RationalText(rational)
	}
	if realVal, ok := value.Real(); ok {
		return strconv.FormatFloat(realVal, 'g', -1, 64)
	}
	if boolean, ok := value.Boolean(); ok {
		return strconv.FormatBool(boolean)
	}
	if value.Kind() == ValueInfinity {
		return "*"
	}
	if quantity, ok := value.Quantity(); ok {
		magnitude, _ := value.Magnitude()
		return quantity.TextWithMagnitude(ValueText(magnitude, names))
	}
	return ""
}

// RationalText spells an exact Rational as a document spells a number: a terminating
// one in decimal, as strconv's shortest 'g' form spells a Real, else `numer/denom`.
func RationalText(value semantics.Value) string {
	return strings.TrimSuffix(value.FormatRational(), ".0")
}

// Rational returns the value's exact Rational and whether it is a rational value.
func (v Value) Rational() (semantics.Value, bool) { return v.integer, v.kind == ValueRational }

// Text is the value as a property's text: an element by identity (its qualified
// name when identity is nil), an object by its path, a scalar as written. A
// verdict, state or event row has no such text.
func (v Value) Text(identity func(*symbols.Symbol) string) (string, bool) {
	switch v.kind {
	case ValueElement:
		if identity != nil {
			return identity(v.element), true
		}
		return symbols.FQNOf(v.element), true
	case ValueObject:
		return v.text, true
	case ValueString:
		return v.text, true
	case ValueInteger:
		return v.integer.FormatInt(), true
	case ValueRational:
		return RationalText(v.integer), true
	case ValueReal:
		if math.IsInf(v.real, 0) {
			return semantics.FormatConst(semantics.ExtendedReal(v.real)), true
		}
		return strconv.FormatFloat(v.real, 'g', -1, 64), true
	case ValueBoolean:
		return strconv.FormatBool(v.boolean), true
	case ValueInfinity:
		return "*", true
	case ValueQuantity:
		if v.quantity == nil {
			return "", false
		}
		return v.quantity.String(), true
	default:
		return "", false
	}
}

// QuantityHeldAs is the quantity as a feature of the quantity value type kind holds it; nil is none.
func QuantityHeldAs(quantity semantics.Quantity, kind *symbols.Symbol) Value {
	value := QuantityValue(quantity)
	value.heldAs = kind
	return value
}

// QuantityKind is the quantity value type a quantity read off a feature is held as, nil for none.
func (v Value) QuantityKind() *symbols.Symbol { return v.heldAs }

// Real returns the value's real and whether it is a real value.
func (v Value) Real() (float64, bool) { return v.real, v.kind == ValueReal }

// Boolean returns the value's Boolean and whether it is a Boolean value.
func (v Value) Boolean() (bool, bool) { return v.boolean, v.kind == ValueBoolean }

// Quantity returns an independent copy of the value's quantity and whether it
// is a quantity value.
func (v Value) Quantity() (semantics.Quantity, bool) {
	if v.kind != ValueQuantity || v.quantity == nil {
		return semantics.Quantity{}, false
	}
	return v.quantity.Clone(), true
}

// Convert before rounding so equal measures such as 5.1 g and
// 0.0051 kg also land in the same Differ key bucket.
func baseMagnitude(q *semantics.Quantity) semantics.Value {
	if q.Num.IsExact() {
		if scale, ok := q.Unit.Term.Scale.Exact(); ok {
			return semantics.RatValue(scale.Mul(scale, q.Num.Rat()))
		}
	}
	return semantics.Value{Kind: semantics.ValReal, Real: q.BaseMagnitude()}
}

// Magnitude returns a quantity value's magnitude as the bare integer or real
// value it is, and whether the value is a quantity.
func (v Value) Magnitude() (Value, bool) {
	quantity, ok := v.Quantity()
	if !ok {
		return Value{}, false
	}
	magnitude, ok := constantValue(quantity.Num)
	return valueAt(magnitude, v.origin), ok
}

// Origin returns the source declaration behind the value.
func (v Value) Origin() symbols.Origin { return v.origin }

// Bindings supplies named values to an entry query.
type Bindings map[string][]Value

// Column describes one ordered projected property.
type Column struct {
	name   string
	origin symbols.Origin
	width  int
	label  string
}

// Name returns the projected property name.
func (c Column) Name() string { return c.name }

// Label is the heading the column is presented under: the stated label, or
// the name when none is stated.
func (c Column) Label() string {
	if c.label != "" {
		return c.label
	}
	return c.name
}

// WithLabel returns the column headed label; "" heads it by its name.
func (c Column) WithLabel(label string) Column {
	c.label = label
	return c
}

// Width is the column's stated width in source units relative to the other
// columns of its table, 0 when the column is sized automatically.
func (c Column) Width() int { return c.width }

// WithWidth returns the column with a stated width; a width of 0 sizes it
// automatically.
func (c Column) WithWidth(width int) Column {
	c.width = width
	return c
}

// Origin returns the query expression that projected the column.
func (c Column) Origin() symbols.Origin { return c.origin }

// Cell is one immutable projected value sequence, with the source of each
// value so a filter can tell a computed cell from a projected read.
type Cell struct {
	values  []Value
	sources []valueSource
	origin  symbols.Origin
}

// Values returns an independent copy of the cell values.
func (c Cell) Values() []Value { return append([]Value(nil), c.values...) }

// Origin returns the selected model element behind the cell.
func (c Cell) Origin() symbols.Origin { return c.origin }

// isRow reports whether a value can be a query row: an element, an object, a
// verdict, a state or an event.
func (v Value) isRow() bool {
	switch v.kind {
	case ValueElement:
		return v.element != nil
	case ValueObject:
		return v.object != nil
	case ValueVerdict:
		return v.verdict != nil
	case ValueState:
		return v.state != nil
	case ValueEvent:
		return v.event != nil
	}
	return false
}

// Row retains the selected element, object, verdict, state or event and its
// ordered projected cells.
type Row struct {
	element Value
	cells   []Cell
	depth   int64
}

// Element returns the selected value: a model element, a runtime object when
// the query ran over a session's objects, a verdict about one, a state one is
// in, or an event of the session's trace.
func (r Row) Element() Value { return r.element }

// Depth is the row's nesting under the rows above it: 0 for a top-level row,
// one more for each row it nests under when the query arranged its rows as a
// tree (`Tree`); otherwise every row is at depth 0.
func (r Row) Depth() int64 { return r.depth }

// Cells returns an independent copy of the row's projected cells.
func (r Row) Cells() []Cell {
	out := make([]Cell, len(r.cells))
	for i, cell := range r.cells {
		out[i] = Cell{
			values:  cell.Values(),
			sources: append([]valueSource(nil), cell.sources...),
			origin:  cell.origin,
		}
	}
	return out
}

// Origin returns the selected element's declaration provenance.
func (r Row) Origin() symbols.Origin { return r.element.origin }

// RowSet is an immutable ordered query result.
type RowSet struct {
	columns []Column
	rows    []Row
	origin  symbols.Origin
}

// Columns returns an independent copy of the projected columns.
func (r *RowSet) Columns() []Column {
	if r == nil {
		return nil
	}
	return append([]Column(nil), r.columns...)
}

// Rows returns an independent copy of the result rows.
func (r *RowSet) Rows() []Row {
	if r == nil {
		return nil
	}
	out := make([]Row, len(r.rows))
	for i, row := range r.rows {
		out[i] = Row{element: row.element, cells: row.Cells(), depth: row.depth}
	}
	return out
}

// Len returns the number of result rows.
func (r *RowSet) Len() int {
	if r == nil {
		return 0
	}
	return len(r.rows)
}

// Row returns an independent copy of the result row at index i.
func (r *RowSet) Row(i int) Row {
	row := r.rows[i]
	return Row{element: row.element, cells: row.Cells(), depth: row.depth}
}

// Origin returns the entry query declaration.
func (r *RowSet) Origin() symbols.Origin {
	if r == nil {
		return symbols.Origin{}
	}
	return r.origin
}

// StaticColumn is a column of a table whose rows were written out rather than
// queried: headed label, sized width (0 for automatic), and originating where
// the table was written.
func StaticColumn(label string, width int, origin symbols.Origin) Column {
	return Column{name: label, label: label, width: width, origin: origin}
}

// StaticRow is a row written out rather than queried: one text cell per
// column, originating where the row was written, and selecting no element.
func StaticRow(cells []string, origin symbols.Origin) Row {
	row := Row{cells: make([]Cell, len(cells))}
	for i, text := range cells {
		row.cells[i] = Cell{values: []Value{StringValue(text)}, sources: sourcesOf(1, sourceModel), origin: origin}
	}
	return row
}

// WrittenExpression is the text an element the model synthesizes — a send's
// argument, a feature's value, the chain Feature a chained end references (`a.p`) —
// was written as. Such an element has no name, scope or identity of its own, so a
// surface that names elements by identity reports it this way; ok is false for any other.
func (c Context) WrittenExpression(sym *symbols.Symbol) (string, bool) {
	if sym == nil {
		return "", false
	}
	if sym.Chain != nil {
		return c.writtenChain(sym)
	}
	if sym.Expr == nil || sym.Decl == nil {
		return "", false
	}
	if lookup := c.Model.SourceText(); lookup != nil {
		if text := strings.TrimSpace(lookup(sym.DocName, sym.DeclSpan)); text != "" {
			return text, true
		}
	}
	return ast.QualifiedText(sym.Decl), true
}

// PropertyText is a value as a property's text on a surface that names elements
// by Identity: Value.Text, an expression element — which has no identity —
// reported as written. ok is false for a value the surface has no text for, an
// element it cannot name included.
func (c Context) PropertyText(v Value) (string, bool) {
	text, ok := v.Text(c.Identity)
	if sym, isElement := v.Element(); isElement && text == "" {
		if stated, _, isParameter := c.statedParameterText(sym); isParameter {
			return stated, stated != ""
		}
		return c.WrittenExpression(sym)
	}
	return text, ok
}

// statedParameterText is how a surface reads a parameter the notation of its action states, an element no
// scope declares: the expression written for it, else its name under its action. ok is false for any other.
func (c Context) statedParameterText(sym *symbols.Symbol) (text string, written, ok bool) {
	owner := c.Model.NodeParameterOwner(sym)
	if owner == nil {
		return "", false, false
	}
	if text, _ := c.WrittenExpression(sym); text != "" {
		return text, true, true
	}
	name, named := c.Model.EffectiveNamed(sym)
	action, _ := ElementValue(owner).Text(c.Identity)
	if !named || action == "" {
		return "", false, true
	}
	return action + "::" + name, false, true
}

// elementText is what an element compares and orders as: its qualified name, or the text a surface reads
// one with none as, a parameter its action's notation states or the written text of an expression element.
func (e *executor) elementText(sym *symbols.Symbol) string {
	if text, _, stated := e.context.statedParameterText(sym); stated {
		return text
	}
	if name := symbols.FQNOf(sym); name != "" {
		return name
	}
	text, _ := e.context.WrittenExpression(sym)
	return text
}

// writtenChain is the chain a chain Feature denotes as its source writes it; false for one
// of a recorded owner, which keeps no source.
func (c Context) writtenChain(sym *symbols.Symbol) (string, bool) {
	if sym.Chain.Node == nil {
		return "", false
	}
	lookup := c.Model.SourceText()
	if lookup == nil {
		return "", false
	}
	text := strings.TrimSpace(lookup(sym.DocName, sym.Chain.Node.Span()))
	return text, text != ""
}
