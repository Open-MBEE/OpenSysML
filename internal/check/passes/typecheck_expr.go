package passes

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// exprChecker types expressions against the stdlib scalar lattice and reports
// operand, binding, and invocation mismatches. Every rule is one-sided: a
// diagnostic is only produced when both the expected and the actual type are
// known, so partial type information never yields a false positive.
type exprChecker struct {
	resolver *resolve.Resolver
	model    *semantics.Model
	// lang is the document's language: KerML gives `[` no function to invoke.
	lang  source.Kind
	diags []diag.Diagnostic
	// chaining guards the type of a feature read through a chain against a
	// feature whose value names itself, directly or through another feature.
	chaining *valueChain
	// walkMembers checks the declarations an expression body owns, which are
	// members of the body's own scope (F64); bodiesChecked keeps one body from
	// being checked twice when its type is inferred more than once.
	walkMembers   func(*symbols.Scope, []ast.Node)
	bodiesChecked map[*ast.BodyExpr]bool
	// performed are the calls that are the values of action usages, which run
	// an action rather than evaluate a behavior (see performs).
	performed map[*ast.InvocationExpr]bool
	// bindings are the arguments bound to a non-conforming parameter, reported by
	// diagnostics() (w9c_argument_bindings.go); warned keeps one from being warned about twice.
	bindings []argumentBinding
	warned   map[ast.Node]bool
	// memo is what the silent checkers spawned from this one have typed, so a call read
	// again as an argument, a result or a held element is not retyped from its leaves.
	memo  *typings
	muted bool
}

// Codes of the expression typing rules.
const (
	codeBindingConnectorTypeConformance = "binding-connector-type-conformance"
	codeFeatureValueCount               = "feature-value-count"
	codeUniqueFeatureValues             = "unique-feature-values"
	codeSequenceIndex                   = "sequence-index"
	codeOperatorOperandType             = "operator-operand-type"
	codeComparisonConstant              = "comparison-constant"
	codeInvocationArgument              = "invocation-argument"
	codeConstructorArgument             = "constructor-argument"
	codeConstructorNoDuplicateFeature   = "constructor-expression-no-duplicate-feature-redefinition"
	codeConnectorEndIndex               = "connector-end-index"
	codeConditionBoolean                = "condition-boolean"
	codeIncommensurableBinding          = "incommensurable-binding"
	codeIncommensurableOperands         = "incommensurable-operands"
)

// errorCode reports an error under the code of the rule that found it.
func (ec *exprChecker) errorCode(code string, span source.Span, format string, args ...any) {
	ec.diags = append(ec.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message:  fmt.Sprintf(format, args...),
		Code:     code,
		Source:   "type",
	})
}

// warnCode reports a warning under the code of the rule that found it.
func (ec *exprChecker) warnCode(code string, span source.Span, format string, args ...any) {
	ec.diags = append(ec.diags, diag.Diagnostic{
		Severity: diag.SeverityWarning,
		Span:     span,
		Message:  fmt.Sprintf(format, args...),
		Code:     code,
		Source:   "type",
	})
}

// errorsSince reports whether an error was added after the first n diagnostics.
func (ec *exprChecker) errorsSince(n int) bool {
	for _, d := range ec.diags[n:] {
		if d.Severity == diag.SeverityError {
			return true
		}
	}
	return false
}

// CodeUnboundParameter advises of an invocation leaving a default-less input parameter
// unbound: well formed (KerML 1.0 §8.3.4.8.8), but the runtime refuses to evaluate it.
const CodeUnboundParameter = "unbound-parameter"

// checkDeclValue checks a feature's bound value (`attribute x : T = expr`)
// against the type and multiplicity the feature declares; an accept's trigger
// is checked by the body walk instead.
func (ec *exprChecker) checkDeclValue(scope *symbols.Scope, d featureDecl) {
	if d.value == nil || isTriggerValue(d.value) {
		return
	}
	if u, ok := d.node.(*ast.Usage); ok {
		ec.markPerformed(u.PerformedInvocation())
	}
	// The node's own body folds over the parameters of an invocation written as
	// its value (`action n = B(a = 1) { in b = 2; }`).
	var node *symbols.Symbol
	if body := scope.ChildFor(d.node); body != nil {
		node = body.Owner()
	}
	ec.checkBoundValue(scope, scope, d, d.value, node)
}

// checkPerform types the action a `perform` statement runs.
func (ec *exprChecker) checkPerform(scope *symbols.Scope, n *ast.PerformActionNode) {
	ec.markPerformed(n.PerformedInvocation())
	ec.infer(scope, n.ActionRef)
}

// markPerformed records inv, when not nil, as a call that runs an action.
func (ec *exprChecker) markPerformed(inv *ast.InvocationExpr) {
	if inv == nil {
		return
	}
	if ec.performed == nil {
		ec.performed = map[*ast.InvocationExpr]bool{}
	}
	ec.performed[inv] = true
}

// checkBoundValue checks a value against the type and multiplicity of the
// feature it is bound to. The value's names resolve in valueScope and the
// feature's declaration in declScope, which differ when the value is written by
// an assignment rather than declared on the feature. node is the feature's own
// symbol when the value is declared on it, or nil.
func (ec *exprChecker) checkBoundValue(valueScope, declScope *symbols.Scope, d featureDecl, value ast.Node, node *symbols.Symbol) {
	reported := len(ec.diags)
	want := ec.declaredPrimType(declScope, d.relationships)
	// The elements the lattice typed are its to judge; the rest are judged by
	// their static result types.
	latticeTyped := make(map[ast.Node]bool)
	holdsReal := ec.holdsReal(declScope, d, want)
	// A collection literal binds elementwise, so each element is checked
	// against the feature's type rather than the sequence as a whole.
	for _, element := range valueElements(value) {
		if holdsReal {
			ec.lintRoundedReal(element)
		}
		// A collection value binds the elements its body or collection produces. Inferring
		// the value checks and reports on them; their types are then read silently.
		if elements, collection := ec.model.CollectionElements(valueScope, element); collection {
			ec.infer(valueScope, element)
			silent := ec.silent()
			for _, produced := range elements {
				if produced.Node != nil {
					ec.checkScalarBinding(produced.Node, silent.infer(produced.Scope, produced.Node), want)
				}
			}
			continue
		}
		var got semantics.PrimType
		if inv, ok := element.(*ast.InvocationExpr); ok && node != nil {
			got = ec.inferNodeInvocation(valueScope, inv, node)
		} else {
			got = ec.infer(valueScope, element)
		}
		latticeTyped[element] = got != semantics.PrimUnknown
		ec.checkScalarBinding(element, got, want)
	}
	ec.checkValueConformance(valueScope, declScope, d, value, latticeTyped)
	ec.judgeFeatureValueBinding(valueScope, declScope, d, value)
	ec.checkValueDimension(valueScope, declScope, d, value)
	ec.checkValueCount(valueScope, declScope, d, value)
	// Uniqueness is judged last, as the run time judges it: a value refused for
	// its type, dimension or count is not also refused for repeating an element.
	if !ec.errorsSince(reported) {
		ec.checkValueUniqueness(valueScope, declScope, d, value, want)
	}
}

// checkScalarBinding reports a got-typed value that may not bind to a want-typed feature,
// where both are known.
func (ec *exprChecker) checkScalarBinding(value ast.Node, got, want semantics.PrimType) {
	if want == semantics.PrimUnknown || got == semantics.PrimUnknown {
		return
	}
	if !bindable(value, got, want) {
		ec.errorCode(codeBindingConnectorTypeConformance, value.Span(), "cannot bind %s value to a feature typed by %s", got, want)
	}
}

// bindable reports whether a got-typed value may bind to a want-typed feature: a literal's
// type is exact, a quotient's is Rational whatever it divides (a Real-typed feature may
// still hold an Integer), any other expression's only bounds its values.
func bindable(value ast.Node, got, want semantics.PrimType) bool {
	if semantics.PrimConforms(got, want) {
		return true
	}
	if spellsOneValue(value) || isQuotient(value) && semantics.PrimConforms(want, semantics.PrimInteger) {
		return false
	}
	return semantics.PrimConforms(want, got)
}

// isQuotient reports a division, signed or not, whose result is a Rational however
// whole (IntegerFunctions::'/').
func isQuotient(n ast.Node) bool {
	op, ok := n.(*ast.OperatorExpr)
	if !ok {
		return false
	}
	if op.Operator == ast.OpDiv && len(op.Operands) == 2 {
		return true
	}
	return (op.Operator == ast.OpNeg || op.Operator == ast.OpPos) &&
		len(op.Operands) == 1 && isQuotient(op.Operands[0])
}

// spellsOneValue reports whether an expression writes its value out: a literal, or a signed one.
func spellsOneValue(n ast.Node) bool {
	if isLiteral(n) {
		return true
	}
	op, ok := n.(*ast.OperatorExpr)
	return ok && (op.Operator == ast.OpNeg || op.Operator == ast.OpPos) &&
		len(op.Operands) == 1 && isLiteral(op.Operands[0])
}

// declaredPrimType returns the scalar type a usage is typed by, or PrimUnknown.
func (ec *exprChecker) declaredPrimType(scope *symbols.Scope, rels []*ast.Relationship) semantics.PrimType {
	for _, rel := range rels {
		if rel == nil || rel.Kind != ast.RelTyping || rel.Target == nil {
			continue
		}
		if sym := ec.resolveTarget(scope, rel.Target); sym != nil {
			if prim := ec.model.PrimTypeOf(sym); prim != semantics.PrimUnknown {
				return prim
			}
		}
	}
	return semantics.PrimUnknown
}

// resolveTarget resolves a relationship target node to its symbol, following
// an alias to the type it names.
func (ec *exprChecker) resolveTarget(scope *symbols.Scope, target ast.Node) *symbols.Symbol {
	if fr, ok := target.(*ast.FeatureReference); ok {
		target = fr.Name
	}
	qn, ok := target.(*ast.QualifiedName)
	if !ok {
		return nil
	}
	sym, ok := ec.resolver.ResolveQualified(scope, qn)
	if !ok || sym == nil {
		return nil
	}
	if sym.Kind == symbols.SymbolAlias {
		if resolved, ok := ec.resolver.ResolveAliasTarget(sym); ok && resolved != nil {
			return resolved
		}
	}
	return sym
}

// checkBoolean checks an expression used where a condition is required.
func (ec *exprChecker) checkBoolean(scope *symbols.Scope, n ast.Node, context string) {
	ec.checkCondition(scope, n, codeConditionBoolean, context+" must be Boolean, found %s", false)
}

