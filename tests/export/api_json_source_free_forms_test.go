package export_test

import (
	"bytes"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// Forms a graph that records no spelling reads back. "same" requires the notation to write the
// same document again; "notDifferent" allows a refusal by name but never another model, where two
// features share the segment's name; "notRefused" requires only that the notation is written.
func TestSourceFreeFormsReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, file, want, model string }{
		{"transition: named transition", "m.sysml", "same", `package T { state def Base { state on; state off; } state s : Base { state :>> on; transition t first on then off; state :>> off; } }`},
		{"transition: named transition with accept", "m.sysml", "same", `package T { attribute def Sig; state def Base { state on; state off; } state s : Base { state :>> on; transition t first on accept Sig then off; state :>> off; } }`},
		{"transition: named guarded succession", "m.sysml", "same", `package T { action def Base { action a; action b; } action s : Base { attribute g : ScalarValues::Boolean; action :>> a; succession t first a if g then b; action :>> b; } }`},
		{"transition: unnamed guarded first", "m.sysml", "same", `package T { action def Base { action a; action b; } action s : Base { attribute g : ScalarValues::Boolean; action :>> a; first a if g then b; action :>> b; } }`},
		{"transition: named transition with guard", "m.sysml", "same", `package T { state def Base { state on; state off; } state s : Base { attribute g : ScalarValues::Boolean; state :>> on; transition t first on if g then off; state :>> off; } }`},
		{"transition: named transition with effect", "m.sysml", "same", `package T { state def Base { state on; state off; } state s : Base { state :>> on; transition t first on do action x then off; state :>> off; } }`},
		{"transition: in a definition", "m.sysml", "same", `package T { state def Base { state on; state off; } state def D :> Base { state redefines on; transition t first on then off; state redefines off; } }`},
		{"transition: transition with a body", "m.sysml", "same", `package T { state def Base { state on; state off; } state def B2 :> Base { state :>> on; transition t first on then off { doc /* x */ } state :>> off; } }`},
		{"transition: unnamed member that performs", "m.sysml", "same", `package T { action p; action e0; action s { attribute g : ScalarValues::Boolean; perform p; first p if g then e; action e; } }`},
		{"transition: unnamed exhibited state", "m.sysml", "same", `package T { state q; state m { attribute def Sig; exhibit q; transition t first q accept Sig then b; state b; } }`},
		{"transition: unnamed accept transition", "m.sysml", "same", `package T { state def Base { state on; state off; } state s : Base { state :>> on; accept after 5 [SI::s] then off; state :>> off; } }`},
		{"transition: named succession after perform", "m.sysml", "same", `package T { action p; action s { attribute g : ScalarValues::Boolean; perform p; succession t first p if g then e; action e; } }`},
		{"transition: two transitions", "m.sysml", "same", `package T { state def Base { state on; state off; } state s : Base { state :>> on; transition t first on then off; transition u first on then off; state :>> off; } }`},
		{"transition: redefined decide", "m.sysml", "same", `package T { action def B { decide a; } action s : B { attribute g : ScalarValues::Boolean; attribute def S; action :>> a; transition t first a accept S then e; action e; } }`},
		{"transition: redefined state with a body", "m.sysml", "same", `package T { state def B { state on { state sub; } state off; } state s : B { state :>> on { state x; } transition t first on then off; } }`},
		{"transition: self transition", "m.sysml", "same", `package T { state def B { state on; } state s : B { state :>> on; transition t first on then on; } }`},
		{"transition: two redefinitions in one member", "m.sysml", "same", `package T { state def B { state on; state off; } state s : B { state :>> on, off; transition t first on then off; } }`},
		{"alias: before a then", "m.sysml", "same", `package T { action s { action a; alias x for a; then action b; } }`},
		{"alias: before two thens", "m.sysml", "same", `package T { action s { action a; alias x for a; then action b; then action c; } }`},
		{"alias: between thens", "m.sysml", "same", `package T { action s { action a; then action b; alias x for b; then action c; } }`},
		{"alias: after filter", "m.sysml", "same", `package T { part def A; filter true; alias B for A; part b : B; }`},
		{"alias: before filter, target later", "m.sysml", "same", `package T { alias B for A; filter true; part def A; part b : B; }`},
		{"alias: two aliases", "m.sysml", "same", `package T { part def A; part def C; filter true; alias B for A; alias D for C; part b : B; }`},
		{"alias: two filters", "m.sysml", "same", `package T { part def A; filter true; filter false; part def C; alias B for A; }`},
		{"alias: after comment and filter", "m.sysml", "same", `package T { part def A; comment /* x */ filter true; alias B for A; doc /* y */ }`},
		{"alias: after import", "m.sysml", "same", `package T { package Q { part def X; } part def A; private import Q::*; alias B for A; part b : B; }`},
		{"alias: two aliases after import", "m.sysml", "same", `package T { package Q { part def X; } part def A; part def C; private import Q::*; part def D; alias B for A; alias E for D; }`},
		{"alias: target imported later", "m.sysml", "same", `package T { package Q { part def X; } package R { part def Y; } private import Q::*; alias B for Q; private import R::*; }`},
		{"alias: dependency and filter", "m.sysml", "same", `package T { part def A; filter true; dependency from A to T; alias B for A; }`},
		{"alias: two imports", "m.sysml", "same", `package T { package Q; package Q2; part def A; private import Q::*; private import Q2::*; alias B for A; }`},
		{"alias: alias before its target", "m.sysml", "same", `package T { package Q; alias B for A; private import Q::*; part def A; }`},
		{"alias: alias then import", "m.sysml", "same", `package T { package P { part def A; private import P2::*; } package P2 { part def Z; } alias N for P; private import N::*; }`},
		{"alias: view, after expose", "m.sysml", "same", `package T { private import Views::*; part def A; view v { part q; expose A; alias B for q; } }`},
		{"alias: view, between exposes", "m.sysml", "same", `package T { private import Views::*; part def A; part def Z; view v { expose A; part q; expose Z; alias B for q; } }`},
		{"alias: view, after filter", "m.sysml", "same", `package T { private import Views::*; part def A; view v { part q; filter true; alias B for q; } }`},
		{"alias: view definition, after filter", "m.sysml", "same", `package T { private import Views::*; part def A; view def V { part q; filter true; alias B for q; } }`},
		{"alias: import of an alias declared after a filter", "m.sysml", "same", `package T { package P { part def A; filter true; alias N for A; } private import P::N; part n : N; }`},
		{"chain tail: connect, one end", "m.sysml", "notDifferent", `package T { part def I1 { port m; } part def I2 { port m; } part def A { part x; } part a : A { part :>> x : I1, I2; } part b { port p; } connect a.x.I2::m to b.p; }`},
		{"chain tail: connect, both ends", "m.sysml", "notDifferent", `package T { part def I1 { port m; } part def I2 { port m; } part def A { part x; } part a : A { part :>> x : I1, I2; } connect a.x.I2::m to a.x.I2::m; }`},
		{"chain tail: connect inside and outside", "m.sysml", "notDifferent", `package T { part def I1 { port m; } part def I2 { port m; } part def A { part x; part y; } part a : A { part :>> x : I1, I2; part :>> y : I1, I2; connect x.I2::m to y.I1::m; connect x.I1::m to y.I2::m; } connect a.x.I2::m to a.y.I2::m; }`},
		{"chain tail: bind and subsets", "m.sysml", "notDifferent", `package T { part def I1 { part m { attribute v; } } part def I2 { part m { attribute v; } } part def A { part x; } part a : A { part :>> x : I1, I2; } part r { bind a.x.I1::m = a.x.I2::m; } part s :> a.x.I2::m; attribute t = a.x.I2::m.v; }`},
		{"kerml function import", "m.kerml", "notRefused", `package T {
    private import ScalarFunctions::*;
    private import BaseFunctions::ToString;
    expr totalMass: TotalMass { in mass; in sub; }
}`},
		{"kerml function import, one parameter", "m.kerml", "notRefused", `package T {
    private import ScalarFunctions::*;
    private import BaseFunctions::ToString;
    expr totalMass { in mass; }
}`},
		{"kerml result typed by an imported library type", "m.kerml", "notRefused", `package T {
    private import Base::Anything;
    function UnaryFunction {in x : Anything; return: Anything;}
    function apply {
        in expr fn : UnaryFunction;
        in value : Anything;
        return : Anything = fn(value);
    }
}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			options := convert.Options{Interchange: true}
			doc, err := convert.ConvertWith(tc.file, []byte(tc.model), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatalf("to the interchange form: %v", err)
			}
			back, language, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
			if err != nil {
				if tc.want != "notDifferent" {
					t.Errorf("refused: %v", err)
				}
				return
			}
			again, err := convert.ConvertWith("m."+language, back, convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
			}
			if !bytes.Equal(doc, again) && tc.want != "notRefused" {
				t.Errorf("the notation read back states a different model\n%s", back)
			}
		})
	}
}
