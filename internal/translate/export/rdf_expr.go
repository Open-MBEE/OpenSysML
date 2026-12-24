package export

// Expression-valued positions — values, bounds, guards, conditions, filters —
// are mapped to a graph of expression nodes, each keeping its notation as
// sysx:sourceText. See docs/reference/rdf-mapping.md § Expressions.

import (
	"errors"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"math"
	"math/big"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

const literalStatesValue = "a literal expression states the value it evaluates to"

// Metaclasses of the expression nodes, as SysML v2 8.4 names them.
const (
	mExpression          = "Expression"
	mLiteralBoolean      = "LiteralBoolean"
	mBooleanExpression   = "BooleanExpression"
	mInvariant           = "Invariant"
	mBooleanUsage        = "BooleanUsage"
	mLiteralInteger      = "LiteralInteger"
	mLiteralRational     = "LiteralRational"
	mLiteralString       = "LiteralString"
	mLiteralInfinity     = "LiteralInfinity"
	mNullExpression      = "NullExpression"
	mFeatureReference    = "FeatureReferenceExpression"
	mFeatureChain        = "FeatureChainExpression"
	mOperator            = "OperatorExpression"
	mInvocation          = "InvocationExpression"
	mConstructor         = "ConstructorExpression"
	mIndex               = "IndexExpression"
	mCollect             = "CollectExpression"
	mSelect              = "SelectExpression"
	mMetadataAccess      = "MetadataAccessExpression"
	mTriggerInvocation   = "TriggerInvocationExpression"
	mReferenceSubsetting = "ReferenceSubsetting"
)

// Properties of an expression node in the SysML vocabulary.
const (
	pOperator          = "operator"
	pArgument          = "argument"
	pParameter         = "parameter"
	pInput             = "input"
	pOperand           = "operand"
	pReferent          = "referent"
	pFunction          = "function"
	pReferencedElement = "referencedElement"
	pInstantiatedType  = "instantiatedType"
	pResult            = "result"
)

// Properties this mapping adds: argument order, which RDF does not carry, and
// parts the metamodel has no property for.
const (
	xArgumentIndex    = "argumentIndex"
	xArgumentName     = "argumentName"
	xTypeArgument     = "typeArgument"
	xBodyParameter    = "bodyParameter"
	xResultExpression = "resultExpression"
	// xIsSequenceTail marks the `,` of the elements after the first, which the notation
	// writes in the same parentheses: `(a, b, c)`, where `(a, (b, c))` nests a sequence.
	xIsSequenceTail = "isSequenceTail"
)

// Operator spellings whose notation is not the plain infix form; `[` is the
// spelling the SysML v2 interchange gives the bracket operator (sysmlv2 json).
const (
	opSequence = ","
	opIndex    = "["
	opIndexOld = "[]"
	opAt       = "#"
	opIf       = "if"
)

// expression emits the graph of one expression-valued property. slot names the
// position, so each expression of an element has a distinct identity; owner is
// the qualified name of the member whose declaration the expression is part of.
func (e *encoder) expression(subject, property rdf.Term, slot, owner string, node ast.Node) error {
	membership := mOwningMembership
	if property == e.sysml(pValue) {
		membership = mFeatureValue
	}
	return e.expressionAs(subject, property, slot, owner, node, membership)
}

// expressionAs is expression with the metaclass of the membership that owns
// the node: a ParameterMembership for a condition the pilot reads as a parameter.
func (e *encoder) expressionAs(subject, property rdf.Term, slot, owner string, node ast.Node, membership string) error {
	if node == nil {
		return nil
	}
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	target := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
	e.graph.Add(subject, property, target)
	if err := e.expressionNode(target, owner, node); err != nil {
		return err
	}
	if strings.HasPrefix(subject.Value, rdf.Expression) {
		return nil
	}
	return e.expressionOwnership(target, subject, membership)
}

// expressionNode emits one expression node and, recursively, its operands.
// Every node carries its notation, so the exact text always survives.
func (e *encoder) expressionNode(subject rdf.Term, owner string, node ast.Node) error {
	e.graph.Add(subject, e.sysx(xSourceText), rdf.String(e.text(node)))
	// The id an API reader addresses the node by, as on an element: a node has no
	// qualified name, but its position in the model gives it a valid id.
	e.graph.Add(subject, e.sysml(pElementID), rdf.String(rdf.LocalName(subject.Value)))
	return e.expressionStructure(subject, owner, node)
}

// resultBearing lists the expression metaclasses the pilot gives an owned
// result parameter (KerML 1.0 § 8.3.4.7.3 Expression).
var resultBearing = map[string]bool{
	mFeatureReference: true, mFeatureChain: true, mOperator: true, mIndex: true,
	mInvocation: true, mConstructor: true, mCollect: true, mSelect: true,
	mTriggerInvocation: true,
}

// resultParameter emits the `out` Feature an expression's ReturnParameterMembership owns.
func (e *encoder) resultParameter(node rdf.Term) rdf.Term {
	result := e.ids.mintedNode(rdf.ExpressionIRI(node, "out"), node, "out")
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(result), result, rdf.OwningMembershipSuffix)
	e.typed(result, mFeature)
	e.graph.Add(result, e.sysml(pElementID), rdf.String(rdf.LocalName(result.Value)))
	e.graph.Add(result, e.sysml(pDirection), rdf.String("out"))
	e.emitMembershipCore(membership, result, node, mReturnParameterMembership, true)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), result)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), result)
	e.graph.Add(node, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(node, e.sysml(pOwnedMembership), membership)
	e.graph.Add(node, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(node, e.sysml(pOwnedFeature), result)
	e.graph.Add(node, e.sysml(pParameter), result)
	e.graph.Add(node, e.sysml(pResult), result)
	return result
}

// expressionStructure emits an expression's type and operands; an Expression
// element states its text as an element does, so it takes none here.
func (e *encoder) expressionStructure(subject rdf.Term, owner string, node ast.Node) error {
	e.typed(subject, expressionMetaclass(node))
	if err := e.expressionOperands(subject, owner, node); err != nil {
		return err
	}
	if resultBearing[expressionMetaclass(node)] {
		result := e.resultParameter(subject)
		if typeResult := ast.ExpressionTypeResult(node); typeResult != nil {
			// A cast or extent types its result by the type it names (KerML.xtext TypeResultMember).
			if target := e.reference(typeResult); target.IsIRI() {
				spec, _ := e.relationshipSpec(result, ast.RelTyping, 1, 0)
				e.emitRelationship(result, target, spec)
			}
		}
		if n, ok := node.(*ast.ConstructorExpr); ok {
			if err := e.constructorArguments(subject, result, owner, n); err != nil {
				return err
			}
		}
	}
	e.unboundParameters(subject, owner, node)
	return nil
}

// constructorArguments emits a constructor's arguments as the features its result owns
// (KerML 8.3.4.8.3, KerML.xtext ConstructorResultMember → ArgumentMember), each valued by
// its argument; the parts keep the ids minted off the constructor.
func (e *encoder) constructorArguments(subject, result rdf.Term, owner string, n *ast.ConstructorExpr) error {
	index := 0
	for _, arg := range n.Args {
		if arg == nil {
			continue
		}
		child := e.ids.mintedNode(rdf.ExpressionIRI(subject, fmt.Sprintf("a%d", index)), subject, fmt.Sprintf("a%d", index))
		e.graph.Add(subject, e.sysml(pArgument), child)
		if err := e.expressionNode(child, owner, arg); err != nil {
			return err
		}
		e.constructorArgumentOwnership(subject, result, child, index, nil)
		index++
	}
	instantiated := e.invokedBehavior(owner, n)
	for i, arg := range n.NamedArgs {
		if arg.Value == nil {
			continue
		}
		child := e.ids.mintedNode(rdf.ExpressionIRI(subject, fmt.Sprintf("n%d", i)), subject, fmt.Sprintf("n%d", i))
		e.graph.Add(subject, e.sysml(pArgument), child)
		if err := e.expressionNode(child, owner, arg.Value); err != nil {
			return err
		}
		e.constructorArgumentOwnership(subject, result, child, len(n.Args)+i, e.ids.model.ConstructorNamedFeature(instantiated, arg.Name))
		e.graph.Add(child, e.sysx(xArgumentName), rdf.String(qualifiedText(arg.Name)))
	}
	return nil
}

// constructorArgumentOwnership owns one result feature of a constructor, valued by its argument; a
// named one redefines the feature it names (checkConstructorExpressionResultFeatureRedefinition).
func (e *encoder) constructorArgumentOwnership(node, result, argument rdf.Term, index int, redefined *symbols.Symbol) {
	feature := e.ids.mintedNode(rdf.ExpressionIRI(node, fmt.Sprintf("in%d", index)), node, fmt.Sprintf("in%d", index))
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
	valueMembership := e.ids.minted(rdf.OwningMembershipIRIOf(argument), argument, rdf.OwningMembershipSuffix)
	e.typed(feature, mFeature)
	e.graph.Add(feature, e.sysml(pElementID), rdf.String(rdf.LocalName(feature.Value)))
	e.graph.Add(feature, e.sysml(pDirection), rdf.String("in"))
	e.emitMembershipCore(membership, feature, result, mFeatureMembership, true)
	e.graph.Add(result, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(result, e.sysml(pOwnedMembership), membership)
	e.graph.Add(result, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(result, e.sysml(pOwnedFeature), feature)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), feature)
	if redefined != nil {
		if target := e.symbolTerm(redefined); target.IsIRI() {
			spec, _ := e.relationshipSpec(feature, ast.RelRedefines, 1, 0)
			e.emitRelationship(feature, target, spec)
		}
	}
	e.graph.Add(feature, e.sysml(pOwnedRelationship), valueMembership)
	e.graph.Add(feature, e.sysml(pOwnedMembership), valueMembership)
	e.emitMembershipCore(valueMembership, argument, feature, mFeatureValue, true)
	e.graph.Add(valueMembership, e.sysml(pFeatureWithValue), feature)
	e.graph.Add(valueMembership, e.sysml(pValue), argument)
	e.graph.Add(argument, e.sysml(pOwner), feature)
	e.graph.Add(argument, e.sysml(pOwningRelationship), valueMembership)
	e.graph.Add(argument, e.sysml(pOwningMembership), valueMembership)
}

// expressionOperands emits the operands and stored properties of one expression node.
func (e *encoder) expressionOperands(subject rdf.Term, owner string, node ast.Node) error {
	switch n := node.(type) {
	case *ast.LiteralBool:
		e.graph.Add(subject, e.sysml(pValue), rdf.Bool(n.Value))

	case *ast.LiteralString:
		e.graph.Add(subject, e.sysml(pValue), rdf.String(source.StringValue(n.Value)))

	case *ast.LiteralInteger:
		e.graph.Add(subject, e.sysml(pValue), rdf.TypedLiteral(n.Value, rdf.XSD+"integer"))

	case *ast.LiteralReal:
		literal, err := exactRealLiteral(n.Value)
		if err != nil {
			return &UnsupportedError{What: fmt.Sprintf("the rational literal %s at %s", n.Value, e.where(n)), Note: err.Error()}
		}
		e.graph.Add(subject, e.sysml(pValue), literal)

	case *ast.QualifiedName:
		// A position whose notation is a bare name holds the feature it names.
		e.featureReferent(subject, e.reference(n))

	case *ast.FeatureReference:
		e.featureReferent(subject, e.reference(n.Name))

	case *ast.OperatorExpr:
		e.graph.Add(subject, e.sysml(pOperator), rdf.String(n.Operator.String()))
		operands := n.Operands
		typeResult := ast.ExpressionTypeResult(n)
		if typeResult != nil && n.Operator == ast.OpAll {
			// `all T` has no operand: T types its result (KerML.xtext ExtentExpression).
			operands = nil
		}
		if err := e.arguments(subject, owner, operands, true); err != nil {
			return err
		}
		if typeResult != nil {
			e.graph.Add(subject, e.sysx(xTypeArgument), e.reference(typeResult))
		} else if n.TypeRef != nil {
			e.typeArgument(subject, n.TypeRef, len(n.Operands))
		}

	case *ast.CastExpr:
		// `(as T[m])` is the classification operator with a type argument only,
		// its multiplicity written as bounds the way a usage's is.
		e.graph.Add(subject, e.sysml(pOperator), rdf.String(ast.OpAs.String()))
		e.graph.Add(subject, e.sysx(xTypeArgument), e.reference(n.TargetType))
		return e.multiplicity(subject, owner, n.Multiplicity)

	case *ast.FeatureChainExpr:
		// A feature chain expression is the `.` operator applied (KerML 1.0 § 8.3.4.8.4).
		e.graph.Add(subject, e.sysml(pOperator), rdf.String("."))
		source, links := ast.FeatureChainLinks(n)
		if err := e.arguments(subject, owner, []ast.Node{source}, true); err != nil {
			return err
		}
		if len(links) > 1 || qualifiedNameHasChain(n.Member) {
			// The names chained after the first are the chain feature the expression
			// owns through an OwningMembership (KerML 8.2.5.8.2 OwnedFeatureChainMember).
			chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, "targetFeature"), subject, "targetFeature")
			e.typed(chain, mFeature)
			e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
			if len(links) > 1 {
				e.featureChainings(chain, e.writtenChainReferences(links))
			} else {
				e.featureChainings(chain, e.qualifiedChainReferences(n.Member))
			}
			membership := e.ids.minted(rdf.OwningMembershipIRIOf(chain), chain, rdf.OwningMembershipSuffix)
			e.emitMembershipCore(membership, chain, subject, mOwningMembership, true)
			e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
			e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
			e.graph.Add(subject, e.sysml(pTargetFeature), chain)
		} else {
			// A named member is the memberElement of a Membership the expression
			// owns (FeatureChainMember); targetFeature is derived from it.
			target := e.reference(n.Member)
			e.referenceMembershipAt(subject, target, e.referentMembershipNode(subject, "targetFeature"))
			e.graph.Add(subject, e.sysml(pTargetFeature), target)
		}

	case *ast.IndexExpr:
		operator := opAt
		if n.Bracket {
			operator = opIndex
		}
		e.graph.Add(subject, e.sysml(pOperator), rdf.String(operator))
		return e.arguments(subject, owner, []ast.Node{n.Operand, n.Index}, true)

	case *ast.InvocationExpr:
		return e.invocation(subject, owner, n.Type, n.Operand, n.Args, n.NamedArgs, n.BareArgument)

	case *ast.ConstructorExpr:
		// The arguments are the features its result owns, written after it (constructorArguments).
		return e.invocation(subject, owner, n.Type, nil, nil, nil, false)

	case *ast.CollectExpr:
		return e.arguments(subject, owner, []ast.Node{n.Operand, n.Body}, true)

	case *ast.SelectExpr:
		return e.arguments(subject, owner, []ast.Node{n.Operand, n.Body}, true)

	case *ast.SequenceExpr:
		e.graph.Add(subject, e.sysml(pOperator), rdf.String(opSequence))
		if tail := ast.SequenceTail(n); tail != nil {
			// `,` is binary: `a, b, c` applies it to a and to the `,` of the rest (KerML 8.2.5.8.2).
			rest := e.ids.mintedNode(rdf.ExpressionIRI(subject, "a1"), subject, "a1")
			e.graph.Add(rest, e.sysx(xIsSequenceTail), rdf.Bool(true))
			return e.arguments(subject, owner, []ast.Node{n.Elements[0], tail}, true)
		}
		return e.arguments(subject, owner, n.Elements, true)

	case *ast.MetadataAccessExpr:
		// The element read is the memberElement of a Membership the expression owns
		// (KerML.xtext MetadataAccessExpression `ownedRelationship += ElementReferenceMember`);
		// referencedElement is derived from it (validateMetadataAccessExpressionReferencedElement).
		target := e.reference(n.Ref)
		e.referenceMembership(subject, target, "function")
		e.graph.Add(subject, e.sysml(pReferencedElement), target)

	case *ast.BodyExpr:
		return e.bodyExpression(subject, owner, n)

	case *ast.TimeEvent:
		kind := "after"
		if n.Absolute {
			kind = "at"
		}
		e.graph.Add(subject, e.sysml(pKind), rdf.String(kind))
		return e.arguments(subject, owner, []ast.Node{n.Duration}, false)

	case *ast.ChangeEvent:
		e.graph.Add(subject, e.sysml(pKind), rdf.String("when"))
		return e.changeArgument(subject, owner, n.Condition)
	}
	return nil
}

