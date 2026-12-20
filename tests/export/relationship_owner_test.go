package export_test

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

const relationshipOwnerModel = `private import ScalarValues::*;
private import Q::*[@M];
package Q {
	metadata def M;
	private import ScalarValues::Real;
	alias R for Real;
	part def A { attribute x : Real = 1.0; doc /* d */ }
	part def B :> A;
	part a : A;
	part b : B;
	dependency d from a to b;
	connection c connect a to b;
	comment cm about a /* c */
	action act { first start; then s; action s; }
}
`

// Element::owner is owningRelationship.owningRelatedElement (KerML 8.3.2.1 deriveElementOwner): the API element
// form states an owner exactly where it states an owningRelationship, and a relationship with neither names
// the element owning it as owningRelatedElement.
func TestAPIJSONOwnerIsDerivedThroughTheOwningRelationship(t *testing.T) {
	t.Parallel()
	document, err := convert.Convert("m.sysml", []byte(relationshipOwnerModel), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	byID := elementsByID(elements)
	owned, direct := 0, map[string]int{}
	for _, el := range elements {
		id, owner, through := el["@id"], refID(el["owner"]), refID(el["owningRelationship"])
		if through != "" {
			owned++
			if want := refID(byID[through]["owningRelatedElement"]); owner == "" || owner != want {
				t.Errorf("%v %v: owner %q, want its owningRelationship's owningRelatedElement %q", el["@type"], id, owner, want)
			}
			continue
		}
		if owner != "" {
			t.Errorf("%v %v: owner %q, want none without an owningRelationship", el["@type"], id, owner)
		}
		if related := refID(el["owningRelatedElement"]); related != "" {
			direct[el["@type"].(string)]++
			if !slicesContainRef(byID[related]["ownedRelationship"], id) {
				t.Errorf("%v %v: its owningRelatedElement %s does not own it", el["@type"], id, related)
			}
		}
	}
	if owned == 0 {
		t.Fatal("no element states an owningRelationship")
	}
	for _, metaclass := range []string{
		"OwningMembership", "FeatureMembership", "Membership", "NamespaceImport", "MembershipImport",
		"FeatureTyping", "Subclassification", "FeatureValue", "Annotation", "ReferenceSubsetting",
	} {
		if direct[metaclass] == 0 {
			t.Errorf("no %s is owned directly: %v", metaclass, direct)
		}
	}
}

func slicesContainRef(list, id any) bool {
	for _, member := range refIDs(list) {
		if member == id {
			return true
		}
	}
	return false
}

// The Turtle graph states the same derivation: no relationship carries sysml:owner without a
// sysml:owningRelationship, and each still names its sysml:owningRelatedElement.
func TestTurtleOwnerIsDerivedThroughTheOwningRelationship(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(relationshipOwnerModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to Turtle: %v", err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	owned, direct := 0, 0
	for _, subject := range graph.Subjects() {
		owners := graph.Objects(subject, rdf.SysML+"owner")
		through := graph.Objects(subject, rdf.SysML+"owningRelationship")
		if len(through) == 0 {
			if len(owners) != 0 {
				t.Errorf("%s (%s): sysml:owner %v, want none without an owningRelationship", subject.Value, rdf.LocalName(graph.Type(subject)), owners)
			}
			if graph.HasProperty(subject, rdf.SysML+"owningRelatedElement") {
				direct++
			}
			continue
		}
		owned++
		want := graph.Objects(through[0], rdf.SysML+"owningRelatedElement")
		// A top-level import has no owning element in the graph, so what it owns has no owner there.
		if len(want) > 1 || !slices.Equal(owners, want) {
			t.Errorf("%s: sysml:owner %v, want its owningRelationship's owningRelatedElement %v", subject.Value, owners, want)
		}
	}
	if owned == 0 || direct == 0 {
		t.Fatalf("%d elements owned through a relationship and %d relationships owned directly; want both", owned, direct)
	}
	back, err := convert.Convert("m.ttl", turtle, convert.FormatTurtle, convert.FormatSysML)
	if err != nil {
		t.Fatalf("back to notation: %v", err)
	}
	again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to Turtle again: %v", err)
	}
	if string(again) != string(turtle) {
		t.Errorf("the Turtle moves over a round trip through notation:\n%s", back)
	}
}

// A graph an earlier release wrote names a top-level import as the owner of its filter package; it
// converts to the element form the current graph converts to, the root Namespace owning the package.
func TestAPIJSONReadsATopLevelImportStatedAsOwner(t *testing.T) {
	t.Parallel()
	turtle, err := convert.Convert("m.sysml", []byte(relationshipOwnerModel), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to Turtle: %v", err)
	}
	graph, err := rdf.ParseTurtle(turtle)
	if err != nil {
		t.Fatal(err)
	}
	older, stated := append([]byte(nil), turtle...), 0
	for _, subject := range graph.Subjects() {
		through := graph.Objects(subject, rdf.SysML+"owningRelationship")
		if len(through) == 0 || graph.HasProperty(subject, rdf.SysML+"owner") {
			continue
		}
		stated++
		older = append(older, "\n<"+subject.Value+"> <"+rdf.SysML+"owner> <"+through[0].Value+"> .\n"...)
	}
	if stated == 0 {
		t.Fatal("no element is owned through a top-level import")
	}
	want, err := convert.Convert("m.ttl", turtle, convert.FormatTurtle, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("to api-json: %v", err)
	}
	got, err := convert.Convert("m.ttl", older, convert.FormatTurtle, convert.FormatAPIJSON)
	if err != nil {
		t.Fatalf("the older graph to api-json: %v", err)
	}
	if string(got) != string(want) {
		t.Errorf("the older graph converts to another document:\n%s\nwant\n%s", got, want)
	}
}
