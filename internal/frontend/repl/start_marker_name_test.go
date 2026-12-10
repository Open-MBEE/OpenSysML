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

// A subtype repeating the start marker its general has starts at the same member, so the name
// reads that member through every marker.
func TestMetadataOfARepeatedStartMarkerNameReadsTheMember(t *testing.T) {
	s := NewSession()
	submitModel(t, s, `
package P {
    action def Mid { first start; }
    action def D :> Mid { first start; }
    action def E :> D { first start; }
}
package R {
    action def Base { action a; }
    action def Mid :> Base { first a; }
    action def Mid2 :> Mid { first a; }
    action def E :> Mid2 { action c; }
    action def F :> Mid2 { action b :>> a; }
}
`)
	wantMetadataElements(t, s, [][2]string{
		{"P::Mid::start", "Element: Actions::Action::start (actionUsage)"},
		{"P::D::start", "Element: Actions::Action::start (actionUsage)"},
		{"P::E::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::Mid2::a", "Element: R::Base::a (actionUsage)"},
		{"R::E::a", "Element: R::Base::a (actionUsage)"},
		{"R::F::b", "Element: R::F::b (actionUsage)"},
		{"R::F::a", "error: unresolved reference: R::F::a"},
	})
}

// A namespace importing or aliasing the name a start marker bears has the member the marker
// starts at under that name.
func TestMetadataOfAnImportedStartMarkerNameReadsTheMember(t *testing.T) {
	s := NewSession()
	submitModel(t, s, `
package R {
    action def Base { action a; }
    action def Mid :> Base { first a; }
    action def MidS { first start; }
    package Q { public import Mid::a; }
    package QS { public import MidS::start; }
    package QA { public import MidS::*; }
    alias e for Mid::a;
    alias ent for MidS::start;
}
`)
	wantMetadataElements(t, s, [][2]string{
		{"R::Q::a", "Element: R::Base::a (actionUsage)"},
		{"R::QS::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::QA::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::e", "Element: R::Base::a (actionUsage), which R::e is an alias for"},
		{"R::ent", "Element: Actions::Action::start (actionUsage), which R::ent is an alias for"},
	})
}

// A marker repeated down a chain of subtypes or in a usage's body, and a name re-exported by
// further imports, read the member the first marker starts at.
func TestMetadataOfAStartMarkerNameRepeatedOrReexportedReadsTheMember(t *testing.T) {
	s := NewSession()
	submitModel(t, s, `
package R {
    action def Base { action a; } action def Mid :> Base { first a; } action def Mid2 :> Mid { first a; }
    action def Mid3 :> Mid2 { first a; } action def Mid4 :> Mid3 { action c; }
    action def MS { first start; } action def MS2 :> MS { first start; } action def MS3 :> MS2 { first start; }
    action u : Mid { first a; } action us : MS { first start; } action u2 : Mid2 { first a; }
    package Q { public import Mid::a; public import MS::start; }
    package Q2 { public import Q::a; public import Q::start; }
    package Q3 { public import Q2::*; }
    package QU { public import u::a; public import us::start; }
    package QM { public import Mid3::a; public import MS3::start; }
}
`)
	wantMetadataElements(t, s, [][2]string{
		{"R::Mid3::a", "Element: R::Base::a (actionUsage)"},
		{"R::Mid4::a", "Element: R::Base::a (actionUsage)"},
		{"R::u::a", "Element: R::Base::a (actionUsage)"},
		{"R::u2::a", "Element: R::Base::a (actionUsage)"},
		{"R::Q::a", "Element: R::Base::a (actionUsage)"},
		{"R::Q2::a", "Element: R::Base::a (actionUsage)"},
		{"R::Q3::a", "Element: R::Base::a (actionUsage)"},
		{"R::QU::a", "Element: R::Base::a (actionUsage)"},
		{"R::QM::a", "Element: R::Base::a (actionUsage)"},
		{"R::MS2::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::MS3::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::us::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::Q::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::Q2::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::Q3::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::QU::start", "Element: Actions::Action::start (actionUsage)"},
		{"R::QM::start", "Element: Actions::Action::start (actionUsage)"},
	})
}

func wantMetadataElements(t *testing.T, s *Session, cases [][2]string) {
	t.Helper()
	for _, c := range cases {
		if got := metadataLines(t, s, c[0]); len(got) == 0 || got[0] != c[1] {
			t.Errorf("%%metadata %s:\n%s\nwant first line %q", c[0], strings.Join(got, "\n"), c[1])
		}
	}
}

// The name of a start marker whose started member the type redefined away reads the member
// another general of the type contributes under that name, as with no marker there.
func TestMetadataOfAMaskedStartMarkerNameReadsTheOtherGeneralsMember(t *testing.T) {
	s := NewSession()
	submitModel(t, s, `
package P {
    action def Base { action a; }
    action def Mid :> Base { first a; }
    action def Other { action a; }
    action def Plain :> Base, Other { action b :>> Base::a; }
    action def D1 :> Mid, Other { action b :>> Base::a; }
    action def D2 :> Other, Mid { action b :>> Base::a; }
    action def D3 :> Base, Other { first a; action b :>> Base::a; }
    action def D4 :> Mid { action b :>> Base::a; }
    action def I1 :> D4, Other { }
    action def I2 :> Other, D4 { }
    action def MidS { first start; }
    action def OtherS { action start; }
    action def PlainS :> OtherS { action s :>> Actions::Action::start; }
    action def DS :> MidS, OtherS { action s :>> Actions::Action::start; }
}
`)
	wantMetadataElements(t, s, [][2]string{
		{"P::Plain::a", "Element: P::Other::a (actionUsage)"},
		{"P::D1::a", "Element: P::Other::a (actionUsage)"},
		{"P::D2::a", "Element: P::Other::a (actionUsage)"},
		{"P::D3::a", "Element: P::Other::a (actionUsage)"},
		{"P::D4::a", "error: unresolved reference: P::D4::a"},
		{"P::I1::a", "Element: P::Other::a (actionUsage)"},
		{"P::I2::a", "Element: P::Other::a (actionUsage)"},
		{"P::PlainS::start", "Element: P::OtherS::start (actionUsage)"},
		{"P::DS::start", "Element: P::OtherS::start (actionUsage)"},
	})
}
