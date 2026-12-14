package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A metadata usage whose `about` names nothing is still an exposed element: its
// Annotation is about no element, so it adds no metadata and withholds no answer.
func TestExposedElementKeepsAMetadataUsageWithAnUnresolvedAbout(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "views.sysml", `package V {
	metadata def Safety;
	package Model {
		part def Brake { @Safety; }
		metadata tag : Safety about Missing;
	}
	view plain { expose Model::*; }
	view filtered { expose Model::*; filter @Safety; }
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	pkg := testSymbol(t, root, "V")
	for carrier, want := range map[string]int{"plain": 2, "filtered": 1} {
		element := structure.ElementFor(testSymbol(t, pkg.Scope, carrier))
		value, ok := e.Property(element, "ViewUsage", "exposedElement")
		if !ok || !value.Success {
			reason, _ := e.Explain(element, "ViewUsage", "exposedElement")
			t.Errorf("%s: exposedElement is not served: %+v", carrier, reason)
			continue
		}
		if len(value.Values) != want {
			t.Errorf("%s: exposedElement has %d elements, want %d", carrier, len(value.Values), want)
		}
	}
}
