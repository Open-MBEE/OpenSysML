package resolve_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

// A `chains` clause after the first opens in the feature the clause before it chains last
// (KerML 8.2.3.5.2): `chains b chains f.a` is the chain b.f.a, whatever else is named f.
func TestLaterChainsClauseResolvesInThePreviousChainingFeature(t *testing.T) {
	walk, root, rootScope := resolvedDocNamed(t, "app.kerml", `package K {
	classifier F { feature a; }
	feature f : F;
	classifier B { feature f : F; feature q : F; }
	feature b : B;
	feature bfa chains b chains f.a;
	feature bqa chains b chains q.a;
}`)
	if len(walk.Diagnostics) != 0 {
		t.Fatalf("both chains should resolve: %v", walk.Diagnostics)
	}
	// Each name resolves on its own to what the walk bound it to.
	later := 0
	for _, ref := range resolve.References(root, rootScope) {
		if len(ref.Chained) == 0 {
			continue
		}
		later++
		walked, _ := walk.PartSymbol(ref.QN, len(ref.QN.Parts)-1)
		if sym, ok := walk.ResolveReference(ref); !ok || sym != walked || sym.OwnerScope == rootScope {
			t.Errorf("%s resolves to %v on its own, the walk bound %v", nameText(ref.QN), sym, walked)
		}
	}
	if later != 4 {
		t.Errorf("collected %d names of later clauses, want f, a, q, a", later)
	}

	walk, _, _ = resolvedDocNamed(t, "app.kerml", `package K {
	classifier B { feature inner; }
	feature outer;
	feature b : B;
	feature bad chains b chains outer;
}`)
	if len(walk.Diagnostics) != 1 || !strings.Contains(walk.Diagnostics[0].Message, "unresolved member: outer") {
		t.Fatalf("`outer` is no member of b, got %v", walk.Diagnostics)
	}
}
