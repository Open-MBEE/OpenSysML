package queryplan

import (
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/query"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

const (
	columnFQN        = "DocumentQueries::Column"
	columnSpecFQN    = "DocumentQueries::ColumnSpec"
	relatedColumnFQN = "DocumentQueries::RelatedColumn"
)

// compileColumns compiles Project's columns argument: a sequence of
// Column(name, expression|cell|path) and RelatedColumn(...) invocations into a
// planned column sequence.
func (c *compiler) compileColumns(
	query, owner *symbols.Symbol,
	params []Parameter,
	node ast.Node,
	dependency func(string),
) (Expression, error) {
	var elements []ast.Node
	switch value := node.(type) {
	case *ast.SequenceExpr:
		elements = value.Elements
	case *ast.NullExpr:
	default:
		elements = []ast.Node{node}
	}
	args := make([]Argument, 0, len(elements))
	for _, element := range elements {
		column, err := c.compileColumn(query, owner, params, element, dependency)
		if err != nil {
			return Expression{}, err
		}
		args = append(args, Argument{Value: column})
	}
	return Expression{
		operation: OperationSequence,
		arguments: args,
		origin:    symbols.NodeOrigin(owner.DocName, node),
	}, nil
}

func (c *compiler) compileColumn(
	query, owner *symbols.Symbol,
	params []Parameter,
	node ast.Node,
	dependency func(string),
) (Expression, error) {
	invalid := &Error{
		Kind:   ErrorInvalidColumn,
		Query:  symbols.FQNOf(query),
		Origin: symbols.NodeOrigin(owner.DocName, node),
	}
	invocation, ok := node.(*ast.InvocationExpr)
	if !ok || invocation.Operand != nil {
		return Expression{}, invalid
	}
	selection := c.model.SelectCall(owner.Scope, invocation, semantics.PerformsBehavior)
	if selection.Ambiguous {
		return Expression{}, invalid
	}
	switch symbols.FQNOf(selection.Called()) {
	case relatedColumnFQN:
		return c.compileRelatedColumn(query, owner, params, selection.Called(), invocation, dependency)
	case columnFQN:
	default:
		return Expression{}, invalid
	}
	nameNode, expressionNode, cellNode, pathNode, err := c.columnArguments(query, owner, invocation)
	if err != nil {
		return Expression{}, err
	}
	name, err := c.columnName(query, owner, nameNode)
	if err != nil {
		return Expression{}, err
	}
	provided := 0
	for _, argument := range []ast.Node{expressionNode, cellNode, pathNode} {
		if argument != nil {
			provided++
		}
	}
	if provided != 1 {
		return Expression{}, &Error{
			Kind:   ErrorColumnSource,
			Query:  symbols.FQNOf(query),
			Target: name,
			Origin: symbols.NodeOrigin(owner.DocName, node),
		}
	}
	var expression Expression
	rowVariable := ""
	switch {
	case expressionNode != nil:
		expression, _, err = c.compileColumnExpression(query, owner, name, expressionNode, nil)
	case cellNode != nil:
		body, ok := cellNode.(*ast.BodyExpr)
		if !ok || len(body.Params) != 1 || body.Params[0].Type == nil || body.Result == nil {
			return Expression{}, &Error{
				Kind:   ErrorUnsupportedExpression,
				Query:  symbols.FQNOf(query),
				Target: name,
				Origin: symbols.NodeOrigin(owner.DocName, cellNode),
			}
		}
		rowType, ok := c.resolver.ResolveQualified(symbols.BodyExprScope(owner.Scope, body), body.Params[0].Type)
		if !ok || rowType == nil {
			return Expression{}, &Error{
				Kind:      ErrorUnknownColumnProperty,
				Query:     symbols.FQNOf(query),
				Target:    name,
				Parameter: body.Params[0].Type.Text(),
				Origin:    symbols.NodeOrigin(owner.DocName, body.Params[0].Type),
			}
		}
		row := &columnRow{name: body.Params[0].Name, typeSymbol: rowType, column: name, params: params, dependency: dependency}
		rowVariable = row.name
		expression, _, err = c.compileCell(query, owner, body.Result, row)
	case pathNode != nil:
		literal, ok := pathNode.(*ast.LiteralString)
		if ok {
			text := source.StringValue(literal.Value)
			ok = c.validColumnPath(text)
			if ok {
				expression = Expression{
					operation: OperationRowMember,
					target:    text,
					origin:    symbols.NodeOrigin(owner.DocName, pathNode),
				}
			}
		}
		if !ok || err != nil {
			return Expression{}, &Error{
				Kind:      ErrorUnsupportedExpression,
				Query:     symbols.FQNOf(query),
				Target:    name,
				Parameter: "path",
				Origin:    symbols.NodeOrigin(owner.DocName, pathNode),
			}
		}
	}
	if err != nil {
		return Expression{}, err
	}
	preserveComparisonDecimals(&expression, false)
	arguments := []Argument{{Name: "expression", Named: true, Value: expression}}
	return Expression{
		operation: OperationColumn,
		target:    name,
		value:     rowVariable,
		arguments: arguments,
		origin:    symbols.NodeOrigin(owner.DocName, node),
	}, nil
}

// Keep decimal literals exact in equality and membership tests, including
// arithmetic and defaults feeding them. Projected Reals keep their type.
func preserveComparisonDecimals(expr *Expression, exact bool) {
	switch expr.operation {
	case OperationLiteral:
		if exact && expr.literal == LiteralReal {
			expr.literal = LiteralRational
		}
		return
	case OperationColumnOperator:
		switch expr.value {
		case "==", "!=":
			exact = true
		case "+", "-", "*", "/", "??":
		default:
			exact = false
		}
	case OperationCollection:
		switch expr.target {
		case "includes", "excludes":
			exact = true
		case "size", "isEmpty", "notEmpty", "exists", "forAll":
			exact = false
		}
	case OperationLambda:
	default:
		return
	}
	for i := range expr.arguments {
		preserveComparisonDecimals(&expr.arguments[i].Value, exact)
	}
}

func (c *compiler) validColumnPath(path string) bool {
	if _, ok := source.MemberPathSegments(path); ok {
		return true
	}
	// A member path may end in the "@" spelling of a built-in, as a projected property may.
	if prefix, _, ok := query.SplitBuiltinAlias(path); ok && prefix != "" {
		if _, member := source.MemberPathSegments(prefix); member {
			return true
		}
	}
	metadataSegments, feature, ok := source.MetadataPathSegments(path)
	if !ok {
		return false
	}
	// The def is named as WhereMetadata names it and the executor reads it:
	// by qualified name, or by a name unique over the model.
	metadata := c.index.LookupUnique(source.QualifiedNameOf(metadataSegments))
	if metadata == nil || metadata.Kind != symbols.SymbolMetadataDef {
		return false
	}
	member, ok := c.model.LookupMember(metadata, feature)
	return ok && member != nil && member.IsFeature()
}

// columnName reads a column's name, which must be a string literal.
func (c *compiler) columnName(query, owner *symbols.Symbol, nameNode ast.Node) (string, error) {
	literal, ok := nameNode.(*ast.LiteralString)
	if !ok {
		return "", &Error{
			Kind:   ErrorColumnName,
			Query:  symbols.FQNOf(query),
			Origin: symbols.NodeOrigin(owner.DocName, nameNode),
		}
	}
	return source.StringValue(literal.Value), nil
}

// columnArguments normalizes Column's positional or named arguments into its
// name and computed-column source.
func (c *compiler) columnArguments(
	query, owner *symbols.Symbol,
	invocation *ast.InvocationExpr,
) (ast.Node, ast.Node, ast.Node, ast.Node, error) {
	if len(invocation.Args) > 0 {
		if len(invocation.NamedArgs) > 0 || len(invocation.Args) > 2 {
			return nil, nil, nil, nil, &Error{
				Kind:   ErrorArgumentCount,
				Query:  symbols.FQNOf(query),
				Target: columnFQN,
				Origin: symbols.NodeOrigin(owner.DocName, invocation),
			}
		}
		var expression ast.Node
		if len(invocation.Args) == 2 {
			expression = invocation.Args[1]
		}
		return invocation.Args[0], expression, nil, nil, nil
	}
	var name, expression, cell, path ast.Node
	for _, arg := range invocation.NamedArgs {
		argName := arg.Name.Text()
		var slot *ast.Node
		switch argName {
		case "name":
			slot = &name
		case "expression":
			slot = &expression
		case "cell":
			slot = &cell
		case "path":
			slot = &path
		default:
			return nil, nil, nil, nil, &Error{
				Kind:      ErrorUnknownArgument,
				Query:     symbols.FQNOf(query),
				Target:    columnFQN,
				Parameter: argName,
				Origin:    symbols.NodeOrigin(owner.DocName, arg.Value),
			}
		}
		if *slot != nil {
			return nil, nil, nil, nil, &Error{
				Kind:      ErrorDuplicateArgument,
				Query:     symbols.FQNOf(query),
				Target:    columnFQN,
				Parameter: argName,
				Origin:    symbols.NodeOrigin(owner.DocName, arg.Value),
			}
		}
		*slot = arg.Value
	}
	if name == nil {
		return nil, nil, nil, nil, &Error{
			Kind:      ErrorMissingArgument,
			Query:     symbols.FQNOf(query),
			Target:    columnFQN,
			Parameter: "name",
			Origin:    symbols.NodeOrigin(owner.DocName, invocation),
		}
	}
	return name, expression, cell, path, nil
}

// columnRow is a variable a cell expression may name: the cell's row
// parameter, or an element a collection body binds over it. outer is the
// variable the body sits in; nested marks a body's variable, whose chains are
// navigations rather than declared member paths.
type columnRow struct {
	name       string
	typeSymbol *symbols.Symbol
	outer      *columnRow
	nested     bool
	// The cell's root variable carries its column and the query's parameters
	// and dependency sink, for the query operations a cell invokes.
	column     string
	params     []Parameter
	dependency func(string)
}

// root is the cell's row variable, outermost of all.
func (r *columnRow) root() *columnRow {
	for r.outer != nil {
		r = r.outer
	}
	return r
}

// lookup finds the innermost variable of that name, if any is in scope.
func (r *columnRow) lookup(name *ast.QualifiedName) *columnRow {
	if name == nil || name.Global || len(name.Parts) != 1 {
		return nil
	}
	for v := r; v != nil; v = v.outer {
		if v.name == name.Parts[0].Text {
			return v
		}
	}
	return nil
}

// columnType is what a column expression statically yields: its scalar kind
// where derivable, and the type of the elements it reaches where known.
type columnType struct {
	prim    semantics.PrimType
	element *symbols.Symbol
}

func scalarType(kind semantics.PrimType) columnType { return columnType{prim: kind} }

// compileColumnExpression compiles a per-row calc expression into the plan's
// closed row-property, literal, parameter, operator, navigation and collection
// operations, returning the statically known type where one is derivable.
func (c *compiler) compileColumnExpression(
	query, owner *symbols.Symbol,
	column string,
	node ast.Node,
	row *columnRow,
) (Expression, columnType, error) {
	switch expression := node.(type) {
	case *ast.FeatureReference:
		if variable := row.lookup(expression.Name); variable != nil {
			return Expression{
				operation: OperationVariable,
				target:    variable.name,
				origin:    symbols.NodeOrigin(owner.DocName, expression),
			}, columnType{element: variable.typeSymbol}, nil
		}
		return c.compileColumnReference(query, owner, column, expression)
	case *ast.LiteralString:
		return c.literalExpression(owner, node, LiteralString, expression.Value, "").expression,
			scalarType(semantics.PrimString), nil
	case *ast.LiteralInteger:
		return c.literalExpression(owner, node, LiteralInteger, expression.Value, "").expression,
			scalarType(semantics.PrimInteger), nil
	case *ast.LiteralReal:
		return c.literalExpression(owner, node, LiteralReal, expression.Value, "").expression,
			scalarType(semantics.PrimReal), nil
	case *ast.LiteralBool:
		return c.literalExpression(
				owner,
				node,
				LiteralBoolean,
				strconv.FormatBool(expression.Value),
				"",
			).expression,
			scalarType(semantics.PrimBoolean), nil
	case *ast.NullExpr:
		return c.literalExpression(owner, node, LiteralNull, "null", "").expression,
			columnType{}, nil
	case *ast.OperatorExpr:
		return c.compileColumnOperator(query, owner, column, expression, row)
	case *ast.FeatureChainExpr:
		return c.compileColumnChain(query, owner, column, expression, row)
	case *ast.InvocationExpr:
		if expression.Operand != nil {
			return c.compileCollection(query, owner, column, expression, row)
		}
		return c.compileCellInvocation(query, owner, expression, row)
	default:
		return Expression{}, columnType{}, &Error{
			Kind:   ErrorUnsupportedExpression,
			Query:  symbols.FQNOf(query),
			Target: column,
			Origin: symbols.NodeOrigin(owner.DocName, node),
		}
	}
}

// compileColumnReference resolves a feature reference to a query parameter or
// to a declared feature read as a row property by its name.
func (c *compiler) compileColumnReference(
	query, owner *symbols.Symbol,
	column string,
	expression *ast.FeatureReference,
) (Expression, columnType, error) {
	target, ok := c.resolver.ResolveQualified(owner.Scope, expression.Name)
	if !ok {
		return Expression{}, columnType{}, &Error{
			Kind:      ErrorUnknownColumnProperty,
			Query:     symbols.FQNOf(query),
			Target:    column,
			Parameter: expression.Name.Text(),
			Origin:    symbols.NodeOrigin(owner.DocName, expression),
		}
	}
	for _, param := range c.model.BehaviorParametersOf(query) {
		if !param.IsResult && c.parameterIncludes(param.Symbol, target) {
			return Expression{
				operation:    OperationParameter,
				target:       param.Symbol.Name,
				multiplicity: c.parameterMultiplicity(param.Symbol),
				origin:       symbols.NodeOrigin(owner.DocName, expression),
			}, c.staticType(param.Symbol), nil
		}
	}
	if enum := semantics.EnumerationOwning(target); enum != nil {
		// An enumeration literal is a value of its enumeration, not a property of the row.
		return Expression{
			operation:    OperationElement,
			target:       symbols.FQNOf(target),
			element:      target,
			multiplicity: Multiplicity{Lower: 1, Upper: 1, Known: true},
			origin:       symbols.NodeOrigin(owner.DocName, expression),
		}, columnType{element: enum}, nil
	}
	return Expression{
		operation:    OperationRowProperty,
		target:       target.Name,
		value:        declaringTypeFQN(target),
		multiplicity: c.featureMultiplicity(target),
		origin:       symbols.NodeOrigin(owner.DocName, expression),
	}, c.staticType(target), nil
}

// compileColumnChain compiles a feature chain — `stat.runs`, `'Monte
// Carlo'.runs`, `row.connectorEnd.type` — into a member path walked on each
// row at execution, or into navigations from the elements its head yields.
// A head resolving in scope keeps its declaring type; a parameter or
// unresolved head is row-relative.
func (c *compiler) compileColumnChain(
	query, owner *symbols.Symbol,
	column string,
	expression *ast.FeatureChainExpr,
	row *columnRow,
) (Expression, columnType, error) {
	head, members, ok := columnChainParts(expression)
	if !ok {
		return c.compileNavigationChain(query, owner, column, expression, row)
	}
	if variable := row.lookup(head); variable != nil {
		if variable.nested || isMetaclassSymbol(variable.typeSymbol) {
			return c.compileNavigationChain(query, owner, column, expression, row)
		}
		return c.compileRowChain(query, owner, column, expression, variable, members)
	}
	segments, declaring := c.chainHeadSegments(query, owner, head)
	for _, member := range members {
		for _, part := range member.Parts {
			segments = append(segments, part.Text)
		}
	}
	return Expression{
		operation:    OperationRowMember,
		target:       source.MemberPathOf(segments),
		value:        declaring,
		multiplicity: Multiplicity{},
		origin:       symbols.NodeOrigin(owner.DocName, expression),
	}, columnType{}, nil
}

// compileRowChain compiles a chain headed by the row parameter: one member is
// the row's property, more walk a member path from the row's type.
func (c *compiler) compileRowChain(query, owner *symbols.Symbol, column string, expression *ast.FeatureChainExpr, row *columnRow, members []*ast.QualifiedName) (Expression, columnType, error) {
	unsupported := &Error{
		Kind:   ErrorUnsupportedExpression,
		Query:  symbols.FQNOf(query),
		Target: column,
		Origin: symbols.NodeOrigin(owner.DocName, expression),
	}
	if len(members) == 0 {
		return Expression{}, columnType{}, unsupported
	}
	if len(members) == 1 && len(members[0].Parts) == 1 {
		if target, ok := c.model.LookupMember(row.typeSymbol, members[0].Parts[0].Text); ok {
			return Expression{
				operation:    OperationRowProperty,
				target:       target.Name,
				value:        declaringTypeFQN(target),
				multiplicity: c.featureMultiplicity(target),
				origin:       symbols.NodeOrigin(owner.DocName, expression),
			}, c.staticType(target), nil
		}
		return Expression{}, columnType{}, &Error{
			Kind:      ErrorUnknownColumnProperty,
			Query:     symbols.FQNOf(query),
			Target:    column,
			Parameter: members[0].Text(),
			Origin:    symbols.NodeOrigin(owner.DocName, expression),
		}
	}
	var segments []string
	for _, member := range members {
		for _, part := range member.Parts {
			segments = append(segments, part.Text)
		}
	}
	if len(segments) > 1 && row.typeSymbol.Kind == symbols.SymbolMetadataDef {
		return Expression{}, columnType{}, unsupported
	}
	return Expression{
		operation: OperationRowMember,
		target:    source.MemberPathOf(segments),
		value:     symbols.FQNOf(row.typeSymbol),
		origin:    symbols.NodeOrigin(owner.DocName, expression),
	}, columnType{}, nil
}

// chainHeadSegments starts a member path at the chain's head: a head resolving
// in scope to a feature that is no parameter of the query contributes its name
// and declaring type; a parameter or unresolved head its written parts.
func (c *compiler) chainHeadSegments(query, owner *symbols.Symbol, head *ast.QualifiedName) (segments []string, declaring string) {
	if target, ok := c.resolver.ResolveQualified(owner.Scope, head); ok && target != nil {
		parameter := false
		for _, param := range c.model.BehaviorParametersOf(query) {
			if !param.IsResult && c.parameterIncludes(param.Symbol, target) {
				parameter = true
				break
			}
		}
		if !parameter {
			return []string{target.Name}, declaringTypeFQN(target)
		}
	}
	for _, part := range head.Parts {
		segments = append(segments, part.Text)
	}
	return segments, ""
}

// columnChainParts flattens a feature chain into its head name and the
// ordered member names the chain walks; the head must be a name.
func columnChainParts(expression *ast.FeatureChainExpr) (*ast.QualifiedName, []*ast.QualifiedName, bool) {
	var members []*ast.QualifiedName
	node := ast.Node(expression)
	for {
		chain, ok := node.(*ast.FeatureChainExpr)
		if !ok {
			break
		}
		if chain.Member == nil || len(chain.Member.Parts) == 0 {
			return nil, nil, false
		}
		members = append(members, chain.Member)
		node = chain.Operand
	}
	head := ast.AsQualifiedName(node)
	if head == nil || len(head.Parts) == 0 {
		return nil, nil, false
	}
	for i, j := 0, len(members)-1; i < j; i, j = i+1, j-1 {
		members[i], members[j] = members[j], members[i]
	}
	return head, members, true
}

// declaringTypeFQN names the type declaring a feature, so execution reads it
// only from rows conforming to that type; empty for non-type owners.
func declaringTypeFQN(target *symbols.Symbol) string {
	scope := target.OwnerScope
	if scope == nil {
		return ""
	}
	owner := scope.Owner()
	if owner == nil || owner == target {
		return ""
	}
	switch owner.Kind {
	case symbols.SymbolPackage, symbols.SymbolNamespace, symbols.SymbolUnknown:
		return ""
	}
	return symbols.FQNOf(owner)
}

// staticType is the type a feature or parameter is declared with: its scalar
// kind when it has one, else the type of the elements it holds.
func (c *compiler) staticType(sym *symbols.Symbol) columnType {
	typeSymbol := c.parameterTypeSymbol(sym)
	if typeSymbol == nil {
		return columnType{}
	}
	if prim := c.model.PrimTypeOf(typeSymbol); prim != semantics.PrimUnknown {
		return scalarType(prim)
	}
	return columnType{element: typeSymbol}
}

func (c *compiler) compileColumnOperator(
	query, owner *symbols.Symbol,
	column string,
	expression *ast.OperatorExpr,
	row *columnRow,
) (Expression, columnType, error) {
	invalid := &Error{
		Kind:   ErrorColumnOperator,
		Query:  symbols.FQNOf(query),
		Target: column,
		Actual: expression.Operator.String(),
		Origin: symbols.NodeOrigin(owner.DocName, expression),
	}
	var arity int
	switch expression.Operator {
	case ast.OpAdd, ast.OpSub, ast.OpMul, ast.OpDiv, ast.OpNullCoalesce:
		arity = 2
	case ast.OpNeg, ast.OpPos:
		arity = 1
	case ast.OpEq, ast.OpNeq, ast.OpAnd, ast.OpConditionalAnd, ast.OpOr, ast.OpConditionalOr,
		ast.OpXor, ast.OpImplies, ast.OpNot, ast.OpIsType, ast.OpHasType, ast.OpAt:
		return c.compileLogicalOperator(query, owner, column, expression, row)
	default:
		return Expression{}, columnType{}, invalid
	}
	if len(expression.Operands) != arity {
		return Expression{}, columnType{}, invalid
	}
	arguments := make([]Argument, 0, arity)
	kinds := make([]semantics.PrimType, 0, arity)
	for _, operand := range expression.Operands {
		compiled, kind, err := c.compileColumnExpression(query, owner, column, operand, row)
		if err != nil {
			return Expression{}, columnType{}, err
		}
		arguments = append(arguments, Argument{Value: compiled})
		kinds = append(kinds, kind.prim)
	}
	result, err := c.validateColumnOperator(query, owner, column, expression, kinds)
	if err != nil {
		return Expression{}, columnType{}, err
	}
	return Expression{
		operation: OperationColumnOperator,
		value:     expression.Operator.String(),
		arguments: arguments,
		origin:    symbols.NodeOrigin(owner.DocName, expression),
	}, scalarType(result), nil
}

// validateColumnOperator rejects statically detectable operand type
// mismatches and derives the operator's result type where it is known.
func (c *compiler) validateColumnOperator(
	query, owner *symbols.Symbol,
	column string,
	expression *ast.OperatorExpr,
	kinds []semantics.PrimType,
) (semantics.PrimType, error) {
	mismatch := func() error {
		names := make([]string, len(kinds))
		for i, kind := range kinds {
			names[i] = primTypeName(kind)
		}
		actual := names[0]
		if len(names) == 2 {
			actual = names[0] + " and " + names[1]
		}
		return &Error{
			Kind:      ErrorColumnType,
			Query:     symbols.FQNOf(query),
			Target:    column,
			Parameter: expression.Operator.String(),
			Actual:    actual,
			Origin:    symbols.NodeOrigin(owner.DocName, expression),
		}
	}
	switch expression.Operator {
	case ast.OpNullCoalesce:
		if kinds[0] == kinds[1] {
			return kinds[0], nil
		}
		return semantics.PrimUnknown, nil
	case ast.OpNeg, ast.OpPos:
		if kinds[0] == semantics.PrimUnknown || staticNumeric(kinds[0]) {
			return kinds[0], nil
		}
		return semantics.PrimUnknown, mismatch()
	case ast.OpAdd:
		if kinds[0] == semantics.PrimString && kinds[1] == semantics.PrimString {
			return semantics.PrimString, nil
		}
		if kinds[0] == semantics.PrimString || kinds[1] == semantics.PrimString {
			if kinds[0] == semantics.PrimUnknown || kinds[1] == semantics.PrimUnknown {
				return semantics.PrimUnknown, nil
			}
			return semantics.PrimUnknown, mismatch()
		}
	}
	for _, kind := range kinds {
		if kind != semantics.PrimUnknown && !staticNumeric(kind) {
			return semantics.PrimUnknown, mismatch()
		}
	}
	result := semantics.PrimWiden(kinds[0], kinds[1])
	if expression.Operator == ast.OpDiv {
		return semantics.PrimWiden(result, semantics.PrimRational), nil
	}
	return result, nil
}

func staticNumeric(kind semantics.PrimType) bool {
	switch kind {
	case semantics.PrimInteger, semantics.PrimNatural, semantics.PrimReal,
		semantics.PrimRational, semantics.PrimNumber:
		return true
	default:
		return false
	}
}

func primTypeName(kind semantics.PrimType) string {
	if kind == semantics.PrimUnknown {
		return "unknown"
	}
	return kind.String()
}

// validateProject requires a nonempty projection and rejects duplicate
// column names across literal properties and computed columns.
func (c *compiler) validateProject(
	query, owner *symbols.Symbol,
	expression *ast.InvocationExpr,
	args []Argument,
) error {
	var properties, columns *Argument
	for i := range args {
		switch args[i].Name {
		case "properties":
			properties = &args[i]
		case "columns":
			columns = &args[i]
		}
	}
	if staticallyEmpty(properties) && staticallyEmpty(columns) {
		return &Error{
			Kind:   ErrorEmptyProjection,
			Query:  symbols.FQNOf(query),
			Origin: symbols.NodeOrigin(owner.DocName, expression),
		}
	}
	seen := make(map[string]bool)
	if properties != nil {
		for _, name := range staticStrings(properties.Value) {
			seen[name] = true
		}
	}
	if columns == nil {
		return nil
	}
	for _, column := range columns.Value.arguments {
		name := column.Value.target
		if seen[name] {
			return &Error{
				Kind:      ErrorDuplicateColumn,
				Query:     symbols.FQNOf(query),
				Parameter: name,
				Origin:    column.Value.origin,
			}
		}
		seen[name] = true
	}
	return nil
}

// staticallyEmpty reports whether a projection argument is provably empty:
// absent, an explicit null, or an empty sequence.
func staticallyEmpty(argument *Argument) bool {
	if argument == nil {
		return true
	}
	switch argument.Value.operation {
	case OperationLiteral:
		return argument.Value.literal == LiteralNull
	case OperationSequence:
		return len(argument.Value.arguments) == 0
	}
	return false
}

// staticStrings collects the literal strings of a planned properties value;
// parameter-driven elements contribute nothing.
func staticStrings(value Expression) []string {
	if value.operation == OperationSequence {
		var out []string
		for _, element := range value.arguments {
			out = append(out, staticStrings(element.Value)...)
		}
		return out
	}
	if text, ok := staticString(value); ok {
		return []string{text}
	}
	return nil
}

// staticString reads a planned string literal; false for any other value.
func staticString(value Expression) (string, bool) {
	if value.operation == OperationLiteral && value.literal == LiteralString {
		return source.StringValue(value.value), true
	}
	return "", false
}

// relatedColumnNameNode finds the name argument of a RelatedColumn invocation,
// positional or named; nil when it is absent.
func relatedColumnNameNode(invocation *ast.InvocationExpr) ast.Node {
	if len(invocation.Args) > 0 {
		return invocation.Args[0]
	}
	for _, arg := range invocation.NamedArgs {
		if arg.Name.Text() == "name" {
			return arg.Value
		}
	}
	return nil
}

// compileRelatedColumn compiles RelatedColumn(name, relationshipKind,
// direction, maxDepth, aggregate) into a planned related column named by its
// target, whose arguments are type-checked against the library signature.
func (c *compiler) compileRelatedColumn(
	query, owner *symbols.Symbol,
	params []Parameter,
	target *symbols.Symbol,
	invocation *ast.InvocationExpr,
	dependency func(string),
) (Expression, error) {
	name := ""
	if nameNode := relatedColumnNameNode(invocation); nameNode != nil {
		literal, err := c.columnName(query, owner, nameNode)
		if err != nil {
			return Expression{}, err
		}
		name = literal
	}
	targetParams, _, err := c.signature(target, ignoreDependency)
	if err != nil {
		return Expression{}, err
	}
	args, err := c.compileBuiltinArguments(
		query,
		owner,
		params,
		invocation,
		relatedColumnFQN,
		targetParams,
		dependency,
	)
	if err != nil {
		return Expression{}, err
	}
	arguments := make([]Argument, 0, len(args))
	for _, arg := range args {
		if arg.Name == "name" {
			continue
		}
		if arg.Name == "aggregate" {
			if aggregate, literal := staticString(arg.Value); literal && !RelatedAggregateSupported(aggregate) {
				return Expression{}, &Error{
					Kind:   ErrorColumnAggregate,
					Query:  symbols.FQNOf(query),
					Target: name,
					Actual: aggregate,
					Origin: arg.Value.origin,
				}
			}
		}
		arguments = append(arguments, arg)
	}
	return Expression{
		operation: OperationRelatedColumn,
		target:    name,
		arguments: arguments,
		origin:    symbols.NodeOrigin(owner.DocName, invocation),
	}, nil
}
