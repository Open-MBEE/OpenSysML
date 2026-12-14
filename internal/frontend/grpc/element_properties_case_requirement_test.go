package grpc

import (
	"slices"
	"testing"
)

const caseRequirementModel = `package C {
    private import ScalarValues::*;
    part def Vehicle { attribute mass : Real; part engine; }
    part vehicle : Vehicle;
    requirement def MassLimit { subject v : Vehicle; require constraint { v.mass < 2000.0 } }
    requirement massLimit : MassLimit;
    part design : Vehicle {
        satisfy requirement bound : MassLimit by vehicle;
        satisfy requirement nested : MassLimit by engine;
        satisfy requirement chained : MassLimit by vehicle.engine;
        satisfy requirement unbound : MassLimit;
    }
    concern def Safety { subject v : Vehicle; stakeholder driver : Vehicle; }
    concern safety : Safety { subject v; stakeholder owner : Vehicle; }
    viewpoint def SafetyViewpoint { frame safety; }
    viewpoint safetyViewpoint : SafetyViewpoint { frame concern own : Safety { subject v; stakeholder operator : Vehicle; } }
    viewpoint inheritedViewpoint : SafetyViewpoint;
    analysis def MassAnalysis { subject v : Vehicle; return r : Real; v.mass * 2.0 }
    analysis massAnalysis : MassAnalysis { subject v = vehicle; }
    analysis def NoResult { subject v : Vehicle; }
    verification def MassTest { subject v : Vehicle; objective { verify massLimit; verify requirement declared : MassLimit; } }
    verification massTest : MassTest { objective { verify requirement own : MassLimit; verify C::massLimit; } }
    verification inheritedTest : MassTest;
    requirement spec { requirement sub : MassLimit; }
    verification chainedTest : MassTest { objective { verify spec.sub; } }
    verification def NoObjective { subject v : Vehicle; }
    use case def Base;
    use case base : Base;
    use case def Drive { include base; include use case inner : Base; }
    use case drive : Base { include base; include use case inner2 : Base; use case plain : Base; }
    use case inheritedDrive : Drive;
}`

// The case and requirement properties are read as their OCL states them (SysML 8.3.21.10,
// 8.3.23.2-3, 8.3.24.3-4, 8.3.25.4, 8.3.26.8-9).
func TestElementPropertiesReadCaseAndRequirementProperties(t *testing.T) {
	r := parseForElementProperties(t, caseRequirementModel)
	for _, test := range []struct {
		element, property string
		want              []string
	}{
		{"C__design__bound", "satisfyingFeature", []string{"C__vehicle"}},
		{"C__design__nested", "satisfyingFeature", []string{"C__Vehicle__engine"}},
		// A feature chain binds the subject to the Feature the chain ends at.
		{"C__design__chained", "satisfyingFeature", []string{"C__Vehicle__engine"}},
		{"C__SafetyViewpoint", "viewpointStakeholder", []string{"C__safety__owner"}},
		{"C__safetyViewpoint", "viewpointStakeholder", []string{"C__safetyViewpoint__own__operator"}},
		// framedConcern holds the owned frames alone, so an inherited frame adds no stakeholder.
		{"C__inheritedViewpoint", "viewpointStakeholder", nil},
		{"C__NoResult", "resultExpression", nil},
		{"C__MassTest", "verifiedRequirement", []string{"C__massLimit", "C__MassTest__obj__declared"}},
		// The objective's featureMemberships include the inherited ones; the set holds massLimit once.
		{"C__massTest", "verifiedRequirement", []string{"C__massTest__obj__own", "C__massLimit", "C__MassTest__obj__declared"}},
		{"C__inheritedTest", "verifiedRequirement", []string{"C__massLimit", "C__MassTest__obj__declared"}},
		// A verified feature chain is the requirement the chain ends at.
		{"C__chainedTest", "verifiedRequirement", []string{"C__spec__sub", "C__massLimit", "C__MassTest__obj__declared"}},
		{"C__NoObjective", "verifiedRequirement", nil},
		{"C__drive", "includedUseCase", []string{"C__base", "C__drive__inner2"}},
		{"C__drive__plain", "includedUseCase", nil},
		// includedUseCase reads the owned includes alone.
		{"C__inheritedDrive", "includedUseCase", nil},
	} {
		if got := propertyElementIDs(r.property(test.element, test.property).Values); !slices.Equal(got, test.want) {
			t.Errorf("%s: %s = %v, want %v", test.element, test.property, got, test.want)
		}
	}
	// A satisfy that binds its subject nowhere is satisfied by Base::things::that.
	if got := elementNames(r.property("C__design__unbound", "satisfyingFeature").Values); !slices.Equal(got, []string{"Base::things::that"}) {
		t.Errorf("C__design__unbound: satisfyingFeature = %v, want Base::things::that", got)
	}
	result := propertyElementIDs(r.property("C__MassAnalysis", "resultExpression").Values)
	if len(result) != 1 {
		t.Fatalf("C__MassAnalysis: resultExpression = %v, want its one result expression", result)
	}
	if owner := propertyElementIDs(r.property(result[0], "owner").Values); !slices.Equal(owner, []string{"C__MassAnalysis"}) {
		t.Errorf("%s: owner = %v, want C__MassAnalysis", result[0], owner)
	}
	// A usage with no result expression of its own has the one it inherits.
	if got := propertyElementIDs(r.property("C__massAnalysis", "resultExpression").Values); !slices.Equal(got, result) {
		t.Errorf("C__massAnalysis: resultExpression = %v, want the inherited %v", got, result)
	}
}

