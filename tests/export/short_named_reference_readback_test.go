package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A reference to an element that declares only a short name reads back by that short name from
// every form, whichever construct writes the reference.
func TestShortNamedReferenceReadsBack(t *testing.T) {
	t.Parallel()
	for _, row := range []struct {
		name, model string
		// want is what the notation read back states; laid is what it states when written
		// from the elements alone, where that differs.
		want, laid string
	}{
		{
			name:  "feature chain ending at a short-named feature",
			model: "package P {\n    part def A { part <b>; }\n    part a : A;\n    part z { part y :> a.b; }\n}\n",
			want:  "part y :> a.b;",
			laid:  "part y subsets a.b;",
		},
		{
			name:  "feature chain through a short-named feature",
			model: "package P {\n    part def A { part <b> { part <c>; } }\n    part a : A;\n    part y :> a.b.c;\n}\n",
			want:  "part y :> a.b.c;",
			laid:  "part y subsets a.b.c;",
		},
		{
			name:  "first naming a short-named action",
			model: "package P {\n    action def D { action <c>; action d; first c; then d; }\n}\n",
			want:  "first c;",
		},
		{
			name:  "subsetting of a short-named part",
			model: "package P {\n    part <a>;\n    part b :> a;\n}\n",
			want:  "part b :> a;",
			laid:  "part b subsets a;",
		},
		{
			name:  "perform of a short-named action",
			model: "package P {\n    action <c>;\n    action def D { perform c; }\n}\n",
			want:  "perform c;",
		},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			for _, form := range []struct {
				name    string
				format  convert.Format
				options convert.Options
			}{
				{name: "turtle", format: convert.FormatTurtle},
				{name: "api-json", format: convert.FormatAPIJSON},
				{name: "interchange", format: convert.FormatAPIJSON, options: convert.Options{Interchange: true}},
			} {
				document, err := convert.ConvertWith("m.sysml", []byte(row.model), convert.FormatSysML, form.format, form.options)
				if err != nil {
					t.Errorf("%s: export: %v", form.name, err)
					continue
				}
				back, err := convert.Convert("m.out", document, form.format, convert.FormatSysML)
				if err != nil {
					t.Errorf("%s: read back: %v", form.name, err)
					continue
				}
				want := row.want
				if form.options.Interchange && row.laid != "" {
					want = row.laid
				}
				if !strings.Contains(string(back), want) {
					t.Errorf("%s: the notation read back should state %q\n%s", form.name, want, back)
				}
				if diagnostics := diagnosticMessages("m.sysml", back); len(diagnostics) > 0 {
					t.Errorf("%s: the notation read back should analyse clean:\n%s\n%s", form.name, strings.Join(diagnostics, "\n"), back)
				}
			}
		})
	}
}
