package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestQuantityCloneKeepsBackingObject(t *testing.T) {
	q := Quantity{Num: IntValue(3), Unit: UnitOne(), Object: 42, Computed: true}
	if got := q.Clone(); got.Object != q.Object || got.Computed != q.Computed {
		t.Fatalf("clone lost quantity metadata: %+v", got)
	}
}

func TestReexpressedQuantityKeepsBackingObject(t *testing.T) {
	model, scope := buildModelWithStdlib(t, `
		private import SI::*;
		private import ISQ::*;
		attribute speed : SpeedValue;
	`)
	unit := func(text string) Unit {
		t.Helper()
		p := parser.New(source.New("unit.sysml", []byte(text)))
		node := p.ParseExpression()
		if len(p.Diagnostics) != 0 {
			t.Fatalf("parse %q: %v", text, p.Diagnostics)
		}
		unit, err := model.UnitOfExpr(scope, node)
		if err != nil {
			t.Fatalf("unit %q: %v", text, err)
		}
		return unit
	}
	check := func(name string, got Quantity, err error, wantMagnitude float64, wantUnit string, wantComputed bool) {
		t.Helper()
		if err != nil || got.Object != 42 || got.Computed != wantComputed ||
			got.Num.AsReal() != wantMagnitude || got.Unit.String() != wantUnit {
			t.Errorf("%s: %+v (%v), want %g [%s] backed by object 42, computed=%t", name, got, err, wantMagnitude, wantUnit, wantComputed)
		}
	}
	q := Quantity{Num: IntValue(3), Unit: unit("km"), Object: 42, Computed: true}
	converted, err := ConvertQuantity(q, unit("m"))
	check("explicit conversion", converted, err, 3000, "m", false)

	q.Unit = unit("km * km")
	coherent, err := model.CoherentQuantity(q, nil)
	if coherent.Unit.Term.Scale != UnitScale(1) || coherent.Unit.String() == q.Unit.String() {
		t.Fatalf("quantity was not expressed coherently: %+v", coherent)
	}
	check("coherent conversion", coherent, err, 3000000, coherent.Unit.String(), true)

	q.Unit = unit("m / s")
	spelt := model.CoherentSpelling(q, sym(t, scope, "speed"))
	if spelt.Unit.String() == q.Unit.String() {
		t.Fatalf("unit was not respelt: %s", spelt.Unit)
	}
	check("coherent spelling", spelt, nil, 3, spelt.Unit.String(), true)
}
