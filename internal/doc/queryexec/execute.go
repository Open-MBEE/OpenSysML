package queryexec

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Context provides the semantic workspace used by one execution; Index,
// Resolver and Model are required, Runtime and Roots absent over the model alone.
type Context struct {
	Index     *symbols.Index
	Resolver  *resolve.Resolver
	Model     *semantics.Model
	LineIndex func(doc string) *source.LineIndex
	// ElementID reads the elementId a conversion of the model writes for an
	// element, or why the model has none; without one, elementId is absent.
	ElementID func(sym *symbols.Symbol) (string, error)
	// Properties opens the reader of the metaclass properties the model does not read (OpenProperties),
	// asked on the first such property; without one they are unserved.
	Properties func() PropertyReader
	// Rendered opens the table a diagram of the model reads its element ids from (view.OpenElementIDs),
	// asked when a diagram is drawn; without one a diagram carries none.
	Rendered func() view.ElementIDs
	// PictureGuard refuses a picture's file before a diagram of the model opens it; nil refuses none.
	PictureGuard func(path string) error
	// Identity names an element where a frontend reports it under another
	// identity than its qualified name; nil keeps the qualified name.
	Identity func(sym *symbols.Symbol) string
	// ElementAddress is the address the conversion stated for an elementId it wrote (ElementIDReader.ReadAddress).
	ElementAddress func(id string) (string, bool)
	// Runtime holds the objects the query may read; nil makes object bindings
	// and Objects typed errors.
	Runtime *runtime.Context
	// Roots are the objects the session holds directly, each under its label,
	// in the order Objects enumerates them.
	Roots []Root
	// Related memoizes relationship edge tables across the executions sharing
	// this context; nil builds them once per execution.
	Related *RelationshipTables
	// Features are the properties a translated request named as model features,
	// rather than the evaluator's own properties of the same name.
	Features map[string]bool
	// Builtins are the properties a translated request named as the evaluator's
	// own, rather than model features of the same name.
	Builtins map[string]bool
}

// Root is one object a session holds directly, under its label (`Demo::car`, `#7`).
type Root struct {
	Label  string
	Object *runtime.Instance
}

// HeldRoot returns the first root materialized from a declaration, so a binding
// naming the declaration binds its object while the session holds one.
func (c Context) HeldRoot(sym *symbols.Symbol) (Value, bool) {
	if sym == nil {
		return Value{}, false
	}
	for _, root := range c.Roots {
		if root.Object != nil && symbols.SameElement(root.Object.Type, sym) {
			return ObjectValue(root.Object, root.Label), true
		}
	}
	return Value{}, false
}

// Options controls bounded query execution.
type Options struct {
	// Stop is asked every interruptStride steps whether the execution is to stop: Execute
	// then fails with the error it answers. A context's Err is one; nil never stops it.
	Stop             func() error
	VisitBudget      int
	InvocationDepth  int
	InvocationBudget int
}

const (
	defaultVisitBudget      = 100_000
	defaultInvocationDepth  = 64
	defaultInvocationBudget = 10_000
)

// sequence is an intermediate row sequence: the row values, the columns a
// projection gave them and their cells, and the nesting depth Tree assigned
// each row (nil when no row nests).
type sequence struct {
	values  []Value
	columns []Column
	cells   [][]Cell
	depths  []int64
	// unfiltered and unfilteredCells are the rows and cells before any filter;
	// term order must not change how a filter classifies its operand.
	unfiltered      []Value
	unfilteredCells [][]Cell
	// starting reads a projected column of pre-filter rows on demand, never
	// evaluating a row a terminal projection will not return.
	starting *startingEvidence
}

// startingEvidence carries the rows before any filter and the projection that
// can read one column of an excluded row without evaluating its other columns.
type startingEvidence struct {
	rows       []Value
	projection *projection
	// cells holds the columns already read for rows the projection kept; the
	// remaining rows are read only when a filter needs their evidence.
	cells [][]Cell
}

