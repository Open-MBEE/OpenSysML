package model

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// IdentityOf answers for the declarations WalkDeclarations visits and no other:
// a parameter of a body expression sits in a scope no declaration owns.
func TestIdentityOfAnswersOnlyForWalkedDeclarations(t *testing.T) {
	const name = "m.sysml"
	text := "package P {\n\tpart def A { attribute xs = (1, 2)->collect { in v; v + 1 }; part inner { attribute w; } }\n\tpart v;\n}\n" +
		"part s;\nattribute samples : ScalarValues::Real[*];\nattribute fine = samples->forAll { in s : ScalarValues::Real; s > 0 };\n"
	ws := NewWorkspace()
	ws.Open(name, []byte(text), 1)
	root := ws.Document(name).Scope
	walked := map[ast.Node]bool{}
	root.WalkDeclarations(func(sym *symbols.Symbol) { walked[sym.Decl] = true })
	var answered, refused int
	var visit func(*symbols.Scope)
	visit = func(scope *symbols.Scope) {
		scope.ForEachMember(func(sym *symbols.Symbol) bool {
			if sym == nil || sym.Decl == nil {
				return true
			}
			_, ok := ws.IdentityOf(name, sym)
			switch {
			case ok && !walked[sym.Decl]:
				t.Errorf("IdentityOf answers for %q at %d, which the walk does not visit", sym.Name, sym.DeclSpan.Offset)
			case ok:
				answered++
			case !walked[sym.Decl]:
				refused++
			}
			return true
		})
		for _, child := range scope.Children() {
			visit(child)
		}
	}
	visit(root)
	if answered < 7 || refused < 2 {
		t.Fatalf("answered %d walked declarations and refused %d others: want at least 7 and 2", answered, refused)
	}
}
