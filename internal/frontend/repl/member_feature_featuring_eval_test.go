package repl

import (
	"slices"
	"strings"
	"testing"
)

// A feature a type holds through `member` has no FeatureMembership, so the holding type is not
// one of its featuring types (KerML 8.3.3.3.4 checkFeatureFeatureMembershipTypeFeaturing).
func TestEvalFeaturingTypeLeavesOutTheHolderOfAMemberFeature(t *testing.T) {
	s := NewSession()
	if res := s.SubmitFiles([]SourceFile{{Name: "p.kerml", Text: `package P {
    classifier B;
    classifier C {
        member feature f;
        member feature g featured by B;
        feature h;
    }
}`}}); hasSyntaxError(res) {
		t.Fatalf("model does not parse: %v", res.Diagnostics)
	}
	for feature, want := range map[string][]string{"f": nil, "g": {"P::B"}, "h": {"P::C"}} {
		// The answer follows the echoed expression, which names P::C itself.
		_, got, _ := strings.Cut(metaOK(t, s, "%eval (P::C::"+feature+" meta KerML::Feature).featuringType"), "\n")
		for _, typ := range []string{"P::B", "P::C"} {
			if has := strings.Contains(got, typ); has != slices.Contains(want, typ) {
				t.Errorf("P::C::%s featuringType = %q, want %v", feature, got, want)
			}
		}
	}
}
