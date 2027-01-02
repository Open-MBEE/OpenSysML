package export

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"slices"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// ElementIDs reports the elementId a conversion of a model writes for each of
// its elements, in the qualified id form, from the identity tables Convert mints
// them from (ToRDF's for one document, ModelToRDFWith's for several), so a
// library file's copy, a declared id and scope qualification come out as written.
type ElementIDs struct {
	// byNode keys each id by the declaration the conversion wrote it for: two
	// identity scopes may declare one qualified name, and only the node tells
	// their elements apart.
	byNode map[ast.Node]string
	bySpan map[spanKey]string // the same declaration in another parse of the document
	byName map[string]string
	// addressByID is the address the conversion stated for each declared element's id: its
	// qualifiedName, or its positional address (`P::@2::x`) where the metamodel derives none.
	addressByID map[string]string
	// addressBySpan is the same address by the declaration's place, which two declarations sharing an id keep apart.
	addressBySpan map[spanKey]string
	res           *resolve.Resolver
	encoders      []*encoder
	// leftOut names the documents ReadableElementIDs analyzed without recording their elements.
	leftOut map[string]bool
	// membershipByNode, membershipBySpan and membershipByName are the ids written
	// for the owning membership of each declared element, keyed as the element's.
	membershipByNode map[ast.Node]string
	membershipBySpan map[spanKey]string
	membershipByName map[string]string
	// conjugateByNode and conjugateBySpan are the ids written for the conjugated
	// port definition each port definition implies, keyed as the port definition's.
	conjugateByNode map[ast.Node]conjugateIDs
	conjugateBySpan map[spanKey]conjugateIDs
	// partByNode and partBySpan are the ids written for the parameters an
	// expression owns without a node of their own (`in0`…, `out`), keyed by the
	// expression's node and the slot the conversion names them by.
	partByNode map[partKey]partIDs
	partBySpan map[spanPartKey]partIDs
	// relationshipByNode and relationshipBySpan are the ids written for the relationship
	// elements a declaration's notation implies (writtenRelationships), by the node each
	// is written for: a head clause, a bound end, a dependency's prefix metadata.
	relationshipByNode map[ast.Node]string
	relationshipBySpan map[spanKey]string
}

// NewElementIDs records the elementId Convert writes for each element of the
// documents' model from the identity tables the ids are minted from — nothing is
// written — refusing what the declarations' identity claims refuse in Convert:
// ids colliding within a document (mintDeclarations) or across documents.
func NewElementIDs(documents []ModelDocument) (*ElementIDs, error) {
	return newElementIDs(documents, nil)
}

func newElementIDs(documents []ModelDocument, library *Library) (*ElementIDs, error) {
	res, model := analyzeModel(documents, library)
	res, encoders, err := modelEncodersOver(documents, IDQualifiedName, res, model)
	if err != nil {
		return nil, err
	}
	referenced := make([]bool, len(documents))
	for i, doc := range documents {
		referenced[i] = doc.Referenced
	}
	return identityIDsOf(res, encoders, referenced)
}

// ExcludedDocument is a document a model was read without, and why.
type ExcludedDocument struct {
	Document string
	Err      error
}

// ReadableElementIDs is NewElementIDs without the documents unreadable names and those whose ids cannot be minted
// or an earlier document declares; each stays analyzed, and they are returned in document order.
func ReadableElementIDs(documents []ModelDocument, unreadable map[string]error) (*ElementIDs, []ExcludedDocument, error) {
	return ReadableElementIDsWithLibrary(documents, unreadable, nil)
}

// ReadableElementIDsWithLibrary mints readable IDs over the supplied library snapshot.
func ReadableElementIDsWithLibrary(documents []ModelDocument, unreadable map[string]error, library *Library) (*ElementIDs, []ExcludedDocument, error) {
	res, model := analyzeModel(documents, library)
	res, encoders, err := modelEncodersOver(documents, IDQualifiedName, res, model)
	if err != nil {
		return nil, nil, err
	}
	declaredIn := map[string]mintedSubject{}
	left := make([]bool, len(documents))
	var excluded []ExcludedDocument
	exclude := func(i int, err error) {
		left[i] = true
		excluded = append(excluded, ExcludedDocument{Document: documents[i].File.Name(), Err: err})
	}
	for i, e := range encoders {
		if err := unreadable[documents[i].File.Name()]; err != nil {
			exclude(i, err)
			continue
		}
		minted := e.declaredSubjects()
		if !documents[i].Referenced {
			if err := e.mintDeclarations(); err != nil {
				exclude(i, fmt.Errorf("%s: %w", e.file.Name(), err))
				continue
			}
			minted = e.minted
		}
		if err := declaredOnce(declaredIn, minted); err != nil {
			exclude(i, err)
		}
	}
	ids := newElementIDTables(res, encoders)
	ids.leftOut = map[string]bool{}
	for i, e := range encoders {
		if left[i] {
			ids.leftOut[e.file.Name()] = true
			continue
		}
		parents := e.parentDeclarations()
		for _, node := range e.writtenDeclarations() {
			ids.recordDeclaration(e, node, parents)
		}
	}
	return ids, excluded, nil
}

// identityIDsOf records each written declaration's id (its subject's local name)
// once the claims Convert makes for the documents (as modelToRDF does) succeed.
func identityIDsOf(res *resolve.Resolver, encoders []*encoder, referenced []bool) (*ElementIDs, error) {
	declaredIn := map[string]mintedSubject{}
	for i, e := range encoders {
		minted := e.declaredSubjects()
		if !referenced[i] {
			if err := e.mintDeclarations(); err != nil {
				return nil, fmt.Errorf("%s: %w", e.file.Name(), err)
			}
			minted = e.minted
		}
		if err := declaredOnce(declaredIn, minted); err != nil {
			return nil, err
		}
	}
	return recordedElementIDs(res, encoders), nil
}

// recordedElementIDs records each written declaration's id from the encoders' identity tables, making no claim.
func recordedElementIDs(res *resolve.Resolver, encoders []*encoder) *ElementIDs {
	ids := newElementIDTables(res, encoders)
	for _, e := range encoders {
		parents := e.parentDeclarations()
		for _, node := range e.writtenDeclarations() {
			ids.recordDeclaration(e, node, parents)
		}
	}
	return ids
}

func newElementIDTables(res *resolve.Resolver, encoders []*encoder) *ElementIDs {
	return &ElementIDs{byNode: map[ast.Node]string{}, bySpan: map[spanKey]string{}, byName: map[string]string{}, addressByID: map[string]string{}, addressBySpan: map[spanKey]string{},
		membershipByNode: map[ast.Node]string{}, membershipBySpan: map[spanKey]string{}, membershipByName: map[string]string{},
		relationshipByNode: map[ast.Node]string{}, relationshipBySpan: map[spanKey]string{},
		conjugateByNode: map[ast.Node]conjugateIDs{}, conjugateBySpan: map[spanKey]conjugateIDs{},
		partByNode: map[partKey]partIDs{}, partBySpan: map[spanPartKey]partIDs{},
		res: res, encoders: encoders}
}

func (ids *ElementIDs) recordDeclaration(e *encoder, node ast.Node, parents map[ast.Node]ast.Node) {
	fqn := e.names.FQN[node]
	subject := e.ids.subjectForNode(node, fqn)
	id := rdf.LocalName(subject.Value)
	ids.byNode[node] = id
	ids.bySpan[spanKey{e.file.Name(), node.Span()}] = id
	if fqn != "" {
		ids.byName[fqn] = id
		ids.addressByID[id] = fqn
		ids.addressBySpan[spanKey{e.file.Name(), node.Span()}] = fqn
	}
	if membership, ok := e.writtenOwningMembership(node, parents[node], fqn); ok {
		local := rdf.LocalName(membership.Value)
		ids.membershipByNode[node] = local
		ids.membershipBySpan[spanKey{e.file.Name(), node.Span()}] = local
		ids.membershipByName[fqn] = local
	}
	if def, ok := node.(*ast.Definition); ok && def.Kind == ast.DefPort {
		conjugate := e.ids.conjugateIDsOf(subject)
		ids.conjugateByNode[node] = conjugate
		ids.conjugateBySpan[spanKey{e.file.Name(), node.Span()}] = conjugate
	}
	ids.recordValuePart(e, node, subject)
	ids.recordFilterCondition(e, node, subject)
	ids.recordSendArguments(e, node)
	ids.recordGuard(e, node, subject)
	ids.recordStatementOperands(e, node, subject)
	ids.recordConstraintResult(e, node, subject)
	ids.recordResultExpression(e, node, parents[node], subject)
	ids.recordDefaultMultiplicity(e, node, subject)
	ids.recordConnectorEnds(e, node, subject)
	ids.recordFlowEndChains(e, node, subject)
	ids.recordSuccessionEnds(e, node, subject)
	ids.recordFlowEnds(e, node, subject)
	ids.recordTransitionSuccession(e, node, subject)
	ids.recordTransitionHead(e, node, subject)
	ids.recordSatisfySubjects(e, node, subject)
	ids.registerHeadChains(e, subject, chainTargets(e.writtenHeadClauses(node, parents[node], parents)))
	for key, id := range e.writtenRelationships(node, parents[node], subject, parents) {
		ids.relationshipByNode[key] = id
		ids.relationshipBySpan[spanKey{e.file.Name(), ClauseSpan(key)}] = id
	}
}

func (ids *ElementIDs) recordValuePart(e *encoder, node ast.Node, subject rdf.Term) {
	valued, _, _, ok := ast.ValuePartOf(node)
	if !ok {
		return
	}
	// The value expression a declaration's value part writes, and the
	// FeatureValue that owns it (featureValue, expressionOwnership).
	ids.recordOwnedExpression(e, valued, subject, pValue)
}

