package reposync_test

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// What a mint writes is what the model declaring the minted ids says: a node whose id derives from
// a minted element's follows it, and a declared id that only begins like one stays.
func TestMintedNodesMatchTheAnnotatedModel(t *testing.T) {
	const notation = `package P {
	part def A;
	part def B :> A;
	part a : A { attribute m : ScalarValues::Real = 3; part b [2] : B;
		part own : B { @IdentityMetadata::ElementId { id = "P__a_own"; } }
		attribute limit = 3 { @IdentityMetadata::ElementId { id = "P__a_part"; } } }
	part a2 : A :> a { part :>> b; }
	part a_two : A { @IdentityMetadata::ElementId { id = "P__A_v2"; } part typed : B; }
	requirement def R { subject v : A; }
	state def St { state on; state off; transition t first on accept s : A then off; }
	comment c about a /* note */
}
`
	graph := graphOf(t, notation)
	next := 0
	set, err := reposync.Diff(graph, rdf.NewGraph(), reposync.Options{MintIDs: true, NewID: func() (string, error) {
		next++
		return fmt.Sprintf("minted-%d", next), nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	mints, annotated := map[string]string{}, notation
	for _, change := range set.Changes {
		if change.MintedID != "" && change.QualifiedName != "" {
			mints[change.ID] = change.MintedID
			annotated += identity.ElementIdAbout(change.QualifiedName, change.MintedID) + "\n"
		}
	}
	nodes := func(graph *rdf.Graph) []string {
		types := map[string]string{}
		for _, subject := range graph.Subjects() {
			if class := rdf.LocalName(graph.Type(subject)); !strings.HasPrefix(class, "Metadata") {
				types[subject.Value+" "+class] = ""
			}
		}
		return slices.Sorted(maps.Keys(types))
	}
	got, want := nodes(writeBack(t, graph, mints)), nodes(graphOf(t, annotated))
	for _, node := range got {
		if !slices.Contains(want, node) {
			t.Errorf("minting writes %s, which the annotated model does not hold", node)
		}
	}
	for _, node := range []string{"P__A_v2_ft0 FeatureTyping", "P__a_own_ft0 FeatureTyping", "P__a_own_om FeatureMembership", "P__a_part_om FeatureMembership"} {
		if !slices.Contains(got, rdf.Element+node) {
			t.Errorf("minting moves %s, whose element declares its id", node)
		}
	}
}
