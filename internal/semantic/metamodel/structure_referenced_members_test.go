package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A SysML membership's referenced end is the feature its owned member references, else the
// owned member itself, and null when that feature is of another kind (SysML 8.3.21.5, 8.3.21.7, 8.3.24.2, 8.3.26.10).
func TestSymbolStructureServesReferencedMembershipEnds(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "referenced.sysml", `package P {
	concern clear;
	requirement r0;
	constraint c0;
	rendering shared;
	part other;
	viewpoint vp { frame clear; }
	viewpoint vpOwned { frame concern own; }
	requirement r1 { assume c0; }
	requirement r1Owned { assume constraint own; }
	requirement r1Other { assume other; }
	requirement r1Missing { assume missing; }
	requirement spec { requirement inner; part item; }
	requirement r1Chain { assume spec.inner; }
	requirement r1ChainOther { assume spec.item; }
	verification vChain { objective obj { verify spec.inner; } }
	verification vChainBodyNamed { objective obj { verify spec.inner { attribute a; } } }
	verification v { objective obj { verify r0; } }
	verification vOwned { objective obj { verify requirement own; } }
	view def VD { render shared; }
	view def VDOwned { render rendering own; }
	view def VDOther { render other; }
	view def VDLibrary { render Views::asTreeDiagram; }
	concern def CD;
	requirement def RD;
	constraint def KD;
	rendering def ND;
	viewpoint vpMissing { frame missing; }
	viewpoint vpDef { frame CD; }
	requirement r1Def { assume KD; }
	verification vMissing { objective obj { verify missing; } }
	verification vDef { objective obj { verify RD; } }
	view def VDMissing { render missing; }
	view def VDDef { render ND; }
	requirement r1ChainMissing { assume spec.nope; }
	viewpoint vpChainMissing { frame spec.nope; }
	verification vChainMissing { objective obj { verify spec.nope; } }
	view def VDChainMissing { render spec.nope; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "P")
	cases := []struct {
		owner           []string
		class, property string
		want            string
	}{
		{[]string{"vp"}, "FramedConcernMembership", "referencedConcern", "P::clear"},
		{[]string{"vpOwned"}, "FramedConcernMembership", "referencedConcern", "P::vpOwned::own"},
		{[]string{"r1"}, "RequirementConstraintMembership", "referencedConstraint", "P::c0"},
		{[]string{"r1Owned"}, "RequirementConstraintMembership", "referencedConstraint", "P::r1Owned::own"},
		{[]string{"r1Other"}, "RequirementConstraintMembership", "referencedConstraint", "null"},
		// A reference that names no feature, unresolved or a definition, leaves the owned usage
		// (SysML 8.3.20.9: referencedFeatureTarget() is null).
		{[]string{"r1Missing"}, "RequirementConstraintMembership", "referencedConstraint", "owned"},
		{[]string{"r1Def"}, "RequirementConstraintMembership", "referencedConstraint", "owned"},
		{[]string{"vpMissing"}, "FramedConcernMembership", "referencedConcern", "owned"},
		{[]string{"vpDef"}, "FramedConcernMembership", "referencedConcern", "owned"},
		{[]string{"vMissing", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "owned"},
		{[]string{"vDef", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "owned"},
		{[]string{"VDMissing"}, "ViewRenderingMembership", "referencedRendering", "owned"},
		{[]string{"VDDef"}, "ViewRenderingMembership", "referencedRendering", "owned"},
		{[]string{"r1ChainMissing"}, "RequirementConstraintMembership", "referencedConstraint", "owned"},
		{[]string{"vpChainMissing"}, "FramedConcernMembership", "referencedConcern", "owned"},
		{[]string{"vChainMissing", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "owned"},
		{[]string{"VDChainMissing"}, "ViewRenderingMembership", "referencedRendering", "owned"},
		// A feature chain's featureTarget is its last feature (KerML 8.3.3.3.4).
		{[]string{"r1Chain"}, "RequirementConstraintMembership", "referencedConstraint", "P::spec::inner"},
		{[]string{"r1ChainOther"}, "RequirementConstraintMembership", "referencedConstraint", "null"},
		{[]string{"vChain", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "P::spec::inner"},
		{[]string{"vChainBodyNamed", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "P::spec::inner"},
		{[]string{"v", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "P::r0"},
		{[]string{"vOwned", "obj"}, "RequirementVerificationMembership", "verifiedRequirement", "P::vOwned::obj::own"},
		{[]string{"VD"}, "ViewRenderingMembership", "referencedRendering", "P::shared"},
		{[]string{"VDOwned"}, "ViewRenderingMembership", "referencedRendering", "P::VDOwned::own"},
		{[]string{"VDOther"}, "ViewRenderingMembership", "referencedRendering", "null"},
		// A library feature is read through its symbol: the structure holds none of its relationships.
		{[]string{"VDLibrary"}, "ViewRenderingMembership", "referencedRendering", "Views::asTreeDiagram"},
	}
	for _, c := range cases {
		owner := pkg
		for _, name := range c.owner {
			owner = testSymbol(t, owner.Scope, name)
		}
		memberships, ok := e.Property(structure.ElementFor(owner), "Namespace", "ownedMembership")
		if !ok || !memberships.Success {
			t.Errorf("%v: Namespace::ownedMembership is not served", c.owner)
			continue
		}
		found := false
		for _, value := range memberships.Values {
			if value.Kind != MembershipValue {
				continue
			}
			membership := MembershipElement(value.Membership)
			if class, _ := structure.Metaclass(membership); class != c.class {
				continue
			}
			found = true
			got := "not served"
			if referenced, ok := e.Property(membership, c.class, c.property); ok && referenced.Success {
				switch referenced.Kind {
				case NullValue:
					got = "null"
				case ElementValue:
					got = "unnamed"
					if sym, ok := structure.SymbolOf(referenced.Element); ok && sym != nil {
						got = symbols.FQNOf(sym)
					}
					member, ok := e.Property(membership, "OwningMembership", "ownedMemberElement")
					if c.want == "owned" && ok && member.Kind == ElementValue &&
						e.structureFeatureKey(member.Element) == e.structureFeatureKey(referenced.Element) {
						got = "owned"
					}
				}
			}
			if got != c.want {
				t.Errorf("%v: %s::%s = %s, want %s", c.owner, c.class, c.property, got, c.want)
			}
		}
		if !found {
			t.Errorf("%v: no owned %s", c.owner, c.class)
		}
	}
}