// checkCondition is checkBoolean reporting under a rule's own code and message,
// whose one verb takes the type found. A condition naming an untyped feature is
// left to evaluation unless the rule requires a Boolean statically (mustType).
func (ec *exprChecker) checkCondition(scope *symbols.Scope, n ast.Node, code, format string, mustType bool) {
	if n == nil {
		return
	}
	if found, extent := ec.extentOperand(scope, n); extent {
		ec.errorCode(code, n.Span(), format, found)
		return
	}
	got := ec.infer(scope, n)
	if got == semantics.PrimBoolean {
		if mustType {
			// A conditional with two Boolean branches is still typed Anything.
			if c := ec.model.ExprConformsToLibrary(scope, n, semantics.FQNBoolean); c.Known && !c.Holds {
				ec.errorCode(code, n.Span(), format, c.Found)
			}
		}
		return
	}
	if got == semantics.PrimUnknown {
		ec.checkNonScalarCondition(scope, n, code, format, mustType)
		return
	}
	found := got.String()
	if got == semantics.PrimExpression {
		// A body is described by what it is, when the library says so.
		if c := ec.model.ExprConformsToLibrary(scope, n, semantics.FQNBoolean); c.Known && !c.Holds {
			found = c.Found
		}
	}
	ec.errorCode(code, n.Span(), format, found)
}

// checkNonScalarCondition reports a condition naming a feature typed by
// something no Boolean can come from: a part, an item, an enumeration — or
// one whose type is inherited, chained to or computed and is not Boolean: a
// redefined duration, a quantity.
func (ec *exprChecker) checkNonScalarCondition(scope *symbols.Scope, n ast.Node, code, format string, mustType bool) {
	typeSym := ec.valueTypeSymbol(scope, n)
	// A collection value is judged element by element by the model below.
	if _, collection := ec.model.CollectionResultTypes(scope, n); typeSym == nil && !collection && !ec.model.IsCollectionOperation(scope, n) {
		typeSym = ec.invocationResultTypeSymbol(scope, n)
	}
	if typeSym == nil {
		c := ec.model.ExprConformsToLibrary(scope, n, semantics.FQNBoolean)
		if c.Known && !c.Holds && (mustType || !c.Untyped) {
			ec.errorCode(code, n.Span(), format, c.Found)
		}
		return
	}
	if !ec.isDefinitelyNonBehavior(typeSym) ||
		ec.model.CouldHold(typeSym, semantics.PrimBoolean) {
		return
	}
	ec.errorCode(code, n.Span(), format, typeSym.Name)
}

// infer returns the scalar type of an expression, checking its operands on the
// way down. PrimUnknown means "not a scalar the checker models".
func (ec *exprChecker) infer(scope *symbols.Scope, n ast.Node) semantics.PrimType {
	switch e := n.(type) {
	case *ast.LiteralBool:
		return semantics.PrimBoolean
	case *ast.LiteralString:
		return semantics.PrimString
	case *ast.LiteralInteger:
		// The grammar has no negative literals (negation is a unary operator),
		// so an integer literal is always a Natural and conforms upward.
		return semantics.PrimNatural
	case *ast.LiteralReal:
		// A decimal literal denotes an exact ratio, so it conforms to Rational
		// as well as Real.
		return semantics.PrimRational
	case *ast.LiteralInfinity:
		// `*` is a Positive (KerML checkLiteralInfinitySpecialization), which the
		// lattice folds into Natural: it conforms to every numeric type and no other.
		return semantics.PrimNatural
	case *ast.FeatureReference:
		return ec.inferQualified(scope, e.Name)
	case *ast.QualifiedName:
		return ec.inferQualified(scope, e)
	case *ast.FeatureChainExpr:
		return ec.inferFeatureChain(scope, e)
	case *ast.OperatorExpr:
		return ec.inferOperator(scope, e)
	case *ast.InvocationExpr:
		return ec.inferInvocation(scope, e)
	case *ast.ConstructorExpr:
		// An instance has no scalar type; the arguments are checked in place.
		return ec.inferConstructor(scope, e)
	case *ast.SequenceExpr:
		// A sequence has no scalar type of its own; walking the elements keeps
		// errors inside them reported.
		for _, el := range e.Elements {
			ec.infer(scope, el)
		}
		return semantics.PrimUnknown
	case *ast.IndexExpr:
		return ec.inferIndex(scope, e)
	case *ast.CollectExpr:
		return ec.inferCollect(scope, e)
	case *ast.SelectExpr:
		return ec.inferSelect(scope, e)
	case *ast.BodyExpr:
		return ec.inferBody(scope, e)
	case *ast.CastExpr:
		ec.checkBoundOperators(scope, e.Multiplicity)
	}
	return semantics.PrimUnknown
}

// inferIndex types `seq#(i)`, the sequence index, and `n [unit]`, the quantity
// expression the notation shares its node with — the bracket the expression was
// written with says which of the two it is.
func (ec *exprChecker) inferIndex(scope *symbols.Scope, e *ast.IndexExpr) semantics.PrimType {
	if e.Bracket {
		// The unit is a measurement reference, not a scalar; the magnitude and the
		// operators inside the unit are expressions of their own and are checked.
		ec.infer(scope, e.Operand)
		if e.Index != nil {
			ec.infer(scope, e.Index)
		}
		ec.checkBracket(scope, e)
		return semantics.PrimUnknown
	}

	// `SequenceFunctions::'#'` declares `in index: Positive[1]`, so a Real, a
	// Boolean or a String names no position. Whether a whole number names one is
	// known from the value, so an Integer index is checked at evaluation.
	index := ec.infer(scope, e.Index)
	if !semantics.PrimConforms(index, semantics.PrimInteger) && e.Index != nil {
		ec.errorCode(codeSequenceIndex, e.Index.Span(), "sequence index must be an Integer, found %s", index)
	}

	// The index of a sequence of one scalar type is a value of that type, which
	// is what makes `(1, 2, 3)#(2) + 1` checkable. Typing the elements here is
	// what walks them, so they are not inferred a second time below.
	var elem semantics.PrimType
	if seq, isSeq := e.Operand.(*ast.SequenceExpr); isSeq {
		elem = ec.commonElementType(scope, seq.Elements)
	} else {
		elem = ec.infer(scope, e.Operand)
	}

	// A literal index names a position at check time, so an index the operand
	// cannot have is an error before the model is ever run: index 0 for a
	// notation counting from 1, and any index beyond a sequence written out.
	if lit, ok := e.Index.(*ast.LiteralInteger); ok {
		if written, err := strconv.ParseInt(lit.Value, 10, 64); err == nil {
			length, known := writtenLength(e.Operand)
			switch {
			case written == 0:
				ec.errorCode(codeSequenceIndex, lit.Span(), "sequence index counts from 1, found 0")
			case known && written > length:
				ec.errorCode(codeSequenceIndex, lit.Span(), "sequence index %d is outside 1..%d", written, length)
			}
		}
	}

	return elem
}

// writtenLength answers how many elements an operand written out holds, and
// whether that is knowable at all: a literal is one, `null` is none, and a KerML
// sequence is flat, so a written element contributes its own count while a name
// or a call may be a collection whose length only the values know.
func writtenLength(operand ast.Node) (int64, bool) {
	if isLiteral(operand) {
		return 1, true
	}
	switch n := operand.(type) {
	case *ast.NullExpr:
		return 0, true
	case *ast.SequenceExpr:
		total := int64(0)
		for _, el := range n.Elements {
			length, known := writtenLength(el)
			if !known {
				return 0, false
			}
			total += length
		}
		return total, true
	}
	return 0, false
}

// isLiteral reports whether an expression is a scalar literal, whose exact type is written out.
func isLiteral(n ast.Node) bool {
	switch n.(type) {
	case *ast.LiteralInteger, *ast.LiteralReal, *ast.LiteralString, *ast.LiteralBool, *ast.LiteralInfinity:
		return true
	default:
		return false
	}
}

// commonElementType returns the scalar type every element of a sequence
// expression conforms to, or PrimUnknown where they have none in common or any
// one of them has no known type: PrimConforms holds of PrimUnknown either way
// round, so it decides conformance but cannot merge types.
func (ec *exprChecker) commonElementType(scope *symbols.Scope, elements []ast.Node) semantics.PrimType {
	common := semantics.PrimUnknown
	unknown := false
	for i, el := range elements {
		elem := ec.infer(scope, el)
		if elem == semantics.PrimUnknown {
			// Every element is still typed, so an error inside one is reported.
			unknown = true
			continue
		}
		if i == 0 || common == semantics.PrimUnknown {
			common = elem
			continue
		}
		switch {
		case elem == common:
		case semantics.PrimConforms(elem, common):
		case semantics.PrimConforms(common, elem):
			common = elem
		default:
			unknown = true
		}
	}
	if unknown {
		return semantics.PrimUnknown
	}
	return common
}

// inferCollect types `operand.{in x; ...}`, the collect notation: a sequence of
// the body's results, which is no scalar of its own. Its purpose here is to
// check the body, in the scope its parameters are declared in.
func (ec *exprChecker) inferCollect(scope *symbols.Scope, e *ast.CollectExpr) semantics.PrimType {
	ec.infer(scope, e.Operand)
	ec.infer(scope, e.Body)
	return semantics.PrimUnknown
}

// inferSelect types `operand.?{in x; ...}`, the select notation. The library
// declares the selector's result `Boolean[1]`, so a body that answers something
// else is reported here rather than only where the model is run.
func (ec *exprChecker) inferSelect(scope *symbols.Scope, e *ast.SelectExpr) semantics.PrimType {
	ec.infer(scope, e.Operand)
	if body, ok := e.Body.(*ast.BodyExpr); ok && body.Result != nil {
		ec.checkBodyMembers(scope, body)
		ec.checkBoolean(ec.bodyScope(scope, body), body.Result, "select predicate")
		return semantics.PrimUnknown
	}
	ec.infer(scope, e.Body)
	return semantics.PrimUnknown
}

// inferBody checks a body's members and result (in its parameters' scope); the
// body's value is the expression itself, not that result.
func (ec *exprChecker) inferBody(scope *symbols.Scope, e *ast.BodyExpr) semantics.PrimType {
	inner := ec.bodyScope(scope, e)
	ec.checkBodyMembers(scope, e)
	for i := range e.Params {
		ec.infer(scope, e.Params[i].Value)
	}
	if e.Result != nil {
		ec.infer(inner, e.Result)
	}
	return semantics.PrimExpression
}

