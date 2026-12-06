package metamodel

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

const impliedLibraryFeatureModel = `package P {
	item def Sig;
	part def Tank;
	part def Engine;
	part def Vehicle {
		part tank : Tank;
		part engine : Engine;
		message msg of Sig from tank to engine;
		message bare of Sig;
	}
	state def Machine {
		state s1;
		state s2;
		transition t first s1 accept Sig then s2;
	}
}`

// impliedLibraryFeatureReader reads impliedLibraryFeatureModel through the symbol structure, its
// implied relationships included or left out.
func impliedLibraryFeatureReader(t *testing.T, includeImplied bool) (*Evaluator, *SymbolStructure, *symbols.Scope) {
	t.Helper()
	const name = "implied_library_feature.sysml"
	p := parser.New(source.New(name, []byte(impliedLibraryFeatureModel)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	index := libs.NewModelIndex()
	index.AddDocumentWithKind(name, root, source.KindSysML)
	resolver := resolve.New(index)
	model := semantics.NewModel(resolver)
	if includeImplied {
		model.IncludeImpliedRelationships()
	}
	resolver.SetModel(model)
	resolver.ResolveDocument(name, root)
	structure := NewSymbolStructure(resolver, model)
	pkg := testSymbol(t, index.DocumentRoot(name), "P")
	return New(resolver, model, Options{Structure: structure}), structure, pkg.Scope
}

// elementNames is the qualified name of each element, read from the symbol it stands for.
func elementNames(t *testing.T, structure *SymbolStructure, elements []Element) []string {
	t.Helper()
	names := make([]string, 0, len(elements))
	for _, element := range elements {
		symbol := element.Symbol
		if symbol == nil {
			symbol, _ = structure.SymbolOf(element)
		}
		if symbol == nil {
			t.Fatalf("%#v stands for no symbol", element)
		}
		names = append(names, symbols.FQNOf(symbol))
	}
	return names
}

// An implied Subsetting or Redefinition targets a library feature whose chainings the semantic model answers,
// so an implied-included read (KerML 8.3.2.1) derives through it what an implied-free read does.
func TestImpliedIncludedReadsThroughLibraryFeatures(t *testing.T) {
	for _, includeImplied := range []bool{false, true} {
		name := "implied-free"
		if includeImplied {
			name = "implied-included"
		}
		t.Run(name, func(t *testing.T) {
			e, structure, scope := impliedLibraryFeatureReader(t, includeImplied)
			vehicle := testSymbol(t, scope, "Vehicle")
			msg := structure.ElementFor(testSymbol(t, vehicle.Scope, "msg"))

			// KerML 8.3.3.1.10 deriveTypeEndFeature: a message inherits the two ends of Flows::flows.
			for _, message := range []string{"msg", "bare"} {
				element := structure.ElementFor(testSymbol(t, vehicle.Scope, message))
				for _, property := range [][2]string{{"Type", "endFeature"}, {"Connector", "connectorEnd"}} {
					ends := elementNames(t, structure, valueElements(t, testProperty(t, e, element, property[0], property[1])))
					if len(ends) != 2 || ends[0] != "Flows::flows::source" || ends[1] != "Flows::flows::target" {
						t.Errorf("%s %s = %v, want Flows::flows::source and ::target", message, property[1], ends)
					}
				}
			}
			if inherited := valueElements(t, testProperty(t, e, msg, "Type", "inheritedFeature")); len(inherited) == 0 {
				t.Error("msg inherits no feature")
			}
			// KerML 8.3.4.9.2 deriveFlowSourceOutputFeature: a message's ends own no feature.
			for _, property := range []string{"sourceOutputFeature", "targetInputFeature"} {
				if value := testProperty(t, e, msg, "Flow", property); value.Kind != NullValue {
					t.Errorf("msg %s = %#v, want none", property, value)
				}
			}

			// KerML 8.3.3.1.10 deriveTypeFeature: a transition's own and inherited features.
			machine := testSymbol(t, scope, "Machine")
			transition := structure.ElementFor(testSymbol(t, machine.Scope, "t"))
			if features := valueElements(t, testProperty(t, e, transition, "Type", "feature")); len(features) == 0 {
				t.Error("transition t has no feature")
			}
		})
	}
}