// changeArgument emits the argument of a `when` trigger as the pilot does
// (SysML.xtext ArgumentExpressionMember): a FeatureReferenceExpression whose
// referent is the condition it owns through a FeatureMembership.
func (e *encoder) changeArgument(subject rdf.Term, owner string, condition ast.Node) error {
	if condition == nil {
		return nil
	}
	argument := e.ids.mintedNode(rdf.ExpressionIRI(subject, "a0"), subject, "a0")
	e.graph.Add(argument, e.sysx(xSourceText), rdf.String(e.text(condition)))
	e.graph.Add(argument, e.sysml(pElementID), rdf.String(rdf.LocalName(argument.Value)))
	e.typed(argument, mFeatureReference)
	target := e.ids.mintedNode(rdf.ExpressionIRI(argument, "change"), argument, "change")
	if err := e.expressionNode(target, owner, condition); err != nil {
		return err
	}
	e.graph.Add(argument, e.sysml(pReferent), target)
	e.bodyMembership(argument, target, mFeatureMembership)
	e.resultParameter(argument)
	e.graph.Add(subject, e.sysml(pArgument), argument)
	return e.expressionOperandOwnership(subject, argument, 0, false)
}

// bodyExpression emits `{ in x; ... result }` as the pilot does (KerMLExpressions
// BodyExpression): a FeatureReferenceExpression whose referent is the body
// Expression it owns through a FeatureMembership. The body declares its
// parameters and members through memberships and its result through a
// ResultExpressionMembership; sysx:hasBody marks it even when it declares nothing.
func (e *encoder) bodyExpression(subject rdf.Term, owner string, n *ast.BodyExpr) error {
	body := e.ids.mintedNode(rdf.ExpressionIRI(subject, "body"), subject, "body")
	e.typed(body, mExpression)
	e.graph.Add(body, e.sysml(pElementID), rdf.String(rdf.LocalName(body.Value)))
	e.graph.Add(subject, e.sysml(pReferent), body)
	e.bodyMembership(subject, body, mFeatureMembership)
	e.graph.Add(body, e.sysx(xHasBody), rdf.Bool(true))
	// The parts keep the ids they had off the reference node, so an id form
	// does not move with the body node between them.
	if err := e.bodyDeclarations(body, subject, owner, n, n.Params, n.Members); err != nil {
		return err
	}
	if n.Result != nil {
		result := e.ids.mintedNode(rdf.ExpressionIRI(subject, "result"), subject, "result")
		e.graph.Add(body, e.sysx(xResultExpression), result)
		if err := e.expressionNode(result, owner, n.Result); err != nil {
			return err
		}
		membership := e.bodyMembership(body, result, mResultExpressionMembership)
		e.graph.Add(membership, e.sysml(pOwnedResultExpression), result)
	}
	return nil
}

// bodyMembership owns one part of an expression body through a membership of
// the given metaclass, returning the membership.
func (e *encoder) bodyMembership(owner, member rdf.Term, metaclass string) rdf.Term {
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(member), member, rdf.OwningMembershipSuffix)
	e.emitMembershipCore(membership, member, owner, metaclass, true)
	e.graph.Add(owner, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(owner, e.sysml(pOwnedMembership), membership)
	if ontology.IsAncestorOrSelf(metaclass, mFeatureMembership) {
		e.graph.Add(owner, e.sysml(pOwnedFeatureMembership), membership)
		e.graph.Add(owner, e.sysml(pOwnedFeature), member)
		e.graph.Add(membership, e.sysml(pOwnedMemberFeature), member)
	}
	return membership
}

// realDatatype is the datatype whose lexical space holds a REAL_VALUE token:
// xsd:decimal, or xsd:double when the token has an exponent.
func realDatatype(value string) string {
	if strings.ContainsAny(value, "eE") {
		return rdf.XSD + "double"
	}
	return rdf.XSD + "decimal"
}

// exactRealLiteral is the typed literal denoting exactly the Rational a decimal
// token does: the token under realDatatype where that datatype's value is the
// token's, else the same value as an xsd:decimal (`1E-1` is `0.1`).
func exactRealLiteral(token string) (rdf.Term, error) {
	datatype := realDatatype(token)
	if datatype == rdf.XSD+"decimal" {
		return rdf.TypedLiteral(token, datatype), nil
	}
	exact, err := semantics.ParseRational(strings.TrimPrefix(token, "+"), semantics.DefaultMaxIntegerBits)
	if err != nil {
		return rdf.Term{}, err
	}
	if _, ok := exact.BinaryExact(); ok {
		return rdf.TypedLiteral(token, datatype), nil
	}
	return rdf.TypedLiteral(decimalText(exact.Rat(), decimalPlaces(token)), rdf.XSD+"decimal"), nil
}

// decimalPlaces bounds the fraction digits the decimal a token denotes needs.
func decimalPlaces(token string) int {
	mantissa, exponent, _ := strings.Cut(strings.ToLower(token), "e")
	_, fraction, _ := strings.Cut(mantissa, ".")
	e, _ := strconv.Atoi(exponent)
	return max(len(fraction)-e, 1)
}

// decimalText spells a terminating r with at most places fraction digits,
// trailing zeros dropped but for the one after the point.
func decimalText(r *big.Rat, places int) string {
	text := strings.TrimRight(r.FloatString(places), "0")
	if strings.HasSuffix(text, ".") {
		text += "0"
	}
	return text
}

// binaryLiteralText is the token a binary xsd:double or xsd:float literal
// denotes exactly: its own lexical form where that is its value, else the
// exact decimal of the binary value (`"0.1"^^xsd:float` is 0.100000001490116119384765625).
func binaryLiteralText(term rdf.Term) string {
	bits := 64
	switch term.Datatype() {
	case rdf.XSD + "double":
	case rdf.XSD + "float":
		bits = 32
	default:
		return term.Value
	}
	binary, err := strconv.ParseFloat(term.Value, bits)
	if math.IsInf(binary, 0) || math.IsNaN(binary) || (err != nil && !errors.Is(err, strconv.ErrRange)) {
		return term.Value
	}
	value := new(big.Rat).SetFloat64(binary)
	if exact, err := semantics.ParseRational(term.Value, semantics.DefaultMaxIntegerBits); err == nil && exact.Rat().Cmp(value) == 0 {
		return term.Value
	}
	return decimalText(value, max(int(value.Denom().TrailingZeroBits()), 1)) // #nosec G115 -- a trailing-zero count fits
}

func (e *encoder) typed(subject rdf.Term, metaclass string) {
	e.graph.Add(subject, rdf.IRI(rdf.RDFType), rdf.SysMLTerm(metaclass))
}

// expressionMetaclass is the metaclass an expression node is typed with. A shape
// this mapping does not decompose still states it is an expression.
func expressionMetaclass(node ast.Node) string {
	switch n := node.(type) {
	case *ast.LiteralBool:
		return mLiteralBoolean
	case *ast.LiteralString:
		return mLiteralString
	case *ast.LiteralInteger:
		return mLiteralInteger
	case *ast.LiteralReal:
		return mLiteralRational
	case *ast.LiteralInfinity:
		return mLiteralInfinity
	case *ast.NullExpr:
		return mNullExpression
	case *ast.QualifiedName, *ast.FeatureReference, *ast.BodyExpr:
		return mFeatureReference
	case *ast.OperatorExpr, *ast.CastExpr, *ast.SequenceExpr:
		return mOperator
	case *ast.IndexExpr:
		// `x[i]` is the `[` operator; only `x#(i)` is an IndexExpression.
		if n.Bracket {
			return mOperator
		}
		return mIndex
	case *ast.FeatureChainExpr:
		return mFeatureChain
	case *ast.InvocationExpr:
		return mInvocation
	case *ast.ConstructorExpr:
		return mConstructor
	case *ast.CollectExpr:
		return mCollect
	case *ast.SelectExpr:
		return mSelect
	case *ast.MetadataAccessExpr:
		return mMetadataAccess
	case *ast.TimeEvent, *ast.ChangeEvent:
		return mTriggerInvocation
	}
	return mExpression
}

// bodyDeclarations emits what an expression body declares ahead of its result,
// parameters and members alike, indexed in the one order they were written.
// The body owns them; their ids are minted off base.
func (e *encoder) bodyDeclarations(subject, base rdf.Term, owner string, body *ast.BodyExpr, params []ast.BodyParam, members []ast.Node) error {
	for _, decl := range ast.BodyDeclarations(params, members) {
		var err error
		if decl.Param != nil {
			err = e.bodyParameter(subject, base, owner, body, decl.Index, *decl.Param)
		} else {
			err = e.bodyMember(subject, base, owner, decl.Index, decl.Member)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// bodyParameter emits one parameter of an expression body as a node of its
// own, so its type, value and bounds are structure, not text.
func (e *encoder) bodyParameter(subject, base rdf.Term, owner string, body *ast.BodyExpr, index int, param ast.BodyParam) error {
	node := e.ids.mintedNode(rdf.ExpressionIRI(base, fmt.Sprintf("in%d", index)), base, fmt.Sprintf("in%d", index))
	e.graph.Add(subject, e.sysx(xBodyParameter), node)
	e.graph.Add(node, rdf.IRI(rdf.RDFType), rdf.SysMLTerm(keywordMetaclass["ref"]))
	e.graph.Add(node, e.sysml(pElementID), rdf.String(rdf.LocalName(node.Value)))
	e.graph.Add(node, e.sysx(xMemberIndex), rdf.Int(index))
	e.graph.Add(node, e.sysml(pDirection), rdf.String(directionKeyword(ast.DirIn)))
	e.name(node, param.Name, source.Span{})
	// The parameter's symbol derives its variability; a body it declares as its
	// node is looked up by the parameter's name (deriveUsageMayTimeVary).
	var variable, timeVarying bool
	if sym := e.ids.bodyParamSym[body][param.Name]; sym != nil {
		variable, timeVarying = e.ids.model.FeatureIsVariable(sym), e.ids.model.UsageMayTimeVary(sym)
	}
	e.flags(node, []boolProperty{{"isReference", param.IsReference}, {"isVariable", variable}, {"mayTimeVary", timeVarying}})
	if param.Type != nil {
		e.headRelationship(node, ast.RelTyping, e.reference(param.Type), param.Type)
	}
	// `in p : A, ~B` types the parameter by B's conjugate, as a usage's `: ~B` does.
	if slices.ContainsFunc(param.Relationships, func(rel *ast.Relationship) bool { return rel.Kind == ast.RelTyping && rel.Conjugated }) {
		e.graph.Add(node, e.sysx(xConjugatedTyping), rdf.Bool(true))
	}
	e.relationships(node, owner, param.Relationships)
	// Both notations override KerMLExpressions' ExpressionBody with a type
	// body (KerML.xtext FunctionBodyPart, SysML.xtext CalculationBody), whose
	// `in` feature is a FeatureMember: a FeatureMembership, as the pilot writes.
	e.bodyMembership(subject, node, mFeatureMembership)
	if err := e.multiplicity(node, owner, param.Multiplicity); err != nil {
		return err
	}
	if err := e.expression(node, e.sysml(pValue), pValue, owner, param.Value); err != nil {
		return err
	}
	if param.HasBody && len(param.Members) == 0 {
		// Members state a body; an empty one is stated, so `in k {}` is written back as it was.
		e.graph.Add(node, e.sysx(xHasBody), rdf.Bool(true))
	}
	return e.bodyDeclarations(node, node, owner, nil, nil, param.Members)
}

// bodyMember emits one declaration of an expression body as the member it is:
// positioned by the body, with no qualified name or namespace of its own.
func (e *encoder) bodyMember(subject, base rdf.Term, owner string, index int, member ast.Node) error {
	node, visibility := naming.UnwrapMember(member)
	if node == nil {
		return &UnsupportedError{
			What: fmt.Sprintf("the empty member at %s", e.where(member)),
			Note: "a membership in an expression body declares the member it holds",
		}
	}
	local := e.ids.mintedNode(rdf.ExpressionIRI(base, fmt.Sprintf("m%d", index)), base, fmt.Sprintf("m%d", index))
	e.graph.Add(subject, e.sysx(xBodyMember), local)
	if err := e.encodeMember(memberHead{node: node, visibility: visibility, index: index, inline: true, local: local}, owner); err != nil {
		return err
	}
	metaclass := mOwningMembership
	switch {
	case ast.IsExpression(node):
		metaclass = mResultExpressionMembership
	case ontology.IsAncestorOrSelf(e.metaclassOf(local), mFeature):
		metaclass = mFeatureMembership
	}
	membership := e.bodyMembership(subject, local, metaclass)
	if metaclass == mResultExpressionMembership {
		e.graph.Add(membership, e.sysml(pOwnedResultExpression), local)
	}
	return nil
}

// arguments emits the operands of an expression, each carrying the position it
// was written in: RDF states no order between the objects of one property. An
// operator's operand is a private parameter, an invocation's argument a public one
// (the pilot's OperandEList states the first; its ArgumentMember leaves the second).
func (e *encoder) arguments(subject rdf.Term, owner string, args []ast.Node, private bool) error {
	return e.argumentsFrom(subject, owner, args, 0, private)
}

// argumentsFrom emits args as the operands numbered from first onwards.
func (e *encoder) argumentsFrom(subject rdf.Term, owner string, args []ast.Node, first int, private bool) error {
	for i, arg := range args {
		if arg == nil {
			continue
		}
		child := e.ids.mintedNode(rdf.ExpressionIRI(subject, fmt.Sprintf("a%d", i)), subject, fmt.Sprintf("a%d", i))
		e.graph.Add(subject, e.sysml(pArgument), child)
		if err := e.expressionNode(child, owner, arg); err != nil {
			return err
		}
		if err := e.expressionOperandOwnership(subject, child, first+i, private); err != nil {
			return err
		}
	}
	return nil
}

// typeArgument states the type a classification operator tests: collapsed as
// sysx:typeArgument and, as the pilot writes it (SysML.xtext TypeReferenceMember),
// as an in parameter typed by that type with no value.
func (e *encoder) typeArgument(subject rdf.Term, typeRef *ast.QualifiedName, index int) {
	target := e.reference(typeRef)
	e.graph.Add(subject, e.sysx(xTypeArgument), target)
	if !target.IsIRI() {
		return
	}
	parameter := e.ids.mintedNode(rdf.ExpressionIRI(subject, fmt.Sprintf("in%d", index)), subject, fmt.Sprintf("in%d", index))
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(parameter), parameter, rdf.OwningMembershipSuffix)
	e.typed(parameter, mFeature)
	e.graph.Add(parameter, e.sysml(pElementID), rdf.String(rdf.LocalName(parameter.Value)))
	e.graph.Add(parameter, e.sysml(pDirection), rdf.String("in"))
	e.emitMembershipCore(membership, parameter, subject, mParameterMembership, true)
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeature), parameter)
	e.graph.Add(subject, e.sysml(pParameter), parameter)
	e.graph.Add(subject, e.sysml(pInput), parameter)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), parameter)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), parameter)
	spec, _ := e.relationshipSpec(parameter, ast.RelTyping, 1, 0)
	e.emitRelationship(parameter, target, spec)
}