// bodyScope returns the scope a body expression's result is written in: its
// parameters are declarations of that scope, the same one the resolver and the
// runtime read the body's names in.
func (ec *exprChecker) bodyScope(scope *symbols.Scope, body *ast.BodyExpr) *symbols.Scope {
	if scope == nil {
		return nil
	}
	return symbols.BodyExprScope(scope, body)
}

// checkBodyMembers types the declarations an expression body owns — its
// parameters' bounds and its members — once per body, in the scope they are members of.
func (ec *exprChecker) checkBodyMembers(scope *symbols.Scope, body *ast.BodyExpr) {
	if body == nil || (len(body.Params) == 0 && len(body.Members) == 0) {
		return
	}
	if ec.bodiesChecked == nil {
		ec.bodiesChecked = make(map[*ast.BodyExpr]bool)
	} else if ec.bodiesChecked[body] {
		return
	}
	ec.bodiesChecked[body] = true
	inner := ec.bodyScope(scope, body)
	for i := range body.Params {
		ec.checkBoundOperators(inner, body.Params[i].Multiplicity)
	}
	if ec.walkMembers != nil {
		ec.walkMembers(inner, body.Members)
	}
}

// inferQualified types a name as the scalar type it resolves to, or as the
// effective type of the feature it names (declared, redefined, or read from its value).
func (ec *exprChecker) inferQualified(scope *symbols.Scope, qn *ast.QualifiedName) semantics.PrimType {
	if qn == nil {
		return semantics.PrimUnknown
	}
	sym, ok := ec.resolver.ResolveQualified(scope, qn)
	if !ok || sym == nil {
		return semantics.PrimUnknown
	}
	return ec.featurePrimType(sym)
}

// inferFeatureChain types a feature chain (`c.a`) as the feature its last
// segment names. The segments of a chain are members of the preceding segment
// rather than of the enclosing scope (SysML 7.6.6), which is how a calc usage's
// `out` feature — inherited from the calc it is typed by — is reached.
func (ec *exprChecker) inferFeatureChain(scope *symbols.Scope, e *ast.FeatureChainExpr) semantics.PrimType {
	// A head that is itself an expression — a constructor, an invocation, a cast,
	// a collect — is checked where it is written; a named head resolves with the chain.
	switch head := chainHead(e).(type) {
	case *ast.ConstructorExpr:
		ec.inferConstructor(scope, head)
	case *ast.InvocationExpr:
		ec.inferNodeInvocation(scope, head, nil)
	case *ast.FeatureReference, *ast.QualifiedName, nil:
	default:
		ec.infer(scope, head)
	}
	sym, ok := ec.resolver.ResolveTarget(scope, e)
	if !ok || sym == nil {
		// An unresolved chain is reported by the name-resolution tier; typing it
		// again here would double-report it.
		return semantics.PrimUnknown
	}
	return ec.featurePrimType(sym)
}

// chainHead returns the operand below every nested `.member` of a chain.
func chainHead(e *ast.FeatureChainExpr) ast.Node {
	head := e.Operand
	for {
		inner, ok := head.(*ast.FeatureChainExpr)
		if !ok {
			return head
		}
		head = inner.Operand
	}
}

// featurePrimType returns the scalar type sym declares, else that of its value
// (`out a = n + 1`), else that of the features it redefines or subsets (`attribute :>> u;`).
func (ec *exprChecker) featurePrimType(sym *symbols.Symbol) semantics.PrimType {
	if alias, ok := ec.resolver.ResolveAliasTarget(sym); ok {
		sym = alias
	}
	if prim := ec.model.PrimTypeOf(sym); prim != semantics.PrimUnknown {
		return prim
	}
	if !sym.IsFeature() {
		return semantics.PrimUnknown
	}
	if prim, ok := ec.typings().values[sym]; ok {
		return prim
	}
	if ec.chaining == nil {
		ec.chaining = &valueChain{depths: make(map[*symbols.Symbol]int)}
	}
	if !ec.chaining.enter(sym) {
		return semantics.PrimUnknown
	}
	// A call is selected among actions only once its action usage is checked (markPerformed).
	if u, ok := sym.Decl.(*ast.Usage); ok {
		if inv := u.PerformedInvocation(); inv != nil && !ec.performed[inv] {
			ec.chaining.distrust(1)
		}
	}
	prim := ec.valuePrimType(sym)
	if ec.chaining.leave(sym) {
		ec.typings().values[sym] = prim
	}
	return prim
}

// valuePrimType is the scalar type of sym's value, else of the features it redefines or subsets.
func (ec *exprChecker) valuePrimType(sym *symbols.Symbol) semantics.PrimType {
	if value := typingValue(sym); value != nil {
		// The value is checked in its declaring scope; this only reads its type,
		// so no diagnostic is raised once per reader.
		if prim := ec.silent().infer(sym.OwnerScope, value); prim != semantics.PrimUnknown {
			return prim
		}
	}
	for _, super := range ec.model.DirectSupertypes(sym) {
		if !super.IsFeature() {
			continue
		}
		if prim := ec.featurePrimType(super); prim != semantics.PrimUnknown {
			return prim
		}
	}
	return semantics.PrimUnknown
}

// valueChain is the features whose types are being read from their values, outermost first.
type valueChain struct {
	depths map[*symbols.Symbol]int
	// provisional holds, for the feature at each depth, whether its type is not to be kept.
	provisional []bool
}

// reading reports whether a feature's type is being read from its value.
func (c *valueChain) reading() bool {
	return c != nil && len(c.depths) > 0
}

// enter adds sym to the chain, or reports false when the chain already holds it: the types
// of sym and of the features read under it then depend on where the cycle was entered.
func (c *valueChain) enter(sym *symbols.Symbol) bool {
	if depth, held := c.depths[sym]; held {
		c.distrust(depth)
		return false
	}
	c.provisional = append(c.provisional, false)
	c.depths[sym] = len(c.provisional)
	return true
}

// distrust marks the type of every feature being read at depth or deeper as not to be kept.
func (c *valueChain) distrust(depth int) {
	for i := depth - 1; i < len(c.provisional); i++ {
		c.provisional[i] = true
	}
}

// leave removes sym, the innermost feature, and reports whether its type is to be kept.
func (c *valueChain) leave(sym *symbols.Symbol) bool {
	last := len(c.provisional) - 1
	keep := !c.provisional[last]
	c.provisional = c.provisional[:last]
	delete(c.depths, sym)
	return keep
}

// typingValue is the value that types a usage declaring no type of its own (KerML §8.3.3.3
// checkFeatureValuationSpecialization): a non-default one beside no generalization; a
// `default =` only falls back where nothing overrides it, so it fixes no type.
func typingValue(sym *symbols.Symbol) ast.Node {
	u, ok := sym.Decl.(*ast.Usage)
	if !ok || u.Value == nil || u.ValueIsDefault || sym.OwnerScope == nil {
		return nil
	}
	for _, rel := range u.Relationships {
		if rel != nil && semantics.UsageGeneralization(u.Kind, rel.Kind) {
			return nil
		}
	}
	return u.Value
}

// inferOperator types an operator expression, checking its operands, then judges the
// binding of each to the parameter of the function the operator names.
func (ec *exprChecker) inferOperator(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	prim := ec.operatorType(scope, e)
	ec.judgeOperatorBindings(scope, e)
	return prim
}

func (ec *exprChecker) operatorType(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	ec.checkDimensions(scope, e)
	ec.lintUnitPrecedence(scope, e)
	switch e.Operator {
	case ast.OpNot:
		return ec.checkUnaryBoolean(scope, e)
	case ast.OpNeg, ast.OpPos:
		return ec.checkUnaryNumeric(scope, e)
	case ast.OpAnd, ast.OpConditionalAnd, ast.OpOr, ast.OpConditionalOr, ast.OpXor, ast.OpImplies:
		return ec.checkBinaryBoolean(scope, e)
	case ast.OpAdd:
		return ec.checkAddition(scope, e)
	case ast.OpSub, ast.OpMul, ast.OpMod, ast.OpPow:
		return ec.checkArithmetic(scope, e, semantics.PrimWiden)
	case ast.OpDiv:
		return ec.checkArithmetic(scope, e, divisionResult)
	case ast.OpLt, ast.OpGt, ast.OpLe, ast.OpGe:
		return ec.checkComparison(scope, e)
	case ast.OpEq, ast.OpNeq:
		return ec.checkEquality(scope, e)
	case ast.OpConditional:
		return ec.checkConditional(scope, e)
	case ast.OpAs:
		ec.checkCast(scope, e)
	}
	// Operators outside the scalar lattice (casts, classification, ranges,
	// indexing): still walk operands so nested errors surface.
	for _, operand := range e.Operands {
		ec.infer(scope, operand)
	}
	return semantics.PrimUnknown
}

// checkCast warns of `x as T` when no type of x and T specialize one another
// (KerML validateOperatorExpressionCastConformance).
func (ec *exprChecker) checkCast(scope *symbols.Scope, e *ast.OperatorExpr) {
	if ec.model == nil || e.TypeRef == nil || len(e.TypeRef.Parts) == 0 {
		return
	}
	if c := ec.model.CastConformance(scope, e); c.Known && !c.Holds {
		ec.warnCode(codeCastConformance, e.Span(), msgCastConformance, c.Found, e.TypeRef.Parts[len(e.TypeRef.Parts)-1].Text)
	}
}

// checkBracket judges `x [u]`: a misspelt index in KerML (validateOperatorExpressionBracketOperator),
// a quantity whose unit u is a measurement reference in SysML (validateOperatorExpressionQuantity).
func (ec *exprChecker) checkBracket(scope *symbols.Scope, e *ast.IndexExpr) {
	if ec.lang == source.KindKerML {
		ec.warnCode(codeBracketOperator, e.Span(), msgBracketOperator)
		return
	}
	if ec.model == nil || e.Index == nil {
		return
	}
	if c := ec.model.UnitOperandConformance(scope, e.Index); c.Known && !c.Holds {
		ec.warnCode(codeQuantityUnit, e.Index.Span(), msgQuantityUnit, c.Found)
	}
}

func (ec *exprChecker) checkUnaryBoolean(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	if len(e.Operands) != 1 {
		return semantics.PrimUnknown
	}
	got := ec.infer(scope, e.Operands[0])
	if got != semantics.PrimUnknown && got != semantics.PrimBoolean {
		ec.errorCode(codeOperatorOperandType, e.Span(), "operator 'not' requires a Boolean operand, found %s", got)
	} else if found, mismatch := ec.nonBooleanOperand(scope, e.Operands[0], got); mismatch {
		ec.errorCode(codeOperatorOperandType, e.Span(), "operator 'not' requires a Boolean operand, found %s", found)
	}
	return semantics.PrimBoolean
}

