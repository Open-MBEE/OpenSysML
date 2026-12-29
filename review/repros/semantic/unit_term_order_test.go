//go:build review_repro

package semanticrepro_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func TestUnitTermProductIsCommutativeForSameNamedBaseUnits(t *testing.T) {
	a := &symbols.Symbol{Name: "u"}
	b := &symbols.Symbol{Name: "u"}
	if a == b {
		t.Fatal("need distinct symbols")
	}
	ab := (semantics.UnitTerm{Scale: semantics.UnitScale(1), Factors: []semantics.UnitFactor{
		{Unit: a, Exponent: 1}, {Unit: b, Exponent: 1},
	}}).Normalized()
	ba := (semantics.UnitTerm{Scale: semantics.UnitScale(1), Factors: []semantics.UnitFactor{
		{Unit: b, Exponent: 1}, {Unit: a, Exponent: 1},
	}}).Normalized()
	if !ab.Commensurable(ba) {
		t.Fatalf("u_A*u_B is not commensurable with u_B*u_A: %+v vs %+v", ab, ba)
	}
	if ab.DimensionKey() != ba.DimensionKey() {
		t.Fatalf("DimensionKey differs: %q vs %q", ab.DimensionKey(), ba.DimensionKey())
	}
}
