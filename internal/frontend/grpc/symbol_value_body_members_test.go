package grpc

import (
	"slices"
	"testing"
)

// GetSymbol answers a feature whose member redefines one of the `{ … }` it is valued with: the
// redefining member is listed once, masking the body's, for the feature and for what specializes it.
func TestGetSymbolListsTheMemberRedefiningAValueBodysMember(t *testing.T) {
	t.Parallel()
	get := parseForFacts(t, `package P {
	part mount = { part pin { attribute x = 1; } private part hidden; } { :>> pin { attribute y = 2; } }
	part sub :> mount;
	part check { ref r :> sub.pin.y; }
}`)
	for _, owner := range []string{"P::mount", "P::sub"} {
		var ids []string
		for _, member := range get(owner).Members {
			ids = append(ids, member.Id)
		}
		if want := []string{"P::mount::pin"}; !slices.Equal(ids, want) {
			t.Errorf("%s members = %v, want %v", owner, ids, want)
		}
	}
}