// invocation emits the parts an invocation and a constructor share: the function
// invoked, the receiver of a `->` form, and the arguments. The receiver is the
// first argument (KerML 8.2.5.8.4: `x->f(a)` is `f(x, a)`), kept apart as
// sysml:operand so the arrow spelling survives.
func (e *encoder) invocation(subject rdf.Term, owner string, function *ast.QualifiedName, operand ast.Node, args []ast.Node, named []ast.NamedArg, bare bool) error {
	if function != nil {
		e.graph.Add(subject, e.sysml(pFunction), e.calleeReference(function))
		e.calleeMembership(subject, function)
	} else if links := ast.ReceiverChain(operand); links != nil {
		// `q.p.f(1)` instantiates the chain its receiver spells (KerML 8.2.5.8.3
		// InstantiatedTypeMember → OwnedFeatureChainMember, 8.3.4.8.8).
		e.receiverChainCallee(subject, links)
		operand = nil
	}
	first := 0
	if operand != nil {
		receiver := e.ids.mintedNode(rdf.ExpressionIRI(subject, "operand"), subject, "operand")
		e.graph.Add(subject, e.sysml(pOperand), receiver)
		if err := e.expressionNode(receiver, owner, operand); err != nil {
			return err
		}
		if function != nil {
			// The receiver of `x->f(…)` is an operand (KerMLExpressions.xtext
			// `InvocationExpression.operand += current`), private like an operator's.
			if err := e.expressionOperandOwnership(subject, receiver, 0, true); err != nil {
				return err
			}
			first = 1
		}
	}
	if err := e.argumentsFrom(subject, owner, args, first, bare); err != nil {
		return err
	}
	first += len(args)
	for i, arg := range named {
		if arg.Value == nil {
			continue
		}
		child := e.ids.mintedNode(rdf.ExpressionIRI(subject, fmt.Sprintf("n%d", i)), subject, fmt.Sprintf("n%d", i))
		e.graph.Add(subject, e.sysml(pArgument), child)
		if err := e.expressionNode(child, owner, arg.Value); err != nil {
			return err
		}
		if err := e.expressionOperandOwnership(subject, child, first+i, false); err != nil {
			return err
		}
		e.graph.Add(child, e.sysx(xArgumentName), rdf.String(qualifiedText(arg.Name)))
	}
	return nil
}

// unboundParameters lists under parameter the callee's parameters no argument binds and
// no owned feature redefines, the `in` ones under input too (KerML 8.3.4.8.8), after the result as the pilot orders them.
func (e *encoder) unboundParameters(subject rdf.Term, owner string, node ast.Node) {
	var (
		operand ast.Node
		args    []ast.Node
		named   []ast.NamedArg
	)
	switch n := node.(type) {
	case *ast.InvocationExpr:
		operand, args, named = n.Operand, n.Args, n.NamedArgs
		if n.Type == nil {
			operand = nil
		}
	case *ast.ConstructorExpr:
		args, named = n.Args, n.NamedArgs
	default:
		return
	}
	callee := e.invokedBehavior(owner, node)
	if callee == nil {
		return
	}
	positional := len(args)
	if operand != nil {
		positional++
	}
	bound := make(map[string]bool, len(named))
	for _, arg := range named {
		if name, ok := e.ids.model.BoundParameter(callee.Scope, callee, arg.Name); ok {
			bound[name] = true
		}
	}
	boundSymbols := make(map[*symbols.Symbol]bool, positional+len(bound))
	for i, p := range e.ids.model.SignatureParametersOf(callee) {
		if i < positional || bound[p.Name] {
			boundSymbols[p.Symbol] = true
		}
	}
	emit := func(sym *symbols.Symbol, input bool) {
		if sym == nil || boundSymbols[sym] {
			return
		}
		term := e.symbolTerm(sym)
		if !term.IsIRI() {
			return
		}
		e.graph.Add(subject, e.sysml(pParameter), term)
		if input {
			e.graph.Add(subject, e.sysml(pInput), term)
		}
	}
	// A requirement's or case's subject is its first input parameter (SysML v2 §7.19.1, §7.20.1).
	emit(e.ids.model.SubjectParameterOf(callee), true)
	for _, p := range e.ids.model.BehaviorParametersOf(callee) {
		if !p.IsResult {
			emit(p.Symbol, p.Direction == ast.DirIn || p.Direction == ast.DirInOut)
		}
	}
}

// invokedBehavior is the behavior an invocation calls: the overload the checker selects by its arguments
// among those its name denotes from the owner's scope, or the one Function typing a receiver chain's final link.
func (e *encoder) invokedBehavior(owner string, node ast.Node) *symbols.Symbol {
	if e.ids.model == nil {
		return nil
	}
	switch n := node.(type) {
	case *ast.InvocationExpr:
		if n.Type == nil {
			return e.receiverChainFunction(ast.ReceiverChain(n.Operand))
		}
		scope := e.callSiteScope(owner, n.Type)
		if scope == nil {
			return nil
		}
		return passes.SelectInvocation(e.res, e.ids.model, scope, n, semantics.PerformsBehavior).Selected
	case *ast.ConstructorExpr:
		if n.Type == nil {
			return nil
		}
		if callee, ok := e.res.PartSymbol(n.Type, len(n.Type.Parts)-1); ok {
			return callee
		}
	}
	return nil
}

// callSiteScope is the scope the walk read an invocation's name in; before any walk, the owner's
// declaring scope (a value resolves there, not among the owner's members), else the first referent's.
func (e *encoder) callSiteScope(owner string, function *ast.QualifiedName) *symbols.Scope {
	if scope, ok := e.res.InvocationScope(function); ok {
		return scope
	}
	if sym := e.ids.symByFQN[owner]; sym != nil && sym.OwnerScope != nil {
		return sym.OwnerScope
	}
	if sym, ok := e.res.PartSymbol(function, len(function.Parts)-1); ok && sym != nil {
		return sym.OwnerScope
	}
	return nil
}

// receiverChainFunction is the Function a receiver chain's final link is or is typed by, when it is one.
func (e *encoder) receiverChainFunction(links []*ast.QualifiedName) *symbols.Symbol {
	if len(links) == 0 {
		return nil
	}
	last := links[len(links)-1]
	final, ok := e.res.PartSymbol(last, len(last.Parts)-1)
	if !ok || final == nil {
		return nil
	}
	if ontology.IsAncestorOrSelf(declaredMetaclass(final.Decl, kermlSymbol(final)), "Function") {
		return final
	}
	if functions := e.ids.model.FunctionTypes(final); len(functions) == 1 {
		return functions[0]
	}
	return nil
}

// calleeReference is the collapsed function: the element it resolves to, else
// its spelling, dots kept at the chained joints so it matches the owned chain.
func (e *encoder) calleeReference(function *ast.QualifiedName) rdf.Term {
	target := e.reference(function)
	if target.IsIRI() || !qualifiedNameHasChain(function) {
		return target
	}
	return rdf.String(chainedText(function))
}

// chainedText spells a name as written: `::` between qualifying segments and
// `.` before each chained one.
func chainedText(name *ast.QualifiedName) string {
	var out strings.Builder
	if name.Global {
		out.WriteString("$::")
	}
	for i, part := range name.Parts {
		switch {
		case i == 0:
		case part.Chained:
			out.WriteString(".")
		default:
			out.WriteString("::")
		}
		out.WriteString(part.Text)
	}
	return out.String()
}

// receiverChainCallee owns the chain Feature a receiver-reached call instantiates (KerML 8.3.3.3.5)
// and states the Functions typing its final link as `function` (KerML 8.3.4.7.3, 8.3.4.8.8).
func (e *encoder) receiverChainCallee(subject rdf.Term, links []*ast.QualifiedName) {
	chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, "function"), subject, "function")
	e.typed(chain, mFeature)
	e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
	terms := e.writtenChainReferences(links)
	last := links[len(links)-1]
	final, ok := e.res.PartSymbol(last, len(last.Parts)-1)
	if !ok {
		final = nil
	}
	e.featureChainings(chain, terms)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(chain), chain, rdf.OwningMembershipSuffix)
	e.emitMembershipCore(membership, chain, subject, mOwningMembership, true)
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	for _, function := range e.typingFunctions(final, terms[len(terms)-1]) {
		e.graph.Add(subject, e.sysml(pFunction), function)
	}
}

// writtenChainReferences are the features the links of a written chain name, in order.
func (e *encoder) writtenChainReferences(links []*ast.QualifiedName) []rdf.Term {
	terms := make([]rdf.Term, len(links))
	for i, link := range links {
		sym, ok := e.res.PartSymbol(link, len(link.Parts)-1)
		terms[i] = e.linkOrText(link, sym, ok)
	}
	return terms
}

// typingFunctions: the Functions among a feature's effective types (Model.FunctionTypes), as the
// reflective `function` answers them; a Function itself types the expression directly.
func (e *encoder) typingFunctions(sym *symbols.Symbol, term rdf.Term) []rdf.Term {
	if sym == nil {
		return nil
	}
	if ontology.IsAncestorOrSelf(declaredMetaclass(sym.Decl, kermlSymbol(sym)), "Function") {
		return []rdf.Term{term}
	}
	if e.ids.model == nil {
		return nil
	}
	var out []rdf.Term
	for _, typ := range e.ids.model.FunctionTypes(sym) {
		if decl, fqn, ok := e.linked(typ, true); ok {
			out = append(out, e.ids.subjectForNode(decl, fqn))
		}
	}
	return out
}

// calleeMembership emits the relationship an invocation owns to what it
// invokes (KerML 1.0 § 8.3.4.8.7 InstantiationExpression): a Membership whose member is
// the named function (its name, where it resolves to nothing), or an
// OwningMembership owning the chain feature a dotted callee reaches.
func (e *encoder) calleeMembership(subject rdf.Term, function *ast.QualifiedName) {
	if qualifiedNameHasChain(function) {
		chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, "function"), subject, "function")
		e.typed(chain, mFeature)
		e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
		e.featureChainings(chain, e.qualifiedChainReferences(function))
		membership := e.ids.minted(rdf.OwningMembershipIRIOf(chain), chain, rdf.OwningMembershipSuffix)
		e.emitMembershipCore(membership, chain, subject, mOwningMembership, true)
		e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
		e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
		return
	}
	e.referenceMembership(subject, e.reference(function), "function")
}

// featureReferent states the Feature a FeatureReferenceExpression reads: the
// memberElement of the Membership it owns (KerML 8.2.5.8.3 FeatureReferenceMember),
// from which referent is derived (deriveFeatureReferenceExpressionReferent).
func (e *encoder) featureReferent(subject, target rdf.Term) {
	e.referenceMembershipAt(subject, target, e.referentMembershipNode(subject, "referent"))
	e.graph.Add(subject, e.sysml(pReferent), target)
}

// referentMembershipNode is the node of the Membership an expression owns to the
// feature it reaches (its referent or target feature): positioned under an
// expression node, minted beside an expression element and claimed, so a
// declared id landing on it is refused.
func (e *encoder) referentMembershipNode(subject rdf.Term, slot string) rdf.Term {
	if strings.HasPrefix(subject.Value, rdf.Expression) {
		e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
		return e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
	}
	membership := e.ids.minted(rdf.RelationshipIRI(subject, "_"+slot), subject, "_"+slot)
	if prior, taken := e.claim(membership.Value, "the "+slot+" membership of "+membership.Value); taken && e.idErr == nil {
		e.idErr = &UnsupportedError{
			What: fmt.Sprintf("the %s membership <%s>", slot, membership.Value),
			Note: fmt.Sprintf("its id lands on the same IRI as %s, and merging two elements into one subject would be a different model", prior),
		}
	}
	return membership
}

// referenceMembership owns, under an expression, the Membership whose
// memberElement is the element the expression names (KerML.xtext
// ElementReferenceMember), as the metamodel has it rather than as a collapsed edge.
// The path is the position the Membership holds under the expression's id.
func (e *encoder) referenceMembership(subject, target rdf.Term, path string) {
	e.referenceMembershipAt(subject, target, e.ids.mintedNode(rdf.ExpressionIRI(subject, path), subject, path))
}

// referenceMembershipAt emits the Membership node given, owned by the expression
// subject, whose memberElement is target.
func (e *encoder) referenceMembershipAt(subject, target, membership rdf.Term) {
	e.typed(membership, mMembership)
	e.graph.Add(membership, e.sysml(pElementID), rdf.String(rdf.LocalName(membership.Value)))
	e.graph.Add(membership, e.sysml(pMemberElement), target)
	e.graph.Add(membership, e.sysml(pOwningRelatedElement), subject)
	if target.IsIRI() {
		e.membershipEnds(membership, subject, target)
	}
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
}

// expressionOwnership owns an expression root through the position that holds it.
func (e *encoder) expressionOwnership(node, owner rdf.Term, metaclass string) error {
	if isRelationship(e.metaclassOf(owner)) {
		e.relationshipOwnership(node, owner, e.metaclassOf(owner), e.metaclassOf(node))
		return nil
	}
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(node), node, rdf.OwningMembershipSuffix)
	e.emitMembershipCore(membership, node, owner, metaclass, true)
	e.graph.Add(owner, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(owner, e.sysml(pOwnedMembership), membership)
	if metaclass == mParameterMembership {
		e.graph.Add(owner, e.sysml(pOwnedFeatureMembership), membership)
		e.graph.Add(membership, e.sysml(pOwnedMemberParameter), node)
	}
	if metaclass == mTransitionFeatureMembership {
		// A transition's guard (SysML-textual-bnf GuardExpressionMember,
		// `'if' { kind = 'guard' }`): the transition states it as its
		// guardExpression, which SysML v2 derives from this membership.
		e.graph.Add(owner, e.sysml(pOwnedFeatureMembership), membership)
		e.graph.Add(owner, e.sysml(pOwnedFeature), node)
		e.graph.Add(membership, e.sysml(pOwnedMemberFeature), node)
		e.graph.Add(membership, e.sysml(pOwningType), owner)
		e.graph.Add(membership, e.sysml(pKind), rdf.String("guard"))
		e.graph.Add(membership, e.sysml(pTransitionFeature), node)
		e.graph.Add(owner, e.sysml(pGuardExpression), node)
	}
	if metaclass == mFeatureValue {
		e.graph.Add(owner, e.sysml(pValue), node)
		e.graph.Add(membership, e.sysml(pFeatureWithValue), owner)
		e.graph.Add(membership, e.sysml(pValue), node)
		if e.graph.BoolValue(owner, rdf.SysML+pIsDefault) {
			e.graph.Add(membership, e.sysml(pIsDefault), rdf.Bool(true))
		}
		if e.graph.BoolValue(owner, rdf.SysML+pIsInitial) {
			e.graph.Add(membership, e.sysml(pIsInitial), rdf.Bool(true))
		}
	}
	return nil
}