// startingRows are the rows a sequence descends from before any filter.
func startingRows(s sequence) []Value {
	if s.unfiltered != nil {
		return s.unfiltered
	}
	return s.values
}

// startingCells are the cells of those rows, when they were read eagerly.
func startingCells(s sequence) [][]Cell {
	if s.unfilteredCells != nil {
		return s.unfilteredCells
	}
	if s.starting != nil {
		return nil
	}
	return s.cells
}

// depthAt is the nesting depth of row index; 0 when none was assigned.
func (s sequence) depthAt(index int) int64 {
	if index < len(s.depths) {
		return s.depths[index]
	}
	return 0
}

type visitBudget struct {
	remaining int
}

// interruptStride is how many operations and rows an execution works through
// between two looks at its context.
const interruptStride = 256

// interrupt is the stop one execution runs under, asked once every
// interruptStride steps, the first included.
type interrupt struct {
	stop  func() error
	steps int
}

// step counts one operation or row, and reports the stop's error once it has one.
func (i *interrupt) step() error {
	if i.stop == nil {
		return nil
	}
	i.steps++
	if i.steps%interruptStride != 1 {
		return nil
	}
	return i.stop()
}

type executor struct {
	definition queryplan.Definition
	context    Context
	reader     *query.PropertyReader
	bindings   map[string]sequence
	program    map[string]queryplan.Definition
	budget     *visitBudget
	calls      *visitBudget
	interrupt  *interrupt
	related    *RelationshipTables
	derived    *derivedValues
	// metadataTypes memoizes the metadata def each property-string spelling
	// names, shared by every executor of one execution.
	metadataTypes map[string]*symbols.Symbol
	// reflection memoizes what the metamodel declares, shared by every
	// executor of one execution.
	reflection *reflectionMemo
	// stateActivity indexes the activity of every state usage from one walk of
	// the session, shared by every executor of one execution.
	stateActivity *stateActivityIndex
	// elementIDErr is why the model has no elementIds, once a read asked for
	// one: the conversion that writes them refused the model.
	elementIDErr error
	depthLeft    int
	stack        []string
	// cell is the computed cell being evaluated, whose variables query
	// operations invoked inside it read; nil outside a cell.
	cell *cellContext
}

// Execute evaluates a compiled entry query into an immutable ordered row set.
func Execute(program *queryplan.Program, context Context, bindings Bindings, options Options) (*RowSet, error) {
	if program == nil || context.Index == nil || context.Resolver == nil || context.Model == nil {
		return nil, &Error{Kind: ErrorInvalidContext}
	}
	if context.Runtime == nil && len(context.Roots) > 0 {
		return nil, &Error{Kind: ErrorInvalidContext}
	}
	definition, ok := entryDefinition(program)
	if !ok {
		return nil, &Error{Kind: ErrorInvalidContext, Query: program.Entry()}
	}
	budget := options.VisitBudget
	if budget == 0 {
		budget = defaultVisitBudget
	}
	depth := options.InvocationDepth
	if depth == 0 {
		depth = defaultInvocationDepth
	}
	calls := options.InvocationBudget
	if calls == 0 {
		calls = defaultInvocationBudget
	}
	if budget < 0 || depth < 0 || calls < 0 {
		return nil, &Error{Kind: ErrorInvalidContext, Query: definition.Name()}
	}
	definitions := program.Definitions()
	compiled := make(map[string]queryplan.Definition, len(definitions))
	for _, compiledDefinition := range definitions {
		compiled[compiledDefinition.Name()] = compiledDefinition
	}
	related := context.Related
	if related == nil {
		related = NewRelationshipTables()
	}
	execution := &executor{
		definition:    definition,
		context:       context,
		reader:        query.NewPropertyReader(context.Index, context.Resolver, context.Model),
		bindings:      make(map[string]sequence),
		program:       compiled,
		budget:        &visitBudget{remaining: budget},
		calls:         &visitBudget{remaining: calls},
		interrupt:     &interrupt{stop: options.Stop},
		related:       related,
		derived:       &derivedValues{},
		metadataTypes: make(map[string]*symbols.Symbol),
		reflection:    &reflectionMemo{},
		stateActivity: &stateActivityIndex{},
		depthLeft:     depth,
		stack:         []string{definition.Name()},
	}
	execution.reader.WithElementID(execution.elementID)
	if context.Identity != nil {
		execution.reader.WithIdentity(context.Identity)
	}
	if err := execution.bind(bindings); err != nil {
		return nil, err
	}
	result, err := execution.evaluate(definition.Expression())
	if err != nil {
		return nil, err
	}
	if err := execution.validateResult(result); err != nil {
		return nil, err
	}
	rows := make([]Row, len(result.values))
	for i, value := range result.values {
		if err := execution.interrupt.step(); err != nil {
			return nil, err
		}
		var cells []Cell
		if i < len(result.cells) {
			cells = cloneCells(result.cells[i])
		}
		rows[i] = Row{element: value, cells: cells, depth: result.depthAt(i)}
	}
	return &RowSet{
		columns: append([]Column(nil), result.columns...),
		rows:    rows,
		origin:  definition.Origin(),
	}, nil
}

