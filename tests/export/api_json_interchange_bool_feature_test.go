package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A KerML `bool` feature is the metamodel's BooleanExpression: the interchange form types it so,
// with no key of the mapping's own, and it reads back as the feature beside the imports it follows.
func TestBoolFeatureReadsBackFromTheInterchangeForm(t *testing.T) {
	const src = `package A {
    private import ScalarValues::*;
    private import Transfers::Transfer;
    bool positive {
        in value : Integer;
        value > 0
    }
    feature t : Transfer;
}
`
	for name, options := range map[string]convert.Options{
		"qualified ids": {Interchange: true},
		"uuids":         {Interchange: true, ID: export.IDUUID},
	} {
		document, err := convert.ConvertWith("m.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: to the interchange form: %v", name, err)
		}
		if bytes.Contains(document, []byte(`"BooleanUsage"`)) || bytes.Contains(document, []byte(`"sysx:`)) {
			t.Errorf("%s: the interchange form states a type or key the schema does not declare", name)
		}
		if !bytes.Contains(document, []byte(`"@type": "BooleanExpression"`)) && !bytes.Contains(document, []byte(`"@type":"BooleanExpression"`)) {
			t.Errorf("%s: the `bool` feature is not typed BooleanExpression", name)
		}
		back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
		if err != nil {
			t.Fatalf("%s: read back: %v", name, err)
		}
		for _, want := range []string{"bool positive {", "in value : Integer;", "feature t : Transfer;"} {
			if !strings.Contains(string(back), want) {
				t.Errorf("%s: the notation read back lacks %q\n%s", name, want, back)
			}
		}
		again, err := convert.ConvertWith("m.kerml", back, convert.FormatSysML, convert.FormatAPIJSON, options)
		if err != nil {
			t.Fatalf("%s: the notation read back does not convert: %v\n%s", name, err, back)
		}
		if !bytes.Equal(document, again) {
			t.Errorf("%s: the notation read back states a different model\n%s", name, back)
		}
	}
}
