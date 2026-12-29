package lower

import (
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestBindingsAnswerNoDeclaration pins that a binding gives no reader the declaration it was
// lowered from: its readers take its Origin, Sym and Name.
func TestBindingsAnswerNoDeclaration(t *testing.T) {
	for _, retired := range []struct {
		record reflect.Type
		method string
	}{
		{reflect.TypeFor[PinBinding](), "Declared"},
		{reflect.TypeFor[PinBinding](), "At"},
		{reflect.TypeFor[Binding](), "Declared"},
	} {
		for _, typ := range []reflect.Type{retired.record, reflect.PointerTo(retired.record)} {
			if _, ok := typ.MethodByName(retired.method); ok {
				t.Errorf("%v answers %s, which hands a reader the syntax node the binding was lowered from", typ, retired.method)
			}
		}
	}
}

// TestPinBindingKeepsNoDeclaration pins that a pin binding holds no syntax node of the
// declaration it was lowered from, so nothing reads one after lowering.
func TestPinBindingKeepsNoDeclaration(t *testing.T) {
	record := reflect.TypeFor[PinBinding]()
	for i := range record.NumField() {
		field := record.Field(i)
		if field.Name == "decl" || field.Type == reflect.TypeFor[*ast.Usage]() {
			t.Errorf("PinBinding.%s holds %v, the declaration the binding was lowered from", field.Name, field.Type)
		}
	}
}

// TestClosedPinBindingCarriesItsDeclaredName pins the name the closed form writes for a pin
// binding: a pin's own name for its value, the redefined feature's for an unnamed pin, and a
// `bind`'s name, "" for one without.
func TestClosedPinBindingCarriesItsDeclaredName(t *testing.T) {
	decl, scope, _ := inheritedActionDecl(t, `
		action def Toast { in b : Integer; in c : Integer; }
		action def A {
			in bread : Integer;
			attribute held : Integer;
			action toast : Toast { in b = bread; in :>> c = bread; }
			action other : Toast { in b; in c; }
			binding named bind other.b = bread;
			bind other.c = held;
		}`, "A")
	graph, err := ToActionGraph(decl, scope)
	if err != nil {
		t.Fatalf("lower A: %v", err)
	}
	art, err := graph.Closed()
	if err != nil {
		t.Fatalf("close A: %v", err)
	}
	type written struct {
		pin, name string
		fromValue bool
	}
	got := map[written]int{}
	for _, flow := range art.Flows {
		for _, b := range flow.Bindings {
			got[written{b.Pin, b.Name, b.FromValue}]++
		}
		for _, b := range flow.ValueBindings {
			got[written{b.Pin, b.Name, b.FromValue}]++
		}
	}
	want := map[written]int{
		{"b", "b", true}:      1,
		{"c", "c", true}:      1,
		{"b", "named", false}: 1,
		{"c", "", false}:      1,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the form names its pin bindings %v, want %v", got, want)
	}
}