func entryDefinition(program *queryplan.Program) (queryplan.Definition, bool) {
	for _, definition := range program.Definitions() {
		if definition.Name() == program.Entry() {
			return definition, true
		}
	}
	return queryplan.Definition{}, false
}

func (e *executor) bind(bindings Bindings) error {
	parameters := e.definition.Parameters()
	known := make(map[string]queryplan.Parameter, len(parameters))
	for _, parameter := range parameters {
		known[parameter.Name] = parameter
	}
	for name := range bindings {
		if _, ok := known[name]; !ok {
			return &Error{
				Kind:      ErrorUnknownBinding,
				Query:     e.definition.Name(),
				Parameter: name,
				Origin:    e.definition.Origin(),
			}
		}
	}
	defaulted := make([]queryplan.Parameter, 0)
	for _, parameter := range parameters {
		values, present := bindings[parameter.Name]
		if !present {
			if parameter.HasDefault {
				defaulted = append(defaulted, parameter)
				continue
			}
			if parameter.Multiplicity.Known && parameter.Multiplicity.Lower == 0 {
				e.bindings[parameter.Name] = sequence{}
				continue
			}
			return &Error{
				Kind:      ErrorMissingBinding,
				Query:     e.definition.Name(),
				Parameter: parameter.Name,
				Origin:    parameter.Origin,
			}
		}
		if err := e.bindValues(parameter, values); err != nil {
			return err
		}
	}
	// Defaults are evaluated once per execution, in parameter order, after the explicit bindings.
	for _, parameter := range defaulted {
		value, err := e.evaluate(parameter.Default)
		if err != nil {
			return err
		}
		if err := e.bindValues(parameter, value.values); err != nil {
			return err
		}
	}
	return nil
}

// bindValues checks one parameter's values against its effective type and
// multiplicity, whether they were supplied by the caller or by a default.
func (e *executor) bindValues(parameter queryplan.Parameter, values []Value) error {
	if !withinMultiplicity(int64(len(values)), parameter.Multiplicity) {
		return &Error{
			Kind:      ErrorBindingMultiplicity,
			Query:     e.definition.Name(),
			Parameter: parameter.Name,
			Expected:  multiplicityString(parameter.Multiplicity),
			Actual:    strconv.Itoa(len(values)),
			Origin:    parameter.Origin,
		}
	}
	for _, value := range values {
		if !e.valueConforms(value, parameter.Type) {
			return &Error{
				Kind:      ErrorBindingType,
				Query:     e.definition.Name(),
				Parameter: parameter.Name,
				Expected:  parameter.Type,
				Actual:    string(value.Kind()),
				Origin:    parameter.Origin,
			}
		}
	}
	e.bindings[parameter.Name] = sequence{values: append([]Value(nil), values...)}
	return nil
}

