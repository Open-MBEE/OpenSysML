package grpc

import "testing"

// Element::owner is owningRelationship.owningRelatedElement (KerML 8.3.2.1 deriveElementOwner): a relationship
// its related element owns directly has no owningRelationship, so no owner, and names that element as its
// owningRelatedElement; an element, a relationship included, owned through a membership has that membership's.
func TestElementPropertiesRelationshipOwnerIsDerivedThroughItsOwningRelationship(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, "package P {\n\tpart def Engine;\n\tpart engine : Engine;\n\tdependency d from engine to Engine;\n}\n")
	for _, owner := range []string{"P", "P::engine"} {
		owned := r.property(owner, "ownedRelationship").GetValues()
		if len(owned) == 0 {
			t.Fatalf("%s owns no relationship", owner)
		}
		for _, value := range owned {
			id := value.GetElement().GetId()
			if got := r.property(id, "owner").GetValues(); len(got) != 0 {
				t.Errorf("%s (%s of %s): owner = %v, want none without an owningRelationship", id, value.GetElement().GetMetaclass(), owner, elementNames(got))
			}
			if got := r.property(id, "owningRelationship").GetValues(); len(got) != 0 {
				t.Errorf("%s: owningRelationship = %v, want none", id, elementNames(got))
			}
			if got := elementNames(r.property(id, "owningRelatedElement").GetValues()); len(got) != 1 || got[0] != owner {
				t.Errorf("%s: owningRelatedElement = %v, want %s", id, got, owner)
			}
		}
	}
	for _, member := range []string{"P::engine", "P::d"} {
		if got := elementNames(r.property(member, "owner").GetValues()); len(got) != 1 || got[0] != "P" {
			t.Errorf("%s: owner = %v, want P through its owning membership", member, got)
		}
		if got := r.property(member, "owningRelationship").GetValues(); len(got) != 1 {
			t.Errorf("%s: owningRelationship = %v, want its owning membership", member, got)
		}
	}
}
