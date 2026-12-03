package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A bare loop or conditional owns its user keyword as any action node does, and a `for` loop's
// variable, which shares the loop's node, carries none of it.
func TestBareLoopAndConditionalOwnTheirUserKeywords(t *testing.T) {
	const src = `package P {
		metadata def M;
		action def A {
			attribute v = 0;
			#M if true { }
			#M while true { }
			#M for i in (1, 2) { }
			#M loop { }
			#M send v;
		}
	}`
	// The source fixture only: a recorded scope keeps no statement nodes.
	for _, fixture := range reflectiveFixtures(t, "action-node-keywords.sysml", source.KindSysML, src)[:1] {
		model := fixture.model
		a := relFixtureSymbol(t, fixture, "A")
		nodes := 0
		for _, membership := range model.OwnedMemberships(a) {
			node := membership.Implicit.Member
			if node.Decl == nil || len(ast.ActionNodePrefixes(node.Decl)) == 0 || node.Expr != nil {
				continue
			}
			nodes++
			keywords := 0
			for _, owned := range model.OwnedMemberships(node) {
				if member := owned.Implicit.Member; member != nil && member.Kind == symbols.SymbolMetadataUsage {
					keywords++
				}
			}
			if keywords != 1 {
				t.Errorf("%T owns %d metadata usages, want its one user keyword", node.Decl, keywords)
			}
		}
		if nodes != 5 {
			t.Errorf("action def A owns %d annotated action nodes, want 5", nodes)
		}
		var i *symbols.Symbol
		for _, child := range a.Scope.Children() {
			if sym, ok := child.LookupLocal("i"); ok {
				i = sym
			}
		}
		if i == nil {
			t.Fatal("the loop variable i is not declared in its loop's scope")
		}
		if got := model.AnnotationFactsOf(i); len(got) != 0 {
			t.Errorf("the loop variable i carries %d annotations, want none: #M annotates the loop", len(got))
		}
	}
}
