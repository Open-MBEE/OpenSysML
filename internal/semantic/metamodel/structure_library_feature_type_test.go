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

const libraryFeatureTypeModel = `package P {
	item def Command;
	part def Vehicle {
		item original : Command;
		item narrowed : Command = original as Command;
	}
}`

// libraryFeatureTypeReader reads libraryFeatureTypeModel through the symbol structure, its implied
// relationships included or left out.
func libraryFeatureTypeReader(t *testing.T, includeImplied bool) (*Evaluator, *SymbolStructure, *symbols.Scope) {
	t.Helper()
	const name = "library_feature_type.sysml"
	p := parser.New(source.New(name, []byte(libraryFeatureTypeModel)))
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
	e := New(resolver, model, Options{Structure: structure})
	return e, structure, testSymbol(t, index.DocumentRoot(name), "P").Scope
}

// libraryElementName is the qualified name of a library element a property names.
func libraryElementName(t *testing.T, structure *SymbolStructure, element Element) string {
	t.Helper()
	symbol := element.Symbol
	if symbol == nil {
		symbol, _ = structure.SymbolOf(element)
	}
	if symbol == nil {
		t.Fatalf("element %v names no symbol", element.Key())
	}
	return symbols.FQNOf(symbol)
}

// ownedMemberOf is the first owned member of owner that is of metaclass.
func ownedMemberOf(t *testing.T, e *Evaluator, owner Element, metaclass string) Element {
	t.Helper()
	for _, member := range valueElements(t, testProperty(t, e, owner, "Namespace", "ownedMember")) {
		if is, known := e.isMetaclass(member, metaclass); known && is {
			return member
		}
	}
	t.Fatalf("no owned %s", metaclass)
	return Element{}
}

// An operator expression is typed through its result, which subsets the result of the library
// function it invokes; the semantic model holds that library feature's types (KerML 8.3.3.3.4
// deriveFeatureType), so Expression::function (8.3.4.7.3 deriveExpressionFunction) is derived with
// the implied relationships read or not.
func TestFeatureTypeReadsThroughLibraryFeatures(t *testing.T) {
	t.Parallel()
	for _, includeImplied := range []bool{false, true} {
		name := "implied-free"
		if includeImplied {
			name = "implied-included"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e, structure, scope := libraryFeatureTypeReader(t, includeImplied)

			vehicle := testSymbol(t, scope, "Vehicle")
			narrowed := structure.ElementFor(testSymbol(t, vehicle.Scope, "narrowed"))
			cast := ownedMemberOf(t, e, narrowed, "OperatorExpression")
			function := testProperty(t, e, cast, "Expression", "function")
			if function.Kind != ElementValue || libraryElementName(t, structure, function.Element) != "BaseFunctions::as" {
				t.Errorf("the function of the cast = %#v, want BaseFunctions::as", function)
			}
		})
	}
}