// expressionOperandOwnership models an operand as an input parameter and value.
func (e *encoder) expressionOperandOwnership(node, operand rdf.Term, index int, private bool) error {
	parameter := e.ids.mintedNode(rdf.ExpressionIRI(node, fmt.Sprintf("in%d", index)), node, fmt.Sprintf("in%d", index))
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(parameter), parameter, rdf.OwningMembershipSuffix)
	valueMembership := e.ids.minted(rdf.OwningMembershipIRIOf(operand), operand, rdf.OwningMembershipSuffix)
	e.typed(parameter, mFeature)
	e.graph.Add(parameter, e.sysml(pElementID), rdf.String(rdf.LocalName(parameter.Value)))
	e.graph.Add(parameter, e.sysml(pDirection), rdf.String("in"))
	e.emitMembershipCore(membership, parameter, node, mParameterMembership, true)
	if private {
		e.graph.Add(membership, e.sysml(pVisibility), rdf.String("private"))
	}
	e.graph.Add(node, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(node, e.sysml(pOwnedMembership), membership)
	e.graph.Add(node, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(node, e.sysml(pOwnedFeature), parameter)
	e.graph.Add(node, e.sysml(pParameter), parameter)
	e.graph.Add(node, e.sysml(pInput), parameter)
	e.graph.Add(node, e.sysml(pArgument), operand)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), parameter)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), parameter)
	e.graph.Add(parameter, e.sysml(pOwnedRelationship), valueMembership)
	e.graph.Add(parameter, e.sysml(pOwnedMembership), valueMembership)
	e.emitMembershipCore(valueMembership, operand, parameter, mFeatureValue, true)
	e.graph.Add(valueMembership, e.sysml(pFeatureWithValue), parameter)
	e.graph.Add(valueMembership, e.sysml(pValue), operand)
	e.graph.Add(operand, e.sysml(pOwner), parameter)
	e.graph.Add(operand, e.sysml(pOwningRelationship), valueMembership)
	e.graph.Add(operand, e.sysml(pOwningMembership), valueMembership)
	return nil
}

// expressionMetaclasses are the metaclasses of an expression node, which is a
// part of an element's declaration rather than an element the printer writes.
var expressionMetaclasses = map[string]bool{
	mExpression: true, mLiteralBoolean: true, mLiteralInteger: true,
	mLiteralRational: true, mLiteralString: true, mLiteralInfinity: true,
	mNullExpression: true, mFeatureReference: true, mFeatureChain: true,
	mOperator: true, mIndex: true, mInvocation: true, mConstructor: true,
	mCollect: true, mSelect: true, mMetadataAccess: true, mTriggerInvocation: true,
	// A MultiplicityRange is a part of the feature's declaration, and a
	// Membership relates an expression to its referent: both are minted in the
	// expression namespace under the element they belong to.
	mMultiplicityRange: true, mMultiplicityClass: true, mMembership: true,
}

// isExpressionRoot reports whether the encoder mints an expr: node of this
// metaclass directly under a declared element: an expression class, the cross
// feature a connector writes at its end, an interface end's PortUsage, or its
// reference subsetting.
func isExpressionRoot(metaclass string) bool {
	return expressionMetaclasses[metaclass] || metaclass == mReferenceSubsetting ||
		metaclass == crossFeatureMetaclass(true) ||
		metaclass == crossFeatureMetaclass(false) || metaclass == mPortUsage ||
		metaclass == mFlowEnd
}

// isExpressionNode reports whether a subject is part of a declaration (an expression
// node or a body declaration): unowned, in the expression namespace or an unnamed expression class.
func (d *decoder) isExpressionNode(subject rdf.Term) bool {
	if !subject.IsIRI() || d.isNote(subject) {
		return false
	}
	if mappingExpressionBodyMemberSubject(d.graph, subject) || d.bodyMemberRelationship(subject) {
		d.expressionNodes[subject.Value] = false
		return false
	}
	if known, ok := d.expressionNodes[subject.Value]; ok {
		return known
	}
	if membership, owned := d.owningMembership[subject.Value]; owned && !d.nodeMembership[membership.iri] {
		d.expressionNodes[subject.Value] = false
		return false
	}
	known := strings.HasPrefix(subject.Value, rdf.Expression) ||
		d.nodeMemberships[subject.Value].member == subject.Value ||
		expressionMetaclasses[d.metaclass(subject)] && !hasAddress(d.graph, subject) &&
			!d.declaredMembership(subject) && !LibraryReference(d.graph, subject) ||
		d.nodeRelationship(subject) || d.nodeChain(subject)
	d.expressionNodes[subject.Value] = known
	return known
}

// nodeChain reports the unnamed chain Feature a node's relationship owns: the `a.p` a message
// end's ReferenceSubsetting refers to is part of the head that writes the end, not an element.
func (d *decoder) nodeChain(subject rdf.Term) bool {
	if d.metaclass(subject) != mFeature || d.graph.HasProperty(subject, rdf.SysML+pDeclaredName) {
		return false
	}
	relationship := firstIRI(d.graph, subject, pOwningRelationship)
	return relationship.IsIRI() && d.nodeRelationship(relationship)
}

// bodyMemberRelationship reports whether subject is a relationship element an expression body's
// member owns, which is checked against the member's collapsed properties as any member's is.
func (d *decoder) bodyMemberRelationship(subject rdf.Term) bool {
	if !impliedRelationshipMetaclasses[d.metaclass(subject)] {
		return false
	}
	owner := firstIRI(d.graph, subject, pOwningRelatedElement)
	return owner.IsIRI() && mappingExpressionBodyMemberSubject(d.graph, owner)
}

// declaredMembership reports whether a Membership is owned by a declared
// element rather than by an expression: a transition's source member, say.
func (d *decoder) declaredMembership(subject rdf.Term) bool {
	if d.metaclass(subject) != mMembership || strings.HasPrefix(subject.Value, rdf.Expression) {
		return false
	}
	owner := firstIRI(d.graph, subject, pOwningRelatedElement, pMembershipOwningNamespace, pOwner)
	// The Membership an assignment states as its written target is part of its head (assignmentTargetMember).
	if d.graph.Has(rdf.Triple{Subject: owner, Predicate: rdf.OpenSysMLTerm(xTarget), Object: subject}) {
		return false
	}
	if owner.Value == "" {
		return false
	}
	_, declared := d.byIRI[owner.Value]
	return declared && !d.isExpressionNode(owner)
}

// nodeRelationship reports whether a subject is a relationship element a node
// owns directly, such as the FeatureTyping of a feature an expression body declares.
func (d *decoder) nodeRelationship(subject rdf.Term) bool {
	if metaclass := d.metaclass(subject); !impliedRelationshipMetaclasses[metaclass] && metaclass != mFeatureChaining {
		return false
	}
	owner := firstIRI(d.graph, subject, pOwningRelatedElement, pOwner)
	return owner.IsIRI() && owner.Value != subject.Value && d.isExpressionNode(owner)
}

// ownershipPredicates are structural edges that do not form expression text.
var ownershipPredicates = func() map[string]bool {
	properties := []string{
		pOwner, pOwningRelationship, pOwningMembership, pOwnedRelationship,
		pOwnedMembership, pOwnedMember, pMemberElement, pOwnedMemberElement,
		pOwnedRelatedElement, pOwningRelatedElement, pMembershipOwningNamespace,
		pOwnedMemberFeature, pOwnedMemberParameter, pOwningType, pOwnedFeature,
		pOwnedFeatureMembership, pFeatureWithValue,
		pOwnedReferenceSubsetting, pOwnedSubsetting, pOwnedSpecialization,
		"ownedTyping", "ownedSubclassification", "ownedRedefinition",
		pConnectorEnd, pOwnedEndFeature,
		// A message end is the flow's parameter, a structural edge like the
		// connector end it replaces rather than an expression to render.
		pParameter,
		// The range a head's collapsed bounds are owned by is a structural
		// edge, not an expression-valued property to render.
		pMultiplicity, pConjugatedPortDefinition,
	}
	set := make(map[string]bool, len(properties))
	for _, property := range properties {
		set[rdf.SysML+property] = true
	}
	return set
}()

// resolveExpressions renders every element's expression-valued properties as
// notation, so the printer reads one text per property.
func (d *decoder) resolveExpressions() error {
	parents := map[string][]rdf.Term{}
	valueTargets := map[string]string{}
	directValues := map[string]rdf.Term{}
	for _, triple := range d.graph.Triples() {
		if triple.Predicate.Value == rdf.SysML+pValue {
			if _, ok := d.byIRI[triple.Subject.Value]; ok {
				directValues[triple.Subject.Value] = triple.Object
			}
		}
	}
	for _, triple := range d.graph.Triples() {
		if err := d.resolveExpression(triple, parents, valueTargets, directValues); err != nil {
			return err
		}
	}
	return d.noteSegments(parents)
}

// recordValueTarget notes the expression a feature value resolves to for owner;
// a usage and a FeatureValue stating different expressions is refused.
func (d *decoder) recordValueTarget(valueTargets map[string]string, owner, value rdf.Term) error {
	key := owner.Value + "\x00" + rdf.SysML + pValue
	if prior, exists := valueTargets[key]; exists && prior != value.Value {
		return &UnsupportedError{
			What: fmt.Sprintf("the feature value of <%s>", owner.Value),
			Note: "its usage and FeatureValue state different expressions",
		}
	}
	valueTargets[key] = value.Value
	return nil
}

// valueOwner is the feature a FeatureValue triple's value belongs to; skip
// reports a non-resolving FeatureValue or one its direct value already records.
func (d *decoder) valueOwner(triple rdf.Triple, valueTargets map[string]string, directValues map[string]rdf.Term) (owner rdf.Term, skip bool, err error) {
	if d.metaclass(triple.Subject) != mFeatureValue ||
		triple.Predicate.Value != rdf.SysML+pValue {
		return rdf.Term{}, false, nil
	}
	feature, ownerOK := d.graph.Object(triple.Subject, rdf.SysML+pFeatureWithValue)
	if !ownerOK || d.featureValues[feature.Value] != triple.Subject {
		return rdf.Term{}, true, nil
	}
	if direct, hasDirect := directValues[feature.Value]; hasDirect {
		if err := d.recordValueTarget(valueTargets, feature, triple.Object); err != nil {
			return rdf.Term{}, false, err
		}
		if direct == triple.Object {
			return rdf.Term{}, true, nil
		}
	}
	return feature, false, nil
}

// derivedConnectorFeature reports a connector's relatedFeature, sourceFeature, targetFeature and the
// relatedElement, source, target they redefine, which restate what its ends reference and carry no notation.
func (d *decoder) derivedConnectorFeature(triple rdf.Triple) bool {
	switch triple.Predicate.Value {
	case rdf.SysML + pRelatedFeature, rdf.SysML + pSourceFeature, rdf.SysML + pTargetFeature,
		rdf.SysML + pRelatedElement, rdf.SysML + pSource, rdf.SysML + pTarget:
		return ontology.IsAncestorOrSelf(d.metaclass(triple.Subject), "Connector")
	}
	return false
}

// statementPart reports whether a node is structure a statement's head writes: a flow's end, a
// parameter an assignment owns, the variable or collection parameter of a `for` loop, or a
// feature nested in one of them.
func (d *decoder) statementPart(node rdf.Term) bool {
	// An assignment's target parameter nests its feature and the feature accessed: three levels at most.
	for range 3 {
		if d.metaclass(node) == mFlowEnd {
			return true
		}
		if d.metaclass(node) == mEventOccurrenceUsage {
			membership, owner := d.ownership(node)
			return messageParameterEnd(d.metaclass(owner), d.metaclass(membership), mEventOccurrenceUsage)
		}
		if d.metaclass(node) != mReferenceUsage {
			return false
		}
		_, owner := d.ownership(node)
		if m := d.metaclass(owner); m == mAssignment || m == mForLoop || m == mWhileLoop {
			// A `for` loop's variable and collection parameter and a `loop`'s empty one are its head, as an assignment's are.
			return true
		}
		node = owner
	}
	return false
}

// ownedConnectorEnd reports a derived property (ownedElement, feature, member) restating an end the
// connector states as its connectorEnd: a structural edge the head reads, never an expression.
func (d *decoder) ownedConnectorEnd(triple rdf.Triple) bool {
	return triple.Object.IsIRI() && d.graph.BoolValue(triple.Object, rdf.SysML+pIsEnd) &&
		slices.Contains(d.graph.Objects(triple.Subject, rdf.SysML+pConnectorEnd), triple.Object)
}

// resolveExpression renders one triple's expression-valued property as notation
// on the element it belongs to.
func (d *decoder) resolveExpression(triple rdf.Triple, parents map[string][]rdf.Term, valueTargets map[string]string, directValues map[string]rdf.Term) error {
	if !d.statesExpression(triple) {
		return nil
	}
	isChain, err := d.chainFeatureTerm(triple.Object)
	if err != nil {
		return err
	}
	if isChain {
		// A chain feature is written as its `a.b.c` reference wherever the
		// property that names it is written, not as an expression.
		parents[triple.Object.Value] = append(parents[triple.Object.Value], triple.Subject)
		return d.resolveChainTarget(triple)
	}
	featureValueOwner, skip, err := d.valueOwner(triple, valueTargets, directValues)
	if err != nil || skip {
		return err
	}
	parents[triple.Object.Value] = append(parents[triple.Object.Value], triple.Subject)
	el, ok := d.byIRI[triple.Subject.Value]
	if !ok && featureValueOwner.Value != "" {
		el, ok = d.byIRI[featureValueOwner.Value]
	}
	if !ok {
		return nil
	}
	if d.isResultExpression(el) {
		// The subject is an expression node; its parts are written with it.
		return nil
	}
	if triple.Predicate.Value == rdf.OpenSysML+xRelatedFeature {
		// A connector end is refused as one before its feature is written.
		if _, err := d.endNameText(triple.Object, el); err != nil {
			return err
		}
	}
	written := el
	if transition := d.triggerTransition(el); transition != nil {
		written = transition
	}
	text, err := d.expressionOperand(triple.Object, written, positionBinding(strings.TrimPrefix(triple.Predicate.Value, rdf.SysML)))
	if err != nil {
		return err
	}
	if triple.Predicate.Value == rdf.SysML+pValue {
		owner := rdf.IRI(el.iri)
		if featureValueOwner.Value != "" {
			owner = featureValueOwner
		}
		if err := d.recordValueTarget(valueTargets, owner, triple.Object); err != nil {
			return err
		}
	}
	el.setExpression(triple.Predicate.Value, text)
	return nil
}

// statesExpression reports whether a triple's object is an expression its subject's notation
// spells, rather than structure another form of the model writes.
func (d *decoder) statesExpression(triple rdf.Triple) bool {
	if ownershipPredicates[triple.Predicate.Value] || d.nodeMembership[triple.Object.Value] {
		return false
	}
	if el, ok := d.byIRI[triple.Subject.Value]; ok && expressionMetaclasses[el.metaclass] {
		// An expression element's predicates are its structure, which its own
		// head renders whole; the collapsed head properties still resolve.
		switch triple.Predicate.Value {
		case rdf.SysML + pLowerBound, rdf.SysML + pUpperBound, rdf.SysML + pValue, rdf.SysML + pMultiplicity:
		default:
			return false
		}
	}
	if triple.Predicate.Value == rdf.SysML+pReferences &&
		d.graph.BoolValue(triple.Subject, rdf.SysML+pIsEnd) {
		return false
	}
	if d.derivedConnectorFeature(triple) {
		return false
	}
	if d.ownedConnectorEnd(triple) {
		return false
	}
	if triple.Predicate.Value == rdf.SysML+"viewCondition" || triple.Predicate.Value == rdf.SysML+"filterCondition" {
		if owner, ok := d.graph.Object(triple.Object, rdf.SysML+pOwningMembership); ok && d.filterMember(owner) {
			// A view's derived viewCondition, and a package's filterCondition, restate the
			// condition their `filter` member writes.
			return false
		}
	}
	if triple.Predicate.Value == rdf.SysML+pLoopVariable {
		// A `for` loop's variable is the feature its head declares, not an expression.
		return false
	}
	if el, ok := d.byIRI[triple.Subject.Value]; ok && el.inExpression && triple.Predicate.Value == rdf.OpenSysML+xBodyMember {
		// What an expression body's member declares in its own body is written with the member.
		return false
	}
	if !d.isExpressionNode(triple.Object) {
		return false
	}
	if ontology.IsAncestorOrSelf(d.metaclass(triple.Object), mMembership) && triple.Predicate.Value != rdf.OpenSysML+xTarget {
		// A membership is an ownership edge under every derived list restating it, never a value:
		// only the one an assignment states as its written target is text (assignmentTargetMember).
		return false
	}
	if triple.Predicate.Value == rdf.SysML+pPayloadArgument && d.metaclass(triple.Subject) == mAcceptAction {
		if accepter, ok := d.byIRI[triple.Subject.Value]; ok && d.restatesPayloadValue(accepter, triple.Object) {
			// The payload parameter writes the trigger an accept's derived payloadArgument restates.
			return false
		}
	}
	if d.statementPart(triple.Object) {
		// An assignment's parameter and a flow's end are the statement's structure, which the
		// lists deriving them restate: no property holding one is an expression to render.
		return false
	}
	return true
}

