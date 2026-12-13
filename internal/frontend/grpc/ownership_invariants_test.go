package grpc

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// ownershipInvariantsModel declares each way an element comes to own another, the features a
// flow, a transition and a requirement imply among them.
const ownershipInvariantsModel = `package P {
	doc /* the package */
	private import ScalarValues::*;
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; attribute level : Real = 1.0; }
	part def Engine { in item fuelIn : Fuel; }
	part def Vehicle :> Base {
		part tank : Tank;
		part engine : Engine[1] :>> spare;
		flow f of Fuel from tank.fuelOut to engine.fuelIn;
		succession flow g of Fuel from tank.fuelOut to engine.fuelIn;
		flow h of Fuel;
		connect tank to engine;
		action run { action a; then action b; }
	}
	part def Base { part spare : Engine; }
	alias V for Vehicle;
	enum def Mode { enum eco; enum sport; }
	metadata def Reviewed { attribute reviewer : String; }
	requirement def MassLimit { subject v : Vehicle; require constraint { v.tank.level <= 2.0 } }
	state def Drive { entry; then idle; state idle; transition t first idle accept Go then moving; state moving; }
	attribute def Go;
	calc def Twice { in x : Real; return : Real = x * 2; }
	part car : Vehicle { @Reviewed { reviewer = "qa"; } }
	comment c about Vehicle /* a comment */
}`

// ownershipWalk reads one model through GetElementProperties and collects, by key, every
// ownership derivation an element does not hold.
type ownershipWalk struct {
	t    *testing.T
	r    *elementPropertiesReader
	seen map[string]bool
	// violations maps a violation's key to the first element that showed it.
	violations map[string]string
}

// refs reads one element-valued property; ok is false where the metaclass does not carry it.
func (w *ownershipWalk) refs(id, property string) (refs []*pb.ElementRef, ok bool) {
	w.t.Helper()
	resp, err := w.r.srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
		ModelHash: w.r.hash, ElementId: id, Lookup: pb.LookupKind_LOOKUP_KIND_ELEMENT_ID, Properties: []string{property}, IncludeImplied: w.r.implied})
	if err != nil {
		w.t.Fatalf("GetElementProperties(%s, %s): %v", id, property, err)
	}
	if resp.Error != "" || len(resp.Properties) != 1 || resp.Properties[0].Unsupported != "" {
		return nil, false
	}
	for _, value := range resp.Properties[0].Values {
		if element := value.GetElement(); element != nil {
			refs = append(refs, element)
		}
	}
	return refs, true
}

// refIDs spells a set of elements for comparison, whatever order they were answered in.
func refIDs(refs []*pb.ElementRef) string {
	out := make([]string, len(refs))
	for i, ref := range refs {
		out[i] = ref.Id
	}
	sort.Strings(out)
	return strings.Join(out, ",")
}

func (w *ownershipWalk) violate(key string, ref *pb.ElementRef, format string, args ...any) {
	if _, dup := w.violations[key]; !dup {
		w.violations[key] = fmt.Sprintf("%s %s (%s): %s", ref.Metaclass, ref.QualifiedName, ref.Id, fmt.Sprintf(format, args...))
	}
}

// visit checks one element and then every element it owns, reached through its owned
// relationships rather than through child_ids, so no surface decides what is checked.
func (w *ownershipWalk) visit(ref *pb.ElementRef) {
	if w.seen[ref.Id] {
		return
	}
	w.seen[ref.Id] = true
	w.owner(ref)
	ownedRelationships, _ := w.refs(ref.Id, "ownedRelationship")
	var related [][]*pb.ElementRef
	var viaRelationships []*pb.ElementRef
	for _, relationship := range ownedRelationships {
		if back, _ := w.refs(relationship.Id, "owningRelatedElement"); refIDs(back) != ref.Id {
			w.violate("ownedRelationship.owningRelatedElement\t"+relationship.Metaclass, ref, "its owned %s answers owningRelatedElement %q", relationship.Metaclass, refIDs(back))
		}
		owned, _ := w.refs(relationship.Id, "ownedRelatedElement")
		for _, element := range owned {
			if back, _ := w.refs(element.Id, "owningRelationship"); refIDs(back) != relationship.Id {
				w.violate("ownedRelatedElement.owningRelationship\t"+element.Metaclass, relationship, "its owned %s answers owningRelationship %q", element.Metaclass, refIDs(back))
			}
		}
		related = append(related, owned)
		viaRelationships = append(viaRelationships, owned...)
	}
	ownedElements, _ := w.refs(ref.Id, "ownedElement")
	if refIDs(ownedElements) != refIDs(viaRelationships) {
		w.violate("ownedElement\t"+ref.Metaclass, ref, "ownedElement is %q, ownedRelationship.ownedRelatedElement %q", refIDs(ownedElements), refIDs(viaRelationships))
	}
	for _, element := range ownedElements {
		if back, _ := w.refs(element.Id, "owner"); refIDs(back) != ref.Id {
			w.violate("ownedElement.owner\t"+element.Metaclass, ref, "its owned %s answers owner %q", element.Metaclass, refIDs(back))
		}
	}
	if !w.r.implied {
		w.members(ref)
	}
	for i, relationship := range ownedRelationships {
		w.visit(relationship)
		for _, element := range related[i] {
			w.visit(element)
		}
	}
}

