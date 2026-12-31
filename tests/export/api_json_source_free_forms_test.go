package export_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// Forms a graph that records no spelling reads back: "same" writes the same document again,
// "notDifferent" may refuse but never states another model, "notRefused" need only be written.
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
			sourceFreeFormReadBack(t, convert.Options{Interchange: true}, tc.file, tc.want, tc.model)
		})
	}
}

// An alias or an import takes a place of its own in a body, and a `then` or a `first a;` beside
// it keeps the member it sequences from and the place it is written at, under either id form.
func TestSuccessionsBesideAliasAndImportReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"alias before first":                             `package T { action s { action a; alias b for a; first a; } }`,
		"alias of another action before first":           `package T { action s { action a; action c; alias b for c; first a; } }`,
		"alias before first, then declaration":           `package T { action s { action a; alias b for a; first a; then action c; } }`,
		"alias after first":                              `package T { action s { action a; first a; alias b for a; } }`,
		"alias, then first of a name nothing declares":   `package T { action s { alias j for b; action b; first a; first b; } }`,
		"alias and first of a name nothing declares":     `package T { action s { action b; alias k for a; succession first a then b; first a; first b then b; } }`,
		"alias before a declared succession":             `package T { action s { action a; action c; alias b for a; first a then c; } }`,
		"alias of a definition ahead of the action":      `package T { part def P; action s { alias b for P; action a; first a; then action c; } }`,
		"alias of a definition last":                     `package T { part def P; action s { action a; first a; then action c; alias b for P; } }`,
		"alias before first start":                       `package T { action s { action a; alias b for a; first start; then a; } }`,
		"alias after a perform":                          `package T { action s { action a; perform a; alias b for a; first a; then done; } }`,
		"alias in an action definition":                  `package T { action def S { action a; alias b for a; first a; then action c; } }`,
		"alias between two starts":                       `package T { action s { action a; action c; succession first a then c; alias b for a; first c; } }`,
		"alias ahead of its target":                      `package T { action s { alias b for a; first a; action a; then c; action c; } }`,
		"two firsts around an alias":                     `package T { action s { action a; first a; then c; alias b for a; first a; action c; } }`,
		"alias before then":                              `package T { action s { action a; alias k for a; then b; action b; } }`,
		"alias before then declaration":                  `package T { action s { action a; alias k for a; then action b; } }`,
		"alias before then done":                         `package T { action s { action a; alias k for a; then done; } }`,
		"import ahead of first":                          `package T { action s { private import ScalarValues::*; action a; first a; } }`,
		"import ahead of first, then declaration":        `package T { action s { private import ScalarValues::*; action a; first a; then action c; } }`,
		"import after first":                             `package T { action s { action a; first a; private import ScalarValues::*; } }`,
		"import between action and first":                `package T { package Q { part def X; } action s { action a; private import Q::*; first a; then action c; } }`,
		"alias before a then":                            `package T { action s { action a; alias x for a; then action b; } }`,
		"alias before two thens":                         `package T { action s { action a; alias x for a; then action b; then action c; } }`,
		"alias between thens":                            `package T { action s { action a; then action b; alias x for b; then action c; } }`,
		"first member after an import":                   `package T { package Q { part def X; } action s { private import Q::*; action a; first a; then action c; } }`,
		"first twice after an import, then an alias":     `package T { package Q { part def X; } action s { private import Q::*; action a; first a; then action b; first a; then action c; alias z for b; first b; then action d; } }`,
		"first start twice and a member after an import": `package T { package Q { part def X; } action s { private import Q::*; first start; then action b; first start; then action c; action a; first a; then action e; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", model)
			})
		}
	}
}

// A `first a;` written ahead of `action a;` places nothing: an alias or an import between the two
// stays between them, and the members after them keep the places their names are derived from.
func TestForwardFirstBesideAliasAndImportReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const q = `package T { package Q { part def X; } action s { `
	for name, model := range map[string]string{
		"alias after a forward first":                      `package T { action s { first a; alias k for a; action a; } }`,
		"alias after a forward first, then declaration":    `package T { action s { first a; alias k for a; action a; then action c; } }`,
		"two aliases after a forward first":                `package T { action s { first a; alias k for a; alias j for a; action a; } }`,
		"aliases around a forward first":                   `package T { action s { alias k for a; first a; alias j for a; action a; } }`,
		"alias of a later action after a forward first":    `package T { action s { first a; alias k for b; action a; action b; } }`,
		"forward first after another action":               `package T { action s { action b; first a; alias k for a; action a; } }`,
		"forward first after first start":                  `package T { action s { first start; first a; alias k for a; action a; } }`,
		"forward first in an action definition":            `package T { action def S { first a; alias k for a; action a; } }`,
		"forward first in a nested action":                 `package T { action s { action n { first a; alias k for a; action a; } } }`,
		"import and alias around a forward first":          q + `private import Q::*; first a; alias k for a; action a; } }`,
		"forward first, action, then done":                 `package T { action s { first b; action c; action b; then done; } }`,
		"forward first, action, then declaration":          `package T { action s { first b; action c; action b; then action d; } }`,
		"forward first, import, then done":                 q + `first b; action c; private import Q::*; action b; then done; } }`,
		"forward first, import, then declaration":          q + `first b; action c; private import Q::*; action b; then action d; } }`,
		"forward first, fork, import, then done":           q + `first b; fork f; private import Q::*; action b; then done; } }`,
		"forward first, alias, then declaration":           `package T { action s { first b; action c; alias k for c; action b; then action d; } }`,
		"import after a forward first":                     q + `first a; private import Q::*; action a; } }`,
		"import after a forward first, another action":     q + `first a; private import Q::*; action a; action b; } }`,
		"import and alias after a forward first":           q + `first a; private import Q::*; alias k for a; action a; } }`,
		"first b then b after an action with a short name": `package T { action s { action a; action <b>; first b then b; } }`,
		"first b then b, short name, then declaration":     `package T { action s { action a; action <b>; first b then b; then action d; } }`,
		"succession first b then b, short name":            `package T { action s { action a; action <b>; succession first b then b; } }`,
		"then declaration after then done and an alias":    `package T { action s { action a; then done; alias k for a; then action b; } }`,
		"alias beside first b, then b, first b then a":     `package T { action s { action b; alias k for a; action a; first b; then b; first b then a; } }`,
		"alias beside first b, then b, first a then b":     `package T { action s { action b; alias k for a; action a; first b; then b; first a then b; } }`,
		"forward first of an action a then introduces":     `package T { action s { action a; first c; action b; then action c; } }`,
		"forward first of a then's action, alias":          `package T { action s { action a; alias k for b; first c; action b; then action c; } }`,
		"forward first of a then's action, first, alias":   `package T { action s { action a; first a; alias k for b; first c; action b; then action c; } }`,
		"forward first of a then's action, fork":           `package T { action s { action a; alias k for b; first c; fork b; then action c; } }`,
		"forward first of a then's action, two firsts":     `package T { action s { action c; action b; first a; first c; then action a; } }`,
		"forward first of a then's action, then done":      `package T { action s { action a; alias k for b; first c; action b; then action c; then done; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", model)
			})
		}
	}
}