// nonBooleanOperand judges an operand outside the scalar lattice by the
// conformance query: a body, a collection, a feature typed by no Boolean.
func (ec *exprChecker) nonBooleanOperand(scope *symbols.Scope, operand ast.Node, got semantics.PrimType) (string, bool) {
	if got != semantics.PrimUnknown || ec.model == nil {
		return "", false
	}
	if found, extent := ec.extentOperand(scope, operand); extent {
		return found, true
	}
	c := ec.model.ExprConformsToLibrary(scope, operand, semantics.FQNBoolean)
	if !c.Known || c.Holds || c.Untyped {
		return "", false
	}
	return c.Found, true
}

// extentOperand describes an extent standing where one Boolean is wanted: a sequence of
// instances (KerML 1.0 §7.4.9.2), never that Boolean, however its type conforms.
func (ec *exprChecker) extentOperand(scope *symbols.Scope, n ast.Node) (string, bool) {
	if ec.model == nil {
		return "", false
	}
	typ := ec.model.ExtentType(scope, n)
	if typ == nil {
		return "", false
	}
	return fmt.Sprintf("the extent of %s, a sequence", typ.Name), true
}

func (ec *exprChecker) checkUnaryNumeric(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	if len(e.Operands) != 1 {
		return semantics.PrimUnknown
	}
	got := ec.infer(scope, e.Operands[0])
	if got == semantics.PrimUnknown {
		return semantics.PrimUnknown
	}
	if !got.IsNumeric() {
		ec.errorCode(codeOperatorOperandType, e.Span(), "operator '%s' requires a numeric operand, found %s", e.Operator, got)
		return semantics.PrimUnknown
	}
	if e.Operator == ast.OpNeg {
		// Negation leaves the naturals.
		return semantics.PrimWiden(got, semantics.PrimInteger)
	}
	return got
}

func (ec *exprChecker) checkBinaryBoolean(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	lhs, rhs, ok := ec.operands(scope, e)
	if !ok {
		return semantics.PrimBoolean
	}
	for _, got := range []semantics.PrimType{lhs, rhs} {
		if got != semantics.PrimUnknown && got != semantics.PrimBoolean {
			ec.errorCode(codeOperatorOperandType, e.Span(), "operator '%s' requires Boolean operands, found %s and %s", e.Operator, lhs, rhs)
			return semantics.PrimBoolean
		}
	}
	for i, got := range []semantics.PrimType{lhs, rhs} {
		if found, mismatch := ec.nonBooleanOperand(scope, e.Operands[i], got); mismatch {
			ec.errorCode(codeOperatorOperandType, e.Span(), "operator '%s' requires Boolean operands, found %s", e.Operator, found)
			break
		}
	}
	return semantics.PrimBoolean
}

// checkAddition allows the numeric tower plus String concatenation, which the
// stdlib defines as StringFunctions::'+'.
func (ec *exprChecker) checkAddition(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	lhs, rhs, ok := ec.operands(scope, e)
	if !ok {
		return semantics.PrimUnknown
	}
	if lhs == semantics.PrimUnknown || rhs == semantics.PrimUnknown {
		return semantics.PrimUnknown
	}
	if lhs == semantics.PrimString && rhs == semantics.PrimString {
		return semantics.PrimString
	}
	if lhs.IsNumeric() && rhs.IsNumeric() {
		return semantics.PrimWiden(lhs, rhs)
	}
	ec.errorCode(codeOperatorOperandType, e.Span(), "operator '+' is not defined for %s and %s", lhs, rhs)
	return semantics.PrimUnknown
}

// divisionResult types a whole-number quotient as Rational, as the reference
// evaluates it (see docs/project/omg-issues.md); wider types divide within themselves.
func divisionResult(lhs, rhs semantics.PrimType) semantics.PrimType {
	switch widened := semantics.PrimWiden(lhs, rhs); widened {
	case semantics.PrimNatural, semantics.PrimInteger:
		return semantics.PrimRational
	default:
		return widened
	}
}

// checkArithmetic requires numeric operands and types the result with the
// operator's own result rule.
func (ec *exprChecker) checkArithmetic(
	scope *symbols.Scope,
	e *ast.OperatorExpr,
	result func(lhs, rhs semantics.PrimType) semantics.PrimType,
) semantics.PrimType {
	lhs, rhs, ok := ec.operands(scope, e)
	if !ok {
		return semantics.PrimUnknown
	}
	if lhs == semantics.PrimUnknown || rhs == semantics.PrimUnknown {
		return semantics.PrimUnknown
	}
	if !lhs.IsNumeric() || !rhs.IsNumeric() {
		ec.errorCode(codeOperatorOperandType, e.Span(), "operator '%s' requires numeric operands, found %s and %s", e.Operator, lhs, rhs)
		return semantics.PrimUnknown
	}
	return result(lhs, rhs)
}

func (ec *exprChecker) checkComparison(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	lhs, rhs, ok := ec.operands(scope, e)
	if !ok {
		return semantics.PrimBoolean
	}
	if lhs == semantics.PrimUnknown || rhs == semantics.PrimUnknown {
		return semantics.PrimBoolean
	}
	bothNumeric := lhs.IsNumeric() && rhs.IsNumeric()
	bothString := lhs == semantics.PrimString && rhs == semantics.PrimString
	if !bothNumeric && !bothString {
		ec.errorCode(codeOperatorOperandType, e.Span(), "operator '%s' is not defined for %s and %s", e.Operator, lhs, rhs)
	}
	return semantics.PrimBoolean
}

// checkEquality warns rather than errors: the stdlib declares '==' over
// Anything, so comparing disjoint scalars is legal but almost always a mistake.
func (ec *exprChecker) checkEquality(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	lhs, rhs, ok := ec.operands(scope, e)
	if !ok {
		return semantics.PrimBoolean
	}
	if lhs == semantics.PrimUnknown || rhs == semantics.PrimUnknown {
		return semantics.PrimBoolean
	}
	if !semantics.PrimConforms(lhs, rhs) && !semantics.PrimConforms(rhs, lhs) {
		result := "false"
		if e.Operator == ast.OpNeq {
			result = "true"
		}
		ec.warnCode(codeComparisonConstant, e.Span(), "comparing %s with %s is always %s", lhs, rhs, result)
	}
	return semantics.PrimBoolean
}

func (ec *exprChecker) checkConditional(scope *symbols.Scope, e *ast.OperatorExpr) semantics.PrimType {
	if len(e.Operands) != 3 {
		return semantics.PrimUnknown
	}
	ec.checkBoolean(scope, e.Operands[0], "condition of 'if'")
	thenType := ec.infer(scope, e.Operands[1])
	elseType := ec.infer(scope, e.Operands[2])
	if thenType == elseType {
		return thenType
	}
	return semantics.PrimWiden(thenType, elseType)
}

func (ec *exprChecker) operands(scope *symbols.Scope, e *ast.OperatorExpr) (semantics.PrimType, semantics.PrimType, bool) {
	if len(e.Operands) != 2 {
		return semantics.PrimUnknown, semantics.PrimUnknown, false
	}
	return ec.infer(scope, e.Operands[0]), ec.infer(scope, e.Operands[1]), true
}

// inferInvocation checks a call's arguments against the `in` parameters of the declaration
// SelectInvocation chose and types it by its result; a receiver `x->f(a)` is the first argument.
func (ec *exprChecker) inferInvocation(scope *symbols.Scope, e *ast.InvocationExpr) semantics.PrimType {
	key := typingKey{scope, e}
	memo := &ec.typings().prims
	if prim, ok := memo.lookup(ec, key); ok {
		return prim
	}
	keep := memo.begin(ec, key)
	prim := ec.inferNodeInvocation(scope, e, nil)
	memo.end(key, prim, keep)
	return prim
}

// inferNodeInvocation is inferInvocation for an invocation performed by node (nil for a bare
// call).
func (ec *exprChecker) inferNodeInvocation(scope *symbols.Scope, e *ast.InvocationExpr, node *symbols.Symbol) semantics.PrimType {
	args := semantics.InvocationArgs(e)
	// Typed once, for selecting the overload, so nested errors report once.
	argTypes := ec.argumentTypes(scope, e)
	if chain := semantics.ChainCallee(e); chain != nil {
		return ec.inferChainInvocation(scope, e, chain, args, node)
	}
	if e.Type == nil {
		for _, arg := range e.NamedArgs {
			ec.infer(scope, arg.Value)
		}
		return semantics.PrimUnknown
	}
	performs := ec.performs(e)
	sel := ec.selectInvocation(scope, e, argTypes, performs)
	if !sel.Resolved() {
		return semantics.PrimUnknown
	}
	if sel.Ambiguous {
		// A tie the argument types leave open is settled by the values at run time, so it
		// advises; one between incomparable candidates is the model's to break.
		d := diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     e.Type.Span(),
			Message: fmt.Sprintf("call of %s is ambiguous between %s",
				e.Type.Parts[len(e.Type.Parts)-1].Text, candidateNames(sel.Tied)),
			Code:   "invocation-ambiguous",
			Source: "type",
		}
		if sel.Undetermined {
			d.Severity = diag.SeverityWarning
			d.Message = fmt.Sprintf("call of %s is undetermined between %s: the argument types do not select one",
				e.Type.Parts[len(e.Type.Parts)-1].Text, candidateNames(sel.Tied))
		}
		ec.diags = append(ec.diags, d)
		return semantics.PrimUnknown
	}
	// With no candidate the arguments fit, the first is checked as before and
	// the diagnostic names the rest.
	var considered []*symbols.Symbol
	sym := sel.Called()
	if sel.Selected == nil {
		considered = sel.Candidates
	}
	if !ec.isInvocationBehavior(sym, map[*symbols.Symbol]bool{}) {
		if ec.isDefinitelyNonBehavior(sym) {
			ec.diags = append(ec.diags, diag.Diagnostic{
				Severity: diag.SeverityError,
				Span:     e.Type.Span(),
				Message:  "Must invoke a behavior or a behavioral feature",
				Code:     "invocation-not-behavior",
				Source:   "type",
			})
		}
		return semantics.PrimUnknown
	}
	// A performed call runs its behavior, so it must name an action (SysML v2
	// §8.3.16.7 validatePerformActionUsage), as the runtime requires.
	if performs == semantics.PerformsAction && !ec.model.Performable(performs, sym) {
		ec.diags = append(ec.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     e.Type.Span(),
			Message:  msgReferenceAction,
			Code:     codeUsageReferenceKind,
			Source:   "type",
		})
		return semantics.PrimUnknown
	}
	if isInvocationBehaviorKind(sym.Kind) && !isBehaviorKind(sym.Kind) {
		return semantics.PrimUnknown
	}
	// The result is typed by the declaration whether or not its input signature
	// can be determined; only the arguments go unchecked when it cannot.
	if params, ok := ec.effectiveInParameters(sym, node); ok {
		ec.checkArguments(scope, invocation{e, sym, args, params}, considered)
	}
	if considered != nil {
		return semantics.PrimUnknown
	}
	return ec.model.PrimTypeOf(ec.model.ResultParameterOf(sym))
}

