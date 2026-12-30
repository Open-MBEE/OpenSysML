package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A return parameter keeps the prefix keywords written on it, as the same feature written with
// `out` does; its direction is `out` whichever was written.
func TestReturnParameterKeepsItsPrefix(t *testing.T) {
	declared := func(t *testing.T, member string) *ast.Usage {
		t.Helper()
		p := New(source.New("m.sysml", []byte("calc def C { "+member+" }")))
		root := p.ParseFile()
		if len(p.Diagnostics) > 0 {
			t.Fatalf("%s: %v", member, p.Diagnostics)
		}
		def := root.Members[0]
		if m, ok := def.(*ast.Membership); ok {
			def = m.Member
		}
		for _, node := range ast.DeclMembers(def) {
			if m, ok := node.(*ast.Membership); ok {
				node = m.Member
			}
			if u, ok := node.(*ast.Usage); ok {
				return u
			}
		}
		t.Fatalf("%s: no usage", member)
		return nil
	}
	type prefix struct {
		variation, individual, constant, reference, abstract, derived bool
		portion                                                       ast.PortionKind
	}
	of := func(u *ast.Usage) prefix {
		return prefix{u.IsVariation, u.IsIndividual, u.IsConstant, u.IsReference, u.IsAbstract, u.IsDerived, u.Portion}
	}
	for _, words := range []string{"", "individual ", "snapshot ", "timeslice ", "variation ", "constant ", "ref ", "abstract ", "derived "} {
		returned, output := declared(t, "return "+words+"r : T;"), declared(t, "out "+words+"r : T;")
		if of(returned) != of(output) || (words != "" && of(returned) == prefix{}) {
			t.Errorf("return %sr: prefix %+v, `out` has %+v", words, of(returned), of(output))
		}
		if !returned.IsResult || returned.Direction != ast.DirOut || returned.ReturnDirection != ast.DirNone {
			t.Errorf("return %sr: result %v, direction %v, written %v", words, returned.IsResult, returned.Direction, returned.ReturnDirection)
		}
		if returned.IsIndividual && returned.IndividualKeyword.Len != len("individual") {
			t.Errorf("return %sr: keyword span %v", words, returned.IndividualKeyword)
		}
	}
	for written, want := range map[string]ast.Visibility{
		"": ast.VisibilityDefault, "public ": ast.VisibilityPublic, "protected ": ast.VisibilityProtected, "private ": ast.VisibilityPrivate,
	} {
		p := New(source.New("m.kerml", []byte("function F { "+written+"return r; }")))
		root := p.ParseFile()
		if len(p.Diagnostics) > 0 {
			t.Fatalf("%sreturn r: %v", written, p.Diagnostics)
		}
		def := root.Members[0]
		if m, ok := def.(*ast.Membership); ok {
			def = m.Member
		}
		got, node := ast.VisibilityDefault, ast.DeclMembers(def)[0]
		if m, ok := node.(*ast.Membership); ok {
			got, node = m.Visibility, m.Member
		}
		if u, ok := node.(*ast.Usage); !ok || !u.IsResult || got != want {
			t.Errorf("%sreturn r: %T with visibility %v, want a result with %v", written, node, got, want)
		}
	}
	for written, want := range map[string]ast.FeatureDirection{"in": ast.DirIn, "out": ast.DirOut, "inout": ast.DirInOut} {
		if u := declared(t, "return "+written+" r;"); u.ReturnDirection != want || u.Direction != ast.DirOut {
			t.Errorf("return %s r: written %v, direction %v", written, u.ReturnDirection, u.Direction)
		}
	}
}