// After `then done;` no member is left to sequence from, so a `then` leaves the member it names or
// introduces; under UUID ids it reads back as written.
func TestThenAfterThenDoneReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"then done, then declaration":                  `package T { action s { action a; then done; then action b; } }`,
		"then done, then two declarations":             `package T { action s { action a; then done; then action b; then action c; } }`,
		"then declaration, then done, then two others": `package T { action s { action a; then action c; then done; then action b; then action d; } }`,
		"then done, alias, then declaration":           `package T { action s { action a; then done; alias k for a; then action b; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: export.IDUUID}, "m.sysml", "same", model)
		})
	}
	for name, model := range map[string]string{
		"forward first, then done, declaration": `package T { action s { first a; then done; action a; first a; } }`,
		"then done, then a short-named action":  `package T { action s { fork a; first b; action <b>; then done; then b; } }`,
		"then done, declaration, first start":   `package T { action s { action a; then done; action c; first start; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: export.IDQualifiedName}, "m.sysml", "same", model)
		})
	}
	for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
		t.Run("then an action named done with "+form, func(t *testing.T) {
			t.Parallel()
			sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same",
				`package T { action s { action done; action a; then done; action b; } }`)
		})
	}
	t.Run("then done, then a name, then declaration", func(t *testing.T) {
		t.Parallel()
		sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: export.IDQualifiedName}, "m.sysml", "same",
			`package T { action s { action b; first start; then done; then b; then action e; } }`)
	})
}