// recordSendArguments files the parameters a send owns for its arguments (encodeSendArguments) under the
// send at "arg%d", the argument's position, and each value written under its parameter, with its parts.
func (ids *ElementIDs) recordSendArguments(e *encoder, node ast.Node) {
	send := symbols.SendStatementOf(node)
	if send == nil {
		return
	}
	fqn := e.names.FQN[node]
	arguments, written := naming.SendArguments(send)
	index := 0
	for i, argument := range arguments {
		if !written[i] {
			continue
		}
		param := e.ids.subjectFor(naming.Positional(fqn, index))
		index++
		slot := fmt.Sprintf("arg%d", i)
		part := partIDs{element: rdf.LocalName(param.Value), membership: rdf.LocalName(rdf.OwningMembershipIRIOf(param).Value)}
		ids.partByNode[partKey{send, slot}] = part
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), send.Span()}, slot}] = part
		if argument != nil {
			ids.recordOwnedExpression(e, argument, param, pValue)
		}
	}
}

// recordStatementOperands records the expressions an action-body statement writes at its own slots
// (encodeBehavior, encodeLoop), on the node written as the statement too (naming.NodeStatement), with their parts.
func (ids *ElementIDs) recordStatementOperands(e *encoder, node ast.Node, subject rdf.Term) {
	written := node
	if usage, ok := node.(*ast.Usage); ok {
		node = naming.NodeStatement(usage)
		if usage.Terminates != nil {
			node = usage.Terminates
		}
	}
	record := func(slot string, expression ast.Node) {
		if expression != nil {
			ids.recordOwnedExpression(e, expression, subject, slot)
		}
	}
	switch n := node.(type) {
	case *ast.PerformActionNode:
		record(xExpression, n.ActionRef)
	case *ast.ActionExecutionNode:
		record(xExpression, n.Expression)
	case *ast.AssignmentActionNode:
		if n.Target != nil {
			target := ids.recordNodeParameter(e, n, subject, xTargetParameter, xTargetParameter)
			feature := ids.recordNodeParameter(e, n, target, xTargetParameter+"."+xTargetFeature, xTargetFeature)
			ids.recordNodeParameter(e, n, feature, xTargetParameter+"."+xTargetFeature+"."+xAccessedFeature, xAccessedFeature)
			if base, links := ast.WrittenTarget(n.Target); len(links) > 0 {
				if base != nil {
					ids.recordOwnedExpression(e, base, target, pValue)
				}
				ids.recordAssignmentTarget(e, []ast.Node{written, n}, n.Target, links, subject)
				ids.recordNodeParameterValue(e, n, n.Value, subject, xValueParameter)
				return
			}
		}
		record(xTarget, n.Target)
		ids.recordNodeParameterValue(e, n, n.Value, subject, xValueParameter)
	case *ast.TerminateStatement:
		record(xExpression, n.Target)
	case *ast.IfActionNode:
		record(xCondition, n.Condition)
	case *ast.WhileLoopActionNode:
		switch n.Kind {
		case ast.LoopFor:
			ids.recordLoopVariable(e, n, subject)
			ids.recordNodeParameterValue(e, n, n.Collection, subject, xCollectionParameter)
		case ast.LoopWhile:
			record(xWhileCondition, n.Condition)
			record(xUntilCondition, n.Until)
		default:
			ids.recordNodeParameter(e, n, subject, xEmptyParameter, xEmptyParameter)
			record(xUntilCondition, n.Condition)
		}
		body := e.ids.minted(rdf.IRI(subject.Value+loopBodySuffix), subject, loopBodySuffix)
		ids.recordOwnedPart(e, n, loopBodySlot, body)
	}
}

// loopBodySlot files a loop's body (loopBody) among the loop's parts.
const loopBodySlot = "loopBody"

// recordNodeParameter records the ReferenceUsage owner writes at slot for a part of statement
// (nodeParameter), filed under statement at path, and returns it.
func (ids *ElementIDs) recordNodeParameter(e *encoder, statement ast.Node, owner rdf.Term, path, slot string) rdf.Term {
	param := e.ids.mintedNode(rdf.ExpressionIRI(owner, slot), owner, slot)
	ids.recordOwnedPart(e, statement, path, param)
	return param
}

// recordNodeParameterValue records the parameter statement writes at slot and the expression
// it is bound to (nodeParameterValue), with its parts.
func (ids *ElementIDs) recordNodeParameterValue(e *encoder, statement, value ast.Node, subject rdf.Term, slot string) {
	if value != nil {
		ids.recordOwnedExpression(e, value, ids.recordNodeParameter(e, statement, subject, slot, slot), pValue)
	}
}

// recordAssignmentTarget records the written target of an assignment (assignmentTargetMember): the
// Membership naming its feature at "ptarget", or the chain Feature it owns with its chainings.
func (ids *ElementIDs) recordAssignmentTarget(e *encoder, statements []ast.Node, target ast.Node, links []*ast.QualifiedName, subject rdf.Term) {
	written := e.ids.mintedNode(rdf.ExpressionIRI(subject, xTarget), subject, xTarget)
	if len(links) == 1 && !ast.QualifiedNameHasChain(links[0]) {
		for _, statement := range statements {
			ids.recordPart(e, statement, "p"+xTarget, partIDs{membership: rdf.LocalName(written.Value)})
		}
		return
	}
	ids.byNode[target] = rdf.LocalName(written.Value)
	ids.bySpan[spanKey{e.file.Name(), target.Span()}] = ids.byNode[target]
	membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(written), written, rdf.OwningMembershipSuffix).Value)
	ids.membershipByNode[target] = membership
	ids.membershipBySpan[spanKey{e.file.Name(), target.Span()}] = membership
	count := 0
	for _, link := range links {
		_, dotted, _ := expressionChainSlot(&ast.FeatureChainExpr{Member: link})
		count += max(dotted, 1)
	}
	for i := 0; i < count; i++ {
		position := fmt.Sprintf("fc%d", i)
		chaining := e.ids.mintedNode(rdf.ExpressionIRI(written, position), written, position)
		ids.recordPart(e, target, position, partIDs{element: rdf.LocalName(chaining.Value)})
	}
}

// recordOwnedPart files element and the membership owning it under node at slot.
func (ids *ElementIDs) recordOwnedPart(e *encoder, node ast.Node, slot string, element rdf.Term) {
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(element), element, rdf.OwningMembershipSuffix)
	ids.recordPart(e, node, slot, partIDs{element: rdf.LocalName(element.Value), membership: rdf.LocalName(membership.Value)})
}

// recordLoopVariable records the ReferenceUsage a `for` loop writes for its variable
// (loopVariable), the membership owning it and the relationships its head states.
func (ids *ElementIDs) recordLoopVariable(e *encoder, loop *ast.WhileLoopActionNode, subject rdf.Term) {
	variable := e.ids.mintedNode(rdf.ExpressionIRI(subject, xLoopVariable), subject, xLoopVariable)
	ids.recordOwnedPart(e, loop, xLoopVariable, variable)
	head := map[ast.Node]string{}
	e.clauseRelationshipIDs(variable, false, loop.VariableRelationships, head)
	for key, id := range head {
		ids.relationshipByNode[key] = id
		ids.relationshipBySpan[spanKey{e.file.Name(), ClauseSpan(key)}] = id
	}
}

// recordGuard records the guard a transition owns through its TransitionFeatureMembership
// (expressionAs at xGuard), with its parts.
func (ids *ElementIDs) recordGuard(e *encoder, node ast.Node, subject rdf.Term) {
	switch n := node.(type) {
	case *ast.TransitionMember:
		if n.Guard != nil {
			ids.recordOwnedExpression(e, n.Guard, subject, xGuard)
		}
	case *ast.ControlFlowEdge:
		if n.Guard != nil {
			ids.recordOwnedExpression(e, n.Guard, subject, xGuard)
		}
	}
}

// recordOwnedExpression records the expression owner writes at slot, the membership that owns it, and its parts.
func (ids *ElementIDs) recordOwnedExpression(e *encoder, expression ast.Node, owner rdf.Term, slot string) {
	value := e.ids.mintedNode(rdf.ExpressionIRI(owner, slot), owner, slot)
	ids.byNode[expression] = rdf.LocalName(value.Value)
	ids.bySpan[spanKey{e.file.Name(), expression.Span()}] = ids.byNode[expression]
	membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(value), value, rdf.OwningMembershipSuffix).Value)
	ids.membershipByNode[expression] = membership
	ids.membershipBySpan[spanKey{e.file.Name(), expression.Span()}] = membership
	e.registerExpressionIDs(ids, value, expression)
}

// recordFilterCondition records the condition a `filter` member writes at `filter` under
// itself, the ElementFilterMembership that owns it (encode, *ast.FilterMember), for the id reader.
func (ids *ElementIDs) recordFilterCondition(e *encoder, node ast.Node, subject rdf.Term) {
	filter, ok := node.(*ast.FilterMember)
	if !ok || filter.Condition == nil {
		return
	}
	condition := e.ids.mintedNode(rdf.ExpressionIRI(subject, xFilter), subject, xFilter)
	ids.byNode[filter.Condition] = rdf.LocalName(condition.Value)
	ids.bySpan[spanKey{e.file.Name(), filter.Condition.Span()}] = ids.byNode[filter.Condition]
	ids.membershipByNode[filter.Condition] = rdf.LocalName(subject.Value)
	ids.membershipBySpan[spanKey{e.file.Name(), filter.Condition.Span()}] = ids.membershipByNode[filter.Condition]
	e.registerExpressionIDs(ids, condition, filter.Condition)
}

// recordConstraintResult records a bare condition's expression under the member stating it, with
// its parts, for the reflective result expression that declares the expression (ConstraintResultMember).
func (ids *ElementIDs) recordConstraintResult(e *encoder, node ast.Node, subject rdf.Term) {
	c, ok := node.(*ast.ConstraintMember)
	if !ok || c.Keyword != "" || c.Name != "" || c.Body != nil || c.Expression == nil {
		return
	}
	id := rdf.LocalName(subject.Value)
	ids.byNode[c.Expression] = id
	ids.bySpan[spanKey{e.file.Name(), c.Expression.Span()}] = id
	if membership, ok := ids.membershipByNode[node]; ok {
		ids.membershipByNode[c.Expression] = membership
		ids.membershipBySpan[spanKey{e.file.Name(), c.Expression.Span()}] = membership
	}
	e.registerExpressionIDs(ids, subject, c.Expression)
}

