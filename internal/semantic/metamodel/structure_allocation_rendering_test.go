package metamodel

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// AllocationDefinition::allocation and RenderingDefinition::rendering are the usages of
// the definition that are AllocationUsages and RenderingUsages (SysML 8.3.15.2 and
// 8.3.26.5), inherited ones included.
func TestSymbolStructureServesAllocationAndRenderingUsages(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "allocations.sysml", `package A {
	part def Logical;
	part def Physical;
	part logical : Logical;
	part physical : Physical;
	allocation def AD {
		end l : Logical;
		end p : Physical;
		allocation nested : AD allocate logical to physical;
		part notAnAllocation;
	}
	allocation def Sub :> AD {
		allocation own : AD allocate logical to physical;
	}
	allocation def Plain;
	rendering def RD {
		rendering inner : RD;
		view notARendering;
	}
	rendering def SubRD :> RD {
		rendering more : RD;
	}
	rendering def PlainRD;
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "A")
	cases := []struct{ carrier, class, property, want string }{
		{"AD", "AllocationDefinition", "allocation", "A::AD::nested"},
		{"Sub", "AllocationDefinition", "allocation", "A::Sub::own A::AD::nested"},
		{"Plain", "AllocationDefinition", "allocation", ""},
		{"RD", "RenderingDefinition", "rendering", "A::RD::inner"},
		{"SubRD", "RenderingDefinition", "rendering", "A::SubRD::more A::RD::inner"},
		{"PlainRD", "RenderingDefinition", "rendering", ""},
	}
	for _, c := range cases {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, c.carrier))
		value, ok := e.Property(element, c.class, c.property)
		if !ok || !value.Success {
			reason, _ := e.Explain(element, c.class, c.property)
			t.Errorf("%s: %s::%s is not served: %+v", c.carrier, c.class, c.property, reason)
			continue
		}
		var declared []string
		for _, v := range value.Values {
			// The library's own usages (Allocations::Allocation, Views::Rendering) are
			// inherited too; the case states the model's.
			sym, ok := structure.SymbolOf(v.Element)
			if !ok || sym == nil {
				sym = v.Element.Symbol
			}
			if sym != nil && strings.HasPrefix(symbols.FQNOf(sym), "A::") {
				declared = append(declared, symbols.FQNOf(sym))
			}
		}
		if got := strings.Join(declared, " "); got != c.want {
			t.Errorf("%s: %s::%s = %s, want %s", c.carrier, c.class, c.property, got, c.want)
		}
	}
}
