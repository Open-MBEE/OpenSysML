package model_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// importCycleShape is a model whose imports form cycles, as packages, with the unresolved
// references it has: the line each is written on and the name.
type importCycleShape struct {
	name     string
	packages []string
	// anyOrder holds where the answer does not depend on the order the packages are written in.
	anyOrder   bool
	unresolved []string
}

// importCycleShapes are cycles of imports mixing `all`, recursive, filtered and membership imports
// with names declared twice, each with the answer KerML 8.3.2.4.5 and 8.3.2.4.6 give it.
var importCycleShapes = []importCycleShape{
	{
		// A's `filter` member keeps X out of what A imports; B brings X all the same, on a route of its own.
		name: "package reached under a filter member and without one",
		packages: []string{
			"package M { metadata def Safety; }",
			"package C { part def X; }",
			"package A { public import C::*; filter @M::Safety; }",
			"package B { public import C::*; }",
			"package U { public import A::*; public import B::*; part u : X; }",
			"package V { private import U::*; part v : X; }",
		},
		anyOrder: true,
	},
	{
		// F's `filter` member keeps Dropped out of what F imports, and so out of A; A's private import
		// brings B and V nothing of F, and C::Dropped reaches V through the cycle all the same.
		name: "filter member behind a private import of a cycle member",
		packages: []string{
			"package M { metadata def Safety; }",
			"package C { #M::Safety part def Kept; part def Dropped; }",
			"package D { part def Other; }",
			"package F { public import D::*; filter @M::Safety; #M::Safety part def Own; }",
			"package A { public import B::*; private import F::*; part a : Own; part a2 : Other; }",
			"package B { public import A::*; public import C::*; part b : Own; }",
			"package V { private import A::*; part v : Dropped; part v2 : Kept; part v3 : Own; }",
		},
		anyOrder: true,
		unresolved: []string{
			"part a2 : Other; -> Other",
			"part b : Own; -> Own",
			"part v3 : Own; -> Own",
		},
	},
	{
		// N3::A and N4::A both resolve: N3 reads N0, whose `import all` reads N2, whose `import all` takes N4's
		// private A (8.3.2.4.5 visibleMemberships with includeAll), and N4 takes A back through N1.
		name: "private member taken by import all through the cycle",
		packages: []string{
			"package N0 { public import all N2::*; }",
			"package O0 { private import N0::*; part s_B : B; }",
			"package N1 { public import N3::A; public import N4::A; }",
			"package N2 { private import all N4::*; }",
			"package N3 { public import N0::*; }",
			"package N4 { private attribute def A; public import N1::*; }",
		},
		anyOrder: true,
		unresolved: []string{
			"part s_B : B; -> B",
		},
	},
	{
		// N3 declares B, which hides the B its imports bring round the cycle (7.2.5.4), so O3 reads N3::B.
		// Each filter names a member that does not exist, which is reported; such an import brings its members.
		name: "filtered and recursive imports with a hidden name",
		packages: []string{
			"package N0 { private import N1::*; public import N3::*[@N3::M3]; }",
			"package N1 { public part B; public import all N4::**; }",
			"package O1 { private import N1::*; part s_A : A; }",
			"package N3 { part B; public import all N4::*[@N4::M4]; }",
			"package O3 { private import N3::*; part s_B : B; }",
			"package N4 { public import N0::*; private import N1::*; public import all N3::*[@N3::M3]; }",
		},
		anyOrder: true,
		unresolved: []string{
			"part s_A : A; -> A",
			"public import N3::*[@N3::M3]; -> N3::M3",
			"public import all N3::*[@N3::M3]; -> N3::M3",
			"public import all N4::*[@N4::M4]; -> N4::M4",
		},
	},
	{
		// N0 declares B, which hides the B that N1 brings it (7.2.5.4), so O0 reads N0::B. Whether C is hidden in
		// O1 depends on whether a namespace in the cycle that hides a name passes it on, which the operations
		// leave open: the answer in this order is kept.
		name: "hiding inside the cycle, recursive imports",
		packages: []string{
			"package N0 { part def B; attribute def C; public import N1::*; }",
			"package O0 { private import N0::*; part s_B : B; }",
			"package N1 { part def B; public import N2::*; private import N3::**; }",
			"package O1 { private import N1::*; part s_C : C; }",
			"package N2 { public part def C; public import all N4::*[@N4::M4]; }",
			"package N3 { public import N2::**; public import N4::**; }",
			"package N4 { public attribute def C; package Inner { part def C; } private import N0::*; private import N3::*; }",
		},
		anyOrder: false,
		unresolved: []string{
			"public import all N4::*[@N4::M4]; -> N4::M4",
		},
	},
	{
		// N1 and N2 each declare A, which hides the A their imports bring back round the cycle (7.2.5.4):
		// O2 reads N2::A, N4 is brought both and has neither as a member, and N0 reads the N1::A it imports.
		name: "two definitions of one name hidden around the cycle",
		packages: []string{
			"package N0 { private import N1::*[@N1::M1]; public import all N4::*; part q_A : A; }",
			"package N1 { part def A; public import N2::**; public import N4::*[@N4::M4]; }",
			"package N2 { part def A; public import N0::*; }",
			"package O2 { private import N2::*; part s_A : A; }",
			"package N3 { public import N1::*; }",
			"package N4 { public import N1::*; public import N2::*; private import all N3::*[@N3::M3]; }",
		},
		anyOrder: true,
		unresolved: []string{
			"private import N1::*[@N1::M1]; -> N1::M1",
			"private import all N3::*[@N3::M3]; -> N3::M3",
			"public import N4::*[@N4::M4]; -> N4::M4",
		},
	},
	{
		// N4 declares C, which hides the N0::C that N2 brings it (7.2.5.4), so N1 and O4 read N4::C.
		name: "hiding inside the cycle, filtered imports",
		packages: []string{
			"package N0 { part def C; }",
			"package N1 { private import N4::*[@N4::M4]; part q_C : C; }",
			"package N2 { public import N0::*; public import N4::*; }",
			"package N4 { part def C; public import N1::*[@N1::M1]; public import N2::*[@N2::M2]; }",
			"package O4 { private import N4::*; part s_C : C; }",
		},
		anyOrder: true,
		unresolved: []string{
			"private import N4::*[@N4::M4]; -> N4::M4",
			"public import N1::*[@N1::M1]; -> N1::M1",
			"public import N2::*[@N2::M2]; -> N2::M2",
		},
	},
	{
		// N2 declares A, which hides the A its import brings round the cycle (7.2.5.4), so O2 reads N2::A.
		name: "hiding inside the cycle, import all",
		packages: []string{
			"package N0 { public part def A; private import N2::**; }",
			"package O0 { private import N0::*; part s_C : C; }",
			"package N1 { public import N0::*[@N0::M0]; public import N2::*; part q_B : B; }",
			"package N2 { part def A; part B; public import N3::**; }",
			"package O2 { private import N2::*; part s_A : A; }",
			"package N3 { public import all N1::**; }",
		},
		anyOrder: true,
		unresolved: []string{
			"part s_C : C; -> C",
			"public import N0::*[@N0::M0]; -> N0::M0",
		},
	},
	{
		// A hides the E that X, Y and, through B, Z bring it (7.2.5.4), so A brings B no E and B reads Z::E.
		name: "what one cycle member hides decides what the next brings",
		packages: []string{
			"package X { part def E; }",
			"package Y { part def E; }",
			"package Z { part def E; part def F; }",
			"package A { public import B::*; public import X::*; public import Y::*; }",
			"package B { public import A::*; public import Z::*; }",
			"package UA { private import A::*; part a : E; part f : F; }",
			"package UB { private import B::*; part b : E; part g : F; }",
		},
		anyOrder:   true,
		unresolved: []string{"part a : E; -> E"},
	},
	{
		// A hides E only while B brings Y's, and B only while A brings X's: no reading has
		// both or neither, so the cycle cannot agree and E is hidden in each.
		name: "a cycle whose members each hide a name only while the other does not",
		packages: []string{
			"package X { part def E; }",
			"package Y { part def E; }",
			"package A { public import X::*; public import B::*; }",
			"package B { public import Y::*; public import A::*; }",
			"package UA { private import A::*; part a : E; }",
			"package UB { private import B::*; part b : E; }",
		},
		anyOrder:   true,
		unresolved: []string{"part a : E; -> E", "part b : E; -> E"},
	},
	{
		// B and C hide E whatever A does, so A brings W's alone. F is hidden in B only
		// while A and C bring W's, and in them only while B brings X's: hidden in each.
		name: "a cycle that cannot agree on one name and does on another",
		packages: []string{
			"package B { public import A::*; public import X::*; public import Y::*; public import C::*; }",
			"package UA { private import A::*; part ea : E; part fa : F; }",
			"package Y { part def E; }",
			"package X { part def E; part def F; }",
			"package A { public import W::*; public import B::*; }",
			"package C { public import A::*; public import W::*; public import Y::*; }",
			"package W { part def F; part def E; }",
			"package UC { private import C::*; part ec : E; part fc : F; }",
			"package UB { private import B::*; part eb : E; part fb : F; }",
		},
		anyOrder: true,
		unresolved: []string{
			"part eb : E; -> E", "part ec : E; -> E",
			"part fa : F; -> F", "part fb : F; -> F", "part fc : F; -> F",
		},
	},
	{
		// A hides F between X and Y, C between X and Z, so B, importing C alone, has none.
		// B and C own an E, and A hides the E it reads from Y, B and X.
		name: "members of a cycle that each hide what the next would bring on",
		packages: []string{
			"package X { part def E; part def F; }",
			"package B { public import C::*; part def E; }",
			"package C { public import A::*; public import Z::*; public import X::*; part def E; }",
			"package Y { part def F; part def E; }",
			"package Z { part def E; part def F; }",
			"package UA { private import A::*; part ea : E; part fa : F; }",
			"package A { public import Y::*; public import B::*; public import X::*; }",
			"package UB { private import B::*; part eb : E; part fb : F; }",
			"package UC { private import C::*; part ec : E; part fc : F; }",
		},
		anyOrder:   true,
		unresolved: []string{"part ea : E; -> E", "part fa : F; -> F", "part fb : F; -> F", "part fc : F; -> F"},
	},
	{
		// B hides F between X and Y, so A and C read Y's alone; C hides E between A's and Y's.
		name: "a name hidden in one member of a cycle is brought to the others once",
		packages: []string{
			"package B { public import X::*; public import Y::*; public import C::*; part def E; }",
			"package X { part def F; part def E; }",
			"package C { public import A::*; public import Y::*; }",
			"package Y { part def F; part def E; }",
			"package UA { private import A::*; part ea : E; part fa : F; }",
			"package UC { private import C::*; part ec : E; part fc : F; }",
			"package A { public import Y::*; public import B::*; part def E; }",
			"package UB { private import B::*; part eb : E; part fb : F; }",
		},
		anyOrder:   true,
		unresolved: []string{"part ec : E; -> E", "part fb : F; -> F"},
	},
}