// recordResultExpression records the parts of a bare expression a definition's or usage's body
// states (ResultExpressionMembership) under the member it is written as, as recordConstraintResult does.
func (ids *ElementIDs) recordResultExpression(e *encoder, node, parent ast.Node, subject rdf.Term) {
	if !ast.IsExpression(node) || ast.DeclMembers(parent) == nil {
		return
	}
	for _, member := range localMembers(parent) {
		if m, ok := member.(*ast.Membership); ok {
			member = m.Member
		}
		if member == node {
			e.registerExpressionIDs(ids, subject, node)
			return
		}
	}
}

// recordDefaultMultiplicity records the Multiplicity a usage's implicit [1..1] or an individual
// definition is parsed with, or the range a usage writes, and its OwningMembership, for the id reader.
func (ids *ElementIDs) recordDefaultMultiplicity(e *encoder, node ast.Node, subject rdf.Term) {
	if decl, ok := node.(*ast.MultiplicityDecl); ok {
		ids.recordMultiplicityBounds(e, node, subject, decl.Range)
		return
	}
	sym := e.ids.declSym[node]
	if sym == nil {
		return
	}
	var element, membership rdf.Term
	switch {
	case semantics.UsageMultiplicityOf(sym) != nil:
		// A written range is the MultiplicityRange the head owns in the same place (multiplicity).
		element, membership = e.ids.multiplicityRange(subject)
		ids.recordMultiplicityBounds(e, node, subject, semantics.UsageMultiplicityOf(sym))
	case e.ids.model.ImpliesDefaultMultiplicity(sym):
		element = e.ids.mintedNode(rdf.ExpressionIRI(subject, pMultiplicity), subject, pMultiplicity)
		membership = e.ids.minted(rdf.OwningMembershipIRIOf(element), element, rdf.OwningMembershipSuffix)
	default:
		return
	}
	part := partIDs{element: rdf.LocalName(element.Value), membership: rdf.LocalName(membership.Value)}
	ids.partByNode[partKey{node, pMultiplicity}] = part
	ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, pMultiplicity}] = part
}

func (ids *ElementIDs) recordConnectorEnds(e *encoder, node ast.Node, subject rdf.Term) {
	for i, end := range writtenConnectorEnds(node) {
		if end == nil {
			continue
		}
		feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, rdf.ConnectorEndPosition(i)), subject, rdf.ConnectorEndPosition(i))
		ids.byNode[end] = rdf.LocalName(feature.Value)
		ids.bySpan[spanKey{e.file.Name(), end.Span()}] = ids.byNode[end]
		// The end states its implicit [1..1] as a usage does (connectorEnd).
		ids.recordDefaultMultiplicity(e, end, feature)
		// The head owns each end through a membership minted beside it (bindingEnds).
		membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix).Value)
		ids.membershipByNode[end] = membership
		ids.membershipBySpan[spanKey{e.file.Name(), end.Span()}] = membership
		// A chain end's ReferenceSubsetting owns the chain Feature it denotes (chainFeature).
		if _, chained := end.AttachedTarget().(*ast.FeatureChainExpr); chained || qualifiedNameChained(end.AttachedTarget()) {
			chainNode := e.ids.mintedNode(rdf.ExpressionIRI(feature, "chain"), feature, "chain")
			chain := rdf.LocalName(chainNode.Value)
			ids.partByNode[partKey{end, "chain"}] = partIDs{element: chain}
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), end.Span()}, "chain"}] = partIDs{element: chain}
			// The chain Feature owns one FeatureChaining per link, minted beside it (featureChainings).
			for i := 0; i < endChainLinks(end.AttachedTarget()); i++ {
				position := fmt.Sprintf("fc%d", i)
				chaining := e.ids.mintedNode(rdf.ExpressionIRI(chainNode, position), chainNode, position)
				recorded := partIDs{element: rdf.LocalName(chaining.Value)}
				ids.partByNode[partKey{end, "chain." + position}] = recorded
				ids.partBySpan[spanPartKey{spanKey{e.file.Name(), end.Span()}, "chain." + position}] = recorded
			}
		}
	}
	// A flow's `from`/`to` ends are minted off the flow at their position (connectorEnd, messageEnd), each
	// owned through a membership beside it; a flow end owns the flow feature redefining its last segment.
	usage, ok := node.(*ast.Usage)
	if !ok || usage.FlowEnds == nil {
		return
	}
	for i, end := range []ast.Node{usage.FlowEnds.From, usage.FlowEnds.To} {
		if end == nil {
			continue
		}
		slot := rdf.ConnectorEndPosition(i)
		feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		ids.byNode[end] = rdf.LocalName(feature.Value)
		ids.bySpan[spanKey{e.file.Name(), end.Span()}] = ids.byNode[end]
		membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix).Value)
		ids.membershipByNode[end] = membership
		ids.membershipBySpan[spanKey{e.file.Name(), end.Span()}] = membership
		if usage.Keyword == "message" {
			continue
		}
		flowFeature := rdf.LocalName(e.ids.mintedNode(rdf.ExpressionIRI(feature, "ff"), feature, "ff").Value)
		ids.partByNode[partKey{end, "ff"}] = partIDs{element: flowFeature}
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), end.Span()}, "ff"}] = partIDs{element: flowFeature}
	}
}

// recordFlowEndChains files the chain Feature a flow's end references ahead of its payload (flowEndReferences) and
// that chain's FeatureChainings under the chain as written (`a.b` of `flow a.b.x to c.y`), at "chain" and "chain.fcN".
func (ids *ElementIDs) recordFlowEndChains(e *encoder, node ast.Node, subject rdf.Term) {
	usage, ok := node.(*ast.Usage)
	if !ok || !verbatimUsage(usage) || (usage.Kind == ast.UsageFlow && usage.Keyword == "message") {
		return
	}
	for i := range 2 {
		prefix := ast.FlowEndChainPrefix(usage, i)
		if prefix == nil {
			continue
		}
		slot := rdf.ConnectorEndPosition(i)
		end := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		chain := e.ids.mintedNode(rdf.ExpressionIRI(end, "chain"), end, "chain")
		file := func(slot string, element rdf.Term) {
			recorded := partIDs{element: rdf.LocalName(element.Value)}
			ids.partByNode[partKey{prefix, slot}] = recorded
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), prefix.Span()}, slot}] = recorded
		}
		file("chain", chain)
		for link := range endChainLinks(prefix) {
			position := fmt.Sprintf("fc%d", link)
			file("chain."+position, e.ids.mintedNode(rdf.ExpressionIRI(chain, position), chain, position))
		}
	}
}

// transitionLinkParameterSlots name a transition's link parameters off its id (transitionHeadMembers):
// the one every head owns, then the one ahead of a trigger.
var transitionLinkParameterSlots = [2]string{"linkparam", "triggerparam"}

// recordTransitionHead files what a transition's head owns (transitionHeadMembers): its source's Membership at
// "psourcemember", its link parameters at "linkparam" and "triggerparam", its trigger's accept at "trigger".
func (ids *ElementIDs) recordTransitionHead(e *encoder, node ast.Node, subject rdf.Term) {
	var sourceMember bool
	slots := transitionLinkParameterSlots[:1]
	switch n := node.(type) {
	case *ast.TransitionMember:
		// A guarded `succession first a if g then b` owns the same parts (encodeTransition).
		if n.Target == nil {
			return
		}
		sourceMember = qualifiedText(n.Source) != "" && !qualifiedNameHasChain(n.Source) ||
			qualifiedText(n.Source) == "" && e.transitionSourceTerm(n, nil, nil, e.names.Preceding[n]).Value != ""
		if naming.TriggerPayload(e.file, n) != nil {
			slots = transitionLinkParameterSlots[:]
		}
	case *ast.ControlFlowEdge:
		// A decision's branch and a state body's `then x;` name their positional source (targetTransitionHeadMembers).
		sourceMember = e.transitionSourceTerm(n, n.Source, n.SourceMember, e.names.Preceding[n]).Value != ""
	case *ast.SuccessionEdge:
		if !e.names.TargetTransitions[n] {
			return
		}
		sourceMember = e.transitionSourceTerm(n, n.Source, n.SourceMember, e.names.Preceding[n]).Value != ""
	default:
		return
	}
	file := func(slot string, part partIDs) {
		ids.partByNode[partKey{node, slot}] = part
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot}] = part
	}
	if sourceMember {
		file("psourcemember", partIDs{membership: rdf.LocalName(rdf.ExpressionIRI(subject, "sourcemember").Value)})
	}
	for _, slot := range slots {
		feature := rdf.IRI(subject.Value + "_" + slot)
		file(slot, partIDs{element: rdf.LocalName(feature.Value), membership: rdf.LocalName(rdf.OwningMembershipIRIOf(feature).Value)})
	}
	if len(slots) > 1 {
		// The trigger's accept (encodeTrigger) declares no node of its own: its payload's is the trigger.
		accepter := e.ids.subjectFor(e.names.FQN[node] + "::" + naming.TriggerSegment)
		file("trigger", partIDs{element: rdf.LocalName(accepter.Value), membership: rdf.LocalName(rdf.OwningMembershipIRIOf(accepter).Value)})
	}
}

