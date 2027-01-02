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
// the parameter it iterates over passes that parameter on: the collection is read outside the loop.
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

// A body expression in the collection is read outside the loop as well, so a name in it spelled as
// the loop variable is the parameter of that name.
func TestReturnedParametersReadABodyExpressionOfAForLoopsCollectionWhereTheLoopIsDeclared(t *testing.T) {
	t.Parallel()
	src := `
		private import ControlFunctions::*;
		part def Thing;
		calc def Pick {
			in ys : Thing[*];
			in xs : Thing;
			ref kept : Thing;
			for xs in ys->collect { in y; xs } { assign kept := xs; }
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

// An attribute declared by a body ordering its statements with `then` passes on the parameter it holds.
func TestReturnedParametersReadTheAttributesOfAThenOrderedBody(t *testing.T) {
	t.Parallel()
	src := `
		part def Thing;
		calc def Pick {
			in given : Thing;
			in other : Thing;
			ref kept : Thing;
			if true {
				attribute held = given;
				assign kept := other;
				then assign kept := held;
			}
			kept
		}
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "pick.sysml", parseAndBuild(t, src))
	shape, err := ctx.calcShapeOf(findSymbolByName(idx.DocumentRoot("pick.sysml"), "Pick", ast.DefCalc))
	if err != nil {
		t.Fatal(err)
	}
	if passed := ctx.returnedParameters(shape); !passed["given"] || !passed["other"] {
		t.Fatalf("returned parameters = %v, want given and other", passed)
	}
}
