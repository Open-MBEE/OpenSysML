package export_test

import (
	"bytes"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// Each row names its ids: 1 qualified-name, 2 UUID, 3 both. A row with refusal true is refused on develop
// and may stay refused, never written as another graph; the others read back to the same graph.
func TestQualifiedEndsAndMembersNamedDoneFromInterchange(t *testing.T) {
	for _, tc := range []struct {
		name, model string
		ids         int
		refusal     bool
	}{
		{"qualified end beside a first of the same name",
			`package T { action b; action s { first b; first T::b then done; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action b; action s { first T::b then done; first b; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { first b; first T::b then a; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { first b; first a then T::b; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { first b; action c; then T::b; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { first b; succession first T::b then T::a; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { succession link first a then T::b; first b; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { first b; succession link : L first T::b then T::a; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action s { first b; succession link[1] first T::b then T::a; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { action a; action b; action def S { first b; succession link first a then T::b; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { package P { action b; } action s { first b; first P::b then done; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { package P { action b; } action a; action s { first b; first a then P::b; } }`, 3, false},
		{"qualified end beside a first of the same name",
			`package T { package P { action b; } package R { action b; } action s { first b; first P::b then R::b; } }`, 3, false},
		{"succession named done ahead of then done",
			`package T { action s { action a; succession done first a then x; action x; then done; } }`, 3, false},
		{"succession named done ahead of then done",
			`package T { action s { action a; succession done first a then x; action x; then done; action y; } }`, 3, false},
		{"succession named done ahead of then done",
			`package T { action s { action a; succession done first a then a; action x; then done; } }`, 3, false},
		{"succession named done ahead of then done",
			`package T { action s { action a; succession done : L first a then a; action x; then done; } }`, 3, false},
		{"succession named done ahead of then done",
			`package T { action s { action a; succession done first a then a; action x; then done; then action y; } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action def Base; action s : Base { done; action c; then done; } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action def Base { action b; } action s : Base { done; action b; then done; } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action def Base; action def D :> Base { done; action c; then done; } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action r; action s :> r { done; action c; then done; } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action r; action s { action n :> r { done; action c; then done; } } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { part def P { action s :>> r { done; action c; then done; } } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action s :> Actions::actions { done; action c; then done; } }`, 3, false},
		{"done then done in a typed or specialized action",
			`package T { action s : Base { action a; done; action c; then done; } action def Base; }`, 2, false},
		{"done beside an action named done",
			`package T { action s { done; action done; then join done; } }`, 3, false},
		{"done beside an action named done",
			`package T { action def Base { action done; } action def D :> Base { first done; done; action a; then done; } }`, 1, false},
		{"a model develop refuses",
			`package T { action s { first done; then done; action c; then c; } }`, 3, true},
		{"a model develop refuses",
			`package T { action b; action s { first done; then done; action c; then c; } }`, 3, true},
		{"a model develop refuses",
			`package T { action def S { first done; then done; action c; then c; } }`, 3, true},
		{"a model develop refuses",
			`package T { action s { first done; then done; private import X::*; action c; then c; } }`, 3, true},
		{"a model develop refuses",
			`package T { action def Base; action s : Base { done; then done; } }`, 3, true},
		{"a model develop refuses",
			`package T { action <b>; action s { first b; first b; succession first b then a; } }`, 2, true},
		{"a model develop refuses",
			`package T { action s { action b; first c; then join b; first c; } }`, 2, true},
		{"a model develop refuses",
			`package T { action s { action done; first b; first b; then action done; } }`, 2, true},
		{"a model develop refuses",
			`package T { action s { first done; action <a>; then done; perform b; then action a; } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action <b>; action s { action c; first b then done; first b; } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action <b>; action s { action c; first c then b; first b; } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action <b>; action s { alias k for c; first b then done; first b; } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action <b>; action s { first b; first b then a; alias k1 for c; } }`, 3, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action <b>; action s { perform b; action c; alias k2 for b; then done; } }`, 3, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action <b>; action s { first a then b; perform b; first c; } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { state t { entry action e { perform done; first done then a; first c; } } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { state t { entry action e { action a; then done; first b; perform done; } } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action s { action a; alias k1 for b; action b; then action a; } }`, 2, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action s { action c; then done; decide b; then action c; } }`, 1, true},
		{"a model develop refuses, short names, aliases and entry actions",
			`package T { action s { action a; perform done; alias k2 for b; then join a; } }`, 3, true},
	} {
		for bit, form := range map[int]string{1: "qualified-name ids", 2: "UUID ids"} {
			if tc.ids&bit == 0 {
				continue
			}
			t.Run(tc.name+"/"+tc.model+"/"+form, func(t *testing.T) {
				options := convert.Options{Interchange: true}
				if bit == 2 {
					options.ID = export.IDUUID
				}
				doc, err := convert.ConvertWith("m.sysml", []byte(tc.model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatal(err)
				}
				back, language, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
				if err != nil {
					if tc.refusal {
						return
					}
					t.Fatalf("refused: %v", err)
				}
				again, err := convert.ConvertWith("m."+language, back, convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("does not reconvert: %v", err)
				}
				if !bytes.Equal(doc, again) {
					t.Errorf("read back as another graph\n%s", back)
				}
			})
		}
	}
}
