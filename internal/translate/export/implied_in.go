package export

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// ImpliedOmittedNotice says what output in the notation leaves out of a model whose implied
// relationships are included: the notation states none as implied, and `:>` would read back as written.
const ImpliedOmittedNotice = "implied relationships are left out of the textual notation, which has no form " +
	"for a relationship that is implied: one written as a specialization would read back as authored"

// IncludesImplied reports whether graph was written by this mapping with implied relationships included.
func IncludesImplied(graph *rdf.Graph) bool { return includesImplied(graph) }

// StatesImplied reports whether graph, whoever wrote it, states implied relationships as included:
// an element states Element::isImpliedIncluded true, or a relationship Relationship::isImplied true.
func StatesImplied(graph *rdf.Graph) bool {
	for _, t := range graph.Triples() {
		if (t.Predicate.Value == rdf.SysML+pIsImpliedIncluded || t.Predicate.Value == rdf.SysML+pIsImplied) &&
			graph.BoolValue(t.Subject, t.Predicate.Value) {
			return true
		}
	}
	return false
}

// WrittenModel is a copy of graph without what inclusion added to it, whoever wrote it.
func WrittenModel(graph *rdf.Graph) (*rdf.Graph, error) {
	written := rdf.NewGraphOf(slices.Clone(graph.Triples()), graph.Prefixes)
	if err := dropIncludedImplied(written); err != nil {
		return nil, err
	}
	return written, nil
}

// includesImplied reports a graph this mapping wrote with implied relationships included: an element
// states Element::isImpliedIncluded true beside the mapping's marker (writeImplied).
func includesImplied(graph *rdf.Graph) bool {
	for _, t := range graph.Triples() {
		if t.Predicate.Value == rdf.SysML+pIsImpliedIncluded && graph.BoolValue(t.Subject, rdf.SysML+pIsImpliedIncluded) &&
			graph.BoolValue(t.Subject, rdf.OpenSysML+xStatedDefaults) {
			return true
		}
	}
	return false
}

// dropIncludedImplied removes what inclusion added to a graph: each implied relationship, every element
// one owns, each statement naming one, and the flag. What remains is the graph written without them.
func dropIncludedImplied(graph *rdf.Graph) error {
	included := includedImplied(graph)
	// An annotation names its members by id, which an element and an expression element of one id share.
	ids := make(map[string]bool, len(included))
	for subject := range included {
		ids[rdf.ReferenceID(rdf.Term{}, subject)] = true
	}
	var failure error
	graph.RewriteTriples(func(t *rdf.Triple) bool {
		switch {
		case included[t.Subject], t.Object.IsIRI() && included[t.Object]:
			return false
		case t.Predicate.Value == rdf.SysML+pIsImpliedIncluded:
			return false
		case t.Predicate.Value == rdf.OpenSysML+xStatedDefaults:
			return !graph.HasProperty(t.Subject, rdf.SysML+pIsImpliedIncluded)
		case !rdf.IsAnnotationJSON(t.Predicate.Value):
			return true
		}
		keep, err := dropAnnotationMembers(t, ids)
		if err != nil {
			failure = err
		}
		return keep
	})
	return failure
}

// includedImplied is every implied relationship of the graph with the elements it owns,
// directly or through what it owns.
func includedImplied(graph *rdf.Graph) map[rdf.Term]bool {
	included := map[rdf.Term]bool{}
	for _, subject := range graph.Subjects() {
		if graph.BoolValue(subject, rdf.SysML+pIsImplied) {
			included[subject] = true
		}
	}
	// An element an implied relationship owns, directly or through what it owns, is held for it.
	for grown := true; grown; {
		grown = false
		for _, subject := range graph.Subjects() {
			if included[subject] {
				continue
			}
			for _, owning := range []string{pOwningRelationship, pOwner} {
				if owner, ok := graph.Object(subject, rdf.SysML+owning); ok && included[owner] {
					included[subject], grown = true, true
					break
				}
			}
		}
	}
	return included
}

// dropAnnotationMembers restates a collection annotation without the members named by ids,
// and reports whether the triple is kept.
func dropAnnotationMembers(t *rdf.Triple, ids map[string]bool) (bool, error) {
	members, err := rdf.ParseCollectionJSON(t.Object.Value)
	if err != nil {
		// A malformed annotation is reported where collections are reconciled.
		return true, nil
	}
	var kept []string
	for _, member := range members {
		if member.ID != "" && ids[rdf.ReferenceID(rdf.Term{}, rdf.ReferenceIRI(t.Subject, member.ID))] {
			continue
		}
		text, err := member.JSON()
		if err != nil {
			return true, fmt.Errorf("annotation %s of <%s>: %w", rdf.LocalName(t.Predicate.Value), t.Subject.Value, err)
		}
		kept = append(kept, text)
	}
	if len(kept) == len(members) {
		return true, nil
	}
	if len(kept) < 2 {
		// A collection of fewer than two members is its statement alone (AnnotateCollections).
		return false, nil
	}
	t.Object = rdf.String("[" + strings.Join(kept, ",") + "]")
	return true, nil
}

// checkImpliedIncluded refuses a graph in which an element owns an implied relationship without
// stating Element::isImpliedIncluded true (KerML 8.3.2.1.2 validateElementIsImpliedIncluded).
func checkImpliedIncluded(graph *rdf.Graph) error {
	refuse := func(owner, relationship rdf.Term) error {
		return &UnsupportedError{
			What: "<" + owner.Value + ">, which owns the implied relationship <" + relationship.Value + ">",
			Note: "an element owning a relationship that states isImplied must state isImpliedIncluded true (validateElementIsImpliedIncluded)",
		}
	}
	for _, subject := range graph.Subjects() {
		if graph.BoolValue(subject, rdf.SysML+pIsImplied) {
			owner, ok := graph.Object(subject, rdf.SysML+pOwningRelatedElement)
			if ok && graph.HasProperty(owner, rdf.RDFType) && !graph.BoolValue(owner, rdf.SysML+pIsImpliedIncluded) {
				return refuse(owner, subject)
			}
		}
		if graph.BoolValue(subject, rdf.SysML+pIsImpliedIncluded) {
			continue
		}
		// Ownership may be stated from the owner alone.
		for _, relationship := range graph.ObjectsView(subject, rdf.SysML+pOwnedRelationship) {
			if graph.BoolValue(relationship, rdf.SysML+pIsImplied) {
				return refuse(subject, relationship)
			}
		}
	}
	return nil
}
