package perf

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/combined"
)

// listingModel declares plants whose connectors, bindings, successions and transitions are
// unnamed members, the declarations a listing reaches by positional and element-form ids.
func listingModel() string {
	var b strings.Builder
	b.WriteString("package Plant {\n\tport def Outlet { out item air; }\n" +
		"\tpart def Tank { port inlet : ~Outlet; }\n\tpart def Pump { port outlet : Outlet; }\n")
	for i := range 40 {
		fmt.Fprintf(&b, `	part def Compressor%[1]d {
		part pump : Pump;
		part tank : Tank;
		connect pump.outlet to tank.inlet;
		bind pump.outlet = tank.inlet;
		state mode { entry; state off; state on; transition first off then on; }
		action run { in item cmd; action start; action stop; first start then stop; }
	}
	part compressor%[1]d : Compressor%[1]d;
`, i)
	}
	b.WriteString("}\n")
	return b.String()
}

// listDeclarations reads every declaration of the model through the combined service's GetSymbol, a root's children
// first and then theirs, as a model browser fills its tree; it returns how many it read.
func listDeclarations(tb testing.TB, eng *combined.Server, src string) int {
	params, err := json.Marshal(map[string]any{
		"documents": []map[string]string{{"name": "perf.sysml", "content": src}},
	})
	if err != nil {
		tb.Fatal(err)
	}
	resp, err := eng.Call(context.Background(), "ParseSources", params)
	if err != nil {
		tb.Fatal(err)
	}
	var parsed struct {
		ModelHash string `json:"modelHash"`
		Roots     []struct {
			ChildIds []string `json:"childIds"`
		} `json:"roots"`
	}
	if err := json.Unmarshal(resp, &parsed); err != nil || parsed.ModelHash == "" {
		tb.Fatalf("ParseSources returned no model: %s", resp)
	}
	var pending []string
	for _, root := range parsed.Roots {
		pending = append(pending, root.ChildIds...)
	}
	seen := make(map[string]bool)
	for len(pending) > 0 {
		id := pending[0]
		pending = pending[1:]
		if seen[id] || strings.HasSuffix(id, "::") {
			continue
		}
		seen[id] = true
		request, err := json.Marshal(map[string]string{"modelHash": parsed.ModelHash, "symbolId": id})
		if err != nil {
			tb.Fatal(err)
		}
		resp, err := eng.Call(context.Background(), "GetSymbol", request)
		if err != nil {
			tb.Fatal(err)
		}
		var answer struct {
			Symbol *struct {
				ChildIds []string `json:"childIds"`
			} `json:"symbol"`
		}
		if err := json.Unmarshal(resp, &answer); err != nil || answer.Symbol == nil {
			tb.Fatalf("GetSymbol %s: %s", id, resp)
		}
		pending = append(pending, answer.Symbol.ChildIds...)
	}
	return len(seen)
}

// BenchmarkListDeclarationsCold times the first listing of a model on a new engine, so what
// the ids of unnamed members derive on first use is counted.
func BenchmarkListDeclarationsCold(b *testing.B) {
	src := listingModel()
	b.ReportAllocs()
	read := 0
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		eng, err := combined.New("perf")
		if err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		read = listDeclarations(b, eng, src)
	}
	b.ReportMetric(float64(read), "symbols")
}

// BenchmarkListDeclarationsWarm times a listing of a model the engine has listed before.
func BenchmarkListDeclarationsWarm(b *testing.B) {
	src := listingModel()
	eng, err := combined.New("perf")
	if err != nil {
		b.Fatal(err)
	}
	read := listDeclarations(b, eng, src)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		listDeclarations(b, eng, src)
	}
	b.ReportMetric(float64(read), "symbols")
}
