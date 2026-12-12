package metamodel

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// An association's relatedType is the types of its ends in end order, its sourceType the first
// and its targetType the distinct rest (KerML 8.3.4.4.2).
func TestSymbolStructureDerivesAnAssociationsTypesFromItsEnds(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "associations.kerml", `package P {
	class C;
	struct S;
	assoc Pair { end feature a : C; end feature b : S; }
	assoc Inherited specializes Pair;
	assoc Loop { end feature x : C; end feature y : C; }
	assoc struct Mixed { end feature c : C; end feature s : S; end feature t : S; }
	assoc Unary { end feature only : C; }
	feature notAnAssociation : C;
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	scope := testSymbol(t, root, "P").Scope
	c := structure.ElementFor(testSymbol(t, scope, "C"))
	s := structure.ElementFor(testSymbol(t, scope, "S"))
	same := func(got []Value, want ...Element) bool {
		if len(got) != len(want) {
			return false
		}
		for i := range want {
			if got[i].Kind != ElementValue || !sameStructureElement(got[i].Element, want[i], structure) {
				return false
			}
		}
		return true
	}
	for _, tc := range []struct {
		name            string
		related, target []Element
	}{
		{"Pair", []Element{c, s}, []Element{s}},
		{"Inherited", []Element{c, s}, []Element{s}},
		{"Loop", []Element{c, c}, []Element{c}},
		{"Mixed", []Element{c, s, s}, []Element{s}},
		{"Unary", []Element{c}, nil},
	} {
		association := structure.ElementFor(testSymbol(t, scope, tc.name))
		if got := testProperty(t, e, association, "Association", "relatedType"); !same(got.Values, tc.related...) {
			t.Errorf("%s.relatedType = %v, want %v", tc.name, got, tc.related)
		}
		if got := testProperty(t, e, association, "Association", "sourceType"); !same([]Value{got}, tc.related[0]) {
			t.Errorf("%s.sourceType = %v, want %v", tc.name, got, tc.related[0])
		}
		if got := testProperty(t, e, association, "Association", "targetType"); got.Kind != SequenceValue || !same(got.Values, tc.target...) {
			t.Errorf("%s.targetType = %v, want %v", tc.name, got, tc.target)
		}
	}
	feature := structure.ElementFor(testSymbol(t, scope, "notAnAssociation"))
	for _, property := range []string{"relatedType", "sourceType", "targetType"} {
		if got, ok := e.Property(feature, "Association", property); ok {
			t.Errorf("a Feature answers Association::%s as %v", property, got)
		}
	}
}

// carriersOf collects the elements of exactly metaclass that scope's members own, at any depth.
func carriersOf(e *Evaluator, structure *SymbolStructure, scope *symbols.Scope, metaclass string) []Element {
	var out []Element
	seen := map[*symbols.Symbol]bool{}
	var visit func(sym *symbols.Symbol)
	visit = func(sym *symbols.Symbol) {
		if sym == nil || seen[sym] {
			return
		}
		seen[sym] = true
		element := structure.ElementFor(sym)
		if class, known := structure.Metaclass(element); known && class == metaclass {
			out = append(out, element)
		}
		for _, relationship := range e.model.OwnedRelationships(sym) {
			visit(relationship)
			owned, _ := e.model.ReflectiveElements(relationship, "ownedRelatedElement")
			for _, element := range owned {
				visit(element)
			}
		}
	}
	for _, member := range scope.Members() {
		visit(member)
	}
	return out
}

// A constructor's arguments follow the features of the type it instantiates, not the order they
// are written in (KerML 8.3.4.8.3), and a literal is always model-level evaluable (8.3.4.8.10).
func TestSymbolStructureDerivesConstructorArgumentsAndLiteralEvaluability(t *testing.T) {
	evaluator, root := newTestEvaluatorWithIndex(t, libs.NewModelIndex(), "constructors.sysml", `package P {
	private import ScalarValues::*;
	attribute def Pair { attribute left : Integer; attribute right : String; }
	attribute positional = new Pair(1, "a");
	attribute named = new Pair(right = "b", left = 2);
	attribute flag = true;
}`)
	structure := NewSymbolStructure(evaluator.resolver, evaluator.model)
	e := New(evaluator.resolver, evaluator.model, Options{Structure: structure})
	constructors := carriersOf(e, structure, root, "ConstructorExpression")
	if len(constructors) != 2 {
		t.Fatalf("found %d ConstructorExpressions, want two", len(constructors))
	}
	for _, constructor := range constructors {
		arguments := testProperty(t, e, constructor, "ConstructorExpression", "argument")
		var classes []string
		for _, argument := range arguments.Values {
			class, _ := structure.Metaclass(argument.Element)
			classes = append(classes, class)
		}
		if !slices.Equal(classes, []string{"LiteralInteger", "LiteralString"}) {
			t.Errorf("ConstructorExpression::argument = %v, want the left then the right value", classes)
		}
		inherited := testProperty(t, e, constructor, "InstantiationExpression", "argument")
		if len(inherited.Values) != len(arguments.Values) {
			t.Errorf("InstantiationExpression::argument = %v, ConstructorExpression::argument = %v", inherited, arguments)
		}
		if got, ok := e.Property(constructor, "LiteralExpression", "isModelLevelEvaluable"); ok {
			t.Errorf("a ConstructorExpression answers LiteralExpression::isModelLevelEvaluable as %v", got)
		}
	}
	literals := 0
	for _, metaclass := range []string{"LiteralInteger", "LiteralString", "LiteralBoolean"} {
		for _, literal := range carriersOf(e, structure, root, metaclass) {
			literals++
			if got := testProperty(t, e, literal, "LiteralExpression", "isModelLevelEvaluable"); got.Kind != BooleanValue || !got.Boolean {
				t.Errorf("%s isModelLevelEvaluable = %v, want true", metaclass, got)
			}
			if got, ok := e.Property(literal, "ConstructorExpression", "argument"); ok {
				t.Errorf("a %s answers ConstructorExpression::argument as %v", metaclass, got)
			}
		}
	}
	if literals != 5 {
		t.Errorf("found %d literals, want five", literals)
	}
}