// A requirement a member references by a dotted name (`verify spec.sub;`) reference-subsets the
// chain Feature the name denotes (KerML 8.3.3.3.9), whose chainingFeatures are its segments.
func TestElementPropertiesReadDottedMemberReferenceChain(t *testing.T) {
	r := parseForElementProperties(t, caseRequirementModel)
	chain := propertyElementIDs(r.property("C__chainedTest__obj__sub_rs", "referencedFeature").Values)
	if len(chain) != 1 {
		t.Fatalf("C__chainedTest__obj__sub_rs: referencedFeature = %v, want its one chain Feature", chain)
	}
	if got, want := propertyElementIDs(r.property(chain[0], "chainingFeature").Values), []string{"C__spec", "C__spec__sub"}; !slices.Equal(got, want) {
		t.Errorf("%s: chainingFeature = %v, want %v", chain[0], got, want)
	}
	if got, want := propertyElementIDs(r.property(chain[0], "featureTarget").Values), []string{"C__spec__sub"}; !slices.Equal(got, want) {
		t.Errorf("%s: featureTarget = %v, want %v", chain[0], got, want)
	}
}

// The chain Feature of a dotted reference has its last chaining feature's types (KerML 8.3.3.3.4),
// also when that feature declares none and is typed by its kind.
func TestElementPropertiesReadDottedMemberReferenceChainType(t *testing.T) {
	r := parseForElementProperties(t, `package R {
	part def Battery;
	part specification {
		requirement range { doc /* The rover shall travel 20 km. */ }
	}
	part rover {
		part battery : Battery;
		satisfy specification.range by battery;
	}
}`)
	var chains []string
	for _, member := range propertyElementIDs(r.property("R__rover", "ownedMember").Values) {
		for _, subsetting := range propertyElementIDs(r.property(member, "ownedReferenceSubsetting").Values) {
			chains = append(chains, propertyElementIDs(r.property(subsetting, "referencedFeature").Values)...)
		}
	}
	if len(chains) != 1 {
		t.Fatalf("R::rover: dotted references = %v, want the one chain Feature of the satisfy", chains)
	}
	want := elementNames(r.property("R__specification__range", "type").Values)
	if !slices.Equal(want, []string{"Requirements::RequirementCheck"}) {
		t.Fatalf("R::specification::range: type = %v, want Requirements::RequirementCheck", want)
	}
	if got := elementNames(r.property(chains[0], "type").Values); !slices.Equal(got, want) {
		t.Errorf("%s: type = %v, want %v", chains[0], got, want)
	}
}
