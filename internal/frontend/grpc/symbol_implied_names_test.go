package grpc

import (
	"slices"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const impliedNamesModel = `package P {
	item def Fuel;
	part def Tank { out item fuelOut : Fuel; }
	part def Engine { in item fuelIn : Fuel; }
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		flow f of Fuel from tank.fuelOut to engine.fuelIn;
		succession flow g of Fuel from tank.fuelOut to engine.fuelIn;
		message m of Fuel from tank to engine;
	}
	attribute def Go;
	state def Drive { state idle; transition t first idle accept Go then moving; state moving; }
}`

// The qualified name of a feature a flow or a transition implies, under the name of the library feature
// it redefines (KerML 8.3.3.3.4), reads that feature in every lookup, never the library's it masks
// (8.3.3.1.10): the answer is one of the owner's children.
func TestSymbolOfAnImpliedFeaturesDerivedName(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, impliedNamesModel)
	for owner, names := range map[string][]string{
		"P::Vehicle::f": {"payload", "source", "target"},
		"P::Vehicle::g": {"payload", "source", "target"},
		"P::Vehicle::m": {"payload", "sourceEvent", "targetEvent"},
		"P::Drive::t":   {"transitionLink", "transitionLinkSource"},
	} {
		children := getSymbol(t, srv, hash, owner).ChildIds
		for _, name := range names {
			for _, lookup := range []pb.LookupKind{pb.LookupKind_LOOKUP_KIND_UNSPECIFIED, pb.LookupKind_LOOKUP_KIND_QUALIFIED_NAME} {
				resp, err := srv.GetSymbol(t.Context(), &pb.GetSymbolRequest{ModelHash: hash, SymbolId: owner + "::" + name, Lookup: lookup})
				if err != nil {
					t.Fatalf("GetSymbol(%s::%s, %v): %v", owner, name, lookup, err)
				}
				sym := resp.GetSymbol()
				if sym.GetName() != name || !slices.Contains(children, sym.GetId()) {
					t.Errorf("%s::%s (%v) is %q named %q, want one of %q", owner, name, lookup, sym.GetId(), sym.GetName(), children)
				}
			}
		}
	}
}
