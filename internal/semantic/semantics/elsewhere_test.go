package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A redefinition's target is the declaration's own name: asked for during a read elsewhere,
// it is resolved where it is written, and the document walk after it finds nothing changed.
func TestARedefinitionTargetAskedForElsewhereIsReadWhereItIsWritten(t *testing.T) {
	for _, elsewhere := range []bool{false, true} {
		_, root, r, doc := buildUnresolvedModel(t, "t.sysml", source.KindSysML,
			"package P { part def Base { part a; } part def Derived :> Base { part b :>> a; } }")
		pkg := sym(t, root, "P")
		b, a := nested(t, pkg.Scope, "Derived", "b"), nested(t, pkg.Scope, "Base", "a")
		target := RelationshipsOf(b)[0].Target
		name, isName := target.(*ast.QualifiedName)
		if !isName {
			t.Fatalf("the target of b :>> a is a %T, want a qualified name", target)
		}
		ask := func() {
			if got, ok := r.ResolveRedefinitionTarget(b.OwnerScope, b.Decl, target); !ok || got != a {
				t.Errorf("elsewhere %v: the target of b :>> a = %v, %v, want Base::a", elsewhere, got, ok)
			}
		}
		if elsewhere {
			r.Elsewhere(ask)
		} else {
			ask()
		}
		r.ResolveDocument("t.sysml", doc)
		if got, ok := r.PartSymbol(name, 0); !ok || got != a || len(r.Diagnostics) != 0 {
			t.Errorf("elsewhere %v: after the document walk a = %v, %v with %v, want Base::a and no diagnostic", elsewhere, got, ok, r.Diagnostics)
		}
	}
}
