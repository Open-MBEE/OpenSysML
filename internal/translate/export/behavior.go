package export

// The behavioral members an action or state body declares: control nodes,
// statements, loops, conditionals, states, regions and transitions. Each one is
// mapped to a metaclass and to the properties its notation is rebuilt from, so a
// model that states behavior converts rather than being refused. Guards and
// conditions are expression graphs, as every expression-valued position is.

import (
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

const (
	thenKeyword = " then "
)

// Metaclass names for the behavioral nodes the SysML metamodel has no
// counterpart for, typed in the OpenSysML namespace. InitialNode and FinalNode
// are an older graph's forms of `first`/`done`, read only.
const (
	mInitialNode     = "InitialNode"
	mFinalNode       = "FinalNode"
	mActionExecution = "ActionExecutionNode"
	mIfBranch        = "IfBranch"
	mPseudostate     = "Pseudostate"
)

// The terms an earlier mapping wrote for the removed `defer <event>;` state
// member; a graph carrying either is refused (see checkRemovedNotation).
const (
	mDeferMember   = "DeferMember"
	xDeferredEvent = "deferredEvent"
)

// The OMG metaclasses of the behavioral nodes that have one.
const (
	mFork       = "ForkNode"
	mJoin       = "JoinNode"
	mMerge      = "MergeNode"
	mDecision   = "DecisionNode"
	mPerform    = "PerformActionUsage"
	mAssignment = "AssignmentActionUsage"
	mSend       = "SendActionUsage"
	mTerminate  = "TerminateActionUsage"
	mWhileLoop  = "WhileLoopActionUsage"
	mForLoop    = "ForLoopActionUsage"
	mIfAction   = "IfActionUsage"
	mSubaction  = "StateSubactionMembership"
	mSuccession = "SuccessionAsUsage"
	mTransition = "TransitionUsage"
	// The elements a TransitionUsage owns in the abstract syntax (SysML v2 1.0 § 8.3.18.9).
	mTransitionFeatureMembership = "TransitionFeatureMembership"
	mAcceptAction                = "AcceptActionUsage"
	mStateUsage                  = "StateUsage"
)

// Property names for the parts of a behavioral node that the SysML vocabulary
// has no predicate for; see docs/reference/rdf-mapping.md § Behavior.
const (
	xGuard               = "guard"
	xExpression          = "expression"
	xIsElse              = "isElse"
	xWhileCondition      = "whileCondition"
	xUntilCondition      = "untilCondition"
	xLoopVariable        = "loopVariable"
	xCollection          = "collection"
	xBranchKind          = "branchKind"
	xSubactionKind       = "subactionKind"
	xPseudostateKind     = "pseudostateKind"
	xTransitionSyntax    = "transitionSyntax"
	xTrigger             = "trigger"
	xTriggerKeyword      = "triggerKeyword"
	xEffectMember        = "effectMember"
	xHasEffect           = "hasEffect"
	xBracedEffect        = "bracedEffect" // an older mapping's flat braced effect, refused
	xBodyMember          = "bodyMember"
	xAssignOperator      = "assignmentOperator"
	xPayload             = "payload"
	xEarlierReceiver     = "receiver"
	xEarlierIsVia        = "isVia"
	xTarget              = "target"
	xTargetParameter     = "targetParameter"
	xTargetFeature       = "targetFeature"
	xTargetBase          = "targetBase"
	xAccessedFeature     = "accessedFeature"
	xValueParameter      = "valueParameter"
	xAssignedValue       = "assignedValue"
	xCollectionParameter = "collectionParameter"
	xEmptyParameter      = "emptyParameter"
	xIsLoopBody          = "isLoopBody"
)

// libraryDone is the library feature a `done;` member names.
var libraryDone = ast.QualifiedNameOf("Actions", "Action", "done")

var libraryStateStart = ast.QualifiedNameOf("States", "StateAction", "start")

var libraryTransitionLinkSource = ast.QualifiedNameOf("Actions", "TransitionAction", "transitionLinkSource")

// isLibraryDone reports whether el is the library's Actions::Action::done or a library
// feature of that name, which redefines it for its kind (UseCases::UseCase::done).
func (d *decoder) isLibraryDone(el *element) bool {
	if el.qname == qualifiedText(libraryDone) {
		return true
	}
	library, _ := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+pIsLibraryElement)
	return (el.library || library.Value == "true") && strings.HasSuffix(el.qname, "::done")
}

// libraryReference is the subject of a standard library element named from
// the global scope, or its name when no library is loaded.
func (e *encoder) libraryReference(name *ast.QualifiedName) rdf.Term {
	if decl, fqn, ok := e.linked(e.res.ResolveQualified(nil, name)); ok {
		return e.ids.subjectForNode(decl, fqn)
	}
	return rdf.String(qualifiedText(name))
}

// doneReference is the feature the `then done;` of succession reaches: the `done` its owner
// inherits, which a kind's library base may redefine (UseCases::UseCase::done), else Action's.
func (e *encoder) doneReference(succession ast.Node) rdf.Term {
	if sym := e.ids.declSym[succession]; sym != nil {
		if related := e.ids.model.ConnectorRelatedFeaturesByEnd(sym); len(related) == 2 && related[1] != nil {
			if term := e.symbolTerm(related[1]); term.Value != "" {
				return term
			}
		}
	}
	return e.libraryReference(libraryDone)
}

// controlNodeBody writes the body a control node declares (SysML.xtext ControlNode ends in an
// ActionBody), which is where its parameters are written: `fork f { in a; }`.
func (e *encoder) controlNodeBody(subject rdf.Term, fqn string, members []ast.Node, braced bool) error {
	if braced {
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
	}
	return e.encode(members, fqn, subject)
}

// inheritedDone is the done a state body's `then done;` names when the body declares none: the one its state
// inherits, States::StateAction::done, which the resolver links no vertex for.
func (e *encoder) inheritedDone(succession ast.Node, name *ast.QualifiedName) (rdf.Term, bool) {
	if qualifiedText(name) != ast.DoneFeature || e.edgeReference(name).IsIRI() {
		return rdf.Term{}, false
	}
	related := e.ids.model.ConnectorRelatedFeaturesByEnd(e.ids.declSym[succession])
	if len(related) != 2 || related[1] == nil {
		return rdf.Term{}, false
	}
	term := e.symbolTerm(related[1])
	return term, term.IsIRI() && term.Value != ""
}

// encodeBehavior emits the triples of a behavioral node, reporting whether the
// node was one. head writes the properties every member carries.
func (e *encoder) encodeBehavior(node ast.Node, head func(rdf.Term), subject rdf.Term, fqn, owner string, index int) (bool, error) {
	switch n := node.(type) {
	case *ast.InitialNode:
		return true, e.encodeInitialNode(n, head, subject, fqn, owner)

	case *ast.FinalNode:
		// `done;` is a Membership of the library's Actions::Action::done.
		head(rdf.SysMLTerm(mMembership))
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("done"))
		done := e.libraryReference(libraryDone)
		e.graph.Add(subject, e.sysml(pMemberElement), done)
		if ns, ok := e.graph.Object(subject, rdf.SysML+pMembershipOwningNamespace); ok && done.IsIRI() {
			e.membershipEnds(subject, ns, done)
		}
		return true, nil

	case *ast.ForkNode:
		head(rdf.SysMLTerm(mFork))
		e.name(subject, n.Name, n.NameSpan)
		return true, e.controlNodeBody(subject, fqn, n.Members, n.HasBody)

	case *ast.JoinNode:
		head(rdf.SysMLTerm(mJoin))
		e.name(subject, n.Name, n.NameSpan)
		return true, e.controlNodeBody(subject, fqn, n.Members, n.HasBody)

	case *ast.MergeNode:
		head(rdf.SysMLTerm(mMerge))
		e.name(subject, n.Name, n.NameSpan)
		return true, e.controlNodeBody(subject, fqn, n.Members, n.HasBody)

	case *ast.DecisionNode:
		head(rdf.SysMLTerm(mDecision))
		e.name(subject, n.Name, n.NameSpan)
		return true, e.controlNodeBody(subject, fqn, n.Members, n.HasBody)

	case *ast.ActionExecutionNode:
		return true, e.encodeActionExecution(n, head, subject, owner)

	case *ast.PerformActionNode:
		head(rdf.SysMLTerm(mPerform))
		return true, e.expression(subject, e.sysx(xExpression), xExpression, owner, n.ActionRef)

	case *ast.AssignmentActionNode:
		head(rdf.SysMLTerm(mAssignment))
		e.writtenKeyword(subject, n, "", "assign")
		if operator := e.between(n.Target, n.Value); operator != "" && operator != ":=" {
			e.graph.Add(subject, e.sysx(xAssignOperator), rdf.String(operator))
		}
		if n.Target != nil {
			// The target parameter nests the feature assigned and the one accessed
			// (SysML.xtext TargetParameter, TargetFeature).
			target := e.nodeParameter(subject, xTargetParameter, mParameterMembership)
			base, links := ast.WrittenTarget(n.Target)
			if base != nil {
				if err := e.assignmentTargetBase(subject, target, owner, base); err != nil {
					return true, err
				}
			}
			e.nodeParameter(e.nodeParameter(target, xTargetFeature, mFeatureMembership), xAccessedFeature, mFeatureMembership)
			var err error
			if len(links) > 0 {
				err = e.assignmentTargetMember(subject, n.Target, links)
			} else {
				err = e.expression(subject, e.sysx(xTarget), xTarget, owner, n.Target)
			}
			if err != nil {
				return true, err
			}
		}
		if err := e.nodeParameterValue(subject, xValueParameter, e.sysx(xAssignedValue), owner, n.Value); err != nil {
			return true, err
		}
		// The body AssignmentNode ends in declares the assignment's own members, after its parameters.
		if n.HasBody {
			e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
		}
		return true, e.encode(n.Members, fqn, subject)

	case *ast.SendStatement:
		head(rdf.SysMLTerm(mSend))
		if err := e.encodeSendArguments(n, subject, fqn); err != nil {
			return true, err
		}
		// The body SendNode ends in declares the send's own members, after its arguments.
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(n.HasBody))
		return true, e.encodeAt(n.Members, naming.MemberOffset(n), fqn, subject)

	case *ast.TerminateStatement:
		head(rdf.SysMLTerm(mTerminate))
		if err := e.expression(subject, e.sysx(xExpression), xExpression, owner, n.Target); err != nil {
			return true, err
		}
		// The body TerminateNode ends in declares the terminate's own members, after its parameter.
		if n.HasBody {
			e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("terminate"))
		}
		return true, e.encode(n.Members, fqn, subject)

	case *ast.SuccessionEdge:
		if e.names.TargetTransitions[n] {
			return true, e.encodeTargetTransition(n, head, subject, fqn, owner)
		}
		return true, e.encodeSuccessionEdge(n, head, subject, fqn, owner)

	case *ast.ControlFlowEdge:
		if qualifiedText(n.Target) != "" {
			return true, e.encodeGuardedTarget(n, head, subject, fqn, owner)
		}
		// A branch whose target is bound by position rather than named keeps
		// the succession form, whose ends can state a member.
		head(rdf.SysMLTerm(mSuccession))
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(firstWord(e.text(n))))
		if err := e.expression(subject, e.sysx(xGuard), xGuard, owner, n.Guard); err != nil {
			return true, err
		}
		if n.IsElse {
			e.graph.Add(subject, e.sysx(xIsElse), rdf.Bool(true))
		}
		return true, e.edgeEnds(subject, n, owner,
			edgeEnd{name: n.Source, member: n.SourceMember, implied: impliedSource(n, n.Source), stands: e.names.Preceding[n]},
			edgeEnd{name: n.Target, member: n.TargetMember})

	case *ast.WhileLoopActionNode:
		return true, e.encodeLoop(n, head, subject, fqn, owner)

	case *ast.IfActionNode:
		head(rdf.SysMLTerm(mIfAction))
		if err := e.expressionAs(subject, e.sysx(xCondition), xCondition, owner, n.Condition, mParameterMembership); err != nil {
			return true, err
		}
		branches := make([]ast.Node, 0, 2)
		for _, branch := range n.Branches() {
			if written := branch.Parameter(); written != nil {
				// A branch written as `action a { … }`, or as the `if` after `else`, is that
				// element, which the conditional owns as it stands (SysML v2 § 8.2.2.17.7).
				e.ifBranches[written] = branch
				branches = append(branches, branch.Body[0])
				continue
			}
			branches = append(branches, branch)
		}
		return true, e.encode(branches, fqn, subject)

	case *ast.IfBranchNode:
		head(rdf.SysMLTerm(usageMetaclass[ast.UsageAction]))
		e.graph.Add(subject, e.sysx(xBranchKind), rdf.String(n.Kind.String()))
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(e.bracedBranch(n)))
		return true, e.encode(n.Body, fqn, subject)

	case *ast.StateNode:
		// A state of a state machine.
		head(rdf.SysMLTerm(mStateUsage))
		e.name(subject, n.Name, source.Span{})
		members := naming.StateBody(n)
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(len(members) > 0))
		return true, e.encode(members, fqn, subject)

	case *ast.SubstateMember:
		head(rdf.SysMLTerm(mStateUsage))
		e.name(subject, n.Name, n.NameSpan)
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(false))
		return true, nil

	case *ast.EntryMember:
		return true, e.encodeSubaction(n, n.Actions, "entry", head, subject, fqn)

	case *ast.DoMember:
		return true, e.encodeSubaction(n, n.Actions, "do", head, subject, fqn)

	case *ast.ExitMember:
		return true, e.encodeSubaction(n, n.Actions, "exit", head, subject, fqn)

	case *ast.PseudostateNode:
		head(rdf.OpenSysMLTerm(mPseudostate))
		e.name(subject, n.Name, n.NameSpan)
		e.graph.Add(subject, e.sysx(xPseudostateKind), rdf.String(n.Kind.String()))
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(e.pseudostateKeyword(n)))
		return true, nil

	case *ast.TransitionMember:
		return true, e.encodeTransition(n, head, subject, fqn, owner)
	}
	return false, nil
}

// initialSuccessionEnds emits the two connector ends of `first a then b;`: the
// source the initial node names, the target its successor names.
func (e *encoder) initialSuccessionEnds(subject rdf.Term, owner string, n *ast.InitialNode) (rdf.Term, error) {
	source := connectorEndSpec{owner: owner, slot: rdf.ConnectorEndPosition(0), index: 0, memberName: e.ids.model.ImpliedEndName(ast.UsageSuccession, 0)}
	// A start the graph links to no element is still the end's reference, by the name written.
	source.targetTerm = rdf.String(n.Name())
	if decl, fqn, ok := e.linked(e.res.InitialSymbol(n)); ok {
		source.targetTerm = e.ids.subjectForNode(decl, fqn)
	}
	if _, err := e.connectorEnd(subject, source); err != nil {
		return rdf.Term{}, err
	}
	return e.connectorEnd(subject, connectorEndSpec{owner: owner, slot: rdf.ConnectorEndPosition(1), index: 1, memberName: e.ids.model.ImpliedEndName(ast.UsageSuccession, 1), target: n.Successor, mult: n.TargetMultiplicity})
}

// encodeInitialNode emits `first x;` — a Membership of the member the body
// starts at (SysML.xtext InitialNodeMember) — or `first x then y`, the
// SuccessionAsUsage it sequences.
func (e *encoder) encodeInitialNode(n *ast.InitialNode, head func(rdf.Term), subject rdf.Term, fqn, owner string) error {
	// `first x;` is a Membership of the member the body starts at (SysML.xtext
	// InitialNodeMember); `first x then y` the SuccessionAsUsage it sequences.
	if qualifiedText(n.Successor) != "" {
		head(rdf.SysMLTerm(mSuccession))
	} else {
		head(rdf.SysMLTerm(mMembership))
	}
	e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String("first"))
	var related []rdf.Term
	if n.Named() {
		start := rdf.Term(rdf.String(n.Name()))
		if decl, fqn, ok := e.linked(e.res.InitialSymbol(n)); ok {
			start = e.ids.subjectForNode(decl, fqn)
		}
		if qualifiedText(n.Successor) != "" {
			related = append(related, start)
		} else {
			e.graph.Add(subject, e.sysml(pMemberElement), start)
			if ns, ok := e.graph.Object(subject, rdf.SysML+pMembershipOwningNamespace); ok && start.IsIRI() {
				e.membershipEnds(subject, ns, start)
			}
		}
	}
	if err := e.expression(subject, e.sysx(xGuard), xGuard, owner, n.Guard); err != nil {
		return err
	}
	if qualifiedText(n.Successor) != "" {
		target := e.edgeReference(n.Successor)
		// `first a then b;` owns its two ends, each a ConnectorEnd referencing
		// the feature it names (SysML-textual-bnf SuccessionAsUsage,
		// ConnectorEndMember), beside the sourceFeature and targetFeature the
		// ends derive; a guarded `first a if g then [m] b` owns the same ends,
		// its written target end on the target connector end.
		if n.Named() {
			// The target is what its end references: the chain Feature the end owns for a chained name, not the chain's last step.
			var err error
			if target, err = e.initialSuccessionEnds(subject, owner, n); err != nil {
				return err
			}
		}
		e.successionRelated(subject, append(related, target))
	} else if n.Guard != nil {
		return &UnsupportedError{
			What: fmt.Sprintf("the guarded initial node at %s", e.where(n)),
			Note: "it names no successor, so the branch its guard states cannot be written back",
		}
	}
	if n.HasBody {
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
	}
	return e.encode(n.Members, fqn, subject)
}

// encodeActionExecution emits `action [<name>] <ref>;`, performing an action
// declared elsewhere, or `action <name> { <expr> }`, performing the
// expression it states.
func (e *encoder) encodeActionExecution(n *ast.ActionExecutionNode, head func(rdf.Term), subject rdf.Term, owner string) error {
	// `action [<name>] <ref>;` performs an action declared elsewhere;
	// `action <name> { <expr> }` performs the expression it states.
	head(rdf.OpenSysMLTerm(mActionExecution))
	e.name(subject, n.Name, source.Span{})
	switch {
	case n.Expression != nil:
		return e.expression(subject, e.sysx(xExpression), xExpression, owner, n.Expression)
	case qualifiedText(n.ActionRef) != "":
		e.graph.Add(subject, e.sysml(relationshipProperty[ast.RelReferences]),
			e.reference(n.ActionRef))
	default:
		return &UnsupportedError{
			What: fmt.Sprintf("the action node at %s", e.where(n)),
			Note: "it states neither an action to perform nor an expression to evaluate",
		}
	}
	return nil
}

// encodeSuccessionEdge emits a `then` succession and the ends it is written between.
func (e *encoder) encodeSuccessionEdge(n *ast.SuccessionEdge, head func(rdf.Term), subject rdf.Term, fqn, owner string) error {
	head(rdf.SysMLTerm(mSuccession))
	implied := impliedSource(n, n.Source)
	if n.SourceMultiplicity != nil && n.SourceMultiplicity.Span().Offset == n.Span().Offset {
		e.graph.Add(subject, e.sysx(xSourceMultiplicityBeforeThen), rdf.Bool(true))
	}
	positionalSource := n.Source == nil && n.SourceMember != nil
	var targetReference rdf.Term
	if implied || positionalSource {
		// A `then` succession owns its two ends however its source is reached (SysML.xtext TargetSuccession:
		// MultiplicitySourceEndMember + ConnectorEndMember); the target end carries the crossing multiplicity `then [m] b;` writes.
		e.graph.Add(subject, e.sysx(xEndForm), rdf.String(formThen))
		if _, err := e.connectorEnd(subject, connectorEndSpec{owner: owner, slot: rdf.ConnectorEndPosition(0), index: 0, memberName: e.ids.model.ImpliedEndName(ast.UsageSuccession, 0), empty: true, mult: n.SourceMultiplicity}); err != nil {
			return err
		}
		target := connectorEndSpec{owner: owner, slot: rdf.ConnectorEndPosition(1), index: 1, memberName: e.ids.model.ImpliedEndName(ast.UsageSuccession, 1), mult: n.TargetMultiplicity}
		if done, inherited := e.inheritedDone(n, n.Target); inherited {
			target.targetTerm = done
		} else if n.Target != nil {
			target.target = n.Target
		} else if _, done := n.TargetMember.(*ast.FinalNode); done {
			// `then done;` targets the library's Actions::Action::done, the
			// same end `succession first x then done;` states outright.
			target.targetTerm = e.doneReference(n)
		} else if n.TargetMember != nil {
			if fqn, ok := e.names.FQN[n.TargetMember]; ok {
				target.targetTerm = e.ids.subjectForNode(n.TargetMember, fqn)
			}
		}
		reference, err := e.connectorEnd(subject, target)
		if err != nil {
			return err
		}
		targetReference = reference
	}
	if err := e.edgeEnds(subject, n, owner,
		edgeEnd{name: n.Source, member: n.SourceMember, implied: implied, stands: e.names.Preceding[n]},
		edgeEnd{name: n.Target, member: n.TargetMember, implied: n.TargetImplied, stands: e.names.Introduced[n], reference: targetReference}); err != nil {
		return err
	}
	if n.HasBody {
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
	}
	return e.encode(n.Members, fqn, subject)
}

