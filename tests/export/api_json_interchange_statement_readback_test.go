package export_test

import (
	"cmp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A flow or an assignment reads back from the element form under either id form: the -interchange
// form states no mapping predicate for its ends or operands, and records no spelling, so a flow
// reads back from it with the `from` its default form may leave out.
func TestFlowAndAssignmentReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	const model = `package P {
    part def Q { attribute v : ScalarValues::Integer; }
    part def A { out attribute v : ScalarValues::Integer; part q : Q; }
    part def B { in attribute v : ScalarValues::Integer; }
    part c {
        part a : A;
        part b : B;
        %FLOW%
    }
    action act {
        in n : ScalarValues::Integer;
        attribute x : ScalarValues::Integer;
        part a : A;
        %ASSIGN%
    }
}
`
	for _, row := range []struct{ name, flow, assign, interchange string }{
		{name: "flow between features", flow: "flow a.v to b.v;", interchange: "flow from a.v to b.v;"},
		{name: "flow from a nested feature", flow: "flow a.q.v to b.v;", interchange: "flow from a.q.v to b.v;"},
		{name: "named flow", flow: "flow f from a.v to b.v;"},
		{name: "succession flow", flow: "succession flow a.v to b.v;", interchange: "succession flow from a.v to b.v;"},
		{name: "assign a feature", assign: "assign x := n;"},
		{name: "assign a nested feature", assign: "assign a.q.v := n;"},
		{name: "assign an expression", assign: "assign a.q.v := n + 1;"},
		{name: "named assignment", assign: "action s assign x := n;"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			src := []byte(strings.NewReplacer("%FLOW%", row.flow, "%ASSIGN%", row.assign).Replace(model))
			for name, form := range map[string]struct {
				options convert.Options
				want    string
			}{
				"default":                {want: row.flow + row.assign},
				"default with uuids":     {options: convert.Options{ID: export.IDUUID}, want: row.flow + row.assign},
				"interchange":            {options: convert.Options{Interchange: true}, want: cmp.Or(row.interchange, row.flow+row.assign)},
				"interchange with uuids": {options: convert.Options{Interchange: true, ID: export.IDUUID}, want: cmp.Or(row.interchange, row.flow+row.assign)},
			} {
				document, err := convert.ConvertWith("m.sysml", src, convert.FormatSysML, convert.FormatAPIJSON, form.options)
				if err != nil {
					t.Fatalf("%s: to api-json: %v", name, err)
				}
				back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
				if err != nil {
					t.Errorf("%s: read back: %v", name, err)
					continue
				}
				if !strings.Contains(string(back), form.want) {
					t.Errorf("%s: the notation read back should state %q\n%s", name, form.want, back)
				}
			}
		})
	}
}
