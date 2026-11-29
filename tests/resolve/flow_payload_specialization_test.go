package resolve_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

// A payload declared without a name (`of :>> cargo : Fuel`) names the feature it
// redefines once, in that redefinition. The flow holds no second reference to the
// same name, which would resolve in the flow itself and be reported twice when it
// names nothing, as here.
func TestUnnamedFlowPayloadNamesItsRedefinedFeatureOnce(t *testing.T) {
	walk, root, rootScope := resolvedDoc(t, `package P {
	item def Fuel;
	part def V {
		action a { out o : Fuel; }
		action b { in i : Fuel; }
		flow f of :>> cargo : Fuel from a.o to b.i;
	}
}`)
	var refs []resolve.Reference
	for _, ref := range resolve.References(root, rootScope) {
		if nameText(ref.QN) == "cargo" {
			refs = append(refs, ref)
		}
	}
	if len(refs) != 1 || !refs[0].Redefines {
		t.Errorf("`cargo` = %v, want one reference, the redefinition's", kindsOf(refs))
	}
	var unresolved []string
	for _, diag := range walk.Diagnostics {
		if strings.Contains(diag.Message, "cargo") {
			unresolved = append(unresolved, diag.Message)
		}
	}
	if len(unresolved) != 1 {
		t.Errorf("diagnostics naming `cargo` = %q, want one", unresolved)
	}
}