// encodeLoop emits a loop of an action body. Which conditions it carries is what
// tells the three forms apart: a `while` states its condition before the body, a
// `loop` only in an `until` clause after it, and a `for` iterates a collection.
// A condition is read in the loop's own scope, whose body declares the actions
// it tests; the collection is evaluated before the loop is entered.
func (e *encoder) encodeLoop(n *ast.WhileLoopActionNode, head func(rdf.Term), subject rdf.Term, fqn, owner string) error {
	if n.Kind == ast.LoopFor {
		head(rdf.SysMLTerm(mForLoop))
		if !n.Variable.HasName() {
			return &UnsupportedError{
				What: fmt.Sprintf("the loop at %s", e.where(n)),
				Note: "its iteration variable has no name, so the variable the body binds cannot be written back",
			}
		}
		e.loopVariable(subject, owner, n)
		if err := e.nodeParameterValue(subject, xCollectionParameter, e.sysx(xCollection), owner, n.Collection); err != nil {
			return err
		}
	} else {
		head(rdf.SysMLTerm(mWhileLoop))
		// A `loop` tests its condition after each iteration, which is what an
		// `until` clause states; without one it has no condition at all.
		while, until := ast.Node(nil), n.Condition
		if n.Kind == ast.LoopWhile {
			while, until = n.Condition, n.Until
		}
		if while == nil {
			// A `loop` holds an empty parameter where a while condition would be
			// (SysML.xtext EmptyParameterMember).
			e.nodeParameter(subject, xEmptyParameter, mParameterMembership)
		}
		if err := e.expressionAs(subject, e.sysx(xWhileCondition), xWhileCondition, fqn, while, mParameterMembership); err != nil {
			return err
		}
		if err := e.loopBody(n, subject, fqn); err != nil {
			return err
		}
		return e.expressionAs(subject, e.sysx(xUntilCondition), xUntilCondition, fqn, until, mParameterMembership)
	}
	return e.loopBody(n, subject, fqn)
}

// loopBodySuffix lengthens a loop's id to its body's.
const loopBodySuffix = "_loopBody"

// loopBody emits a loop's body as the ActionUsage the loop owns as a parameter
// (SysML.xtext ActionBodyParameterMember), which owns what the body declares.
func (e *encoder) loopBody(n *ast.WhileLoopActionNode, subject rdf.Term, fqn string) error {
	e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(e.bracedBody(n, n.Body)))
	if len(n.Body) == 1 {
		written, _ := naming.UnwrapMember(n.Body[0])
		if usage, isUsage := written.(*ast.Usage); isUsage && usage.IsBodyParameter {
			// A body written as `action a { … }` is that action, which the loop owns as it stands.
			e.loopBodies[usage] = true
			return e.encode(n.Body, fqn, subject)
		}
	}
	body := e.ids.minted(rdf.IRI(subject.Value+loopBodySuffix), subject, loopBodySuffix)
	e.typed(body, usageMetaclass[ast.UsageAction])
	e.graph.Add(body, e.sysml(pElementID), rdf.String(rdf.LocalName(body.Value)))
	e.graph.Add(body, e.sysx(xIsLoopBody), rdf.Bool(true))
	membership := e.bodyMembership(subject, body, mParameterMembership)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), body)
	e.graph.Add(body, e.sysml(pDirection), rdf.String("in"))
	// A parameter is referential, and nested in the loop it varies over.
	if e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageAction) {
		e.flags(body, []boolProperty{{"isVariable", true}, {"mayTimeVary", true}})
	}
	return e.encode(n.Body, fqn, body)
}

// nodeParameter emits the ReferenceUsage an assignment or loop owns at slot for a
// part of its statement, through a membership of the given metaclass.
func (e *encoder) nodeParameter(subject rdf.Term, slot, metaclass string) rdf.Term {
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	param := e.ids.mintedNode(rdf.ExpressionIRI(subject, slot), subject, slot)
	e.typed(param, mReferenceUsage)
	e.graph.Add(param, e.sysml(pElementID), rdf.String(rdf.LocalName(param.Value)))
	membership := e.bodyMembership(subject, param, metaclass)
	if metaclass == mParameterMembership {
		e.graph.Add(param, e.sysml(pDirection), rdf.String("in"))
		e.graph.Add(membership, e.sysml(pOwnedMemberParameter), param)
	}
	// It is referential and nested in an occurrence it varies over: the action node, or the parameter nesting it.
	if e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageAction) {
		e.flags(param, []boolProperty{{"isVariable", true}, {"mayTimeVary", true}})
	}
	return param
}

// assignmentTargetBase emits the base of the chain an assignment writes as its target: the
// value its target parameter owns (SysML.xtext TargetBinding).
func (e *encoder) assignmentTargetBase(subject, parameter rdf.Term, owner string, base ast.Node) error {
	value := e.ids.mintedNode(rdf.ExpressionIRI(parameter, pValue), parameter, pValue)
	e.graph.Add(subject, e.sysx(xTargetBase), value)
	if err := e.expressionNode(value, owner, base); err != nil {
		return err
	}
	return e.expressionOwnership(value, parameter, mFeatureValue)
}

// assignmentTargetMember emits the written target of an assignment as the pilot exports it
// (SysML.xtext FeatureChainMember): a Membership naming the feature, or the chain Feature it owns.
func (e *encoder) assignmentTargetMember(subject rdf.Term, target ast.Node, links []*ast.QualifiedName) error {
	written := e.ids.mintedNode(rdf.ExpressionIRI(subject, xTarget), subject, xTarget)
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	e.graph.Add(subject, e.sysx(xTarget), written)
	chained := source.Span{Offset: links[0].Span().Offset, Len: target.Span().End() - links[0].Span().Offset}
	e.graph.Add(written, e.sysx(xSourceText), rdf.String(strings.TrimSpace(e.src.code(chained))))
	if len(links) == 1 && !qualifiedNameHasChain(links[0]) {
		e.referenceMembershipAt(subject, e.reference(links[0]), written)
		e.graph.Add(written, e.sysml(pMembershipOwningNamespace), subject)
		return nil
	}
	e.typed(written, mFeature)
	e.graph.Add(written, e.sysml(pElementID), rdf.String(rdf.LocalName(written.Value)))
	var features []rdf.Term
	for _, link := range links {
		features = append(features, e.chainLinkReferences(link)...)
	}
	e.featureChainings(written, features)
	return e.expressionOwnership(written, subject, mOwningMembership)
}

// nodeParameterValue emits the parameter at slot bound to value (SysML.xtext
// NodeParameterMember), which the statement names through link to write it back.
func (e *encoder) nodeParameterValue(subject rdf.Term, slot string, link rdf.Term, owner string, value ast.Node) error {
	if value == nil {
		return nil
	}
	param := e.nodeParameter(subject, slot, mParameterMembership)
	target := e.ids.mintedNode(rdf.ExpressionIRI(param, pValue), param, pValue)
	e.graph.Add(subject, link, target)
	if err := e.expressionNode(target, owner, value); err != nil {
		return err
	}
	return e.expressionOwnership(target, param, mFeatureValue)
}

// loopVariable emits a `for` loop's variable as the ReferenceUsage the loop owns first
// (SysML.xtext ForVariableDeclarationMember), its declared type as structure.
func (e *encoder) loopVariable(subject rdf.Term, owner string, n *ast.WhileLoopActionNode) {
	node := e.ids.mintedNode(rdf.ExpressionIRI(subject, xLoopVariable), subject, xLoopVariable)
	e.graph.Add(node, rdf.IRI(rdf.RDFType), rdf.SysMLTerm(keywordMetaclass["ref"]))
	e.graph.Add(node, e.sysml(pElementID), rdf.String(rdf.LocalName(node.Value)))
	e.ident(node, n.Variable)
	e.relationships(node, owner, n.VariableRelationships)
	e.bodyMembership(subject, node, mFeatureMembership)
	e.graph.Add(subject, e.sysml(pLoopVariable), node)
}

// encodeSubaction emits one of a state's entry/do/exit subactions. The kind is
// the membership's; the action it performs, if any, is its one member, a braced
// block being an anonymous action whose own body holds the statements.
func (e *encoder) encodeSubaction(n ast.Node, actions []ast.Node, kind string, head func(rdf.Term), subject rdf.Term, fqn string) error {
	if len(actions) == 0 {
		// A bare `entry;` performs an anonymous empty action (SysML.xtext EmptyActionUsage): the member is
		// that ActionUsage, owned through the StateSubactionMembership encodeMember states for it.
		head(rdf.SysMLTerm(usageMetaclass[ast.UsageAction]))
		e.graph.Add(subject, e.sysml("isComposite"), rdf.Bool(true))
		return nil
	}
	head(rdf.SysMLTerm(mSubaction))
	e.graph.Add(subject, e.sysml(pKind), rdf.String(kind))
	e.graph.Add(subject, e.sysx(xSubactionKind), rdf.String(kind))
	e.markPerformed(actions)
	// `entry do { … }` states the subaction's own keyword and `do` as well, with
	// or without a space or a comment between them and the body.
	if written := strings.Fields(naming.WithoutComments(e.text(n))); len(written) > 1 && bareWord(written[1]) == "do" && kind != "do" {
		e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(kind+" do"))
	}
	return e.encode(actions, fqn, subject)
}

// performedSubaction is the action a state's `entry`, `do` or `exit` subaction performs (encodeSubaction's
// one member), nil for a bare one or any other node.
func performedSubaction(node ast.Node) ast.Node {
	var actions []ast.Node
	switch n := node.(type) {
	case *ast.EntryMember:
		actions = n.Actions
	case *ast.DoMember:
		actions = n.Actions
	case *ast.ExitMember:
		actions = n.Actions
	}
	if len(actions) != 1 {
		return nil
	}
	if m, ok := actions[0].(*ast.Membership); ok {
		return m.Member
	}
	return actions[0]
}

// bareSubactionKind is the `entry`, `do` or `exit` of a state subaction written without an action, "" otherwise.
func bareSubactionKind(node ast.Node) string {
	switch n := node.(type) {
	case *ast.EntryMember:
		if len(n.Actions) == 0 {
			return "entry"
		}
	case *ast.DoMember:
		if len(n.Actions) == 0 {
			return "do"
		}
	case *ast.ExitMember:
		if len(n.Actions) == 0 {
			return "exit"
		}
	}
	return ""
}

// markPerformed records the action usages among members as performed actions, but for
// an accept (StateAcceptActionUsage) and an empty effect (EmptyActionUsage), each its own metaclass.
func (e *encoder) markPerformed(members []ast.Node) {
	for _, member := range members {
		if node, _ := naming.UnwrapMember(member); node != nil {
			// An effect written as a node is that node, declared name and all (SysML.xtext
			// TransitionSendActionUsage, TransitionAssignmentActionUsage), as an accept is.
			if usage, ok := node.(*ast.Usage); ok && usage.Kind == ast.UsageAction && acceptPayload(usage) == nil &&
				naming.NodeStatement(usage) == nil && !usage.IsEmptyAction() {
				e.performed[usage] = true
			}
		}
	}
}

// encodeTransition emits a transition of a state machine: its ends as
// references, its trigger and guard as the text they were written as, and its
// effect and body as the members it owns, the effect's linked as such.
func (e *encoder) encodeTransition(n *ast.TransitionMember, head func(rdf.Term), subject rdf.Term, fqn, owner string) error {
	head(rdf.SysMLTerm(mTransition))
	e.ident(subject, n.Identification())
	// The specializations and multiplicity of the transition's own declaration (`transition t : T first …`).
	e.relationships(subject, owner, n.Relationships)
	if err := e.multiplicity(subject, fqn, n.Multiplicity); err != nil {
		return err
	}
	e.flags(subject, []boolProperty{{"isOrdered", n.IsOrdered}})
	e.nonunique(subject, n.IsNonunique)
	e.graph.Add(subject, e.sysx(xTransitionSyntax), rdf.String(e.transitionSyntax(n)))
	e.transitionKeyword(subject, n)
	// The members ahead of the trigger come first, in the grammar's order.
	e.transitionHeadMembers(subject, n)
	succession, membership, err := e.transitionSuccession(subject, n, n, owner, e.transitionSourceTerm(n, n.Source, nil, e.names.Preceding[n]))
	if err != nil {
		return err
	}
	if qualifiedText(n.Target) == "" {
		return &UnsupportedError{
			What: fmt.Sprintf("the transition at %s", e.where(n)),
			Note: "it names no target state, so the edge it declares cannot be written back",
		}
	}
	structural, err := e.encodeTrigger(n, subject, fqn)
	if err != nil {
		return err
	}
	if n.Trigger != nil && !structural {
		e.graph.Add(subject, e.sysx(xTrigger), rdf.String(e.text(n.Trigger)))
		e.graph.Add(subject, e.sysx(xTriggerKeyword), rdf.String(naming.Introducer(e.file, n, n.Trigger)))
	}
	if n.Via != nil && !structural {
		e.graph.Add(subject, e.sysml(relationshipProperty[ast.RelVia]), e.reference(n.Via))
	}
	// The guard reads the parameters the trigger declares, in the transition's
	// scope, and is owned through a TransitionFeatureMembership of kind guard.
	if err := e.expressionAs(subject, e.sysx(xGuard), xGuard, fqn, n.Guard, mTransitionFeatureMembership); err != nil {
		return err
	}
	if n.HasEffect {
		e.graph.Add(subject, e.sysx(xHasEffect), rdf.Bool(true))
	}
	e.markPerformed(n.Effect)
	for _, member := range e.names.Kept(n.Effect) {
		if node, _ := naming.UnwrapMember(member); node != nil {
			e.effects[node] = true
		}
	}
	if err := e.transitionMemberLinks(n, subject, xEffectMember, n.Effect); err != nil {
		return err
	}
	if err := e.transitionMemberLinks(n, subject, xBodyMember, n.Members); err != nil {
		return err
	}
	if n.HasBody {
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
	}
	// `then t` lies between the effect and the body, so neither tiles the
	// transition's lines on its own — and the grammar's member order puts the
	// TransitionSuccessionMember there too: after the guard and effect
	// memberships, before the body's (SysML.xtext TransitionUsage).
	ownSuccession := func() {
		e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
		e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
		e.emitMembershipCore(membership, succession, subject, mOwningMembership, true)
	}
	var encoded error
	if len(n.Effect) > 0 && len(n.Members) > 0 {
		if err := e.encodeInline(n.Effect, fqn, subject); err != nil {
			return err
		}
		ownSuccession()
		encoded = e.encodeInlineAt(n.Members, len(e.names.Kept(n.Effect)), fqn, subject)
	} else {
		if err := e.encode(n.Effect, fqn, subject); err != nil {
			return err
		}
		ownSuccession()
		encoded = e.encode(n.Members, fqn, subject)
	}
	if encoded != nil {
		return encoded
	}
	e.transitionLinkMember(subject)
	// The ends come last: sysml:target closes the statement block, the way the
	// membership-free mapping left it.
	if source := e.transitionSourceTerm(n, n.Source, nil, e.names.Preceding[n]); source.Value != "" {
		e.graph.Add(subject, e.sysml(pSource), source)
	}
	e.graph.Add(subject, e.sysml(pTarget), e.transitionTargetReference(n, n.Target))
	return nil
}

// encodeGuardedTarget emits a branch of a decision, `if g then b;` or
// `else b;`, as the TransitionUsage the grammar builds (SysML.xtext
// GuardedTargetSuccession, DefaultTargetSuccession): its guard owned through a
// TransitionFeatureMembership of kind guard, and the `then` succession it owns
// to its target. Its source is the decision ahead of it, by position, which the
// transition states as sysml:source.
func (e *encoder) encodeGuardedTarget(n *ast.ControlFlowEdge, head func(rdf.Term), subject rdf.Term, fqn, owner string) error {
	head(rdf.SysMLTerm(mTransition))
	e.graph.Add(subject, e.sysx(xTransitionSyntax), rdf.String(targetTransitionSyntax))
	if n.IsElse {
		e.graph.Add(subject, e.sysx(xIsElse), rdf.Bool(true))
	}
	source := e.transitionSourceTerm(n, n.Source, n.SourceMember, e.names.Preceding[n])
	e.targetTransitionHeadMembers(subject, source, e.ids.declSym[n])
	if err := e.expressionAs(subject, e.sysx(xGuard), xGuard, owner, n.Guard, mTransitionFeatureMembership); err != nil {
		return err
	}
	succession, membership, err := e.transitionSuccession(subject, n, &ast.TransitionMember{Target: n.Target}, owner, source)
	if err != nil {
		return err
	}
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.emitMembershipCore(membership, succession, subject, mOwningMembership, true)
	e.transitionLinkMember(subject)
	if source.Value != "" {
		e.graph.Add(subject, e.sysml(pSource), source)
	}
	e.graph.Add(subject, e.sysml(pTarget), e.transitionTargetReference(n, n.Target))
	return nil
}

// encodeTargetTransition emits a state body's `then x;` after a state as the TransitionUsage the grammar builds
// (SysML.xtext TargetTransitionUsage): its owned succession, its ActionBody's members, and the state before it as source.
func (e *encoder) encodeTargetTransition(n *ast.SuccessionEdge, head func(rdf.Term), subject rdf.Term, fqn, owner string) error {
	head(rdf.SysMLTerm(mTransition))
	e.graph.Add(subject, e.sysx(xTransitionSyntax), rdf.String(targetTransitionSyntax))
	source := e.transitionSourceTerm(n, n.Source, n.SourceMember, e.names.Preceding[n])
	e.targetTransitionHeadMembers(subject, source, e.ids.declSym[n])
	succession, membership, err := e.transitionSuccession(subject, n, &ast.TransitionMember{Target: n.Target, TargetMultiplicity: n.TargetMultiplicity}, owner, source)
	if err != nil {
		return err
	}
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.emitMembershipCore(membership, succession, subject, mOwningMembership, true)
	if n.HasBody {
		e.graph.Add(subject, e.sysx(xHasBody), rdf.Bool(true))
	}
	if err := e.encode(n.Members, fqn, subject); err != nil {
		return err
	}
	e.transitionLinkMember(subject)
	if source.Value != "" {
		e.graph.Add(subject, e.sysml(pSource), source)
	}
	e.graph.Add(subject, e.sysml(pTarget), e.transitionTargetReference(n, n.Target))
	return nil
}

