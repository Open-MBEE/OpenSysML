package export

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// upgradeEarlierGraph restates what a release through 0.12 stated otherwise: as sysml:references the
// requirement of a satisfy or verify it stated as sysml:subsets, where an owned ReferenceSubsetting names it.
// A verify that also redefines carries no end form, so its membership is what tells it.
func upgradeEarlierGraph(graph *rdf.Graph) {
	subsets := rdf.SysML + relationshipProperty[ast.RelSubsets]
	references := rdf.SysML + relationshipProperty[ast.RelReferences]
	earlier := map[rdf.Term]bool{}
	for _, subject := range graph.SubjectsView() {
		form, _ := graph.Lexical(subject, rdf.OpenSysML+xEndForm)
		membership, _ := graph.Object(subject, rdf.SysML+pOwningMembership)
		satisfy := graph.Type(subject) == rdf.SysML+mSatisfyRequirementUsage || form == formSatisfy ||
			graph.Type(membership) == rdf.SysML+mRequirementVerificationMembership
		if !satisfy || graph.HasProperty(subject, references) {
			continue
		}
		stated := graph.ObjectsView(subject, subsets)
		if len(stated) > 0 && referenceSubsettingsName(graph, subject, stated) {
			earlier[subject] = true
		}
	}
	objectives := earlierObjectives(graph)
	if len(earlier) == 0 && len(objectives) == 0 {
		return
	}
	graph.RewriteTriples(func(t *rdf.Triple) bool {
		if t.Predicate.Value == subsets && earlier[t.Subject] {
			t.Predicate = rdf.IRI(references)
		}
		if !objectives[t.Subject] {
			return true
		}
		if t.Predicate.Value == rdf.SysML+"isComposite" {
			t.Object = rdf.Bool(true)
		}
		return t.Predicate.Value != rdf.SysML+pDirection
	})
}

// earlierObjectives are the objectives a release through 0.12 stated as a nameless referential `in`;
// a later release states the name each redefines, the composite it is, and no direction.
func earlierObjectives(graph *rdf.Graph) map[rdf.Term]bool {
	objectives := map[rdf.Term]bool{}
	for _, subject := range graph.SubjectsView() {
		membership, owned := graph.Object(subject, rdf.SysML+pOwningMembership)
		if !owned || graph.Type(membership) != rdf.SysML+mObjectiveMembership {
			continue
		}
		direction, _ := graph.Lexical(subject, rdf.SysML+pDirection)
		if direction == "in" && !graph.HasProperty(subject, rdf.SysML+pName) {
			objectives[subject] = true
		}
	}
	return objectives
}

// referenceSubsettingsName reports whether the ReferenceSubsettings the feature owns
// name exactly the targets, so that no plain Subsetting accounts for any of them.
func referenceSubsettingsName(graph *rdf.Graph, feature rdf.Term, targets []rdf.Term) bool {
	named := map[rdf.Term]bool{}
	for _, owned := range graph.ObjectsView(feature, rdf.SysML+pOwnedReferenceSubsetting) {
		if graph.Type(owned) != rdf.SysML+mReferenceSubsetting {
			return false
		}
		for _, target := range graph.ObjectsView(owned, rdf.SysML+pReferencedFeature) {
			named[target] = true
		}
	}
	if len(named) != len(targets) {
		return false
	}
	for _, target := range targets {
		if !named[target] {
			return false
		}
	}
	return true
}