// unresolvedIn analyses the packages as one document and lists its unresolved references.
func unresolvedIn(packages []string) []string {
	src := strings.Join(packages, "\n")
	ws := model.NewWorkspace()
	ws.Open("cycle.sysml", []byte(src), 1)
	var out []string
	for _, d := range ws.Diagnostics("cycle.sysml") {
		name, found := strings.CutPrefix(d.Message, "unresolved reference: ")
		if !found {
			continue
		}
		name, _, _ = strings.Cut(name, " ")
		// The member the reference is written in runs from the `{` or `;` before it to the next `;`.
		at := strings.LastIndexAny(src[:d.Span.Offset], "{;") + 2
		out = append(out, fmt.Sprintf("%s -> %s", src[at:d.Span.Offset+strings.Index(src[d.Span.Offset:], ";")+1], name))
	}
	slices.Sort(out)
	return out
}

// A cycle of imports resolves as the operations read it, and where they settle the answer it is
// the same in whatever order the packages are written.
func TestImportCycleShapesResolveAsTheOperationsReadThem(t *testing.T) {
	for _, shape := range importCycleShapes {
		t.Run(shape.name, func(t *testing.T) {
			orders := [][]string{shape.packages}
			if shape.anyOrder {
				for i := 1; i < len(shape.packages); i++ {
					orders = append(orders, append(slices.Clone(shape.packages[i:]), shape.packages[:i]...))
				}
				reversed := slices.Clone(shape.packages)
				slices.Reverse(reversed)
				orders = append(orders, reversed)
			}
			for _, order := range orders {
				if got := unresolvedIn(order); !slices.Equal(got, shape.unresolved) {
					t.Errorf("packages in the order %s\nunresolved: %q\nwant:       %q", strings.Join(order, "\n"), got, shape.unresolved)
				}
			}
		})
	}
}

// Two members one recursive import brings under a name hide each other (KerML 7.2.5.4) unless their
// metaclasses tell them apart (8.3.2.4.3 isDistinguishableFrom); the name then reads the first (8.3.2.4.5).
func TestRecursiveImportOfANameAboveItselfHidesItByMetaclass(t *testing.T) {
	for top, want := range map[string][]string{
		"attribute def C;": nil,
		"part def C;":      {"part p : N3::C; -> N3::C"},
	} {
		got := unresolvedIn([]string{
			"package N4 { " + top + " package Inner { part def C; } }",
			"package N3 { public import N4::**; }",
			"package P { part p : N3::C; }",
		})
		if !slices.Equal(got, want) {
			t.Errorf("%s above a part def of the name: unresolved %q, want %q", top, got, want)
		}
	}
}
