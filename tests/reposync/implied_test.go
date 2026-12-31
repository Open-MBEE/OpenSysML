package reposync_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/interop/reposync"
)

// A port definition's conjugate and the subject a `satisfy … by` binds derive their ids from what
// implies them: on a branch without them they are creates, and no id is minted for them.
func TestImpliedNamedNodesAreNotDeclaredIDs(t *testing.T) {
	repository := graphOf(t, scoped("	part def Seed;\n	requirement def R;\n	part a;\n"))
	const added = `	part def Seed;
	requirement def R;
	part a;
	port def PowerPort { attribute voltage : ScalarValues::Real; port def Pin; }
	part b { satisfy requirement met : R by a; }
`
	for _, mint := range []bool{false, true} {
		set, err := reposync.Diff(graphOf(t, scoped(added)), repository, reposync.Options{MintIDs: mint})
		if err != nil {
			t.Fatal(err)
		}
		implied := 0
		for _, change := range set.Changes {
			if change.Kind == reposync.KindConflict {
				t.Errorf("mint %t: %s %s is a conflict: %s", mint, change.Metaclass, change.ID, change.Conflict)
			}
			if !strings.HasSuffix(change.ID, "_conjugated") && !strings.HasSuffix(change.ID, "met_subject") {
				continue
			}
			implied++
			if change.Kind != reposync.KindCreate || change.Declared || change.MintedID != "" {
				t.Errorf("mint %t: %s is %s, declared %t, minted %q; want a create of a derived id", mint, change.ID, change.Kind, change.Declared, change.MintedID)
			}
		}
		if implied != 3 {
			t.Errorf("mint %t: the change set holds %d implied named nodes, want 3:\n%s", mint, implied, set.Text())
		}
	}
}

// A port definition that declares an id the branch lacks is still a conflict, reported once.
func TestDeclaredPortDefinitionMissingFromTheBranchIsOneConflict(t *testing.T) {
	repository := graphOf(t, scoped("	part def Seed;\n"))
	local := graphOf(t, scoped(`	part def Seed;
	port def PowerPort { @IdentityMetadata::ElementId { id = "port-1"; } }
`))
	set, err := reposync.Diff(local, repository, reposync.Options{})
	if err != nil {
		t.Fatal(err)
	}
	conflicts := byKind(set, reposync.KindConflict)
	if len(conflicts) != 1 || conflicts[0].ID != "port-1" || conflicts[0].Conflict != reposync.ConflictMissingID {
		t.Errorf("want one missing-id conflict, on port-1:\n%s", set.Text())
	}
	if set.Appliable() == nil {
		t.Error("the conflict did not refuse the apply")
	}
}