// owner holds KerML 8.3.2.1.2: owner = owningRelationship.owningRelatedElement.
func (w *ownershipWalk) owner(ref *pb.ElementRef) {
	owner, _ := w.refs(ref.Id, "owner")
	owning, _ := w.refs(ref.Id, "owningRelationship")
	var want []*pb.ElementRef
	for _, relationship := range owning {
		related, _ := w.refs(relationship.Id, "owningRelatedElement")
		want = append(want, related...)
	}
	switch {
	case refIDs(owner) == refIDs(want):
	case len(owning) == 0:
		w.violate(ownerWithoutOwningRelationship, ref, "owner is %q though it has no owningRelationship", refIDs(owner))
	default:
		w.violate("owner\t"+ref.Metaclass, ref, "owner is %q, owningRelationship.owningRelatedElement %q", refIDs(owner), refIDs(want))
	}
}

// symbolOf is the id of the Symbol a lookup reaches, empty when it reaches none.
func (w *ownershipWalk) symbolOf(id string, lookup pb.LookupKind) (*pb.SymbolInfo, string) {
	w.t.Helper()
	resp, err := w.r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: w.r.hash, SymbolId: id, Lookup: lookup})
	if err != nil {
		w.t.Fatalf("GetSymbol(%s): %v", id, err)
	}
	if resp.Error != "" || resp.Symbol == nil {
		return nil, ""
	}
	return resp.Symbol, resp.Symbol.Id
}

// members holds the Symbol API to the namespace's stated ownedMember: each named member has a
// Symbol, is a child of the namespace's Symbol and is what its own qualified name looks up.
func (w *ownershipWalk) members(ref *pb.ElementRef) {
	members, ok := w.refs(ref.Id, "ownedMember")
	if !ok || len(members) == 0 {
		return
	}
	namespace, _ := w.symbolOf(ref.Id, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID)
	if namespace == nil {
		w.violate("symbol\t"+ref.QualifiedName, ref, "a namespace with owned members has no Symbol")
		return
	}
	for _, member := range members {
		if member.QualifiedName == "" {
			continue
		}
		_, id := w.symbolOf(member.Id, pb.LookupKind_LOOKUP_KIND_ELEMENT_ID)
		if id == "" {
			w.violate("symbol\t"+member.QualifiedName, member, "an owned member has no Symbol")
			continue
		}
		if !slices.Contains(namespace.ChildIds, id) {
			w.violate("child_ids\t"+member.QualifiedName, member, "ownedMember of %s, absent from its child_ids %v", ref.QualifiedName, namespace.ChildIds)
		}
		if _, found := w.symbolOf(member.QualifiedName, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME); found != id {
			w.violate("lookup\t"+member.QualifiedName, member, "its qualified name looks up %q", found)
		}
	}
}

// ownerWithoutOwningRelationship keys an owner answered for an element no relationship owns.
const ownerWithoutOwningRelationship = "owner without owningRelationship"

// knownOwnershipGaps are the violations the tree has, each with the issue that tracks it. The
// list is exact: a fix removes its entries, and nothing is added without an issue to name.
var knownOwnershipGaps = map[string]string{
	// A relationship its element owns directly answers that element, where the derivation gives none.
	ownerWithoutOwningRelationship: "#2929",
}

func init() {
	// A flow's payload is no child of its Symbol, and the names of a flow's payload and ends,
	// and of what its ends reference, look up the library features they redefine or nothing.
	for _, flow := range []string{"f", "g"} {
		for _, end := range []string{"source", "target"} {
			knownOwnershipGaps["lookup\tP::Vehicle::"+flow+"::"+end] = "#3042"
		}
		for _, feature := range []string{"source::fuelOut", "target::fuelIn"} {
			knownOwnershipGaps["child_ids\tP::Vehicle::"+flow+"::"+feature] = "#3042"
			knownOwnershipGaps["lookup\tP::Vehicle::"+flow+"::"+feature] = "#3042"
		}
	}
	// The same lookup on the features a transition implies; no issue of its own names it.
	for _, feature := range []string{"transitionLink", "transitionLinkSource"} {
		knownOwnershipGaps["lookup\tP::Drive::t::"+feature] = "#3042, the same lookup on a transition's implied features"
	}
	for _, flow := range []string{"f", "g", "h"} {
		knownOwnershipGaps["child_ids\tP::Vehicle::"+flow+"::payload"] = "#3042"
		knownOwnershipGaps["lookup\tP::Vehicle::"+flow+"::payload"] = "#3042"
	}
}

// Every element, the relationships and the implied ones included, holds the KerML ownership
// derivations, and every stated named member is reachable through the Symbol API.
func TestOwnershipDerivationsHoldOnEveryElement(t *testing.T) {
	t.Parallel()
	violations := map[string]string{}
	for _, mode := range []struct {
		implied bool
		reached int
	}{{false, 200}, {true, 600}} {
		r := parseForElementProperties(t, ownershipInvariantsModel)
		r.implied = mode.implied
		w := &ownershipWalk{t: t, r: r, seen: map[string]bool{}, violations: violations}
		w.visit(r.read("P").Element)
		if len(w.seen) < mode.reached {
			t.Errorf("implied %v: the walk reached %d elements, want the whole model (at least %d)", mode.implied, len(w.seen), mode.reached)
		}
		t.Logf("implied %v: %d elements", mode.implied, len(w.seen))
	}
	for _, key := range slices.Sorted(maps.Keys(violations)) {
		if _, known := knownOwnershipGaps[key]; !known {
			t.Errorf("%q: %s", key, violations[key])
		}
	}
	for _, key := range slices.Sorted(maps.Keys(knownOwnershipGaps)) {
		if _, still := violations[key]; !still {
			t.Errorf("%q no longer fails: remove it from knownOwnershipGaps (%s)", key, knownOwnershipGaps[key])
		}
	}
}