func withinMultiplicity(count int64, multiplicity queryplan.Multiplicity) bool {
	if !multiplicity.Known {
		return true
	}
	if count < multiplicity.Lower {
		return false
	}
	return multiplicity.UpperInfinite || count <= multiplicity.Upper
}

func multiplicityString(multiplicity queryplan.Multiplicity) string {
	if !multiplicity.Known {
		return "unknown"
	}
	upper := strconv.FormatInt(multiplicity.Upper, 10)
	if multiplicity.UpperInfinite {
		upper = "*"
	}
	return fmt.Sprintf("%d..%s", multiplicity.Lower, upper)
}

func (e *executor) valueConforms(value Value, expected string) bool {
	switch value.Kind() {
	case ValueElement:
		sym, ok := value.Element()
		return ok && e.elementConforms(sym, expected)
	case ValueObject:
		inst, _, ok := value.Object()
		return ok && (e.objectConformsTo(inst, expected) || isRootElement(expected))
	case ValueVerdict:
		verdict, ok := value.Verdict()
		return ok && e.valueConforms(ElementValue(verdict.Assertion()), expected)
	case ValueState:
		state, ok := value.State()
		return ok && e.declaredByConforms(state.symbol, expected)
	case ValueEvent:
		event, ok := value.Event()
		return ok && e.declaredByConforms(event.Behavior(), expected)
	case ValueQuantity:
		quantity, ok := value.Quantity()
		return ok && e.quantityConforms(quantity, expected)
	default:
		actual, ok := scalarValueType(value)
		return ok && e.scalarConforms(actual, expected)
	}
}

// isRootElement reports whether expected names the root of the KerML type
// hierarchy, which every element and object conforms to.
func isRootElement(expected string) bool {
	return expected == "Element" || expected == "KerML::Root::Element"
}

// declaredByConforms judges a state or event by the element declaring it; one
// no element declares is only an Element.
func (e *executor) declaredByConforms(declared *symbols.Symbol, expected string) bool {
	if declared != nil {
		return e.valueConforms(ElementValue(declared), expected)
	}
	return isRootElement(expected)
}

func (e *executor) elementConforms(sym *symbols.Symbol, expected string) bool {
	for _, target := range e.context.Index.LookupQualified(expected) {
		if e.context.Model.IsDataType(target) {
			return e.context.Model.LiteralConforms(sym, target)
		}
		if symbols.SameElement(sym, target) || e.context.Model.Conforms(sym, target) {
			return true
		}
	}
	return isRootElement(expected)
}

func (e *executor) quantityConforms(quantity semantics.Quantity, expected string) bool {
	for _, target := range e.context.Index.LookupQualified(expected) {
		if c := e.context.Model.QuantityConforms(quantity.Unit.Term, target); c.Known && c.Holds {
			return true
		}
	}
	return false
}

func (e *executor) scalarConforms(actual semantics.PrimType, expected string) bool {
	for _, target := range e.context.Index.LookupQualified(expected) {
		expectedType := e.context.Model.PrimTypeOf(target)
		if expectedType != semantics.PrimUnknown && semantics.PrimConforms(actual, expectedType) {
			return true
		}
		// A type above the scalar lattice (ScalarValue, DataValue) is judged
		// by the scalar's library definition.
		if expectedType == semantics.PrimUnknown && e.context.Model.Conforms(e.context.Model.ScalarSymbol(actual), target) {
			return true
		}
	}
	return false
}

func scalarValueType(value Value) (semantics.PrimType, bool) {
	switch value.Kind() {
	case ValueBoolean:
		return semantics.PrimBoolean, true
	case ValueString:
		return semantics.PrimString, true
	case ValueInteger:
		return semantics.PrimInteger, true
	case ValueRational:
		return semantics.PrimRational, true
	case ValueReal:
		return semantics.PrimReal, true
	default:
		return semantics.PrimUnknown, false
	}
}

