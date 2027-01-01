package export_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A decision's branch owns a link parameter that takes no name, so it is written back as the branch and
// not as a transition from the decision, which names that parameter.
func TestDecisionBranchAheadOfThenDoneReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package T { action s { decide d; if true then done; action x; then done; action y; } }`
	for _, id := range bothIDForms {
		t.Run(idFormName(id), func(t *testing.T) {
			t.Parallel()
			if back := sourceFreeSameValues(t, id, model); strings.Contains(back, "first d") {
				t.Errorf("the branch is written as a transition from the decision\n%s", back)
			}
		})
	}
}

// otherGraphOnReadBack are models whose notation, written from the graph alone, would state another model:
// members and ends whose names the notation reads back as other elements.
var otherGraphOnReadBack = []struct{ name, model string }{
	{"perform by a short name", `package T { action <b> bb; action s { perform b; then done; action c; } }`},
	{"perform by a short name, first after", `package T { action <b> bb; action s { perform b; then done; first c; } }`},
	{"an end naming two elements", `package T { action <b>; part b; action s { merge a; then done; first c then T::b; } }`},
	{"a source naming two elements", `package T { action b; part b; action s { perform c; first T::b then c; then done; action a; } }`},
	{"ends named as a first names its member", `package T { action <b> bb; action s { done; first b then b; first b; } }`},
	{"first done then an undeclared name", `package T { action s { done; first done then b; then done; then a; action a; } }`},
	{"a target of two performs of one name", `package T { action c; action s { perform c; then perform c; if true then done; } }`},
	{"a target of two performs of one name, in an entry action", `package T { action a; state t { entry action e { then perform a; then perform a; if true then done; } } }`},
	{"a target of two performs of one name, first after", `package T { action c; action b; action s { then perform c; then perform c; first b; } }`},
	{"perform of a member redefining by a short name", `package T { action <c> cc; action s { perform c; then done; action :>> c; } }`},
	{"perform of a member redefining by a short name, beside an alias", `package T { action <b> bb; action s { alias k1 for b; perform b; action :>> b; } }`},
	{"a guarded then done after first done", `package T { action def S { first done; then done; if true then done; } }`},
	{"a flow to a feature name that resolves only once qualified", `package T { action c { in y; } action s { action b { out x; } flow b.x to c.y; first start then b; first c; } }`},
	{"a message to an outer action beside a first of its name", `package T { item def I; action c { in y; } action k { in y; } action s { action b { out x; } message of I from b to c; first c; } }`},
	{"a message from a short name to an outer action beside a first of its name", `package T { item def I; action c { in y; } action k { in y; } action s { action <b> bb { out x; } message of I from b to c; first c; } }`},
	{"a first naming a perform of a redefined action", `package T { action def Base { action a; action done; } action def D :> Base { then perform a; first a then T::a; first done; action :>> a; } }`},
}

// Each is refused, or read back as notation that states the values of the document read; none is written
// as another model.
func TestSuccessionThatWouldReadBackAsAnotherGraphIsRefusedFromInterchange(t *testing.T) {
	t.Parallel()
	for _, tc := range otherGraphOnReadBack {
		for _, id := range bothIDForms {
			t.Run(tc.name+" with "+idFormName(id), func(t *testing.T) {
				t.Parallel()
				options := convert.Options{Interchange: true, ID: id}
				doc, err := convert.ConvertWith("m.sysml", []byte(tc.model), convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("to the interchange form: %v", err)
				}
				back, _, err := convert.ModelNotation("m.json", doc, convert.FormatAPIJSON, nil)
				if err != nil {
					return
				}
				again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
				if err != nil {
					t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
				}
				var stated, read any
				if err := json.Unmarshal(doc, &stated); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(again, &read); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(stated, read) {
					t.Errorf("written as another model\n%s", back)
				}
			})
		}
	}
}