// inferChainInvocation is inferNodeInvocation for `x.f(a)`: the chain names the
// calc feature applied, whose effective inputs the arguments bind.
func (ec *exprChecker) inferChainInvocation(scope *symbols.Scope, e *ast.InvocationExpr, chain *ast.FeatureChainExpr, args []ast.Node, node *symbols.Symbol) semantics.PrimType {
	ec.infer(scope, chain)
	sym, ok := ec.resolver.ResolveTarget(scope, chain)
	if !ok || sym == nil {
		return semantics.PrimUnknown
	}
	if !ec.isInvocationBehavior(sym, map[*symbols.Symbol]bool{}) {
		if ec.isDefinitelyNonBehavior(sym) {
			ec.diags = append(ec.diags, diag.Diagnostic{
				Severity: diag.SeverityError,
				Span:     chain.Span(),
				Message:  "Must invoke a behavior or a behavioral feature",
				Code:     "invocation-not-behavior",
				Source:   "type",
			})
		}
		return semantics.PrimUnknown
	}
	if isInvocationBehaviorKind(sym.Kind) && !isBehaviorKind(sym.Kind) {
		return semantics.PrimUnknown
	}
	if params, ok := ec.effectiveInParameters(sym, node); ok {
		ec.checkArguments(scope, invocation{e, sym, args, params}, nil)
	}
	return ec.model.PrimTypeOf(ec.model.ResultParameterOf(sym))
}

// reporter reports a finding about an invocation's arguments.
type reporter func(span source.Span, format string, args ...any)

// listing is report with considered (the other declarations a call could name) on each finding.
func listing(report reporter, considered []*symbols.Symbol) reporter {
	if len(considered) < 2 {
		return report
	}
	suffix := " (candidates: " + candidateNames(considered) + ")"
	return func(span source.Span, format string, args ...any) {
		report(span, "%s"+suffix, fmt.Sprintf(format, args...))
	}
}

// msgInvocationParameterRedefinition opens the report of an argument that binds no `in`
// parameter of the invoked type (KerML §8.3.4.8 validateInvocationExpressionParameterRedefinition).
const msgInvocationParameterRedefinition = "Must correspond to one input parameter of the invoked type"

// invocation is a call under argument checking: the expression, the behavior it names,
// its positional arguments, and the `in` parameters.
type invocation struct {
	e      *ast.InvocationExpr
	sym    *symbols.Symbol
	args   []ast.Node
	params []parameter
}

// checkArguments reports the arguments of the call that do not bind to its `in` parameters,
// listing considered (the other declarations the call could name) on each report.
func (ec *exprChecker) checkArguments(scope *symbols.Scope, call invocation, considered []*symbols.Symbol) {
	e, sym, args, params := call.e, call.sym, call.args, call.params
	report := listing(func(span source.Span, format string, args ...any) {
		ec.errorCode(codeInvocationArgument, span, format, args...)
	}, considered)
	advise := listing(func(span source.Span, format string, args ...any) {
		ec.warnCode(CodeUnboundParameter, span, format, args...)
	}, considered)
	if len(e.NamedArgs) > 0 {
		ec.checkNamedArguments(scope, call, considered == nil, report, advise)
		return
	}
	if len(args) > len(params) {
		report(args[len(params)].Span(), "%s: %s takes %d argument(s), found %d", msgInvocationParameterRedefinition, sym.Name, len(params), len(args))
		return
	}
	for i, arg := range args {
		for _, m := range ec.argumentMismatches(scope, arg, params[i]) {
			report(m.span, "argument %d of %s %s", i+1, sym.Name, m.why)
		}
		if considered == nil {
			ec.judgeParameterBinding(scope, arg, params[i], positionalArgSpan(call, arg))
		}
	}
	// Arguments bind in order, so the parameters past the last one are unbound.
	for _, p := range params[len(args):] {
		if p.required(ec.model) {
			advise(e.Span(), msgUnboundParameter, sym.Name, p.name())
		}
	}
}

// msgUnboundParameter is the CodeUnboundParameter advisory: the call's name, then the parameter's.
const msgUnboundParameter = "%s leaves parameter %s unbound, so the call cannot be evaluated"

// inferConstructor checks the arguments of `new T(…)` against T's features: a
// positional argument binds the feature at its position, a label the feature it
// names, and a feature is bound at most once.
func (ec *exprChecker) inferConstructor(scope *symbols.Scope, e *ast.ConstructorExpr) semantics.PrimType {
	for _, a := range e.Args {
		ec.infer(scope, a)
	}
	for _, na := range e.NamedArgs {
		ec.infer(scope, na.Value)
	}
	if e.Type == nil {
		return semantics.PrimUnknown
	}
	typ := ec.resolveTarget(scope, e.Type)
	if typ == nil {
		return semantics.PrimUnknown
	}
	// Only a Type is instantiated (KerML §8.3.4.8 validateInstantiationExpressionInstantiatedType).
	if !isTypeKind(typ.Kind) {
		ec.diags = append(ec.diags, diag.Diagnostic{
			Severity: diag.SeverityError,
			Span:     e.Type.Span(),
			Message:  fmt.Sprintf("Must have an invoked/instantiated type: %s is a %s, not a type", typ.Name, typ.Kind),
			Code:     "instantiation-not-type",
			Source:   "type",
		})
		return semantics.PrimUnknown
	}
	features := ec.model.ConstructibleFeatures(typ)
	bound := make(map[*symbols.Symbol]bool, len(features))
	for i, arg := range e.Args {
		if i >= len(features) {
			ec.errorCode(codeConstructorArgument, arg.Span(), "new %s takes %d argument(s), found %d", typ.Name, len(features), len(e.Args))
			break
		}
		bound[features[i]] = true
		ec.checkFeatureBinding(scope, arg, features[i], typ)
	}
	for _, na := range e.NamedArgs {
		if na.Name == nil {
			continue
		}
		// An unresolved label is the resolver's to report.
		feature, ok := ec.resolver.ResolveReference(resolve.Reference{Scope: scope, QN: na.Name, Constructed: e.Type})
		if !ok || feature == nil {
			continue
		}
		if !ec.memberOf(typ, feature) {
			ec.errorCode(codeConstructorArgument, na.Name.Span(), "%s is not a feature of %s", ast.QualifiedText(na.Name), typ.Name)
			continue
		}
		// A redefinition and its target are one feature: they share one binding.
		slot := ec.model.ConstructibleFeatureFor(typ, feature)
		if slot == nil {
			ec.errorCode(codeConstructorArgument, na.Name.Span(), "%s", notConstructible(feature, typ))
			continue
		}
		if bound[slot] {
			ec.errorCode(codeConstructorNoDuplicateFeature, na.Name.Span(), "%s of %s is already bound by an earlier argument", feature.Name, typ.Name)
			continue
		}
		bound[slot] = true
		ec.checkFeatureBinding(scope, na.Value, feature, typ)
	}
	return semantics.PrimUnknown
}

// checkFeatureBinding reports a constructor argument its feature cannot take: the values written
// together by scalar type or each by conformance, each held element on its own, and the count.
func (ec *exprChecker) checkFeatureBinding(scope *symbols.Scope, arg ast.Node, feature, typ *symbols.Symbol) {
	u, ok := feature.Decl.(*ast.Usage)
	if !ok {
		return
	}
	want := ec.model.PrimTypeOf(feature)
	wants := w8cMostSpecific(ec.model, ec.model.DeclaredFeatureTypes(feature))
	// A thing is its own `self` (Base::Anything::self): what binds it is of the constructed type.
	if ec.model.IsSelf(feature) {
		want, wants = ec.model.PrimTypeOf(typ), []*symbols.Symbol{typ}
	}
	if !semantics.IsShapeFeature(feature) {
		ec.checkExpressionBinding(scope, arg, feature, typ)
		ec.checkBoundCount(scope, arg, u, feature, typ)
		return
	}
	written, held := ec.boundElements(scope, arg)
	// A value with no scalar type (an object, a constructor) is checked by
	// conformance against the feature's types whether or not those are scalar.
	for _, value := range written {
		if got := ec.elementPrim(scope, value); want != semantics.PrimUnknown && got != semantics.PrimUnknown {
			if !bindable(value, got, want) {
				ec.errorCode(codeConstructorArgument, value.Span(), "%s of %s expects %s, found %s", feature.Name, typ.Name, want, got)
				continue
			}
			if ec.composedScalarsRefuse(wants, value) {
				ec.errorCode(codeConstructorArgument, value.Span(), "%s of %s is typed by %s; cannot bind a value of type %s", feature.Name, typ.Name, typeNames(wants), got)
			}
			continue
		}
		ec.checkObjectBinding(value, value.Span(), ec.argumentTypeSymbols(scope, value), wants, feature, typ)
	}
	for _, el := range held {
		if got := ec.heldPrim(el); want != semantics.PrimUnknown && got != semantics.PrimUnknown {
			if !bindable(el.Node, got, want) {
				ec.errorCode(codeConstructorArgument, heldSpan(el, arg), "%s of %s expects %s, found %s", feature.Name, typ.Name, want, got)
			}
			continue
		}
		ec.checkObjectBinding(el.Node, heldSpan(el, arg), el.Types, wants, feature, typ)
	}
	ec.checkBoundCount(scope, arg, u, feature, typ)
}

// checkBoundCount reports an argument whose statically known count violates the multiplicity of feature.
func (ec *exprChecker) checkBoundCount(scope *symbols.Scope, arg ast.Node, u *ast.Usage, feature, typ *symbols.Symbol) {
	if held, known := ec.heldCount(scope, arg); known {
		if r, ok := ec.effectiveRange(feature.OwnerScope, usageDecl(u), 0); ok {
			if msg := r.HeldViolation(held); msg != "" {
				ec.errorCode(codeConstructorArgument, arg.Span(), "%s of %s: %s", feature.Name, typ.Name, msg)
			}
		}
	}
}

