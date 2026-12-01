package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A body declares a feature with no kind keyword wherever a name is followed by what no result
// continues with; `a : T;` opening the body stays the shorthand parameter. The pilot parses each row so.
func TestBodyMemberWithNoKind(t *testing.T) {
	for _, tc := range []struct {
		value string
		// members is how many declarations the body holds; -1 where the pilot refuses the text.
		members int
	}{
		{"F({ a { attribute q = 1; } 1 })", 1},
		{"F({ a; a })", 1},
		{"F({ a; })", 1},
		{"F({ a = 1; a })", 1},
		{"F({ a := 1; a })", 1},
		{"F({ a default 1; a })", 1},
		{"F({ a :> y { } a })", 1},
		{"F({ a subsets y; a })", 1},
		{"F({ a :>> y; a })", 1},
		{"F({ a redefines y; 1 })", 1},
		{"F({ a ::> y; a })", 1},
		{"F({ a references y; 1 })", 1},
		{"F({ a : ScalarValues::Integer { } a })", 1},
		{"F({ a : ScalarValues::Integer = 1; a })", 1},
		{"F({ a [1] { } a })", 1},
		{"F({ a : ScalarValues::Integer default 1; a })", 1},
		{"F({ a : ScalarValues::Integer := 1; a })", 1},
		{"F({ a : ScalarValues::Integer :> y; a })", 1},
		{"F({ a : ScalarValues::Integer :>> y; a })", 1},
		{"F({ a : ScalarValues::Integer ::> y; a })", 1},
		{"F({ a : ScalarValues::Integer subsets y; a })", 1},
		{"F({ a : ScalarValues::Integer redefines y; a })", 1},
		{"F({ a : ScalarValues::Integer references y; a })", 1},
		{"F({ a : ScalarValues::Integer, ScalarValues::Real; 1 })", 1},
		{"F({ a : ScalarValues::Integer ordered; a })", 1},
		{"F({ a : ScalarValues::Integer[1..*] nonunique ordered; a })", 1},
		{"F({ a : ScalarValues::Integer default 1 { } a })", 1},
		{"F({ a ordered; a })", 1},
		{"F({ a nonunique; a })", 1},
		{"F({ a [1..*] ordered; a })", 1},
		{"F({ a [1..*] nonunique; a })", 1},
		{"F({ a [1..*] ordered nonunique = 1; a })", 1},
		{"F({ a ordered { attribute q = 1; } 1 })", 1},
		{"F({ a : ScalarValues::Integer[1]; a })", 0},
		{"F({ a : ScalarValues::Integer; b : ScalarValues::Integer; a + b })", 1},
		{"F({ a : ScalarValues::Integer; b : ScalarValues::Integer[1]; c : ScalarValues::Integer; a })", 2},
		{"F({ a = 1; b : ScalarValues::Integer; b })", 2},
		{"F({ in k; a : ScalarValues::Integer; a })", 1},
		{"F({ attribute q; a : ScalarValues::Integer; a })", 2},
		{"F({ a : ScalarValues::Integer; b : ScalarValues::Integer; })", 1},
		{"F({ a : ScalarValues::Integer; b : ScalarValues::Integer })", -1},
		{"F({ a ordered })", -1},
		{"F({ a : ScalarValues::Integer ordered })", -1},
		{"F({ a : ScalarValues::Integer default = 1; a })", 1},
		{"F({ a [1]; a })", 1},
		{"F({ a [1] = 1; a })", 1},
		{"F({ a { } })", 1},
		{"F({ a { in i; } 1 })", 1},
		{"F({ a = y { attribute q = 1; attribute s = q; } 1 })", 1},
		{"xs->collect { a; a }", 1},
		{"xs->collect { a = 1; a }", 1},
		{"xs->collect { a { } a }", 1},
		{"xs->collect { a : ScalarValues::Integer = 1; a }", 1},
		{"F({ a : ScalarValues::Integer; a })", 0},
		{"xs->collect { a : ScalarValues::Integer; a }", 0},
		{"F({ y })", 0},
		{"F({ y; })", 1},
		{"F({ y [1] })", 0},
		{"F({ a specializes y; 1 })", -1},
	} {
		t.Run(tc.value, func(t *testing.T) {
			p := newParser("package R { attribute y : ScalarValues::Integer; attribute z = " + tc.value + "; }")
			file := p.ParseFile()
			if tc.members < 0 {
				if len(p.Diagnostics) == 0 {
					t.Fatal("got no diagnostic, want the text refused")
				}
				return
			}
			if len(p.Diagnostics) != 0 {
				t.Fatalf("got diagnostics %v, want none", p.Diagnostics)
			}
			var got int
			ast.Inspect(file, func(n ast.Node) bool {
				if body, ok := n.(*ast.BodyExpr); ok {
					got += len(body.Members)
					return false
				}
				return true
			})
			if got != tc.members {
				t.Fatalf("got %d members, want %d", got, tc.members)
			}
		})
	}
}
