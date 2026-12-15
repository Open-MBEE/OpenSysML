package runtime

import (
	"fmt"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Reading an attribute nothing subsets allocates nothing for the subsetting checks of its first read: those made
// five objects a read, beside the seven its value takes; the bound leaves room for the race detector's own.
func TestReadingPlainAttributesAllocatesPerAttribute(t *testing.T) {
	allocs := func(n int) float64 {
		idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, plainAttributesModel(n)))
		sym := findSymbolByName(idx.DocumentRoot("<test>"), "Plain", ast.DefPart)
		if sym == nil {
			t.Fatal("part def Plain not found")
		}
		return testing.AllocsPerRun(20, func() {
			inst, err := ctx.Instantiate(sym)
			if err != nil {
				t.Fatal(err)
			}
			for i := range n {
				if _, err := inst.GetFeatureValue(ctx, fmt.Sprintf("a%d", i)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	const few, many = 16, 64
	perAttribute := (allocs(many) - allocs(few)) / (many - few)
	if perAttribute > 8 {
		t.Errorf("each further attribute read allocates %.2f objects, want at most 8", perAttribute)
	}
}