// targetTransitionText writes a decision's branch, `if g then b;` or `else b;`, or a state body's `then b;` with its body.
// A source other than the member before it, a trigger, an effect, or a body on a branch is refused rather than reshaped.
func (d *decoder) targetTransitionText(el *element, triggerWords []string, guard, target string, annotations []string, depth int) (string, string, error) {
	refuse := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the transition <%s>", el.iri), Note: note}
	}
	if len(triggerWords) > 0 {
		return "", "", refuse("it states a trigger, which a decision's branch has no notation for")
	}
	if multiplicity, err := d.transitionTargetMultiplicity(el); err != nil {
		return "", "", err
	} else if multiplicity != "" {
		target = multiplicity + " " + target
	}
	// Every source the graph states, in either spelling, must be the member
	// before it: a second one has nowhere to go in the branch's notation.
	before := d.precedingSource(el)
	for _, property := range []string{pSource, pSourceFeature} {
		for _, stated := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property) {
			if before == nil || stated != rdf.IRI(before.iri) {
				return "", "", refuse(fmt.Sprintf("its source %s is not the member before it, which `if … then` and `else` take their source from", termText(stated)))
			}
		}
	}
	effect, body, hasEffect, hasBody, err := d.transitionMembers(el)
	if err != nil {
		return "", "", err
	}
	if hasEffect || len(effect) > 0 {
		return "", "", refuse("it owns an effect, which a `then` transition has no notation for")
	}
	isElse := d.boolOf(el, rdf.OpenSysML+xIsElse)
	if _, stated := d.stringOf(el, rdf.OpenSysML+xTransitionSyntax); !stated && guard == "" && d.inActionBody(el) {
		// A graph that states no spelling: an action body's branch without a guard is its `else`.
		isElse = true
	}
	if guard == "" && !isElse {
		// A state body's `then b;` after a state (SysML.xtext TargetTransitionUsage), whose body is its ActionBody.
		if d.inActionBody(el) {
			return "", "", refuse("it states no guard and is no `else` branch, and `then` alone writes a succession")
		}
		bodyText, err := d.transitionBody(body, hasBody, annotations, depth)
		if err != nil {
			return "", "", err
		}
		return "then " + target, bodyText, nil
	}
	if hasBody || len(body) > 0 {
		return "", "", refuse("it owns a body, which a decision's branch has no notation for")
	}
	if isElse {
		if guard != "" {
			return "", "", refuse("it is the `else` branch of a decision yet states a guard, and `else` writes none")
		}
		return "else " + target, "", nil
	}
	return "if " + guard + thenKeyword + target, "", nil
}

// leavesUnnamedMemberBefore reports a transition whose one stated source is the member answering to no name
// before it (`decide; if g then b;`): no `first` can name it, so the branch form writes it.
func (d *decoder) leavesUnnamedMemberBefore(el *element) bool {
	before := d.precedingSource(el)
	if before == nil {
		return false
	}
	subject := rdf.IRI(before.iri)
	if _, named := d.referableName(before); named {
		return false
	}
	stated := false
	for _, property := range []string{pSource, pSourceFeature} {
		for _, source := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property) {
			if source != subject {
				return false
			}
			stated = true
		}
	}
	return stated
}

// branchLinkParameter reports a transition written as a decision's branch: its link parameter takes no name,
// and where the document leaves that derived name out, it leaves the decision before it as a branch can.
func (d *decoder) branchLinkParameter(el *element) bool {
	parameters := d.parameterChildren(el)
	if len(parameters) == 0 {
		return false
	}
	if name, named := d.nameOf(parameters[0], rdf.SysML+pName); named && name != "" {
		return false
	}
	// A branch derives no name for any feature of its own, so a sibling that states one shows the name was left out.
	derived := slices.ContainsFunc(el.children, func(child *element) bool {
		name, named := d.nameOf(child, rdf.SysML+pName)
		_, declared := d.nameOf(child, rdf.SysML+pDeclaredName)
		return named && name != "" && !declared
	})
	// A branch has no notation for a trigger, so one shows a transition whose document left the name out.
	trigger, err := d.transitionTrigger(el)
	if err != nil || len(trigger) > 0 {
		return false
	}
	if !d.namesOmitted && !derived {
		return true
	}
	before := d.precedingSource(el)
	if before == nil || before.metaclass != mDecision {
		return false
	}
	for _, property := range []string{pSource, pSourceFeature} {
		for _, stated := range d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property) {
			if stated != rdf.IRI(before.iri) {
				return false
			}
		}
	}
	effect, body, hasEffect, hasBody, err := d.transitionMembers(el)
	return err == nil && !hasEffect && len(effect) == 0 && !hasBody && len(body) == 0
}

// precedingSource is the member before el that a positional end is read from:
// the nearest one the notation sequences from (isSuccessionSource).
func (d *decoder) precedingSource(el *element) *element {
	if el.owner == nil {
		return nil
	}
	members := d.bodyChildren(el.owner)
	for i := slices.Index(members, el) - 1; i >= 0; i-- {
		if d.isSuccessionSource(members[i]) {
			return members[i]
		}
	}
	return nil
}

// targetTransitionSyntax is the sysx:transitionSyntax of a decision's branch,
// which states neither a source nor a trigger: only its guard and target.
const targetTransitionSyntax = "target"

// transitionSuccessionSuffix names a transition's owned succession off the transition's own id,
// as SynthesizedElementID spells the element the semantic model synthesizes for it.
const transitionSuccessionSuffix = "_succession"

// transitionLinkSuffix names the transitionLink a transition owns off the transition's own id (transitionLinkMember).
const transitionLinkSuffix = "_transitionlink"

// transitionSuccession emits the SuccessionAsUsage a transition owns for its
// `then` clause (SysML.xtext TransitionSuccessionMember, whose
// TransitionSuccession holds an empty source end and an end referring to the
// target): the succession and its two end features; the caller links the
// OwningMembership into the member order the grammar states.
func (e *encoder) transitionSuccession(subject rdf.Term, decl ast.Node, n *ast.TransitionMember, owner string, source rdf.Term) (rdf.Term, rdf.Term, error) {
	succession := e.ids.minted(rdf.IRI(subject.Value+transitionSuccessionSuffix), subject, transitionSuccessionSuffix)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(succession), succession, rdf.OwningMembershipSuffix)
	e.typed(succession, mSuccession)
	e.graph.Add(succession, e.sysml(pElementID), rdf.String(rdf.LocalName(succession.Value)))
	e.graph.Add(subject, e.sysml("succession"), succession)
	if _, err := e.connectorEnd(succession, connectorEndSpec{owner: owner, slot: rdf.ConnectorEndPosition(0), index: 0, memberName: e.ids.model.ImpliedEndName(ast.UsageSuccession, 0), empty: true}); err != nil {
		return rdf.Term{}, rdf.Term{}, err
	}
	// A chained target (`then b.c`) is the OwnedFeatureChain its end's
	// reference subsetting owns; a name is the member it resolves to here.
	target := connectorEndSpec{owner: owner, slot: rdf.ConnectorEndPosition(1), index: 1, memberName: e.ids.model.ImpliedEndName(ast.UsageSuccession, 1), mult: n.TargetMultiplicity}
	if qualifiedNameHasChain(n.Target) {
		target.target = n.Target
	} else {
		target.targetTerm = e.transitionTargetReference(decl, n.Target)
	}
	targetReference, err := e.connectorEnd(succession, target)
	if err != nil {
		return rdf.Term{}, rdf.Term{}, err
	}
	e.successionRelated(succession, []rdf.Term{source, targetReference})
	return succession, membership, nil
}

// transitionTargetReference is the feature the transition decl declares goes to: the member target names, or the
// `done` its state inherits, which names no vertex for the resolver to link (SysML 2.0 §8.3.18.9 TransitionUsage::target).
func (e *encoder) transitionTargetReference(decl ast.Node, target *ast.QualifiedName) rdf.Term {
	reference := e.edgeReference(target)
	if reference.IsIRI() || qualifiedText(target) != ast.DoneFeature {
		return reference
	}
	if targets, ok := e.ids.model.ReflectiveElements(e.ids.declSym[decl], "target"); ok && len(targets) == 1 {
		if term := e.symbolTerm(targets[0]); term.IsIRI() && term.Value != "" {
			return term
		}
	}
	return reference
}

// successionRelated states the features a succession's ends relate, and the name of an end nothing declares as
// that end's sourceFeature or targetFeature alone: the resolved end beside it keeps its position (KerML 8.3.4.5.3).
func (e *encoder) successionRelated(subject rdf.Term, ends []rdf.Term) {
	e.connectorRelated(subject, ends)
	if len(ends) != 2 {
		return
	}
	for i, end := range ends {
		if unresolvedName(end) {
			e.graph.Add(subject, e.sysml([]string{pSourceFeature, pTargetFeature}[i]), end)
		}
	}
}

// unresolvedName reports the literal an end written as a name nothing declares is carried as.
func unresolvedName(term rdf.Term) bool { return term.IsLiteral() && term.Value != "" }

// transitionSourceTerm is the state a transition leaves, as its TransitionUsage::source states it: the
// `first` name, the member before a state body's `then x;`, or the state before a guarded `if g then x;`.
func (e *encoder) transitionSourceTerm(edge ast.Node, source *ast.QualifiedName, sourceMember, stands ast.Node) rdf.Term {
	switch {
	case qualifiedText(source) == "":
		if sourceMember == nil {
			// A guarded target after a state leaves that state (SysML.xtext TargetTransitionUsage).
			if ast.LeavableByTransition(stands) {
				sourceMember = stands
			}
		}
		if fqn, ok := e.names.FQN[sourceMember]; ok && sourceMember != nil {
			return e.ids.subjectForNode(sourceMember, fqn)
		}
		return rdf.Term{}
	case impliedSource(edge, source) && answersToFeature(stands):
		if fqn, ok := e.names.FQN[stands]; ok {
			return e.ids.subjectForNode(stands, fqn)
		}
	}
	return e.edgeReference(source)
}

// transitionHeadMembers emits what a transition owns ahead of its trigger
// (SysML-textual-bnf TransitionUsage :1281-1290, TargetTransitionUsage
// :1292-1300): the FeatureChainMember naming the source of a `first`
// transition, then an EmptyParameterMember (:1081-1085), and a second one
// ahead of a trigger it states as a TriggerActionMember.
func (e *encoder) transitionHeadMembers(subject rdf.Term, n *ast.TransitionMember) {
	if qualifiedText(n.Source) != "" {
		e.transitionSourceMember(subject, n.Source)
	} else if source := e.transitionSourceTerm(n, nil, nil, e.names.Preceding[n]); source.Value != "" {
		// A guarded transition written after a state leaves that state, and names it as a `first` would.
		e.sourceMembership(subject, source)
	}
	varies := e.ids.model.UsageMayTimeVaryUnder(e.ids.declSym[n])
	e.emptyParameterMember(subject, transitionLinkParameterSlots[0], varies)
	if naming.TriggerPayload(e.file, n) != nil {
		e.emptyParameterMember(subject, transitionLinkParameterSlots[1], varies)
	}
}

// transitionSourceMember emits the FeatureChainMember of `first source`: a
// Membership whose member is the state it names, or, for `first a.b`, an
// OwningMembership owning the chain Feature (FeatureChainMember, :1111-1116).
func (e *encoder) transitionSourceMember(subject rdf.Term, source *ast.QualifiedName) {
	if qualifiedNameHasChain(source) {
		// A chain is a node, as an end's chain is.
		chain := e.ids.mintedNode(rdf.ExpressionIRI(subject, "sourcechain"), subject, "sourcechain")
		membership := e.ids.minted(rdf.OwningMembershipIRIOf(chain), chain, rdf.OwningMembershipSuffix)
		e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
		e.typed(chain, mFeature)
		e.graph.Add(chain, e.sysml(pElementID), rdf.String(rdf.LocalName(chain.Value)))
		e.featureChainings(chain, e.qualifiedChainReferences(source))
		e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
		e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
		e.emitMembershipCore(membership, chain, subject, mOwningMembership, true)
		return
	}
	e.sourceMembership(subject, e.edgeReference(source))
}

// sourceMembership writes the Membership through which a transition names its source member.
func (e *encoder) sourceMembership(subject, member rdf.Term) {
	membership := e.ids.minted(rdf.ExpressionIRI(subject, "sourcemember"), subject, "sourcemember")
	e.graph.Prefixes[rdf.ExpressionPrefix] = rdf.Expression
	e.graph.Add(membership, rdf.IRI(rdf.RDFType), e.sysml(mMembership))
	e.graph.Add(membership, e.sysml(pElementID), rdf.String(rdf.LocalName(membership.Value)))
	e.graph.Add(membership, e.sysml(pMemberElement), member)
	e.graph.Add(membership, e.sysml(pOwningRelatedElement), subject)
	e.graph.Add(membership, e.sysml(pMembershipOwningNamespace), subject)
	if member.IsIRI() {
		e.membershipEnds(membership, subject, member)
	}
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
}

// targetTransitionHeadMembers writes what a state body's `then x;` or a decision's branch owns ahead of its
// guard, as the pilot exports a TargetTransitionUsage: the Membership of its positional source, its link parameter.
func (e *encoder) targetTransitionHeadMembers(subject, source rdf.Term, owner *symbols.Symbol) {
	if source.Value != "" {
		e.sourceMembership(subject, source)
	}
	// A decision's branch has no symbol of its own: a transition is an action, so its parameter varies.
	varies := e.ids.model.UsageMayTimeVaryUnderKind(ast.UsageAction)
	if owner != nil {
		varies = e.ids.model.UsageMayTimeVaryUnder(owner)
	}
	e.emptyParameterMember(subject, transitionLinkParameterSlots[0], varies)
}

// emptyParameterMember emits an EmptyParameterMember: a ParameterMembership
// owning an EmptyUsage, a ReferenceUsage that declares nothing.
func (e *encoder) emptyParameterMember(subject rdf.Term, slot string, varies bool) {
	// Minted as an element, as the transition's succession is: an
	// expression-part id would read back from the element form as a node.
	feature := e.ids.minted(rdf.IRI(subject.Value+"_"+slot), subject, "_"+slot)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
	e.typed(feature, mReferenceUsage)
	e.graph.Add(feature, e.sysml(pElementID), rdf.String(rdf.LocalName(feature.Value)))
	// A parameter with no direction of its own is an `in` parameter.
	e.graph.Add(feature, e.sysml(pDirection), rdf.String("in"))
	// It is a referential usage the transition owns, and a transition is an action.
	if varies {
		e.flags(feature, []boolProperty{{"isVariable", true}, {"mayTimeVary", true}})
	}
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeature), feature)
	e.emitMembershipCore(membership, feature, subject, mParameterMembership, true)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), feature)
	e.graph.Add(membership, e.sysml(pOwnedMemberParameter), feature)
}

// transitionLinkMember emits the ReferenceUsage every transition with a target owns last, through a
// FeatureMembership after its succession, as the pilot exports it (TransitionUsage::transitionLink).
func (e *encoder) transitionLinkMember(subject rdf.Term) {
	feature := e.ids.minted(rdf.IRI(subject.Value+transitionLinkSuffix), subject, transitionLinkSuffix)
	membership := e.ids.minted(rdf.OwningMembershipIRIOf(feature), feature, rdf.OwningMembershipSuffix)
	e.typed(feature, mReferenceUsage)
	e.graph.Add(feature, e.sysml(pElementID), rdf.String(rdf.LocalName(feature.Value)))
	e.graph.Add(subject, e.sysml(pOwnedRelationship), membership)
	e.graph.Add(subject, e.sysml(pOwnedMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeatureMembership), membership)
	e.graph.Add(subject, e.sysml(pOwnedFeature), feature)
	e.emitMembershipCore(membership, feature, subject, mFeatureMembership, true)
	e.graph.Add(membership, e.sysml(pOwnedMemberFeature), feature)
}

// encodeTrigger emits a transition's trigger as the AcceptActionUsage its
// TransitionFeatureMembership of kind trigger owns (SysML v2 8.3.18.9
// TransitionUsage::triggerAction; SysML.xtext TriggerActionMember): the payload
// parameter, typed or valued by the TriggerInvocationExpression it accepts, and
// the receiver parameter whose value is the `via` port. It reports false for a
// trigger that has no such form, which the extension predicates carry instead.
func (e *encoder) encodeTrigger(n *ast.TransitionMember, subject rdf.Term, fqn string) (bool, error) {
	payload := naming.TriggerPayload(e.file, n)
	if payload == nil {
		return false, nil
	}
	accepterFQN := fqn + "::" + naming.TriggerSegment
	stub := &ast.Usage{Kind: ast.UsageAction}
	stub.NodeSpan = n.TriggerSpan
	accepter, err := e.mint(stub, accepterFQN)
	if err != nil {
		return false, err
	}
	e.graph.Add(accepter, rdf.IRI(rdf.RDFType), e.sysml(mAcceptAction))
	stateAddress(e.graph.Add, accepter, accepterFQN)
	// The accept a trigger declares is placed where the trigger is written.
	e.sourceRange(accepter, n.TriggerSpan)
	e.graph.Add(accepter, e.sysml(pElementID), rdf.String(rdf.LocalName(accepter.Value)))
	e.graph.Add(accepter, e.sysml(pOwningNamespace), subject)
	e.owningMembership(stub, accepter, subject, accepterFQN, membershipRole{}, mTransitionFeatureMembership, func(membership rdf.Term) {
		e.graph.Add(membership, e.sysml(pKind), rdf.String("trigger"))
		e.graph.Add(membership, e.sysml(pTransitionFeature), accepter)
		e.graph.Add(subject, e.sysml(pTriggerAction), accepter)
	})
	if keyword := naming.Introducer(e.file, n, n.Trigger); keyword != "accept" {
		e.graph.Add(subject, e.sysx(xTriggerKeyword), rdf.String(keyword))
	}
	params := []ast.Node{payload}
	e.triggerParams[payload] = pPayloadParameter
	if n.Via != nil {
		ref := &ast.FeatureReference{Name: n.Via}
		ref.NodeSpan = n.Via.Span()
		receiver := &ast.Usage{Kind: ast.UsageAttribute, IsReference: true, Direction: ast.DirIn, Value: ref}
		receiver.NodeSpan = n.Via.Span()
		e.triggerParams[receiver] = ""
		params = append(params, receiver)
	}
	if err := e.encodeInline(params, accepterFQN, accepter); err != nil {
		return false, err
	}
	links := []string{pPayloadArgument, pReceiverArgument}
	for i := range params {
		param := e.ids.subjectFor(naming.Qualify(accepterFQN, naming.ParamName(params[i]), i))
		if value, ok := e.graph.Object(param, rdf.SysML+pValue); ok {
			e.graph.Add(accepter, e.sysml(links[i]), value)
		}
	}
	return true, nil
}

// sendArgumentLinks are the properties naming a send's arguments, in parameter order.
var sendArgumentLinks = [...]string{pPayloadArgument, pSenderArgument, pReceiverArgument}

// encodeSendArguments emits a send's payload, sender and receiver as the `in`
// parameters it owns, each valued by its expression (SysML v2 8.3.17.15
// SendActionUsage; SysML.xtext SendNode, NodeParameterMember): the payload
// first, then the `via` sender, then the `to` receiver, an EmptyParameterMember
// standing in for a sender a `to` alone leaves out, or a payload left out. The
// send names each value as its payloadArgument, senderArgument or receiverArgument.
func (e *encoder) encodeSendArguments(n *ast.SendStatement, subject rdf.Term, fqn string) error {
	arguments, written := naming.SendArguments(n)
	var params []ast.Node
	for i, argument := range arguments {
		if !written[i] {
			continue
		}
		param := &ast.Usage{Kind: ast.UsageAttribute, IsReference: true, Direction: ast.DirIn, Value: argument}
		param.NodeSpan = sendParameterSpan(n, arguments, i)
		e.triggerParams[param] = ""
		params = append(params, param)
	}
	if err := e.encodeInline(params, fqn, subject); err != nil {
		return err
	}
	index := 0
	for i := range arguments {
		if !written[i] {
			continue
		}
		param := e.ids.subjectFor(naming.Positional(fqn, index))
		index++
		if value, ok := e.graph.Object(param, rdf.SysML+pValue); ok {
			e.graph.Add(subject, e.sysml(sendArgumentLinks[i]), value)
		}
	}
	return nil
}

// sendParameterSpan places parameter i of send: at its argument, or, for one
// written empty, where the next written argument begins.
func sendParameterSpan(send *ast.SendStatement, arguments [3]ast.Node, i int) source.Span {
	if arguments[i] != nil {
		return arguments[i].Span()
	}
	for _, next := range arguments[i+1:] {
		if next != nil {
			return source.Span{Offset: next.Span().Offset}
		}
	}
	return source.Span{Offset: send.Span().End()}
}

