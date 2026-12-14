package export

import "testing"

// The graph structure answers the owned usage for a referenced member whose chain names nothing, as the
// symbol structure does (SysML 8.3.20.9): the conversion writes an unresolved chaining's name in the element's place.
func TestGraphStructureAnswersAnUnresolvedChainsOwnedUsage(t *testing.T) {
	diff, ok := differentialOf("probe.sysml", []byte(`package Probe {
    requirement spec { requirement inner; }
    part holder { rendering inner; }
    requirement rFirst { assume missing.inner; }
    requirement rLast { assume spec.missing; }
    viewpoint vp { frame missing.inner; }
    verification v { objective { verify missing.inner { attribute a; } } }
    verification vLast { objective { verify spec.missing; } }
    view def VD { render missing.inner; }
    view def VDLast { render holder.missing; }
}`))
	if !ok {
		t.Fatal("the model did not convert")
	}
	for _, property := range []string{
		"RequirementConstraintMembership::referencedConstraint",
		"FramedConcernMembership::referencedConcern",
		"RequirementVerificationMembership::verifiedRequirement",
		"ViewRenderingMembership::referencedRendering",
	} {
		counts := diff.counts[property]
		if counts == nil || counts.equal == 0 {
			t.Errorf("%s: no element compared equal", property)
			continue
		}
		if counts.extra != 0 || counts.missing != 0 || counts.different != 0 {
			t.Errorf("%s: %d answered by the symbol structure only, %d by the graph structure only, %d different",
				property, counts.extra, counts.missing, counts.different)
		}
	}
}
