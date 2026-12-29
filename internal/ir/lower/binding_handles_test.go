package lower

import (
	"reflect"
	"testing"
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