// transitionMemberLinks marks each member of a transition's effect or body as
// such, so a reader can tell the two apart.
func (e *encoder) transitionMemberLinks(n *ast.TransitionMember, subject rdf.Term, property string, members []ast.Node) error {
	for _, member := range e.names.Kept(members) {
		node, _ := naming.UnwrapMember(member)
		if node == nil {
			continue
		}
		memberFQN, ok := e.names.FQN[node]
		if !ok {
			return &UnsupportedError{
				What: fmt.Sprintf("the transition at %s", e.where(n)),
				Note: "it owns a member the graph gives no identity, so its effect cannot be told from its body",
			}
		}
		e.graph.Add(subject, e.sysx(property), e.ids.subjectForNode(node, memberFQN))
	}
	return nil
}

// impliedSource reports whether the source name came from the member before the
// edge rather than the edge itself, which its span outside the edge's tells.
func impliedSource(edge ast.Node, source *ast.QualifiedName) bool {
	return source != nil && source.Span().Offset < edge.Span().Offset
}

// edgeEnd is one end of a succession: the member it names, or the member the
// notation reaches by position where it names none.
type edgeEnd struct {
	name   *ast.QualifiedName
	member ast.Node
	// implied marks an end the notation states no name for, whose name the
	// parser took from a member beside the edge; stands is that member.
	implied bool
	stands  ast.Node
	// reference is what the connector end minted for a chained name references: the chain Feature it owns.
	reference rdf.Term
}

// answersToFeature reports whether a member declares no name of its own and
// answers to its naming feature's, a name other members of the body may share.
func answersToFeature(member ast.Node) bool {
	u, ok := member.(*ast.Usage)
	return ok && ast.NamingFeature(u) != nil
}

// edgeEnds writes the ends of a succession: a name as a feature reference, an
// unnamed end as the member it binds by position, anything else refused.
func (e *encoder) edgeEnds(subject rdf.Term, node ast.Node, owner string, src, tgt edgeEnd) error {
	ends := []struct {
		end      edgeEnd
		member   string
		sequence string
	}{
		{src, xSourceMember, "sequences from"},
		{tgt, xTargetMember, "sequences to"},
	}
	var related []rdf.Term
	for _, end := range ends {
		if qualifiedText(end.end.name) == "" {
			element, err := e.unnamedEdgeEnd(subject, node, end.end, end.member, end.sequence)
			if err != nil {
				return err
			}
			related = append(related, element)
			continue
		}
		// A name the parser took from an unnamed member is its naming feature's,
		// which another member may share: the end is that member itself.
		if end.end.implied && answersToFeature(end.end.stands) {
			if fqn, ok := e.names.FQN[end.end.stands]; ok {
				related = append(related, e.ids.subjectForNode(end.end.stands, fqn))
				continue
			}
		}
		// A chained end is related as the chain Feature its connector end owns, not the chain's last step.
		if qualifiedNameHasChain(end.end.name) {
			related = append(related, end.end.reference)
			continue
		}
		term := e.edgeReference(end.end.name)
		if done, inherited := e.inheritedDone(node, end.end.name); inherited {
			term = done
		}
		related = append(related, term)
		// A name the parser took from the member before that links no element
		// still binds that member: the graph states it by position as well.
		if before, ok := e.names.Preceding[node]; ok && end.end.implied && term.IsLiteral() {
			if fqn, ok := e.names.FQN[before]; ok {
				e.graph.Add(subject, e.sysx(end.member), e.ids.subjectForNode(before, fqn))
			}
		}
	}
	// The features the ends relate, in order, are the succession's relatedFeature, sourceFeature and targetFeature (KerML 8.3.4.5.3).
	e.successionRelated(subject, related)
	return nil
}

// unnamedEdgeEnd writes a succession's end that names no member and answers the feature it relates: the member
// it reaches by position, or the library's done feature for `then done;`.
func (e *encoder) unnamedEdgeEnd(subject rdf.Term, node ast.Node, end edgeEnd, memberSlot, sequence string) (rdf.Term, error) {
	if _, done := end.member.(*ast.FinalNode); done {
		// `then done;` reaches the library's Actions::Action::done
		// feature, which an explicit succession end names outright.
		return e.doneReference(node), nil
	}
	fqn, ok := e.names.FQN[end.member]
	if !ok {
		return rdf.Term{}, &UnsupportedError{
			What: fmt.Sprintf("the succession at %s", e.where(node)),
			Note: fmt.Sprintf("it neither names nor reaches the member it %s, so the order it declares cannot be written back", sequence),
		}
	}
	member := e.ids.subjectForNode(end.member, fqn)
	e.graph.Add(subject, e.sysx(memberSlot), member)
	// The feature it reaches is the end's feature and the relationship's source or target too, as for a
	// named one (KerML 8.3.4.5.1): the member, or the action a subaction (a StateSubactionMembership) performs.
	element := member
	if action := performedSubaction(end.member); action != nil {
		actionFQN, ok := e.names.FQN[action]
		if !ok {
			actionFQN = naming.Qualify(fqn, e.names.EffectiveName(action), 0)
		}
		element = e.ids.subjectForNode(action, actionFQN)
	}
	return element, nil
}

func (e *encoder) name(subject rdf.Term, name string, span source.Span) {
	if name != "" || span.Len > 0 {
		e.graph.Add(subject, e.sysml(pDeclaredName), rdf.String(name))
	}
}

// writtenKeyword records the keyword a node was written with when it is a
// synonym of the canonical one, so the notation comes back as the author spelled
// it. canonical may be empty, for a statement whose keyword is optional.
func (e *encoder) writtenKeyword(subject rdf.Term, node ast.Node, canonical string, synonyms ...string) {
	word := firstWord(e.text(node))
	if word == canonical {
		return
	}
	for _, synonym := range synonyms {
		if word == synonym {
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(word))
			return
		}
	}
}

// pseudostateKeyword gives the notation of a pseudostate's kind; a shallow
// history may be written with `history` alone.
func (e *encoder) pseudostateKeyword(n *ast.PseudostateNode) string {
	if n.Kind == ast.PseudostateShallowHistory && firstWord(e.text(n)) == "history" {
		return "history"
	}
	return n.Kind.String()
}

// transitionSyntax names the spelling a transition was written in: `first`
// marking the source, `source` stating it without that marker, or the `accept`
// of a transition that states only its trigger.
func (e *encoder) transitionSyntax(n *ast.TransitionMember) string {
	if n.Source == nil {
		return "accept"
	}
	// The source is the node the AST places right after an optional `first`.
	if head := words(naming.Before(e.file, n, n.Source)); len(head) > 0 && head[len(head)-1] == "first" {
		return "first"
	}
	return "source"
}

// transitionKeyword records `succession` on a guarded succession, which the
// parser reads as a transition; the keyword is the one written before the source.
func (e *encoder) transitionKeyword(subject rdf.Term, n *ast.TransitionMember) {
	if n.Source == nil {
		return
	}
	for _, word := range words(naming.Before(e.file, n, n.Source)) {
		switch word {
		case "succession":
			e.graph.Add(subject, e.sysx(xDeclaredKeyword), rdf.String(word))
			return
		case "transition":
			return
		}
	}
}

// bracedBody reports whether a body was written with braces rather than as the
// single action or body parameter the notation also allows.
func (e *encoder) bracedBody(node ast.Node, body []ast.Node) bool {
	if len(body) == 0 {
		return strings.Contains(e.text(node), "{")
	}
	first, _ := naming.UnwrapMember(body[0])
	if first == nil {
		return false
	}
	return strings.HasSuffix(naming.Before(e.file, node, first), "{")
}

// bracedBranch reports whether a branch of a conditional was written with
// braces rather than as the `else if` or action parameter the notation allows.
func (e *encoder) bracedBranch(n *ast.IfBranchNode) bool {
	text := strings.TrimSpace(strings.TrimPrefix(e.text(n), "else"))
	return strings.HasPrefix(text, "{")
}

// between returns the text between two nodes, which is the operator or keyword
// written there. Parentheses opening the second node belong to it, not here.
func (e *encoder) between(from, to ast.Node) string {
	if from == nil || to == nil {
		return ""
	}
	start, end := from.Span().End(), to.Span().Offset
	if end <= start {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(e.file.Text(source.Span{Offset: start, Len: end - start}), "( \t\r\n"))
}

func firstWord(text string) string {
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return ""
	}
	return bareWord(fields[0])
}

// bareWord cuts a word at the punctuation it can run into, which the notation
// allows without a space between them.
func bareWord(field string) string {
	if cut := strings.IndexAny(field, ";{"); cut >= 0 {
		return field[:cut]
	}
	return field
}

// bareAcceptNode reports whether an accept node was written without the `action`
// keyword, which the notation makes optional and the parser records regardless.
func bareAcceptNode(n *ast.Usage, text string) bool {
	if n.Kind != ast.UsageAction || n.Keyword != "action" {
		return false
	}
	for _, word := range strings.Fields(text) {
		switch word {
		case "action":
			return false
		case "accept":
			return true
		}
	}
	return false
}

// behaviorHead builds the declaration text of a behavioral element whose
// notation is a head and a terminator, reporting whether the metaclass was one.
func (d *decoder) behaviorHead(el *element) (string, bool, error) {
	switch el.metaclass {
	case mInitialNode:
		head, err := d.initialNodeHead(el)
		return head, true, err

	case mFinalNode:
		return "done", true, nil

	case mFork, mJoin, mMerge, mDecision:
		// `#M fork f;`: a control node's user keywords lead it (SysML.xtext ActionNodePrefix).
		words, err := d.prefixWords(el)
		if err != nil {
			return "", true, err
		}
		words = append(words, controlNodeKeyword[el.metaclass])
		return strings.Join(append(words, d.identWords(el)...), " "), true, nil

	case mActionExecution:
		words := []string{"action"}
		words = append(words, d.identWords(el)...)
		reference, err := d.referenceText(el, rdf.SysML+relationshipProperty[ast.RelReferences])
		if err != nil {
			return "", true, err
		}
		switch expression, ok := d.stringOf(el, rdf.OpenSysML+xExpression); {
		case ok:
			words = append(words, "{ "+expression+" }")
		case reference != "":
			words = append(words, reference)
		default:
			return "", true, d.missing(el, "sysx:"+xExpression, "an action node performs an action or evaluates an expression")
		}
		return strings.Join(words, " "), true, nil

	case mPerform:
		action, ok := d.stringOf(el, rdf.OpenSysML+xExpression)
		if !ok {
			// A `perform` member is a usage element, not a statement: the usage
			// head writes its keyword, name and performed-action typing.
			return "", false, nil
		}
		// A named perform types the action it performs: `perform action a : A`.
		if name := strings.Join(d.identWords(el), " "); name != "" {
			return "perform action " + name + " : " + action, true, nil
		}
		return "perform " + action, true, nil

	case mAssignment:
		target, hasTarget := d.stringOf(el, rdf.OpenSysML+xTarget)
		value, hasValue := d.stringOf(el, rdf.OpenSysML+xAssignedValue)
		if !hasValue {
			// A graph written before the value parameter was states the value on the assignment.
			value, hasValue = d.stringOf(el, rdf.SysML+pValue)
		}
		if !hasTarget || !hasValue {
			return "", true, d.missing(el, "sysx:"+xTarget+" and sysx:"+xAssignedValue, "an assignment states what it assigns to what")
		}
		if base, chained := d.stringOf(el, rdf.OpenSysML+xTargetBase); chained {
			// A chained target is written as its base, then the features the target references.
			target = base + "." + target
		}
		words, err := nodeDeclaration(d, el)
		if err != nil {
			return "", true, err
		}
		if keyword, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok {
			words = append(words, keyword)
		} else if len(words) > 0 {
			// A named node spells the keyword the bare statement may leave out.
			words = append(words, "assign")
		}
		operator := ":="
		if written, ok := d.stringOf(el, rdf.OpenSysML+xAssignOperator); ok {
			operator = written
		}
		words = append(words, target, operator, value)
		return strings.Join(words, " "), true, nil

	case mSend:
		head, err := d.sendHead(el)
		return head, true, err

	case mTerminate:
		// A declared `action a terminate;` is a usage head, not a statement, as a name alone says;
		// a body alone does not, since a terminate node written by its keyword may end in one.
		keyword, _ := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword)
		if (d.declaresUsage(el) && keyword != "terminate") || len(d.identWords(el)) > 0 {
			return "", false, nil
		}
		words, err := d.prefixWords(el)
		if err != nil {
			return "", true, err
		}
		words = append(words, "terminate")
		if target, ok := d.stringOf(el, rdf.OpenSysML+xExpression); ok {
			words = append(words, target)
		}
		return strings.Join(words, " "), true, nil

	case mPseudostate:
		kind, ok := d.stringOf(el, rdf.OpenSysML+xPseudostateKind)
		if !ok {
			return "", true, d.missing(el, "sysx:"+xPseudostateKind, "a pseudostate states which kind it is")
		}
		if !pseudostateKinds[kind] {
			return "", true, &UnsupportedError{
				What: fmt.Sprintf("the pseudostate <%s>", el.iri),
				Note: fmt.Sprintf("it states sysx:%s %q, and no pseudostate of that kind can be written in notation", xPseudostateKind, kind),
			}
		}
		words := []string{d.keywordOr(el, kind)}
		return strings.Join(append(words, d.identWords(el)...), " "), true, nil
	}
	return "", false, nil
}

// sendHead builds the head of a send node: its declaration, `send`, then the
// payload, `via` sender and `to` receiver arguments the graph states.
func (d *decoder) sendHead(el *element) (string, error) {
	var texts [3]string
	for i, property := range sendArgumentLinks {
		text, err := d.sendArgument(el, property, i)
		if err != nil {
			return "", err
		}
		texts[i] = text
	}
	if texts == [3]string{} {
		texts = d.earlierSendArguments(el)
	}
	// A head stating no argument is a bare `send`, owning no parameter of its own: its body
	// declares them (`action snd send { in :>> payload = s; }`, SysML.xtext SendNode).
	words, err := nodeDeclaration(d, el)
	if err != nil {
		return "", err
	}
	words = append(words, "send")
	if texts[0] != "" {
		words = append(words, texts[0])
	}
	if texts[1] != "" {
		words = append(words, "via", texts[1])
	}
	if texts[2] != "" {
		words = append(words, "to", texts[2])
	}
	return strings.Join(words, " "), nil
}

// earlierSendArguments are the arguments of a send as a release through 0.12 stated them, on the
// send itself: sysx:payload, and sysx:receiver as the `via` sender where sysx:isVia says so.
func (d *decoder) earlierSendArguments(el *element) (texts [3]string) {
	texts[0], _ = d.stringOf(el, rdf.OpenSysML+xPayload)
	slot := 2
	if d.boolOf(el, rdf.OpenSysML+xEarlierIsVia) {
		slot = 1
	}
	texts[slot], _ = d.stringOf(el, rdf.OpenSysML+xEarlierReceiver)
	return texts
}

// pseudostateKinds are the sysx:pseudostateKind values the encoder writes.
var pseudostateKinds = func() map[string]bool {
	kinds := make(map[string]bool)
	for k := ast.PseudostateChoice; k <= ast.PseudostateDeepHistory; k++ {
		kinds[k.String()] = true
	}
	return kinds
}()

// controlNodeKeyword gives the notation of each control node metaclass.
var controlNodeKeyword = map[string]string{
	mFork:     "fork",
	mJoin:     "join",
	mMerge:    "merge",
	mDecision: "decide",
}

// membershipKeyword is the notation a Membership member is written with: the
// `alias`, `first` or `done` its graph states, or the one its member implies.
func (d *decoder) membershipKeyword(el *element) string {
	if el.membershipKeyword != "" {
		return el.membershipKeyword
	}
	if keyword, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok {
		return keyword
	}
	switch el.metaclass {
	case mSuccession:
		if source, ok := d.successionEnd(el, 0); ok {
			if start, err := d.referencedElement(source.Value); err == nil && start.qname == qualifiedText(libraryStateStart) {
				return "first"
			}
		}
		return ""
	case mAlias:
		return "alias"
	case mFinalNode:
		return "done"
	case mInitialNode:
		return "first"
	}
	subject := rdf.IRI(el.iri)
	// Only a plain Membership names its member by alias (KerML.xtext AliasMember);
	// an end's FeatureMembership states the end's own name.
	if el.metaclass == mMembership && (d.graph.HasProperty(subject, rdf.SysML+pMemberName) ||
		d.graph.HasProperty(subject, rdf.SysML+pMemberShortName)) {
		return "alias"
	}
	if member, ok := d.graph.Object(subject, rdf.SysML+pMemberElement); ok {
		done := qualifiedText(libraryDone)
		if member.IsLiteral() && member.Value == done {
			return "done"
		}
		if target, err := d.referencedElement(member.Value); err == nil && target.qname == done {
			return "done"
		}
	}
	// An unnamed Membership in a behavior body is `first x`; elsewhere an alias.
	if el.owner != nil && (ontology.IsAncestorOrSelf(el.owner.metaclass, "Behavior") ||
		ontology.IsAncestorOrSelf(el.owner.metaclass, "Feature")) {
		return "first"
	}
	return "alias"
}

// initialNode reports whether el is a `first` member: an older graph's
// sysx:InitialNode, or the Membership or SuccessionAsUsage written with `first`.
func (d *decoder) initialNode(el *element) bool {
	switch el.metaclass {
	case mInitialNode:
		return true
	case mMembership:
		return d.membershipKeyword(el) == "first"
	case mSuccession:
		return d.membershipKeyword(el) == "first"
	}
	return false
}

// startOf is the member a `first` names: a Membership's member, a
// succession's source end.
func (d *decoder) startOf(el *element) (rdf.Term, bool) {
	if start, ok := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+pMemberElement); ok {
		return start, true
	}
	return d.successionEnd(el, 0)
}

// successionEnd is the feature the end at index of a succession names, 0 its source and 1 its target: what its connector end
// references, a name the graph links to no element as written, else the sourceFeature or targetFeature of a graph owning no such end.
func (d *decoder) successionEnd(el *element, index int) (rdf.Term, bool) {
	stated, ok := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+[]string{pSourceFeature, pTargetFeature}[index])
	// An older graph states the name of an end it links to no element as the property itself, by position.
	if ok && stated.IsLiteral() {
		return stated, true
	}
	// An end the graph cannot read is refused where the head is written, by initialEndsAgree or the end's own text.
	if ends, err := d.standardEndFeatures(el); err == nil && len(ends) == 2 {
		if target, ok, err := d.standardEndTarget(ends[index], el); err == nil && ok {
			return target, true
		}
	}
	return stated, ok
}

// successionEndText spells the feature the end at index of a succession names, empty when it names none.
func (d *decoder) successionEndText(el *element, index int) (string, error) {
	term, ok := d.successionEnd(el, index)
	if !ok {
		return "", nil
	}
	if err := d.endBesideStart(el, term); err != nil {
		return "", err
	}
	if err := d.endPastNamesake(el, term, index); err != nil {
		return "", err
	}
	return d.referenceName(term, el)
}

// endPastNamesake refuses a succession end naming a member that shares its name with another of its body: one written
// ahead of it in the succession's own body, which the name reaches instead, or any in another body the document relates no element by.
func (d *decoder) endPastNamesake(el *element, end rdf.Term, index int) error {
	target, known := d.byIRI[end.Value]
	if !known || target.owner == nil || target.positional {
		return nil
	}
	if target.owner != el.owner {
		// The document shows the name reaching more than one element by leaving the end out of the related elements (or
		// features) it lists; one that lists neither does not show it.
		// Beside an undeclared end the lists hold a target either way, and a source unless its end owns a multiplicity.
		document := d.documentEnds[el.iri]
		unlisted := false
		if !document.unrelated[index] || document.besideUndeclared[index].Value != "" && index == 0 && !d.endsOwnMultiplicity(el) {
			listed, stated := d.endListed(el, end)
			// One that lists neither does not show it, unless it is a graph of this mapping. A name reaching more than
			// one element is written qualified, which gives the ends a multiplicity except after a source naming nothing
			// declared; without one the end relates its element where it is the source, where the document states that
			// element, or where the other end names something declared.
			if listed || !stated && (document.mapping || !d.endsOwnMultiplicity(el) &&
				(index == 0 || !document.noElement[index] || !document.otherUndeclared[index])) {
				return nil
			}
			unlisted = !stated
		}
		for _, member := range target.owner.children {
			if member != target && d.sharesDeclaredName(member, target) {
				note := fmt.Sprintf("its end names <%s>, a member of another body, by a name <%s> of that body declares too, so the name reaches more than one element", end.Value, member.iri)
				if unlisted {
					note += "; the document lists neither its related features nor its related elements, so it does not show whether one of its ends relates an element"
				}
				return &UnsupportedError{
					What: fmt.Sprintf("the succession <%s>", el.iri),
					Note: note,
				}
			}
		}
		return nil
	}
	// A place is no name: a relationship of the body can hold the same one.
	placed := isPositionalName(strings.TrimPrefix(target.qname, target.owner.qname))
	for _, member := range target.owner.children {
		if member == target {
			return nil
		}
		if member.qname == target.qname && !member.positional && !placed {
			return &UnsupportedError{
				What: fmt.Sprintf("the succession <%s>", el.iri),
				Note: fmt.Sprintf("its end names <%s> by a name <%s>, written ahead of it in the same body, has too, so the name reaches that member instead", end.Value, member.iri),
			}
		}
	}
	return nil
}

