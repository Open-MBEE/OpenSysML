package repl

import (
	"slices"

	"errors"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/queryplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// runQueryUsage is what %run-query accepts: a document query's name and its
// entry bindings.
const runQueryUsage = "usage: %run-query <name> [<parameter>=<expression> ...] | %run-query inline <query expression>"

// RunDocumentQuery compiles the named document query, binds its entry
// parameters and executes it. invocation is what `%run-query` takes: a name
// followed by `<parameter>=<expression>` bindings, or `inline` and a query expression.
func (s *Session) RunDocumentQuery(invocation string) Verdict {
	defer s.enter()()
	if text, ok := inlineInvocation(strings.TrimSpace(invocation)); ok {
		return s.withTrace(s.inlineQueryVerdict(text))
	}
	fields := splitQueryArgs(strings.TrimSpace(invocation))
	if len(fields) == 0 {
		return s.withTrace(unresolvedVerdict(invocation, "a document query to run must be named"))
	}
	name := fields[0]
	answer, err := s.runDocumentQuery(name, fields[1:])
	if err != nil {
		verdict := unresolvedVerdict(name, err.Error())
		verdict.Lines = append(verdict.Lines, queryexec.OutcomeLines(err)...)
		verdict.Outcome = queryOutcome(err)
		verdict.ResultView = answer.view
		return s.withTrace(verdict)
	}
	return s.withTrace(Verdict{Subject: name, Status: VerdictHolds, Lines: answer.lines, Values: answer.values, Table: answer.table, ResultView: answer.view})
}

// doRunQuery carries out %run-query, reporting a query that could not be run
// the way the prompt reports any command it cannot carry out.
func (s *Session) doRunQuery(invocation string) ([]string, bool, error) {
	invocation, asView := cutAsView(invocation)
	if asView {
		defer s.writingResultViews()()
	}
	var answer queryAnswer
	var err error
	if text, ok := inlineInvocation(invocation); ok {
		answer, err = s.runInlineQuery(text)
	} else {
		fields := splitQueryArgs(invocation)
		if len(fields) == 0 {
			return s.usage(runQueryUsage), false, nil
		}
		answer, err = s.runDocumentQuery(fields[0], fields[1:])
	}
	if asView && answer.view != "" {
		return viewLines(answer.view), false, nil
	}
	if err != nil {
		return append([]string{errPrefix + err.Error()}, queryexec.OutcomeLines(err)...), false, nil
	}
	return answer.lines, false, nil
}

// queryOutcome is the QVTS record behind a failed query, nil when it carries none.
func queryOutcome(err error) *queryexec.Outcome {
	var typed *queryexec.Error
	if errors.As(err, &typed) {
		return typed.Outcome
	}
	return nil
}

// splitQueryArgs splits a %run-query invocation on whitespace, keeping quoted
// text together with its quotes so a binding expression parses as written.
func splitQueryArgs(line string) []string {
	var args []string
	var current strings.Builder
	quote := rune(0)
	escaped := false
	for _, r := range line {
		switch {
		case escaped:
			current.WriteRune(r)
			escaped = false
		case r == '\\':
			current.WriteRune(r)
			escaped = true
		case quote != 0:
			current.WriteRune(r)
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
			current.WriteRune(r)
		case r == ' ' || r == '\t':
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}

// regroupBindings joins tokens back into `<parameter>=<expression>` bindings,
// so an expression may contain unquoted spaces. A new binding starts at a
// `name=` token outside any bracket; other tokens extend the one before.
func regroupBindings(tokens []string) []string {
	var out []string
	depth := 0
	for _, token := range tokens {
		if depth <= 0 && (startsBinding(token) || len(out) == 0) {
			out = append(out, token)
		} else {
			out[len(out)-1] += " " + token
		}
		depth += bracketDelta(token)
	}
	return out
}

// startsBinding reports whether a token opens a `<parameter>=<expression>`
// binding: an identifier followed by a single `=`.
func startsBinding(token string) bool {
	i := strings.IndexRune(token, '=')
	if i <= 0 || (i+1 < len(token) && token[i+1] == '=') {
		return false
	}
	for j, r := range token[:i] {
		alpha := r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
		if !alpha && (j == 0 || r < '0' || r > '9') {
			return false
		}
	}
	return true
}

// bracketDelta counts a token's unquoted bracket openings minus closings.
func bracketDelta(token string) int {
	delta := 0
	quote := rune(0)
	escaped := false
	for _, r := range token {
		switch {
		case escaped:
			escaped = false
		case r == '\\':
			escaped = true
		case quote != 0:
			if r == quote {
				quote = 0
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '(' || r == '[' || r == '{':
			delta++
		case r == ')' || r == ']' || r == '}':
			delta--
		}
	}
	return delta
}

// runDocumentQuery resolves the named query definition, compiles it to a plan,
// binds the arguments and executes the plan against the session's model.
func (s *Session) runDocumentQuery(name string, args []string) (queryAnswer, error) {
	sym, fqn, err := s.lookupSymbol(name)
	if err != nil {
		return queryAnswer{}, err
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return queryAnswer{}, fmt.Errorf("runtime init: %w", err)
	}
	idx := s.browseIndex()
	model, resolver := ctx.Semantics(), ctx.Resolver()
	if !queryplan.IsQueryDefinition(idx, model, sym) {
		return queryAnswer{}, fmt.Errorf("%s is not a document query: one is a calc def specializing DocumentQueries::Query", notationName(fqn))
	}
	program, err := queryplan.Compile(idx, model, resolver, sym)
	if err != nil {
		return queryAnswer{}, err
	}
	bindings, err := s.queryBindings(ctx, regroupBindings(args))
	if err != nil {
		return queryAnswer{}, err
	}
	context := s.queryContext(ctx)
	result, err := queryexec.Execute(program, context, bindings, queryexec.Options{})
	written := strings.Join(append([]string{fqn}, regroupBindings(args)...), " ")
	view := s.resultView(queryexec.ResultViewName(fqn), written, context, result, err)
	if err != nil {
		return queryAnswer{view: view}, err
	}
	lines, values, table := renderRowSet(notationName(fqn), result, context)
	return queryAnswer{lines: lines, values: values, table: table, view: view}, nil
}

// queryContext is the context the session's queries execute in: its model, and
// the objects it holds under the labels it reports them by.
func (s *Session) queryContext(ctx *runtime.Context) queryexec.Context {
	carriers := s.rootCarriers()
	roots := make([]queryexec.Root, 0, len(carriers))
	for _, root := range carriers {
		roots = append(roots, queryexec.Root{Label: root.name, Object: root.inst})
	}
	lineIndexes := make(map[string]*source.LineIndex)
	for _, document := range s.sessionDocs() {
		if document.Name != docName {
			lineIndexes[document.Name] = document.Lines()
		}
	}
	index := s.browseIndex()
	context := queryexec.Context{
		Index:    index,
		Resolver: ctx.Resolver(),
		Model:    ctx.Semantics(),
		Runtime:  ctx,
		Roots:    roots,
		LineIndex: func(doc string) *source.LineIndex {
			return lineIndexes[doc]
		},
		Rendered:   func() view.ElementIDs { return s.renderedElementIDs(index) },
		Properties: s.propertyReader(index),
	}
	if read := s.elementIDReader(); read != nil {
		context.ElementID = func(sym *symbols.Symbol) (string, error) {
			return queryexec.ElementIDOf(read, index, sym)
		}
		context.ElementAddress = read.ReadAddress
	}
	return context
}

// sessionElementIDs is the reader opened over a set of session documents, kept
// while the documents and their trees are the same, so queries share one conversion.
type sessionElementIDs struct {
	docs  []*model.Document
	roots []*ast.RootNamespace
	read  queryexec.ElementIDReader
}

// sessionRenderedIDs is the table renderings read element ids from, with the index and the
// documents, as parsed, it was opened over.
type sessionRenderedIDs struct {
	index *symbols.Index
	docs  []*model.Document
	roots []*ast.RootNamespace
	ids   view.ElementIDs
}

// sessionProperties is the property reader opened over an index and a set of session documents,
// kept while they are the same, so queries share the one model it resolves.
type sessionProperties struct {
	index *symbols.Index
	docs  []*model.Document
	roots []*ast.RootNamespace
	open  func() queryexec.PropertyReader
}

// propertyReader is the reader of the metaclass properties the session's model does not read,
// one per index and set of documents, opened by the first query that reads such a property.
func (s *Session) propertyReader(index *symbols.Index) func() queryexec.PropertyReader {
	docs := s.sessionDocs()
	roots := make([]*ast.RootNamespace, len(docs))
	for i, doc := range docs {
		roots[i] = doc.AST
	}
	if opened := s.properties; opened.docs == nil || opened.index != index || !slices.Equal(opened.docs, docs) || !slices.Equal(opened.roots, roots) {
		s.properties = sessionProperties{index: index, docs: docs, roots: roots,
			open: queryexec.OpenProperties(index, elementIDDocuments(docs), s.sessionSourceText())}
	}
	return s.properties.open
}

// elementIDReader is the conversion-backed reader over the session's documents,
// one per set of documents and reused across the queries run over them.
func (s *Session) elementIDReader() queryexec.ElementIDReader {
	docs := s.sessionDocs()
	roots := make([]*ast.RootNamespace, len(docs))
	for i, doc := range docs {
		roots[i] = doc.AST
	}
	if s.elementIDs.docs != nil && slices.Equal(s.elementIDs.docs, docs) && slices.Equal(s.elementIDs.roots, roots) {
		return s.elementIDs.read
	}
	s.elementIDs = sessionElementIDs{docs: docs, roots: roots, read: queryexec.OpenElementIDs(elementIDDocuments(docs))}
	return s.elementIDs.read
}

// elementIDDocuments are the session's documents as a conversion writes them,
// for the elementIds a query reports.
func elementIDDocuments(docs []*model.Document) []queryexec.ElementIDDocument {
	out := make([]queryexec.ElementIDDocument, 0, len(docs))
	for _, doc := range docs {
		out = append(out, queryexec.ElementIDDocument{File: doc.SourceFile(), Root: doc.AST, ParseDiags: doc.ParseDiagnostics})
	}
	return out
}

// queryBindings reads the `<parameter>=<expression>` arguments of %run-query.
// Repeating a parameter appends to its binding, so a 0..* parameter can be
// given several values.
func (s *Session) queryBindings(ctx *runtime.Context, args []string) (queryexec.Bindings, error) {
	if len(args) == 0 {
		return nil, nil
	}
	bindings := make(queryexec.Bindings, len(args))
	for _, arg := range args {
		param, expr, ok := strings.Cut(arg, "=")
		param, expr = strings.TrimSpace(param), strings.TrimSpace(expr)
		if !ok || param == "" || expr == "" {
			return nil, fmt.Errorf("binding %q is not written as <parameter>=<expression>", arg)
		}
		values, err := s.bindingValues(ctx, param, expr)
		if err != nil {
			return nil, err
		}
		bindings[param] = append(bindings[param], values...)
	}
	return bindings, nil
}

// bindingValues reads one binding: a held object, else a model element by name,
// else the value of an expression evaluated at the prompt.
func (s *Session) bindingValues(ctx *runtime.Context, param, expr string) ([]queryexec.Value, error) {
	if inst, label, err := s.boundObject(expr); err != nil {
		return nil, fmt.Errorf("binding %s: %w", param, err)
	} else if inst != nil {
		return []queryexec.Value{queryexec.ObjectValue(inst, label)}, nil
	}
	sym, _, lerr := s.lookupSymbol(expr)
	if lerr == nil && sym != nil {
		return []queryexec.Value{queryexec.ElementValue(sym)}, nil
	}
	var ambiguous *AmbiguousNameError
	if errors.As(lerr, &ambiguous) {
		return nil, fmt.Errorf("binding %s: %w", param, lerr)
	}
	node, diags := parseExprAlone(expr)
	if len(diags) > 0 {
		return nil, exprError(expr, diags[0].Message, diags[0].Span, len(exprPrefix))
	}
	if node == nil {
		return nil, fmt.Errorf("binding %s: could not parse %q", param, expr)
	}
	value, err := ctx.EvalWithScope(node, s.promptScope())
	if err != nil {
		return nil, fmt.Errorf("binding %s: %w", param, err)
	}
	values, err := s.queryValues(ctx, value)
	if err != nil {
		return nil, fmt.Errorf("binding %s: %w", param, err)
	}
	return values, nil
}

// boundObject resolves an object reference (`#3`, an instantiated name, a path
// like `car.wheels[2]`); a name holding no object binds nothing, so it may be an element.
func (s *Session) boundObject(expr string) (*runtime.Instance, string, error) {
	inst, label, err := s.resolveObject(expr)
	if err == nil {
		return inst, label, nil
	}
	if strings.HasPrefix(expr, "#") {
		return nil, "", err
	}
	return nil, "", nil
}

// queryValues converts a prompt value into binding values: an object under its
// label, a collection element by element, a null as nothing.
func (s *Session) queryValues(ctx *runtime.Context, value runtime.Value) ([]queryexec.Value, error) {
	if lit := value.EnumerationLiteral(); lit != nil {
		return []queryexec.Value{queryexec.ElementValue(lit)}, nil
	}
	if id, ok := value.Object(); ok {
		if ctx.HoldsNoValue(value) {
			return nil, nil
		}
		inst, held := ctx.Instance(id)
		if !held {
			return nil, &UnknownObjectIDError{ID: id, Known: s.heldIDs()}
		}
		label, labelled := s.heldLabel(id)
		if !labelled {
			label = fmt.Sprintf("#%d", id)
		}
		return []queryexec.Value{queryexec.ObjectValue(inst, label)}, nil
	}
	switch value.Kind {
	case runtime.ValConst:
		switch value.Const.Kind {
		case semantics.ValInt:
			return []queryexec.Value{queryexec.IntegerOf(value.Const)}, nil
		case semantics.ValReal:
			return []queryexec.Value{queryexec.RealValue(value.Const.Real)}, nil
		case semantics.ValBool:
			return []queryexec.Value{queryexec.BooleanValue(value.Const.Bool)}, nil
		}
		return nil, fmt.Errorf("%s cannot be bound to a query parameter", runtime.FormatValue(value))
	case runtime.ValString:
		return []queryexec.Value{queryexec.StringValue(value.Str())}, nil
	case runtime.ValNull:
		return nil, nil
	case runtime.ValSequence:
		if value.Sequence() == nil {
			return nil, nil
		}
		elements, err := ctx.HeldElements(value)
		if err != nil {
			return nil, err
		}
		return s.queryValueList(ctx, elements)
	case runtime.ValSet:
		if value.Set() == nil {
			return nil, nil
		}
		return s.queryValueList(ctx, value.Set().Elements())
	case runtime.ValArray:
		return s.queryValueList(ctx, value.Array().Elements)
	case runtime.ValVector:
		components := value.Vector().Elements
		elements := make([]runtime.Value, len(components))
		for i, c := range components {
			elements[i] = runtime.Value{Kind: runtime.ValConst, Const: c}
		}
		return s.queryValueList(ctx, elements)
	case runtime.ValMeasurementRef:
		// A reference to one declared unit is that element; a composed unit names none.
		if decl := value.MeasurementRef().Declaration(); decl != nil {
			return []queryexec.Value{queryexec.ElementValue(decl)}, nil
		}
		return nil, fmt.Errorf("the measurement reference %s names no single declaration to bind to a query parameter", runtime.FormatValue(value))
	case runtime.ValTensorQuantity:
		return nil, fmt.Errorf("a tensor quantity %s cannot be bound to a query parameter: its components are measured, and a query takes bare scalars or elements", runtime.FormatValue(value))
	case runtime.ValCoordinateFrame:
		// A declared frame or scale is that element; one composed by arithmetic names none.
		if decl := value.CoordinateFrame().Decl; decl != nil && value.CoordinateFrame().Object != 0 {
			return []queryexec.Value{queryexec.ElementValue(decl)}, nil
		}
		return nil, fmt.Errorf("the coordinate frame %s names no single declaration to bind to a query parameter", runtime.FormatValue(value))
	case runtime.ValCoordinateTransformation:
		if decl := value.CoordinateTransformation().Decl; decl != nil {
			return []queryexec.Value{queryexec.ElementValue(decl)}, nil
		}
		return nil, fmt.Errorf("the coordinate transformation %s names no single declaration to bind to a query parameter", runtime.FormatValue(value))
	default:
		return nil, fmt.Errorf("a %s cannot be bound to a query parameter", value.Kind)
	}
}

func (s *Session) queryValueList(ctx *runtime.Context, elements []runtime.Value) ([]queryexec.Value, error) {
	var out []queryexec.Value
	for _, element := range elements {
		values, err := s.queryValues(ctx, element)
		if err != nil {
			return nil, err
		}
		out = append(out, values...)
	}
	return out, nil
}

// renderRowSet reports an executed query's rows as the prompt prints them, the row and
// column counts as values, and the table as data (positionally addressed elements by elementId there).
func renderRowSet(name string, result *queryexec.RowSet, context queryexec.Context) ([]string, []NamedValue, *VerdictTable) {
	return renderRows("Query "+name, result, context)
}

// renderRows is renderRowSet under the heading the rows are reported as.
func renderRows(heading string, result *queryexec.RowSet, context queryexec.Context) ([]string, []NamedValue, *VerdictTable) {
	spell := tableSpelling(context.Index, context.ElementID, context.ElementAddress)
	rows := result.Rows()
	columns := result.Columns()
	lines := []string{fmt.Sprintf("✓ %s returned %s", heading, countOf(len(rows), "row", "rows"))}
	names := make([]string, len(columns))
	for i, column := range columns {
		names[i] = column.Name()
	}
	if len(names) > 0 {
		lines = append(lines, "  Columns: "+strings.Join(names, ", "))
	}
	table := &VerdictTable{Columns: names, Rows: make([]VerdictTableRow, 0, len(rows))}
	for i, row := range rows {
		element := formatQueryValue(row.Element())
		lines = append(lines, fmt.Sprintf("  Row %d: %s", i+1, element))
		cells := make([][]string, len(names))
		for j, cell := range row.Cells() {
			if j >= len(names) {
				break
			}
			lines = append(lines, fmt.Sprintf("    %s = %s", names[j], formatQueryCell(cell)))
			cells[j] = queryCellValues(cell, spell)
		}
		table.Rows = append(table.Rows, VerdictTableRow{Element: spell(row.Element()), Cells: cells})
	}
	values := []NamedValue{{Name: "rows", Value: strconv.Itoa(len(rows))}}
	if len(names) > 0 {
		values = append(values, NamedValue{Name: "columns", Value: strings.Join(names, ", ")})
	}
	return lines, values, table
}

// queryCellValues is a cell's values as the table spells each; empty for an empty cell.
func queryCellValues(cell queryexec.Cell, spell func(queryexec.Value) string) []string {
	values := cell.Values()
	out := make([]string, len(values))
	for i, value := range values {
		out[i] = spell(value)
	}
	return out
}

// tableSpelling spells a value as the prompt does, except an element the conversion wrote, which the
// table spells by the address the conversion stated for it: the qualifiedName (through an effective
// name too, `F::result`, `T::obj::massRequirement`), or its elementId where the address is positional
// (`P::@2::mission`: unnamed, or under an unnamed owner). An element it stated no address for — a
// library type, by its fixed id — keeps the prompt's spelling when a qualified name identifies it.
func tableSpelling(index *symbols.Index, elementID func(*symbols.Symbol) (string, error), elementAddress func(string) (string, bool)) func(queryexec.Value) string {
	return func(value queryexec.Value) string {
		sym, ok := value.Element()
		if !ok || elementID == nil {
			return formatQueryValue(value)
		}
		id, err := elementID(sym)
		if err != nil || id == "" {
			return formatQueryValue(value)
		}
		if elementAddress != nil {
			if address, ok := elementAddress(id); ok {
				if naming.IsPositionalIdentity(address) {
					return id
				}
				// The address spelled as Element::qualifiedName reads: a reserved word bare
				// (`P::FunctionToPart::function`), a name no basic name spells quoted (`P::'two words'`).
				return naming.Escaped(address)
			}
		}
		if query.QualifiedIdentity(index, sym) != "" {
			return formatQueryValue(value)
		}
		return id
	}
}

// formatQueryCell renders one projected cell: nothing, one value, or a
// bracketed sequence of values.
func formatQueryCell(cell queryexec.Cell) string {
	values := cell.Values()
	switch len(values) {
	case 0:
		return "(none)"
	case 1:
		return formatQueryValue(values[0])
	default:
		parts := make([]string, len(values))
		for i, value := range values {
			parts[i] = formatQueryValue(value)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	}
}

// formatQueryValue renders one query value with the notation the prompt uses
// for runtime results.
func formatQueryValue(value queryexec.Value) string {
	if sym, ok := value.Element(); ok {
		if fqn := symbols.FQNOf(sym); fqn != "" {
			return notationName(fqn)
		}
		return sym.Name
	}
	if inst, label, ok := value.Object(); ok {
		return fmt.Sprintf("%s (#%d)", label, inst.ID)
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
		return strconv.Quote(text)
	}
	if integer, ok := value.Integer(); ok {
		return strconv.FormatInt(integer, 10)
	}
	if rational, ok := value.Rational(); ok {
		return semantics.FormatConst(rational)
	}
	if realVal, ok := value.Real(); ok {
		return semantics.FormatReal(realVal)
	}
	if boolean, ok := value.Boolean(); ok {
		return strconv.FormatBool(boolean)
	}
	if value.Kind() == queryexec.ValueInfinity {
		return "*"
	}
	if quantity, ok := value.Quantity(); ok {
		return quantity.String()
	}
	return string(value.Kind())
}
