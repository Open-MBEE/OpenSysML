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

// TestReturnedParametersReadAForLoopsCollectionWhereTheLoopIsDeclared pins that a loop variable named as
// the parameter it iterates over still passes that parameter on: the collection is read in the scope the
// loop is declared in, before the variable is bound.
func TestReturnedParametersReadAForLoopsCollectionWhereTheLoopIsDeclared(t *testing.T) {
	t.Parallel()
	src := `
		part def Thing;
		calc def Pick {
			in xs : Thing[*];
			ref kept : Thing;
			for xs in xs { assign kept := xs; }
			kept
		}
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "pick.sysml", parseAndBuild(t, src))
	shape, err := ctx.calcShapeOf(findSymbolByName(idx.DocumentRoot("pick.sysml"), "Pick", ast.DefCalc))
	if err != nil {
		t.Fatal(err)
	}
	if passed := ctx.returnedParameters(shape); !passed["xs"] {
		t.Fatalf("returned parameters = %v, want xs", passed)
	}
}
