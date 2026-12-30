package passes

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestReturnParameterCountCountsInheritedOnes(t *testing.T) {
	const inherited = "inherited-return-parameter"
	for _, tt := range []struct {
		name, file, body string
		want             int
	}{
		{"function", "m.kerml", "function G :> F, H;", 1},
		{"specialization of one inheriting two", "m.kerml", "function G :> F, H; function K :> G;", 2},
		{"expression", "m.kerml", "expr e : F, H;", 1},
		{"predicate", "m.kerml", "predicate A { return r; } predicate B { return s; } predicate C :> A, B;", 1},
		{"unnamed", "m.kerml", "function A { return : ScalarValues::Integer; } function B { return : ScalarValues::Real; } function C :> A, B;", 1},
		{"redefined by a plain output", "m.kerml", "function G :> F { out x redefines r; }", 1},
		{"calc def", "m.sysml", "calc def A { return r; } calc def B { return s; } calc def C :> A, B;", 1},
		{"redefined usage of an unrelated type", "m.sysml", "calc def A { return r; } calc def B { return s; } part def P { calc c : A; } part def Q :> P { calc :>> c : B; }", 1},
		{"private override of another general", "m.kerml", "function X :> F { private return x; } function G :> X, F, H;", 1},
		{"private plain override of another general", "m.kerml", "function X :> F { private out x redefines r; } function G :> X, F, H;", 2},

		{"private return is not inherited", "m.kerml", "function X :> F { private return x; } function G :> X, H;", 0},
		{"private return of a direct general", "m.sysml", "calc def A { private return r; } calc def B { return s; } calc def C :> A, B;", 0},
		{"protected return is inherited", "m.kerml", "function X { protected return x; } function G :> X, H;", 1},
		{"private override leaves one", "m.kerml", "function X :> F { private return x; } function G :> X, F;", 0},
		{"own return redefines both", "m.kerml", "function G :> F, H { return q; }", 0},
		{"one general", "m.kerml", "function G :> F; function K :> G;", 0},
		{"library result redefined by the declared one", "m.kerml", "function N; function G :> F, N; bool b { return t; } bool c :> b;", 0},
		{"diamond", "m.kerml", "function L :> F; function R :> F; function G :> L, R;", 0},
		{"one result redefines the other", "m.kerml", "function L :> F { return l; } function G :> L, F;", 0},
		{"explicit redefinition", "m.sysml", "calc def A { return r; } calc c : A { return :>> r; } calc d :> c;", 0},
		{"requirement defs share the library result", "m.sysml", "requirement def A; requirement def B; requirement def C :> A, B;", 0},
		{"override of a result no general passes on", "m.kerml", "function X :> F { private return x; } function V :> X { out y redefines F::r; } function G :> V, F, H;", 0},
		{"override of a hidden override", "m.kerml", "function X { return x; } function Y :> X { out y redefines x; } function Z :> Y { private out z redefines y; } function G :> Z, X, F { out w redefines Y::y; }", 2},
		{"override that redefines it only indirectly", "m.kerml", "function S :> F { return s redefines r; } function X :> S { private return x; } function Y :> X, F { out y redefines S::s; }", 0},
		{"override of another branch hidden on the way", "m.kerml", "function X :> F, H { private out x redefines H::s; } function Y :> X { return y; } function G :> H, Y { out g redefines F::r; }", 0},
		{"parameter at the position of one a general only inherits", "m.kerml", "function P { out a; } function Q :> P { return q redefines a; } function R :> P, Q; function S :> R { out b; }", 0},
		{"parameter at the position of one a general owns", "m.kerml", "function P { out a; } function Q :> P { return q redefines a; } function S :> P, Q { out b; }", 1},
		{"parameter at another position in the general that owns it", "m.kerml", "function P { out a; out b; } function Q :> P { return q redefines a; } function R :> P { return r redefines b; } function S :> P, Q, R { out c; }", 0},
		{"parameter shifted by a redefinition further up", "m.kerml", "function P { return p; out a; out b; } function Q :> P { return q redefines a; } function Q1 :> Q; function Q2 :> Q1; function R :> P { return r redefines b; } function R1 :> R; function R2 :> R1; function S :> P, Q2, R2 { out c; }", 0},
		{"parameter shifted after an in parameter", "m.kerml", "function P { in i; out a; out b; } function Q :> P { return q redefines a; } function R :> P { return r redefines b; } function S :> P, Q, R { in j; out c; }", 0},
		{"parameter shifted at the second position", "m.kerml", "function P { out a; out b; out c; } function Q :> P { return q redefines a; } function R :> P { return r redefines c; } function S :> P, Q, R { out d; out e; }", 0},
		{"parameter shifted beside another function's", "m.kerml", "function P { out a; out b; } function Q :> P { return q redefines a; } function R :> P { return r redefines b; } function S :> P, Q, R, F { out c; }", 1},
		{"parameter at the same position after an in parameter", "m.kerml", "function P { in i; out a; } function Q :> P { return q redefines a; } function S :> P, Q { in j; out c; }", 1},
		{"in parameter at the position of an out one", "m.kerml", "function P { out a; } function Q :> P { return q redefines P::a; } function R :> Q { return r redefines Q::q; } function S :> R, P { in b; }", 1},
		{"override of the first of two a general holds", "m.kerml", "function M :> H, F; function N :> H, M { return n; } function K :> H, N; function L :> H, K { return l redefines N::n; }", 4},
		{"override of the first of two, one named", "m.kerml", "function P { out a; return p; out b; out c; } function M :> F, P; function N :> M { return n redefines P::b; } function K :> N; function L :> P, K { return l redefines P::c; }", 3},
		{"return parameter hidden by an override of what it redefines", "m.kerml", "function P { out a; out b; } function Q :> P { return q redefines P::a; } function R :> P, Q; function V :> F, R { out v redefines P::a; } function W :> R, V { out w redefines V::v; }", 1},
		{"return parameter hidden by a private override", "m.kerml", "function P { out a; out b; } function Q { out c; } function R :> P { private out r redefines P::b; } function S :> P, Q, R { return s; } function V :> R, P { return v redefines P::a; out w redefines P::b; } function W :> Q, S, V { out x; }", 1},
		{"parameter that names another of the general's", "m.kerml", "function P { out a; out b; } function Q :> P { return q redefines a; } function S :> P, Q, F { out c redefines P::b; }", 0},
		{"override below a function left with none", "m.kerml", "function A :> F { out a redefines F::r; } function M :> F, A; function B :> A, M { return b; } function C :> B { out c redefines F::r; }", 2},
		{"no function", "m.kerml", "behavior A { out r; } behavior B { out s; } behavior C :> A, B;", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			prefix := ""
			if tt.file == "m.kerml" {
				prefix = "function F { return r; } function H { return s; } "
			}
			src := "package T { " + prefix + tt.body + " }"
			if got := countReturnCode(t, tt.file, src, inherited); got != tt.want {
				t.Errorf("%s: %d %s diagnostics, want %d", src, got, inherited, tt.want)
			}
		})
	}
}

