package runtime

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestReturnedParametersReadAFlowsOwnTable pins that a local a step of an explicit flow
// assigns from a parameter passes that parameter on: the step's id is read in the flow's table.
func TestReturnedParametersReadAFlowsOwnTable(t *testing.T) {
	t.Parallel()
	src := `
		part def Thing;
		calc def Pick {
			in given : Thing;
			in other : Thing;
			ref kept : Thing;
			first start;
			then assign kept := given;
			then done;
			kept
		}
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "pick.sysml", parseAndBuild(t, src))
	shape, err := ctx.calcShapeOf(findSymbolByName(idx.DocumentRoot("pick.sysml"), "Pick", ast.DefCalc))
	if err != nil {
		t.Fatal(err)
	}
	if passed := ctx.returnedParameters(shape); !passed["given"] || passed["other"] {
		t.Fatalf("returned parameters = %v, want given alone", passed)
	}
}
