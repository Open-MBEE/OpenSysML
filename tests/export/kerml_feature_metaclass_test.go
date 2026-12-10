package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A KerML `feature` declares a Feature (KerML.xtext Feature), named or not, as the pilot
// exports it: KerML has no AttributeUsage. It reads back under the keyword it was written with.
func TestKerMLFeatureIsWrittenAsFeature(t *testing.T) {
	t.Parallel()
	const src = `package P {
    datatype T;
    feature f;
    feature : T;
}
`
	turtle, err := convert.Convert("m.kerml", []byte(src), convert.FormatSysML, convert.FormatTurtle)
	if err != nil {
		t.Fatalf("to Turtle: %v", err)
	}
	if got := strings.Count(string(turtle), "a sysml:Feature ;"); got != 2 {
		t.Errorf("the Turtle types %d elements sysml:Feature, want 2\n%s", got, turtle)
	}
	if strings.Contains(string(turtle), "sysml:AttributeUsage") {
		t.Errorf("the Turtle of a KerML model should state no sysml:AttributeUsage\n%s", turtle)
	}
	for name, options := range map[string]convert.Options{
		"api-json":    {},
		"interchange": {Interchange: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			document, err := convert.ConvertWith("m.kerml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatalf("to the element form: %v", err)
			}
			var elements []struct {
				Type string  `json:"@type"`
				Name *string `json:"declaredName"`
			}
			if err := json.Unmarshal(document, &elements); err != nil {
				t.Fatalf("the element document: %v", err)
			}
			var named, nameless int
			for _, element := range elements {
				switch {
				case element.Type == "AttributeUsage":
					t.Errorf("the element form states an AttributeUsage (declaredName %v)", element.Name)
				case element.Type == "Feature" && element.Name != nil && *element.Name == "f":
					named++
				case element.Type == "Feature" && element.Name == nil:
					nameless++
				}
			}
			if named != 1 || nameless != 1 {
				t.Errorf("Features: %d named f and %d nameless, want 1 and 1\n%s", named, nameless, document)
			}
			back, err := convert.Convert("m.json", document, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatalf("read back: %v", err)
			}
			for _, want := range []string{"feature f;", "feature : T;"} {
				if !strings.Contains(string(back), want) {
					t.Errorf("the notation read back should state %q\n%s", want, back)
				}
			}
		})
	}
}