// recordTransitionSuccession files the succession a transition owns (transitionSuccession) under the
// transition's node at the slot "succession", and its transitionLink, so the query leg reads the conversion's ids.
func (ids *ElementIDs) recordTransitionSuccession(e *encoder, node ast.Node, subject rdf.Term) {
	switch n := node.(type) {
	case *ast.TransitionMember:
		// A guarded `succession first a if g then b` owns the same parts (encodeTransition).
		if n.Target == nil {
			return
		}
	case *ast.ControlFlowEdge:
	case *ast.SuccessionEdge:
		if !e.names.TargetTransitions[n] {
			return
		}
	default:
		return
	}
	succession := e.ids.minted(rdf.IRI(subject.Value+transitionSuccessionSuffix), subject, transitionSuccessionSuffix)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(succession), succession, rdf.OwningMembershipSuffix)
	recorded := partIDs{element: rdf.LocalName(succession.Value), membership: rdf.LocalName(membership.Value)}
	ids.partByNode[partKey{node, "succession"}] = recorded
	ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, "succession"}] = recorded
	// The transitionLink the transition owns last (transitionLinkMember) files at "transitionlink".
	link := e.ids.minted(rdf.IRI(subject.Value+transitionLinkSuffix), subject, transitionLinkSuffix)
	linkMembership := e.ids.minted(rdf.OwningMembershipIRIOf(link), link, rdf.OwningMembershipSuffix)
	transitionLink := partIDs{element: rdf.LocalName(link.Value), membership: rdf.LocalName(linkMembership.Value)}
	ids.partByNode[partKey{node, "transitionlink"}] = transitionLink
	ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, "transitionlink"}] = transitionLink
	for i := 0; i < 2; i++ {
		// The succession's two ends and the target end's ReferenceSubsetting are minted under it (transitionSuccession).
		slot := fmt.Sprintf("succession.end%d", i)
		feature := e.ids.mintedNode(rdf.ExpressionIRI(succession, rdf.ConnectorEndPosition(i)), succession, rdf.ConnectorEndPosition(i))
		endMembership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
		end := partIDs{element: rdf.LocalName(feature.Value), membership: rdf.LocalName(endMembership.Value)}
		ids.partByNode[partKey{node, slot}] = end
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot}] = end
		if i == 1 {
			reference := partIDs{element: e.referenceSubsettingID(feature)}
			ids.partByNode[partKey{node, slot + ".rs"}] = reference
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot + ".rs"}] = reference
		}
	}
}

// recordSuccessionEnds records the ends minted at end0/end1 under a `then` edge (encodeSuccessionEdge) or a
// `first a then b;` (initialSuccessionEnds), with their memberships and the ReferenceSubsetting of a stated end.
func (ids *ElementIDs) recordSuccessionEnds(e *encoder, node ast.Node, subject rdf.Term) {
	var stated [2]bool
	switch n := node.(type) {
	case *ast.SuccessionEdge:
		// A state body's `then x;` after a state is written as a TransitionUsage (encodeTargetTransition): no ends.
		if e.names.TargetTransitions[n] || !semantics.SuccessionMintsEnds(n) {
			return
		}
		stated[1] = e.successionTargetStated(n)
	case *ast.InitialNode:
		if !n.Named() || qualifiedText(n.Successor) == "" {
			return
		}
		stated = [2]bool{true, true}
	default:
		return
	}
	for i := 0; i < 2; i++ {
		slot := rdf.ConnectorEndPosition(i)
		feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
		recorded := partIDs{element: rdf.LocalName(feature.Value), membership: rdf.LocalName(membership.Value)}
		ids.partByNode[partKey{node, slot}] = recorded
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot}] = recorded
		if stated[i] {
			reference := partIDs{element: e.referenceSubsettingID(feature)}
			ids.partByNode[partKey{node, slot + ".rs"}] = reference
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot + ".rs"}] = reference
		}
	}
}

// recordFlowEnds records the ids the conversion mints for a flow's two FlowEnds at end0/end1: the end and its
// EndFeatureMembership, its ReferenceSubsetting (`.rs`), its ReferenceUsage (`.ff`) and that usage's Redefinition (`.ff.rd0`).
func (ids *ElementIDs) recordFlowEnds(e *encoder, node ast.Node, subject rdf.Term) {
	usage, ok := node.(*ast.Usage)
	if !ok || !semantics.FlowMintsEnds(usage) {
		return
	}
	targets := [2]ast.Node{usage.FlowEnds.From, usage.FlowEnds.To}
	for i, target := range targets {
		slot := rdf.ConnectorEndPosition(i)
		feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
		ids.recordPart(e, node, slot, partIDs{element: rdf.LocalName(feature.Value), membership: rdf.LocalName(membership.Value)})
		if len(flowEndSegmentsOf(ast.EndTarget(target))) > 1 {
			ids.recordPart(e, node, slot+".rs", partIDs{element: e.referenceSubsettingID(feature)})
		}
		flowFeature := e.ids.mintedNode(rdf.ExpressionIRI(feature, "ff"), feature, "ff")
		flowMembership := e.ids.minted(rdf.OwningMembershipIRIOf(flowFeature), flowFeature, rdf.OwningMembershipSuffix)
		ids.recordPart(e, node, slot+".ff", partIDs{element: rdf.LocalName(flowFeature.Value), membership: rdf.LocalName(flowMembership.Value)})
		redefinition := rdf.RelationshipIRI(flowFeature, relationshipSuffix(ast.RelRedefines, false, 1, 0))
		ids.recordPart(e, node, slot+".ff.rd0", partIDs{element: rdf.LocalName(redefinition.Value)})
	}
}

// recordPart files the ids of the part at slot of node, by node and by span.
// recordMultiplicityBounds records the bounds a written range states and their
// OwningMemberships, minted off the element declaring the range (multiplicityBound).
func (ids *ElementIDs) recordMultiplicityBounds(e *encoder, node ast.Node, subject rdf.Term, mult *ast.Multiplicity) {
	if mult == nil {
		return
	}
	lower, upper := mult.Lower, mult.Upper
	if !mult.IsRange {
		lower, upper = nil, mult.Lower
	}
	for _, bound := range []struct {
		property string
		node     ast.Node
	}{{pLowerBound, lower}, {pUpperBound, upper}} {
		if bound.node == nil {
			continue
		}
		element := e.ids.mintedNode(rdf.ExpressionIRI(subject, bound.property), subject, bound.property)
		membership := e.ids.minted(rdf.OwningMembershipIRIOf(element), element, rdf.OwningMembershipSuffix)
		ids.recordPart(e, node, bound.property, partIDs{element: rdf.LocalName(element.Value), membership: rdf.LocalName(membership.Value)})
	}
}

func (ids *ElementIDs) recordPart(e *encoder, node ast.Node, slot string, recorded partIDs) {
	ids.partByNode[partKey{node, slot}] = recorded
	ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot}] = recorded
}

// flowEndSegmentsOf is the names a flow end's target is written as, outermost first.
func flowEndSegmentsOf(target ast.Node) []*ast.QualifiedName {
	switch target := target.(type) {
	case *ast.QualifiedName:
		return []*ast.QualifiedName{target}
	case *ast.FeatureChainExpr:
		return featureChainSegments(target)
	}
	return nil
}

// successionTargetStated reports whether the target end of a `then` succession reference-subsets a
// feature: the target it names, the library's done, or a member after it the conversion addresses.
func (e *encoder) successionTargetStated(edge *ast.SuccessionEdge) bool {
	if edge.Target != nil {
		return true
	}
	if _, done := edge.TargetMember.(*ast.FinalNode); done {
		return true
	}
	if edge.TargetMember != nil {
		_, ok := e.names.FQN[edge.TargetMember]
		return ok
	}
	return false
}

// endChainLinks counts the features an end's chain target is written as, as the
// conversion links them (qualifiedChainReferences, featureChainSegments).
func endChainLinks(target ast.Node) int {
	switch target := target.(type) {
	case *ast.FeatureChainExpr:
		return len(featureChainSegments(target))
	case *ast.QualifiedName:
		links := 1
		for _, part := range target.Parts[1:] {
			if part.Chained {
				links++
			}
		}
		return links
	}
	return 0
}

func qualifiedNameChained(target ast.Node) bool {
	name, ok := target.(*ast.QualifiedName)
	return ok && qualifiedNameHasChain(name)
}

func (ids *ElementIDs) recordSatisfySubjects(e *encoder, node ast.Node, subject rdf.Term) {
	for _, rel := range writtenSatisfySubjects(node) {
		// The subject parameter a `by` clause declares, and its membership (subjectParameter).
		usage := e.ids.minted(rdf.RelationshipIRI(subject, rdf.SubjectParameterSuffix), subject, rdf.SubjectParameterSuffix)
		ids.byNode[rel] = rdf.LocalName(usage.Value)
		ids.bySpan[spanKey{e.file.Name(), rel.Span()}] = ids.byNode[rel]
		membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(usage), usage, rdf.OwningMembershipSuffix).Value)
		ids.membershipByNode[rel] = membership
		ids.membershipBySpan[spanKey{e.file.Name(), rel.Span()}] = membership
		ids.recordSatisfySubjectValue(e, rel, usage)
	}
}

// recordSatisfySubjectValue records the ids of a subject's `by` value: a plain name's as any
// value part's; a chain's FeatureReferenceExpression owning its chain Feature at `referent`
// (subjectFeatureChainValue), the FeatureChainings and the result.
func (ids *ElementIDs) recordSatisfySubjectValue(e *encoder, rel *ast.Relationship, usage rdf.Term) {
	// The clause and its target share one span, so the value is a part of the clause at
	// `value`; the span fallbacks read it for an expression node at the clause's span.
	value := e.ids.mintedNode(rdf.ExpressionIRI(usage, pValue), usage, pValue)
	membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(value), value, rdf.OwningMembershipSuffix).Value)
	ids.byNode[rel.Target] = rdf.LocalName(value.Value)
	ids.membershipByNode[rel.Target] = membership
	recorded := partIDs{element: rdf.LocalName(value.Value), membership: membership}
	ids.partByNode[partKey{rel, "value"}] = recorded
	ids.partBySpan[spanPartKey{spanKey{e.file.Name(), rel.Span()}, "value"}] = recorded
	chain := ast.ReceiverChain(rel.Target)
	if chain == nil {
		e.registerExpressionIDs(ids, value, rel.Target)
		return
	}
	e.registerExpressionPart(ids, value, rel.Target, "referent")
	referent := e.ids.mintedNode(rdf.ExpressionIRI(value, "referent"), value, "referent")
	for i := range chain {
		position := fmt.Sprintf("fc%d", i)
		chaining := e.ids.mintedNode(rdf.ExpressionIRI(referent, position), referent, position)
		recorded := partIDs{element: rdf.LocalName(chaining.Value)}
		ids.partByNode[partKey{rel.Target, "referent." + position}] = recorded
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), rel.Target.Span()}, "referent." + position}] = recorded
	}
	e.registerExpressionPart(ids, value, rel.Target, "out")
}

