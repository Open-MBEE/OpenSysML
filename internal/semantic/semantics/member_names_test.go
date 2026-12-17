package semantics

import (
	"slices"
	"testing"
)

// MemberNames lists the names a lookup may answer for a type: its own and its generals',
// short names included, a name it no longer inherits among them, each once and its own first.
func TestMemberNamesListsOwnAndInheritedNames(t *testing.T) {
	m, root := buildModel(t, `part def Vessel {
			attribute <cap> capacity;
			attribute level;
		}
		part def Tank :> Vessel {
			attribute limit :>> level;
			attribute :>> capacity;
		}
		part def Gauge {
			attribute :>> Vessel::capacity;
		}
		calc def Unary { in v; }
		calc def Sq :> Unary { in :>> v; }`)
	tank := sym(t, root, "Tank")
	names := m.MemberNames(tank)
	if len(names) == 0 || names[0] != "limit" {
		t.Fatalf("Tank's names are %v, want its own limit first", names)
	}
	for _, name := range []string{"capacity", "cap", "level"} {
		if n := len(names) - len(slices.DeleteFunc(slices.Clone(names), func(s string) bool { return s == name })); n != 1 {
			t.Errorf("Tank's names hold %q %d times: %v", name, n, names)
		}
	}
	// level is redefined under another name: a candidate, and no member.
	if _, ok := m.LookupMember(tank, "level"); ok {
		t.Error("Tank has a member under the name it redefined away")
	}
	// A parameter that declares no name is asked for under the name of the one it redefines.
	sq := sym(t, root, "Sq")
	if names := m.MemberNames(sq); !slices.Contains(names, "v") {
		t.Errorf("Sq's names are %v, want v", names)
	}
	// A member naming itself after a feature of a type its owner does not specialize
	// answers to that feature's short name, which the owner's scope does not register.
	gauge := sym(t, root, "Gauge")
	if member, ok := m.LookupMember(gauge, "cap"); !ok || member.OwnerScope != gauge.Scope {
		t.Fatalf("Gauge has %v under the short name its member takes", member)
	}
	if names := m.MemberNames(gauge); !slices.Contains(names, "cap") || !slices.Contains(names, "capacity") {
		t.Errorf("Gauge's names are %v, want capacity and cap", names)
	}
	if m.MemberNames(nil) != nil {
		t.Error("no element has names")
	}
}
