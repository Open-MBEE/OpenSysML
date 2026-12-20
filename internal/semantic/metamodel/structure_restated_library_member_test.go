package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// `first start;` is a Membership of the inherited Actions::Action::start, which is one member of the
// action however many memberships reach it (KerML 8.3.2.4.5 Namespace::member, "The set of all member Elements").
func TestSymbolStructureListsARestatedLibraryMemberOnce(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "m.sysml", `package P {
	action def D { first start; then action b; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	def := testSymbol(t, testSymbol(t, root, "P").Scope, "D")
	members, ok := e.Property(structure.ElementFor(def), "Namespace", "member")
	if !ok || !members.Success || members.Kind != SequenceValue {
		t.Fatalf("member = %v, %v", members, ok)
	}
	starts := 0
	for _, member := range members.Values {
		sym, ok := structure.SymbolOf(member.Element)
		if !ok {
			sym = member.Element.Symbol
		}
		if sym != nil && symbols.FQNOf(sym) == "Actions::Action::start" {
			starts++
		}
	}
	if starts != 1 {
		t.Errorf("member lists Actions::Action::start %d times, want once", starts)
	}
}