// satisfySubjectValueAt is the id pair of a satisfy subject's value when decl is an expression
// node at a `by` clause's span (the two share it); false for the clause itself or any other node.
func (ids *ElementIDs) satisfySubjectValueAt(doc string, decl ast.Node) (partIDs, bool) {
	if _, isClause := decl.(*ast.Relationship); isClause || decl == nil {
		return partIDs{}, false
	}
	recorded, ok := ids.partBySpan[spanPartKey{spanKey{doc, decl.Span()}, "value"}]
	return recorded, ok
}

// writtenRelationships are the ids of the relationship elements the writer makes for the
// declaration at node, subject, by the node each is written for: one per target of each
// head clause materializeRelationships emits (the clause; the type of a typing the head
// writes without a clause, the multiplicity a `multiplicity m subsets n` names; the usage
// itself for an object no clause states), the ReferenceSubsetting of a bound end or an `end` feature's
// `references` (the end, or the clause), and the Annotation of a dependency's prefix
// metadata (the metadata).
func (e *encoder) writtenRelationships(node, parent ast.Node, subject rdf.Term, parents map[ast.Node]ast.Node) map[ast.Node]string {
	out := map[ast.Node]string{}
	e.writtenEndFeatureReferences(node, subject, out)
	e.writtenDependencyAnnotation(node, parent, subject, out)
	e.writtenClauseRelationships(node, parent, subject, parents, out)
	e.writtenBoundEndReferences(node, subject, out)
	e.writtenConstraintReference(node, subject, out)
	return out
}

// writtenConstraintReference records the ReferenceSubsetting of an assume or require member
// stated by reference alone (`require r;`, requirementCondition), by the member.
func (e *encoder) writtenConstraintReference(node ast.Node, subject rdf.Term, out map[ast.Node]string) {
	if ast.ConstraintReferenceOf(node) == nil {
		return
	}
	suffix := referenceSubsettingSuffix(1, 0)
	out[node] = rdf.LocalName(e.ids.minted(rdf.RelationshipIRI(subject, suffix), subject, suffix).Value)
}

// referenceSubsettingID is the id of the ReferenceSubsetting written under feature (referenceSubsetting).
func (e *encoder) referenceSubsettingID(feature rdf.Term) string {
	return rdf.LocalName(e.ids.mintedNode(rdf.ExpressionIRI(feature, "rs"), feature, "rs").Value)
}

// writtenEndFeatureReferences records the ReferenceSubsetting of each `references` clause
// of an `end` feature (endReferences), by the clause.
func (e *encoder) writtenEndFeatureReferences(node ast.Node, subject rdf.Term, out map[ast.Node]string) {
	usage, ok := node.(*ast.Usage)
	if !ok || !usage.IsEnd {
		return
	}
	for _, rel := range usage.Relationships {
		if rel != nil && rel.Kind == ast.RelReferences && rel.Target != nil {
			out[rel] = e.referenceSubsettingID(subject)
		}
	}
}

// writtenDependencyAnnotation records the Annotation written for a dependency's prefix
// metadata, by the metadata.
func (e *encoder) writtenDependencyAnnotation(node, parent ast.Node, subject rdf.Term, out map[ast.Node]string) {
	if _, ok := node.(*ast.PrefixMetadata); !ok {
		return
	}
	if _, dependency := parent.(*ast.Dependency); dependency {
		out[node] = rdf.LocalName(e.ids.minted(rdf.RelationshipIRI(subject, AnnotationSuffix), subject, AnnotationSuffix).Value)
	}
}

// writtenClauseRelationships records the relationship written for each distinct target of the
// head's clauses (materializeRelationships), by the clause or by the target of an implicit one.
func (e *encoder) writtenClauseRelationships(node, parent ast.Node, subject rdf.Term, parents map[ast.Node]ast.Node, out map[ast.Node]string) {
	e.clauseRelationshipIDs(subject, isClassifier(declaredMetaclass(node, e.file.Kind() == source.KindKerML)), e.writtenHeadClauses(node, parent, parents), out)
}

// clauseRelationshipIDs records, into out, the relationship materialized under subject for
// each of clauses, by the clause or by the target of an implicit one.
func (e *encoder) clauseRelationshipIDs(subject rdf.Term, classifier bool, clauses []*ast.Relationship, out map[ast.Node]string) {
	chains := chainTargets(clauses)
	for _, kind := range materializedKinds {
		objects, at := e.clauseObjects(subject, clauses, kind, chains)
		for rel, i := range at {
			suffix := relationshipSuffix(kind, classifier, len(objects), i)
			key := ast.Node(rel)
			if rel.Span().Len == 0 {
				key = rel.Target
			}
			out[key] = rdf.LocalName(e.ids.minted(rdf.RelationshipIRI(subject, suffix), subject, suffix).Value)
		}
	}
}

// writtenHeadClauses are headClauses plus the objects a usage states without a clause (encode):
// a metadata body member's implicit redefinition, a bare `variant x;`'s reference.
func (e *encoder) writtenHeadClauses(node, parent ast.Node, parents map[ast.Node]ast.Node) []*ast.Relationship {
	clauses := headClauses(node)
	usage, ok := node.(*ast.Usage)
	if !ok {
		return clauses
	}
	if e.implicitMetadataBodyTarget(inMetadataBody(usage, parent, parents), usage).Value != "" {
		clauses = append(append([]*ast.Relationship{}, clauses...), &ast.Relationship{Kind: ast.RelRedefines, Target: usage})
	}
	if e.variantReferenceTarget(usage).Value != "" {
		clauses = append(append([]*ast.Relationship{}, clauses...), &ast.Relationship{Kind: ast.RelReferences, Target: usage})
	}
	return clauses
}

// clauseObjects are the objects the head's clauses of kind state and each clause's position among
// them, as pendingRelationships orders them: the distinct ones, then each repeat (`: T, T`).
func (e *encoder) clauseObjects(subject rdf.Term, clauses []*ast.Relationship, kind ast.RelationshipKind, chains map[*ast.Relationship]int) ([]string, map[*ast.Relationship]int) {
	var objects, repeated []string
	var repeats []*ast.Relationship
	at := map[*ast.Relationship]int{}
	for _, rel := range clauses {
		if rel == nil || rel.Target == nil || rel.Kind != kind {
			continue
		}
		object := e.clauseObject(subject, rel, chains)
		if kind != ast.RelAnnotates && slices.Contains(objects, object) {
			repeated = append(repeated, object)
			repeats = append(repeats, rel)
			continue
		}
		at[rel] = len(objects)
		objects = append(objects, object)
	}
	for i, rel := range repeats {
		at[rel] = len(objects) + i
	}
	return append(objects, repeated...), at
}

// writtenBoundEndReferences records the ReferenceSubsetting of each end feature a head
// binds (bindingEnds), by the end and by the `references` clause naming its target.
func (e *encoder) writtenBoundEndReferences(node ast.Node, subject rdf.Term, out map[ast.Node]string) {
	for i, end := range writtenConnectorEnds(node) {
		if end == nil {
			continue
		}
		feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, rdf.ConnectorEndPosition(i)), subject, rdf.ConnectorEndPosition(i))
		out[end] = e.referenceSubsettingID(feature)
		for _, rel := range end.Relationships {
			if rel != nil && rel.Kind == ast.RelReferences && rel.Target == end.AttachedTarget() {
				out[rel] = out[end]
			}
		}
	}
	// A flow end's ReferenceSubsetting is written for its name's prefix, a message end's for the whole
	// name (flowEndReferences, messageEnd); the flow feature's redefinition is a property, no element.
	usage, ok := node.(*ast.Usage)
	if !ok || usage.FlowEnds == nil {
		return
	}
	for i, end := range []ast.Node{usage.FlowEnds.From, usage.FlowEnds.To} {
		if end == nil {
			continue
		}
		slot := rdf.ConnectorEndPosition(i)
		feature := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		if usage.Keyword == "message" {
			out[ast.EndTarget(end)] = e.referenceSubsettingID(feature)
			continue
		}
		if prefix, _ := ast.FlowEndSegments(end); prefix != nil {
			out[prefix] = e.referenceSubsettingID(feature)
		}
	}
}

// registerHeadChains records the chain Feature a head clause's chain target denotes (headChain,
// at chain<k>) and its FeatureChainings (fc<n>) under the clause's target, for the id reader.
func (ids *ElementIDs) registerHeadChains(e *encoder, subject rdf.Term, chains map[*ast.Relationship]int) {
	for rel, k := range chains {
		slot := fmt.Sprintf("chain%d", k)
		chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		ids.partByNode[partKey{rel.Target, "chain"}] = partIDs{element: rdf.LocalName(chain.Value)}
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), rel.Target.Span()}, "chain"}] = partIDs{element: rdf.LocalName(chain.Value)}
		for i := 0; i < endChainLinks(rel.Target); i++ {
			position := fmt.Sprintf("fc%d", i)
			chaining := e.ids.mintedNode(rdf.ExpressionIRI(chain, position), chain, position)
			recorded := partIDs{element: rdf.LocalName(chaining.Value)}
			ids.partByNode[partKey{rel.Target, "chain." + position}] = recorded
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), rel.Target.Span()}, "chain." + position}] = recorded
		}
	}
}

// clauseObject tells apart the objects a head's clauses state, as relationships writes them:
// a chain by the chain Feature minted for its clause, a name by its referent, else by text.
func (e *encoder) clauseObject(subject rdf.Term, rel *ast.Relationship, chains map[*ast.Relationship]int) string {
	if k, chained := chains[rel]; chained {
		return rdf.ExpressionIRI(subject, fmt.Sprintf("chain%d", k)).Value
	}
	if name, ok := rel.Target.(*ast.QualifiedName); ok && !qualifiedNameHasChain(name) {
		object := e.reference(name)
		if rel.Kind == ast.RelTyping && rel.Conjugated {
			// `: ~P` names P's conjugate, an object of its own beside `: P` (relationships).
			object = e.conjugateReference(object)
		}
		return object.Value
	}
	return "expr:" + e.text(rel.Target)
}

