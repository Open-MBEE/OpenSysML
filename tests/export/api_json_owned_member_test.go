package export_test

import (
	"slices"
	"testing"
)

// The element form answers Namespace::ownedMember as the reader does (KerML 8.3.2.4.5): the owned member
// element of every owning membership, also where the graph states only some of them as owned members.
func TestAPIJSONOwnedMemberListsEveryOwningMembership(t *testing.T) {
	t.Parallel()
	elements := apiJSONOf(t, `package P {
	part def V;
	alias W for V;
	attribute x[1] = 3;
	attribute y = 3;
	action def A {
		attribute w;
		action cond if true { action x; }
		action set[1] assign w := 1;
		action loop[1] while true { action x; }
		action each[1] for i in (1, 2) { action x; }
	}
	state def S {
		state s1;
		transition first s1 accept after 1 then s1;
	}
}`)
	stated := map[string][]string{
		"P__x":       {"P__x_pmultiplicity"},
		"P__A__cond": {"P__A__cond___400___400"},
		"P__A__set":  {"P__A__set_pmultiplicity"},
		"P__A__loop": {"P__A__loop_pmultiplicity"},
		"P__A__each": {"P__A__each_pmultiplicity"},
	}
	for id, element := range elements {
		memberships, ok := element["ownedMembership"]
		if !ok {
			continue
		}
		var want []string
		for _, membership := range refIDs(memberships) {
			if owned, ok := elements[membership]["ownedMemberElement"]; ok {
				want = append(want, refIDs([]any{owned})...)
			}
		}
		if got := refIDs(element["ownedMember"]); !slices.Equal(got, want) {
			t.Errorf("%s: ownedMember = %v, want %v, the owned members of its ownedMembership", id, got, want)
		}
		if graph, ok := stated[id]; ok {
			values, _ := element["sysx:mappingValues"].(map[string]any)
			if got := refIDs(values["ownedMember"]); !slices.Equal(got, graph) {
				t.Errorf("%s: mapping value ownedMember = %v, want the graph's %v", id, got, graph)
			}
			delete(stated, id)
		}
	}
	for id := range stated {
		t.Errorf("no element %s with an ownedMembership", id)
	}
	if got, want := refIDs(elements["P"]["ownedMember"]), []string{"P__V", "P__x", "P__y", "P__A", "P__S"}; !slices.Equal(got, want) {
		t.Errorf("P: ownedMember = %v, want %v without the alias", got, want)
	}
}
