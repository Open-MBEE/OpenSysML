package metamodel

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

const sharedInheritedSource = `package Base {
		part def Anything;
	}
	package Parts {
		part def Part;
	}
	package P {
		part def General { in attribute source; out attribute result; attribute plain; }
		part def Keeps specializes General { attribute own; }
		part def Redefines specializes General { in attribute narrowed redefines source; }
		part def AlsoKeeps specializes General;
	}`

func sharedInheritedNames(t *testing.T, evaluator *Evaluator, root *symbols.Scope, typeName, property string) []string {
	t.Helper()
	typ := ElementOf(testSymbol(t, testSymbol(t, root, "P").Scope, typeName))
	var names []string
	for _, feature := range testProperty(t, evaluator, typ, "Type", property).Values {
		if feature.Kind == ElementValue && feature.Element.Symbol != nil {
			names = append(names, feature.Element.Symbol.Name)
		}
	}
	return names
}

// Types specializing one list of supertypes share what they inherit; each still removes
// what its own features redefine, whichever of them is read first.
func TestTypesOfOneSupertypeListKeepTheirOwnRedefinitions(t *testing.T) {
	want := map[string][]string{
		"Keeps":     {"source", "result", "plain"},
		"Redefines": {"result", "plain"},
		"AlsoKeeps": {"source", "result", "plain"},
	}
	orders := [][]string{
		{"Keeps", "Redefines", "AlsoKeeps"},
		{"Redefines", "Keeps", "AlsoKeeps"},
		{"AlsoKeeps", "Redefines", "Keeps"},
	}
	for _, order := range orders {
		evaluator, root := newTestEvaluator(t, "shared.sysml", sharedInheritedSource)
		for _, typeName := range order {
			got := sharedInheritedNames(t, evaluator, root, typeName, "inheritedFeature")
			got = slices.DeleteFunc(got, func(name string) bool { return !slices.Contains(want["Keeps"], name) })
			if !slices.Equal(got, want[typeName]) {
				t.Errorf("read order %v: inheritedFeature of %s = %v, want %v", order, typeName, got, want[typeName])
			}
		}
		for typeName, directed := range map[string][]string{"Keeps": {"source", "result"}, "Redefines": {"narrowed", "result"}} {
			if got := sharedInheritedNames(t, evaluator, root, typeName, "directedFeature"); !slices.Equal(got, directed) {
				t.Errorf("read order %v: directedFeature of %s = %v, want %v", order, typeName, got, directed)
			}
		}
	}
}
