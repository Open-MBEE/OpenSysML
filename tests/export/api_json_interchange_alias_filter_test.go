package export_test

import (
	"strings"
	"testing"
)

// An alias reads back from a graph that records no spelling: it is named by the name it gives its
// member, as the encoder names it, so the reference after `for` is checked from the alias.
func TestAliasReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ model, want string }{
		"named": {`package R {
    part def Rover;
    part scout : Rover;
    alias scout2 for scout;
}
`, "alias scout2 for scout;"},
		"short name only": {`package R {
    part def Rover;
    part scout : Rover;
    alias <s2> for scout;
}
`, "alias <s2> for scout;"},
		"after an unnamed member": {`package R {
    part def Rover;
    part : Rover;
    part scout : Rover;
    alias scout2 for scout;
    alias Vehicle for Rover;
}
`, "alias Vehicle for Rover;"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if back := interchangeRoundTrip(t, tc.model); !strings.Contains(back, tc.want) {
				t.Errorf("the notation read back lacks %q\n%s", tc.want, back)
			}
		})
	}
}

// A `filter` member reads back from a graph that records no spelling, under either id form: it is
// an element of the tree, and a view's condition is written once, by that member, and not again
// from the view's derived viewCondition.
func TestFilterMembersReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	back := interchangeRoundTrip(t, `package V {
    private import Views::*;
    part def P;
    view def GV;
    view v : GV {
        filter @SysML::UseCaseUsage;
        expose P;
    }
    view w : GV {
        filter @SysML::PartUsage and @SysML::UseCaseUsage;
        expose P;
    }
    package Q {
        private import V::*;
        filter @SysML::PartDefinition;
    }
    package F {
        private import V::*[@SysML::PartDefinition];
    }
}
`)
	for _, want := range []string{
		"filter @SysML::UseCaseUsage;",
		"filter @SysML::PartUsage and @SysML::UseCaseUsage;",
		"filter @SysML::PartDefinition;",
		"private import V::*[@SysML::PartDefinition];",
	} {
		if !strings.Contains(back, want) {
			t.Errorf("the notation read back lacks %q\n%s", want, back)
		}
	}
}