func (e *executor) evaluate(expression queryplan.Expression) (sequence, error) {
	if err := e.interrupt.step(); err != nil {
		return sequence{}, err
	}
	switch expression.Operation() {
	case queryplan.OperationParameter:
		value, ok := e.bindings[expression.Target()]
		if !ok {
			return sequence{}, e.errorAt(ErrorMissingBinding, expression)
		}
		return cloneSequence(value), nil
	case queryplan.OperationElement:
		return e.evaluateElement(expression)
	case queryplan.OperationLiteral:
		return e.evaluateLiteral(expression)
	case queryplan.OperationSequence:
		return e.evaluateSequence(expression)
	case queryplan.OperationOwnedElements:
		return e.evaluateOwned(expression)
	case queryplan.OperationDescendants:
		return e.evaluateDescendants(expression)
	case queryplan.OperationAncestors:
		return e.evaluateAncestors(expression)
	case queryplan.OperationWhereType:
		return e.evaluateWhereType(expression)
	case queryplan.OperationWhereMetadata:
		return e.evaluateWhereMetadata(expression)
	case queryplan.OperationWhereName:
		return e.evaluateWhereName(expression)
	case queryplan.OperationWhereText:
		return e.evaluateWhereText(expression)
	case queryplan.OperationWhereFeature:
		return e.evaluateWhereFeature(expression)
	case queryplan.OperationOrderBy:
		return e.evaluateOrderBy(expression)
	case queryplan.OperationProject:
		return e.evaluateProject(expression)
	case queryplan.OperationInvoke:
		return e.evaluateInvoke(expression)
	case queryplan.OperationRelatedElements:
		return e.evaluateRelated(expression)
	case queryplan.OperationNamed:
		return e.evaluateNamed(expression)
	case queryplan.OperationObjects:
		return e.evaluateObjects(expression)
	case queryplan.OperationVerdicts:
		return e.evaluateVerdicts(expression)
	case queryplan.OperationWhereRelated:
		return e.evaluateWhereRelated(expression)
	case queryplan.OperationExcept:
		return e.evaluateExcept(expression)
	case queryplan.OperationUnion:
		return e.evaluateUnion(expression)
	case queryplan.OperationDiffer:
		return e.evaluateDiffer(expression)
	case queryplan.OperationStates:
		return e.evaluateStates(expression)
	case queryplan.OperationInState:
		return e.evaluateInState(expression)
	case queryplan.OperationEvents:
		return e.evaluateEvents(expression)
	case queryplan.OperationTree:
		return e.evaluateTree(expression)
	case queryplan.OperationVariable, queryplan.OperationNavigate, queryplan.OperationCollection,
		queryplan.OperationColumnOperator:
		return e.evaluateCellOperand(expression)
	default:
		return sequence{}, &Error{
			Kind:      ErrorUnsupportedOperation,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Origin:    expression.Origin(),
		}
	}
}

