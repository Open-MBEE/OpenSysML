package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// MembershipMetaclassesOf reads the owner once for all its members; each answer
// must be MembershipMetaclassOf's, for own and inherited members alike.
func TestMembershipMetaclassesOfAgreesPerMember(t *testing.T) {
	m, root := buildModelWithStdlib(t, `package P {
    part def Base { part c; attribute x : ScalarValues::Real; }
    part def D :> Base { part a; connect a to c; }
    action def Act { in p : ScalarValues::Real; out q : ScalarValues::Real; return r : ScalarValues::Real; }
    calc def Sum :> Act { in s : ScalarValues::Real; }
    state def Mode { entry; state off; state on; transition first off then on; }
    package Inner { part def Leaf; }
}`)
	kinds := make(map[string]bool)
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		for _, owner := range scope.Members() {
			of := m.MembershipMetaclassesOf(owner)
			for _, member := range m.Members(owner) {
				want := m.MembershipMetaclassOf(owner, member.Symbol)
				kinds[want] = true
				// Asked twice: the second answer is read from what the first kept.
				for range 2 {
					if got := of(member.Symbol); got != want {
						t.Errorf("%s member %s: %s, want %s", symbols.FQNOf(owner), symbols.FQNOf(member.Symbol), got, want)
					}
				}
			}
			if owner.Scope != nil {
				walk(owner.Scope)
			}
		}
	}
	walk(root)
	for _, want := range []string{"OwningMembership", "FeatureMembership", "ReturnParameterMembership"} {
		if !kinds[want] {
			t.Errorf("the fixture has no %s, so the comparison does not cover it", want)
		}
	}
}
