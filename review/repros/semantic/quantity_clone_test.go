//go:build review_repro

package semanticrepro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

func TestQuantityCloneKeepsObject(t *testing.T) {
	q := semantics.Quantity{
		Num:    semantics.IntValue(3),
		Unit:   semantics.UnitOne(),
		Object: 42,
	}
	if got := q.Clone(); got.Object != q.Object {
		t.Fatalf("Quantity.Clone() dropped Object: got %d, want %d (whole clone: %+v)", got.Object, q.Object, got)
	}
}