func (e *executor) evaluateInvoke(expression queryplan.Expression) (sequence, error) {
	target := expression.Target()
	definition, ok := e.program[target]
	if !ok {
		return sequence{}, &Error{
			Kind:      ErrorUnknownInvocation,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Target:    target,
			Origin:    expression.Origin(),
		}
	}
	if slices.Contains(e.stack, target) {
		return sequence{}, &Error{
			Kind:      ErrorInvocationCycle,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Target:    target,
			Path:      append(append([]string(nil), e.stack...), target),
			Origin:    expression.Origin(),
		}
	}
	if e.depthLeft <= 0 {
		return sequence{}, &Error{
			Kind:      ErrorInvocationDepth,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Target:    target,
			Origin:    expression.Origin(),
		}
	}
	if e.calls.remaining <= 0 {
		return sequence{}, &Error{
			Kind:      ErrorInvocationBudget,
			Query:     e.definition.Name(),
			Operation: expression.Operation(),
			Target:    target,
			Origin:    expression.Origin(),
		}
	}
	e.calls.remaining--
	bindings := make(Bindings, len(expression.Arguments()))
	for _, argument := range expression.Arguments() {
		value, err := e.evaluate(argument.Value)
		if err != nil {
			return sequence{}, err
		}
		// A projected argument binds its row elements; columns and cells do not cross a binding.
		bindings[argument.Name] = value.values
	}
	callee := &executor{
		definition:    definition,
		context:       e.context,
		reader:        e.reader,
		bindings:      make(map[string]sequence),
		program:       e.program,
		budget:        e.budget,
		calls:         e.calls,
		interrupt:     e.interrupt,
		related:       e.related,
		derived:       e.derived,
		metadataTypes: e.metadataTypes,
		reflection:    e.reflection,
		stateActivity: e.stateActivity,
		depthLeft:     e.depthLeft - 1,
		stack:         append(append([]string(nil), e.stack...), target),
	}
	if err := callee.bind(bindings); err != nil {
		return sequence{}, err
	}
	result, err := callee.evaluate(definition.Expression())
	if err != nil {
		return sequence{}, err
	}
	if err := callee.validateResult(result); err != nil {
		return sequence{}, err
	}
	return result, nil
}

func (e *executor) evaluateElement(expression queryplan.Expression) (sequence, error) {
	element, ok := expression.Element()
	if !ok {
		return sequence{}, e.errorAt(ErrorMissingElement, expression)
	}
	return sequence{values: []Value{valueAt(ElementValue(element), expression.Origin())}}, nil
}

func (e *executor) evaluateLiteral(expression queryplan.Expression) (sequence, error) {
	kind, raw := expression.Literal()
	origin := expression.Origin()
	var value Value
	switch kind {
	case queryplan.LiteralString:
		value = StringValue(source.StringValue(raw))
	case queryplan.LiteralInteger:
		integer, ok := semantics.ParseInteger(strings.ReplaceAll(raw, "_", ""))
		if !ok {
			return sequence{}, e.invalidArgument(expression, "", raw)
		}
		value = IntegerOf(integer)
	case queryplan.LiteralRational:
		number, err := semantics.ParseRational(strings.ReplaceAll(raw, "_", ""), semantics.DefaultMaxIntegerBits)
		if err != nil {
			return sequence{}, e.invalidArgument(expression, "", raw)
		}
		value = decimalValue(number)
	case queryplan.LiteralReal:
		realVal, err := strconv.ParseFloat(strings.ReplaceAll(raw, "_", ""), 64)
		if err != nil || math.IsInf(realVal, 0) || math.IsNaN(realVal) {
			return sequence{}, e.invalidArgument(expression, "", raw)
		}
		value = RealValue(realVal)
	case queryplan.LiteralBoolean:
		boolean, err := strconv.ParseBool(raw)
		if err != nil {
			return sequence{}, e.invalidArgument(expression, "", raw)
		}
		value = BooleanValue(boolean)
	case queryplan.LiteralInfinity:
		value = Value{kind: ValueInfinity}
	case queryplan.LiteralQuantity:
		quantity, ok := expression.Quantity()
		if !ok {
			return sequence{}, e.invalidArgument(expression, "", raw)
		}
		value = QuantityValue(quantity)
	case queryplan.LiteralNull:
		return sequence{}, nil
	default:
		return sequence{}, e.invalidArgument(expression, "", raw)
	}
	return sequence{values: []Value{valueAt(value, origin)}}, nil
}

func (e *executor) evaluateSequence(expression queryplan.Expression) (sequence, error) {
	var result sequence
	for _, argument := range expression.Arguments() {
		value, err := e.evaluate(argument.Value)
		if err != nil {
			return sequence{}, err
		}
		if len(value.columns) > 0 {
			return sequence{}, e.invalidArgument(expression, argument.Name, "projected row set")
		}
		result.values = append(result.values, value.values...)
	}
	return result, nil
}

