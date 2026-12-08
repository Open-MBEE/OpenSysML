package grpc

import (
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A `first step;` marker naming an inherited action is a Membership of it and hides none:
// the body's Symbol lists the marker and the action it inherits.
func TestSymbolListsTheInheritedActionAStartMarkerNames(t *testing.T) {
	r := parseForElementProperties(t, `package P {
	action def Base { action step; }
	action def Derived :> Base { first step; }
}`)
	kinds := map[string]string{}
	for _, member := range symbolOf(t, r, &pb.GetSymbolRequest{SymbolId: "P::Derived"}).Members {
		kinds[member.Id] = member.Kind
	}
	if kinds["P::Derived::step"] != "relationship" || kinds["P::Base::step"] != "actionUsage" {
		t.Errorf("Derived members = %v, want the marker P::Derived::step and the inherited action P::Base::step", kinds)
	}
}
