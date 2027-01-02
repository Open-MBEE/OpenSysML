package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A transition's own declaration states its multiplicity part as any usage's does.
func TestTransitionDeclarationMultiplicityIsRead(t *testing.T) {
	const src = `package P {
		state def S {
			state a;
			state b;
			transition t [2] ordered nonunique first a then b;
		}
	}`
	for _, fixture := range reflectiveFixtures(t, "transition-declaration.sysml", source.KindSysML, src) {
		sym := nestedSym(t, fixture.root, "P::S::t")
		flags, _ := fixture.model.reflectiveFeatureFlags(sym)
		if !flags.isOrdered || flags.isUnique {
			t.Errorf("recorded=%t: ordered = %t unique = %t, want ordered and nonunique", sym.Recorded(), flags.isOrdered, flags.isUnique)
		}
		if fixture.model.DeclaredMultiplicityMember(sym) == nil {
			t.Errorf("recorded=%t: the transition owns no multiplicity range for its [2]", sym.Recorded())
		}
		if sym.Recorded() {
			continue
		}
		if m := UsageMultiplicityOf(sym); m == nil {
			t.Error("the transition's [2] is not its multiplicity")
		}
	}
}