// sharesDeclaredName reports that the name written for b, its declared name or else its short name, is one a declares too.
func (d *decoder) sharesDeclaredName(a, b *element) bool {
	written, ok := d.nameOf(b, rdf.SysML+pDeclaredName)
	if !ok || written == "" {
		written, ok = d.nameOf(b, rdf.SysML+pDeclaredShortName)
	}
	if !ok || written == "" {
		return false
	}
	for _, property := range []string{pDeclaredName, pDeclaredShortName} {
		if name, ok := d.nameOf(a, rdf.SysML+property); ok && name == written {
			return true
		}
	}
	return false
}

// endBesideStart refuses a succession end naming an element of another body by the name a `first` of its
// own body states, unless the document shows the end was written with a name that reaches past the `first`.
func (d *decoder) endBesideStart(el *element, end rdf.Term) error {
	name, beside := d.namedByStart(el, end)
	if !beside {
		return nil
	}
	subject := rdf.IRI(el.iri)
	stated := slices.Contains(d.graph.ObjectsView(subject, rdf.SysML+pRelatedFeature), end) &&
		(slices.Contains(d.graph.ObjectsView(subject, rdf.SysML+pSource), end) || slices.Contains(d.graph.ObjectsView(subject, rdf.SysML+pTarget), end))
	if omitted, external := d.documentEnds[el.iri]; external && !stated {
		// A document that leaves a derived collection out shows the same by the ones it keeps, and
		// nothing where it keeps none, which reads back with a name that reaches the element.
		source, _ := d.successionEnd(el, 0)
		left := omitted.noElement[1]
		if source == end {
			left = omitted.noElement[0]
		}
		switch {
		case !omitted.noRelatedFeature:
			stated = left && slices.Contains(d.graph.ObjectsView(subject, rdf.SysML+pRelatedFeature), end)
		case !omitted.noRelatedElement:
			stated = slices.Contains(omitted.relatedElement, end)
		default:
			stated = true
		}
	}
	if stated {
		source, _ := d.successionEnd(el, 0)
		target, _ := d.successionEnd(el, 1)
		_, first := d.namedByStart(el, source)
		_, second := d.namedByStart(el, target)
		if !first || !second {
			return nil
		}
		// Two ends past `first`s of two names own a multiplicity only when written with names that reach
		// the elements; two ends naming one element state the same whether one or both are so written.
		if d.endsOwnMultiplicity(el) {
			return nil
		}
	}
	return &UnsupportedError{
		What: fmt.Sprintf("the succession <%s>", el.iri),
		Note: fmt.Sprintf("its end names <%s>, a member of another body, by the name a `first %s;` of its own body states, which the reader cannot tell from that start in a graph that records no spelling", end.Value, name),
	}
}

// namedByStart reports the name of an element of another body that a `first` of el's own body states.
func (d *decoder) namedByStart(el *element, end rdf.Term) (string, bool) {
	if el.owner == nil || !end.IsIRI() {
		return "", false
	}
	name, named := d.graph.Lexical(end, rdf.SysML+pDeclaredName)
	if !named {
		name, named = d.graph.Lexical(end, rdf.SysML+pDeclaredShortName)
	}
	if _, owner := d.ownership(end); !named || owner.Value == el.owner.iri {
		return "", false
	}
	if d.startStates(el.owner, name) {
		return name, true
	}
	return "", false
}

// startStates reports a `first` of a body that states a name.
func (d *decoder) startStates(body *element, name string) bool {
	return slices.ContainsFunc(body.children, func(member *element) bool {
		if member.metaclass != mMembership || !d.initialNode(member) {
			return false
		}
		start, ok := d.startOf(member)
		return ok && start.IsLiteral() && start.Value == name
	})
}

// namedByAnyStart reports an element of another body whose name or short name a `first` of el's own body states.
func (d *decoder) namedByAnyStart(el *element, end rdf.Term) (string, bool) {
	target := d.byIRI[end.Value]
	if target == nil || target.owner == nil || el.owner == nil || target.owner == el.owner {
		return "", false
	}
	for _, property := range []string{pDeclaredName, pDeclaredShortName} {
		name, named := d.graph.Lexical(end, rdf.SysML+property)
		if !named || !d.startStates(el.owner, name) {
			continue
		}
		// A name another member of that body declares too may be the other member's.
		if !slices.ContainsFunc(target.owner.children, func(member *element) bool {
			return member != target && slices.ContainsFunc([]string{pDeclaredName, pDeclaredShortName}, func(other string) bool {
				declared, ok := d.nameOf(member, rdf.SysML+other)
				return ok && declared == name
			})
		}) {
			return name, true
		}
	}
	return "", false
}

// endListed reports whether the related elements, or else the related features, a connector's document lists
// hold the element an end names, and whether it lists either.
func (d *decoder) endListed(el *element, end rdf.Term) (listed, stated bool) {
	subject := rdf.IRI(el.iri)
	if document, ok := d.documentEnds[el.iri]; ok {
		switch {
		case !document.noRelatedElement:
			return slices.Contains(document.relatedElement, end), true
		case !document.noRelatedFeature:
			return slices.Contains(d.graph.ObjectsView(subject, rdf.SysML+pRelatedFeature), end), true
		}
		return false, false
	}
	for _, property := range []string{pRelatedElement, pRelatedFeature} {
		if related := d.graph.ObjectsView(subject, rdf.SysML+property); len(related) > 0 {
			return slices.Contains(related, end), true
		}
	}
	return false, false
}

// initialEndsAgree refuses a `first a then b` whose stated source and target are not the features its two ends
// reference (KerML 8.3.4.5.3) or whose end has a name or source bounds; it returns the target end's bounds.
func (d *decoder) initialEndsAgree(el *element) (string, error) {
	ends, err := d.standardEndFeatures(el)
	if err != nil || len(ends) == 0 {
		return "", err
	}
	if len(ends) != 2 {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the succession <%s>", el.iri),
			Note: fmt.Sprintf("it owns %d connector ends, where `first a then b` relates two ends, its source and its target", len(ends)),
		}
	}
	var targetMultiplicity string
	var referenced, referencing []rdf.Term
	for i, end := range ends {
		got, ok, err := d.standardEndTarget(end, el)
		if err != nil {
			return "", err
		}
		if !ok {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the succession <%s>", el.iri),
				Note: fmt.Sprintf("its connector end <%s> has no ReferenceSubsetting or sysml:references target, so `first a then b` would invent one from its sysml:%s", end.Value, []string{pSourceFeature, pTargetFeature}[i]),
			}
		}
		// `first a then b` writes each end as the bare feature it names; a
		// name or bounds the end declares have no place there.
		name, err := d.standardEndName(end, el)
		if err != nil {
			return "", err
		}
		mult, err := d.endMultiplicity(end, el)
		if err != nil {
			return "", err
		}
		// Only the target end may write bounds: `first a then [m] b`.
		if i == 1 {
			targetMultiplicity = mult
			mult = ""
		}
		if name != "" || mult != "" {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the succession <%s>", el.iri),
				Note: fmt.Sprintf("its connector end <%s> declares %q, which `first a then b` writes no name for, and bounds only on its target end, so writing it would drop them", end.Value, strings.TrimSpace(mult+" "+name)),
			}
		}
		// A literal names a feature the graph does not link, so it is no
		// identity to compare with.
		referenced, referencing = append(referenced, got), append(referencing, end)
	}
	subject := rdf.IRI(el.iri)
	for i, property := range []string{pSourceFeature, pTargetFeature} {
		for _, stated := range d.graph.Objects(subject, rdf.SysML+property) {
			switch {
			case !stated.IsIRI() || !referenced[i].IsIRI():
			case stated != referenced[i]:
				return "", &UnsupportedError{
					What: fmt.Sprintf("the succession <%s>", el.iri),
					Note: fmt.Sprintf("its connector end <%s> references <%s> and its sysml:%s is <%s>; the notation states the end once, so writing one would drop the other", referencing[i].Value, referenced[i].Value, property, stated.Value),
				}
			}
		}
	}
	return targetMultiplicity, nil
}

// initialNodeHead writes `first x [if g then y]`. The start is a member of
// this body or a label, written by its own name: `first` takes no qualified name.
func (d *decoder) initialNodeHead(el *element) (string, error) {
	targetMultiplicity, err := d.initialEndsAgree(el)
	if err != nil {
		return "", err
	}
	words := []string{"first"}
	if start, ok := d.startOf(el); ok {
		if el.metaclass != mMembership {
			if err := d.endBesideStart(el, start); err != nil {
				return "", err
			}
		}
		name, target, err := d.memberName(start)
		if err != nil {
			return "", err
		}
		if target != nil {
			d.wanted.starts[d.writtenQName(el)] = target.qname
		}
		words = append(words, name)
	}
	if guard, ok := d.stringOf(el, rdf.OpenSysML+xGuard); ok {
		words = append(words, "if", guard)
	}
	successor, err := d.successionEndText(el, 1)
	if err != nil {
		return "", err
	}
	if successor != "" {
		if targetMultiplicity != "" {
			successor = targetMultiplicity + " " + successor
		}
		words = append(words, "then", successor)
	}
	return strings.Join(words, " "), nil
}

// successionHead writes a succession back using standard end notation.
func (d *decoder) successionHead(el *element) (string, error) {
	if d.initialNode(el) {
		return d.initialNodeHead(el)
	}
	target, err := d.successionEndText(el, 1)
	if err != nil {
		return "", err
	}
	guard, hasGuard := d.stringOf(el, rdf.OpenSysML+xGuard)
	if target == "" {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the succession <%s>", el.iri),
			Note: "it does not name both of the members it sequences, so the order it declares cannot be written back",
		}
	}
	_, positionalSource := d.graph.Object(rdf.IRI(el.iri), rdf.OpenSysML+xSourceMember)
	switch keyword := d.keywordOr(el, "then"); {
	case keyword == "else" || d.boolOf(el, rdf.OpenSysML+xIsElse):
		return "else " + target, nil
	case keyword == "if":
		if !hasGuard {
			return "", d.missing(el, "sysx:"+xGuard, "a branch written with `if` states the condition it is taken under")
		}
		return "if " + guard + thenKeyword + target, nil
	}
	if form, _ := d.stringOf(el, rdf.OpenSysML+xEndForm); form == formThen || positionalSource {
		// `then done;` names the final node its owner inherits positionally, with no reference to spell:
		// chooseNames checks it reaches this one, and names a library `done` of another kind instead.
		if term, ok := d.successionEnd(el, 1); ok && term.IsIRI() {
			owner := ""
			if el.owner != nil {
				owner = d.writtenQName(el.owner)
			}
			done, err := d.referencedElement(term.Value)
			if err == nil && d.isLibraryDone(done) &&
				!(d.names != nil && d.names.namedDones[nameKey{member: owner, target: done.qname}]) {
				delete(d.wanted.references, nameKey{member: el.qname, target: done.qname})
				d.wanted.dones[nameKey{member: owner, target: done.qname}] = true
				return d.thenSuccessionText("done", el)
			}
		}
		// The source end is the member written before, which this form leaves
		// unwritten.
		return d.thenSuccessionText(target, el)
	}
	// Only the forms that name the source read it, so no spelling is chosen
	// for one the notation leaves unwritten.
	source, err := d.successionEndText(el, 0)
	if err != nil {
		return "", err
	}
	if source == "" {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the succession <%s>", el.iri),
			Note: "it does not name a source end and is not a positional `then` succession",
		}
	}
	words := []string{"succession", "first", source, "then", target}
	if hasGuard {
		words = []string{"succession", "first", source, "if", guard, "then", target}
	}
	return strings.Join(words, " "), nil
}

// endsOwnMultiplicity reports whether a connector end of el owns a multiplicity, stated as its derived
// `multiplicity` or, where the document leaves that out, as a member the end owns.
func (d *decoder) endsOwnMultiplicity(el *element) bool {
	ends, _ := d.standardEndFeatures(el)
	return slices.ContainsFunc(ends, func(end rdf.Term) bool {
		if d.graph.HasProperty(end, rdf.SysML+pMultiplicity) {
			return true
		}
		return slices.ContainsFunc(d.graph.ObjectsView(end, rdf.SysML+pOwnedRelationship), func(relationship rdf.Term) bool {
			member := firstIRI(d.graph, relationship, pMemberElement, pOwnedMemberElement, pOwnedRelatedElement)
			return d.metaclass(member) == mMultiplicityClass || d.metaclass(member) == mMultiplicityRange
		})
	})
}

// thenSuccessionText writes `then <target>;` with the multiplicities its ends
// carry: the source end's before or after `then`, the target end's crossing
// multiplicity ahead of the target (`then [m] b;`).
func (d *decoder) thenSuccessionText(target string, el *element) (string, error) {
	prefix, err := d.positionalSuccessionPrefix(el)
	if err != nil {
		return "", err
	}
	multiplicity, err := d.positionalEndMultiplicity(el, true)
	if err != nil {
		return "", err
	}
	if multiplicity != "" {
		target = multiplicity + " " + target
	}
	return prefix + target, nil
}

func (d *decoder) positionalSuccessionPrefix(el *element) (string, error) {
	multiplicity, err := d.positionalEndMultiplicity(el, false)
	if err != nil {
		return "", err
	}
	if multiplicity == "" {
		return "then ", nil
	}
	if d.boolOf(el, rdf.OpenSysML+xSourceMultiplicityBeforeThen) {
		return multiplicity + thenKeyword, nil
	}
	return "then " + multiplicity + " ", nil
}

// positionalEndMultiplicity is the multiplicity one end of a `then` succession
// carries: the end that names its target when target is set, else the empty
// source end.
func (d *decoder) positionalEndMultiplicity(el *element, target bool) (string, error) {
	ends := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pConnectorEnd)
	if len(ends) == 0 {
		var err error
		if ends, err = d.standardEndFeatures(el); err != nil {
			return "", err
		}
	}
	for _, end := range ends {
		_, hasTarget, err := d.standardEndTarget(end, el)
		if err != nil {
			return "", err
		}
		if hasTarget != target {
			continue
		}
		return d.endMultiplicity(end, el)
	}
	return "", nil
}

// positionalSuccession reports a succession written as `then`, whose unnamed
// source end is the member before it, whatever end features it owns.
func (d *decoder) positionalSuccession(el *element) bool {
	form, _ := d.stringOf(el, rdf.OpenSysML+xEndForm)
	subject := rdf.IRI(el.iri)
	return form == formThen || d.graph.HasProperty(subject, rdf.OpenSysML+xSourceMember) ||
		d.graph.HasProperty(subject, rdf.OpenSysML+xTargetMember)
}

// positionalSuccessions resolves the successions of one body stating no source
// name: each sequences from the member before it, folded in as `then action b;`.
func (d *decoder) positionalSuccessions(children []*element) ([]*element, error) {
	src := &keptSources{d: d, kept: make([]*element, 0, len(children))}
	for _, child := range children {
		keep, err := d.successionChild(src, child)
		if err != nil {
			return nil, err
		}
		if keep {
			src.kept = append(src.kept, child)
		}
	}
	return src.kept, nil
}

// keptSources are the members a body keeps, read by position for `then` forms.
type keptSources struct {
	d    *decoder
	kept []*element
}

// last is the member written most recently.
func (k *keptSources) last() *element {
	if len(k.kept) == 0 {
		return nil
	}
	return k.kept[len(k.kept)-1]
}

// sourceBefore is the member a `then` after the last skip members of kept
// sequences from: like the parser, it passes over edges and non-features.
func (k *keptSources) sourceBefore(skip int) *element {
	for i := len(k.kept) - 1 - skip; i >= 0; i-- {
		if k.d.isSuccessionSource(k.kept[i]) {
			return k.kept[i]
		}
	}
	return nil
}

// thenDoneAfterSource is the last `then done;` written after the member sourceBefore(0) returns, if any.
func (k *keptSources) thenDoneAfterSource() *element {
	for i := len(k.kept) - 1; i >= 0 && !k.d.isSuccessionSource(k.kept[i]); i-- {
		if k.kept[i].metaclass == mSuccession && k.d.thenDone(rdf.IRI(k.kept[i].iri)) {
			return k.kept[i]
		}
	}
	return nil
}

// sourceBeforeMember is the source a `then` targeting member sequences from.
func (k *keptSources) sourceBeforeMember(member *element) *element {
	for i, keptMember := range k.kept {
		if keptMember != member {
			continue
		}
		for i--; i >= 0; i-- {
			if k.d.isSuccessionSource(k.kept[i]) {
				return k.kept[i]
			}
		}
		return nil
	}
	return nil
}

// successionChild reads one member; keep reports whether it stays in the body.
func (d *decoder) successionChild(src *keptSources, child *element) (bool, error) {
	if child.metaclass != mSuccession {
		return true, nil
	}
	// A source the graph states by position has no name to write, so the
	// form that leaves it unwritten is the only one for it.
	form, _ := d.stringOf(child, rdf.OpenSysML+xEndForm)
	_, positionalSource := d.graph.Object(rdf.IRI(child.iri), rdf.OpenSysML+xSourceMember)
	_, positionalTarget := d.graph.Object(rdf.IRI(child.iri), rdf.OpenSysML+xTargetMember)
	if form != formThen && !positionalSource && !positionalTarget {
		return true, nil
	}
	target := src.last()
	if positionalTarget {
		if term, ok := d.graph.Object(rdf.IRI(child.iri), rdf.OpenSysML+xTargetMember); ok {
			target = d.byIRI[term.Value]
		}
	}
	if d.sequencesTo(child, target) && (positionalTarget || d.keywordOr(child, "then") == "then") {
		// The target is the member written just before, which this form
		// introduces: `then` is written ahead of that member's declaration.
		prefix, err := d.positionalSuccessionPrefix(child)
		if err != nil {
			return false, err
		}
		from := src.sourceBefore(1)
		if positionalTarget {
			from = src.sourceBeforeMember(target)
			targetKept := false
			for _, member := range src.kept {
				if member == target {
					targetKept = true
					break
				}
			}
			if !targetKept {
				from = src.sourceBefore(0)
			}
		}
		// A succession leaving the member it reaches sequences from no member written before that one
		// but a `first` naming it (`perform b; action b; then b;` is none).
		if source, states := d.sourceEnd(child); states && target != nil && source.Value == target.iri && (from == nil || !d.initialNode(from)) {
			return false, d.positionalError(child, "from", "before the member it introduces")
		}
		if err := d.attachable(child, from); err != nil {
			return false, err
		}
		// After a `then done;` naming a `first done;` written ahead, a `then` sequences from the member
		// before it, so a succession leaving the member it reaches is not one this form writes.
		if target != nil && d.leaves(child, target) && d.afterStatedFirstDone(child) {
			return false, d.positionalError(child, "from", "before the member it introduces")
		}
		// One `then` introduces a member: a second reaching it has no member written before it.
		for other, introduced := range d.folded {
			if introduced == target && other != child {
				return false, d.positionalError(child, "from", "before the member it introduces")
			}
		}
		target.prefix = prefix
		d.folded[child] = target
		return false, nil
	}
	// The target is a member elsewhere in the body, so the succession
	// is written where it stands, sequencing from the member before it.
	if positionalTarget {
		return false, d.positionalError(child, "to", "before it")
	}
	if err := d.impliedSource(child, src.sourceBefore(0), src.thenDoneAfterSource()); err != nil {
		return false, err
	}
	return true, nil
}

