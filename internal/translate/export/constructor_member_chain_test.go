package export

import (
	"strings"
	"testing"
)

// A chain read from a constructed instance names a member of the instantiated type, so the
// notation writer spells each of its segments as written.
func TestChainFromAConstructedInstanceIsWrittenBack(t *testing.T) {
	src := "package Q {\n    part def F { part a : A; }\n    part f : F;\n    part def A { part g = f.a; }\n" +
		"    part g1 = new A().g;\n    part g2 = new A().g.g;\n    part g3 = new A().g.g.g;\n}\n"
	notation, err := ToSysML(withoutSourceLayout(normativeGraph(t, src)))
	if err != nil {
		t.Fatalf("ToSysML: %v", err)
	}
	for _, want := range []string{"part g1 = new A().g;", "part g2 = new A().g.g;", "part g3 = new A().g.g.g;"} {
		if !strings.Contains(string(notation), want) {
			t.Errorf("notation lacks %q:\n%s", want, notation)
		}
	}
}