// resolveChainTarget records the chain an assignment owns as its written target: the text
// after its base. A chain any other property names is written as its reference there.
func (d *decoder) resolveChainTarget(triple rdf.Triple) error {
	el, ok := d.byIRI[triple.Subject.Value]
	if !ok || triple.Predicate.Value != rdf.OpenSysML+xTarget {
		return nil
	}
	text, kept := d.expressionText(triple.Object)
	if !kept {
		var err error
		if text, err = d.referenceName(triple.Object, el); err != nil {
			return err
		}
	}
	el.setExpression(triple.Predicate.Value, text)
	return nil
}

// setExpression records the notation of the expression el states under predicate.
func (el *element) setExpression(predicate, text string) {
	if el.expressions == nil {
		el.expressions = map[string]string{}
	}
	el.expressions[predicate] = text
}

// noteSegments records in wanted the element every feature chain reaches, kept
// notation included, so chooseNames checks the segment reads as it there.
func (d *decoder) noteSegments(parents map[string][]rdf.Term) error {
	for _, node := range d.graph.Subjects() {
		if err := d.noteSegment(node, parents); err != nil {
			return err
		}
	}
	return nil
}

// noteSegment records every feature chain segment node reaches in wanted, and
// every segment of a flow end, which its FlowFeature ends.
func (d *decoder) noteSegment(node rdf.Term, parents map[string][]rdf.Term) error {
	if d.metaclass(node) == mFlowEnd {
		return d.noteFlowEnd(node)
	}
	if d.metaclass(node) == mFeatureChaining {
		// One link of a chain, which is noted whole from the feature owning it.
		return nil
	}
	segments, err := d.chainSegments(node)
	if err != nil {
		return err
	}
	if d.assignmentTargetLink(node) {
		return nil
	}
	member, written := d.assignmentTargetMember(node)
	if d.metaclass(node) != mFeatureChain && !written && len(segments) == 0 {
		return nil
	}
	owners := d.segmentOwners(node, parents, segments)
	if len(owners) == 0 {
		return nil
	}
	object, ok := d.graph.Object(node, rdf.SysML+pTargetFeature)
	if written {
		object, ok = member, true
	}
	if ok && object.IsIRI() {
		if chained, err := d.chainFeatureTerm(object); err != nil || chained {
			// The chain a feature chain expression owns is noted as the chain it is.
			return err
		}
		if _, implied := d.impliedMemberName(object); implied {
			// A member its owner's notation implies is written by its name alone.
			return nil
		}
		target, name, err := d.namedMember(object)
		if err != nil {
			return err
		}
		d.recordSegment(d.operandElement(node), name, target.qname, owners)
		return nil
	}
	operand := d.chainSourceElement(node)
	if operand == "" {
		operand = d.chainOperand(node)
	}
	for _, segment := range segments {
		if segment.IsLiteral() {
			operand = ""
			continue
		}
		if local, ok := d.localName(segment); ok {
			// A feature a body or loop head declares is written by its name alone.
			operand = local
			continue
		}
		target, name, err := d.namedMember(segment)
		if err != nil {
			return err
		}
		d.recordSegment(operand, name, target.qname, owners)
		operand = target.qname
	}
	return nil
}

// noteFlowEnd records the segments a flow end is written as in the connector
// that owns it.
func (d *decoder) noteFlowEnd(end rdf.Term) error {
	connector, ok := d.graph.Object(end, rdf.SysML+pOwner)
	if !ok {
		return nil
	}
	owner, ok := d.byIRI[connector.Value]
	if !ok {
		return nil
	}
	segments, err := d.flowEndSegments(end, owner)
	if err != nil {
		return err
	}
	operand := ""
	for _, segment := range segments {
		if segment.IsLiteral() {
			operand = ""
			continue
		}
		if local, ok := d.localName(segment); ok {
			// A feature a body or loop head declares is written by its name alone.
			operand = local
			continue
		}
		target, name, err := d.namedMember(segment)
		if err != nil {
			return err
		}
		d.recordSegment(operand, name, target.qname, []*element{owner})
		operand = target.qname
	}
	return nil
}

// segmentOwners is the elements a chain is written in: its expression owners,
// or the connector owning a structural end chain's end.
func (d *decoder) segmentOwners(node rdf.Term, parents map[string][]rdf.Term, segments []rdf.Term) []*element {
	owners := d.expressionOwners(node, parents)
	if len(owners) > 0 || len(segments) == 0 {
		return owners
	}
	if end, ok := d.graph.Object(node, rdf.SysML+pOwner); ok {
		if subject, ok := d.graph.Object(end, rdf.SysML+pOwner); ok {
			if owner, ok := d.byIRI[subject.Value]; ok {
				owners = []*element{owner}
			}
		}
	}
	return owners
}

// recordSegment notes one chain segment in each owning element.
func (d *decoder) recordSegment(operand, name, target string, owners []*element) {
	for _, in := range owners {
		d.wanted.segments[segmentKey{member: d.writtenQName(in), operand: operand, name: name, target: target}] = true
	}
}

// realValueText spells a number as a REAL_VALUE token (`3` becomes `3.0`);
// a signed or non-finite form has no such token.
func realValueText(lexical string) (string, bool) {
	if lexer.IsRealValue(lexical) {
		return lexical, true
	}
	mantissa, exponent := lexical, ""
	if i := strings.IndexAny(lexical, "eE"); i >= 0 {
		mantissa, exponent = lexical[:i], lexical[i:]
	}
	switch {
	case lexer.IsDecimalValue(mantissa):
		mantissa += ".0"
	case lexer.IsDecimalValue(strings.TrimSuffix(mantissa, ".")):
		mantissa += "0"
	default:
		return "", false
	}
	text := mantissa + exponent
	return text, lexer.IsRealValue(text)
}

// segmentName renders the segment a chain written in `in` reaches: a literal as
// written, an IRI as its element's own name, qualified as chooseNames chose
// where that name alone reads as another element after the operand.
func (d *decoder) segmentName(chain, term rdf.Term, in *element) (string, error) {
	if term.IsLiteral() {
		if term.Datatype() == rdf.OpenSysML+dtExpression {
			return term.Value, nil
		}
		return qualifiedNameText(term.Value), nil
	}
	operand := d.operandElement(chain)
	if chained, err := d.chainFeatureTerm(term); err != nil {
		return "", err
	} else if chained {
		return d.chainSegmentNames(operand, term, in)
	}
	text, _, err := d.segmentNameAfter(operand, term, in)
	return text, err
}

// segmentNameAfter is segmentName for a segment read after the element operand names, with
// the element the segment reaches, which the segment after it is read in.
func (d *decoder) segmentNameAfter(operand string, term rdf.Term, in *element) (text, reached string, err error) {
	if implied, ok, err := d.impliedSegmentName(operand, term, in); ok || err != nil {
		return implied, "", err
	}
	target, name, err := d.namedMember(term)
	if err != nil {
		return "", "", err
	}
	if d.names != nil {
		key := segmentKey{member: d.writtenQName(in), operand: operand, name: name, target: target.qname}
		if spelling, ok := d.names.segments[key]; ok {
			return qualifiedNameText(spelling), target.qname, nil
		}
	}
	return nameText(name), target.qname, nil
}

// impliedSegmentName writes a segment naming a member its owner's notation implies: as in reads
// it at a chain's root, and after an operand by the spelling chosen to read as it there.
func (d *decoder) impliedSegmentName(operand string, term rdf.Term, in *element) (string, bool, error) {
	name, ok := d.impliedMemberName(term)
	if !ok {
		return "", false, nil
	}
	if d.flowEndFeature(term) {
		return nameText(name), true, nil
	}
	if operand == "" {
		text, err := d.impliedReferenceName(term, name, in)
		return text, err == nil, err
	}
	target, err := d.impliedMemberKey(term, name)
	if err != nil {
		return "", false, err
	}
	d.recordSegment(operand, name, target, []*element{in})
	if d.names != nil {
		key := segmentKey{member: d.writtenQName(in), operand: operand, name: name, target: target}
		if spelling, ok := d.names.segments[key]; ok {
			return qualifiedNameText(spelling), true, nil
		}
	}
	return nameText(name), true, nil
}

// impliedMemberKey names the implied member term as its owner's member of that name, which is what
// the spelling chosen for a segment is checked to read as (encoder.impliedMemberKey).
func (d *decoder) impliedMemberKey(term rdf.Term, name string) (string, error) {
	_, ownerTerm := d.ownership(term)
	owner, err := d.referencedElement(ownerTerm.Value)
	if err != nil {
		return "", err
	}
	return owner.qname + "::" + naming.Segment(name), nil
}

// chainSegmentNames writes the links of the chain a feature chain expression owns (`c.n` of
// `d.c.n`, KerML 8.2.5.8.2), the first read after the element operand names.
func (d *decoder) chainSegmentNames(operand string, chain rdf.Term, in *element) (string, error) {
	segments, err := d.chainSegments(chain)
	if err != nil {
		return "", err
	}
	names := make([]string, len(segments))
	for i, segment := range segments {
		if segment.IsLiteral() {
			names[i], operand = qualifiedNameText(segment.Value), ""
			continue
		}
		if names[i], operand, err = d.segmentNameAfter(operand, segment, in); err != nil {
			return "", err
		}
	}
	return strings.Join(names, "."), nil
}

// chainSourceElement is the element the first link of chain is read in: what the operand of the
// feature chain expression owning chain as its target names, else "".
func (d *decoder) chainSourceElement(chain rdf.Term) string {
	owner, ok := d.graph.Object(chain, rdf.SysML+pOwner)
	if !ok || d.metaclass(owner) != mFeatureChain {
		return ""
	}
	if target, ok := d.graph.Object(owner, rdf.SysML+pTargetFeature); !ok || target != chain {
		return ""
	}
	return d.operandElement(owner)
}

// operandElement is the qualified name of the element a chain's operand links
// to: a feature reference's referent or an inner chain's target, the name as
// written where the graph keeps only that, else "".
func (d *decoder) operandElement(chain rdf.Term) string {
	operands := d.graph.Objects(chain, rdf.SysML+pArgument)
	if base, ok := d.assignmentTargetBase(chain); ok && len(operands) == 0 {
		operands = []rdf.Term{base}
	}
	if len(operands) != 1 {
		return ""
	}
	var property string
	switch d.metaclass(operands[0]) {
	case mFeatureReference:
		property = pReferent
	case mFeatureChain:
		property = pTargetFeature
	default:
		return ""
	}
	object, ok := d.graph.Object(operands[0], rdf.SysML+property)
	if !ok {
		return ""
	}
	if object.IsLiteral() {
		return object.Value
	}
	if !object.IsIRI() {
		return ""
	}
	if segments, err := d.chainSegments(object); err == nil && len(segments) > 0 && property == pTargetFeature {
		// A chain applied to `(d.c.n)` reads after the last link of the chain that one owns.
		object = segments[len(segments)-1]
		if !object.IsIRI() {
			return ""
		}
	}
	if local, ok := d.localName(object); ok {
		return local
	}
	el, err := d.referencedElement(object.Value)
	if err != nil {
		return ""
	}
	return el.qname
}

// assignmentTargetBase is the base of the chain an assignment writes node as the rest of:
// the value of its target parameter (assignmentTarget).
func (d *decoder) assignmentTargetBase(node rdf.Term) (rdf.Term, bool) {
	// The assignment owns a one-name target's Membership directly, and a chain Feature through a membership.
	owner := firstIRI(d.graph, node, pOwningRelatedElement, pOwner)
	if owner.Value == "" {
		return rdf.Term{}, false
	}
	if written, ok := d.graph.Object(owner, rdf.OpenSysML+xTarget); !ok || written != node {
		return rdf.Term{}, false
	}
	return d.graph.Object(owner, rdf.OpenSysML+xTargetBase)
}

// chainOperand is the element the first segment of chain is written after: the base of the
// chain an assignment's target references, else "" for a chain written from its own root.
func (d *decoder) chainOperand(chain rdf.Term) string {
	if _, chained := d.assignmentTargetBase(chain); !chained {
		return ""
	}
	return d.operandElement(chain)
}

// assignmentTargetMember is the one feature an assignment's written target reaches from its
// base, a segment of the chain; a chain Feature of several is written by its own links.
func (d *decoder) assignmentTargetMember(node rdf.Term) (rdf.Term, bool) {
	if _, ok := d.assignmentTargetBase(node); !ok {
		return rdf.Term{}, false
	}
	if d.metaclass(node) != mMembership {
		return rdf.Term{}, false
	}
	member, ok := d.graph.Object(node, rdf.SysML+pMemberElement)
	return member, ok && member.IsIRI()
}

// assignmentTargetLink reports a FeatureChaining of the chain an assignment's target
// references, whose segments that chain records after the base.
func (d *decoder) assignmentTargetLink(node rdf.Term) bool {
	if d.metaclass(node) != mFeatureChaining {
		return false
	}
	chain, ok := d.graph.Object(node, rdf.SysML+pOwningRelatedElement)
	if !ok {
		return false
	}
	_, chained := d.assignmentTargetBase(chain)
	return chained
}

// expressionOwners are the elements whose declarations an expression node is
// part of: every element reached up the parents, a node shared by several included.
func (d *decoder) expressionOwners(node rdf.Term, parents map[string][]rdf.Term) []*element {
	var owners []*element
	seen := map[string]bool{}
	pending := []rdf.Term{node}
	for len(pending) > 0 {
		node, pending = pending[0], pending[1:]
		if seen[node.Value] {
			continue
		}
		seen[node.Value] = true
		if el, ok := d.byIRI[node.Value]; ok {
			owners = append(owners, el)
			continue
		}
		pending = append(pending, parents[node.Value]...)
	}
	return owners
}

// expressionNodeText writes an expression node back as notation: the notation it
// kept, or notation rebuilt from its structure when it kept none it can use.
func (d *decoder) expressionNodeText(node rdf.Term, in *element) (string, error) {
	if text, ok := d.expressionText(node); ok {
		return text, nil
	}
	form, err := d.expressionForm(node, in)
	return form.text, err
}

// expressionOperand writes an expression node where the notation must bind at
// least as tightly as floor, enclosed in parentheses where its form binds less.
func (d *decoder) expressionOperand(node rdf.Term, in *element, floor int) (string, error) {
	if floor == bindConditional {
		return d.expressionNodeText(node, in)
	}
	form, err := d.operandForm(node, in)
	if err != nil {
		return "", err
	}
	return form.at(floor), nil
}

// operandForm is an expression node as notation, kept or rebuilt, with how
// tightly that notation binds.
func (d *decoder) operandForm(node rdf.Term, in *element) (operand, error) {
	if text, ok := d.expressionText(node); ok {
		return operand{text: text, binding: notationBinding(text)}, nil
	}
	return d.expressionForm(node, in)
}

