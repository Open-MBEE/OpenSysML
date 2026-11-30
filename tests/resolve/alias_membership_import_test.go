package resolve_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A membership import of an alias imports the alias membership, whose name then
// reaches the aliased element's members (KerML 8.2.3.2, 8.2.3.5.2).
func TestMembershipImportOfAnAlias(t *testing.T) {
	aliasImportClean(t, "qualified-from-outside", `package R { package X { part def EX; } }
package P {
	private alias A for R::X;
	public import A;
}
package Q { part q : P::A::EX; }`)
	aliasImportClean(t, "import-after-the-use", `package Q { part q : P::A::EX; }
package R { package X { part def EX; } }
package P {
	public import A;
	private alias A for R::X;
}`)
	aliasImportClean(t, "through-a-namespace-import", `package R { package X { part def EX; } }
package P {
	private alias A for R::X;
	public import A;
}
package Q {
	private import P::*;
	part q : A::EX;
}`)
	aliasImportClean(t, "imported-onward", `package R { package X { part def EX; } }
package P {
	private alias A for R::X;
	public import A;
}
package P2 { public import P::A; }
package Q {
	private import P::A::*;
	part q : EX;
	part q2 : P2::A::EX;
}`)
	aliasImportClean(t, "alias-chain", `package R { package X { part def EX; } }
package P {
	private alias B for R::X;
	private alias A for B;
	public import A;
}
package Q { part q : P::A::EX; }`)
	aliasImportClean(t, "through-the-enclosing-package", `package Outer {
	package R { package X { part def EX; } }
	package P {
		private alias A for R::X;
		public import A;
	}
}
package Q { part q : Outer::P::A::EX; }`)
	t.Run("kerml", func(t *testing.T) {
		r, _, _ := resolvedDocNamed(t, "app.kerml", `package R { package X { class EX; } }
package P {
	private alias A for R::X;
	public import A;
}
package Q { feature q : P::A::EX; }`)
		for _, d := range r.Diagnostics {
			t.Errorf("unexpected diagnostic: %s", d.Message)
		}
	})
}

// The alias may name what a sibling import brings in, wherever that import stands:
// reading the alias while its own target resolves does not settle it as naming nothing.
func TestMembershipImportOfAnAliasOfASiblingImport(t *testing.T) {
	aliasImportClean(t, "namespace-import-first", `package R { package X { part def EX; } }
package P {
	private import R::*;
	private alias A for X;
	public import A;
	part p : A::EX;
}
package Q { part q : P::A::EX; }`)
	aliasImportClean(t, "membership-import-first", `package R { package X { part def EX; } }
package P {
	private import R::X;
	private alias A for X;
	public import A;
}
package Q { part q : P::A::EX; }`)
	aliasImportClean(t, "namespace-import-last", `package R { package X { part def EX; } }
package P {
	private alias A for X;
	public import A;
	private import R::*;
}
package Q { part q : P::A::EX; }`)
	aliasImportClean(t, "through-a-namespace-import", `package R { package X { part def EX; } }
package P {
	private import R::*;
	private alias A for X;
	public import A;
}
package Q {
	private import P::*;
	part q : A::EX;
}`)
}

// What the import does not make visible, and what the alias does not name, stay unresolved.
func TestMembershipImportOfAnAliasKeepsItsLimits(t *testing.T) {
	unresolved := func(name, src string, want ...string) {
		t.Run(name, func(t *testing.T) {
			r, _, _ := resolvedDoc(t, src)
			got := map[string]bool{}
			for _, d := range r.Diagnostics {
				got[d.Message] = true
			}
			for _, w := range want {
				found := false
				for m := range got {
					found = found || strings.HasPrefix(m, "unresolved reference: "+w)
				}
				if !found {
					t.Errorf("expected unresolved reference %s, got %v", w, got)
				}
			}
			if len(r.Diagnostics) != len(want) {
				t.Errorf("expected %d diagnostics, got %v", len(want), got)
			}
		})
	}
	unresolved("private-import", `package R { package X { part def EX; } }
package P {
	private alias A for R::X;
	private import A;
}
package Q { part q : P::A::EX; }`, "P::A::EX")
	unresolved("target-name-is-not-imported", `package R { package X { part def EX; } }
package P {
	private alias A for R::X;
	public import A;
}
package Q { part q : P::X::EX; }`, "P::X::EX")
	unresolved("missing-member", `package R { package X { part def EX; } }
package P {
	private import R::*;
	private alias A for X;
	public import A;
}
package Q { part q : P::A::Missing; }`, "P::A::Missing")
	unresolved("alias-naming-nothing", `package R { package X { part def EX; } }
package P {
	private import R::*;
	private alias A for Missing;
	public import A;
}
package Q { part q : P::A::EX; }`, "Missing", "A", "P::A::EX")
	unresolved("alias-cycle", `package P {
	private alias A for B;
	private alias B for A;
	public import A;
}
package Q { part q : P::A::EX; }`, "P::A::EX")
}