// expressionTypes is what types the expression feature: what it declares or inherits, else what
// its kind gives it (`BooleanEvaluation` for a `bool`).
func (ec *exprChecker) expressionTypes(feature *symbols.Symbol) []*symbols.Symbol {
	types := w8cMostSpecific(ec.model, ec.model.DeclaredFeatureTypes(feature))
	if len(types) == 0 {
		for _, general := range ec.model.ImplicitGenerals(feature) {
			types = append(types, ec.model.DeclaredFeatureTypes(general)...)
		}
	}
	return types
}

// checkExpressionBinding reports a value bound to feature, an expression (a `calc`, a KerML `bool` or
// `expr`): each one written or held binds as an evaluation of its type, as an expression named or a `{…}` body is.
func (ec *exprChecker) checkExpressionBinding(scope *symbols.Scope, arg ast.Node, feature, typ *symbols.Symbol) {
	wants := ec.expressionTypes(feature)
	written, held := ec.boundElements(scope, arg)
	for _, value := range written {
		ec.checkExpressionMember(scope, value, value.Span(), ec.argumentTypeSymbols(scope, value), wants, feature, typ)
	}
	for _, el := range held {
		if el.Node == nil {
			ec.checkExpressionMember(scope, nil, arg.Span(), el.Types, wants, feature, typ)
			continue
		}
		ec.checkExpressionMember(el.Scope, el.Node, el.Node.Span(), ec.argumentTypeSymbols(el.Scope, el.Node), wants, feature, typ)
	}
}

// checkExpressionMember checks one value bound to an expression feature, typed gots, against wants;
// value is nil for one a result parameter produces.
func (ec *exprChecker) checkExpressionMember(scope *symbols.Scope, value ast.Node, at source.Span, gots, wants []*symbols.Symbol, feature, typ *symbols.Symbol) {
	// An expression named is typed as the one it binds is, whatever value it is given.
	if named := ec.valueFeature(scope, value); named != nil && !semantics.IsShapeFeature(named) {
		gots = ec.expressionTypes(named)
	}
	found := typeNames(gots)
	if len(gots) == 0 {
		if value == nil {
			return
		}
		prim := ec.silent().commonElementType(scope, []ast.Node{value})
		if prim == semantics.PrimUnknown {
			return
		}
		found = prim.String()
	}
	for _, want := range wants {
		if len(gots) > 0 && slices.ContainsFunc(gots, func(got *symbols.Symbol) bool {
			return ec.holds(want, got, value)
		}) {
			continue
		}
		ec.errorCode(codeConstructorArgument, at,
			"%s of %s is an expression, typed by %s; a value of type %s cannot bind it (label the arguments that bind the other features)",
			feature.Name, typ.Name, want.Name, found)
		return
	}
}

// holds reports whether value, typed got, binds a feature typed want. A `new T(…)` is exactly
// a T and a literal exactly of its type; another value may be a subtype of its declared type.
func (ec *exprChecker) holds(want, got *symbols.Symbol, value ast.Node) bool {
	if ec.model.Conforms(got, want) {
		return true
	}
	if _, made := value.(*ast.ConstructorExpr); made {
		return ec.model.Classifies(want, got)
	}
	if value != nil && literalPrimType(value) != semantics.PrimUnknown {
		return ec.model.ClassifiesExact(got, want) != semantics.ClassifiesNone
	}
	return ec.model.ClassifiesDeclared(want, got) || ec.model.Conforms(want, got)
}

// checkObjectBinding checks one value a constructor argument binds, typed gots, against wants,
// the types its feature declares or inherits; a `new T(…)` is exactly a T, another may be a subtype.
func (ec *exprChecker) checkObjectBinding(value ast.Node, at source.Span, gots, wants []*symbols.Symbol, feature, typ *symbols.Symbol) {
	if len(gots) == 0 {
		return
	}
	for _, want := range wants {
		if slices.ContainsFunc(gots, func(got *symbols.Symbol) bool {
			return ec.holds(want, got, value)
		}) {
			continue
		}
		ec.errorCode(codeConstructorArgument, at, "%s of %s is typed by %s; cannot bind a value of type %s", feature.Name, typ.Name, want.Name, typeNames(gots))
	}
}

// elementPrim is the scalar type of one bound value: the one inferred for it, else the library
// scalar a cast names. A `new T(…)` or a cast to any other type is checked by type instead.
func (ec *exprChecker) elementPrim(scope *symbols.Scope, value ast.Node) semantics.PrimType {
	if ec.constructedTypeSymbol(scope, value) != nil {
		return semantics.PrimUnknown
	}
	if got := ec.silent().commonElementType(scope, []ast.Node{value}); got != semantics.PrimUnknown {
		return got
	}
	if cast, ok := value.(*ast.OperatorExpr); ok && cast.Operator == ast.OpAs {
		prim, _ := ec.model.ScalarLatticeElement(ec.argumentTypeSymbol(scope, value))
		return prim
	}
	return semantics.PrimUnknown
}

// argumentTypeSymbols is argumentTypeSymbol as a list, empty for none.
func (ec *exprChecker) argumentTypeSymbols(scope *symbols.Scope, value ast.Node) []*symbols.Symbol {
	if got := ec.argumentTypeSymbol(scope, value); got != nil {
		return []*symbols.Symbol{got}
	}
	return nil
}

// argumentTypeSymbol resolves a value's type in scope (feature reference or
// chain, invocation result, body, constructed type, cast target, literal scalar), or nil.
func (ec *exprChecker) argumentTypeSymbol(scope *symbols.Scope, value ast.Node) *symbols.Symbol {
	// `x as T` results in T (KerML checkCastExpressionResultSpecialization).
	if cast, ok := value.(*ast.OperatorExpr); ok && cast.Operator == ast.OpAs && cast.TypeRef != nil {
		return ec.resolveTarget(scope, cast.TypeRef)
	}
	if got := ec.declaredValueType(scope, value); got != nil {
		return got
	}
	if got := ec.constructedTypeSymbol(scope, value); got != nil {
		return got
	}
	return ec.model.ScalarSymbol(literalPrimType(value))
}

// notConstructible words the rejection of a label for a member no constructor of
// typ binds: one that is not public, or that holds no value.
func notConstructible(feature, typ *symbols.Symbol) string {
	return fmt.Sprintf("%s is not a feature a constructor of %s binds", feature.Name, typ.Name)
}

// memberOf reports whether feature is a member typ declares or inherits.
func (ec *exprChecker) memberOf(typ, feature *symbols.Symbol) bool {
	for _, m := range ec.model.MembersOf(typ) {
		if m == feature {
			return true
		}
	}
	return false
}

// checkNamedArguments reports named arguments that name no `in` parameter of sym or do
// not bind to it, a parameter bound twice (by whichever name or position), and advises
// of default-less parameters no argument names. selected says the call names sym for
// sure, so the conformance of each argument binding is judged too.
func (ec *exprChecker) checkNamedArguments(scope *symbols.Scope, call invocation, selected bool, report, advise reporter) {
	e, sym, args, params := call.e, call.sym, call.args, call.params
	// A receiver binds by position, which named arguments leave unstated; runtime/eval.go
	// reports the same call.
	if e.Operand != nil && semantics.ChainCallee(e) == nil {
		report(e.Span(), "%s cannot be called with a receiver and named arguments", sym.Name)
		return
	}
	if len(args) > len(params) {
		report(args[len(params)].Span(), "%s: %s takes %d argument(s), found %d", msgInvocationParameterRedefinition, sym.Name, len(params), len(args)+len(e.NamedArgs))
		return
	}
	bound := make([]bool, len(params))
	for i, arg := range args {
		bound[i] = true
		for _, m := range ec.argumentMismatches(scope, arg, params[i]) {
			report(m.span, "argument %d of %s %s", i+1, sym.Name, m.why)
		}
		if selected {
			ec.judgeParameterBinding(scope, arg, params[i], positionalArgSpan(call, arg))
		}
	}
	unknown := false
	for _, arg := range e.NamedArgs {
		if arg.Name == nil || len(arg.Name.Parts) == 0 {
			continue
		}
		at := ec.namedParameter(scope, sym, params, arg.Name)
		if at < 0 {
			report(arg.Name.Span(), "%s: %s has no parameter named %q", msgInvocationParameterRedefinition, sym.Name, arg.Name.Text())
			unknown = true
			continue
		}
		p := params[at]
		if bound[at] {
			report(arg.Value.Span(), "%s binds parameter %q twice", sym.Name, p.name())
			continue
		}
		bound[at] = true
		for _, m := range ec.argumentMismatches(scope, arg.Value, p) {
			report(m.span, "argument %s of %s %s", p.name(), sym.Name, m.why)
		}
		if selected {
			ec.judgeParameterBinding(scope, arg.Value, p, namedArgSpan(arg))
		}
	}
	// A misspelt name is the likelier cause of a parameter left unbound.
	if unknown {
		return
	}
	for i, p := range params {
		if !bound[i] && p.required(ec.model) {
			advise(e.Span(), msgUnboundParameter, sym.Name, p.name())
		}
	}
}

// namedParameter is the index in params of the parameter a named argument binds, or -1:
// the one named as written, else the one the name resolves to within sym.
func (ec *exprChecker) namedParameter(
	scope *symbols.Scope,
	sym *symbols.Symbol,
	params []parameter,
	name *ast.QualifiedName,
) int {
	if len(name.Parts) == 1 {
		if i := indexOfName(params, name.Parts[0].Text); i >= 0 {
			return i
		}
	}
	target, ok := ec.model.LookupBinding(scope, sym, name)
	if !ok {
		return -1
	}
	for i, p := range params {
		if p.declares(target) {
			return i
		}
	}
	return -1
}

// parameterPrimType is the scalar type p is declared with, PrimUnknown when none is known.
func (ec *exprChecker) parameterPrimType(p parameter) semantics.PrimType {
	if p.usage != nil {
		return ec.declaredPrimType(p.scope(), p.usage.Relationships)
	}
	for _, typ := range ec.model.DeclaredTypes(p.sym) {
		if prim := ec.model.PrimTypeOf(typ); prim != semantics.PrimUnknown {
			return prim
		}
	}
	return semantics.PrimUnknown
}

// parameterDeclaredTypes are the types p's own typing relationships name: read
// from its declaration, or from its record when its document holds none.
func (ec *exprChecker) parameterDeclaredTypes(p parameter) []*symbols.Symbol {
	if p.usage != nil {
		return ec.declaredTypeSymbols(p.scope(), p.usage.Relationships)
	}
	return ec.model.DeclaredTypes(p.sym)
}

// misbinding is a value an argument binds that does not bind to its parameter, and why.
type misbinding struct {
	span source.Span
	why  string
}

