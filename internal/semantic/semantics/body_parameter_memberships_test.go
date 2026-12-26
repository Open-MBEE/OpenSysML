package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// An action written as a loop or conditional owns the action its body or a branch is written as
// through one ParameterMembership (SysML.xtext ActionBodyParameterMember), beside the memberships
// of its tests, variable and sequence, in a document and an index record alike.
func TestBodyWrittenAsAnActionIsOwnedThroughOneMembership(t *testing.T) {
	const src = `package P {
		action def A {
			attribute ended : ScalarValues::Boolean;
			action choose if ended action yes { action t; } else action no { action u; }
			action block if ended { action t; } else { action u; }
			action iterate loop action cycle { action t; } until ended;
			action w while not ended action wb { action t; }
			action each for x in (1, 2) action fb { action t; }
		}
	}`
	fixtures := reflectiveFixtures(t, "body-parameter-memberships.sysml", source.KindSysML, src)
	for path, want := range map[string]int{
		"P::A::choose":  3, // condition, then, else
		"P::A::block":   3,
		"P::A::iterate": 3, // the test left unstated, body, until
		"P::A::w":       2, // test, body
		"P::A::each":    3, // variable, sequence, body
	} {
		document := fixtures[0]
		if got := len(document.model.OwnedMemberships(nestedSym(t, document.root, path))); got != want {
			t.Errorf("%s owns %d memberships, want %d", path, got, want)
		}
	}
	for _, fixture := range fixtures {
		for _, path := range []string{"P::A::choose", "P::A::block", "P::A::iterate", "P::A::w", "P::A::each"} {
			owned := make(map[*symbols.Symbol]int)
			for _, membership := range fixture.model.OwnedMemberships(nestedSym(t, fixture.root, path)) {
				if membership.Implicit != nil && membership.Implicit.Member != nil {
					owned[membership.Implicit.Member]++
				}
			}
			for member, count := range owned {
				if count != 1 {
					t.Errorf("%s owns %q through %d memberships, want 1", path, member.Name, count)
				}
			}
		}
		for _, path := range []string{"P::A::choose::yes", "P::A::choose::no", "P::A::iterate::cycle", "P::A::w::wb", "P::A::each::fb"} {
			body := nestedSym(t, fixture.root, path)
			owning := 0
			for _, membership := range fixture.model.OwnedMemberships(body.OwnerScope.Owner()) {
				if membership.Implicit != nil && membership.Implicit.Member == body {
					owning++
				}
			}
			if owning != 1 {
				t.Errorf("%s is the member of %d memberships of its action, want 1", path, owning)
			}
		}
	}
}
