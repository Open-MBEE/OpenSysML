package export

import (
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// deriveControlNodeParts states the head of an `if`, `while`, `loop` or `for` action from the
// parameters it owns in order (SysML v2 1.0 § 8.2.2.17): its conditions, its collection, and
// which owned actions are its branches or its body.
func deriveControlNodeParts(graph *rdf.Graph, meta func(rdf.Term) string) {
	for _, subject := range graph.Subjects() {
		switch meta(subject) {
		case mIfAction:
			if !graph.HasProperty(subject, rdf.OpenSysML+xCondition) {
				deriveIfParts(graph, meta, subject)
			}
		case mWhileLoop:
			if !graph.HasProperty(subject, rdf.OpenSysML+xWhileCondition) &&
				!graph.HasProperty(subject, rdf.OpenSysML+xUntilCondition) {
				deriveWhileParts(graph, meta, subject)
			}
		case mForLoop:
			if !graph.HasProperty(subject, rdf.OpenSysML+xCollection) {
				deriveForParts(graph, meta, subject)
			}
		}
	}
}

// controlParameters is the members a control node owns through its parameter memberships, in order.
func controlParameters(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) []rdf.Term {
	var parameters []rdf.Term
	for _, membership := range graph.Objects(subject, rdf.SysML+pOwnedRelationship) {
		if meta(membership) != mParameterMembership {
			continue
		}
		if member := firstIRI(graph, membership, pOwnedMemberParameter, pOwnedRelatedElement, pMemberElement); member.Value != "" {
			parameters = append(parameters, member)
		}
	}
	return parameters
}

// deriveIfParts reads `if c a else b`: the condition, then the branch taken, then the other.
func deriveIfParts(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) {
	parameters := controlParameters(graph, meta, subject)
	if len(parameters) < 2 || len(parameters) > 3 || !ontology.IsAncestorOrSelf(meta(parameters[0]), mExpression) {
		return
	}
	kinds := []ast.IfBranchKind{ast.IfBranchThen, ast.IfBranchElse}
	for i, branch := range parameters[1:] {
		if meta(branch) == mIfAction && i == 1 {
			// `else if …` is the conditional itself, owned as the parameter (SysML v2 § 8.2.2.17.7).
			if !graph.HasProperty(branch, rdf.OpenSysML+xBranchKind) {
				graph.Add(branch, rdf.OpenSysMLTerm(xBranchKind), rdf.String(kinds[i].String()))
			}
			continue
		}
		if meta(branch) != usageMetaclass[ast.UsageAction] {
			return
		}
		if !graph.HasProperty(branch, rdf.OpenSysML+xBranchKind) {
			graph.Add(branch, rdf.OpenSysMLTerm(xBranchKind), rdf.String(kinds[i].String()))
		}
		if !graph.HasProperty(branch, rdf.OpenSysML+xHasBody) {
			graph.Add(branch, rdf.OpenSysMLTerm(xHasBody), rdf.Bool(true))
		}
		if !graph.HasProperty(branch, rdf.SysML+pDeclaredName) && !graph.HasProperty(branch, rdf.SysML+pDeclaredShortName) {
			placeAsBracedBranch(graph, subject, branch)
		}
	}
	graph.Add(subject, rdf.OpenSysMLTerm(xCondition), parameters[0])
}

// placeAsBracedBranch restates the addresses under a branch written `action { … }`, the one member
// of its branch to naming.Table, as those of the braces it reads back as (SysML v2 § 8.2.2.17.7).
func placeAsBracedBranch(graph *rdf.Graph, conditional, branch rdf.Term) {
	written, ok := addressOf(graph, branch)
	owner, owned := addressOf(graph, conditional)
	if _, declared := statedName(graph, conditional); declared {
		// A named conditional is the usage stating it: its branches sit under the statement.
		owner = naming.Positional(owner, 0)
	}
	if !ok || !owned || !strings.HasPrefix(written, owner+"::") {
		return
	}
	segments := naming.Segments(written[len(owner)+2:])
	if len(segments) != 2 || segments[1] != "@0" || !naming.PositionalSegment(segments[0]) {
		return
	}
	braces := strings.TrimSuffix(written, "::@0")
	placed := map[rdf.Term]string{}
	for _, subject := range graph.Subjects() {
		address, ok := addressOf(graph, subject)
		if ok && (address == written || strings.HasPrefix(address, written+"::")) {
			placed[subject] = braces + address[len(written):]
		}
	}
	graph.RewriteTriples(func(triple *rdf.Triple) bool {
		_, moved := placed[triple.Subject]
		return !moved || !isAddressPredicate(triple.Predicate.Value)
	})
	for subject, address := range placed {
		graph.Add(subject, rdf.OpenSysMLTerm(xPositionalName), rdf.String(address))
	}
}

// deriveWhileParts reads `while c body until u`; a `loop` holds an empty parameter for c.
func deriveWhileParts(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) {
	parameters := controlParameters(graph, meta, subject)
	if len(parameters) < 2 || len(parameters) > 3 || !markLoopBody(graph, meta, subject, parameters[1]) {
		return
	}
	if ontology.IsAncestorOrSelf(meta(parameters[0]), mExpression) {
		graph.Add(subject, rdf.OpenSysMLTerm(xWhileCondition), parameters[0])
	}
	if len(parameters) == 3 && ontology.IsAncestorOrSelf(meta(parameters[2]), mExpression) {
		graph.Add(subject, rdf.OpenSysMLTerm(xUntilCondition), parameters[2])
	}
}

// deriveForParts reads `for v in c body`: the collection is the value of the first parameter.
func deriveForParts(graph *rdf.Graph, meta func(rdf.Term) string, subject rdf.Term) {
	parameters := controlParameters(graph, meta, subject)
	if len(parameters) != 2 || meta(parameters[0]) != mReferenceUsage ||
		!markLoopBody(graph, meta, subject, parameters[1]) {
		return
	}
	for _, owned := range graph.Objects(parameters[0], rdf.SysML+pOwnedRelationship) {
		if value := firstIRI(graph, owned, pValue, pOwnedRelatedElement); meta(owned) == mFeatureValue && value.Value != "" {
			graph.Add(subject, rdf.OpenSysMLTerm(xCollection), value)
			return
		}
	}
}

// markLoopBody states the action a loop owns as a parameter as its braced body.
func markLoopBody(graph *rdf.Graph, meta func(rdf.Term) string, loop, body rdf.Term) bool {
	if meta(body) != usageMetaclass[ast.UsageAction] {
		return false
	}
	// A named body is written as `action a { … }` after the head; an unnamed one is the loop's braces.
	named := graph.HasProperty(body, rdf.SysML+pDeclaredName)
	if !named {
		graph.Add(body, rdf.OpenSysMLTerm(xIsLoopBody), rdf.Bool(true))
	}
	if !graph.HasProperty(loop, rdf.OpenSysML+xHasBody) {
		graph.Add(loop, rdf.OpenSysMLTerm(xHasBody), rdf.Bool(!named))
	}
	return true
}
