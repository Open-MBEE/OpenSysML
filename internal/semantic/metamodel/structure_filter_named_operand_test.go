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
	package LocalSelf { part self { @Safety; } import Model::*; filter self @@ Safety; }
	package Aux { part q { @Safety; } }
	package Qualified { import Model::*; filter Aux::q @@ Safety; }
	part def Holder { part q { @Safety; } }
	package Featured { import Model::*; filter Holder::q @@ Safety; }
	package Valued { attribute q = 1; import Model::*; filter q @ Safety; }
	package ValuedByType { attribute q = 1; import Model::*; filter q @ ScalarValues::Integer; }
	package Rational { attribute q = 1.5; import Model::*; filter q @ ScalarValues::Rational; }
}`, nil, []filterFormCase{
		{"LocalSelf", "p1 p2"},
		{"Qualified", "p1 p2"},
		{"Featured", "p1 p2"},
		{"Valued", ""},
		{"ValuedByType", "p1 p2"},
		{"Rational", "p1 p2"},
		{"Classified", ""},
		{"Tagged", "p1 p2"},
		{"Untagged", ""},
		{"Metaclass", "p1 p2"},
		{"OtherMetaclass", ""},
		{"Negated", "p1 p2"},
	})
}

// `@` over an operand KerML 8.3.4.8 does not make model-level evaluable, over an element
// that is no feature, and over a value the evaluator does not classify leaves the import
// unanswered. So does `@@` over an element that is no feature, which the structure holds as
// a feature reference with no referent.
func TestStructureFilterLeavesAnUnevaluableOperandUnanswered(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "forms.sysml", `package V {
	metadata def Safety;
	package Model { part p1 { @Safety; } }
	part def Holder { part q; }
	package Featured { import Model::*; filter Holder::q @ Safety; }
	package Definition { import Model::*; filter Holder @ Safety; }
	package DefinitionMetadata { import Model::*; filter Holder @@ Safety; }
	package Magnitude { attribute q = 1; import Model::*; filter q @ ScalarValues::Natural; }
	package Computed { attribute r = 1; attribute q = r; import Model::*; filter q @ Safety; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	for _, carrier := range []string{"Featured", "Definition", "DefinitionMetadata", "Magnitude", "Computed"} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, carrier))
		if value, ok := e.Property(element, "Namespace", "importedMembership"); ok && value.Success {
			t.Errorf("%s: importedMembership is answered with %d values, want it unanswered", carrier, len(value.Values))
		}
	}
}
