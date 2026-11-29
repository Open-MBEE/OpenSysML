package resolve_test

import "testing"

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