// inMetadataBody reports whether usage is a member of a metadata usage's body (`@M { x = 1; }`,
// `metadata m : M { … }`), at any depth of usages, as encode marks metadataBodies.
func inMetadataBody(usage *ast.Usage, parent ast.Node, parents map[ast.Node]ast.Node) bool {
	switch p := parent.(type) {
	case *ast.PrefixMetadata:
		return true
	case *ast.Usage:
		return p.Kind == ast.UsageMetadata || inMetadataBody(p, parents[p], parents)
	}
	return false
}

// headClauses are the clauses of a declaration head the writer states as collapsed
// properties and materializes (relationships), as each declaration form passes them:
// an `end` feature's `references` go to endReferences instead, and a bare
// `require c;` is a `references` clause of its own (condition).
func headClauses(node ast.Node) []*ast.Relationship {
	switch n := node.(type) {
	case *ast.Definition:
		return n.Relationships
	case *ast.Comment:
		return aboutClauses(n.About)
	case *ast.Usage:
		rels := nodeRelationships(n, "")
		if !n.IsEnd {
			return rels
		}
		kept := make([]*ast.Relationship, 0, len(rels))
		for _, rel := range rels {
			if rel == nil || rel.Kind != ast.RelReferences || rel.Target == nil {
				kept = append(kept, rel)
			}
		}
		return kept
	case *ast.PrefixMetadata:
		if n.Type == nil {
			return nil
		}
		return append([]*ast.Relationship{{Kind: ast.RelTyping, Target: n.Type}}, aboutClauses(n.About)...)
	case *ast.SubjectMember:
		if n.TypeRef == nil {
			return n.Relationships
		}
		typing := &ast.Relationship{Kind: ast.RelTyping, Target: n.TypeRef}
		return append([]*ast.Relationship{typing}, n.Relationships...)
	case *ast.AssumeMember:
		return conditionClauses(n.Relationships, n.Expression)
	case *ast.RequireMember:
		return conditionClauses(n.Relationships, n.Expression)
	case *ast.CrossFeatureMember:
		return n.Relationships
	case *ast.TransitionMember:
		return n.Relationships
	case *ast.MultiplicityDecl:
		if n.Subsets == nil {
			return nil
		}
		return []*ast.Relationship{{Kind: ast.RelSubsets, Target: n.Subsets}}
	}
	return nil
}

// conditionClauses adds the `references` a bare condition states (`require c;`) to a
// condition member's written clauses, as condition writes it.
func conditionClauses(rels []*ast.Relationship, expr ast.Node) []*ast.Relationship {
	target := conditionReference(expr)
	if target == nil {
		return rels
	}
	return append(append([]*ast.Relationship{}, rels...), &ast.Relationship{Kind: ast.RelReferences, Target: target})
}

// writtenConnectorEnds are the ends of a head that binds them (`connect a to b`),
// by position, as bindingEnds writes them: nil where no end feature is written.
func writtenConnectorEnds(node ast.Node) []*ast.ConnectorEnd {
	usage, ok := node.(*ast.Usage)
	if !ok || !verbatimUsage(usage) || len(usage.ConnectorEnds) == 0 {
		return nil
	}
	ends := make([]*ast.ConnectorEnd, len(usage.ConnectorEnds))
	for i, end := range usage.ConnectorEnds {
		if end != nil && end.AttachedTarget() != nil {
			ends[i] = end
		}
	}
	return ends
}

// spanKey names a declaration by its document and span, across parses of it.
type partKey struct {
	node ast.Node
	slot string
}

type spanPartKey struct {
	span spanKey
	slot string
}

// partIDs are the ids of a synthesized expression parameter and of the
// membership through which its expression owns it.
type partIDs struct {
	element, membership string
}

type spanKey struct {
	doc  string
	span source.Span
}

// OfDeclaration is the elementId written for the element declared at decl in
// document doc, named fqn: the node's own, its span's in a reparse, else Of(fqn).
// OfExpressionPart is the id written for the parameter at slot of the
// expression written at node (`in0`… for its operands and type argument,
// `out` for its result), and of the membership that owns it.
func (ids *ElementIDs) OfExpressionPart(doc string, node ast.Node, slot string) (element, membership string, ok bool) {
	if ids == nil || node == nil {
		return "", "", false
	}
	if part, ok := ids.partByNode[partKey{node, slot}]; ok {
		return part.element, part.membership, true
	}
	if part, ok := ids.partBySpan[spanPartKey{spanKey{doc, node.Span()}, slot}]; ok {
		return part.element, part.membership, true
	}
	return "", "", false
}

// OfBodyParameter is the id written for the named parameter of the expression body at
// body in doc (`in0`… off the body's owner), and its membership's: a parameter has no node.
func (ids *ElementIDs) OfBodyParameter(doc string, body *ast.BodyExpr, name string) (element, membership string, ok bool) {
	if ids == nil || body == nil || name == "" {
		return "", "", false
	}
	for _, decl := range ast.BodyDeclarations(body.Params, body.Members) {
		if decl.Param == nil || decl.Param.Name != name {
			continue
		}
		if part, ok := ids.partBySpan[spanPartKey{spanKey{doc, decl.Param.Span}, decl.Slot()}]; ok {
			return part.element, part.membership, true
		}
		return "", "", false
	}
	return "", "", false
}

// AddressOf is the address the conversion stated for the declared element written with id —
// a qualifiedName, or a positional address (`P::@2::x`); none for a minted or unknown id.
func (ids *ElementIDs) AddressOf(id string) (string, bool) {
	if ids == nil {
		return "", false
	}
	address, ok := ids.addressByID[id]
	return address, ok
}

// OfPositionalMember is the id the conversion writes for the unnamed member at index of the declaration decl of
// doc (a send's argument parameter), which it mints off the declaration's address whatever id that declares.
func (ids *ElementIDs) OfPositionalMember(doc string, decl ast.Node, index int) (string, bool) {
	if ids == nil || decl == nil {
		return "", false
	}
	address, ok := ids.addressBySpan[spanKey{doc, decl.Span()}]
	if !ok {
		return "", false
	}
	for _, e := range ids.encoders {
		if e.file.Name() == doc {
			return rdf.LocalName(e.ids.subjectFor(naming.Positional(address, index)).Value), true
		}
	}
	return "", false
}

func (ids *ElementIDs) OfDeclaration(doc string, decl ast.Node, fqn string) (string, bool) {
	if ids == nil {
		return "", false
	}
	if implied, ok := decl.(*symbols.ImpliedDecl); ok {
		conjugate, ok := ids.conjugateOf(doc, implied)
		return conjugate.element, ok
	}
	if decl != nil {
		if id, ok := ids.byNode[decl]; ok {
			return id, true
		}
		if value, ok := ids.satisfySubjectValueAt(doc, decl); ok {
			return value.element, true
		}
		if id, ok := ids.bySpan[spanKey{doc, decl.Span()}]; ok {
			return id, true
		}
	}
	return ids.Of(fqn)
}

// OwningMembershipOfDeclaration is the elementId written for the owning membership
// of the element declared at decl in doc, named fqn; false for a root or an unknown element.
func (ids *ElementIDs) OwningMembershipOfDeclaration(doc string, decl ast.Node, fqn string) (string, bool) {
	if ids == nil {
		return "", false
	}
	if implied, ok := decl.(*symbols.ImpliedDecl); ok {
		conjugate, ok := ids.conjugateOf(doc, implied)
		return conjugate.membership, ok
	}
	if decl != nil {
		if id, ok := ids.membershipByNode[decl]; ok {
			return id, true
		}
		if value, ok := ids.satisfySubjectValueAt(doc, decl); ok {
			return value.membership, true
		}
		if id, ok := ids.membershipBySpan[spanKey{doc, decl.Span()}]; ok {
			return id, true
		}
	}
	if id, ok := ids.membershipByName[fqn]; ok {
		return id, true
	}
	// A standard library element the model does not declare: its normative membership,
	// or the one minted beside it, as owningMembershipOf writes a reference to it.
	if !strings.Contains(fqn, "::") || len(ids.encoders) == 0 || ids.res == nil || ids.res.Index() == nil {
		return "", false
	}
	facts := ids.encoders[0].ids
	for _, sym := range ids.res.Index().LookupLibrary(fqn) {
		if libraryFQN, ok := facts.libraryElement(sym); ok {
			member := facts.subjectForNode(sym.Decl, libraryFQN)
			return rdf.LocalName(facts.owningMembershipOf(sym.Decl, member).Value), true
		}
	}
	return "", false
}

// RelationshipOf is the elementId written for the relationship element the notation
// implies at node in document doc (writtenRelationships); false where none is written.
func (ids *ElementIDs) RelationshipOf(doc string, node ast.Node) (string, bool) {
	if ids == nil || node == nil {
		return "", false
	}
	if implied, ok := node.(*symbols.ImpliedDecl); ok {
		conjugate, ok := ids.conjugateOf(doc, implied)
		return conjugate.conjugation, ok
	}
	if id, ok := ids.relationshipByNode[node]; ok {
		return id, true
	}
	id, ok := ids.relationshipBySpan[spanKey{doc, ClauseSpan(node)}]
	return id, ok
}

// Of is the elementId written for the element named fqn: the model's own as
// the conversion wrote it, or, for a standard library element the model does
// not declare, the normative id every reference to it carries. False where the
// conversion writes none, as for a library element a model annotates with an
// id of its own, whose references are written by name.
func (ids *ElementIDs) Of(fqn string) (string, bool) {
	if ids == nil || fqn == "" {
		return "", false
	}
	if id, ok := ids.byName[fqn]; ok {
		return id, true
	}
	if len(ids.encoders) == 0 || ids.res == nil || ids.res.Index() == nil {
		return "", false
	}
	facts := ids.encoders[0].ids
	for _, sym := range ids.res.Index().LookupLibrary(fqn) {
		if libraryFQN, ok := facts.libraryElement(sym); ok {
			return rdf.LocalName(facts.subjectForNode(sym.Decl, libraryFQN).Value), true
		}
	}
	return "", false
}

// ElementIDDocument is a document whose elementIds are read: its parse and the
// parse's errors; one given by its text alone is parsed for the conversion.
type ElementIDDocument struct {
	File       *source.SourceFile
	Root       *ast.RootNamespace
	ParseDiags []parser.Diagnostic
}