// ifBranch reports whether el is a branch of `if`: an older graph's
// sysx:IfBranch, or the ActionUsage parameter written with its branch kind.
func (d *decoder) ifBranch(el *element) bool {
	if el.metaclass == mIfBranch {
		return true
	}
	return (el.metaclass == usageMetaclass[ast.UsageAction] || el.metaclass == mIfAction) &&
		d.graph.HasProperty(rdf.IRI(el.iri), rdf.OpenSysML+xBranchKind)
}

// writtenBranch reports a branch of `if` written as an element of its own rather than a braced
// block: the `if` after `else`, or `action a { … }` (SysML v2 § 8.2.2.17.7).
func writtenBranch(graph *rdf.Graph, branch rdf.Term, metaclass string) bool {
	return metaclass == mIfAction || declaresBodyParameter(graph, branch)
}

// declaresBodyParameter reports whether the action a loop or branch owns as its body states a
// declaration, so that it is written `action <a> : A { … }` rather than as bare braces
// (SysML v2 § 8.2.2.17.7 ActionBodyParameter: `( 'action' UsageDeclaration? )?`).
func declaresBodyParameter(graph *rdf.Graph, body rdf.Term) bool {
	if graph.HasProperty(body, rdf.SysML+pDeclaredName) || graph.HasProperty(body, rdf.SysML+pDeclaredShortName) {
		return true
	}
	for _, relationship := range graph.Objects(body, rdf.SysML+pOwnedRelationship) {
		if graph.BoolValue(relationship, rdf.SysML+pIsImplied) {
			continue
		}
		metaclass := rdf.LocalName(graph.Type(relationship))
		if ontology.IsAncestorOrSelf(metaclass, mSpecialization) {
			return true
		}
		if member, ok := graph.Object(relationship, rdf.SysML+pMemberElement); ok && rdf.LocalName(graph.Type(member)) == mMultiplicityRange {
			return true
		}
	}
	return false
}

// branchText writes one branch of `if`: the element it was written as, or its braced block.
func (d *decoder) branchText(branch *element, depth int) (string, error) {
	if !writtenBranch(d.graph, rdf.IRI(branch.iri), branch.metaclass) {
		return d.bodyText(branch, depth)
	}
	var b strings.Builder
	if err := d.print(&b, branch, depth); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

// writtenDirectioned reports whether el is written with `in`, `out`, `inout` or `return`: a parameter, not a
// node a flow can leave. A `subject`, `actor` or `stakeholder` states a direction the notation does not write.
func (d *decoder) writtenDirectioned(el *element) bool {
	if result, err := d.returnMember(el); err != nil || result {
		return err == nil
	}
	_, directed := d.stringOf(el, rdf.SysML+pDirection)
	kind, keyword := d.parameterMembershipKind(el)
	return directed && (!keyword || kind == ast.UsageObjective)
}

// isSuccessionSource is ast.IsSuccessionSource read off a metaclass: a feature that is no edge,
// a one-ended `first`, or a flow owning no end (isMessage). A subaction membership stands for the action it owns.
func (d *decoder) isSuccessionSource(el *element) bool {
	if d.initialNode(el) {
		// `first a then b;` is a succession, no node; an older graph's sysx:InitialNode may state one too.
		_, sequences := d.successionEnd(el, 1)
		return el.metaclass != mSuccession && !sequences
	}
	if kind, ok := metaclassUsage[el.metaclass]; ok {
		return !d.writtenDirectioned(el) && (!kind.IsEdge() || d.isMessage(el))
	}
	switch el.metaclass {
	case mFinalNode, mActionExecution, mFork, mJoin, mMerge, mDecision,
		mPerform, mAssignment, mSend, mTerminate, mWhileLoop, mForLoop, mIfAction,
		mSubaction, mStateUsage:
		return true
	case mMembership:
		return el.membershipKeyword != "alias"
	case mAlias, mFilter, mMultiplicity, mMultiplicityClass, mMultiplicityRange:
		return false
	}
	if _, declared := ontology.LookupClass(el.metaclass); declared {
		return ontology.IsAncestorOrSelf(el.metaclass, "Feature")
	}
	return true
}

// isMessage is ast.Usage.IsMessage read off the graph: a flow owning no end feature, its `from`
// and `to` naming events where it writes any. A flow whose ends cannot be read is none.
func (d *decoder) isMessage(el *element) bool {
	if !flowMetaclasses[el.metaclass] {
		return false
	}
	for _, child := range el.children {
		if d.boolOf(child, rdf.SysML+pIsEnd) {
			return false
		}
	}
	if events, err := d.messageEnds(el); err != nil || len(events) > 0 {
		return err == nil
	}
	ends, _, err := d.relatedEnds(el)
	return err == nil && len(ends) == 0
}

// answersTo returns the end a `then` sequencing from member el records: the name
// the parser gives el — `first x` names x, an unnamed usage its naming feature.
func (d *decoder) answersTo(el *element) (rdf.Term, bool) {
	if el == nil {
		return rdf.Term{}, false
	}
	subject := rdf.IRI(el.iri)
	if d.initialNode(el) {
		if term, ok := d.startOf(el); ok {
			return term, true
		}
		return subject, true
	}
	if _, named := d.nameOf(el, rdf.SysML+pDeclaredName); named {
		return subject, true
	}
	if naming, ok := d.namingFeature(el); ok {
		return naming, true
	}
	return subject, true
}

// sequencesTo reports whether the target end el states is the member to: by
// position that member itself, by name the one the parser gives it.
func (d *decoder) sequencesTo(el, to *element) bool {
	if to == nil || d.initialNode(to) {
		return false
	}
	if term, positional := d.graph.Object(rdf.IRI(el.iri), rdf.OpenSysML+xTargetMember); positional {
		return term.Value == to.iri
	}
	target, ok := d.successionEnd(el, 1)
	if !ok {
		return false
	}
	return d.namesMember(target, to)
}

// namesMember reports whether an end names member: the member itself, or the
// naming feature an unnamed one answers to.
func (d *decoder) namesMember(end rdf.Term, member *element) bool {
	if !d.initialNode(member) && end.Equal(rdf.IRI(member.iri)) {
		return true
	}
	answers, ok := d.answersTo(member)
	return ok && end.Equal(answers)
}

// sourceEnd returns the end a succession sequences from, by position or by the
// name it states, and whether it states either.
func (d *decoder) sourceEnd(el *element) (rdf.Term, bool) {
	if term, positional := d.graph.Object(rdf.IRI(el.iri), rdf.OpenSysML+xSourceMember); positional {
		return term, true
	}
	return d.successionEnd(el, 0)
}

// sequencesFrom reports whether the source end el states is the one a `then`
// written after from records.
func (d *decoder) sequencesFrom(el, from *element) bool {
	if from == nil {
		return false
	}
	// A subaction is written at its membership's position; `then` sequences from the action it performs.
	if from.metaclass == mSubaction && len(from.children) == 1 && d.sequencesFrom(el, from.children[0]) {
		return true
	}
	if term, positional := d.graph.Object(rdf.IRI(el.iri), rdf.OpenSysML+xSourceMember); positional {
		if term.Value == from.iri {
			return true
		}
		answers, ok := d.answersTo(from)
		return ok && term.Equal(answers)
	}
	source, ok := d.successionEnd(el, 0)
	if !ok {
		return false
	}
	return d.namesMember(source, from)
}

// impliedSource checks a `then <target>`, whose source end is the member before
// it: the graph has to agree, or the order it states would not be written back.
func (d *decoder) impliedSource(el, from, thenDone *element) error {
	if _, states := d.sourceEnd(el); !states {
		return d.missing(el, sysmlPrefix+pSourceFeature, "a succession written as `then` sequences from the member before it")
	}
	if !d.sequencesFrom(el, from) {
		return d.positionalError(el, "from", "before it")
	}
	// The member before it by place is the source only where the graph states no other feature for it.
	stated, states := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+pSourceFeature)
	// A graph leaving the derived source out states it as the first of the two features the succession relates.
	if related := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pRelatedFeature); !states && len(related) == 2 {
		stated, states = related[0], true
	}
	target, _ := d.successionEnd(el, 1)
	// A `then` written after a `then done;` sequences from `done`.
	afterDone := thenDone != nil && stated.Equal(firstIRI(d.graph, rdf.IRI(thenDone.iri), pTargetFeature))
	// A graph stating the features the succession relates and no source feature has none to sequence from,
	// unless it states the member itself.
	derives := d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+pRelatedFeature) &&
		!d.documentEnds[el.iri].sourceMember
	other, known := d.byIRI[stated.Value]
	sibling := known && other.owner == el.owner
	if states && sibling && !stated.Equal(target) && !afterDone && !d.namesMember(stated, from) && !d.reachedByNameOf(other, from) ||
		!states && derives && !d.sequencesFromNothing(el, from) {
		return d.positionalError(el, "from", "before it")
	}
	return nil
}

// leaves reports a succession whose graph states the member it reaches as its source too.
func (d *decoder) leaves(el, target *element) bool {
	return slices.Contains(d.graph.ObjectsView(rdf.IRI(el.iri), rdf.SysML+pSourceFeature), rdf.IRI(target.iri))
}

// afterStatedFirstDone reports a member written after a `then done;` that names a `first done;` ahead of it.
func (d *decoder) afterStatedFirstDone(el *element) bool {
	var named rdf.Term
	for _, member := range el.owner.children {
		switch {
		case member == el:
			return false
		case member.metaclass == mMembership && member.membershipKeyword == "first" && named.Value == "":
			if name, _ := d.graph.Lexical(firstIRI(d.graph, rdf.IRI(member.iri), pMemberElement), rdf.SysML+pDeclaredName); name == ast.DoneFeature {
				named = firstIRI(d.graph, rdf.IRI(member.iri), pMemberElement)
			}
		case named.Value != "" && firstIRI(d.graph, rdf.IRI(member.iri), pTargetFeature) == named:
			return true
		}
	}
	return false
}

// reachedByNameOf reports the member the name of from reaches where an earlier member of the body
// states that name too: the parser sequences a `then` written after from from that earlier one.
func (d *decoder) reachedByNameOf(other, from *element) bool {
	if from == nil || from.owner == nil || other.owner != from.owner {
		return false
	}
	names := func(el *element) []string {
		var stated []string
		for _, property := range []string{pDeclaredName, pDeclaredShortName} {
			if name, ok := d.nameOf(el, rdf.SysML+property); ok && name != "" {
				stated = append(stated, name)
			}
		}
		return stated
	}
	sought := names(from)
	for _, member := range from.owner.children {
		if member == from {
			return false
		}
		if slices.ContainsFunc(names(member), func(name string) bool { return slices.Contains(sought, name) }) {
			return member == other
		}
	}
	return false
}

// attachable checks a succession folded into the member it introduces: a plain
// `then` only, sequencing from the member written before that one.
func (d *decoder) attachable(el, from *element) error {
	if keyword := d.keywordOr(el, "then"); keyword != "then" {
		return &UnsupportedError{
			What: fmt.Sprintf("the succession <%s>", el.iri),
			Note: fmt.Sprintf("it reaches a member that states no name, which only `then` is written beside, not `%s`", keyword),
		}
	}
	if _, hasGuard := d.stringOf(el, rdf.OpenSysML+xGuard); hasGuard {
		return &UnsupportedError{
			What: fmt.Sprintf("the succession <%s>", el.iri),
			Note: "it states a guard and reaches a member that states no name, a form that carries no guard",
		}
	}
	if _, states := d.sourceEnd(el); states && !d.sequencesFrom(el, from) && !d.sequencesFromNothing(el, from) {
		return d.positionalError(el, "from", "before the member it introduces")
	}
	return nil
}

// sequencesFromNothing reports a succession after a `first` whose name resolved to nothing: the graph
// states no source for it, and its source end names what it introduces.
func (d *decoder) sequencesFromNothing(el, from *element) bool {
	if from == nil || from.metaclass != mMembership || !d.initialNode(from) {
		return false
	}
	start, ok := d.startOf(from)
	if !ok || start.IsIRI() && d.metaclass(start) != "" {
		return false
	}
	if d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+pSourceFeature) {
		return false
	}
	source, _ := d.sourceEnd(el)
	target, targeted := d.successionEnd(el, 1)
	return targeted && source.Equal(target)
}

// positionalError reports a succession whose ends the graph states in an order
// the notation it is written in cannot express.
func (d *decoder) positionalError(el *element, end, where string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the succession <%s>", el.iri),
		Note: fmt.Sprintf("it sequences %s the member written %s, which is another member of this body", end, where),
	}
}

// printBehavior writes the behavioral elements whose notation is not a head
// followed by a body: the loops and conditionals whose conditions are written
// around the body, a state's subactions, and a transition's clauses.
// indent is what the declaration is written after, including the `then` of a
// succession folded into it.
func (d *decoder) printBehavior(b *strings.Builder, el *element, indent string, depth int) (bool, error) {
	annotations := d.identityAnnotations(el)
	switch el.metaclass {
	case mWhileLoop, mForLoop:
		if err := d.identityStatedByOwner(el, "loop"); err != nil {
			return true, err
		}
		text, err := d.loopText(el, depth)
		if err != nil {
			return true, err
		}
		b.WriteString(indent + text + d.nl)
		return true, nil

	case mIfAction:
		if err := d.identityStatedByOwner(el, "if action"); err != nil {
			return true, err
		}
		text, err := d.conditionalText(el, depth)
		if err != nil {
			return true, err
		}
		b.WriteString(indent + text + d.nl)
		return true, nil

	case mSubaction:
		if len(annotations) > 0 {
			return true, d.behaviorUnannotatable(el, "subaction membership")
		}
		text, err := d.subactionText(el, depth)
		if err != nil {
			return true, err
		}
		b.WriteString(indent + text + d.nl)
		return true, nil

	case mIfBranch:
		return true, &UnsupportedError{
			What: fmt.Sprintf("the branch <%s>", el.iri),
			Note: "a branch is written inside the conditional that owns it, and no conditional owns this one",
		}

	case mTransition:
		// A transition carrying its ends as references is the one a state body
		// declares; a transition usage whose head was kept verbatim never
		// reaches here, since print() writes its source text.
		if _, structural, err := d.transitionObject(el, pTarget); err != nil {
			return false, err
		} else if !structural {
			return false, nil
		}
		text, body, err := d.transitionText(el, annotations, depth)
		if err != nil {
			return true, err
		}
		if body == "" {
			b.WriteString(indent + text + ";" + d.nl)
		} else {
			b.WriteString(indent + text + " " + body + d.nl)
		}
		return true, nil
	}
	return false, nil
}

// behaviorUnannotatable refuses an element whose identity the notation has no
// place to state: its form declares neither a name nor a body of its own.
func (d *decoder) behaviorUnannotatable(el *element, form string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the %s <%s>", form, el.iri),
		Note: "its id or project reference is not the one its position implies, and its notation has no place for an identity annotation",
	}
}

// loopVariableWords writes the variable a `for` loop declares, after `for`: the name and
// head of its sysml:loopVariable, or the name alone an older graph states as sysx:loopVariable.
func (d *decoder) loopVariableWords(el *element) ([]string, error) {
	stated, ok := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+pLoopVariable)
	if !ok {
		if name, ok := d.nameOf(el, rdf.OpenSysML+xLoopVariable); ok {
			return []string{nameText(name)}, nil
		}
		return nil, nil
	}
	variable := d.expressionElement(stated, el)
	words := d.identWords(variable)
	if _, named := d.graph.Lexical(stated, rdf.SysML+pDeclaredName); !named {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the loop variable <%s>", stated.Value),
			Note: "a for loop's variable is named, and this one states no sysml:declaredName",
		}
	}
	relationships, err := d.relationshipWords(variable, "")
	if err != nil {
		return nil, err
	}
	return append(words, relationships...), nil
}

// loopText writes a loop and the conditions around its body.
func (d *decoder) loopText(el *element, depth int) (string, error) {
	var head string
	switch el.metaclass {
	case mForLoop:
		variable, err := d.loopVariableWords(el)
		if err != nil {
			return "", err
		}
		collection, hasCollection := d.stringOf(el, rdf.OpenSysML+xCollection)
		if len(variable) == 0 || !hasCollection {
			return "", d.missing(el, "sysml:"+pLoopVariable+" and sysx:"+xCollection, "a for loop binds a variable over a collection")
		}
		head = "for " + strings.Join(variable, " ") + " in " + collection
	default:
		if condition, ok := d.stringOf(el, rdf.OpenSysML+xWhileCondition); ok {
			head = "while " + condition
		} else {
			head = "loop"
		}
	}
	block := el
	for _, child := range el.children {
		// The body is the action the loop owns as a parameter; a graph written
		// before it was has the loop own the body's members itself.
		if d.boolOf(child, rdf.OpenSysML+xIsLoopBody) {
			block = child
			break
		}
	}
	children, err := d.bodyMembers(block)
	if err != nil {
		return "", err
	}
	if block == el {
		// A body written as `action a { … }` leaves the loop owning its head's parts beside it.
		headPart := d.loopHeadPart
		if el.metaclass == mForLoop {
			headPart = d.forLoopHeadPart
		}
		children = slices.DeleteFunc(children, func(child *element) bool { return headPart(el, child) })
	}
	body, err := d.membersText(children, d.boolOf(el, rdf.OpenSysML+xHasBody), depth)
	if err != nil {
		return "", err
	}
	declaration, err := nodeDeclaration(d, el)
	if err != nil {
		return "", err
	}
	text := strings.Join(append(declaration, head), " ") + " " + body
	// An `until` clause states the condition tested after each iteration, and
	// terminates the loop; so does a body written without braces.
	if until, ok := d.stringOf(el, rdf.OpenSysML+xUntilCondition); ok {
		return text + " until " + until + ";", nil
	}
	if !d.boolOf(el, rdf.OpenSysML+xHasBody) && !strings.HasSuffix(text, ";") && !strings.HasSuffix(text, "}") && el.metaclass != mForLoop {
		return text + ";", nil
	}
	return text, nil
}

// loopHeadPart reports the empty parameter a `loop` owns where a `while` has its condition
// (SysML v2 § 8.2.2.17.7, EmptyParameterMember), which the keyword alone writes.
func (d *decoder) loopHeadPart(loop, member *element) bool {
	if d.graph.HasProperty(rdf.IRI(loop.iri), rdf.OpenSysML+xWhileCondition) || member.metaclass != mReferenceUsage {
		return false
	}
	m, ok := d.owningMembership[member.iri]
	return ok && d.metaclass(rdf.IRI(m.iri)) == mParameterMembership &&
		!d.graph.HasProperty(rdf.IRI(member.iri), rdf.SysML+pDeclaredName)
}

// forLoopHeadPart reports a member the head of a `for` loop writes: the variable it declares, or
// the parameter whose value is the collection after `in` (SysML v2 § 8.2.2.17.7, ForLoopNode).
func (d *decoder) forLoopHeadPart(loop, member *element) bool {
	subject := rdf.IRI(member.iri)
	if slices.Contains(d.graph.Objects(rdf.IRI(loop.iri), rdf.SysML+pLoopVariable), subject) {
		return true
	}
	collection, ok := d.graph.Object(rdf.IRI(loop.iri), rdf.OpenSysML+xCollection)
	if !ok || member.metaclass != mReferenceUsage {
		return false
	}
	for _, owned := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if firstIRI(d.graph, owned, pValue, pOwnedRelatedElement) == collection {
			return true
		}
	}
	return false
}