// A succession written with both ends keeps them after a member that states only a short name.
func TestSuccessionFromShortNamedMemberReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"first b then a":                      `package T { action s { action a; action <b>; first b then a; } }`,
		"first b then a, import":              `package T { action s { action a; action <b>; private import ScalarValues::*; first b then a; } }`,
		"succession first b then a":           `package T { action s { action a; action <b>; succession first b then a; } }`,
		"first b then b, then others":         `package T { action s { action a; action <b>; first b then b; first b then a; } }`,
		"first a then a":                      `package T { action s { action <a>; first a then a; } }`,
		"first a, first a then a":             `package T { action s { action <a>; first a; first a then a; } }`,
		"forward first a, first a then a":     `package T { action s { first a; action <a>; first a then a; } }`,
		"alias, first a then a":               `package T { action s { action <a>; alias k1 for a; first a then a; } }`,
		"first b then b in a state":           `package T { state s { state a; state <b>; succession first b then b; } }`,
		"first b then b in a definition":      `package T { action def S { action a; action <b>; succession first b then b; } }`,
		"first b then b in an occurrence":     `package T { occurrence def O { occurrence a; occurrence <b>; succession first b then b; } }`,
		"alias, first b then a":               `package T { action s { action a; action <b>; alias k1 for a; first b then a; } }`,
		"import, first a then b, declaration": `package T { package Q { part def X; } action s { action <a>; private import Q::*; first a then b; action b; } }`,
		"import, declaration, first a then b": `package T { package Q { part def X; } action s { action <a>; private import Q::*; action b; first a then b; } }`,
		"then done, then declaration, import": `package T { package Q { part def X; } action s { private import Q::*; action a; then done; then action b; } }`,
		"first start, then done, declaration": `package T { action s { first start; then done; then action a; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+"/"+form, func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", model)
			})
		}
	}
}

// Known limits: a succession whose source is another member than the one a `then` would sequence
// from has no notation yet, so the graph is refused and never written as another succession.
func TestSuccessionsWithNoNotationAreRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	const q = `package T { package Q { part def X; } action s { `
	for name, model := range map[string]string{
		"then naming the action before it":                      `package T { action s { action a; action b; then b; } }`,
		"then naming the short-named action before it":          `package T { action s { action a; action <b>; then b; } }`,
		"then naming the action before it, first ahead":         `package T { action s { first a; action b; action a; then a; } }`,
		"then naming the action before it, after a first":       `package T { action s { action c; first a then c; action a; then a; } }`,
		"then naming the action before it, after an import":     q + `action a; private import Q::*; action b; then b; } }`,
		"then naming the action a then introduces":              `package T { action s { action a; first b; then action b; then b; } }`,
		"then naming the action a then introduces, first start": `package T { action s { first start; first a; then action a; then a; } }`,
		"then naming the action a then introduces, import":      q + `private import Q::*; first a; then action a; then a; } }`,
		"then naming the action before it, alias later":         `package T { action s { action a; action b; then b; alias k for a; then action c; } }`,
		"then naming its action after first a then done":        `package T { action s { action a; first a then done; action b; then b; } }`,
		"then naming its action after first then done, import":  q + `action a; first a then done; private import Q::*; action b; then b; } }`,
		"then naming its action, first then done, import last":  q + `action a; first a then done; action b; then b; private import Q::*; } }`,
		"then naming the action a perform names":                `package T { action s { perform b; action b; then b; } }`,
		"then naming the action a perform names, first ahead":   `package T { action s { first b; perform b; action b; then b; } }`,
		"then naming the action a perform names, firsts after":  `package T { action s { perform b; action b; then b; first start; first b; } }`,
		"then naming the action a perform names, first then":    `package T { action s { perform a; action a; then a; first start then a; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				options := convert.Options{Interchange: true, ID: id}
				doc, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("to the interchange form: %v", err)
				}
				back, _, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
				if err == nil {
					t.Fatalf("the limit no longer holds; move the row to a read-back test\n%s", back)
				}
				if !strings.Contains(err.Error(), "which is another member of this body") {
					t.Errorf("refused for another reason: %v", err)
				}
			})
		}
	}
}

