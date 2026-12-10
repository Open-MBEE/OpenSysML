package runtime

import (
	"strings"
	"testing"
)

// TestConstructorExpressionIsAValue: `new T(…)` evaluates to the object of T
// its arguments bind, and its arity is checked as a send's is.
func TestConstructorExpressionIsAValue(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	item def Foo { attribute v : Real; attribute w : Real; }
	attribute made : Real = new Foo(2.0, 3.0).w;
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for expr, want := range map[string]string{
		"new Foo(2.0).v":          "2.0",
		"new Foo(w = 3.0).w":      "3.0",
		"new Foo(2.0, 3.0).v + 1": "3.0",
		"made":                    "3.0",
	} {
		got, err := evalIn(t, ctx, scope, expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if FormatValue(got) != want {
			t.Errorf("%s = %s, want %s", expr, FormatValue(got), want)
		}
	}
	for expr, want := range map[string]string{
		"new Foo(1.0, 2.0, 3.0)":    "new Foo: self of Foo is answered by the runtime itself; a constructor cannot bind it",
		"new Missing(1.0)":          "new Missing: unresolved reference: Missing",
		"new Foo(v = 1.0, v = 2.0)": "new Foo: v is bound twice",
	} {
		_, err := evalIn(t, ctx, scope, expr)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want an error containing %q", expr, err, want)
		}
	}
}

// A data value is its own `self` (Base.kerml DataValue::self): `new T(v)` of a data
// type declaring no feature is v, which must be a T, and takes no argument past it.
func TestConstructorOfDataTypeBindsSelf(t *testing.T) {
	ctx := libraryContextOver(t, `
package Demo {
	private import ScalarValues::*;
	enum def Kinds { K1; K2; }
	attribute def Size :> Integer;
	attribute def Pair { attribute a : Integer; attribute b : Integer; }
	item def Box { attribute w : Integer; }
	attribute s : Size default new Size(4);
}`)
	scope := lookupOne(t, ctx.model.resolver.Index(), "Demo").Scope
	for expr, want := range map[string]string{
		"new Size(4)":                       "4",
		"new Size(4) + 1":                   "5",
		"new Size(self = 4)":                "4",
		"s":                                 "4",
		"new Kinds(Kinds::K1) == Kinds::K1": "true",
		"new Pair(1, 2).b":                  "2",
	} {
		got, err := evalIn(t, ctx, scope, expr)
		if err != nil {
			t.Errorf("%s: %v", expr, err)
			continue
		}
		if FormatValue(got) != want {
			t.Errorf("%s = %s, want %s", expr, FormatValue(got), want)
		}
	}
	for expr, want := range map[string]string{
		"new Size(4, 5)":              "new Size: new Size takes 1 argument(s), found 2",
		`new Size("x")`:               "new Size: self: ",
		"new Pair(1, 2, 3, 4)":        "new Pair: new Pair takes 3 argument(s), found 4",
		"new Pair(1, 2, new Pair(3))": "new Pair: self is the whole value, bound together with a feature of it",
		"new Box(1, 2)":               "new Box: self of Box is answered by the runtime itself; a constructor cannot bind it",
		"new Box(self = 2)":           "new Box: self of Box is answered by the runtime itself; a constructor cannot bind it",
	} {
		_, err := evalIn(t, ctx, scope, expr)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s = %v, want an error containing %q", expr, err, want)
		}
	}
}