// expressionForm rebuilds an expression node from its structure, with how
// tightly the notation binds; the notation it kept is not consulted here.
func (d *decoder) expressionForm(node rdf.Term, in *element) (operand, error) {
	primary := func(text string, err error) (operand, error) {
		return operand{text: text, binding: bindPrimary}, err
	}
	metaclass := d.metaclass(node)
	unsupported := func(note string) error {
		return &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: note,
		}
	}
	if body, ok, err := d.expressionBody(node); err != nil {
		return primary("", err)
	} else if ok {
		return primary(d.expressionBodyText(body, in))
	}
	switch metaclass {
	case mLiteralBoolean:
		if !d.graph.HasProperty(node, rdf.SysML+pValue) {
			return primary("", unsupported(literalStatesValue))
		}
		return primary(strconv.FormatBool(d.graph.BoolValue(node, rdf.SysML+pValue)), nil)
	case mLiteralInteger:
		value, ok := d.graph.Lexical(node, rdf.SysML+pValue)
		if !ok {
			return primary("", unsupported(literalStatesValue))
		}
		if !lexer.IsDecimalValue(value) {
			return primary("", unsupported(fmt.Sprintf("the notation spells an integer literal as digits alone, not %q; a sign is an OperatorExpression applied to it", value)))
		}
		return primary(value, nil)
	case mLiteralRational:
		term, ok := d.graph.Object(node, rdf.SysML+pValue)
		if !ok {
			return primary("", unsupported(literalStatesValue))
		}
		value := binaryLiteralText(term)
		text, ok := realValueText(value)
		if !ok {
			return primary("", unsupported(fmt.Sprintf("the notation spells a rational literal as an unsigned finite number, not %q; a sign is an OperatorExpression applied to it", value)))
		}
		return primary(text, nil)
	case mLiteralString:
		value, ok := d.graph.Lexical(node, rdf.SysML+pValue)
		if !ok {
			return primary("", unsupported(literalStatesValue))
		}
		return primary(source.StringText(value), nil)
	case mLiteralInfinity:
		return primary("*", nil)
	case mNullExpression:
		return primary("null", nil)
	case mMembership:
		// The written target of an assignment: the feature it names, after its base where it has one.
		if member, ok := d.assignmentTargetMember(node); ok {
			return primary(d.segmentName(node, member, in))
		}
		return primary(d.expressionReference(node, rdf.SysML+pMemberElement, in,
			"an assignment's target names the feature it assigns"))
	case mFeatureReference:
		return primary(d.expressionReference(node, rdf.SysML+pReferent, in,
			"a feature reference names the feature it reads"))
	case mMetadataAccess:
		name, err := d.metadataAccessReference(node, in)
		if err != nil {
			return primary("", err)
		}
		return primary(name+".metadata", nil)
	case mFeatureChain:
		return primary(d.featureChainText(node, in, false))
	case mCollect, mSelect:
		operands, err := d.expressionArguments(node, in, bindPrimary)
		if err != nil {
			return primary("", err)
		}
		if len(operands) != 2 {
			return primary("", unsupported("a collect or select expression applies a body to one operand"))
		}
		separator := "."
		if metaclass == mSelect {
			separator = ".?"
		}
		return primary(operands[0]+separator+operands[1], nil)
	case mOperator, mIndex:
		return d.operatorForm(node, in)
	case mInvocation, mConstructor:
		return primary(d.invocationText(node, in))
	case mTriggerInvocation:
		return d.triggerForm(node, in)
	}
	return primary("", unsupported("this expression states no notation and no structure to write one from; "+rdfLimitationsNote))
}

// triggerForm writes a TriggerInvocationExpression (SysML.xtext TriggerExpression)
// as its kind keyword and its one argument: `after d`, `at t`, `when c`.
func (d *decoder) triggerForm(node rdf.Term, in *element) (operand, error) {
	unsupported := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the trigger expression <%s>", node.Value), Note: note}
	}
	kind, _ := d.graph.Lexical(node, rdf.SysML+pKind)
	switch kind {
	case "after", "at", "when":
	default:
		return operand{}, unsupported(fmt.Sprintf("its kind is %q, and a trigger is written `after`, `at` or `when`", kind))
	}
	terms, _, err := d.expressionOperandTerms(node)
	if err != nil {
		return operand{}, err
	}
	if len(terms) != 1 {
		return operand{}, unsupported("a trigger expression takes exactly one argument")
	}
	argument := terms[0].term
	if kind == "when" {
		// The change argument refers to the condition it owns.
		if referent, ok := d.graph.Object(argument, rdf.SysML+pReferent); ok &&
			d.metaclass(argument) == mFeatureReference && d.isExpressionNode(referent) {
			argument = referent
		}
	}
	text, err := d.expressionNodeText(argument, in)
	if err != nil {
		return operand{}, err
	}
	return operand{text: kind + " " + text, binding: bindConditional}, nil
}

// expressionBody is the body Expression a node writes as `{ ... }`: the node
// itself when it declares one, or the body a FeatureReferenceExpression owns
// through a FeatureMembership (KerMLExpressions BodyExpression).
func (d *decoder) expressionBody(node rdf.Term) (rdf.Term, bool, error) {
	if d.declaresBody(node) {
		return node, true, nil
	}
	if d.metaclass(node) != mFeatureReference {
		return rdf.Term{}, false, nil
	}
	for _, membership := range d.graph.Objects(node, rdf.SysML+pOwnedRelationship) {
		if d.metaclass(membership) != mFeatureMembership {
			continue
		}
		member, ok, err := d.agreedObject(membership, "the body membership", "member",
			pMemberElement, pOwnedMemberElement, pOwnedMemberFeature, pOwnedRelatedElement)
		if err != nil {
			return rdf.Term{}, false, err
		}
		if !ok || !d.declaresBody(member) {
			continue
		}
		if referent, ok := d.graph.Object(node, rdf.SysML+pReferent); ok && referent != member {
			return rdf.Term{}, false, &UnsupportedError{
				What: fmt.Sprintf("the expression <%s>", node.Value),
				Note: fmt.Sprintf("its referent is <%s>, but the body it owns is <%s>, and the two statements cannot both hold", referent.Value, member.Value),
			}
		}
		return member, true, nil
	}
	return rdf.Term{}, false, nil
}

// declaresBody reports whether an Expression node is a body: it states one, or
// owns declarations or a result through memberships.
func (d *decoder) declaresBody(node rdf.Term) bool {
	if d.metaclass(node) != mExpression {
		return false
	}
	if d.graph.BoolValue(node, rdf.OpenSysML+xHasBody) ||
		d.graph.HasProperty(node, rdf.OpenSysML+xResultExpression) ||
		d.graph.HasProperty(node, rdf.OpenSysML+xBodyParameter) ||
		d.graph.HasProperty(node, rdf.OpenSysML+xBodyMember) {
		return true
	}
	for _, membership := range d.graph.Objects(node, rdf.SysML+pOwnedRelationship) {
		if bodyMembershipMetaclasses[d.metaclass(membership)] {
			return true
		}
	}
	return false
}

// bodyMembershipMetaclasses are the memberships an expression body declares through.
var bodyMembershipMetaclasses = map[string]bool{
	mFeatureMembership: true, mParameterMembership: true, mOwningMembership: true, mResultExpressionMembership: true,
}

// bodyDeclaration is one thing an expression body declares, in written order.
type bodyDeclaration struct {
	term  rdf.Term
	param bool
}

// bodyParts reads what a body declares and the result it computes, from the
// memberships it owns and from the collapsed sysx: links; stated both ways,
// the two must agree.
func (d *decoder) bodyParts(node rdf.Term) ([]bodyDeclaration, rdf.Term, bool, error) {
	var collapsed []bodyDeclaration
	for _, param := range d.graph.Objects(node, rdf.OpenSysML+xBodyParameter) {
		collapsed = append(collapsed, bodyDeclaration{term: param, param: true})
	}
	for _, member := range d.graph.Objects(node, rdf.OpenSysML+xBodyMember) {
		collapsed = append(collapsed, bodyDeclaration{term: member})
	}
	collapsedResult, hasCollapsedResult := d.graph.Object(node, rdf.OpenSysML+xResultExpression)

	var owned []bodyDeclaration
	var ownedResult rdf.Term
	for _, membership := range d.graph.Objects(node, rdf.SysML+pOwnedRelationship) {
		metaclass := d.metaclass(membership)
		if !bodyMembershipMetaclasses[metaclass] {
			continue
		}
		member, ok, err := d.agreedObject(membership, "the body membership", "member",
			pMemberElement, pOwnedMemberElement, pOwnedMemberFeature, pOwnedMemberParameter, pOwnedResultExpression, pOwnedRelatedElement)
		if err != nil {
			return nil, rdf.Term{}, false, err
		}
		if !ok {
			return nil, rdf.Term{}, false, &UnsupportedError{
				What: fmt.Sprintf("the body membership <%s>", membership.Value),
				Note: "it names no member",
			}
		}
		if metaclass == mResultExpressionMembership {
			if ownedResult.Value != "" {
				return nil, rdf.Term{}, false, &UnsupportedError{
					What: fmt.Sprintf("the expression body <%s>", node.Value),
					Note: "it owns two result expressions, and a body computes one",
				}
			}
			ownedResult = member
			continue
		}
		// A multiplicity or bound a declaration owns is its structure, not a member.
		if expressionMetaclasses[d.metaclass(member)] {
			continue
		}
		direction, _ := d.graph.Lexical(member, rdf.SysML+pDirection)
		param := metaclass == mParameterMembership ||
			direction == directionKeyword(ast.DirIn) && ontology.IsAncestorOrSelf(d.metaclass(member), mFeature)
		owned = append(owned, bodyDeclaration{term: member, param: param})
	}

	declarations := owned
	if len(collapsed) > 0 {
		if len(owned) > 0 && !sameBodyDeclarations(collapsed, owned) {
			return nil, rdf.Term{}, false, &UnsupportedError{
				What: fmt.Sprintf("the expression body <%s>", node.Value),
				Note: "its memberships and its sysx:bodyParameter/sysx:bodyMember links declare different members, and the two statements cannot both hold",
			}
		}
		declarations = collapsed
	}
	sort.SliceStable(declarations, func(i, j int) bool {
		return intOf(d.graph, declarations[i].term, rdf.OpenSysML+xMemberIndex) < intOf(d.graph, declarations[j].term, rdf.OpenSysML+xMemberIndex)
	})
	result, hasResult := ownedResult, ownedResult.Value != ""
	if hasCollapsedResult {
		if hasResult && result != collapsedResult {
			return nil, rdf.Term{}, false, &UnsupportedError{
				What: fmt.Sprintf("the expression body <%s>", node.Value),
				Note: fmt.Sprintf("its result expression is <%s>, but the ResultExpressionMembership it owns names <%s>, and the two statements cannot both hold", collapsedResult.Value, result.Value),
			}
		}
		result, hasResult = collapsedResult, true
	}
	return declarations, result, hasResult, nil
}

// sameBodyDeclarations reports whether the collapsed links and the memberships
// declare the same members: as many, and every node the links name is owned.
// A name literal among the links is a legacy parameter with no node to match.
func sameBodyDeclarations(collapsed, owned []bodyDeclaration) bool {
	if len(collapsed) != len(owned) {
		return false
	}
	seen := map[string]bool{}
	for _, decl := range owned {
		seen[decl.term.Value] = true
	}
	for _, decl := range collapsed {
		if decl.term.IsIRI() && !seen[decl.term.Value] {
			return false
		}
	}
	return true
}

// expressionBodyText rebuilds an expression body: its declarations and its
// result, in the order the graph records.
func (d *decoder) expressionBodyText(node rdf.Term, in *element) (string, error) {
	parts, err := d.bodyDeclarationsText(node, in, true)
	if err != nil {
		return "", err
	}
	_, result, hasResult, err := d.bodyParts(node)
	if err != nil {
		return "", err
	}
	if hasResult {
		text, err := d.expressionNodeText(result, in)
		if err != nil {
			return "", err
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return "{}", nil
	}
	return "{ " + strings.Join(parts, " ") + " }", nil
}

// bodyParameterText rebuilds one `in` parameter of an expression body. A
// parameter a graph states as a bare name literal is that name alone.
func (d *decoder) bodyParameterText(param rdf.Term, in *element) (string, error) {
	if !param.IsIRI() {
		return "in " + nameText(param.Value) + ";", nil
	}
	el := d.expressionElement(param, in)
	what := fmt.Sprintf("the body parameter <%s>", param.Value)
	// A body parameter is written `in name`, so the node must be a Feature whose
	// direction, when stated, is in; any other shape would be rewritten, not kept.
	if metaclass := d.metaclass(param); !ontology.IsAncestorOrSelf(metaclass, mFeature) {
		return "", &UnsupportedError{
			What: what,
			Note: fmt.Sprintf("a parameter of an expression body is a Feature, and this one is %s", typeDescription(metaclass)),
		}
	}
	if direction, ok := d.stringOf(el, rdf.SysML+pDirection); ok && direction != directionKeyword(ast.DirIn) {
		return "", &UnsupportedError{
			What: what,
			Note: fmt.Sprintf("a parameter of an expression body is written `in`, and its sysml:direction is %q", direction),
		}
	}
	name, ok := d.nameOf(el, rdf.SysML+pDeclaredName)
	if !ok {
		return "", &UnsupportedError{
			What: what,
			Note: "a parameter of an expression body is named, and this one states no sysml:declaredName",
		}
	}
	// The bounds and the value are expressions, resolved here since the
	// parameter is not an element of the model.
	for _, property := range []string{pLowerBound, pUpperBound, pValue} {
		object, ok := d.graph.Object(param, rdf.SysML+property)
		if !ok {
			continue
		}
		text, err := d.expressionOperand(object, in, positionBinding(property))
		if err != nil {
			return "", err
		}
		el.expressions[rdf.SysML+property] = text
	}
	words := []string{"in"}
	if d.boolOf(el, rdf.SysML+"isReference") {
		words = append(words, "ref")
	}
	words = append(words, nameText(name))
	relationships, err := d.relationshipWords(el, d.multiplicityText(el))
	if err != nil {
		return "", err
	}
	words = append(words, relationships...)
	head := strings.Join(words, " ")
	if value, ok := d.stringOf(el, rdf.SysML+pValue); ok {
		head += " = " + value
	}
	members, err := d.bodyDeclarationsText(param, in, false)
	if err != nil {
		return "", err
	}
	if len(members) == 0 {
		if d.boolOf(el, rdf.OpenSysML+xHasBody) {
			return head + " {}", nil
		}
		return head + ";", nil
	}
	return head + " { " + strings.Join(members, " ") + " }", nil
}

// expressionElement stands for an expression node written inside element in:
// the node's own properties, read where in's references are.
func (d *decoder) expressionElement(node rdf.Term, in *element) *element {
	// What the element form of an expression body's member declares is written by the expression.
	return &element{iri: node.Value, qname: in.qname, scope: in.scope, inExpression: in.inExpression, expressions: map[string]string{}}
}

func typeDescription(metaclass string) string {
	if metaclass == "" {
		return "of no rdf:type"
	}
	return "a " + curie(rdf.SysML+metaclass)
}

// bodyDeclarationsText writes a body's parameters and members in sysx:memberIndex order;
// expressionBody is false for a declaration's body, which takes no shorthand parameter.
func (d *decoder) bodyDeclarationsText(node rdf.Term, in *element, expressionBody bool) ([]string, error) {
	declarations, _, _, err := d.bodyParts(node)
	if err != nil {
		return nil, err
	}
	var out []string
	opening := expressionBody
	for _, decl := range declarations {
		var (
			text string
			err  error
		)
		if decl.param {
			text, err = d.bodyParameterText(decl.term, in)
		} else {
			text, err = d.bodyMemberText(decl.term, in)
			// `a : T;` opening a body reads back as its shorthand parameter, so the member spells its typing out.
			if err == nil && opening && readsAsShorthandParameter(text) {
				d.spelledOutTyping = decl.term.Value
				text, err = d.bodyMemberText(decl.term, in)
				d.spelledOutTyping = ""
			}
		}
		if err != nil {
			return nil, err
		}
		opening = opening && !decl.param && annotationMetaclasses[d.metaclass(decl.term)]
		out = append(out, text)
	}
	return out, nil
}

// readsAsShorthandParameter reports whether member, opening an expression body, parses as
// the body's shorthand parameter (`{ p : T; … }`) rather than as a member of it.
func readsAsShorthandParameter(member string) bool {
	const open = "{ "
	body, ok := parser.New(source.New("<member>", []byte(open+member+" 0 }"))).ParseExpression().(*ast.BodyExpr)
	// The shorthand parameter is the one whose name opens the body; `in p;` is a parameter spelled as one.
	return ok && len(body.Params) != 0 && body.Params[0].Span.Offset == len(open)
}

// bodyMemberText writes one declaration of an expression body from its structure,
// as a member of a namespace is written: its head, then the body it declares.
func (d *decoder) bodyMemberText(member rdf.Term, in *element) (string, error) {
	// A graph may state an edge from a body member back to the expression that owns it.
	if d.openBodyMembers[member.Value] {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the body member <%s>", member.Value),
			Note: "an expression inside it leads back to it, so there is no finite notation to write; " + rdfLimitationsNote,
		}
	}
	if d.openBodyMembers == nil {
		d.openBodyMembers = map[string]bool{}
	}
	d.openBodyMembers[member.Value] = true
	defer delete(d.openBodyMembers, member.Value)
	el, err := d.localElement(member, in)
	if err != nil {
		return "", err
	}
	head, err := d.declarationHead(el)
	if err != nil {
		return "", err
	}
	if el.declaredID {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the body member <%s>", member.Value),
			Note: "it declares an id of its own, and an annotation is not mapped inside an expression body; " + rdfLimitationsNote,
		}
	}
	if annotationMetaclasses[el.metaclass] {
		return head, nil
	}
	members, err := d.bodyDeclarationsText(member, in, false)
	if err != nil {
		return "", err
	}
	switch {
	case len(members) > 0:
		return head + " { " + strings.Join(members, " ") + " }", nil
	case d.boolOf(el, rdf.OpenSysML+xHasBody):
		return head + " { }", nil
	}
	return head + ";", nil
}