// A succession end written with a qualified name reaches the action of the enclosing body past a
// `first` of the same name in its own body, and is read back with that name.
func TestSuccessionEndQualifiedPastAFirstOfItsNameReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"first b, first T::b then done":       `package T { action b; action s { first b; first T::b then done; } }`,
		"first T::b then done, first b":       `package T { action b; action s { first T::b then done; first b; } }`,
		"first b, succession first T::b then": `package T { action a; action b; action s { first b; succession first T::b then a; } }`,
		"named succession then T::b":          `package T { action a; action b; action s { first b; succession link first a then T::b; } }`,
		"named succession first T::b":         `package T { action a; action b; action s { succession link first T::b then a; first b; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", model)
			})
		}
	}
}

// Known limit: a succession end naming an action of an outer body beside a `first` of that name in
// its own body has no spelling that reads back as the outer action, so the graph is refused and never
// written with the name the `first` takes.
func TestSuccessionEndBesideAFirstOfItsNameIsRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"first b then done, first b":       `package T { action b; action s { first b then done; first b; } }`,
		"first b, first b then done":       `package T { action b; action s { first b; first b then done; } }`,
		"member ahead":                     `package T { action b; action s { action c; first b then done; first b; } }`,
		"succession first b then a":        `package T { action a; action b; action s { succession first b then a; first b; } }`,
		"first b, succession first b then": `package T { action a; action b; action s { first b; succession first b then a; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				options := convert.Options{Interchange: true, ID: id}
				doc, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("to the interchange form: %v", err)
				}
				back, _, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
				if err == nil {
					t.Fatalf("the limit no longer holds; move the row to a read-back test\n%s", back)
				}
				if !strings.Contains(err.Error(), "a member of another body") {
					t.Errorf("refused for another reason: %v", err)
				}
			})
		}
	}
}

