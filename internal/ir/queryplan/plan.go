// Package queryplan compiles native SysML document queries into immutable plans.
package queryplan

import (
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// Operation is one closed document-query planning operation.
type Operation string

const (
	OperationParameter     Operation = "parameter"
	OperationElement       Operation = "element"
	OperationLiteral       Operation = "literal"
	OperationSequence      Operation = "sequence"
	OperationInvoke        Operation = "invoke"
	OperationOwnedElements Operation = "owned-elements"
	OperationDescendants   Operation = "descendants"
	OperationAncestors     Operation = "ancestors"
	// OperationNamed resolves qualified names to the model elements they denote.
	OperationNamed Operation = "named"
	// OperationObjects enumerates the objects a session holds, by type.
	OperationObjects Operation = "objects"
	// OperationVerdicts checks the assertions about each source row's object.
	OperationVerdicts Operation = "verdicts"
	// OperationStates lists the active states of each source row's object.
	OperationStates Operation = "states"
	// OperationInState lists the session's objects whose machine is in a state.
	OperationInState Operation = "in-state"
	// OperationEvents reads the session's trace as time-ordered rows.
	OperationEvents          Operation = "events"
	OperationRelatedElements Operation = "related-elements"
	OperationWhereType       Operation = "where-type"
	OperationWhereMetadata   Operation = "where-metadata"
	OperationWhereName       Operation = "where-name"
	OperationWhereText       Operation = "where-text"
	OperationWhereFeature    Operation = "where-feature"
	OperationOrderBy         Operation = "order-by"
	OperationProject         Operation = "project"
	OperationColumn          Operation = "column"
	OperationRowProperty     Operation = "row-property"
	// OperationRowMember reads a feature reached through a member path nested
	// in the row element — a feature chain like `stat.runs`.
	OperationRowMember      Operation = "row-member"
	OperationColumnOperator Operation = "column-operator"
	// OperationRelatedColumn projects the elements a relationship reaches from each row.
	OperationRelatedColumn Operation = "related-column"
	// OperationWhereRelated keeps the source rows by whether a related element exists.
	OperationWhereRelated Operation = "where-related"
	// OperationExcept and OperationUnion are the ordered set operations over rows.
	OperationExcept Operation = "except"
	OperationUnion  Operation = "union"
	// OperationDiffer is the keyed value comparison of two projected row sets.
	OperationDiffer Operation = "differ"
	// OperationTree arranges rows as a containment tree, each with its depth.
	OperationTree Operation = "tree"
	// OperationVariable reads a cell's row parameter or the element a
	// collection body is bound to.
	OperationVariable Operation = "variable"
	// OperationNavigate reads one feature of each element its source yields.
	OperationNavigate Operation = "navigate"
	// OperationCollection applies a sequence function — `->size()`,
	// `->select {in e; …}` — to its source.
	OperationCollection Operation = "collection"
	// OperationLambda is the body a collection function evaluates once per
	// element, bound to the variable it names.
	OperationLambda Operation = "lambda"
)

// LiteralKind classifies a literal retained in a query plan.
type LiteralKind string

const (
	LiteralString   LiteralKind = "string"
	LiteralInteger  LiteralKind = "integer"
	LiteralRational LiteralKind = "rational"
	LiteralReal     LiteralKind = "real"
	LiteralBoolean  LiteralKind = "boolean"
	LiteralInfinity LiteralKind = "infinity"
	LiteralNull     LiteralKind = "null"
	// LiteralQuantity is a magnitude in a unit, `2.5 [s]`, folded at planning.
	LiteralQuantity LiteralKind = "quantity"
)

// Multiplicity is the effective cardinality of a query parameter or of the
// feature a column reads.
type Multiplicity struct {
	Lower         int64
	Upper         int64
	UpperInfinite bool
	Known         bool
}

// Admits reports whether a value count lies within a known multiplicity; an
// unknown multiplicity admits every count.
func (m Multiplicity) Admits(count int) bool {
	if !m.Known {
		return true
	}
	n := int64(count)
	return n >= m.Lower && (m.UpperInfinite || n <= m.Upper)
}

// String writes the multiplicity in notation form, `[lower..upper]`.
func (m Multiplicity) String() string {
	if !m.Known {
		return "unknown"
	}
	upper := strconv.FormatInt(m.Upper, 10)
	if m.UpperInfinite {
		upper = "*"
	}
	return "[" + strconv.FormatInt(m.Lower, 10) + ".." + upper + "]"
}

// Parameter is one typed query input or result. A defaulted input carries its
// compiled default and the query whose declaration supplied it.
type Parameter struct {
	Name         string
	Type         string
	Multiplicity Multiplicity
	HasDefault   bool
	Default      Expression
	DefaultQuery string
	Origin       symbols.Origin
}

func (p Parameter) clone() Parameter {
	p.Default = p.Default.clone()
	return p
}

// ArgumentTolerateUnevaluable is the Project argument naming the properties a translated query did not ask for
// by name: a feature of that name whose value cannot be evaluated leaves its cell empty.
const ArgumentTolerateUnevaluable = "tolerateUnevaluable"

// Argument is one normalized invocation argument.
type Argument struct {
	Name  string
	Named bool
	Value Expression
}

// Expression is one immutable node of a compiled query plan.
type Expression struct {
	operation    Operation
	target       string
	literal      LiteralKind
	value        string
	quantity     *semantics.Quantity
	element      *symbols.Symbol
	multiplicity Multiplicity
	arguments    []Argument
	origin       symbols.Origin
}

// Operation returns the operation this expression performs.
func (e Expression) Operation() Operation { return e.operation }

// Target returns the parameter or query definition named by the expression.
func (e Expression) Target() string { return e.target }

// Literal returns the kind and source value of a literal expression.
func (e Expression) Literal() (LiteralKind, string) { return e.literal, e.value }

// Quantity returns an independent copy of a quantity literal's folded value and
// whether the expression is one.
func (e Expression) Quantity() (semantics.Quantity, bool) {
	if e.literal != LiteralQuantity || e.quantity == nil {
		return semantics.Quantity{}, false
	}
	return e.quantity.Clone(), true
}

// Element returns the model element an element expression binds.
func (e Expression) Element() (*symbols.Symbol, bool) {
	return e.element, e.operation == OperationElement && e.element != nil
}

// Multiplicity returns the declared multiplicity of the feature or parameter
// a column expression reads, which bounds how many values a cell may hold.
func (e Expression) Multiplicity() Multiplicity { return e.multiplicity }

// Arguments returns an independent copy of the expression's arguments.
func (e Expression) Arguments() []Argument {
	out := make([]Argument, len(e.arguments))
	for i, arg := range e.arguments {
		out[i] = Argument{Name: arg.Name, Named: arg.Named, Value: arg.Value.clone()}
	}
	return out
}

// Origin returns the source expression that produced this plan node.
func (e Expression) Origin() symbols.Origin { return e.origin }

func (e Expression) clone() Expression {
	e.arguments = e.Arguments()
	return e
}

// Definition is one reusable query definition in a compiled program.
type Definition struct {
	name         string
	parameters   []Parameter
	result       Parameter
	expression   Expression
	dependencies []string
	origin       symbols.Origin
}

// Name returns the definition's fully qualified name.
func (d Definition) Name() string { return d.name }

// Parameters returns the definition's ordered effective inputs.
func (d Definition) Parameters() []Parameter {
	return cloneParameters(d.parameters)
}

func cloneParameters(parameters []Parameter) []Parameter {
	out := make([]Parameter, len(parameters))
	for i, parameter := range parameters {
		out[i] = parameter.clone()
	}
	return out
}

// Result returns the definition's typed result parameter.
func (d Definition) Result() Parameter { return d.result }

// Expression returns an independent copy of the compiled result expression.
func (d Definition) Expression() Expression { return d.expression.clone() }

// Dependencies returns the invoked query definitions in encounter order.
func (d Definition) Dependencies() []string {
	return append([]string(nil), d.dependencies...)
}

// Origin returns the definition's declaration location.
func (d Definition) Origin() symbols.Origin { return d.origin }

func (d Definition) clone() Definition {
	d.parameters = d.Parameters()
	d.expression = d.Expression()
	d.dependencies = d.Dependencies()
	return d
}

// Program is an immutable dependency-ordered query plan.
type Program struct {
	entry       string
	definitions []Definition
}

// Entry returns the fully qualified entry query name.
func (p *Program) Entry() string {
	if p == nil {
		return ""
	}
	return p.entry
}

// Definitions returns dependencies before their consumers, each exactly once.
func (p *Program) Definitions() []Definition {
	if p == nil {
		return nil
	}
	out := make([]Definition, len(p.definitions))
	for i, definition := range p.definitions {
		out[i] = definition.clone()
	}
	return out
}

// The aggregates a related column reduces its traversal to.
const (
	RelatedAggregateList  = "list"
	RelatedAggregateCount = "count"
	RelatedAggregateAny   = "any"
)

// RelatedAggregateSupported reports whether aggregate names a related-column aggregate.
func RelatedAggregateSupported(aggregate string) bool {
	switch aggregate {
	case RelatedAggregateList, RelatedAggregateCount, RelatedAggregateAny:
		return true
	}
	return false
}
