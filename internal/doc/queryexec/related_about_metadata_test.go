package queryexec

import "testing"

// Refinement and derivation roles stated by `about` are still read from the element they name.
func TestExecuteRelatedReadsAboutMetadata(t *testing.T) {
	fixture := loadExecutionFixture(t, `
	private import RequirementDerivation::*;
	private import ModelingMetadata::Refinement;
	requirement systemMass;
	requirement mirrorMass;
	part mirrorDesign;
	dependency refines from mirrorDesign to mirrorMass;
	metadata Refinement about refines;
	connection derives : Derivation {
		end derivedEnd ::> mirrorMass;
		end originalEnd ::> systemMass;
		metadata DerivedRequirementMetadata about derivedEnd;
		metadata OriginalRequirementMetadata about originalEnd;
	}
	calc def Related :> Query {
		in source : Element[1..*] ordered;
		in kind : String;
		in direction : String;
		in maxDepth : Integer;
		RelatedElements(
			source = source,
			relationshipKind = kind,
			direction = direction,
			maxDepth = maxDepth
		)
	}
	`)
	assertRelated(t, fixture, "mirrorDesign", "refinement", "outgoing", 1, []string{"mirrorMass"})
	assertRelated(t, fixture, "systemMass", "derivation", "outgoing", 1, []string{"mirrorMass"})
}
