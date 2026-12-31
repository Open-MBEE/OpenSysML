package export_test

import (
	"encoding/json"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A document that leaves the derived sourceFeature of a succession out still states the two
// features it relates, and a `then` reads back from the member before it.
func TestThenReadsBackFromInterchangeWithoutSourceFeature(t *testing.T) {
	t.Parallel()
	bodies := []string{
		"action a; then action b;",
		"action a; action b; first a; then b;",
		"first start; then action a; then done;",
		"action a; then action b; then action c;",
		"perform x; then action b;",
	}
	for _, body := range bodies {
		for _, id := range []export.IDForm{export.IDQualifiedName, export.IDUUID} {
			model := "package T { action x; action s { " + body + " } }"
			options := convert.Options{Interchange: true, ID: id}
			document, err := convert.ConvertWith("m.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Fatal(err)
			}
			var elements []map[string]any
			if err := json.Unmarshal(document, &elements); err != nil {
				t.Fatal(err)
			}
			removed := 0
			for _, element := range elements {
				if _, stated := element["sourceFeature"]; stated && element["@type"] == "SuccessionAsUsage" {
					delete(element, "sourceFeature")
					removed++
				}
			}
			if removed == 0 {
				t.Fatalf("%s (%v): no succession states a sourceFeature", body, id)
			}
			without, err := json.Marshal(elements)
			if err != nil {
				t.Fatal(err)
			}
			notation, _, err := convert.ModelNotation("m.json", without, convert.FormatAPIJSON, nil)
			if err != nil {
				t.Errorf("%s (%v): refused without sourceFeature: %v", body, id, err)
				continue
			}
			again, err := convert.ConvertWith("m.sysml", notation, convert.FormatSysML, convert.FormatAPIJSON, options)
			if err != nil {
				t.Errorf("%s (%v): read back as %s, which does not convert: %v", body, id, notation, err)
				continue
			}
			if string(again) != string(document) {
				t.Errorf("%s (%v): read back as another graph:\n%s", body, id, notation)
			}
		}
	}
}
