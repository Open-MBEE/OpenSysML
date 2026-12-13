package grpc

import (
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// Every id GetElementProperties reports for a standard-library element reads back, also one no
// catalog derives from a name: a relationship, an implied parameter, a membership, a literal, a
// multiplicity, a typing and a chaining, each named by the generated index of the library's ids.
func TestElementPropertiesReadsBackEveryKindOfLibraryElementID(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, elementPropertiesModel)
	integer := r.read("ScalarValues::Integer", "ownedRelationship")
	if integer.Error != "" || len(integer.Properties) != 1 || len(integer.Properties[0].Values) == 0 {
		t.Fatalf("ScalarValues::Integer.ownedRelationship = %+v", integer)
	}
	listed := map[string]bool{}
	for _, value := range integer.Properties[0].Values {
		listed[value.GetElement().GetId()] = true
	}
	const subclassification = "a03e9dbc-20d9-5e88-95c4-5dd0831671f1"
	if !listed[subclassification] {
		t.Fatalf("ScalarValues::Integer.ownedRelationship lists no %s: %v", subclassification, listed)
	}
	for _, row := range []struct{ what, id, metaclass string }{
		{"the specialization ScalarValues::Integer states", subclassification, "Subclassification"},
		{"an implied parameter", "8a6aba45-b2e2-500d-8373-ccd2155fc22f", "Feature"},
		{"a membership", "748b8106-4dc2-5e71-b731-9c158953bff9", "Membership"},
		{"a literal", "330194ed-c6f6-5ddf-abcd-afe6efba9528", "LiteralInteger"},
		{"a multiplicity", "d5132118-020a-53b7-8792-db4ba91149a2", "MultiplicityRange"},
		{"a typing", "605e41a9-f015-5aa8-93cd-14397d77a36b", "FeatureTyping"},
		{"a chaining", "11af4134-5354-5535-83bd-701672de40f7", "FeatureChaining"},
	} {
		for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID} {
			resp, err := r.srv.GetElementProperties(t.Context(), &pb.GetElementPropertiesRequest{ModelHash: r.hash, ElementId: row.id, Lookup: lookup})
			if err != nil || resp.Error != "" || resp.Element.GetId() != row.id || resp.Element.GetMetaclass() != row.metaclass {
				t.Errorf("%s, %s by %v = %+v, %v %q, want a %s", row.what, row.id, lookup, resp.GetElement(), err, resp.GetError(), row.metaclass)
			}
		}
	}
}
