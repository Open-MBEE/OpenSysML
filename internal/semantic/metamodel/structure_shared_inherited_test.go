package metamodel

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// The library stubs are classifiers: a part definition named Parts::Part would specialize
// itself, and a walk that cuts a cycle shares nothing.
const sharedInheritedSource = `package Base {
		classifier Anything;
	}
	package Parts {
		classifier Part;
	}
	package P {
		part def General { in attribute source; out attribute result; attribute plain; }
		part def Keeps specializes General { attribute own; }
		part def Redefines specializes General { in attribute narrowed redefines source; }
		part def AlsoKeeps specializes General;
	}`

// sharedInheritedList reads the inherited features of a type the way a type without a
// semantic member table does: through the inherited memberships types share.
func sharedInheritedList(t *testing.T, evaluator *Evaluator, root *symbols.Scope, typeName string) ([]Value, []string) {
	t.Helper()
	typ := ElementOf(testSymbol(t, testSymbol(t, root, "P").Scope, typeName))
	features, ok := evaluator.structureInheritedValues(typ, "feature")
	if !ok {
		t.Fatalf("inherited features of %s are not computable", typeName)
	}
	var names []string
	for _, feature := range features {
		if feature.Kind == ElementValue && feature.Element.Symbol != nil {
			names = append(names, feature.Element.Symbol.Name)
		}
	}
	return features, names
}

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
		lists := map[string][]Value{}
		for _, typeName := range order {
			got := sharedInheritedNames(t, evaluator, root, typeName, "inheritedFeature")
			got = slices.DeleteFunc(got, func(name string) bool { return !slices.Contains(want["Keeps"], name) })
			if !slices.Equal(got, want[typeName]) {
				t.Errorf("read order %v: inheritedFeature of %s = %v, want %v", order, typeName, got, want[typeName])
			}
			list, names := sharedInheritedList(t, evaluator, root, typeName)
			if !slices.Equal(names, want[typeName]) {
				t.Errorf("read order %v: shared inherited features of %s = %v, want %v", order, typeName, names, want[typeName])
			}
			lists[typeName] = list
		}
		if &lists["Keeps"][0] != &lists["AlsoKeeps"][0] {
			t.Errorf("read order %v: Keeps and AlsoKeeps do not share one inherited feature list", order)
		}
		if &lists["Redefines"][0] == &lists["Keeps"][0] {
			t.Errorf("read order %v: Redefines shares the list it removes a feature from", order)
		}
		if shared := len(evaluator.structureInheritedCandidates); shared != 1 {
			t.Errorf("read order %v: %d supertype lists on file, want the one the three types specialize", order, shared)
		}
		for typeName, directed := range map[string][]string{"Keeps": {"source", "result"}, "Redefines": {"narrowed", "result"}} {
			if got := sharedInheritedNames(t, evaluator, root, typeName, "directedFeature"); !slices.Equal(got, directed) {
				t.Errorf("read order %v: directedFeature of %s = %v, want %v", order, typeName, got, directed)
			}
		}
	}
}
