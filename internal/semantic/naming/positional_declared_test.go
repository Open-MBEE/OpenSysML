package naming

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// The names of a document do not read the ids a bundled library fixes, so a table built
// without them names every declaration as the full table does.
func TestBuildNamesTheSameOverDeclaredIdentities(t *testing.T) {
	file, root, index := indexed(t, "declared.sysml", `package Declared {
		metadata def M;
		part def Item { doc /* unnamed */ part; }
		#M part : Item;
		part named : Item { @M; attribute; }
		metadata M about named;
		connect named to named;
	}`)
	res := resolve.New(index)
	model := semantics.NewModel(res)
	res.SetModel(model)
	res.ResolveDocument(file.Name(), root)
	scope := index.DocumentRoot(file.Name())
	full, err := Build(file, root, model, identity.Build(model, res, scope))
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	declared, err := Build(file, root, model, identity.BuildDeclared(model, res, scope))
	if err != nil {
		t.Fatalf("Build over declared identities: %v", err)
	}
	if len(full.FQN) < 8 {
		t.Fatalf("the fixture names %d declarations", len(full.FQN))
	}
	if !reflect.DeepEqual(full, declared) {
		t.Errorf("names over declared identities differ:\n got %v\nwant %v", declared.FQN, full.FQN)
	}
}