// conditionalText writes an if action: its condition, the branch taken when the
// condition holds, and the one taken when it does not.
func (d *decoder) conditionalText(el *element, depth int) (string, error) {
	condition, ok := d.stringOf(el, rdf.OpenSysML+xCondition)
	if !ok {
		return "", d.missing(el, "sysx:"+xCondition, "an if action states the condition it branches on")
	}
	var then, otherwise *element
	for _, child := range d.bodyChildren(el) {
		if !d.ifBranch(child) {
			return "", &UnsupportedError{
				What: fmt.Sprintf("the member <%s> of the if action <%s>", child.iri, el.iri),
				Note: "an if action owns its branches, and this member is not one",
			}
		}
		kind, _ := d.stringOf(child, rdf.OpenSysML+xBranchKind)
		if kind == ast.IfBranchElse.String() {
			otherwise = child
		} else {
			then = child
		}
	}
	if then == nil {
		return "", d.missing(el, "sysx:"+xBranchKind, "an if action states the branch taken when its condition holds")
	}
	thenText, err := d.branchText(then, depth)
	if err != nil {
		return "", err
	}
	declaration, err := nodeDeclaration(d, el)
	if err != nil {
		return "", err
	}
	text := strings.Join(append(declaration, "if", condition), " ") + " " + thenText
	if otherwise == nil {
		return text, nil
	}
	elseText, err := d.branchText(otherwise, depth)
	if err != nil {
		return "", err
	}
	return text + " else " + elseText, nil
}

// subactionText writes one of a state's entry/do/exit subactions in the shape it
// was written: empty, or the one action it performs — a braced block is an
// anonymous action that writes its own braces.
func (d *decoder) subactionText(el *element, depth int) (string, error) {
	kind, ok := d.stringOf(el, rdf.OpenSysML+xSubactionKind)
	normative, hasNormative := d.stringOf(el, rdf.SysML+pKind)
	switch {
	case ok && hasNormative && kind != normative:
		return "", &UnsupportedError{
			What: fmt.Sprintf("the state subaction <%s>", el.iri),
			Note: fmt.Sprintf("its kind is %q, but sysx:subactionKind says %q, and the two statements cannot both hold", normative, kind),
		}
	case !ok && hasNormative:
		kind = normative
	case !ok:
		return "", d.missing(el, sysmlPrefix+pKind+" or sysx:"+xSubactionKind, "a state subaction states whether it runs on entry, throughout or on exit")
	}
	keyword := d.keywordOr(el, kind)
	// A braced block is one anonymous action; a graph that wrote it as the
	// statements it holds cannot be read back as that action.
	if d.boolOf(el, rdf.OpenSysML+xHasBody) {
		return "", &UnsupportedError{
			What: fmt.Sprintf("the %s subaction %s", kind, el.iri),
			Note: "its braced `" + kind + " { … }` block is written as its statements, not as the anonymous action the braces declare",
		}
	}
	// `entry;` is an empty ActionUsage in the pilot's graph (SysML.xtext
	// EmptyActionUsage); this mapping writes no element for it.
	if len(el.children) == 0 || len(el.children) == 1 && d.emptyActionUsage(el.children[0]) {
		return keyword + ";", nil
	}
	body, err := d.membersText(el.children, false, depth)
	if err != nil {
		return "", err
	}
	// A performed action states the subaction's keyword itself
	// (`entry warmUp;`), so writing the keyword again would declare it twice.
	if len(el.children) == 1 {
		if written, ok := d.stringOf(el.children[0], rdf.OpenSysML+xDeclaredKeyword); ok && written == kind {
			return body, nil
		}
	}
	return keyword + " " + body, nil
}

// transitionText writes a transition of a state machine, in the spelling it was
// written in, with its trigger, guard and effect; the body it ends in, if any,
// is returned separately, its identity annotations ahead of its members.
func (d *decoder) transitionText(el *element, annotations []string, depth int) (string, string, error) {
	target, err := d.transitionReferenceText(el, pTarget, pTargetFeature)
	if err != nil {
		return "", "", err
	}
	syntax := "first"
	written, syntaxStated := d.stringOf(el, rdf.OpenSysML+xTransitionSyntax)
	if syntaxStated {
		syntax = written
	} else if d.leavesUnnamedMemberBefore(el) || d.branchLinkParameter(el) {
		syntax = targetTransitionSyntax
	}
	words, err := d.transitionHead(el, syntax)
	if err != nil {
		return "", "", err
	}
	triggerWords, err := d.transitionTrigger(el)
	if err != nil {
		return "", "", err
	}
	words = append(words, triggerWords...)
	guard, err := d.transitionGuard(el)
	if err != nil {
		return "", "", err
	}
	if syntax == targetTransitionSyntax {
		return d.targetTransitionText(el, triggerWords, guard, target, annotations, depth)
	}
	if guard != "" {
		words = append(words, "if", guard)
	}
	effect, body, hasEffect, hasBody, err := d.transitionMembers(el)
	if err != nil {
		return "", "", err
	}
	if hasEffect || len(effect) > 0 {
		text, err := d.effectText(effect, depth)
		if err != nil {
			return "", "", err
		}
		words = append(words, "do")
		// An empty effect (EmptyActionUsage) writes `do` alone.
		if text != "" {
			words = append(words, text)
		}
	}
	// A guarded succession's written target end rides on the target connector
	// end of the succession the transition owns (`then [m] b`).
	if multiplicity, err := d.transitionTargetMultiplicity(el); err != nil {
		return "", "", err
	} else if multiplicity != "" {
		target = multiplicity + " " + target
	}
	words = append(words, "then", target)
	bodyText, err := d.transitionBody(body, hasBody, annotations, depth)
	if err != nil {
		return "", "", err
	}
	return strings.Join(words, " "), bodyText, nil
}

func (d *decoder) transitionGuard(el *element) (string, error) {
	refuse := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the transition <%s>", el.iri), Note: note}
	}
	subject := rdf.IRI(el.iri)
	var guards []rdf.Term
	for _, membership := range d.graph.Objects(subject, rdf.SysML+pOwnedFeatureMembership) {
		if d.metaclass(membership) != mTransitionFeatureMembership {
			continue
		}
		kind, _ := d.graph.Lexical(membership, rdf.SysML+pKind)
		if kind != "guard" {
			continue
		}
		member := firstIRI(d.graph, membership, pMemberElement, pOwnedMemberElement, pOwnedMemberFeature, pOwnedRelatedElement)
		if member.Value == "" {
			return "", refuse("its TransitionFeatureMembership of kind `guard` names no expression")
		}
		guards = append(guards, member)
	}
	if len(guards) > 1 {
		return "", refuse(fmt.Sprintf("it owns %d guard features, and the transition notation writes one `if` clause", len(guards)))
	}
	stated := d.graph.Objects(subject, rdf.SysML+"guardExpression")
	if len(stated) > 1 {
		return "", refuse("it states more than one sysml:guardExpression, and the transition notation writes one `if` clause")
	}
	if len(guards) > 0 && len(stated) > 0 && guards[0] != stated[0] {
		return "", refuse("its guard membership and sysml:guardExpression name different expressions")
	}
	var guard rdf.Term
	if len(guards) > 0 {
		guard = guards[0]
	} else if len(stated) > 0 {
		guard = stated[0]
	}
	if guard.Value == "" {
		text, _ := d.stringOf(el, rdf.OpenSysML+xGuard)
		return text, nil
	}
	var text string
	var err error
	if guard.IsLiteral() {
		if guard.Datatype() != rdf.OpenSysML+dtExpression {
			return "", refuse("its guard is a literal that is not a SysML expression")
		}
		text = guard.Value
	} else {
		text, err = d.expressionNodeText(guard, el)
		if err != nil {
			return "", err
		}
	}
	if text == "" {
		return "", refuse("its guard expression has no notation")
	}
	if written, ok := d.stringOf(el, rdf.OpenSysML+xGuard); ok && written != text {
		return "", refuse("its sysx:guard text disagrees with the guard expression")
	}
	return text, nil
}

// effectText writes a transition's `do` effect members.
func (d *decoder) effectText(effect []*element, depth int) (string, error) {
	text, err := d.membersText(effect, false, depth)
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(text, ";"), nil
}

// transitionBody writes a transition's body, empty when it has none and no
// annotations its braces would carry.
func (d *decoder) transitionBody(body []*element, hasBody bool, annotations []string, depth int) (string, error) {
	if len(body) == 0 && !hasBody && len(annotations) == 0 {
		return "", nil
	}
	return d.membersText(body, true, depth, annotations...)
}

// transitionHead writes the words before a transition's trigger: nothing for the
// `accept` syntax of a state body's trigger alone, else keyword, name and source.
func (d *decoder) transitionHead(el *element, syntax string) ([]string, error) {
	if syntax == "accept" || syntax == targetTransitionSyntax {
		return nil, nil
	}
	source, err := d.transitionReferenceText(el, pSource, pSourceFeature)
	if err != nil {
		return nil, err
	}
	if source == "" {
		return nil, d.missing(el, sysmlPrefix+pSourceFeature, "a transition written with `transition` names the state it leaves")
	}
	ident := d.identWords(el)
	keyword := "transition"
	if written, ok := d.stringOf(el, rdf.OpenSysML+xDeclaredKeyword); ok {
		keyword = written
	} else if guard, err := d.transitionGuard(el); err == nil && guard != "" && d.inActionBody(el) {
		// An action body admits a transition as a GuardedSuccession, whose
		// `succession` is optional unless it declares a name. One without a
		// guard is no GuardedSuccession: written so, it would read back as a
		// succession, so it keeps `transition`.
		keyword = ""
		if len(ident) > 0 {
			keyword = "succession"
		}
	}
	var words []string
	if visibility := d.visibility(el); visibility != "" {
		words = append(words, visibility)
	}
	if keyword != "" {
		words = append(words, keyword)
	}
	words = append(words, ident...)
	// A declared transition states its specializations, the multiplicity part after its typing;
	// a `via` an earlier release recorded on it is its trigger's.
	part := d.multiplicityPart(el)
	if typed, err := d.typingNames(el); err != nil {
		return nil, err
	} else if placed, _ := d.multiplicityPlacement(el); !placed && len(typed) == 0 && part != "" {
		// With no typing to follow, the part follows the name.
		words = append(words, strings.TrimSpace(part))
		part = ""
	}
	relationships, err := d.relationshipWords(el, part, ast.RelVia)
	if err != nil {
		return nil, err
	}
	words = append(words, relationships...)
	// The grammar admits a bare source only on a nameless `transition`.
	if syntax == "first" || len(ident) > 0 || keyword == "succession" {
		words = append(words, "first")
	}
	return append(words, source), nil
}

// inActionBody reports whether el is a member of an action's body rather than
// of a state's, whose transitions take the `transition` keyword.
func (d *decoder) inActionBody(el *element) bool {
	if el.owner == nil {
		return false
	}
	owner := el.owner.metaclass
	if ontology.IsAncestorOrSelf(owner, mStateUsage) || ontology.IsAncestorOrSelf(owner, "StateDefinition") {
		return false
	}
	return ontology.IsAncestorOrSelf(owner, "ActionUsage") || ontology.IsAncestorOrSelf(owner, "ActionDefinition")
}

// triggerWords writes a transition's trigger and the port it arrives via.
func (d *decoder) triggerWords(el *element, trigger string) ([]string, error) {
	keyword := "accept"
	if written, ok := d.stringOf(el, rdf.OpenSysML+xTriggerKeyword); ok {
		keyword = written
	}
	words := []string{keyword, trigger}
	via, err := d.referenceText(el, rdf.SysML+relationshipProperty[ast.RelVia])
	if err != nil {
		return nil, err
	}
	if via != "" {
		words = append(words, "via", via)
	}
	return words, nil
}

// transitionTrigger writes a transition's trigger clause: from the
// AcceptActionUsage its trigger membership owns, else from the sysx:trigger
// text an earlier mapping, or the `when <name>` spelling, states.
func (d *decoder) transitionTrigger(el *element) ([]string, error) {
	accepter, err := d.triggerAction(el)
	if err != nil {
		return nil, err
	}
	if accepter == nil {
		trigger, ok := d.stringOf(el, rdf.OpenSysML+xTrigger)
		if !ok {
			return nil, nil
		}
		return d.triggerWords(el, trigger)
	}
	payload, err := d.triggerPayload(accepter)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the trigger action <%s>", accepter.iri),
			Note: "it owns no payload parameter, which is what a transition's `accept` declares",
		}
	}
	if err := d.payloadArgumentAgrees(accepter, payload); err != nil {
		return nil, err
	}
	payloadWords, err := d.payloadWords(payload)
	if err != nil {
		return nil, err
	}
	var words []string
	switch keyword, _ := d.stringOf(el, rdf.OpenSysML+xTriggerKeyword); keyword {
	case "", "accept":
		// An unnamed payload typed and nothing more is written by its type alone
		// (SysML.xtext PayloadFeature: OwnedFeatureTyping).
		if len(payloadWords) == 2 && payloadWords[0] == ":" {
			payloadWords = payloadWords[1:]
		}
		words = append([]string{"accept"}, payloadWords...)
	case "when":
		// `when c` is the change trigger written without `accept`; its value
		// writes its own keyword.
		value, ok := d.stringOf(payload, rdf.SysML+pValue)
		if !ok || len(payloadWords) != 1 || !strings.HasPrefix(value, "when ") {
			return nil, &UnsupportedError{
				What: fmt.Sprintf("the transition <%s>", el.iri),
				Note: "it is written with `when`, but its trigger accepts no change event alone",
			}
		}
		words = payloadWords
	default:
		return nil, &UnsupportedError{
			What: fmt.Sprintf("the transition <%s>", el.iri),
			Note: fmt.Sprintf("its trigger keyword %q is neither `accept` nor `when`", keyword),
		}
	}
	if trigger, ok := d.stringOf(el, rdf.OpenSysML+xTrigger); ok {
		keyword := "accept"
		if written, ok := d.stringOf(el, rdf.OpenSysML+xTriggerKeyword); ok {
			keyword = written
		}
		if !d.sameNames(el, []string{keyword, trigger}, words) {
			return nil, triggerDisagreement(el, "sysx:trigger", keyword+" "+trigger, words)
		}
	}
	via, err := d.triggerReceiver(el, accepter, payload)
	if err != nil {
		return nil, err
	}
	if d.graph.HasProperty(rdf.IRI(el.iri), rdf.SysML+relationshipProperty[ast.RelVia]) {
		stated, err := d.referenceText(el, rdf.SysML+relationshipProperty[ast.RelVia])
		if err != nil {
			return nil, err
		}
		if !d.sameNames(el, []string{stated}, []string{via}) {
			return nil, triggerDisagreement(el, "sysml:via", stated, []string{via})
		}
	}
	if via != "" {
		words = append(words, "via", via)
	}
	return words, nil
}

func triggerDisagreement(el *element, property, stated string, structural []string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the transition <%s>", el.iri),
		Note: fmt.Sprintf("its %s states %q while its trigger action states %q, and writing one would drop the other", property, stated, strings.Join(structural, " ")),
	}
}

// sameNames reports whether stated and structural spell the same tokens, a
// name in one naming the element the other does from where el is written.
func (d *decoder) sameNames(el *element, stated, structural []string) bool {
	a := nameFields(strings.Join(stated, " "))
	b := nameFields(strings.Join(structural, " "))
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] && !d.sameName(el, a[i], b[i]) {
			return false
		}
	}
	return true
}

// sameName reports whether stated reaches the element structural does from el.
// A name only an import or inheritance brings into scope is not looked up, so
// it agrees when it ends the qualified name the other reaches.
func (d *decoder) sameName(el *element, stated, structural string) bool {
	left, leftOK := d.lookupName(stated, el.qname, false)
	// Until names are chosen, the structure writes references fully qualified.
	right, rightOK := d.lookupName(structural, el.qname, d.names == nil)
	switch {
	case leftOK && rightOK:
		return canonicalQName(left) == canonicalQName(right)
	case rightOK:
		return nameSuffix(stated, right)
	case leftOK:
		return nameSuffix(structural, left)
	default:
		return nameSuffix(stated, structural)
	}
}

// lookupName is the qualified name of the element name reaches written in
// scope: a global name `$::…` from the root, any other from the nearest
// enclosing namespace that declares it, or from the root first if absolute.
func (d *decoder) lookupName(name, scope string, absolute bool) (string, bool) {
	if rest, ok := strings.CutPrefix(name, "$::"); ok {
		return d.declaredName(rest)
	}
	if absolute {
		if qname, ok := d.declaredName(name); ok {
			return qname, true
		}
	}
	segments := naming.Segments(scope)
	for n := len(segments); n >= 0; n-- {
		qname := name
		if prefix := strings.Join(segments[:n], "::"); prefix != "" {
			qname = prefix + "::" + name
		}
		if found, ok := d.declaredName(qname); ok {
			return found, true
		}
	}
	return "", false
}

// declaredName is the qualified name of the element the graph or the standard
// library declares by qname, however its segments are quoted.
func (d *decoder) declaredName(qname string) (string, bool) {
	if d.byQName == nil {
		d.byQName = map[string]string{}
		for _, el := range d.byIRI {
			if el.qname != "" {
				d.byQName[canonicalQName(el.qname)] = el.qname
			}
		}
	}
	if found, ok := d.byQName[canonicalQName(qname)]; ok {
		return found, true
	}
	if lib, ok := identity.LibraryCatalog(d.librarySnapshot.base()).ElementNamed(qname); ok {
		return lib.FQN, true
	}
	return "", false
}

// canonicalQName spells each segment of qname as its name alone, unquoted.
func canonicalQName(qname string) string {
	segments := naming.Segments(qname)
	for i, segment := range segments {
		segments[i] = identityName(segment)
	}
	return strings.Join(segments, "\x00")
}

// nameSuffix reports whether short's segments end long's, a global name only
// matching the whole of it.
func nameSuffix(short, long string) bool {
	long = strings.TrimPrefix(long, "$::")
	if rest, ok := strings.CutPrefix(short, "$::"); ok {
		return canonicalQName(rest) == canonicalQName(long)
	}
	s := strings.Split(canonicalQName(short), "\x00")
	l := strings.Split(canonicalQName(long), "\x00")
	return len(s) <= len(l) && slices.Equal(s, l[len(l)-len(s):])
}

// nameFields splits text at the spaces outside unrestricted names and string
// literals, which may hold spaces of their own.
func nameFields(text string) []string {
	var fields []string
	start := -1
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote == 0 && (c == ' ' || c == '\t' || c == '\n' || c == '\r'):
			if start >= 0 {
				fields = append(fields, text[start:i])
				start = -1
			}
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		fields = append(fields, text[start:])
	}
	return fields
}

// triggerTransition is the transition whose trigger action has el as a
// parameter, nil for any other element. The parameter is written in the
// transition's head, so its expressions are spelled from there.
func (d *decoder) triggerTransition(el *element) *element {
	m, ok := d.owningMembership[el.iri]
	if !ok || d.metaclass(rdf.IRI(m.iri)) != mParameterMembership {
		return nil
	}
	accepter, ok := d.byIRI[m.owner]
	if !ok || accepter.metaclass != mAcceptAction || d.transitionFeatureKind(accepter) != "trigger" {
		return nil
	}
	transition, ok := d.byIRI[d.owningMembership[accepter.iri].owner]
	if !ok || transition.metaclass != mTransition {
		return nil
	}
	return transition
}

// triggerAction is the AcceptActionUsage a transition's trigger membership owns,
// nil when there is none; a sysml:triggerAction stated beside it must name it.
func (d *decoder) triggerAction(el *element) (*element, error) {
	var owned []*element
	for _, child := range el.children {
		if child.metaclass == mAcceptAction && d.transitionFeatureKind(child) == "trigger" {
			owned = append(owned, child)
		}
	}
	stated := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+pTriggerAction)
	refuse := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the transition <%s>", el.iri), Note: note}
	}
	if len(owned) > 1 {
		return nil, refuse("it owns more than one trigger action, and the notation writes one trigger")
	}
	if len(stated) == 0 {
		if len(owned) == 0 {
			return nil, nil
		}
		return owned[0], nil
	}
	if len(owned) == 0 {
		return nil, refuse(fmt.Sprintf("its sysml:triggerAction names <%s>, which no TransitionFeatureMembership of kind trigger owns", stated[0].Value))
	}
	if len(stated) > 1 || stated[0].Value != owned[0].iri {
		return nil, refuse(fmt.Sprintf("its sysml:triggerAction names <%s> while its trigger membership owns <%s>, and writing one would drop the other", stated[0].Value, owned[0].iri))
	}
	return owned[0], nil
}

