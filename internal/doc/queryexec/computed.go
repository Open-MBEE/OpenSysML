package queryexec

import (
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// computedColumn is one planned columns entry of a projection: a
// Column(name, expression), or a RelatedColumn when related is set.
type computedColumn struct {
	name       string
	expression queryplan.Expression
	related    *relatedColumn
	origin     queryplan.Expression
}

// computedColumns decodes Project's structural columns argument.
func (e *executor) computedColumns(project, value queryplan.Expression) ([]computedColumn, error) {
	var elements []queryplan.Expression
	switch value.Operation() {
	case queryplan.OperationSequence:
		for _, argument := range value.Arguments() {
			elements = append(elements, argument.Value)
		}
	case queryplan.OperationColumn, queryplan.OperationRelatedColumn:
		elements = []queryplan.Expression{value}
	default:
		return nil, e.invalidArgument(project, "columns", string(value.Operation()))
	}
	columns := make([]computedColumn, 0, len(elements))
	for _, element := range elements {
		column := computedColumn{name: element.Target(), origin: element}
		switch element.Operation() {
		case queryplan.OperationColumn:
			expression, ok := argumentValue(element, "expression")
			if !ok {
				return nil, e.invalidArgument(project, "columns", column.name)
			}
			column.expression = expression
		case queryplan.OperationRelatedColumn:
			related, err := e.relatedColumnOf(element)
			if err != nil {
				return nil, err
			}
			column.related = related
		default:
			return nil, e.invalidArgument(project, "columns", string(element.Operation()))
		}
		columns = append(columns, column)
	}
	return columns, nil
}

// propertyTracker records the row properties a projection read and how far
// the rows carried each, so an unknown property stays a typed failure.
type propertyTracker struct {
	order    []string
	evidence map[string]pathEvidence
}

func newPropertyTracker() *propertyTracker {
	return &propertyTracker{evidence: make(map[string]pathEvidence)}
}

func (t *propertyTracker) record(property string, reach pathReach) {
	evidence, seen := t.evidence[property]
	if !seen {
		t.order = append(t.order, property)
	}
	evidence.note(reach)
	t.evidence[property] = evidence
}

func (t *propertyTracker) missing() (string, bool) {
	for _, property := range t.order {
		if t.evidence[property].unknown() {
			return property, true
		}
	}
	return "", false
}

// evaluateColumnCell evaluates one computed column for one row element: the
// cell holds the expression's values in order, as many as the feature it reads
// declares. A count outside that multiplicity fails the query; ?? defaults absence.
func (e *executor) evaluateColumnCell(
	column computedColumn,
	row Value,
	tracker *propertyTracker,
) ([]Value, error) {
	if column.related != nil {
		return e.evaluateRelatedCell(column, row)
	}
	release := e.enterCell(column, row, tracker)
	values, err := e.evaluateColumnExpression(column.expression, column.name, row, tracker)
	release()
	if err != nil {
		return nil, err
	}
	// Downstream operations (including Differ keys) see exactly the
	// Real the cell exposes, without its expression's extra precision.
	for i, value := range values {
		if value.Kind() == ValueReal && value.exactNumber() {
			if _, err := semantics.RealOf(value.integer); err != nil {
				return nil, e.invalidArgument(column.expression, column.name, err.Error())
			}
			values[i] = valueAt(RealValue(value.real), value.Origin())
		}
	}
	multiplicity := columnMultiplicity(column.expression)
	if multiplicity.Admits(len(values)) {
		return values, nil
	}
	if len(values) == 0 {
		return nil, e.columnError(
			ErrorColumnAbsent, column.name, row, column.expression.Origin(), "", "")
	}
	failure := e.columnError(
		ErrorColumnCardinality, column.name, row, column.expression.Origin(),
		"", strconv.Itoa(len(values)))
	failure.Expected = multiplicity.String()
	return nil, failure
}

// columnMultiplicity is how many values a column expression may produce: what
// the feature or parameter it reads declares, one for an operator's result,
// and a literal's own count — none for `null`, which declares an empty cell;
// `a ?? b` admits either operand's count.
func columnMultiplicity(expression queryplan.Expression) queryplan.Multiplicity {
	one := queryplan.Multiplicity{Lower: 1, Upper: 1, Known: true}
	switch expression.Operation() {
	case queryplan.OperationRowProperty, queryplan.OperationRowMember,
		queryplan.OperationParameter, queryplan.OperationNavigate, queryplan.OperationCollection:
		return expression.Multiplicity()
	case queryplan.OperationLiteral:
		if kind, _ := expression.Literal(); kind == queryplan.LiteralNull {
			return queryplan.Multiplicity{Lower: 0, Upper: 0, Known: true}
		}
		return one
	case queryplan.OperationColumnOperator:
		if _, operator := expression.Literal(); operator != "??" {
			return one
		}
		operands := expression.Arguments()
		return coalescedMultiplicity(
			columnMultiplicity(operands[0].Value), columnMultiplicity(operands[1].Value))
	default:
		return queryplan.Multiplicity{}
	}
}

// coalescedMultiplicity bounds `a ?? b`: a present left operand holds at least
// one value, and an absent one yields the right operand's count.
func coalescedMultiplicity(left, right queryplan.Multiplicity) queryplan.Multiplicity {
	if !left.Known || !right.Known {
		return queryplan.Multiplicity{}
	}
	return queryplan.Multiplicity{
		Lower:         min(max(left.Lower, 1), right.Lower),
		Upper:         max(left.Upper, right.Upper),
		UpperInfinite: left.UpperInfinite || right.UpperInfinite,
		Known:         true,
	}
}

func (e *executor) evaluateColumnExpression(
	expression queryplan.Expression,
	column string,
	row Value,
	tracker *propertyTracker,
) ([]Value, error) {
	switch expression.Operation() {
	case queryplan.OperationRowProperty:
		return e.rowPropertyValues(expression, row, tracker)
	case queryplan.OperationRowMember:
		return e.rowMemberValues(expression, column, row, tracker)
	case queryplan.OperationLiteral:
		value, err := e.evaluateLiteral(expression)
		if err != nil {
			return nil, err
		}
		return value.values, nil
	case queryplan.OperationParameter:
		binding, ok := e.bindings[expression.Target()]
		if !ok {
			return nil, e.errorAt(ErrorMissingBinding, expression)
		}
		return append([]Value(nil), binding.values...), nil
	case queryplan.OperationColumnOperator:
		return e.evaluateColumnOperator(expression, column, row, tracker)
	case queryplan.OperationVariable:
		return e.evaluateVariable(expression, row)
	case queryplan.OperationNavigate:
		return e.evaluateNavigate(expression, column, row, tracker)
	case queryplan.OperationCollection:
		return e.evaluateCollection(expression, column, row, tracker)
	case queryplan.OperationLambda, queryplan.OperationColumn, queryplan.OperationRelatedColumn,
		queryplan.OperationProject, queryplan.OperationTree, queryplan.OperationOrderBy:
		return nil, &Error{
			Kind:      ErrorUnsupportedOperation,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Property:  column,
			Origin:    expression.Origin(),
		}
	default:
		// A query operation inside a cell — RelatedElements(source = row, …) —
		// runs as a query over the cell's variables.
		result, err := e.evaluate(expression)
		if err != nil {
			return nil, err
		}
		return result.values, nil
	}
}

// rowPropertyValues evaluates a row property: metadata features read the query's
// bookkeeping; declared features read the object, verdict, state, event or
// element the row carries, conforming to the property's declaring type.
func (e *executor) rowPropertyValues(
	expression queryplan.Expression,
	row Value,
	tracker *propertyTracker,
) ([]Value, error) {
	property := expression.Target()
	_, declaring := expression.Literal()
	if declaringIsElement(declaring) {
		values, reach, err := e.propertyReach(row, property)
		if err != nil {
			return nil, e.unevaluable(expression, property, row, err)
		}
		tracker.record(property, reach)
		return values, nil
	}
	if inst, _, isObject := row.Object(); isObject {
		return e.objectRowValues(expression, property, declaring, row, inst)
	}
	var values []Value
	var done bool
	var err error
	row, values, done, err = e.carrierRowValues(expression, property, declaring, row)
	if done {
		return values, err
	}
	sym, _ := row.Element()
	if isMetaclassFQN(declaring) {
		if !e.context.Model.MetaclassConforms(sym, declaring) {
			return nil, nil
		}
		return e.reflectiveFeatureValues(expression, property, sym)
	}
	if metadata := e.metadataType(declaring); metadata != nil {
		// A feature of a metadata def reads what the row's annotations of
		// that def bind it to; a row not annotated reads it as absent.
		values, _, err := e.annotationFeatureValues(sym, symbols.FQNOf(metadata), property)
		if err != nil {
			return nil, e.unevaluable(expression, property, ElementValue(sym), err)
		}
		return values, nil
	}
	if !e.rowConformsTo(sym, declaring) {
		// The row is unrelated to the declaring type: read as absent so a
		// ?? operator can default it. The feature resolved at planning.
		return nil, nil
	}
	declared, _, err := e.declaredFeatureValues(sym, property)
	if err != nil {
		return nil, e.unevaluable(expression, property, ElementValue(sym), err)
	}
	return declared, nil
}

// rowMemberValues reads a Project property path from a row, preserving typed
// member-path checks while supporting other row kinds and single properties.
func (e *executor) rowMemberValues(
	expression queryplan.Expression,
	column string,
	row Value,
	tracker *propertyTracker,
) ([]Value, error) {
	path := expression.Target()
	_, declaring := expression.Literal()
	sym, isElement := row.Element()
	if declaring != "" {
		if !isElement {
			tracker.record(path, pathAbsent)
			return nil, nil
		}
		if !e.rowConformsTo(sym, declaring) {
			return nil, nil
		}
	} else {
		segment := source.PathName{Name: path}
		if segments, ok := parsePathSegments(path); ok && len(segments) == 1 {
			segment = segments[0]
		}
		values, present, _, err := e.segmentValues(row, segment, false)
		if err != nil {
			return nil, e.unevaluable(expression, path, row, err)
		}
		if present {
			tracker.record(path, pathPresent)
			return values, nil
		}
		if !isElement {
			reach := pathAbsent
			if _, _, isObject := row.Object(); isObject {
				// An object's member path reads the objects its features hold, as a property does.
				values, present, _, err = e.propertyPathValuesWithSourceMode(row, path, false)
				if err != nil {
					return nil, e.unevaluable(expression, path, row, err)
				}
				reach = reachOf(present)
			}
			tracker.record(path, reach)
			return values, nil
		}
	}
	if isElement {
		values, reach, err := e.memberPathRowValues(expression, column, sym, row, path)
		if err != nil {
			return nil, err
		}
		if reach != pathAbsent {
			tracker.record(path, reach)
			return values, nil
		}
	}
	tracker.record(path, pathAbsent)
	return nil, nil
}

// memberPathRowValues walks a member path of two or more segments from an
// element row, refusing more values than the member's multiplicity admits.
func (e *executor) memberPathRowValues(expression queryplan.Expression, column string, sym *symbols.Symbol, row Value, path string) ([]Value, pathReach, error) {
	segments, ok := parseMemberPath(path)
	if !ok || len(segments) <= 1 {
		return nil, pathAbsent, nil
	}
	values, reach, overflow, err := e.memberPathValues(sym, segments)
	if err != nil {
		return nil, pathAbsent, e.unevaluable(expression, path, row, err)
	}
	if reach != pathPresent {
		return nil, reach, nil
	}
	if overflow != nil {
		rng := e.context.Model.GoverningMultiplicityOf(overflow.member)
		failure := e.columnError(
			ErrorColumnCardinality, column, row, expression.Origin(), "", strconv.Itoa(overflow.count))
		failure.Expected = multiplicityString(queryplan.Multiplicity{
			Lower:         rng.Lower.Value,
			Upper:         rng.Upper.Value,
			UpperInfinite: rng.Upper.Infinite,
			Known:         rng.Lower.Known && rng.Upper.Known,
		})
		return nil, pathAbsent, failure
	}
	return values, pathPresent, nil
}

// objectRowValues reads a declared or metaclass feature of an object row.
func (e *executor) objectRowValues(
	expression queryplan.Expression,
	property, declaring string,
	row Value,
	inst *runtime.Instance,
) ([]Value, error) {
	if isMetaclassFQN(declaring) {
		decl := objectDeclaration(inst)
		if !e.context.Model.MetaclassConforms(decl, declaring) {
			return nil, nil
		}
		return e.reflectiveFeatureValues(expression, property, decl)
	}
	if !e.objectConformsTo(inst, declaring) {
		return nil, nil
	}
	values, _, err := e.objectFeatureValues(row, property)
	if err != nil {
		return nil, e.unevaluable(expression, property, row, err)
	}
	return values, nil
}

// carrierRowValues reads a record row's own property when declaring names the
// record's type, else unwraps the element the record carries; done reports the
// property was evaluated (or the record carries nothing) rather than unwrapped.
func (e *executor) carrierRowValues(
	expression queryplan.Expression,
	property, declaring string,
	row Value,
) (Value, []Value, bool, error) {
	if verdict, isVerdict := row.Verdict(); isVerdict {
		return e.verdictRowValues(expression, property, declaring, row, verdict)
	}
	if state, isState := row.State(); isState {
		return e.stateRowValues(expression, property, declaring, row, state)
	}
	if event, isEvent := row.Event(); isEvent {
		return e.eventRowValues(expression, property, declaring, row, event)
	}
	return row, nil, false, nil
}

// verdictRowValues reads a verdict's own property, or unwraps the assertion.
func (e *executor) verdictRowValues(
	expression queryplan.Expression, property, declaring string, row Value, verdict Verdict,
) (Value, []Value, bool, error) {
	if declaring != verdictFQN {
		return ElementValue(verdict.Assertion()), nil, false, nil
	}
	values, _, err := e.verdictPropertyValues(row, property)
	if err != nil {
		return row, nil, true, e.unevaluable(expression, property, row, err)
	}
	return row, values, true, nil
}

// stateRowValues reads a state's own property, or unwraps its declaration.
func (e *executor) stateRowValues(
	expression queryplan.Expression, property, declaring string, row Value, state State,
) (Value, []Value, bool, error) {
	if declaring == stateFQN {
		values, _, err := e.statePropertyValues(row, property)
		if err != nil {
			return row, nil, true, e.unevaluable(expression, property, row, err)
		}
		return row, values, true, nil
	}
	if state.symbol == nil {
		return row, nil, true, nil
	}
	return ElementValue(state.symbol), nil, false, nil
}

// eventRowValues reads an event's own property, or unwraps its behavior.
func (e *executor) eventRowValues(
	expression queryplan.Expression, property, declaring string, row Value, event Event,
) (Value, []Value, bool, error) {
	if declaring == eventFQN {
		values, _, err := e.eventPropertyValues(row, property)
		if err != nil {
			return row, nil, true, e.unevaluable(expression, property, row, err)
		}
		return row, values, true, nil
	}
	if event.Behavior() == nil {
		return row, nil, true, nil
	}
	return ElementValue(event.Behavior()), nil, false, nil
}

// declaringIsElement reports whether a planned row property was declared on
// Element (or without a declaring type), so it reads query metadata.
func declaringIsElement(declaring string) bool {
	return declaring == "" || declaring == "Element" || declaring == "KerML::Root::Element"
}

// isMetaclassFQN reports whether a declaring type is a reflective metaclass
// of the abstract syntax, which the stdlib declares under KerML and SysML.
func isMetaclassFQN(fqn string) bool {
	return strings.HasPrefix(fqn, "KerML::") || strings.HasPrefix(fqn, "SysML::")
}

// reflectiveFeatureValues reads a metaclass feature (e.g. Type::isAbstract)
// from the row's declaration; an underived one is a typed failure.
func (e *executor) reflectiveFeatureValues(
	expression queryplan.Expression,
	property string,
	sym *symbols.Symbol,
) ([]Value, error) {
	if property != "documentation" {
		if elements, ok := e.context.Model.StatedReflectiveElements(sym, property); ok {
			return reflectiveElementValues(sym, elements), nil
		}
	}
	values, ok := e.context.Model.ReflectiveFeatureValues(sym, property)
	if !ok {
		if _, declared := e.metaclassPropertyOf(sym, property); declared {
			if read, ok := e.readProperty(sym, property); ok {
				return read, nil
			}
		}
		return nil, e.featureError(expression, property, ElementValue(sym))
	}
	result := make([]Value, 0, len(values))
	for _, value := range values {
		converted, ok := e.filterValue(value, sym)
		if !ok {
			return nil, e.featureError(expression, property, ElementValue(sym))
		}
		result = append(result, converted)
	}
	return result, nil
}

func reflectiveElementValues(sym *symbols.Symbol, elements []*symbols.Symbol) []Value {
	values := make([]Value, 0, len(elements))
	for _, element := range elements {
		values = append(values, valueAt(ElementValue(element), ElementValue(sym).Origin()))
	}
	return values
}

// objectConformsTo reports whether an object is of a feature's declaring type.
func (e *executor) objectConformsTo(inst *runtime.Instance, declaring string) bool {
	for _, target := range e.context.Index.LookupQualified(declaring) {
		if e.objectConforms(inst, target) {
			return true
		}
	}
	return false
}

// rowConformsTo reports whether the row conforms to a feature's declaring
// type; unrelated same-named features read as absent.
func (e *executor) rowConformsTo(sym *symbols.Symbol, declaring string) bool {
	for _, target := range e.context.Index.LookupQualified(declaring) {
		if symbols.SameElement(sym, target) || e.context.Model.Conforms(sym, target) {
			return true
		}
		// An index may hold a distinct Symbol for the same declaration, so
		// compare the supertype chain by declaration, not pointer.
		for _, super := range e.context.Model.AllSupertypes(sym) {
			if symbols.SameElement(super, target) {
				return true
			}
		}
	}
	return false
}

func (e *executor) evaluateColumnOperator(
	expression queryplan.Expression,
	column string,
	row Value,
	tracker *propertyTracker,
) ([]Value, error) {
	_, operator := expression.Literal()
	operands := expression.Arguments()
	if values, ok, err := e.evaluateLogicalOperator(expression, column, row, tracker, operator); ok {
		return values, err
	}
	if operator == "??" {
		left, err := e.evaluateColumnExpression(operands[0].Value, column, row, tracker)
		if err != nil {
			return nil, err
		}
		if len(left) > 0 {
			return left, nil
		}
		return e.evaluateColumnExpression(operands[1].Value, column, row, tracker)
	}
	values := make([]Value, len(operands))
	for i, operand := range operands {
		operandValues, err := e.evaluateColumnExpression(operand.Value, column, row, tracker)
		if err != nil {
			return nil, err
		}
		if len(operandValues) != 1 {
			return nil, e.columnError(ErrorColumnOperand, column, row, operand.Value.Origin(),
				operator, strconv.Itoa(len(operandValues)))
		}
		values[i] = operandValues[0]
	}
	result, err := e.applyColumnOperator(expression, column, row, operator, values)
	if err != nil {
		return nil, err
	}
	return []Value{valueAt(result, expression.Origin())}, nil
}

func (e *executor) applyColumnOperator(
	expression queryplan.Expression,
	column string,
	row Value,
	operator string,
	values []Value,
) (Value, error) {
	mismatch := func() error {
		kinds := string(values[0].Kind())
		if len(values) == 2 {
			kinds += " and " + string(values[1].Kind())
		}
		return e.columnError(ErrorColumnOperandType, column, row, expression.Origin(), operator, kinds)
	}
	if hasQuantity(values) {
		return e.applyQuantityOperator(expression, column, row, operator, values, mismatch)
	}
	if len(values) == 1 {
		// Unary + and - require one numeric operand.
		switch values[0].Kind() {
		case ValueInteger:
			integer, _ := values[0].IntegerConst()
			if operator == "-" {
				integer = semantics.IntNeg(integer)
			}
			return IntegerOf(integer), nil
		case ValueRational:
			rational, _ := values[0].Rational()
			if operator == "-" {
				rational = semantics.RatNeg(rational)
			}
			return RationalOf(rational), nil
		case ValueReal:
			value := values[0]
			if operator == "-" {
				value.real = -value.real
				if value.exactNumber() {
					value.integer = semantics.RatNeg(value.integer)
				}
			}
			return value, nil
		default:
			return Value{}, mismatch()
		}
	}
	left, right := values[0], values[1]
	if operator == "+" && left.Kind() == ValueString && right.Kind() == ValueString {
		l, _ := left.String()
		r, _ := right.String()
		return StringValue(l + r), nil
	}
	if !arithmeticKind(left.Kind()) || !arithmeticKind(right.Kind()) {
		return Value{}, mismatch()
	}
	op, ok := columnOperatorKind(operator, false)
	if !ok {
		return Value{}, e.operatorError(expression, operator)
	}
	if left.exactNumber() && right.exactNumber() {
		result, err := semantics.MagnitudeArith(op, left.integer, right.integer, semantics.DefaultMaxIntegerBits)
		if errors.Is(err, semantics.ErrDivisionByZero) {
			return Value{}, e.columnError(ErrorColumnDivisionByZero, column, row, expression.Origin(), operator, "")
		}
		if err != nil {
			return Value{}, err
		}
		if left.Kind() == ValueReal || right.Kind() == ValueReal {
			value := decimalValue(result)
			// A rational zero carries no sign. Recover it from the operands.
			if result.RatSign() == 0 {
				l, r := realOperand(left), realOperand(right)
				switch op {
				case ast.OpMul, ast.OpDiv:
					value.real = math.Copysign(0, l) * math.Copysign(1, r)
				case ast.OpAdd, ast.OpSub:
					if l == 0 && r == 0 {
						value.real, _ = semantics.RealArith(op, l, r)
					}
				}
			}
			return value, nil
		}
		return numberOf(result), nil
	}
	for _, value := range values {
		if value.exactNumber() {
			if _, err := semantics.RealOf(value.integer); err != nil {
				return Value{}, e.invalidArgument(expression, column, err.Error())
			}
		}
	}
	result, ok := semantics.RealArith(op, realOperand(left), realOperand(right))
	if !ok {
		return Value{}, e.columnError(ErrorColumnDivisionByZero, column, row, expression.Origin(), operator, "")
	}
	if _, err := semantics.RealResult(result); err != nil {
		return Value{}, e.columnError(ErrorColumnArithmetic, column, row, expression.Origin(), operator, err.Error())
	}
	return RealValue(result), nil
}

func arithmeticKind(kind ValueKind) bool {
	return kind == ValueInteger || kind == ValueRational || kind == ValueReal
}

// numberOf is the query value of an exact Integer or Rational result.
func numberOf(value semantics.Value) Value {
	if value.Kind == semantics.ValInt {
		return IntegerOf(value)
	}
	return RationalOf(value)
}

func hasQuantity(values []Value) bool {
	for _, value := range values {
		if value.Kind() == ValueQuantity {
			return true
		}
	}
	return false
}

// applyQuantityOperator computes with at least one quantity operand under the
// runtime's unit rules: sums need commensurable units, products compose them.
func (e *executor) applyQuantityOperator(
	expression queryplan.Expression,
	column string,
	row Value,
	operator string,
	values []Value,
	mismatch func() error,
) (Value, error) {
	op, ok := columnOperatorKind(operator, len(values) == 1)
	if !ok {
		return Value{}, e.operatorError(expression, operator)
	}
	operands := make([]semantics.Quantity, len(values))
	for i, value := range values {
		quantity, ok := quantityOperand(value)
		if !ok {
			return Value{}, mismatch()
		}
		operands[i] = quantity
	}
	// The runtime's operators, so a point on a measurement scale computes as evaluation does.
	reader := e.derived.get(e.context)
	var result semantics.Quantity
	var err error
	if len(operands) == 1 {
		result, err = reader.QuantityUnary(op, operands[0])
	} else {
		result, err = reader.QuantityBinary(op, operands[0], operands[1])
	}
	switch {
	case err == nil:
	case errors.Is(err, semantics.ErrDivisionByZero):
		return Value{}, e.columnError(ErrorColumnDivisionByZero, column, row, expression.Origin(), operator, "")
	case errors.Is(err, semantics.ErrIncommensurableUnits):
		units := operands[0].Unit.String() + " and " + operands[1].Unit.String()
		return Value{}, e.columnError(ErrorColumnIncommensurable, column, row, expression.Origin(), operator, units)
	case errors.Is(err, semantics.ErrQuantityOperand):
		return Value{}, mismatch()
	default:
		return Value{}, e.columnError(ErrorColumnArithmetic, column, row, expression.Origin(), operator, err.Error())
	}
	if result.Unit.None() {
		value, ok := constantValue(result.Num)
		if !ok {
			return Value{}, mismatch()
		}
		return value, nil
	}
	return QuantityValue(result), nil
}

// quantityOperand reads a column operand as a quantity, a bare number being one
// in no unit.
func quantityOperand(value Value) (semantics.Quantity, bool) {
	if value.exactNumber() {
		return semantics.Quantity{Num: value.integer, Unit: semantics.UnitOne()}, true
	}
	if value.Kind() == ValueQuantity {
		return value.Quantity()
	}
	if number, ok := value.Real(); ok {
		return semantics.Quantity{Num: semantics.Value{Kind: semantics.ValReal, Real: number}, Unit: semantics.UnitOne()}, true
	}
	return semantics.Quantity{}, false
}

func columnOperatorKind(operator string, unary bool) (ast.OperatorKind, bool) {
	switch operator {
	case "+":
		if unary {
			return ast.OpPos, true
		}
		return ast.OpAdd, true
	case "-":
		if unary {
			return ast.OpNeg, true
		}
		return ast.OpSub, true
	case "*":
		return ast.OpMul, true
	case "/":
		return ast.OpDiv, true
	}
	return 0, false
}

func realOperand(value Value) float64 {
	if value.Kind() == ValueInteger || value.Kind() == ValueRational {
		return value.integer.AsReal()
	}
	realVal, _ := value.Real()
	return realVal
}

func (e *executor) columnError(
	kind ErrorKind,
	column string,
	row Value,
	origin symbols.Origin,
	operator, actual string,
) *Error {
	return &Error{
		Kind:      kind,
		Query:     e.definition.Name(),
		Operation: queryplan.OperationProject,
		Property:  column,
		Target:    rowTarget(row),
		Parameter: operator,
		Actual:    actual,
		Origin:    origin,
	}
}
