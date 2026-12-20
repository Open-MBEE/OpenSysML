package runtime

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A flow holding a node that performs an action, or one a binding connects at a pin,
// has effects; a flow whose nodes only declare has none.
func TestRuntimeRobustnessOrderAnalysisNodes(t *testing.T) {
	source := `package test {
		private import ScalarValues::*;
		action def Work { in x : Integer; }
		action def Declares {
			action idle;
		}
		action def Performs {
			action w : Work;
		}
		action def Binds {
			action a { out o : Integer = 1; }
			action b { in i : Integer; }
			bind a.o = b.i;
		}
	}`
	m := parseLibraryModel(t, source)
	ctx, err := m.fresh()
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"Declares": false, "Performs": true, "Binds": true} {
		sym := namedOrFoundSymbol(t, m.idx, "test::"+name, m.idx.DocumentRoot(m.path), ast.DefAction, ast.UsageAction)
		graph, err := ctx.model.actionGraph(sym)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var analysis bodyOrderAnalysis
		ctx.analyzeOrderGraph(graph, &analysis)
		if analysis.effects != want {
			t.Errorf("%s: effects = %t, want %t", name, analysis.effects, want)
		}
	}
}
