package export_test

import (
	"cmp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A flow or an assignment reads back from the element form under either id form. The -interchange
// form records no spelling, so a flow reads back from it with the `from` its source may leave out.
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
	const body = " { attribute : ScalarValues::Integer; }"
	for _, row := range []struct{ name, flow, assign, direct, interchange string }{
		{name: "flow between features", flow: "flow a.v to b.v;", interchange: "flow from a.v to b.v;"},
		{name: "flow from a nested feature", flow: "flow a.q.v to b.v;", interchange: "flow from a.q.v to b.v;"},
		{name: "named flow", flow: "flow f from a.v to b.v;"},
		{name: "succession flow", flow: "succession flow a.v to b.v;", interchange: "succession flow from a.v to b.v;"},
		{name: "flow with a body", flow: "flow f from a.v to b.v" + body, direct: "flow f from a.v to b.v {", interchange: "flow f from a.v to b.v {"},
		{name: "flow of a payload with a body", flow: "flow f of Q from a.v to b.v" + body, direct: "flow f of Q from a.v to b.v {", interchange: "flow f of Q from a.v to b.v {"},
		{name: "flow of a named payload with a body", flow: "flow of p : Q from a.v to b.v" + body, direct: "flow of p : Q from a.v to b.v {", interchange: "flow of p : Q from a.v to b.v {"},
		{name: "assign a feature", assign: "assign x := n;"},
		{name: "assign a nested feature", assign: "assign a.q.v := n;"},
		{name: "assign an expression", assign: "assign a.q.v := n + 1;"},
		{name: "named assignment", assign: "action s assign x := n;"},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			direct := cmp.Or(row.direct, row.flow+row.assign)
			interchange := cmp.Or(row.interchange, direct)
			src := []byte(strings.NewReplacer("%FLOW%", row.flow, "%ASSIGN%", row.assign).Replace(model))
			for name, form := range map[string]struct {
				options convert.Options
				want    string
			}{
				"default":                {want: direct},
				"default with uuids":     {options: convert.Options{ID: export.IDUUID}, want: direct},
				"interchange":            {options: convert.Options{Interchange: true}, want: interchange},
				"interchange with uuids": {options: convert.Options{Interchange: true, ID: export.IDUUID}, want: interchange},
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