// localElement reads a declaration inside an expression body: shaped as the element
// it declares, with no qualified name or membership, its references reading where in's do.
func (d *decoder) localElement(node rdf.Term, in *element) (*element, error) {
	el := d.expressionElement(node, in)
	el.local, el.owner = true, in
	el.metaclass = d.metaclass(node)
	if el.metaclass == "" {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the body member <%s>", node.Value),
			Note: "it has no rdf:type, so there is no way to tell what to write",
		}
	}
	el.memberIndex = intOf(d.graph, node, rdf.OpenSysML+xMemberIndex)
	el.elementID, _ = d.stringOf(el, rdf.SysML+pElementID)
	el.declaredID = d.boolOf(el, rdf.OpenSysML+xDeclaredID)
	for _, predicate := range d.graph.Predicates(node) {
		switch predicate {
		case rdf.OpenSysML + xBodyMember, rdf.OpenSysML + xBodyParameter:
			// The declarations of its own body are written after its head.
			continue
		}
		if ownershipPredicates[predicate] {
			continue
		}
		for _, object := range d.graph.Objects(node, predicate) {
			if !d.isExpressionNode(object) {
				continue
			}
			text, err := d.expressionOperand(object, in, positionBinding(strings.TrimPrefix(predicate, rdf.SysML)))
			if err != nil {
				return nil, err
			}
			el.expressions[predicate] = text
		}
	}
	return el, nil
}

// operatorForm rebuilds an operator expression. Each operand is enclosed in
// parentheses only where its own form binds too loosely for its position.
func (d *decoder) operatorForm(node rdf.Term, in *element) (operand, error) {
	operator, ok := d.graph.Lexical(node, rdf.SysML+pOperator)
	if !ok && d.metaclass(node) == mIndex {
		// An IndexExpression is the `#` operator applied (KerML 1.0 § 8.3.4.8.6).
		operator, ok = opAt, true
	}
	if !ok {
		return operand{}, &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: "an operator expression states the operator it applies",
		}
	}
	args, err := d.expressionOperands(node, in)
	if err != nil {
		return operand{}, err
	}
	typeArgument, hasType, err := d.expressionTypeArgument(node, in)
	if err != nil {
		return operand{}, err
	}
	primary := func(text string) (operand, error) {
		return operand{text: text, binding: bindPrimary}, nil
	}
	infix, isInfix := infixBinding[operator]
	switch {
	case operator == opSequence:
		elements := joinOperands(args, bindConditional)
		if terms, _, err := d.expressionOperandTerms(node); err == nil && len(args) == 2 && len(terms) == 2 &&
			args[1].elements != "" && d.graph.BoolValue(terms[1].term, rdf.OpenSysML+xIsSequenceTail) {
			elements = joinOperands(args[:1], bindConditional) + ", " + args[1].elements
		}
		return operand{text: "(" + elements + ")", binding: bindPrimary, elements: elements}, nil
	case operator == opIf && len(args) == 3:
		// The condition is read below the conditional form; either branch may be one.
		text := "if " + args[0].at(bindNullCoalesce) + " ? " + args[1].at(bindConditional) + " else " + args[2].at(bindConditional)
		return operand{text: text, binding: bindConditional}, nil
	case (operator == opIndex || operator == opIndexOld) && len(args) == 2:
		return primary(args[0].at(bindPrimary) + "[" + indexText(args[1]) + "]")
	case operator == opAt && len(args) == 2:
		return primary(args[0].at(bindPrimary) + "#(" + indexText(args[1]) + ")")
	case hasType && len(args) == 1 && isInfix:
		return operand{text: args[0].at(infix) + " " + operator + " " + typeArgument, binding: infix}, nil
	case hasType && len(args) == 0 && operator == "all":
		return operand{text: "all " + typeArgument, binding: bindUnary}, nil
	case hasType && len(args) == 0 && operator == "@":
		// `@T` alone tests the implicit self, as a filter condition writes it.
		return operand{text: "@" + typeArgument, binding: bindUnary}, nil
	case hasType && len(args) == 0:
		multiplicity, err := d.expressionMultiplicityText(node, in)
		if err != nil {
			return operand{}, err
		}
		return primary("(" + operator + " " + typeArgument + multiplicity + ")")
	case len(args) == 1 && prefixOperators[operator]:
		return operand{text: operator + " " + args[0].at(bindUnary), binding: bindUnary}, nil
	case len(args) == 2 && isInfix:
		// Operands group to the left, so an equal binding on the right is enclosed;
		// exponentiation groups to the right.
		left, right := infix, infix+1
		if infix == bindExponent {
			left, right = infix+1, infix
		}
		return operand{text: args[0].at(left) + " " + operator + " " + args[1].at(right), binding: infix}, nil
	}
	return operand{}, &UnsupportedError{
		What: fmt.Sprintf("the expression <%s>", node.Value),
		Note: fmt.Sprintf("the operator %q is written with %d operand(s), which has no notation", operator, len(args)),
	}
}

// indexText writes an index: the brackets enclose a sequence, so a
// multi-dimensional one is its bare elements.
func indexText(index operand) string {
	if index.elements != "" {
		return index.elements
	}
	return index.text
}

// chainStartsAtName reports whether the feature chain expressions nested from node end at a
// feature reference, so that the whole spells one chain of names.
func (d *decoder) chainStartsAtName(node rdf.Term) bool {
	for seen := map[rdf.Term]bool{}; d.metaclass(node) == mFeatureChain && !seen[node]; {
		seen[node] = true
		arguments := d.graph.Objects(node, rdf.SysML+pArgument)
		if len(arguments) != 1 {
			return false
		}
		node = arguments[0]
	}
	return d.metaclass(node) == mFeatureReference
}

// featureChainText writes a feature chain expression: its operand, then what it targets. A chain
// applied to a chain is parenthesized (`(d.c).n`), but for a callee whose nesting starts at a name.
func (d *decoder) featureChainText(node rdf.Term, in *element, callee bool) (string, error) {
	unsupported := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the expression <%s>", node.Value), Note: note}
	}
	arguments := d.graph.Objects(node, rdf.SysML+pArgument)
	nested := len(arguments) == 1 && d.metaclass(arguments[0]) == mFeatureChain
	var operand string
	if nested && callee && d.chainStartsAtName(arguments[0]) {
		// `q.p.f(1)` of an older graph: a call reached through names is one chain however it nests.
		text, err := d.featureChainText(arguments[0], in, true)
		if err != nil {
			return "", err
		}
		operand = text
	} else {
		operands, err := d.expressionArguments(node, in, bindPrimary)
		if err != nil {
			return "", err
		}
		if len(operands) != 1 {
			return "", unsupported("a feature chain applies to exactly one operand")
		}
		operand = operands[0]
		if nested {
			operand = "(" + operand + ")"
		}
	}
	object, ok := d.graph.Object(node, rdf.SysML+pTargetFeature)
	if !ok {
		return "", unsupported("a feature chain names the feature it reaches")
	}
	member, err := d.segmentName(node, object, in)
	if err != nil {
		return "", err
	}
	return operand + "." + member, nil
}

func (d *decoder) invocationText(node rdf.Term, in *element) (string, error) {
	terms, normative, err := d.expressionOperandTerms(node)
	if err != nil {
		return "", err
	}
	receiver, hasReceiver := d.graph.Object(node, rdf.SysML+pOperand)
	// Older graphs flag `new` on an InvocationExpression instead of the metaclass.
	constructor := d.metaclass(node) == mConstructor || d.graph.BoolValue(node, rdf.OpenSysML+xIsConstructor)
	function, hasFunction, err := d.calleeText(node, in)
	if err != nil {
		return "", err
	}
	if hasReceiver && hasFunction {
		// The receiver of `x->f(a)` is the first parameter; the operand triple
		// only keeps the arrow spelling. Older graphs left it out of the
		// parameters altogether, so its absence is accepted, only a misplacement refused.
		if len(terms) > 0 && terms[0].term == receiver && terms[0].name == "" {
			terms = terms[1:]
		} else if normative && operandTermIndex(terms, receiver) >= 0 {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the expression <%s>", node.Value),
				Note: fmt.Sprintf("its operand <%s> is not its first parameter, and the two statements cannot both hold", receiver.Value),
			}
		}
	}
	operands, err := d.renderOperandTerms(terms, in)
	if err != nil {
		return "", err
	}
	arguments := "(" + joinOperands(operands, bindConditional) + ")"
	if hasFunction && hasReceiver && len(terms) == 1 && terms[0].private && terms[0].name == "" {
		// `xs->forAll {…}`, `xs->reduce '+'`: the one operand written without parentheses is private. With no receiver
		// `F({…})` is written: braces after a name are its declaration's body, not the name's.
		arguments = " " + operands[0].text
	}
	if !hasFunction {
		// `chain(args)`: the invoked type is the feature chain the operand reaches.
		if !hasReceiver || d.metaclass(receiver) != mFeatureChain || constructor {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the expression <%s>", node.Value),
				Note: "an invocation names the function it invokes, by name or as the feature chain it applies to",
			}
		}
		text, err := d.featureChainText(receiver, in, true)
		if err != nil {
			return "", err
		}
		return text + arguments, nil
	}
	call := function + arguments
	if constructor {
		call = "new " + call
	}
	if hasReceiver {
		text, err := d.expressionOperand(receiver, in, bindPrimary)
		if err != nil {
			return "", err
		}
		return text + "->" + call, nil
	}
	return call, nil
}

// calleeText names what an invocation invokes, from the collapsed `function`
// and from the callee relationship it owns: a Membership to the function or an
// OwningMembership owning the chain feature. Both present, they must agree.
// A graph stating instantiatedType states the callee there (KerML 8.3.4.8.7
// deriveInstantiationExpressionInstantiatedType), and its function is the one
// that type derives: a constructor's is not the type it instantiates.
func (d *decoder) calleeText(node rdf.Term, in *element) (string, bool, error) {
	collapsed, hasCollapsed := d.graph.Object(node, rdf.SysML+pInstantiatedType)
	// A type nothing declares is stated by the name written for it.
	if !hasCollapsed || !collapsed.IsIRI() && !unresolvedName(collapsed) {
		collapsed, hasCollapsed = d.graph.Object(node, rdf.SysML+pFunction)
	}
	member, chain, err := d.calleeRelationships(node)
	if err != nil {
		return "", false, err
	}
	switch {
	case chain.Value != "":
		text, err := d.chainCalleeText(node, chain, collapsed, hasCollapsed, in)
		return text, err == nil, err
	case member.Value != "" && hasCollapsed && member != collapsed:
		return "", false, &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: fmt.Sprintf("it invokes <%s>, but the membership it owns names <%s>, and the two statements cannot both hold", collapsed.Value, member.Value),
		}
	case hasCollapsed:
		name, err := d.referenceName(collapsed, in)
		return name, true, err
	case member.Value != "":
		name, err := d.referenceName(member, in)
		return name, true, err
	}
	return "", false, nil
}

// metadataAccessReference is the element a metadata access reads: the
// memberElement of the first non-feature Membership it owns, from which
// referencedElement is derived (KerML validateMetadataAccessExpressionReferencedElement);
// a graph stating only the derived referencedElement is still read.
func (d *decoder) metadataAccessReference(node rdf.Term, in *element) (string, error) {
	for _, relationship := range d.graph.Objects(node, rdf.SysML+pOwnedRelationship) {
		class := d.metaclass(relationship)
		if !ontology.IsAncestorOrSelf(class, "Membership") || ontology.IsAncestorOrSelf(class, mFeatureMembership) {
			continue
		}
		member, ok := d.graph.Object(relationship, rdf.SysML+pMemberElement)
		if !ok {
			continue
		}
		if stated, has := d.graph.Object(node, rdf.SysML+pReferencedElement); has && stated != member {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the metadata access <%s>", node.Value),
				Note: fmt.Sprintf("its referencedElement <%s> is not the member <%s> of the Membership it owns, which the metamodel derives it from", stated.Value, member.Value),
			}
		}
		return d.referenceName(member, in)
	}
	return d.expressionReference(node, rdf.SysML+pReferencedElement, in,
		"a metadata access owns a Membership of the element it reads the metadata of")
}

// chainLinkName renders one link of a chain feature written in `in` after the
// element operand names: a segment, spelled as chooseNames chose, never a plain
// reference (noteSegment records it as a segment). It returns the element reached.
func (d *decoder) chainLinkName(term rdf.Term, operand string, in *element) (string, string, error) {
	if term.IsLiteral() {
		if term.Datatype() == rdf.OpenSysML+dtExpression {
			return term.Value, "", nil
		}
		return qualifiedNameText(term.Value), "", nil
	}
	if implied, ok, err := d.impliedSegmentName(operand, term, in); ok || err != nil {
		return implied, "", err
	}
	target, name, err := d.namedMember(term)
	if err != nil {
		return "", "", err
	}
	if d.names != nil {
		key := segmentKey{member: d.writtenQName(in), operand: operand, name: name, target: target.qname}
		if spelling, ok := d.names.segments[key]; ok {
			return qualifiedNameText(spelling), target.qname, nil
		}
	}
	return nameText(name), target.qname, nil
}

// calleeRelationships is the function a Membership the invocation owns names,
// and the chain feature an OwningMembership it owns holds.
func (d *decoder) calleeRelationships(node rdf.Term) (member, chain rdf.Term, err error) {
	for _, relationship := range d.graph.Objects(node, rdf.SysML+pOwnedRelationship) {
		m, ok := d.graph.Object(relationship, rdf.SysML+pMemberElement)
		if !ok {
			continue
		}
		switch d.metaclass(relationship) {
		case mMembership:
			member = m
		case mOwningMembership:
			isChain, err := d.chainFeatureTerm(m)
			if err != nil {
				return member, chain, err
			}
			if isChain {
				chain = m
			}
		}
	}
	return member, chain, nil
}

