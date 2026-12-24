package export

import (
	"encoding/json"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// upgradeEarlierGraph restates what a release through 0.12 stated otherwise. It wrote every
// subsetting of a satisfy or a verify as a ReferenceSubsetting and collapsed them all to
// sysml:subsets: the first of a usage that declares no name of its own is the requirement it
// satisfies or verifies, which is restated as sysml:references, and every other is the plain
// Subsetting the notation wrote. A verify carries no end form, so its membership is what tells it.
// The metaclasses the caller read before the upgrade follow the restated relationships.
func upgradeEarlierGraph(graph *rdf.Graph, metaclasses map[rdf.Term]string) {
	subsets := rdf.SysML + relationshipProperty[ast.RelSubsets]
	references := rdf.SysML + relationshipProperty[ast.RelReferences]
	referenced := map[rdf.Term]rdf.Term{}
	plain := map[rdf.Term]bool{}
	restated := map[rdf.Term]bool{}
	for _, subject := range graph.SubjectsView() {
		form, _ := graph.Lexical(subject, rdf.OpenSysML+xEndForm)
		membership, _ := graph.Object(subject, rdf.SysML+pOwningMembership)
		satisfy := graph.Type(subject) == rdf.SysML+mSatisfyRequirementUsage || form == formSatisfy ||
			graph.Type(membership) == rdf.SysML+mRequirementVerificationMembership
		if !satisfy || graph.HasProperty(subject, references) {
			continue
		}
		owned, targets := earlierReferenceSubsettings(graph, subject, graph.ObjectsView(subject, subsets))
		if len(owned) == 0 {
			continue
		}
		if !graph.HasProperty(subject, rdf.SysML+pDeclaredName) {
			referenced[subject] = targets[0]
			owned = owned[1:]
		}
		for _, relationship := range owned {
			plain[relationship] = true
			restated[subject] = true
		}
	}
	objectives := earlierObjectives(graph)
	if len(referenced) == 0 && len(plain) == 0 && len(objectives) == 0 {
		return
	}
	graph.RewriteTriples(func(t *rdf.Triple) bool {
		predicate := t.Predicate.Value
		if predicate == subsets && referenced[t.Subject] == t.Object && t.Object.Value != "" {
			t.Predicate = rdf.IRI(references)
		}
		if target, moved := referenced[t.Subject]; moved && predicate == rdf.AnnotationJSON+relationshipProperty[ast.RelSubsets] {
			return withoutElementReference(t, target)
		}
		if plain[t.Subject] {
			if predicate == rdf.RDFType {
				t.Object = rdf.SysMLTerm(mSubsetting)
			}
			return predicate != rdf.SysML+pReferencedFeature && predicate != rdf.SysML+pReferencingFeature
		}
		if restated[t.Subject] && (predicate == rdf.SysML+pOwnedReferenceSubsetting && plain[t.Object] ||
			predicate == rdf.AnnotationJSON+pOwnedReferenceSubsetting) {
			return false
		}
		if !objectives[t.Subject] {
			return true
		}
		if predicate == rdf.SysML+"isComposite" {
			t.Object = rdf.Bool(true)
		}
		return predicate != rdf.SysML+pDirection
	})
	for relationship := range plain {
		metaclasses[relationship] = rdf.SysML + mSubsetting
	}
}

// earlierObjectives are the objectives a release through 0.12 stated as a nameless referential `in`;
// a later release states the name each redefines, the composite it is, and a direction only where
// the notation wrote one. Only the earlier release states the objective as its membership's
// ownedMemberParameter, which is what tells its `in` from one a later graph means.
func earlierObjectives(graph *rdf.Graph) map[rdf.Term]bool {
	objectives := map[rdf.Term]bool{}
	for _, subject := range graph.SubjectsView() {
		membership, owned := graph.Object(subject, rdf.SysML+pOwningMembership)
		if !owned || graph.Type(membership) != rdf.SysML+mObjectiveMembership {
			continue
		}
		if parameter, stated := graph.Object(membership, rdf.SysML+pOwnedMemberParameter); !stated || parameter != subject {
			continue
		}
		direction, _ := graph.Lexical(subject, rdf.SysML+pDirection)
		if direction == "in" && !graph.HasProperty(subject, rdf.SysML+pName) {
			objectives[subject] = true
		}
	}
	return objectives
}

// earlierReferenceSubsettings are the ReferenceSubsettings the feature owns, in the order it
// states them, and the feature each names; none unless every one names one of the stated targets.
func earlierReferenceSubsettings(graph *rdf.Graph, feature rdf.Term, stated []rdf.Term) (owned, targets []rdf.Term) {
	for _, relationship := range graph.ObjectsView(feature, rdf.SysML+pOwnedReferenceSubsetting) {
		target, named := graph.Object(relationship, rdf.SysML+pReferencedFeature)
		if graph.Type(relationship) != rdf.SysML+mReferenceSubsetting || !named {
			return nil, nil
		}
		found := false
		for _, candidate := range stated {
			found = found || candidate == target
		}
		if !found {
			return nil, nil
		}
		owned = append(owned, relationship)
		targets = append(targets, target)
	}
	return owned, targets
}

// withoutElementReference drops the target from the ordered references an annotation states, and
// reports whether the annotation still states an order: one of two references or more.
func withoutElementReference(t *rdf.Triple, target rdf.Term) bool {
	var stated []map[string]string
	if json.Unmarshal([]byte(t.Object.Value), &stated) != nil {
		return true
	}
	kept := stated[:0]
	for _, reference := range stated {
		if reference["@id"] != rdf.LocalName(target.Value) {
			kept = append(kept, reference)
		}
	}
	if len(kept) < 2 {
		return false
	}
	text, err := json.Marshal(kept)
	if err != nil {
		return true
	}
	t.Object.Value = string(text)
	return true
}
