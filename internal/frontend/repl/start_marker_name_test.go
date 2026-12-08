package repl

import (
	"strings"
	"testing"
)

// A start marker bears the name of the member it starts at and is no member of that name:
// the name reads the member as the type asked has it, as without a marker.
func TestMetadataOfANameAStartMarkerBearsReadsTheMember(t *testing.T) {
	s := NewSession()
	submitModel(t, s, `
package P {
    action def S { first start; action b; first b then done; }
}
package R {
    action def Base { action a; }
    action def Mid :> Base { first a; }
    action def D3 :> Mid { action c; }
    action def MidS { first start; }
    action def D :> Mid { action b :>> a; }
}
`)
	for _, c := range []struct{ target, want string }{
		{"P::S::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::Mid::a", "Element: R::Base::a (actionUsage)"},
		{"R::D3::a", "Element: R::Base::a (actionUsage)"},
		{"R::MidS::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::D::b", "Element: R::D::b (actionUsage)"},
	} {
		if got := metadataLines(t, s, c.target); len(got) == 0 || got[0] != c.want {
			t.Errorf("%%metadata %s:\n%s\nwant first line %q", c.target, strings.Join(got, "\n"), c.want)
		}
	}
	// D redefines the member under another name, so it has none of the old name.
	if got := metadataLines(t, s, "R::D::a"); len(got) != 1 || got[0] != "error: unresolved reference: R::D::a" {
		t.Errorf("%%metadata R::D::a:\n%s\nwant an unresolved reference", strings.Join(got, "\n"))
	}
}
