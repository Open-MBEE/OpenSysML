package passes

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The member read from `new T()` is one of T's own: an unknown name is unresolved, and so is an end
// that one of T's ends redefines, which a usage typed by T still answers to. Rows are the pilot's verdicts.
func TestMemberOfAConstructedInstanceResolvesInItsType(t *testing.T) {
	for _, c := range []struct{ expr, unresolved string }{
		{"new If1().source", "source"},
		{"new If1().target", "target"},
		{"new Al1().source", "source"},
		{"new Al1().target", "target"},
		{"new Cn1().source", "source"},
		{"new Cn1().target", "target"},
		{"new If2().source", "source"},
		{"new If3().source", "source"},
		{"new Cn2().source", "source"},
		{"(new If1()).source", "source"},
		{"new Cn1().zzNoMember", "zzNoMember"},
		{"new P1().zz", "zz"},
		{"new If1().p1.zz", "zz"},
		{"new If1().p1", ""},
		{"new Al1().a1", ""},
		{"new Cn1().e1", ""},
		{"new If2().p1", ""},
		{"new Cn2().e1", ""},
		{"new P1().pt", ""},
		{"new P1().ifq.source", ""},
		{"new P1().ifq.p1", ""},
		{"if1.source", ""},
		{"al1.source", ""},
		{"if1.p1", ""},
	} {
		t.Run(c.expr, func(t *testing.T) {
			src := `package Probe {
	part def P2;
	port def Pt;
	part def P1 { port pt : Pt; interface ifq : If1 connect pt to pt; part aa : P2; part bb : P2; allocation alq : Al1 allocate aa to bb; }
	connection def Cn1 { end e1 : P2; end e2 : P2; }
	interface def If1 { end p1 : Pt; end p2 : Pt; }
	allocation def Al1 { end a1 : P2; end a2 : P2; }
	interface def If2 :> If1;
	interface def If3 :> If1 { end :>> p1; end :>> p2; }
	connection def Cn2 :> Cn1;
	part p1 : P1;
	part p2 : P2;
	part p3 : P2;
	connection cn1 : Cn1 connect p2 to p3;
	interface if1 : If1 connect p1.pt to p1.pt;
	allocation al1 : Al1 allocate p2 to p3;
	ref result = ` + c.expr + `;
}
`
			root := parser.New(source.New("<t>", []byte(src))).ParseFile()
			idx := newTestIndex()
			idx.AddDocument("<t>", root)
			var got []string
			for _, d := range Analyze("<t>", root, nil, idx) {
				got = append(got, d.Source+": "+d.Message)
			}
			want := []string(nil)
			if c.unresolved != "" {
				want = []string{"name-resolution: unresolved member: " + c.unresolved}
			}
			if len(got) != len(want) || len(got) == 1 && got[0] != want[0] {
				t.Fatalf("diagnostics %q, want %q", got, want)
			}
		})
	}
}

// A model's `connection def Interface` in a package `Interfaces` is no library interface, so its
// declared ends hide `source` and `target` of a usage typed by it, as the pilot's do.
func TestLibraryNamesakeConnectionHidesItsReplacedEnds(t *testing.T) {
	for _, c := range []struct{ member, unresolved string }{
		{"source", "source"},
		{"target", "target"},
		{"e1", ""},
	} {
		t.Run(c.member, func(t *testing.T) {
			src := `package Interfaces {
	part def Pd;
	connection def Interface {
		end part e1 : Pd;
		end part e2 : Pd;
	}
	part w { part p1 : Pd; part p2 : Pd; }
	connection i1 : Interface connect w.p1 to w.p2;
	ref read = i1.` + c.member + `;
}
`
			var got []string
			for _, d := range libraryDiags(t, src) {
				if d.Code == "unresolved" {
					got = append(got, d.Message)
				}
			}
			if want := "unresolved member: " + c.unresolved; c.unresolved == "" && len(got) != 0 ||
				c.unresolved != "" && !slices.Equal(got, []string{want}) {
				t.Errorf("unresolved = %v, want %q", got, c.unresolved)
			}
		})
	}
}
