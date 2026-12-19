package symbolfacts

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const benchModel = `
package Bench {
	doc /* A vehicle model. */
	part def <V> Vehicle {
		doc /* The vehicle. */
		attribute mass : ScalarValues::Real default 1200.0;
		attribute name : ScalarValues::String = "v";
		part engine : Engine;
		ref part driver;
		port fuelIn : FuelPort;
		comment /* Owned comment. */
	}
	part def Engine { attribute power : ScalarValues::Real; port fuelOut : ~FuelPort; }
	port def FuelPort { out item fuel; }
	part def Sport :> Vehicle { attribute :>> mass = 900.0; }
	individual part def Car1 :> Vehicle;
	connection def Link { end part a : Vehicle; end part b : Engine; }
	state def Mode { entry; state off; state on; transition first off then on; }
	action def Drive { in item cmd; action start; action stop; first start then stop; }
}
`

// benchSymbols collects every symbol the benchmark model declares, the set a walk reads.
func benchSymbols(b *testing.B) (*Context, []*symbols.Symbol) {
	b.Helper()
	idx, sc := modelWithLibrary(b, benchModel)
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
	if len(all) < 20 {
		b.Fatalf("benchmark model declares %d symbols", len(all))
	}
	return sc, all
}

// BenchmarkSymbolRead measures a default Symbol read; BenchmarkWrittenFacts the share the written
// facts add to it, so a regression in what every read pays shows as a ratio of the two.
func BenchmarkSymbolRead(b *testing.B) {
	sc, all := benchSymbols(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		OfWith(all[i%len(all)], sc, Options{})
	}
}

func BenchmarkWrittenFacts(b *testing.B) {
	sc, all := benchSymbols(b)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sc.writtenFacts(all[i%len(all)], &Info{})
	}
}
