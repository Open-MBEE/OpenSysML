package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// An end written after its cross feature states its kind keyword, which parts the two, and the
// cross feature is the end's head, not a body: both read back from a graph of the metamodel alone.
func TestEndCrossFeatureReadsBackFromTheInterchangeForm(t *testing.T) {
	const src = `package P {
    part def A;
    connection def Ternary {
        end a_cross[1] ref a[1] : A;
        end b_cross[0..2] ref b[1] : A;
        end plain[1] : A;
    }
}
`
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", name, err)
		}
		if bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a key of the mapping's own", name)
		}
		back, language, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		if language == "kerml" {
			t.Errorf("%s: the model reads back as KerML", name)
		}
		for _, want := range []string{
			"end a_cross[1] ref a[1] : A;",
			"end b_cross[0..2] ref b[1] : A;",
			"end plain[1] : A;",
		} {
			if !strings.Contains(string(back), want) {
				t.Errorf("%s: the notation read back lacks %q\n%s", name, want, back)
			}
		}
		again, err := convert.ConvertWith("m.sysml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
		}
		if !bytes.Equal(document, again) {
			t.Errorf("%s: the notation read back states a different model\n%s", name, back)
		}
	}
}
