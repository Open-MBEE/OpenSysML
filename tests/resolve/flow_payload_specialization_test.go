package resolve_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

// A payload declared without a name (`of :>> cargo : Fuel`) names the feature it redefines once,
// in that redefinition, so a name that resolves to nothing is reported once.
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

// A reference subsetting in a flow typed by a flow definition names the `payload` the flow inherits:
// the feature `Flows::Message` redefines it by, not the one the first supertype searched declares.
func TestReferenceSubsettingNamesTheInheritedPayloadOfATypedFlow(t *testing.T) {
	for _, flow := range []string{
		"flow f : Carry of x ::> payload from a.o to b.i;",
		"flow f : Carry of ::> payload from a.o to b.i;",
		"flow f : Carry of x references payload from a.o to b.i;",
		"flow f : Carry from a.o to b.i { ref k ::> payload; }",
		"message m : Carry from a to b { ref k ::> payload; }",
		"flow f of x ::> payload from a.o to b.i;",
	} {
		t.Run(flow, func(t *testing.T) {
			diags := resolvedWithModel(t, `package P {
	item def Fuel;
	flow def Carry;
	part def V {
		part a { out o : Fuel; }
		part b { in i : Fuel; }
		`+flow+`
	}
}`)
			for _, diag := range diags {
				if strings.Contains(diag, "payload") {
					t.Errorf("diagnostic: %s", diag)
				}
			}
		})
	}
}

func TestBareFlowPayloadNamesAFeatureTheFlowInherits(t *testing.T) {
	for _, flow := range []string{
		"flow f : Carry of cg from a.o to b.i;",
		"flow f : Carry of cargo from a.o to b.i;",
		"flow f : Carry of cargo [1] from a.o to b.i;",
		"message m : Carry of cg from a to b;",
		"flow f : Carry of Fuel from a.o to b.i;",
	} {
		t.Run(flow, func(t *testing.T) {
			diags := resolvedWithModel(t, `package P {
	item def Fuel;
	flow def Carry { item <cg> cargo; }
	part def V {
		part a { out o : Fuel; }
		part b { in i : Fuel; }
		`+flow+`
	}
}`)
			if len(diags) != 0 {
				t.Errorf("diagnostics: %q", diags)
			}
		})
	}
}
