package resolve_test

import (
	"fmt"
	"strings"
	"testing"
)

// aliasImportClean resolves src and requires it to produce no diagnostics.
func aliasImportClean(t *testing.T, name, src string) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		r, _, _ := resolvedDoc(t, src)
		for _, d := range r.Diagnostics {
			t.Errorf("unexpected diagnostic: %s", d.Message)
		}
	})
}

// An import's name resolves its qualification part in the importing namespace,
// over its alias memberships as over any other (KerML 8.2.3.5.1, 8.2.3.5.3).
func TestNamespaceImportLedByAnAlias(t *testing.T) {
	aliasImportClean(t, "alias-named-as-its-target", `package R { package X { package Y { part def EY; } } }
package P {
	private alias X for R::X;
	public import X::Y::*;
}
package Q { part q : P::EY; }`)
	aliasImportClean(t, "public-alias", `package R { package X { package Y { part def EY; } } }
package P {
	public alias X for R::X;
	public import X::Y::*;
}
package Q { part q : P::EY; }`)
	aliasImportClean(t, "recursive", `package R { package X { package Y { package Z { part def EZ; } } } }
package P {
	private alias X for R::X;
	public import X::Y::**;
}
package Q { part q : P::EZ; }`)
	aliasImportClean(t, "deeper-name", `package R { package X { package Y { package Z { part def EZ; } } } }
package P {
	private alias X for R::X;
	public import X::Y::Z::*;
}
package Q { part q : P::EZ; }`)
	aliasImportClean(t, "alias-is-the-namespace", `package R { package X { part def EX; } }
package P {
	private alias A for R::X;
	public import A::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	aliasImportClean(t, "alias-is-the-namespace-named-as-its-target", `package R { package X { part def EX; } }
package P {
	private alias X for R::X;
	public import X::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	aliasImportClean(t, "alias-of-a-definition", `package R { part def X { part def EX; } }
package P {
	private alias A for R::X;
	public import A::*;
	part p : EX;
}`)
	aliasImportClean(t, "alias-after-the-import", `package R { package X { part def EX; } }
package P {
	public import A::*;
	part p : EX;
	private alias A for R::X;
}`)
	aliasImportClean(t, "alias-of-a-membership-import-after-it", `package R { package X { part def EX; } }
package P {
	private alias A for X;
	public import A::*;
	private import R::X;
	part p : EX;
}`)
	aliasImportClean(t, "alias-of-a-membership-import-through-the-enclosing-package", `package Outer {
	package R { package X { part def EX; } }
	package P {
		private alias A for X;
		public import A::*;
		private import R::X;
		part p : EX;
	}
	package Q { part q : P::EX; }
}`)
}

// An alias may name what an earlier sibling import brings in: reading that
// import first does not settle the alias as the import's own target.
func TestNamespaceImportLedByAnAliasOfAnEarlierImport(t *testing.T) {
	aliasImportClean(t, "membership-import", `package R { package X { part def EX; } }
package P {
	private import R::X;
	private alias A for X;
	public import A::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	aliasImportClean(t, "namespace-import", `package R { package X { part def EX; } }
package P {
	private import R::*;
	private alias A for X;
	public import A::*;
	part p : EX;
}
package Q { part q : P::EX; }`)
	aliasImportClean(t, "alias-chain", `package R { package X { part def EX; } }
package P {
	private import R::X;
	private alias X2 for X;
	private alias A for X2;
	public import A::*;
}
package Q { part q : P::EX; }`)
	aliasImportClean(t, "alias-of-a-definition", `package R { part def X { part def EX; } }
package P {
	private import R::X;
	private alias A for X;
	public import A::*;
	part p : EX;
}`)
	aliasImportClean(t, "through-the-enclosing-package", `package Outer {
	package R { package X { part def EX; } }
	package P {
		private import R::X;
		private alias A for X;
		public import A::*;
		part p : EX;
	}
	package Q { part q : P::EX; }
}`)
	t.Run("kerml", func(t *testing.T) {
		r, _, _ := resolvedDocNamed(t, "app.kerml", `package R { package X { class EX; } }
package P {
	private import R::X;
	private alias A for X;
	public import A::*;
}
package Q { feature q : P::EX; }`)
		for _, d := range r.Diagnostics {
			t.Errorf("unexpected diagnostic: %s", d.Message)
		}
	})
}

// An alias that names nothing is still reported after an earlier import.
func TestAliasOfAnEarlierImportNamingNothing(t *testing.T) {
	r, _, _ := resolvedDoc(t, `package R { package X { part def EX; } }
package P {
	private import R::X;
	private alias A for Missing;
	public import A::*;
}`)
	if len(r.Diagnostics) == 0 {
		t.Fatal("expected the unresolved alias to be reported")
	}
}

// A ring of aliases an import leads into is walked once, not once per alias
// leading into it: the import brings in nothing, in time linear in the ring.
func TestNamespaceImportLedByAnAliasRing(t *testing.T) {
	const ring = 64
	var src strings.Builder
	src.WriteString("package R { package X { part def EX; } }\npackage P {\n\tprivate import R::X;\n")
	for i := range ring {
		fmt.Fprintf(&src, "\tprivate alias A%d for A%d;\n", i, (i+1)%ring)
	}
	src.WriteString("\tpublic import A0::*;\n\tpart p : EX;\n}")
	r, _, _ := resolvedDoc(t, src.String())
	if len(r.Diagnostics) == 0 {
		t.Fatal("expected EX to be reported: the ring names no namespace")
	}
}

// The same in KerML.
func TestNamespaceImportLedByAnAliasKerML(t *testing.T) {
	t.Run("kerml", func(t *testing.T) {
		r, _, _ := resolvedDocNamed(t, "app.kerml", `package R { package X { package Y { class EY; } } }
package P {
	private alias X for R::X;
	public import X::Y::*;
}
package Q { feature q : P::EY; }`)
		for _, d := range r.Diagnostics {
			t.Errorf("unexpected diagnostic: %s", d.Message)
		}
	})
}