// argumentMismatches says why value does not bind to p (none when it does or a type is unknown):
// the values written are judged together, as a collection literal is; each held element on its own.
func (ec *exprChecker) argumentMismatches(scope *symbols.Scope, value ast.Node, p parameter) []misbinding {
	var out []misbinding
	written, held := ec.argumentElements(scope, value)
	if len(written) > 0 {
		got := ec.silent().argumentOf(scope, written)
		types, wants := ec.unionArgumentTypes(scope, written, got.Type, p)
		why := ec.argumentMismatch(value, got.Prim, types, wants, p)
		if why == "" && len(types) > 1 {
			why = ec.argumentRuledOut(types, wants)
		}
		if why != "" {
			out = append(out, misbinding{value.Span(), why})
		}
	}
	for _, el := range held {
		if why := ec.argumentMismatch(el.Node, ec.heldPrim(el), el.Types, ec.parameterWant(p), p); why != "" {
			out = append(out, misbinding{heldSpan(el, value), why})
		}
	}
	return out
}

// parameterWant is the type an argument of p is judged against: the first p declares.
func (ec *exprChecker) parameterWant(p parameter) []*symbols.Symbol {
	if types := ec.parameterDeclaredTypes(p); len(types) > 0 {
		return types[:1]
	}
	return nil
}

// unionArgumentTypes is the types the values written are judged by and the types of p they are judged against:
// typ, the type an argument is read as, against the first type of p. One value that binds to that type only as
// a union of it is judged by all of its types against every type of p, since any of them may rule the value out.
func (ec *exprChecker) unionArgumentTypes(
	scope *symbols.Scope, written []ast.Node, typ *symbols.Symbol, p parameter,
) (types, wants []*symbols.Symbol) {
	types, wants = symbolList(typ), ec.parameterWant(p)
	if len(written) != 1 || len(wants) == 0 || !ec.model.UnionMemberClassifies(types, wants[0]) {
		return types, wants
	}
	if all := ec.model.ExprResultTypes(scope, written[0]); slices.Contains(all, typ) {
		return all, ec.parameterDeclaredTypes(p)
	}
	return types, wants
}

// argumentRuledOut says which of wants holds no value of all of types ("" when each may): a type that conforms
// to one of them does not bind a value another of its types places outside it.
func (ec *exprChecker) argumentRuledOut(types, wants []*symbols.Symbol) string {
	for _, want := range wants {
		if ec.model.RulesOut(types, want) {
			return fmt.Sprintf("expects %s, found %s", want.Name, typeNames(types))
		}
	}
	return ""
}

// symbolList is sym as a list, empty for nil.
func symbolList(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	return []*symbols.Symbol{sym}
}

// argumentMismatch says why value, of scalar type prim and declared types, does not bind to p, each of whose
// wants it must bind to ("" when it does or a type is unknown); a Collection parameter takes any sequence,
// Element any element.
func (ec *exprChecker) argumentMismatch(
	value ast.Node, prim semantics.PrimType, types, wants []*symbols.Symbol, p parameter,
) string {
	if want := ec.parameterPrimType(p); want != semantics.PrimUnknown {
		if prim == semantics.PrimUnknown || bindable(value, prim, want) {
			return ""
		}
		return fmt.Sprintf("expects %s, found %s", want, prim)
	}
	if len(types) == 0 || len(wants) == 0 || semantics.IsCollection(wants[0]) || semantics.IsElementType(wants[0]) {
		return ""
	}
	for _, want := range wants {
		if !ec.boundTypesConform(nil, types, []*symbols.Symbol{want}) {
			return fmt.Sprintf("expects %s, found %s", want.Name, typeNames(types))
		}
	}
	return ""
}

// isBehaviorKind reports the behavior kinds whose parameter lists are checked.
func isBehaviorKind(k symbols.SymbolKind) bool {
	switch k {
	case symbols.SymbolCalcDef, symbols.SymbolCalcUsage, symbols.SymbolActionDef:
		return true
	}
	return k.IsActionUsage()
}

func isInvocationBehaviorKind(k symbols.SymbolKind) bool {
	switch k {
	case symbols.SymbolCalcDef, symbols.SymbolCalcUsage, symbols.SymbolActionDef,
		symbols.SymbolConstraintDef, symbols.SymbolConstraintUsage,
		symbols.SymbolStateDef, symbols.SymbolStateUsage:
		return true
	}
	return k.IsActionUsage()
}

func (ec *exprChecker) isInvocationBehavior(sym *symbols.Symbol, visiting map[*symbols.Symbol]bool) bool {
	if sym == nil || visiting[sym] {
		return false
	}
	if isInvocationBehaviorKind(sym.Kind) || isBehaviorDeclaration(sym) {
		return true
	}
	if sym.Recorded() {
		// A recorded typing that resolved to nothing is a zero reference.
		refs := sym.RecordedRelationships(ast.RelTyping)
		typed := ec.model.RecordedRelationshipTargets(sym, ast.RelTyping)
		if len(refs) != 1 || len(typed) != 1 {
			return false
		}
		visiting[sym] = true
		defer delete(visiting, sym)
		return ec.isInvocationBehavior(typed[0], visiting)
	}
	if sym.Decl == nil {
		return false
	}
	visiting[sym] = true
	defer delete(visiting, sym)

	typed := make([]*symbols.Symbol, 0, 1)
	for _, rel := range semantics.RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelTyping || rel.Target == nil {
			continue
		}
		target, ok := ec.resolver.ResolveTarget(sym.OwnerScope, rel.Target)
		if !ok || target == nil {
			return false
		}
		typed = append(typed, target)
	}
	if len(typed) != 1 {
		return false
	}
	return ec.isInvocationBehavior(typed[0], visiting)
}

func isBehaviorDeclaration(sym *symbols.Symbol) bool {
	if kind, ok := sym.DefinitionKind(); ok {
		return kind == ast.DefBehavior || kind == ast.DefState ||
			kind == ast.DefPredicate || kind == ast.DefConstraint
	}
	if kind, ok := sym.UsageKind(); ok {
		switch kind {
		case ast.UsageBehavior, ast.UsageState, ast.UsagePredicate,
			ast.UsageExpr, ast.UsageConstraint, ast.UsageInteraction:
			return true
		}
	}
	return false
}

func (ec *exprChecker) isDefinitelyNonBehavior(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if isInvocationBehaviorKind(sym.Kind) || isBehaviorDeclaration(sym) {
		return false
	}
	if isRequirementDeclaration(sym) {
		return false
	}
	if _, ok := sym.DefinitionKind(); ok {
		return true
	}
	if _, ok := sym.UsageKind(); ok {
		return true
	}
	switch sym.Kind {
	case symbols.SymbolUnknown, symbols.SymbolKerMLType,
		symbols.SymbolRequirementDef, symbols.SymbolRequirementUsage:
		return false
	default:
		return true
	}
}

func isRequirementDeclaration(sym *symbols.Symbol) bool {
	if kind, ok := sym.DefinitionKind(); ok {
		return kind == ast.DefRequirement
	}
	kind, ok := sym.UsageKind()
	return ok && kind == ast.UsageRequirement
}

// parameter is one `in` parameter of an invoked behavior together with the
// symbol declaring it, whose scope its type names resolve in. A parameter of a
// loaded document is its declaration; one of a recorded document is its
// symbol, whose facts answer what the declaration would.
type parameter struct {
	usage *ast.Usage
	sym   *symbols.Symbol
	owner *symbols.Symbol
	// redefined is the inherited parameter this declaration redefines, whose
	// default and multiplicity it keeps where it states none (KerML 1.0 §7.3.4.5).
	redefined *parameter
	// merged marks an input that takes its value from an input of another general
	// it redefines with this one (KerML 7.4.7.2).
	merged bool
}

// required reports whether an invocation must supply the parameter: it has no
// default, its own or inherited, and its effective multiplicity admits no
// omission — the same rule the runtime binds by.
func (p parameter) required(m *semantics.Model) bool {
	if p.merged {
		return false
	}
	for q := &p; q != nil; q = q.redefined {
		if q.valued() {
			return false
		}
	}
	var syms []*symbols.Symbol
	allResolved := true
	for q := &p; q != nil; q = q.redefined {
		if q.sym == nil {
			allResolved = false
			break
		}
		syms = append(syms, q.sym)
	}
	if allResolved {
		return !m.EffectiveParameterRangeAlong(syms).AllowsNone()
	}
	for q := &p; q != nil; q = q.redefined {
		if q.sym != nil {
			if r, ok := m.MultiplicityOf(q.sym); ok {
				return !r.AllowsNone()
			}
			if m.ImplicitMultiplicityApplies(q.sym) {
				return true
			}
			continue
		}
		if optional, stated := q.optional(m); stated {
			return !optional
		}
	}
	return false
}

// valued reports whether the declaration binds the parameter a value.
func (p parameter) valued() bool {
	if p.usage != nil {
		return p.usage.Value != nil
	}
	return p.sym.Facts.Modifiers.Has(symbols.ModValued)
}

// optional reports whether the multiplicity the declaration states admits no
// value; stated is false when it states none.
func (p parameter) optional(m *semantics.Model) (optional, stated bool) {
	if p.usage != nil {
		return m.IsOptionalParameter(p.usage), p.usage.Multiplicity != nil
	}
	r, ok := m.MultiplicityOf(p.sym)
	return ok && r.AllowsNone(), ok
}

// direction is the parameter's declared direction.
func (p parameter) direction() ast.FeatureDirection {
	if p.usage != nil {
		return p.usage.Direction
	}
	return p.sym.Facts.Direction
}

// declares reports whether p is the parameter sym declares.
func (p parameter) declares(sym *symbols.Symbol) bool {
	if p.usage != nil {
		return p.usage == sym.Decl
	}
	return p.sym == sym
}

// name returns the name the parameter answers to, which a declaration written
// as a redefinition takes from what it redefines (`in redefines ifTest;`).
func (p parameter) name() string {
	if p.usage != nil {
		name, _ := ast.EffectiveName(p.usage)
		return name
	}
	return p.sym.Name
}

// scope returns the scope the parameter's type names resolve in, which is the
// declaring behavior's, not the invoking one's.
func (p parameter) scope() *symbols.Scope {
	if p.owner.Scope != nil {
		return p.owner.Scope
	}
	return p.owner.OwnerScope
}

