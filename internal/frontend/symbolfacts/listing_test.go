package symbolfacts

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// listingModel declares types whose library supertypes own unnamed members:
// a part, a connection, a state and an action, each with unnamed members of its own.
const listingModel = `
package Listing {
	port def Outlet { out item air; }
	part def Tank { port inlet : ~Outlet; }
	part def Pump { port outlet : Outlet; }
	part def Plant {
		part pump : Pump;
		part tank : Tank;
		connect pump.outlet to tank.inlet;
		bind pump.outlet = tank.inlet;
	}
	state def Mode { entry; state off; state on; transition first off then on; }
	action def Run { in item cmd; action start; action stop; first start then stop; }
	part plant : Plant;
}
`

// TestListingCountsWithheldLibraryMembers lists every declaration the way a model browser does and
// requires the withheld library members to be exactly those a listing that includes them adds,
// unnamed ones among them.
func TestListingCountsWithheldLibraryMembers(t *testing.T) {
	idx, sc := modelWithLibrary(t, listingModel)
	_, library := libs.SharedLibrary()
	sc.Positional.WithLibrary(library.Read)
	var all []*symbols.Symbol
	var walk func(scope *symbols.Scope)
	walk = func(scope *symbols.Scope) {
		for _, sym := range scope.Members() {
			all = append(all, sym)
			if sym.Scope != nil {
				walk(sym.Scope)
			}
		}
	}
	walk(idx.DocumentRoot("model.sysml"))

	withheld, unnamed := 0, 0
	for _, sym := range all {
		// Read twice: the second read answers from what the first kept.
		OfWith(sym, sc, Options{})
		brief := OfWith(sym, sc, Options{})
		full := OfWith(sym, sc, Options{IncludeLibraryMembers: true})
		if full.WithheldLibraryMembers != 0 {
			t.Errorf("%s: a listing including library members withholds %d", brief.Id, full.WithheldLibraryMembers)
		}
		if got, want := int(brief.WithheldLibraryMembers), len(full.Members)-len(brief.Members); got != want {
			t.Errorf("%s: withheld %d library members, the full listing adds %d", brief.Id, got, want)
		}
		withheld += int(brief.WithheldLibraryMembers)
		for _, member := range full.Members {
			if member.Id == "" {
				t.Errorf("%s: a member is listed without an id", brief.Id)
			}
			if member.Library && member.Name == "" {
				unnamed++
			}
		}
	}
	if withheld == 0 || unnamed == 0 {
		t.Errorf("the model withholds %d library members, %d of them unnamed; the fixture must inherit both", withheld, unnamed)
	}
}