// chainCalleeText spells the chain feature an invocation owns as its callee,
// checked against the collapsed function when one is stated.
func (d *decoder) chainCalleeText(node, chain, collapsed rdf.Term, hasCollapsed bool, in *element) (string, error) {
	segments, err := d.chainSegments(chain)
	if err != nil {
		return "", err
	}
	var parts, spelled []string
	operand := ""
	for _, segment := range segments {
		name, target, err := d.chainLinkName(segment, operand, in)
		if err != nil {
			return "", err
		}
		parts = append(parts, name)
		operand = target
		if segment.IsLiteral() {
			name = segment.Value
		}
		spelled = append(spelled, name)
	}
	text := strings.Join(parts, ".")
	if !hasCollapsed {
		return text, nil
	}
	// The function is the chain's last feature, or a Function typing it
	// (Expression::function, KerML 8.3.4.7.3) — declared, or the library type
	// implied when it declares none; else the whole chain's spelling. Anything
	// else names a second callee.
	var agree bool
	if collapsed.IsIRI() {
		agree = len(segments) > 0 && d.typesChainEnd(segments[len(segments)-1], collapsed, in)
	} else {
		agree = collapsed.Value == strings.Join(spelled, ".")
	}
	if !agree {
		name, err := d.referenceName(collapsed, in)
		if err != nil {
			return "", err
		}
		return "", &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: fmt.Sprintf("its function is %s, but the chain feature it owns reaches %s, and the two statements cannot both hold", name, text),
		}
	}
	return text, nil
}

// typesChainEnd: function is the chain's final feature, a type it states or inherits, or the
// library Function its kind implies — the set Model.FunctionTypes derives on the writer's side.
func (d *decoder) typesChainEnd(end, function rdf.Term, in *element) bool {
	if end == function || slices.Contains(d.statedTypes(end, map[rdf.Term]bool{}), function) {
		return true
	}
	metaclass := d.metaclass(end)
	if metaclass == mBooleanUsage {
		// What an earlier release typed a `bool` feature.
		metaclass = mBooleanExpression
	}
	implied, ok := impliedFunctionType[metaclass]
	if d.kerml(in) && d.metaclass(end) == "ConstraintUsage" {
		// An earlier release wrote KerML's `inv` as a ConstraintUsage; it implies BooleanEvaluation (KerML 8.4.2).
		implied, ok = "Performances::BooleanEvaluation", true
	}
	if !ok {
		return false
	}
	target, err := d.referencedElement(function.Value)
	return err == nil && target.library && target.qname == implied
}

// impliedFunctionType: the library Function a usage of each kind is typed by (SysML v2 8.3.11,
// KerML 8.4.2); TestImpliedFunctionTypeIsTheModelsImpliedTyping holds it to the semantic model.
var impliedFunctionType = map[string]string{
	"CalculationUsage":      "Calculations::Calculation",
	"ConstraintUsage":       "Constraints::ConstraintCheck",
	"RequirementUsage":      "Requirements::RequirementCheck",
	"ConcernUsage":          "Requirements::ConcernCheck",
	"ViewpointUsage":        "Views::ViewpointCheck",
	"CaseUsage":             "Cases::Case",
	"AnalysisCaseUsage":     "AnalysisCases::AnalysisCase",
	"VerificationCaseUsage": "VerificationCases::VerificationCase",
	"UseCaseUsage":          "UseCases::UseCase",
	"Expression":            "Performances::Evaluation",
	mBooleanExpression:      "Performances::BooleanEvaluation",
	mInvariant:              "Performances::BooleanEvaluation",
}

// statedTypes: a feature's collapsed `type` and FeatureTyping targets, else those of the features
// it subsets, redefines or references (KerML 8.3.3.3 Feature::type through specialization).
func (d *decoder) statedTypes(feature rdf.Term, seen map[rdf.Term]bool) []rdf.Term {
	if seen[feature] {
		return nil
	}
	seen[feature] = true
	types := d.graph.Objects(feature, rdf.SysML+relationshipProperty[ast.RelTyping])
	var generals []rdf.Term
	for _, kind := range []ast.RelationshipKind{ast.RelSubsets, ast.RelRedefines, ast.RelReferences} {
		generals = append(generals, d.graph.Objects(feature, rdf.SysML+relationshipProperty[kind])...)
	}
	for _, owned := range d.graph.Objects(feature, rdf.SysML+pOwnedRelationship) {
		metaclass := d.metaclass(owned)
		var into *[]rdf.Term
		switch metaclass {
		case mFeatureTyping:
			into = &types
		case mSubsetting, mRedefinition, mReferenceSubsetting:
			into = &generals
		default:
			continue
		}
		for _, property := range headClauseTargets[metaclass] {
			if target, ok := d.graph.Object(owned, rdf.SysML+property); ok {
				*into = append(*into, target)
				break
			}
		}
	}
	if len(types) > 0 {
		return types
	}
	for _, general := range generals {
		types = append(types, d.statedTypes(general, seen)...)
	}
	return types
}

// expressionOperands rebuilds operands from parameter memberships, with legacy
// argument triples retained for graphs written before the structural mapping.
func (d *decoder) expressionOperands(node rdf.Term, in *element) ([]operand, error) {
	terms, _, err := d.expressionOperandTerms(node)
	if err != nil {
		return nil, err
	}
	return d.renderOperandTerms(terms, in)
}

// expressionOperandTerms identifies the operands in order, from the parameter
// memberships where there are any, checked against the legacy arguments.
func (d *decoder) expressionOperandTerms(node rdf.Term) ([]expressionOperandTerm, bool, error) {
	standard, hasStandard, err := d.standardExpressionOperandTerms(node)
	if err != nil {
		return nil, false, err
	}
	legacy, err := d.legacyOperandTerms(node)
	if err != nil {
		return nil, false, err
	}
	if !hasStandard {
		return legacy, false, nil
	}
	if len(legacy) > 0 && !sameOperandTerms(standard, legacy) {
		return nil, true, &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: "its parameter memberships and legacy arguments state different operands",
		}
	}
	return standard, true, nil
}

// expressionOperandTerm identifies an operand, its optional named binding, and
// whether its ParameterMembership is private (an operand, not an argument list's).
type expressionOperandTerm struct {
	term    rdf.Term
	name    string
	private bool
}

// standardExpressionOperandTerms reads operand identities through parameter memberships.
func (d *decoder) standardExpressionOperandTerms(node rdf.Term) ([]expressionOperandTerm, bool, error) {
	var memberships []rdf.Term
	for _, membership := range d.graph.Objects(node, rdf.SysML+pOwnedFeatureMembership) {
		if d.metaclass(membership) == mParameterMembership {
			memberships = append(memberships, membership)
		}
	}
	if len(memberships) == 0 {
		return nil, false, nil
	}
	out := make([]expressionOperandTerm, 0, len(memberships))
	for _, membership := range memberships {
		parameter, ok, err := d.agreedObject(membership, "the parameter membership", "parameter",
			pOwnedMemberParameter, pMemberElement, pOwnedMemberElement, pOwnedMemberFeature, pOwnedRelatedElement)
		if err != nil {
			return nil, true, err
		}
		if !ok {
			return nil, true, &UnsupportedError{
				What: fmt.Sprintf("the parameter membership <%s>", membership.Value),
				Note: "it has no parameter feature",
			}
		}
		direction, _ := d.graph.Lexical(parameter, rdf.SysML+pDirection)
		if strings.EqualFold(direction, "return") || strings.EqualFold(direction, "out") {
			continue
		}
		valueMembership, ok := d.featureValueMembership(parameter)
		if !ok && d.typeArgumentParameter(parameter) {
			// A typed, valueless parameter is a classification operator's type
			// argument, read by expressionTypeArgument.
			continue
		}
		if !ok {
			return nil, true, &UnsupportedError{
				What: fmt.Sprintf("the expression <%s>", node.Value),
				Note: fmt.Sprintf("its parameter <%s> has no FeatureValue", parameter.Value),
			}
		}
		value, ok := d.graph.Object(valueMembership, rdf.SysML+pValue)
		if !ok {
			return nil, true, &UnsupportedError{
				What: fmt.Sprintf("the FeatureValue <%s>", valueMembership.Value),
				Note: "it has no sysml:value operand",
			}
		}
		name, _ := d.graph.Lexical(value, rdf.OpenSysML+xArgumentName)
		visibility, _ := d.graph.Lexical(membership, rdf.SysML+pVisibility)
		out = append(out, expressionOperandTerm{term: value, name: name, private: visibility == "private"})
	}
	return out, true, nil
}

// featureValueMembership returns the indexed FeatureValue for a feature.
func (d *decoder) featureValueMembership(parameter rdf.Term) (rdf.Term, bool) {
	membership, ok := d.featureValues[parameter.Value]
	return membership, ok
}

// legacyOperandTerms reads ordered operands from the pre-membership representation.
func (d *decoder) legacyOperandTerms(node rdf.Term) ([]expressionOperandTerm, error) {
	type argument struct {
		index int
		term  expressionOperandTerm
	}
	objects := d.graph.Objects(node, rdf.SysML+pArgument)
	args := make([]argument, 0, len(objects))
	for i, object := range objects {
		arg := argument{index: i, term: expressionOperandTerm{term: object}}
		if written, ok := d.graph.Lexical(object, rdf.OpenSysML+xArgumentIndex); ok {
			if parsed, err := strconv.Atoi(written); err == nil {
				arg.index = parsed
			}
		}
		if name, ok := d.graph.Lexical(object, rdf.OpenSysML+xArgumentName); ok {
			arg.term.name = name
		}
		args = append(args, arg)
	}
	sort.SliceStable(args, func(i, j int) bool { return args[i].index < args[j].index })
	out := make([]expressionOperandTerm, 0, len(args))
	for _, arg := range args {
		out = append(out, arg.term)
	}
	return out, nil
}

// renderOperandTerms renders operand identities in the requested expression scope.
func (d *decoder) renderOperandTerms(terms []expressionOperandTerm, in *element) ([]operand, error) {
	out := make([]operand, 0, len(terms))
	for _, term := range terms {
		form, err := d.operandForm(term.term, in)
		if err != nil {
			return nil, err
		}
		if term.name != "" {
			form = operand{text: qualifiedNameText(term.name) + " = " + form.text, binding: bindPrimary}
		}
		out = append(out, form)
	}
	return out, nil
}

// expressionArguments writes the operands in order, each where it must bind at
// least as tightly as floor.
func (d *decoder) expressionArguments(node rdf.Term, in *element, floor int) ([]string, error) {
	args, err := d.expressionOperands(node, in)
	if err != nil {
		return nil, err
	}
	return splitOperands(args, floor), nil
}

// splitOperands writes each operand where it must bind at least as tightly as floor.
func splitOperands(args []operand, floor int) []string {
	out := make([]string, 0, len(args))
	for _, arg := range args {
		out = append(out, arg.at(floor))
	}
	return out
}

// sameOperandTerms compares operand identity and named-argument spelling.
func sameOperandTerms(left, right []expressionOperandTerm) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i].term != right[i].term || left[i].name != right[i].name {
			return false
		}
	}
	return true
}

// operandTermIndex finds the operand bound to term, or -1.
func operandTermIndex(terms []expressionOperandTerm, term rdf.Term) int {
	for i := range terms {
		if terms[i].term == term {
			return i
		}
	}
	return -1
}

// joinOperands writes the operands comma-separated, each at floor.
func joinOperands(args []operand, floor int) string {
	return strings.Join(splitOperands(args, floor), ", ")
}

// expressionReference names the element an expression property points at.
func (d *decoder) expressionReference(node rdf.Term, property string, in *element, why string) (string, error) {
	object, ok := d.graph.Object(node, property)
	if !ok {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: why,
		}
	}
	return d.referenceName(object, in)
}

// expressionMultiplicityText writes the `[lower..upper]` a cast states, its
// bounds being expressions of their own.
func (d *decoder) expressionMultiplicityText(node rdf.Term, in *element) (string, error) {
	el := d.expressionElement(node, in)
	for _, property := range []string{pLowerBound, pUpperBound} {
		object, ok := d.graph.Object(node, rdf.SysML+property)
		if !ok {
			continue
		}
		text, err := d.expressionOperand(object, in, positionBinding(property))
		if err != nil {
			return "", err
		}
		el.expressions[rdf.SysML+property] = text
	}
	return d.multiplicityText(el), nil
}

// typeResultOperators are the operators whose type is their result's (KerML.xtext TypeResultMember).
var typeResultOperators = map[string]bool{"as": true, "meta": true, "all": true}

// typeArgumentParameter reports whether an in parameter is a classification
// operator's type argument: typed, and with no value bound to it.
func (d *decoder) typeArgumentParameter(parameter rdf.Term) bool {
	if _, valued := d.featureValueMembership(parameter); valued {
		return false
	}
	_, ok := d.typeArgumentOf(parameter)
	return ok
}

// typeArgumentOf is the type a type-argument parameter is typed by.
func (d *decoder) typeArgumentOf(parameter rdf.Term) (rdf.Term, bool) {
	for _, typing := range d.graph.Objects(parameter, rdf.SysML+pOwnedRelationship) {
		if d.metaclass(typing) == mFeatureTyping {
			return d.graph.Object(typing, rdf.SysML+"type")
		}
	}
	return d.graph.Object(parameter, rdf.SysML+"type")
}

// expressionTypeArgument names the type a classification operator applies:
// the collapsed sysx:typeArgument, the typed parameter that states it, or
// both when they agree.
func (d *decoder) expressionTypeArgument(node rdf.Term, in *element) (string, bool, error) {
	collapsed, hasCollapsed := d.graph.Object(node, rdf.OpenSysML+xTypeArgument)
	var typed []rdf.Term
	operator, _ := d.graph.Lexical(node, rdf.SysML+pOperator)
	for _, membership := range d.graph.Objects(node, rdf.SysML+pOwnedRelationship) {
		// A cast or extent states its type on its result; a test, on an in parameter.
		if metaclass := d.metaclass(membership); metaclass != mParameterMembership &&
			(metaclass != mReturnParameterMembership || !typeResultOperators[operator]) {
			continue
		}
		parameter, ok := d.graph.Object(membership, rdf.SysML+pOwnedMemberParameter)
		if !ok {
			parameter, ok = d.graph.Object(membership, rdf.SysML+pMemberElement)
		}
		if ok && d.typeArgumentParameter(parameter) {
			target, _ := d.typeArgumentOf(parameter)
			typed = append(typed, target)
		}
	}
	if len(typed) > 1 {
		return "", false, &UnsupportedError{
			What: fmt.Sprintf("the expression <%s>", node.Value),
			Note: fmt.Sprintf("it has %d type-argument parameters, and a classification operator takes one type", len(typed)),
		}
	}
	if !hasCollapsed && len(typed) == 0 {
		return "", false, nil
	}
	object := collapsed
	if !hasCollapsed {
		object = typed[0]
	}
	name, err := d.referenceName(object, in)
	if err != nil {
		return "", false, err
	}
	if hasCollapsed && len(typed) == 1 {
		stated, err := d.referenceName(typed[0], in)
		if err != nil {
			return "", false, err
		}
		if stated != name {
			return "", false, &UnsupportedError{
				What: fmt.Sprintf("the expression <%s>", node.Value),
				Note: fmt.Sprintf("its sysx:typeArgument names %s and its typed parameter names %s, so it is not clear which type to write", name, stated),
			}
		}
	}
	return name, true, nil
}