// Known limit: `then done;` ahead of a member the body names `done` reaches that member, which no
// notation written before its declaration names, so the graph is refused.
func TestThenDoneAheadOfAMemberNamedDoneIsRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	for name, model := range map[string]string{
		"action named done":           `package T { action s { action a; then done; action done; } }`,
		"fork named done, then join":  `package T { action s { first d; then done; fork done; then join <d>; } }`,
		"fork named done, first done": `package T { action s { first d; then done; first done; fork done; then join d; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				options := convert.Options{Interchange: true, ID: id}
				doc, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("to the interchange form: %v", err)
				}
				back, _, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
				if err == nil {
					t.Fatalf("the limit no longer holds; move the row to a read-back test\n%s", back)
				}
				if !strings.Contains(err.Error(), "does not read back as") {
					t.Errorf("refused for another reason: %v", err)
				}
			})
		}
	}
}

// A `first start;` written again takes the place it is written at, and so does what follows it.
func TestRepeatedFirstStartReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const q = `package T { package Q { part def X; } action s { `
	const repeated = `first start; then action b; first start; first a; then action c; `
	for name, model := range map[string]string{
		"first a after a repeated first start":                `package T { action s { action a; ` + repeated + `} }`,
		"repeated first start after an import":                q + `private import Q::*; action a; ` + repeated + `} }`,
		"repeated first start, import after the action":       q + `action a; private import Q::*; ` + repeated + `} }`,
		"repeated first start, import last":                   q + `action a; ` + repeated + `private import Q::*; } }`,
		"repeated first start after an alias":                 `package T { action s { action a; alias k for a; ` + repeated + `} }`,
		"repeated first start, alias last":                    `package T { action s { action a; ` + repeated + `alias k for a; } }`,
		"repeated first start after an import and alias":      q + `private import Q::*; action a; alias k for a; ` + repeated + `} }`,
		"two first start, forward first":                      `package T { action s { first start; first start; first a; action a; } }`,
		"repeated first start, forward first":                 `package T { action s { first start; then action a; first start; first b; action b; } }`,
		"repeated first start, forward first of a short name": `package T { action s { first start; then action a; first start; first b; action <b>; } }`,
		"first a after each first start":                      `package T { action s { first start; first a; then action a; first start; first a; } }`,
	} {
		for form, id := range map[string]export.IDForm{"qualified names": export.IDQualifiedName, "uuids": export.IDUUID} {
			t.Run(name+" with "+form, func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", model)
			})
		}
	}
}

// A `first` of a name its body does not declare takes the place it is written at each time it is
// written, a `then` declaration after a `first a then done;` sequences from what is written before
// that, and a `then done;` after a `first done …;` names that end and takes no place for a node.
func TestRepeatedFirstAndFirstDoneReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const outer = `package T { action a; action b; `
	both := []export.IDForm{export.IDQualifiedName, export.IDUUID}
	names, uuids := both[:1], both[1:]
	for _, tc := range []struct {
		name, model string
		ids         []export.IDForm
	}{
		{"first a, first b, first a", `package T { action s { first a; first b; first a; } }`, both},
		{"first a around an alias of it", `package T { action s { first a; alias k for a; first a; } }`, both},
		{"first a three times, then first b", `package T { action s { first a; first a; first a; first b; } }`, both},
		{"first a around a first of a member", `package T { action s { action b; first a; first b; first a; } }`, uuids},
		{"first a twice ahead of a first of a member", `package T { action s { action b; first a; first a; first b; } }`, uuids},
		{"first a around a first of another name", `package T { action s { action b; first a; first c; first a; } }`, both},
		{"first a around a forward first's declaration", `package T { action s { first b; first a; action b; first a; } }`, uuids},
		{"first a twice ahead of a declaration", `package T { action s { first a; first a; action b; first b; } }`, uuids},
		{"first a twice after an alias and its target", `package T { action s { alias j for b; action b; first a; first a; } }`, both},
		{"first a twice after an alias of it", `package T { action s { action b; alias k for a; first a; first a; } }`, both},
		{"first of an outer action around another", outer + `action s { first a; first b; first a; } }`, both},
		{"first of an outer action in a definition", outer + `action def S { first a; first b; first a; } }`, both},
		{"first of an outer action three times", outer + `action s { first a; first a; first a; first b; } }`, both},
		{"first of an outer action twice, then a member", outer + `action s { action c; first a; first a; first c; } }`, uuids},
		{"first of an outer action around a member", outer + `action s { action c; first a; first c; first a; } }`, uuids},
		{"first of an outer action in a nested body", outer + `action s { action n { first a; first b; first a; } } }`, both},
		{"first of an outer action twice after an alias", outer + `action s { action c; alias k for c; first a; first a; } }`, both},
		{"then declaration after first a then done", `package T { action s { first start; then done; first a then done; then action a; } }`, names},
		{"then declaration after first b then done", `package T { action s { action b; first start; then done; first b then done; then action a; } }`, names},
		{"then declaration after first a then done, then done", `package T { action s { first start; then done; first a then done; then action a; then done; } }`, names},
		{"then declaration after a chain and first a then done", `package T { action s { first start; then action b; then done; first a then done; then action a; } }`, names},
		{"first done then c ahead of then done", `package T { action s { action c; first done then c; then done; } }`, both},
		{"first done then a forward member", `package T { action s { first done then b; action b; then done; } }`, both},
		{"first done then done ahead of then done", `package T { action s { action c; first done then done; then done; } }`, both},
		{"first done ahead of then done and an action named done", `package T { action s { first done then b; action b; then done; action done; } }`, both},
		{"first done ahead of then done and a then declaring done", `package T { action s { first done then b; action b; then done; then action done; } }`, both},
		{"first done after a chain, action named done last", `package T { action s { first start; then action a; first done then a; then done; action done; } }`, both},
		{"perform done ahead of then done", `package T { action s { perform done; action d; then done; } }`, both},
		{"then done ahead of first done then start", `package T { action s { first start; then done; first done then start; action e; then done; } }`, names},
		{"succession first done ahead of then done", `package T { action s { succession first done then c; action c; then done; } }`, both},
		{"first done ahead of a fork and then done", `package T { action s { first b; first done; fork b; then done; } }`, both},
		{"first done ahead of an action and then done", `package T { action s { first done; action b; then done; } }`, both},
		{"done ahead of an action and then done", `package T { action s { done; action b; then done; } }`, both},
		{"first done then b after perform done", `package T { action b; action s { perform done; first done then b; } }`, both},
		{"first done then b after perform done, then done", `package T { action b; action s { perform b; perform done; first done then b; then done; } }`, both},
		{"named succession from done ahead of then done", `package T { action s { action a; succession link first done then a; action x; then done; action y; } }`, both},
		{"named succession from done ahead of its target and then done", `package T { action s { succession link first done then a; action a; then done; action x; } }`, both},
		{"then declaration after a first of an undeclared name", `package T { action s { first a; first b; then action a; } }`, both},
		{"then declaring done after a first of an undeclared name", `package T { action s { first done; first b; then action done; } }`, both},
		{"then declaring done beside an outer action named done", `package T { action done; action s { first done; first b; then action done; } }`, both},
	} {
		for _, id := range tc.ids {
			t.Run(fmt.Sprintf("%s with %v", tc.name, id), func(t *testing.T) {
				t.Parallel()
				sourceFreeFormReadBack(t, convert.Options{Interchange: true, ID: id}, "m.sysml", "same", tc.model)
			})
		}
	}
}

// sourceFreeFormReadBack converts the model to the interchange form, reads the notation back and
// converts that again, holding the two documents to want.
func sourceFreeFormReadBack(t *testing.T, options convert.Options, file, want, model string) {
	t.Helper()
	doc, err := convert.ConvertWith(file, []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	back, language, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
	if err != nil {
		if want != "notDifferent" {
			t.Errorf("refused: %v", err)
		}
		return
	}
	again, err := convert.ConvertWith("m."+language, back, convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
	}
	if !bytes.Equal(doc, again) && want != "notRefused" {
		t.Errorf("the notation read back states a different model\n%s", back)
	}
}