// effectiveInParameters returns the `in` parameters a calc/action is invoked
// with, in inherited declaration order. A behavior inherits the signature of the
// types it specializes or is typed by; a parameter it declares itself replaces
// the inherited one it redefines and is appended otherwise, so a specialization
// refining only a subset of them keeps the full signature. The parameters a
// performing node declares in its body fold in the same way, so one it binds a
// value to is not required of the call. ok is false when no signature can be
// determined, in which case the invocation is left unchecked.
func (ec *exprChecker) effectiveInParameters(sym, node *symbols.Symbol) ([]parameter, bool) {
	// Merging runs over every parameter, because redefinition is positional
	// over the whole parameter list (KerML 7.4.7.2), as
	// semantics.Model.parametersOf computes it; only the invocation signature
	// is restricted to the inputs.
	all := ec.loweredInputs(sym, ec.mergedParameters(sym, map[*symbols.Symbol]bool{}))
	if node != nil {
		all = ec.mergeParameters(all, node)
	}
	var params []parameter
	for _, p := range all {
		if dir := p.direction(); dir == ast.DirIn || dir == ast.DirInOut {
			params = append(params, p)
		}
	}
	if len(params) > 0 {
		return params, true
	}
	// A parameterless declaration with no supertypes really takes no
	// arguments; with supertypes the signature may live somewhere the checker
	// cannot see, so stay silent.
	return nil, len(ec.model.DirectSupertypes(sym)) == 0 && (sym.Decl != nil || sym.Recorded())
}

// loweredInputs returns a calc's parameters as lowering binds them, so the call is checked
// against the list the runtime takes: the inputs lowering merges into one are dropped, and
// the rest stand in the order lowering gives them.
func (ec *exprChecker) loweredInputs(sym *symbols.Symbol, params []parameter) []parameter {
	if !lower.IsCalcDecl(sym.Decl) {
		return params
	}
	declared := make(map[*symbols.Symbol]bool, len(params))
	for _, p := range params {
		declared[p.sym] = true
	}
	absorbed := make(map[*symbols.Symbol]bool)
	valued := make(map[*symbols.Symbol]bool)
	bound := make(map[*symbols.Symbol]int)
	for at, input := range lower.CalcInputs(sym, lower.CalcEnv{Semantics: ec.model, Resolver: ec.resolver}) {
		if input.Sym == nil || !declared[input.Sym] {
			continue
		}
		bound[input.Sym] = at
		for _, declaration := range input.Declarations {
			if declaration.Feature != input.Sym && declared[declaration.Feature] {
				absorbed[declaration.Feature] = true
				valued[input.Sym] = valued[input.Sym] || input.Default != 0
			}
		}
	}
	if len(absorbed) == 0 {
		return params
	}
	kept := make([]parameter, 0, len(params))
	var slots []int
	var inputs []parameter
	for _, p := range params {
		if absorbed[p.sym] {
			continue
		}
		p.merged = valued[p.sym]
		if _, lowered := bound[p.sym]; lowered {
			slots = append(slots, len(kept))
			inputs = append(inputs, p)
		}
		kept = append(kept, p)
	}
	slices.SortStableFunc(inputs, func(a, b parameter) int { return bound[a.sym] - bound[b.sym] })
	for i, slot := range slots {
		kept[slot] = inputs[i]
	}
	return kept
}

// mergedParameters returns sym's parameter list: the parameter lists of the
// types it specializes or is typed by, in declaration order, with sym's own
// parameters folded in. Recursing keeps each type's parameters positioned
// against the ones it actually inherits, which is what implicit redefinition is
// relative to; visiting is the set of symbols on the current path, which breaks
// cycles.
func (ec *exprChecker) mergedParameters(sym *symbols.Symbol, visiting map[*symbols.Symbol]bool) []parameter {
	if visiting[sym] {
		return nil
	}
	visiting[sym] = true
	defer delete(visiting, sym)

	var inherited []parameter
	for _, super := range ec.model.DirectSupertypes(sym) {
		for _, p := range ec.mergedParameters(super, visiting) {
			// A parameter reached through more than one supertype (a diamond) contributes one
			// signature entry; like-named parameters of unrelated supertypes stay apart.
			same := func(q parameter) bool {
				return q.name() == p.name() && ec.sameInherited(q.sym, p.sym)
			}
			if i := slices.IndexFunc(inherited, same); i >= 0 {
				inherited[i] = p
				continue
			}
			inherited = append(inherited, p)
		}
	}
	return ec.mergeParameters(inherited, sym)
}

// sameInherited reports whether a and b are one inherited parameter reached twice: the same
// feature, one redefining the other, or both redefining a common one.
func (ec *exprChecker) sameInherited(a, b *symbols.Symbol) bool {
	if a == b {
		return true
	}
	above, below := ec.model.AllRedefinedFeatures(a), ec.model.AllRedefinedFeatures(b)
	return slices.Contains(above, b) || slices.Contains(below, a) ||
		slices.ContainsFunc(above, func(shared *symbols.Symbol) bool { return slices.Contains(below, shared) })
}

// mergeParameters returns a symbol's parameter list: the ones it declares, in
// declaration order, followed by the inherited ones none of them redefines. A
// declaration redefines the inherited parameter its `:>>` names, or, failing
// that, the one at its own position with the same direction; only once the inherited parameters are used
// up does a declaration purely add to the list. This is the order and the
// matching semantics.Model.parametersOf derives (KerML 7.4.7.2), so both tiers
// see one parameter list.
func (ec *exprChecker) mergeParameters(inherited []parameter, sym *symbols.Symbol) []parameter {
	declared := declaredParameters(sym)
	if len(declared) == 0 {
		return inherited
	}
	merged := make([]parameter, 0, len(declared)+len(inherited))
	claimed := make([]bool, len(inherited))
	for position, p := range declared {
		i := ec.indexOfRedefined(inherited, p)
		if i < 0 {
			i = position
		}
		// A position whose directions disagree is not a redefinition, so the
		// inherited parameter there stays in the list.
		if i < len(inherited) && inherited[i].direction() == p.direction() {
			claimed[i] = true
			p.redefined = &inherited[i]
		}
		merged = append(merged, p)
	}
	for i, p := range inherited {
		if !claimed[i] {
			merged = append(merged, p)
		}
	}
	return merged
}

// indexOfRedefined finds the inherited parameter a declaration redefines, named
// by its `:>>` target. A declaration with no explicit target redefines by
// position (KerML 7.4.7.2), which the caller applies, so its own name does not
// select the inherited parameter.
func (ec *exprChecker) indexOfRedefined(params []parameter, p parameter) int {
	for _, clause := range ec.model.RedefinitionClauses(p.sym, p.usage) {
		// A clause names the parameter by its name or its short name, and one qualified by a
		// general names that general's parameter before a like-named one of another.
		named := func(q parameter) bool { return answersTo(q.sym, clause.Name) }
		qualified := func(q parameter) bool {
			return named(q) && (clause.Qualifies(q.owner) || clause.Qualifies(q.sym.Owner()))
		}
		if i := slices.IndexFunc(params, qualified); clause.Qualified && i >= 0 {
			return i
		}
		if i := slices.IndexFunc(params, named); i >= 0 {
			return i
		}
	}
	return -1
}

// answersTo reports whether sym is named name, by its name or its short name.
func answersTo(sym *symbols.Symbol, name string) bool {
	return sym != nil && name != "" && (sym.Name == name || sym.HasShortName() && sym.ShortName == name)
}

// indexOfName finds the parameter with the given name, or -1.
func indexOfName(params []parameter, name string) int {
	if name == "" {
		return -1
	}
	for i, p := range params {
		if p.name() == name {
			return i
		}
	}
	return -1
}

// declaredParameters returns the parameters declared directly by a symbol's
// def/usage declaration: its directed features, minus the result parameter,
// which is redefined as the result rather than by position. A recorded
// declaration's are the directed members of its scope, in declaration order.
func declaredParameters(sym *symbols.Symbol) []parameter {
	var params []parameter
	if sym.Recorded() {
		if sym.Facts.Node != symbols.NodeDefinition && sym.Facts.Node != symbols.NodeUsage {
			return nil
		}
		seen := make(map[*symbols.Symbol]bool)
		sym.Scope.ForEachMember(func(member *symbols.Symbol) bool {
			if seen[member] || member.Facts == nil {
				return true
			}
			seen[member] = true
			if member.Facts.Direction != ast.DirNone && !member.Facts.Modifiers.Has(symbols.ModResult) {
				params = append(params, parameter{sym: member, owner: sym})
			}
			return true
		})
		return params
	}
	var members []ast.Node
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		members = d.Members
	case *ast.Usage:
		members = d.Members
	default:
		return nil
	}
	for _, m := range members {
		u, ok := unwrapType(m).(*ast.Usage)
		if !ok {
			continue
		}
		if u.Direction != ast.DirNone && !u.IsResult {
			params = append(params, parameter{usage: u, sym: sym.Scope.MemberDeclaring(u), owner: sym})
		}
	}
	return params
}

// checkIndexedEnds types the index of each indexed connector, binding or flow end
// (`s.y#(1)`): an Integer, and when both are known, within the multiplicity of
// the feature it selects from, which the ends resolve in the connector's scope.
func (ec *exprChecker) checkIndexedEnds(scope *symbols.Scope, u *ast.Usage) {
	for _, end := range u.ConnectorEnds {
		if end != nil {
			ec.checkEndIndex(scope, end.AttachedTarget(), end.AttachedIndex())
		}
	}
	if u.FlowEnds != nil {
		for _, end := range []ast.Node{u.FlowEnds.From, u.FlowEnds.To} {
			feature, index := ast.EndSelection(end)
			ec.checkEndIndex(scope, feature, index)
		}
	}
}

func (ec *exprChecker) checkEndIndex(scope *symbols.Scope, feature, index ast.Node) {
	if index == nil {
		return
	}
	if got := ec.infer(scope, index); !semantics.PrimConforms(got, semantics.PrimInteger) {
		ec.errorCode(codeConnectorEndIndex, index.Span(), "connector end index must be an Integer, found %s", got)
		return
	}
	value, known := ec.model.EvalIn(scope, index)
	if !known {
		return
	}
	n, whole := value.WholeNumber()
	if !whole {
		return
	}
	if n < 1 {
		ec.errorCode(codeConnectorEndIndex, index.Span(), "connector end index %d selects no element: the first element is #(1)", n)
		return
	}
	sym, ok := ec.resolver.ResolveTarget(scope, feature)
	if !ok || sym == nil {
		return
	}
	bound := ec.model.GoverningMultiplicityOf(sym)
	if bound.Upper.Known && !bound.Upper.Infinite && n > bound.Upper.Value {
		ec.errorCode(codeConnectorEndIndex, index.Span(), "connector end index %d is outside the multiplicity %s of the feature it selects from", n, bound.Text())
	}
}
