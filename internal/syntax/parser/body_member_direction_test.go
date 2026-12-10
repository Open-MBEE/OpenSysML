package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// noKind marks a row whose member is written with no kind keyword.
const noKind = ast.UsageKind(-1)

// A body declares a referential, directed or `defined by` feature as any calculation body does;
// `in` alone before a name stays the body's parameter. The pilot parses each row so.
func TestBodyMemberWithReferenceOrDirection(t *testing.T) {
	for _, tc := range []struct {
		value string
		// params and members are what the body holds; -1 where the pilot refuses the text.
		params, members int
		direction       ast.FeatureDirection
		reference       bool
		kind            ast.UsageKind
	}{
		{"F({ ref a; 1 })", 0, 1, ast.DirNone, true, noKind},
		{"F({ ref a = y; a })", 0, 1, ast.DirNone, true, noKind},
		{"F({ ref attribute a = y; a })", 0, 1, ast.DirNone, true, ast.UsageAttribute},
		{"F({ ref part a; 1 })", 0, 1, ast.DirNone, true, ast.UsagePart},
		{"F({ ref a defined by T; a })", 0, 1, ast.DirNone, true, noKind},
		{"F({ out a; 1 })", 0, 1, ast.DirOut, false, noKind},
		{"F({ out a = y; 1 })", 0, 1, ast.DirOut, false, noKind},
		{"F({ out attribute a; 1 })", 0, 1, ast.DirOut, false, ast.UsageAttribute},
		{"F({ out ref a; 1 })", 0, 1, ast.DirOut, true, noKind},
		{"F({ inout a; 1 })", 0, 1, ast.DirInOut, false, noKind},
		{"F({ inout attribute a; 1 })", 0, 1, ast.DirInOut, false, ast.UsageAttribute},
		{"F({ in attribute a = y; a })", 0, 1, ast.DirIn, false, ast.UsageAttribute},
		{"F({ in attribute a; 1 })", 0, 1, ast.DirIn, false, ast.UsageAttribute},
		{"F({ in part a; 1 })", 0, 1, ast.DirIn, false, ast.UsagePart},
		{"F({ in ref part a; 1 })", 0, 1, ast.DirIn, true, ast.UsagePart},
		{"F({ in part; 1 })", 0, 1, ast.DirIn, false, ast.UsagePart},
		{"F({ in attribute a = y; out attribute b; a })", 0, 2, ast.DirIn, false, ast.UsageAttribute},
		{"F({ in k = y { ref a; out b; } k })", 1, 0, ast.DirNone, false, noKind},
		{"F({ in a; a })", 1, 0, ast.DirNone, false, noKind},
		{"F({ in ref a; 1 })", 1, 0, ast.DirNone, false, noKind},
		{"F({ in a defined by T; 1 })", 1, 0, ast.DirNone, false, noKind},
		{"F({ a defined by T; a })", 0, 1, ast.DirNone, false, noKind},
		{"F({ a [1] defined by T; a })", 0, 1, ast.DirNone, false, noKind},
		{"F({ a typed by T; a })", 0, 1, ast.DirNone, false, noKind},
		{"F({ a defined T; a })", -1, -1, ast.DirNone, false, noKind},
		{"F({ in; 1 })", -1, -1, ast.DirNone, false, noKind},
		{"F({ out; 1 })", -1, -1, ast.DirNone, false, noKind},
	} {
		t.Run(tc.value, func(t *testing.T) {
			p := newParser("package R { attribute def T; attribute y : ScalarValues::Integer; attribute z = " + tc.value + "; }")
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
			var body *ast.BodyExpr
			ast.Inspect(file, func(n ast.Node) bool {
				if b, ok := n.(*ast.BodyExpr); ok && body == nil {
					body = b
					return false
				}
				return true
			})
			if body == nil {
				t.Fatal("got no body expression")
			}
			if len(body.Params) != tc.params || len(body.Members) != tc.members {
				t.Fatalf("got %d parameters and %d members, want %d and %d", len(body.Params), len(body.Members), tc.params, tc.members)
			}
			if tc.members == 0 {
				return
			}
			member := body.Members[0]
			if m, ok := member.(*ast.Membership); ok {
				member = m.Member
			}
			usage, ok := member.(*ast.Usage)
			if !ok {
				t.Fatalf("got member %T, want a usage", member)
			}
			if usage.Direction != tc.direction || usage.IsReference != tc.reference || tc.kind != noKind && usage.Kind != tc.kind {
				t.Fatalf("got direction %v, reference %v, kind %v; want %v, %v, %v",
					usage.Direction, usage.IsReference, usage.Kind, tc.direction, tc.reference, tc.kind)
			}
		})
	}
}