// payloadArgumentAgrees checks that a stated sysml:payloadArgument is the value
// of the trigger action's payload parameter, which is what the notation writes.
func (d *decoder) payloadArgumentAgrees(accepter, payload *element) error {
	stated := d.graph.Objects(rdf.IRI(accepter.iri), rdf.SysML+pPayloadArgument)
	if len(stated) == 0 {
		return nil
	}
	value, ok := d.valueTerm(payload.iri)
	if len(stated) > 1 || !ok || stated[0] != value {
		return &UnsupportedError{
			What: fmt.Sprintf("the trigger action <%s>", accepter.iri),
			Note: fmt.Sprintf("its sysml:payloadArgument <%s> is not the value of its payload parameter <%s>, and writing one would drop the other", stated[0].Value, payload.iri),
		}
	}
	return nil
}

// restatesPayloadValue reports whether argument is the value of the payload parameter accepter owns.
func (d *decoder) restatesPayloadValue(accepter *element, argument rdf.Term) bool {
	payload, err := d.triggerPayload(accepter)
	if err != nil || payload == nil {
		return false
	}
	value, ok := d.valueTerm(payload.iri)
	return ok && value == argument
}

// valueTerm is the expression valuing a feature: its collapsed sysml:value, else the value of
// the FeatureValue it owns, which is how the element form states it.
func (d *decoder) valueTerm(feature string) (rdf.Term, bool) {
	if value, ok := d.graph.Object(rdf.IRI(feature), rdf.SysML+pValue); ok {
		return value, true
	}
	membership, ok := d.featureValues[feature]
	if !ok {
		return rdf.Term{}, false
	}
	return d.graph.Object(membership, rdf.SysML+pValue)
}

// sendArgument is the notation of the argument a send names at property
// (payloadArgument, senderArgument or receiverArgument): the value of the
// parameter at position among those it owns (SysML v2 §8.3.17.15 argument(n)),
// or the stated expression itself where no parameter holds it; "" for an
// argument the send states none of. A stated argument that is not the
// parameter's value is refused, since writing one would drop the other.
func (d *decoder) sendArgument(el *element, property string, position int) (string, error) {
	refuse := func(note string) (string, error) {
		return "", &UnsupportedError{What: fmt.Sprintf("the send action <%s>", el.iri), Note: note}
	}
	stated := d.graph.Objects(rdf.IRI(el.iri), rdf.SysML+property)
	if len(stated) > 1 {
		return refuse(fmt.Sprintf("it states more than one sysml:%s, and the notation writes one", property))
	}
	var param *element
	if params := d.sendArgumentParams(el); position < len(params) {
		param = params[position]
	}
	if param == nil {
		if len(stated) == 0 {
			return "", nil
		}
		return d.expressionNodeText(stated[0], el)
	}
	value, valued := d.valueTerm(param.iri)
	switch {
	case !valued && len(stated) == 0:
		return "", nil
	case !valued:
		return refuse(fmt.Sprintf("its sysml:%s <%s> is not the value of its parameter <%s>, which holds none, and writing one would drop the other", property, stated[0].Value, param.iri))
	case len(stated) == 1 && stated[0] != value:
		return refuse(fmt.Sprintf("its sysml:%s <%s> is not the value of its parameter <%s>, and writing one would drop the other", property, stated[0].Value, param.iri))
	}
	if text, ok := d.stringOf(param, rdf.SysML+pValue); ok {
		return text, nil
	}
	return d.expressionNodeText(value, el)
}

// sendArgumentParams are the parameters a send's head writes, in argument
// order: the unnamed ones leading its parameters (SysML.xtext NodeParameterMember,
// EmptyParameterMember), before any its body declares.
func (d *decoder) sendArgumentParams(el *element) []*element {
	params := d.parameterChildren(el)
	for i, param := range params {
		if len(d.identWords(param)) > 0 || d.statesRelationship(param) {
			return params[:i]
		}
	}
	return params
}

// statesRelationship reports whether el types, specializes, subsets or redefines anything;
// a send's head parameters state only a value, so a body's `in :>> payload = s;` is the body's.
func (d *decoder) statesRelationship(el *element) bool {
	for _, kind := range []ast.RelationshipKind{ast.RelTyping, ast.RelSpecializes, ast.RelSubsets, ast.RelRedefines, ast.RelReferences} {
		if refs, err := d.referenceList(el, rdf.SysML+relationshipProperty[kind]); err == nil && len(refs) > 0 {
			return true
		}
	}
	return false
}

// parameterChildren are the children el owns through a ParameterMembership, in order.
func (d *decoder) parameterChildren(el *element) []*element {
	var params []*element
	for _, child := range el.children {
		if m, ok := d.owningMembership[child.iri]; ok && d.metaclass(rdf.IRI(m.iri)) == mParameterMembership {
			params = append(params, child)
		}
	}
	return params
}

// receiverParams are the parameters of a trigger action other than its
// payload that carry a value, which is how a receiver is bound.
func (d *decoder) receiverParams(accepter, payload *element) []*element {
	var params []*element
	for _, child := range accepter.children {
		if child == payload {
			continue
		}
		m, ok := d.owningMembership[child.iri]
		if !ok || d.metaclass(rdf.IRI(m.iri)) != mParameterMembership {
			continue
		}
		if _, valued := d.valueTerm(child.iri); valued {
			params = append(params, child)
		}
	}
	return params
}

// transitionFeatureKind is the kind of the TransitionFeatureMembership owning el, if any.
func (d *decoder) transitionFeatureKind(el *element) string {
	m, owned := d.owningMembership[el.iri]
	if !owned || d.metaclass(rdf.IRI(m.iri)) != mTransitionFeatureMembership {
		return ""
	}
	kind, _ := d.graph.Lexical(rdf.IRI(m.iri), rdf.SysML+pKind)
	return kind
}

// nodeDeclaration is the prefix, `action`, name, typing, multiplicity and specializations a statement node
// opens with (SysML.xtext ActionNodePrefix, ActionNodeUsageDeclaration), or nothing for the bare statement.
func nodeDeclaration(d *decoder, el *element) ([]string, error) {
	head, err := d.usageHeadAs(el, ast.UsageAction, "action")
	if err != nil {
		return nil, err
	}
	if head == "action" {
		return nil, nil
	}
	// `#M send x;`: the bare statement keeps its user keywords and no `action`.
	prefixes, err := d.prefixWords(el)
	if err != nil {
		return nil, err
	}
	if len(prefixes) > 0 && head == strings.Join(append(prefixes, "action"), " ") {
		return prefixes, nil
	}
	return []string{head}, nil
}

// triggerPayload is the payload parameter of a trigger action: the one
// sysml:payloadParameter names, which no other parameter's sysml:isAccept contradicts.
func (d *decoder) triggerPayload(accepter *element) (*element, error) {
	accepted := d.acceptParam(accepter)
	stated := d.graph.Objects(rdf.IRI(accepter.iri), rdf.SysML+pPayloadParameter)
	if len(stated) == 0 {
		return accepted, nil
	}
	refuse := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the trigger action <%s>", accepter.iri), Note: note}
	}
	if len(stated) > 1 {
		return nil, refuse("it states more than one sysml:payloadParameter, and the notation writes one payload")
	}
	for _, child := range accepter.children {
		if child.iri != stated[0].Value {
			continue
		}
		if m, ok := d.owningMembership[child.iri]; !ok || d.metaclass(rdf.IRI(m.iri)) != mParameterMembership {
			return nil, refuse(fmt.Sprintf("its sysml:payloadParameter <%s> is not owned as a parameter", child.iri))
		}
		if accepted != nil && accepted != child {
			return nil, refuse(fmt.Sprintf("its sysml:payloadParameter names <%s> while <%s> is flagged sysml:isAccept, and writing one would drop the other", child.iri, accepted.iri))
		}
		return child, nil
	}
	return nil, refuse(fmt.Sprintf("its sysml:payloadParameter <%s> is not a parameter it owns", stated[0].Value))
}

// triggerReceiver writes the `via` port: the receiver parameter value its
// sysml:receiverArgument is, else an earlier mapping's sysml:via.
func (d *decoder) triggerReceiver(el, accepter, payload *element) (string, error) {
	params := d.receiverParams(accepter, payload)
	refuse := func(note string) error {
		return &UnsupportedError{What: fmt.Sprintf("the trigger action <%s>", accepter.iri), Note: note}
	}
	stated := d.graph.Objects(rdf.IRI(accepter.iri), rdf.SysML+pReceiverArgument)
	switch {
	case len(stated) > 1:
		return "", refuse("it states more than one sysml:receiverArgument, and the notation writes one `via`")
	case len(params) > 1:
		return "", refuse(fmt.Sprintf("it binds %d valued parameters besides its payload, and the notation writes one `via`", len(params)))
	case len(stated) == 0 && len(params) > 0:
		return "", refuse(fmt.Sprintf("its receiver parameter <%s> has a value but no sysml:receiverArgument names it, so the `via` it binds cannot be told apart", params[0].iri))
	case len(stated) == 0:
		return d.referenceText(el, rdf.SysML+relationshipProperty[ast.RelVia])
	}
	receiver := stated[0]
	for _, child := range params {
		if value, _ := d.valueTerm(child.iri); value == receiver {
			if text, ok := d.stringOf(child, rdf.SysML+pValue); ok {
				return text, nil
			}
		}
	}
	if len(params) > 0 {
		return "", refuse(fmt.Sprintf("its sysml:receiverArgument <%s> is not the value of its receiver parameter <%s>, and writing one would drop the other", receiver.Value, params[0].iri))
	}
	return d.expressionNodeText(receiver, el)
}

// transitionMembers partitions linked effects and body members. Unlinked legacy
// members are effects only when they are not parameters.
func (d *decoder) transitionMembers(el *element) (effect, body []*element, hasEffect, hasBody bool, err error) {
	inEffect := d.linked(el, xEffectMember)
	inBody := d.linked(el, xBodyMember)
	children := d.bodyChildren(el)
	collapsed := len(inEffect) > 0 || len(inBody) > 0
	// A TransitionFeatureMembership of kind `effect` (SysML v2 1.0 § 8.3.18.8) owns an
	// effect action; the collapsed links, when written too, must agree with it.
	for _, child := range children {
		if !d.effectMembership(child) {
			continue
		}
		if collapsed && !inEffect[child.iri] {
			return nil, nil, false, false, transitionLinkError(el, child.iri, "is owned by an effect membership but is not linked as an effect")
		}
		inEffect[child.iri] = true
	}
	if !collapsed && len(inEffect) > 0 {
		for _, child := range children {
			if !inEffect[child.iri] {
				inBody[child.iri] = true
			}
		}
	}
	legacy := len(children) > 0 && len(inEffect) == 0 && len(inBody) == 0
	for _, child := range children {
		if m, owned := d.owningMembership[child.iri]; owned &&
			d.metaclass(rdf.IRI(m.iri)) == mParameterMembership {
			legacy = false
			break
		}
	}
	hasEffect = d.boolOf(el, rdf.OpenSysML+xHasEffect) || (!collapsed && len(inEffect) > 0)
	hasBody = d.boolOf(el, rdf.OpenSysML+xHasBody)
	// A braced effect is one anonymous action; a graph that wrote it as the
	// statements it holds cannot be read back as that action.
	if d.boolOf(el, rdf.OpenSysML+xBracedEffect) || (legacy && hasBody) {
		return nil, nil, false, false, &UnsupportedError{
			What: fmt.Sprintf("the transition %s", el.iri),
			Note: "its braced `do { … }` effect is written as its statements, not as the anonymous action the braces declare",
		}
	}
	if legacy {
		hasEffect, hasBody = true, false
	}
	for _, child := range children {
		switch {
		case legacy, inEffect[child.iri] && !inBody[child.iri]:
			effect = append(effect, child)
		case inBody[child.iri] && !inEffect[child.iri]:
			body = append(body, child)
		case inBody[child.iri]:
			return nil, nil, false, false, transitionLinkError(el, child.iri, "is linked as both effect and body")
		default:
			return nil, nil, false, false, transitionLinkError(el, child.iri, "is linked as neither effect nor body")
		}
		delete(inEffect, child.iri)
		delete(inBody, child.iri)
	}
	for iri := range inEffect {
		return nil, nil, false, false, transitionLinkError(el, iri, "is linked as an effect but is no member")
	}
	for iri := range inBody {
		return nil, nil, false, false, transitionLinkError(el, iri, "is linked as a body member but is no member")
	}
	return effect, body, hasEffect, hasBody, nil
}

// transitionObject reads a standard transition endpoint, then its legacy spelling.
func (d *decoder) transitionObject(el *element, property string) (rdf.Term, bool, error) {
	standard, hasStandard := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+property)
	var legacy string
	switch property {
	case pSource:
		legacy = pSourceFeature
	case pTarget:
		legacy = pTargetFeature
	default:
		return rdf.Term{}, false, nil
	}
	legacyTerm, hasLegacy := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+legacy)
	if hasStandard && hasLegacy && standard != legacyTerm {
		return rdf.Term{}, false, &UnsupportedError{
			What: fmt.Sprintf("the transition <%s>", el.iri),
			Note: fmt.Sprintf("its sysml:%s and sysml:%s endpoints disagree", property, legacy),
		}
	}
	if hasStandard {
		return standard, true, nil
	}
	return legacyTerm, hasLegacy, nil
}

// transitionReferenceText renders a standard endpoint, falling back to legacy RDF.
func (d *decoder) transitionReferenceText(el *element, property, legacy string) (string, error) {
	// A chained end (`first a.b`, `then b.c`) is written as the chain it owns,
	// which the collapsed source or target, the feature it reaches, is not.
	if text, ok, err := d.transitionChainText(el, property); err != nil || ok {
		return text, err
	}
	_, standard, err := d.transitionObject(el, property)
	if err != nil {
		return "", err
	}
	if standard {
		return d.referenceText(el, rdf.SysML+property)
	}
	return d.referenceText(el, rdf.SysML+legacy)
}

// transitionChainText is the chain a transition's source or target is written
// as: the chain its FeatureChainMember owns, or the chain its succession's
// target end references; ok is false when that end names a feature directly.
func (d *decoder) transitionChainText(el *element, property string) (string, bool, error) {
	subject := rdf.IRI(el.iri)
	var chain rdf.Term
	switch property {
	case pSource:
		owned := d.graph.Objects(subject, rdf.SysML+pOwnedRelationship)
		if len(owned) == 0 || d.metaclass(owned[0]) != mOwningMembership {
			return "", false, nil
		}
		chain, _ = d.graph.Object(owned[0], rdf.SysML+pOwnedRelatedElement)
	case pTarget:
		succession, ok := d.graph.Object(subject, rdf.SysML+"succession")
		if !ok {
			return "", false, nil
		}
		ends := d.graph.Objects(succession, rdf.SysML+pConnectorEnd)
		if len(ends) != 2 {
			return "", false, nil
		}
		target, ok, err := d.standardEndTarget(ends[1], el)
		if err != nil || !ok {
			return "", false, err
		}
		chain = target
	default:
		return "", false, nil
	}
	if !chain.IsIRI() {
		return "", false, nil
	}
	isChain, err := d.chainFeatureTerm(chain)
	if err != nil || !isChain {
		return "", false, err
	}
	// The chain is written in place of the collapsed endpoint, so the two
	// must state the same one.
	if head, hasHead, err := d.transitionObject(el, property); err != nil {
		return "", false, err
	} else if hasHead {
		same, err := d.sameEndpoint(head, chain)
		if err != nil {
			return "", false, err
		}
		if !same {
			return "", false, &UnsupportedError{
				What: fmt.Sprintf("the transition <%s>", el.iri),
				Note: fmt.Sprintf("its head states <%s> as its %s while it owns the chain <%s>, and writing one would drop the other", head.Value, property, chain.Value),
			}
		}
	}
	parts, err := d.standardChainText(chain, el)
	if err != nil {
		return "", false, err
	}
	return strings.Join(parts, "."), true, nil
}

// transitionTargetMultiplicity is the bounds the target end of the succession a
// transition owns writes (`succession first a if g then [m] b`), or "" for a
// target end written bare.
func (d *decoder) transitionTargetMultiplicity(el *element) (string, error) {
	succession, ok := d.graph.Object(rdf.IRI(el.iri), rdf.SysML+"succession")
	if !ok {
		return "", nil
	}
	ends := d.graph.Objects(succession, rdf.SysML+pConnectorEnd)
	if len(ends) != 2 {
		return "", nil
	}
	return d.endMultiplicity(ends[1], el)
}

// transitionLinkError refuses a transition whose effect and body links do not
// partition its members.
func transitionLinkError(el *element, member, fault string) error {
	return &UnsupportedError{
		What: fmt.Sprintf("the transition %s", el.iri),
		Note: fmt.Sprintf("%s %s, so its actions cannot be placed", member, fault),
	}
}

// effectMembership reports whether el is owned by a TransitionFeatureMembership
// of kind `effect`.
func (d *decoder) effectMembership(el *element) bool {
	m, owned := d.owningMembership[el.iri]
	if !owned || d.metaclass(rdf.IRI(m.iri)) != mTransitionFeatureMembership {
		return false
	}
	kind, _ := d.graph.Lexical(rdf.IRI(m.iri), rdf.SysML+pKind)
	return kind == "effect"
}

// linked is the set of members the element links through the property.
func (d *decoder) linked(el *element, property string) map[string]bool {
	set := map[string]bool{}
	for _, term := range d.graph.Objects(rdf.IRI(el.iri), rdf.OpenSysML+property) {
		set[term.Value] = true
	}
	return set
}

// bodyText writes the members of an element: braced when the notation was, and
// as the members alone when it stated them without braces.
func (d *decoder) bodyText(el *element, depth int) (string, error) {
	children, err := d.bodyMembers(el)
	if err != nil {
		return "", err
	}
	return d.membersText(children, d.boolOf(el, rdf.OpenSysML+xHasBody), depth)
}

// membersText writes members one per line, in braces when braced, any lead
// lines ahead of them; an unbraced member continues the line the head is on,
// at its depth.
func (d *decoder) membersText(members []*element, braced bool, depth int, lead ...string) (string, error) {
	memberDepth := depth
	if braced {
		memberDepth = depth + 1
	}
	var b strings.Builder
	if braced {
		about, err := d.memberNodeAnnotations(members, members)
		if err != nil {
			return "", err
		}
		lead = append(lead, about...)
	}
	for _, line := range lead {
		b.WriteString(strings.Repeat("    ", memberDepth) + line + d.nl)
	}
	for _, child := range members {
		if err := d.print(&b, child, memberDepth); err != nil {
			return "", err
		}
	}
	if braced {
		return "{" + d.nl + b.String() + strings.Repeat("    ", depth) + "}", nil
	}
	return strings.TrimSpace(b.String()), nil
}

// referenceMemberKeyword reports whether a keyword introduces a member that
// names an existing feature rather than declaring one — `perform doIt;`,
// `exhibit modes;` and a state's `entry warmUp;` — so the reference is its
// notation.
func referenceMemberKeyword(keyword string) bool {
	switch keyword {
	case "perform", "exhibit", "entry", "do", "exit":
		return true
	}
	return false
}

// emptyActionUsage reports whether el is the ActionUsage an `entry;`, `do;` or
// `exit;` declares: nameless, without body, relationships or references.
func (d *decoder) emptyActionUsage(el *element) bool {
	if el.metaclass != usageMetaclass[ast.UsageAction] || len(d.identWords(el)) > 0 || len(el.children) > 0 {
		return false
	}
	subject := rdf.IRI(el.iri)
	for _, rel := range d.graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if !d.graph.BoolValue(rel, rdf.SysML+pIsImplied) && !impliedRelationshipMetaclasses[d.metaclass(rel)] {
			return false
		}
	}
	for _, property := range []string{pReferences, relationshipProperty[ast.RelTyping]} {
		if d.graph.HasProperty(subject, rdf.SysML+property) {
			return false
		}
	}
	return !d.graph.HasProperty(subject, rdf.OpenSysML+xExpression) && !d.boolOf(el, rdf.OpenSysML+xHasBody)
}