func hasArgument(expression queryplan.Expression, name string) bool {
	_, ok := argumentValue(expression, name)
	return ok
}

func argumentValue(expression queryplan.Expression, name string) (queryplan.Expression, bool) {
	for _, argument := range expression.Arguments() {
		if argument.Name == name {
			return argument.Value, true
		}
	}
	return queryplan.Expression{}, false
}

func (e *executor) argument(expression queryplan.Expression, name string) (sequence, error) {
	for _, argument := range expression.Arguments() {
		if argument.Name == name {
			return e.evaluate(argument.Value)
		}
	}
	return sequence{}, e.invalidArgument(expression, name, "missing")
}

// rowArgument evaluates an argument whose values are rows: model elements, or
// runtime objects and verdicts about them when the execution has a session.
func (e *executor) rowArgument(expression queryplan.Expression, name string) (sequence, error) {
	value, err := e.argument(expression, name)
	if err != nil {
		return sequence{}, err
	}
	for _, item := range value.values {
		if _, ok := item.Element(); ok {
			continue
		}
		if _, _, ok := item.Object(); ok && e.context.Runtime != nil {
			continue
		}
		if _, ok := item.Verdict(); ok {
			continue
		}
		if _, ok := item.State(); ok {
			continue
		}
		if _, ok := item.Event(); ok {
			continue
		}
		return sequence{}, e.invalidArgument(expression, name, string(item.Kind()))
	}
	return value, nil
}

// ownershipArgument is rowArgument for an operation walking ownership, which
// elements and objects have and a verdict, state or event row does not.
func (e *executor) ownershipArgument(expression queryplan.Expression, name string) (sequence, error) {
	value, err := e.rowArgument(expression, name)
	if err != nil {
		return sequence{}, err
	}
	for _, item := range value.values {
		if verdict, ok := item.Verdict(); ok {
			return sequence{}, e.verdictRowError(expression, name, verdict)
		}
		if err := e.runtimeRowError(expression, name, item); err != nil {
			return sequence{}, err
		}
	}
	return value, nil
}

// elementArgument is rowArgument for an operation defined over the model
// alone, which an object, verdict, state or event row cannot pass through.
func (e *executor) elementArgument(expression queryplan.Expression, name string) (sequence, error) {
	value, err := e.rowArgument(expression, name)
	if err != nil {
		return sequence{}, err
	}
	for _, item := range value.values {
		if _, label, ok := item.Object(); ok {
			return sequence{}, &Error{
				Kind:      ErrorObjectRow,
				Query:     e.definition.Name(),
				Operation: expression.Operation(),
				Parameter: name,
				Target:    label,
				Origin:    expression.Origin(),
			}
		}
		if verdict, ok := item.Verdict(); ok {
			return sequence{}, e.verdictRowError(expression, name, verdict)
		}
		if err := e.runtimeRowError(expression, name, item); err != nil {
			return sequence{}, err
		}
	}
	return value, nil
}

// runtimeRowError refuses a state or event row where an operation takes neither.
func (e *executor) runtimeRowError(expression queryplan.Expression, name string, item Value) error {
	if state, ok := item.State(); ok {
		return e.rowKindError(expression, name, ErrorStateRow, state.Label())
	}
	if event, ok := item.Event(); ok {
		return e.rowKindError(expression, name, ErrorEventRow, event.Label())
	}
	return nil
}

func (e *executor) verdictRowError(expression queryplan.Expression, name string, verdict Verdict) error {
	return &Error{
		Kind:      ErrorVerdictRow,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Parameter: name,
		Target:    verdict.Label(),
		Origin:    expression.Origin(),
	}
}

func (e *executor) stringArgument(expression queryplan.Expression, name string) (string, error) {
	value, err := e.argument(expression, name)
	if err != nil {
		return "", err
	}
	if len(value.values) != 1 {
		return "", e.invalidArgument(expression, name, strconv.Itoa(len(value.values)))
	}
	text, ok := value.values[0].String()
	if !ok {
		return "", e.invalidArgument(expression, name, string(value.values[0].Kind()))
	}
	return text, nil
}