// Each function of a chain redefines the results of all above it, by its clause and unstated alike.
func TestReturnParameterCountOfALongChain(t *testing.T) {
	src := strings.Builder{}
	src.WriteString("package T { function H { return s; } function F0 { return r0; }")
	const length = 64
	for i := 1; i <= length; i++ {
		fmt.Fprintf(&src, " function F%d :> F%d { return r%d redefines r%d; }", i, i-1, i, i-1)
	}
	fmt.Fprintf(&src, " function G :> F0, F%d; function K :> G, H; }", length)
	if got := countReturnCode(t, "m.kerml", src.String(), "inherited-return-parameter"); got != 1 {
		t.Errorf("%d inherited-return-parameter diagnostics, want 1", got)
	}
}

func TestReturnParameterDirectionIsOut(t *testing.T) {
	const code = "return-parameter-direction"
	for _, tt := range []struct {
		file, member string
		want         int
	}{
		{"m.kerml", "function F { return in s; }", 1},
		{"m.kerml", "function F { return inout s; }", 1},
		{"m.kerml", "function F { return in s = 1; }", 1},
		{"m.kerml", "expr e { return in : ScalarValues::Integer; }", 1},
		{"m.sysml", "calc def C { return in s; }", 1},
		{"m.sysml", "constraint def C { return inout s; }", 1},
		{"m.sysml", "calc c { private return in s; }", 1},
		{"m.kerml", "function F { return out s; }", 0},
		{"m.kerml", "function F { in a; return s; }", 0},
		{"m.sysml", "calc def C { return out s; }", 0},
		{"m.sysml", "calc def C { in a; inout b; return s; }", 0},
	} {
		if got := countReturnCode(t, tt.file, "package T { "+tt.member+" }", code); got != tt.want {
			t.Errorf("%s: %d %s diagnostics, want %d", tt.member, got, code, tt.want)
		}
	}
}

func countReturnCode(t *testing.T, file, src, code string) int {
	t.Helper()
	idx := newTestIndex()
	root := parser.New(source.New(file, []byte(src))).ParseFile()
	idx.AddDocument(file, root)
	idx.ExpandWildcardImports()
	return len(only(Analyze(file, root, nil, idx), code))
}
