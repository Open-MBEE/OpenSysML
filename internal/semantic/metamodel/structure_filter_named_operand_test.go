package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A named operand that is not the candidate's `self` is judged by its referent, one answer
// for every candidate: `x @ T` is false, since the reference evaluates to the feature itself
// (KerML 8.4.4.9.8 rule 3, 7.4.9.2), and `x @@ T` tests that feature's own metadata and
// metaclass (8.4.4.9.8 rule 4).
func TestStructureFilterJudgesANamedOperandByItsReferent(t *testing.T) {
	assertFilterForms(t, `package V {
	metadata def Safety;
	package Model {
		part p1 { @Safety; }
		part p2;
	}
	package Classified { part q { @Safety; } import Model::*; filter q @ Safety; }
	package Tagged { part q { @Safety; } import Model::*; filter q @@ Safety; }
	package Untagged { part q; import Model::*; filter q @@ Safety; }
	package Metaclass { part q; import Model::*; filter q @@ SysML::PartUsage; }
	package OtherMetaclass { part q; import Model::*; filter q @@ SysML::RequirementUsage; }
	package Negated { part q; import Model::*; filter not (q @ Safety); }
}`, nil, []filterFormCase{
		{"Classified", ""},
		{"Tagged", "p1 p2"},
		{"Untagged", ""},
		{"Metaclass", "p1 p2"},
		{"OtherMetaclass", ""},
		{"Negated", "p1 p2"},
	})
}

// An operand KerML 8.3.4.8 does not make model-level evaluable leaves the import unanswered,
// and so does `@` over a feature with a value, which classifies what the value evaluates to.
func TestStructureFilterLeavesAnUnevaluableOperandUnanswered(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "forms.sysml", `package V {
	metadata def Safety;
	package Model { part p1 { @Safety; } }
	part def Holder { part q; }
	package Featured { import Model::*; filter Holder::q @@ Safety; }
	package Valued { attribute q = 1; import Model::*; filter q @ Safety; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	for _, carrier := range []string{"Featured", "Valued"} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, carrier))
		if value, ok := e.Property(element, "Namespace", "importedMembership"); ok && value.Success {
			t.Errorf("%s: importedMembership is answered with %d values, want it unanswered", carrier, len(value.Values))
		}
	}
}
