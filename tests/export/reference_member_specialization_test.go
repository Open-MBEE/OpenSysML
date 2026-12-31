package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A referenced include, perform, exhibit or assert states its typing, specializations
// and multiplicity after the reference; each comes back from the graph alone.
func TestReferenceMemberSpecializationPartComesBackFromTheGraphAlone(t *testing.T) {
	t.Parallel()
	members := []struct{ written, back string }{
		{written: "include n : U;"},
		{written: "include n :>> b;", back: "include n redefines b;"},
		{written: "include n [1] :>> b;", back: "include n [1] redefines b;"},
		{written: "include n : U [0..1] :> b;", back: "include n : U[0..1] subsets b;"},
		{written: "perform a0 : A [0..1] :> a0;", back: "perform a0 : A[0..1] subsets a0;"},
		{written: "exhibit s0 : S [0..1];", back: "exhibit s0 : S[0..1];"},
		{written: "assert c0 : C;"},
		{written: "assert P::c0 : C;", back: "assert c0 : C;"},
		{written: "assert not c0 [1] :> c0;", back: "assert not c0 [1] subsets c0;"},
		{written: "assert c0 : C [0..1] { }", back: "assert c0 : C[0..1] {"},
		{written: "constraint g {\n            assert c0 : C;\n        }", back: "assert c0 : C;"},
		{written: "constraint g {\n            assert not c0 [1] subsets c0;\n        }", back: "assert not c0 [1] subsets c0;"},
		{written: "constraint g {\n            assert c0 : C ordered;\n        }", back: "assert c0 : C ordered;"},
		{written: "constraint g {\n            assert c0 ordered : C;\n        }", back: "assert c0 : C ordered;"},
		{written: "constraint g {\n            assert not c0 nonunique;\n        }", back: "assert not c0 nonunique;"},
		{written: "calc m {\n            assert c0 : C ordered nonunique;\n            1\n        }", back: "assert c0 : C ordered nonunique;"},
		{written: "constraint g {\n            assert c0 : C nonunique;\n        }", back: "assert c0 : C nonunique;"},
		{written: "constraint g {\n            assert c0 : C ordered nonunique;\n        }", back: "assert c0 : C ordered nonunique;"},
		{written: "calc m {\n            assert c0 ordered : C;\n            1\n        }", back: "assert c0 : C ordered;"},
		{written: "calc m {\n            assert c0 ordered;\n            1\n        }", back: "assert c0 ordered;"},
		{written: "assert constraint d : C;"},
	}
	for _, member := range members {
		t.Run(member.written, func(t *testing.T) {
			src := "package P {\n    use case def U;\n    action def A;\n    state def S;\n    constraint def C;\n    use case b : U;\n    use case n :> b;\n    action a0 : A;\n    state s0 : S;\n    constraint c0 : C;\n    part base {\n        include b;\n        perform a0;\n        exhibit s0;\n    }\n    part site :> base {\n        " + member.written + "\n    }\n}\n"
			turtle, err := convert.Convert("m.sysml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle: %v", err)
			}
			back, err := convert.Convert("m.ttl", withoutTriples(t, turtle, "sysx:sourceText"), convert.FormatTurtle, convert.FormatSysML)
			if err != nil {
				t.Fatalf("back to notation: %v", err)
			}
			want := member.back
			if want == "" {
				want = member.written
			}
			if !strings.Contains(string(back), want) {
				t.Fatalf("the member should come back as `%s`:\n%s", want, back)
			}
			again, err := convert.Convert("m.sysml", back, convert.FormatSysML, convert.FormatTurtle)
			if err != nil {
				t.Fatalf("to turtle again: %v", err)
			}
			if first, second := withoutTriples(t, turtle, "sysx:sourceText"), withoutTriples(t, again, "sysx:sourceText"); string(second) != string(first) {
				t.Errorf("the second hop changed the graph\n--- first ---\n%s\n--- second ---\n%s", first, second)
			}
		})
	}
}
