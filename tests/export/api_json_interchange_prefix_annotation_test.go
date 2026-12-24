package export_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

const prefixedDependency = `package P {
    metadata def refinement;
    part a;
    part b;
    #refinement dependency link from a to b;
}
`

// A `#M` prefix annotates the declaration it is written ahead of, and the interchange form
// states that as the metadata usage's annotatedElement. It reads back as the prefix.
func TestPrefixAnnotationReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	back := interchangeRoundTrip(t, prefixedDependency)
	if !strings.Contains(back, "#refinement dependency link from a to b;") {
		t.Errorf("the prefix did not come back ahead of its declaration\n%s", back)
	}
}

// A prefix that annotates another element than its declaration has no notation: an about
// clause is written by the `@` member form. It is refused rather than read as a plain prefix.
func TestPrefixAnnotatingAnotherElementIsRefused(t *testing.T) {
	t.Parallel()
	interchange, err := convert.ConvertWith("m.sysml", []byte(prefixedDependency), convert.FormatSysML, convert.FormatAPIJSON,
		convert.Options{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(interchange, &elements); err != nil {
		t.Fatal(err)
	}
	var other any
	for _, element := range elements {
		if element["@type"] == "PartUsage" && element["declaredName"] == "a" {
			other = map[string]any{"@id": element["@id"]}
		}
	}
	moved := 0
	for _, element := range elements {
		if element["@type"] == "MetadataUsage" && other != nil {
			element["annotatedElement"] = []any{other}
			moved++
		}
	}
	if moved != 1 {
		t.Fatalf("%d metadata usages re-pointed, want 1", moved)
	}
	mutated, err := json.Marshal(elements)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = convert.ModelNotation("m.json", mutated, convert.FormatAPIJSON, nil)
	if err == nil || !strings.Contains(err.Error(), "a prefix names only its metadata definition") {
		t.Fatalf("a prefix annotating another element read back with %v, want the prefix refusal", err)
	}
}