// ElementIDReader reads the elementId Convert writes for each element of a
// model, from one conversion of the model made on first use. A model Convert
// refuses has no ids: the refusal is kept and every read reports it.
type ElementIDReader struct {
	documents []ElementIDDocument
	library   *Library
	once      sync.Once
	ids       *ElementIDs
	err       error
}

// NewElementIDReader reads the elementIds of the model documents make; a
// document without text is not written. Nothing is converted until Read.
func NewElementIDReader(documents []ElementIDDocument) *ElementIDReader {
	return NewElementIDReaderWithLibrary(documents, nil)
}

// NewElementIDReaderWithLibrary reads model IDs over the supplied library snapshot.
func NewElementIDReaderWithLibrary(documents []ElementIDDocument, library *Library) *ElementIDReader {
	return &ElementIDReader{documents: documents, library: library}
}

// Refused reports whether a parse the reader was given has a syntax error, which
// Convert refuses: known without converting, so a host can ask before any read.
func (r *ElementIDReader) Refused() bool {
	if r == nil {
		return false
	}
	return slices.ContainsFunc(r.documents, func(doc ElementIDDocument) bool {
		return doc.File != nil && doc.Root != nil && len(doc.ParseDiags) > 0
	})
}

// Read is the elementId written for the element declared at decl in document
// doc, named fqn (ElementIDs.OfDeclaration), or why the model has none.
func (r *ElementIDReader) Read(doc string, decl ast.Node, fqn string) (string, error) {
	if r == nil {
		return "", nil
	}
	r.once.Do(r.convert)
	if r.err != nil {
		return "", r.err
	}
	id, _ := r.ids.OfDeclaration(doc, decl, fqn)
	return id, nil
}

// ReadAddress is the address the conversion stated for the element written with id
// (ElementIDs.AddressOf); none before a conversion, or for a minted or unknown id.
func (r *ElementIDReader) ReadAddress(id string) (string, bool) {
	if r == nil {
		return "", false
	}
	r.once.Do(r.convert)
	if r.err != nil {
		return "", false
	}
	return r.ids.AddressOf(id)
}

// ReadOwningMembership is the elementId of the owning membership of the element
// declared at decl in doc, named fqn; empty where the conversion writes none.
// ReadExpressionPart reads the ids of the parameter at slot of the expression
// written at node, and of the membership that owns it.
func (r *ElementIDReader) ReadExpressionPart(doc string, node ast.Node, slot string) (element, membership string, err error) {
	if r == nil {
		return "", "", nil
	}
	r.once.Do(r.convert)
	if r.err != nil {
		return "", "", r.err
	}
	element, membership, _ = r.ids.OfExpressionPart(doc, node, slot)
	return element, membership, nil
}

func (r *ElementIDReader) ReadOwningMembership(doc string, decl ast.Node, fqn string) (string, error) {
	if r == nil {
		return "", nil
	}
	r.once.Do(r.convert)
	if r.err != nil {
		return "", r.err
	}
	id, _ := r.ids.OwningMembershipOfDeclaration(doc, decl, fqn)
	return id, nil
}

// ReadRelationship is the elementId of the relationship element the notation implies
// at node in doc — a head clause's, a bound end's reference subsetting, a dependency's
// prefix-metadata annotation; empty where the conversion writes none.
func (r *ElementIDReader) ReadRelationship(doc string, node ast.Node) (string, error) {
	if r == nil {
		return "", nil
	}
	r.once.Do(r.convert)
	if r.err != nil {
		return "", r.err
	}
	id, _ := r.ids.RelationshipOf(doc, node)
	return id, nil
}

// convert mints the ids as Convert writes them: one document is parsed afresh
// from its text, as ToRDF does; several are taken over the trees read.
func (r *ElementIDReader) convert() {
	documents := make([]ModelDocument, 0, len(r.documents))
	for _, doc := range r.documents {
		if doc.File == nil {
			continue
		}
		root, diags := doc.Root, doc.ParseDiags
		if root == nil {
			p := parser.New(doc.File)
			root, diags = p.ParseFile(), p.Diagnostics
		}
		if syntax := parser.SyntaxErrorOf(doc.File.Name(), doc.File, diags); syntax != nil {
			r.err = syntax
			return
		}
		documents = append(documents, ModelDocument{File: doc.File, Root: root})
	}
	if len(documents) == 1 {
		given := documents[0].File
		// ToRDF reads a document in the language its name gives it; a name
		// giving none keeps the language the document was held under.
		kind := source.KindOf(given.Name())
		if kind == source.KindUnknown {
			kind = given.Kind()
		}
		file := source.NewWithKind(given.Name(), given.Bytes(), kind)
		p := parser.New(file)
		root := p.ParseFile()
		if syntax := parser.SyntaxErrorOf(file.Name(), file, p.Diagnostics); syntax != nil {
			r.err = syntax
			return
		}
		e, err := newEncoderWithLibrary(file, root, "", IDQualifiedName, r.library)
		if err != nil {
			r.err = err
			return
		}
		r.ids, r.err = identityIDsOf(e.res, []*encoder{e}, []bool{false})
		return
	}
	r.ids, r.err = newElementIDs(documents, r.library)
}

// writtenSatisfySubjects are the `by` clauses of a satisfy usage the writer emits a
// subject parameter for (subjectParameters).
func writtenSatisfySubjects(node ast.Node) []*ast.Relationship {
	usage, ok := node.(*ast.Usage)
	if !ok || usage.Kind != ast.UsageSatisfy {
		return nil
	}
	var out []*ast.Relationship
	for _, rel := range usage.Relationships {
		if rel != nil && rel.Kind == ast.RelSubject && rel.Target != nil {
			out = append(out, rel)
		}
	}
	return out
}

// conjugateIDs are the ids written for the conjugated port definition a port
// definition implies: the conjugate, its owning membership and its PortConjugation
// (SysML 8.3.11.3), minted as rdf_normative.go's conjugatedPortDefinition writes them.
type conjugateIDs struct {
	element, membership, conjugation string
}

// conjugateIDsOf mints the conjugate's ids for the port definition written as subject.
func (f *identityFacts) conjugateIDsOf(subject rdf.Term) conjugateIDs {
	conjugated := f.minted(rdf.RelationshipIRI(subject, "_conjugated"), subject, "_conjugated")
	membership := f.minted(rdf.OwningMembershipIRIOf(conjugated), conjugated, rdf.OwningMembershipSuffix)
	conjugation := f.minted(rdf.RelationshipIRI(conjugated, "_pc"), conjugated, "_pc")
	return conjugateIDs{
		element:     rdf.LocalName(conjugated.Value),
		membership:  rdf.LocalName(membership.Value),
		conjugation: rdf.LocalName(conjugation.Value),
	}
}

// conjugateOf finds the ids of the conjugate implied for the port definition
// an ImpliedDecl is keyed to, by node in this parse or by span in another.
func (ids *ElementIDs) conjugateOf(doc string, implied *symbols.ImpliedDecl) (conjugateIDs, bool) {
	if implied == nil || implied.Form != symbols.ImpliedConjugatedPortDefinition || implied.Of == nil {
		return conjugateIDs{}, false
	}
	if c, ok := ids.conjugateByNode[implied.Of]; ok {
		return c, true
	}
	c, ok := ids.conjugateBySpan[spanKey{doc, implied.Of.Span()}]
	return c, ok
}