// A name an alias-led import and another import both bring in collides wherever
// the imports stand, as it does when the import names the namespace itself.
func TestAliasLedImportCollidesWithAnotherImport(t *testing.T) {
	collides := func(name, src string) {
		t.Run(name, func(t *testing.T) {
			r, _, _ := resolvedDoc(t, src)
			want := map[string]bool{"EX": false, "P::EX": false}
			for _, d := range r.Diagnostics {
				for w := range want {
					if strings.HasPrefix(d.Message, "unresolved reference: "+w) {
						want[w] = true
					}
				}
			}
			for w, found := range want {
				if !found {
					t.Errorf("expected %s to be hidden by the collision, got %v", w, r.Diagnostics)
				}
			}
		})
	}
	const lib = `package R { package X { part def EX; } }
package S { part def EX; }
`
	collides("alias-of-a-sibling-import-first", lib+`package P {
	private import R::*;
	private alias A for X;
	public import A::*;
	public import S::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	collides("alias-of-a-sibling-import-last", lib+`package P {
	public import S::*;
	private import R::*;
	private alias A for X;
	public import A::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	collides("alias-of-a-qualified-name", lib+`package P {
	private alias A for R::X;
	public import A::*;
	public import S::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	collides("use-before-the-imports", lib+`package Q { part q : P::EX; }
package P {
	part p : EX;
	private import R::*;
	private alias A for X;
	public import A::*;
	public import S::*;
}`)
}

// An alias that missed while the lookup of the name leading to it was under way
// is read afresh once that lookup ends: the reference through it is reported.
func TestAliasMissedUnderALookupIsReadAfresh(t *testing.T) {
	r, _, _ := resolvedDoc(t, `package Q { part def T :> T::A { alias A for S::m; } }`)
	want := map[string]bool{"T::A": false, "S::m": false}
	for _, d := range r.Diagnostics {
		for w := range want {
			if strings.HasPrefix(d.Message, "unresolved reference: "+w) {
				want[w] = true
			}
		}
	}
	for w, found := range want {
		if !found {
			t.Errorf("expected %s to be reported unresolved, got %v", w, r.Diagnostics)
		}
	}
}

// A reference through aliases that end at an unresolved name is reported in
// whatever order the aliases are declared: none names an element (KerML 8.2.3.2).
func TestAliasChainEndingAtNothingIsReported(t *testing.T) {
	const a, b, c = "alias A for B; ", "alias B for C; ", "alias C for S::m; "
	bodies := map[string]string{
		"2 forward":   "alias B for S::m; alias A for B; ",
		"2 reversed":  "alias A for B; alias B for S::m; ",
		"3 forward":   c + b + a,
		"3 reversed":  a + b + c,
		"3 mixed ACB": a + c + b,
		"3 mixed BAC": b + a + c,
		"3 mixed BCA": b + c + a,
		"3 mixed CAB": c + a + b,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			r, _, _ := resolvedDoc(t, `package Q { part def T :> T::A { `+body+`} }`)
			reported := false
			for _, d := range r.Diagnostics {
				reported = reported || strings.HasPrefix(d.Message, "unresolved reference: T::A")
			}
			if !reported {
				t.Errorf("expected T::A to be reported unresolved, got %v", r.Diagnostics)
			}
		})
	}
}

// A long ring of aliases an import leads into is settled once, not walked again
// for every alias in it: resolving the document stays well inside the bound.
func TestAliasRingIsSettledOnce(t *testing.T) {
	const ring = 4096
	var src strings.Builder
	src.WriteString("package R { package X { part def EX; } }\npackage P {\n\tprivate import R::X;\n")
	for i := range ring {
		fmt.Fprintf(&src, "\tprivate alias A%d for A%d;\n", i, (i+1)%ring)
	}
	src.WriteString("\tpublic import A0::*;\n\tpart p : EX;\n}")
	done := make(chan int, 1)
	go func() {
		r, _, _ := resolvedDoc(t, src.String())
		done <- len(r.Diagnostics)
	}()
	select {
	case reported := <-done:
		if reported == 0 {
			t.Fatal("expected EX to be reported: the ring names no namespace")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("a ring of %d aliases was not resolved in 5s", ring)
	}
}