func (e *executor) stringsArgument(expression queryplan.Expression, name string) ([]string, error) {
	value, err := e.argument(expression, name)
	if err != nil {
		return nil, err
	}
	texts := make([]string, len(value.values))
	for i, item := range value.values {
		text, ok := item.String()
		if !ok {
			return nil, e.invalidArgument(expression, name, string(item.Kind()))
		}
		texts[i] = text
	}
	return texts, nil
}

func (e *executor) booleanArgument(expression queryplan.Expression, name string) (bool, error) {
	value, err := e.argument(expression, name)
	if err != nil {
		return false, err
	}
	if len(value.values) != 1 {
		return false, e.invalidArgument(expression, name, strconv.Itoa(len(value.values)))
	}
	boolean, ok := value.values[0].Boolean()
	if !ok {
		return false, e.invalidArgument(expression, name, string(value.values[0].Kind()))
	}
	return boolean, nil
}

func (e *executor) invalidArgument(expression queryplan.Expression, parameter, actual string) error {
	return &Error{
		Kind:      ErrorInvalidArgument,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Parameter: parameter,
		Actual:    actual,
		Origin:    expression.Origin(),
	}
}

func (e *executor) errorAt(kind ErrorKind, expression queryplan.Expression) error {
	return &Error{
		Kind:      kind,
		Query:     e.definition.Name(),
		Operation: expression.Operation(),
		Origin:    expression.Origin(),
	}
}

func cloneSequence(input sequence) sequence {
	result := sequence{
		values:          append([]Value(nil), input.values...),
		columns:         append([]Column(nil), input.columns...),
		cells:           make([][]Cell, len(input.cells)),
		depths:          append([]int64(nil), input.depths...),
		unfiltered:      append([]Value(nil), input.unfiltered...),
		unfilteredCells: input.unfilteredCells,
		starting:        input.starting,
	}
	for i := range input.cells {
		result.cells[i] = cloneCells(input.cells[i])
	}
	return result
}

func cloneCells(input []Cell) []Cell {
	result := make([]Cell, len(input))
	for i, cell := range input {
		result[i] = Cell{
			values:  cell.Values(),
			sources: append([]valueSource(nil), cell.sources...),
			origin:  cell.origin,
		}
	}
	return result
}

// cloneCellRows gives a row set its own evidence cells, independent of the
// cells a later filter will clone and return.
func cloneCellRows(input [][]Cell) [][]Cell {
	result := make([][]Cell, len(input))
	for i, cells := range input {
		result[i] = cloneCells(cells)
	}
	return result
}

func (e *executor) validateResult(result sequence) error {
	for _, value := range result.values {
		if !value.isRow() || !e.valueConforms(value, e.definition.Result().Type) {
			actual := string(value.Kind())
			if sym, ok := value.Element(); ok {
				actual = symbols.FQNOf(sym)
			} else if _, label, ok := value.Object(); ok {
				actual = "object " + label
			} else if verdict, ok := value.Verdict(); ok {
				actual = "verdict " + verdict.Label()
			} else if state, ok := value.State(); ok {
				actual = "state " + state.Label()
			} else if event, ok := value.Event(); ok {
				actual = "event " + event.Label()
			}
			return &Error{
				Kind:     ErrorResultType,
				Query:    e.definition.Name(),
				Expected: e.definition.Result().Type,
				Actual:   actual,
				Origin:   e.definition.Result().Origin,
			}
		}
	}
	if !withinMultiplicity(int64(len(result.values)), e.definition.Result().Multiplicity) {
		return &Error{
			Kind:     ErrorResultMultiplicity,
			Query:    e.definition.Name(),
			Expected: multiplicityString(e.definition.Result().Multiplicity),
			Actual:   strconv.Itoa(len(result.values)),
			Origin:   e.definition.Result().Origin,
		}
	}
	return nil
}