// registerExpressionIDs records the ids the conversion writes for the parts of
// the expression at node, written as subject: each operand (`a%d`) with the
// FeatureValue that owns it, the `in` parameter binding it, the type
// argument's parameter, and the `out` result parameter, then the operands'
// own parts (expressionOperandOwnership, typeArgument, resultParameter).
func (e *encoder) registerExpressionIDs(ids *ElementIDs, subject rdf.Term, node ast.Node) {
	if event, ok := node.(*ast.ChangeEvent); ok && event.Condition != nil {
		// changeArgument: `in0` binds the wrapper `a0`, whose referent is the
		// condition at `change`; the wrapper's result is minted off `a0`.
		e.registerExpressionPart(ids, subject, node, "in0")
		e.registerExpressionPart(ids, subject, node, "a0")
		wrapper := e.ids.mintedNode(rdf.ExpressionIRI(subject, "a0"), subject, "a0")
		change := e.ids.mintedNode(rdf.ExpressionIRI(wrapper, "change"), wrapper, "change")
		ids.byNode[event.Condition] = rdf.LocalName(change.Value)
		ids.bySpan[spanKey{e.file.Name(), event.Condition.Span()}] = ids.byNode[event.Condition]
		membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(change), change, rdf.OwningMembershipSuffix).Value)
		ids.membershipByNode[event.Condition] = membership
		ids.membershipBySpan[spanKey{e.file.Name(), event.Condition.Span()}] = membership
		result := e.ids.mintedNode(rdf.ExpressionIRI(wrapper, "out"), wrapper, "out")
		resultMembership := e.ids.minted(rdf.OwningMembershipIRIOf(result), result, rdf.OwningMembershipSuffix)
		recorded := partIDs{element: rdf.LocalName(result.Value), membership: rdf.LocalName(resultMembership.Value)}
		ids.partByNode[partKey{node, "a0.out"}] = recorded
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, "a0.out"}] = recorded
		e.registerExpressionIDs(ids, change, event.Condition)
		e.registerExpressionPart(ids, subject, node, "out")
		return
	}
	if body, ok := node.(*ast.BodyExpr); ok {
		// bodyExpression: the reference owns the body at `body`, the body its
		// parameters at `in%d` and members at `m%d` (all minted off the
		// reference), and its result at `result`; the reference's `out` follows.
		e.registerExpressionPart(ids, subject, node, "body")
		e.registerBodyDeclarations(ids, subject, body.Params, body.Members)
		if body.Result != nil {
			e.registerExpressionPart(ids, subject, node, "result")
			result := e.ids.mintedNode(rdf.ExpressionIRI(subject, "result"), subject, "result")
			ids.byNode[body.Result] = rdf.LocalName(result.Value)
			ids.bySpan[spanKey{e.file.Name(), body.Result.Span()}] = ids.byNode[body.Result]
			ids.membershipByNode[body.Result] = ids.partByNode[partKey{node, "result"}].membership
			ids.membershipBySpan[spanKey{e.file.Name(), body.Result.Span()}] = ids.membershipByNode[body.Result]
			e.registerExpressionIDs(ids, result, body.Result)
		}
	}
	operands, typeArgument := ast.ExpressionOperands(node)
	for _, operand := range operands {
		child := e.ids.mintedNode(rdf.ExpressionIRI(subject, operand.Slot), subject, operand.Slot)
		ids.byNode[operand.Node] = rdf.LocalName(child.Value)
		ids.bySpan[spanKey{e.file.Name(), operand.Node.Span()}] = ids.byNode[operand.Node]
		if operand.Index >= 0 {
			membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(child), child, rdf.OwningMembershipSuffix).Value)
			ids.membershipByNode[operand.Node] = membership
			ids.membershipBySpan[spanKey{e.file.Name(), operand.Node.Span()}] = membership
			e.registerExpressionPart(ids, subject, node, fmt.Sprintf("in%d", operand.Index))
		}
		e.registerExpressionIDs(ids, child, operand.Node)
	}
	if typeArgument >= 0 {
		slot := fmt.Sprintf("in%d", typeArgument)
		e.registerExpressionPart(ids, subject, node, slot)
		// The parameter's FeatureTyping by the type argument is minted off the parameter (typeArgument).
		typing := ids.partByNode[partKey{node, slot}].element + relationshipSuffix(ast.RelTyping, false, 1, 0)
		ids.recordPart(e, node, slot+".ft0", partIDs{element: typing})
	}
	if slot, _, _ := expressionReferenceSlot(node); slot != "" {
		membership := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		if slot != "function" && !strings.HasPrefix(subject.Value, rdf.Expression) {
			// An expression written as an element of its own mints the Membership beside it (referentMembershipNode).
			membership = e.ids.minted(rdf.RelationshipIRI(subject, "_"+slot), subject, "_"+slot)
		}
		recorded := partIDs{membership: rdf.LocalName(membership.Value)}
		ids.partByNode[partKey{node, slot}] = recorded
		ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot}] = recorded
	}
	if slot, links, ok := expressionChainSlot(node); ok {
		e.registerExpressionPart(ids, subject, node, slot)
		chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
		for i := 0; i < links; i++ {
			position := fmt.Sprintf("fc%d", i)
			chaining := e.ids.mintedNode(rdf.ExpressionIRI(chain, position), chain, position)
			recorded := partIDs{element: rdf.LocalName(chaining.Value)}
			ids.partByNode[partKey{node, slot + "." + position}] = recorded
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot + "." + position}] = recorded
		}
	}
	if resultBearing[expressionMetaclass(node)] {
		e.registerExpressionPart(ids, subject, node, "out")
		if ast.ExpressionTypeResult(node) != nil {
			// The result's FeatureTyping by the type a cast or extent names is minted off the result.
			typing := ids.partByNode[partKey{node, "out"}].element + relationshipSuffix(ast.RelTyping, false, 1, 0)
			ids.recordPart(e, node, "out.ft0", partIDs{element: typing})
		}
	}
}

// registerBodyDeclarations records the ids of an expression body's parameters
// and members as bodyDeclarations mints them off base: a parameter under the
// body node at its slot, a member under its own declaration, each with the
// membership owning it; a parameter's value and nested members follow.
func (e *encoder) registerBodyDeclarations(ids *ElementIDs, base rdf.Term, params []ast.BodyParam, members []ast.Node) {
	for _, decl := range ast.BodyDeclarations(params, members) {
		local := e.ids.mintedNode(rdf.ExpressionIRI(base, decl.Slot()), base, decl.Slot())
		membership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(local), local, rdf.OwningMembershipSuffix).Value)
		if decl.Param != nil {
			recorded := partIDs{element: rdf.LocalName(local.Value), membership: membership}
			ids.partBySpan[spanPartKey{spanKey{e.file.Name(), decl.Param.Span}, decl.Slot()}] = recorded
			if decl.Param.Value != nil {
				value := e.ids.mintedNode(rdf.ExpressionIRI(local, pValue), local, pValue)
				ids.byNode[decl.Param.Value] = rdf.LocalName(value.Value)
				ids.bySpan[spanKey{e.file.Name(), decl.Param.Value.Span()}] = ids.byNode[decl.Param.Value]
				valueMembership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(value), value, rdf.OwningMembershipSuffix).Value)
				ids.membershipByNode[decl.Param.Value] = valueMembership
				ids.membershipBySpan[spanKey{e.file.Name(), decl.Param.Value.Span()}] = valueMembership
				e.registerExpressionIDs(ids, value, decl.Param.Value)
			}
			e.registerBodyDeclarations(ids, local, nil, decl.Param.Members)
			continue
		}
		if decl.Decl == nil {
			continue
		}
		ids.byNode[decl.Decl] = rdf.LocalName(local.Value)
		ids.bySpan[spanKey{e.file.Name(), decl.Decl.Span()}] = ids.byNode[decl.Decl]
		ids.membershipByNode[decl.Decl] = membership
		ids.membershipBySpan[spanKey{e.file.Name(), decl.Decl.Span()}] = membership
		if valued, _, _, ok := ast.ValuePartOf(decl.Decl); ok {
			value := e.ids.mintedNode(rdf.ExpressionIRI(local, pValue), local, pValue)
			ids.byNode[valued] = rdf.LocalName(value.Value)
			ids.bySpan[spanKey{e.file.Name(), valued.Span()}] = ids.byNode[valued]
			valueMembership := rdf.LocalName(e.ids.minted(rdf.OwningMembershipIRIOf(value), value, rdf.OwningMembershipSuffix).Value)
			ids.membershipByNode[valued] = valueMembership
			ids.membershipBySpan[spanKey{e.file.Name(), valued.Span()}] = valueMembership
			e.registerExpressionIDs(ids, value, valued)
		}
		// A local member's own members declare into the body it lies in,
		// minted off the member (encodeMember's local case).
		e.registerBodyDeclarations(ids, local, nil, localMembers(decl.Decl))
	}
}

// localMembers are the members a body-local declaration owns, as encodeMember
// feeds them to bodyDeclarations.
func localMembers(decl ast.Node) []ast.Node {
	if usage, ok := decl.(*ast.Usage); ok {
		return naming.BodyMembers(usage)
	}
	return ast.DeclMembers(decl)
}

// expressionChainSlot is the slot of the chain Feature the conversion owns for
// a receiver-reached call or a dotted function or target name, and its links.
func expressionChainSlot(node ast.Node) (slot string, links int, ok bool) {
	dotted := func(name *ast.QualifiedName) int {
		n := 1
		for i := 1; i < len(name.Parts); i++ {
			if name.Parts[i].Chained {
				n++
			}
		}
		return n
	}
	switch n := node.(type) {
	case *ast.InvocationExpr:
		if n.Type == nil {
			if chain := ast.ReceiverChain(n.Operand); chain != nil {
				return "function", len(chain), true
			}
		} else if ast.QualifiedNameHasChain(n.Type) {
			return "function", dotted(n.Type), true
		}
	case *ast.ConstructorExpr:
		if n.Type != nil && ast.QualifiedNameHasChain(n.Type) {
			return "function", dotted(n.Type), true
		}
	case *ast.FeatureChainExpr:
		if _, links := ast.FeatureChainLinks(n); len(links) > 1 {
			return "targetFeature", len(links), true
		} else if n.Member != nil && ast.QualifiedNameHasChain(n.Member) {
			return "targetFeature", dotted(n.Member), true
		}
	}
	return "", 0, false
}

func (e *encoder) registerExpressionPart(ids *ElementIDs, subject rdf.Term, node ast.Node, slot string) {
	part := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(part), part, rdf.OwningMembershipSuffix)
	recorded := partIDs{element: rdf.LocalName(part.Value), membership: rdf.LocalName(membership.Value)}
	ids.partByNode[partKey{node, slot}] = recorded
	ids.partBySpan[spanPartKey{spanKey{e.file.Name(), node.Span()}, slot}] = recorded
}

// expressionReferenceSlot is the slot of the plain Membership the conversion
// writes for the element an expression names (referentMembershipNode,
// calleeMembership): a reference's referent, an undotted invocation's function,
// an undotted chain's target feature.
func expressionReferenceSlot(node ast.Node) (slot string, name *ast.QualifiedName, ok bool) {
	switch n := node.(type) {
	case *ast.QualifiedName:
		return "referent", n, true
	case *ast.FeatureReference:
		return "referent", n.Name, true
	case *ast.InvocationExpr:
		if n.Type != nil && !ast.QualifiedNameHasChain(n.Type) {
			return "function", n.Type, true
		}
	case *ast.ConstructorExpr:
		if n.Type != nil && !ast.QualifiedNameHasChain(n.Type) {
			return "function", n.Type, true
		}
	case *ast.FeatureChainExpr:
		if _, links := ast.FeatureChainLinks(n); len(links) == 1 && n.Member != nil && !ast.QualifiedNameHasChain(n.Member) {
			return "targetFeature", n.Member, true
		}
	case *ast.MetadataAccessExpr:
		return "function", n.Ref, true
	}
	return "", nil, false
}

// aboutClauses are the `about` names of a comment or metadata annotation as the clauses
// the writer states them by: spanless, so each is keyed by the name it annotates.
func aboutClauses(about []*ast.QualifiedName) []*ast.Relationship {
	clauses := make([]*ast.Relationship, 0, len(about))
	for _, name := range about {
		clauses = append(clauses, &ast.Relationship{Kind: ast.RelAnnotates, Target: name})
	}
	return clauses
}

// ClauseSpan is the span a relationship's notation is keyed by: the clause's own, or its
// target's for a clause a declaration states without one (`subject s : T` writes the typing
// as the subject's type).
func ClauseSpan(clause ast.Node) source.Span {
	span := clause.Span()
	if rel, ok := clause.(*ast.Relationship); ok && span.Len == 0 && rel.Target != nil {
		return rel.Target.Span()
	}
	return span
}
